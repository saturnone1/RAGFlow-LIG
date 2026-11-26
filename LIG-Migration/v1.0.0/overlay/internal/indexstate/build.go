package indexstate

import (
	"context"
	"errors"
	"strings"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
	"ragflow/internal/entity"

	"gorm.io/gorm"
)

func (s *Store) withJob(ctx context.Context, id string, action func(*gorm.DB, *entity.Knowledgebase, *entity.EmbeddingMigration) error) error {
	var peek entity.EmbeddingMigration
	if err := s.db.WithContext(ctx).Select("id", "dataset_id").Where("id = ?", id).Take(&peek).Error; err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		kb, err := lockDataset(ctx, tx, peek.DatasetID)
		if err != nil {
			return err
		}
		var job entity.EmbeddingMigration
		if err := tx.Where("id = ? AND dataset_id = ?", id, kb.ID).Take(&job).Error; err != nil {
			return err
		}
		return action(tx, kb, &job)
	})
}

// Claim freezes writes only after captured runs finish. Expired builds resume
// the same candidate and checkpoint rather than overwriting the serving index.
func (s *Store) Claim(ctx context.Context, id, worker string) (*entity.EmbeddingMigration, error) {
	if len(worker) != 32 {
		return nil, errors.New("invalid embedding worker identity")
	}
	var claimed *entity.EmbeddingMigration
	err := s.withJob(ctx, id, func(tx *gorm.DB, kb *entity.Knowledgebase, job *entity.EmbeddingMigration) error {
		if job.ActiveDatasetID == nil || (job.Phase != Waiting && job.Phase != Building) {
			return nil
		}
		if snapshot(kb) != Source(job) {
			return types.ErrDatasetIndexChanged
		}
		if job.Phase == Building && job.LeaseUntil != nil && job.LeaseUntil.After(s.now()) {
			return nil
		}
		var busy int64
		if err := tx.Model(&entity.IngestionTask{}).Where("dataset_id = ? AND status IN ?", kb.ID,
			[]string{common.RUNNING, common.STOPPING}).Count(&busy).Error; err != nil {
			return err
		}
		if busy != 0 {
			return nil
		}
		if err := tx.Model(&entity.DatasetMutation{}).Where("dataset_id = ? AND expires_at > ?", kb.ID, s.now()).Count(&busy).Error; err != nil {
			return err
		}
		if busy != 0 {
			return nil
		}
		now, until := s.now(), s.now().Add(leaseTime)
		if err := tx.Model(job).Updates(map[string]any{"phase": Building, "worker_id": worker,
			"lease_until": until, "updated_at": now, "verified_at": nil, "validation_digest": ""}).Error; err != nil {
			return err
		}
		job.Phase, job.WorkerID, job.LeaseUntil, job.VerifiedAt, job.ValidationDigest = Building, worker, &until, nil, ""
		claimed = job
		return nil
	})
	return claimed, err
}

func (s *Store) Renew(ctx context.Context, id, worker string) error {
	return s.withJob(ctx, id, func(tx *gorm.DB, _ *entity.Knowledgebase, job *entity.EmbeddingMigration) error {
		if !s.owns(job, worker) {
			return ErrLeaseLost
		}
		return tx.Model(job).Updates(map[string]any{"lease_until": s.now().Add(leaseTime), "updated_at": s.now()}).Error
	})
}

func (s *Store) SetPlan(ctx context.Context, id, worker string, total int64, dimension int) error {
	if total < 0 || dimension < 1 {
		return errors.New("invalid embedding migration plan")
	}
	return s.withJob(ctx, id, func(tx *gorm.DB, _ *entity.Knowledgebase, job *entity.EmbeddingMigration) error {
		if !s.owns(job, worker) || job.VerifiedAt != nil {
			return ErrLeaseLost
		}
		if job.PlanReady && (job.TotalChunks != total || job.VectorDimension != dimension) {
			return types.ErrDatasetIndexChanged
		}
		return tx.Model(job).Updates(map[string]any{"plan_ready": true, "total_chunks": total,
			"vector_dimension": dimension, "updated_at": s.now()}).Error
	})
}

func (s *Store) Checkpoint(ctx context.Context, id, worker string, processed int64) error {
	return s.withJob(ctx, id, func(tx *gorm.DB, _ *entity.Knowledgebase, job *entity.EmbeddingMigration) error {
		if !s.owns(job, worker) || job.VerifiedAt != nil {
			return ErrLeaseLost
		}
		if !job.PlanReady || processed < job.ProcessedChunks || processed > job.TotalChunks {
			return errors.New("invalid embedding migration checkpoint")
		}
		return tx.Model(job).Updates(map[string]any{"processed_chunks": processed, "updated_at": s.now()}).Error
	})
}

// Verify records the worker's complete physical-store validation. Verified
// candidates become immutable even to their lease holder until activation.
func (s *Store) Verify(ctx context.Context, id, worker string, count int64, digest string) error {
	if len(digest) != 64 || strings.Trim(digest, "0123456789abcdef") != "" {
		return errors.New("invalid candidate validation digest")
	}
	return s.withJob(ctx, id, func(tx *gorm.DB, _ *entity.Knowledgebase, job *entity.EmbeddingMigration) error {
		if !s.owns(job, worker) {
			return ErrLeaseLost
		}
		if !job.PlanReady || job.ProcessedChunks != job.TotalChunks || count != job.TotalChunks {
			return errors.New("candidate index is incomplete")
		}
		return tx.Model(job).Updates(map[string]any{"verified_at": s.now(), "validation_digest": digest, "updated_at": s.now()}).Error
	})
}

// Activate commits the model and physical index generation in one SQL update.
func (s *Store) Activate(ctx context.Context, id, worker string) error {
	return s.withJob(ctx, id, func(tx *gorm.DB, kb *entity.Knowledgebase, job *entity.EmbeddingMigration) error {
		if !s.owns(job, worker) {
			return ErrLeaseLost
		}
		if snapshot(kb) != Source(job) {
			return types.ErrDatasetIndexChanged
		}
		if !job.PlanReady || job.VerifiedAt == nil || len(job.ValidationDigest) != 64 || job.ProcessedChunks != job.TotalChunks {
			return errors.New("candidate index has not been fully verified")
		}
		var modelID *string
		if err := lockModels(ctx, tx, job.SourceTenantModelID, job.TargetTenantModelID); err != nil {
			return err
		}
		if job.TargetTenantModelID != "" {
			modelID = &job.TargetTenantModelID
		}
		if err := tx.Model(kb).Updates(map[string]any{"embd_id": job.TargetEmbeddingID,
			"tenant_embd_id": modelID, "index_generation": job.TargetGeneration}).Error; err != nil {
			return err
		}
		return tx.Model(job).Updates(map[string]any{"phase": Completed, "active_dataset_id": nil,
			"worker_id": "", "lease_until": nil, "finished_at": s.now(), "updated_at": s.now()}).Error
	})
}

func (s *Store) Cancel(ctx context.Context, id string) error {
	return s.withJob(ctx, id, func(tx *gorm.DB, _ *entity.Knowledgebase, job *entity.EmbeddingMigration) error {
		return s.cancel(tx, job)
	})
}

// CancelLocked joins the caller's authorized dataset transaction.
func (s *Store) CancelLocked(ctx context.Context, tx *gorm.DB, datasetID, id string) error {
	var job entity.EmbeddingMigration
	if err := tx.WithContext(ctx).Where("id = ? AND dataset_id = ?", id, datasetID).Take(&job).Error; err != nil {
		return err
	}
	return s.cancel(tx, &job)
}

func (s *Store) cancel(tx *gorm.DB, job *entity.EmbeddingMigration) error {
	if job.Phase != Waiting && job.Phase != Building {
		return nil
	}
	return tx.Model(job).Updates(map[string]any{"phase": Cancelled, "active_dataset_id": nil,
		"worker_id": "", "lease_until": nil, "finished_at": s.now(), "updated_at": s.now()}).Error
}

func (s *Store) Latest(ctx context.Context, datasetID string) (*entity.EmbeddingMigration, error) {
	var job entity.EmbeddingMigration
	err := s.db.WithContext(ctx).Where("dataset_id = ?", datasetID).Order("created_at DESC, id DESC").Take(&job).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &job, err
}

func (s *Store) Fail(ctx context.Context, id, worker, category string) error {
	switch category {
	case "model_unavailable", "source_read_failed", "candidate_write_failed", "validation_failed", "source_changed":
	default:
		return errors.New("invalid embedding migration failure category")
	}
	return s.withJob(ctx, id, func(tx *gorm.DB, _ *entity.Knowledgebase, job *entity.EmbeddingMigration) error {
		if !s.owns(job, worker) {
			return ErrLeaseLost
		}
		return tx.Model(job).Updates(map[string]any{"phase": Failed, "failure": category, "active_dataset_id": nil,
			"worker_id": "", "lease_until": nil, "finished_at": s.now(), "updated_at": s.now()}).Error
	})
}

// Pending returns durable work, including expired leases; it does not make a claim.
func (s *Store) Pending(ctx context.Context) ([]entity.EmbeddingMigration, error) {
	var jobs []entity.EmbeddingMigration
	err := s.db.WithContext(ctx).Where("active_dataset_id IS NOT NULL AND (phase = ? OR (phase = ? AND (lease_until IS NULL OR lease_until <= ?)))",
		Waiting, Building, s.now()).Order("created_at, id").Find(&jobs).Error
	return jobs, err
}
