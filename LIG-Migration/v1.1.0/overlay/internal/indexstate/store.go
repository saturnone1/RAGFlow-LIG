// Package indexstate owns the SQL barrier between dataset writers and embedding-index builds.
package indexstate

import (
	"context"
	"errors"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
	"ragflow/internal/entity"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	Waiting   = "waiting"
	Building  = "building"
	Completed = "completed"
	Failed    = "failed"
	Cancelled = "cancelled"
	leaseTime = time.Minute
)

type pausedError struct{}

func (pausedError) Error() string {
	return "Dataset writes are temporarily paused; retry after the active migration, processing or deletion completes"
}
func (pausedError) Code() common.ErrorCode { return common.CodeConflict }
func (e pausedError) Message() string      { return e.Error() }

// ErrPaused is retryable; it never acknowledges an unapplied write.
var ErrPaused error = pausedError{}
var ErrLeaseLost = errors.New("embedding migration lease or phase changed")

type runScope struct{ taskID, runID string }
type buildScope struct{ id, worker string }
type runKey struct{}
type buildKey struct{}

// WithIngestionRun identifies a previously admitted document run, not a user claim.
func WithIngestionRun(ctx context.Context, taskID, runID string) context.Context {
	return context.WithValue(ctx, runKey{}, runScope{taskID, runID})
}

// WithBuild authorizes only the currently leased candidate generation.
func WithBuild(ctx context.Context, id, worker string) context.Context {
	return context.WithValue(ctx, buildKey{}, buildScope{id, worker})
}

type Store struct {
	db  *gorm.DB
	now func() time.Time
}

func New(db *gorm.DB) *Store {
	return &Store{db: db, now: func() time.Time { return time.Now().UTC() }}
}

func (s *Store) CheckSchema(ctx context.Context) error {
	if s.db == nil || !s.db.WithContext(ctx).Migrator().HasTable(&entity.EmbeddingMigration{}) ||
		!s.db.WithContext(ctx).Migrator().HasTable(&entity.DatasetMutation{}) ||
		!s.db.WithContext(ctx).Migrator().HasColumn(&entity.Knowledgebase{}, "index_generation") {
		return errors.New("embedding index schema is missing; run the matching database migration before starting services")
	}
	return nil
}

func snapshot(kb *entity.Knowledgebase) types.DatasetIndexSnapshot {
	value := types.DatasetIndexSnapshot{DatasetID: kb.ID, TenantID: kb.TenantID,
		Generation: kb.IndexGeneration, EmbeddingID: kb.EmbdID}
	if kb.TenantEmbdID != nil {
		value.TenantEmbeddingID = *kb.TenantEmbdID
	}
	return value
}

func Source(job *entity.EmbeddingMigration) types.DatasetIndexSnapshot {
	return types.DatasetIndexSnapshot{DatasetID: job.DatasetID, TenantID: job.TenantID,
		Generation: job.SourceGeneration, EmbeddingID: job.SourceEmbeddingID, TenantEmbeddingID: job.SourceTenantModelID}
}

func Target(job *entity.EmbeddingMigration) types.DatasetIndexSnapshot {
	return types.DatasetIndexSnapshot{DatasetID: job.DatasetID, TenantID: job.TenantID,
		Generation: job.TargetGeneration, EmbeddingID: job.TargetEmbeddingID, TenantEmbeddingID: job.TargetTenantModelID}
}

func lockDataset(ctx context.Context, tx *gorm.DB, id string) (*entity.Knowledgebase, error) {
	// The no-op update takes a writer lock before SQLite opens a read snapshot.
	// MySQL reports zero changed rows, so existence is checked by the following read.
	if err := tx.WithContext(ctx).Model(&entity.Knowledgebase{}).Where("id = ?", id).
		UpdateColumn("index_generation", gorm.Expr("index_generation")).Error; err != nil {
		return nil, err
	}
	var kb entity.Knowledgebase
	if err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND status = ?", id, string(entity.StatusValid)).Take(&kb).Error; err != nil {
		return nil, err
	}
	return &kb, nil
}

// lockDatasets locks every dataset in ids with one read, in id order, so a
// batch mutation costs a single dataset query instead of one per dataset.
func lockDatasets(ctx context.Context, tx *gorm.DB, ids []string) (map[string]*entity.Knowledgebase, error) {
	if err := tx.WithContext(ctx).Model(&entity.Knowledgebase{}).Where("id IN ?", ids).
		UpdateColumn("index_generation", gorm.Expr("index_generation")).Error; err != nil {
		return nil, err
	}
	var rows []entity.Knowledgebase
	if err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ? AND status = ?", ids, string(entity.StatusValid)).Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	locked := make(map[string]*entity.Knowledgebase, len(rows))
	for i := range rows {
		locked[rows[i].ID] = &rows[i]
	}
	for _, id := range ids {
		if locked[id] == nil {
			return nil, gorm.ErrRecordNotFound
		}
	}
	return locked, nil
}

func active(ctx context.Context, db *gorm.DB, datasetID string) (*entity.EmbeddingMigration, error) {
	var job entity.EmbeddingMigration
	err := db.WithContext(ctx).Where("active_dataset_id = ?", datasetID).Take(&job).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &job, err
}

func (s *Store) Active(ctx context.Context, datasetID string) (*entity.EmbeddingMigration, error) {
	return active(ctx, s.db, datasetID)
}

// EnqueueLocked joins the dataset update transaction, whose caller holds the KB row lock.
func (s *Store) EnqueueLocked(ctx context.Context, tx *gorm.DB, kb *entity.Knowledgebase, ownerID, modelRef, tenantModelID string) (*entity.EmbeddingMigration, error) {
	if kb == nil || kb.ID == "" || ownerID == "" || modelRef == "" {
		return nil, errors.New("embedding transition requires a dataset owner and resolved model")
	}
	current, err := active(ctx, tx, kb.ID)
	if err != nil {
		return nil, err
	}
	if current != nil {
		if current.TargetTenantModelID == tenantModelID && current.TargetEmbeddingID == modelRef {
			return current, nil
		}
		return nil, ErrPaused
	}
	var deleting int64
	if err := tx.WithContext(ctx).Model(&entity.DatasetMutation{}).Where("dataset_id = ? AND deleting = ? AND expires_at > ?", kb.ID, true, s.now()).Count(&deleting).Error; err != nil {
		return nil, err
	}
	if deleting != 0 {
		return nil, ErrPaused
	}
	if err := lockModels(ctx, tx, snapshot(kb).TenantEmbeddingID, tenantModelID); err != nil {
		return nil, err
	}
	var maximum uint64
	if err := tx.WithContext(ctx).Model(&entity.EmbeddingMigration{}).Where("dataset_id = ?", kb.ID).
		Select("COALESCE(MAX(target_generation), 0)").Scan(&maximum).Error; err != nil {
		return nil, err
	}
	maximum = max(maximum, kb.IndexGeneration)
	if maximum == ^uint64(0) {
		return nil, errors.New("index generation identity exhausted")
	}
	var tasks []entity.IngestionTask
	if err := tx.WithContext(ctx).Select("id", "pipeline_log_id").Where("dataset_id = ? AND status IN ?", kb.ID,
		[]string{common.RUNNING, common.STOPPING}).Find(&tasks).Error; err != nil {
		return nil, err
	}
	drain := entity.JSONMap{}
	for _, task := range tasks {
		run := ""
		if task.PipelineLogID != nil {
			run = *task.PipelineLogID
		}
		drain[task.ID] = run
	}
	from := snapshot(kb)
	now := s.now()
	datasetID := kb.ID
	job := &entity.EmbeddingMigration{ID: common.GenerateUUID(), DatasetID: datasetID, ActiveDatasetID: &datasetID,
		TenantID: kb.TenantID, OwnerID: ownerID, Phase: Waiting,
		SourceGeneration: from.Generation, TargetGeneration: maximum + 1,
		SourceEmbeddingID: from.EmbeddingID, SourceTenantModelID: from.TenantEmbeddingID,
		TargetEmbeddingID: modelRef, TargetTenantModelID: tenantModelID, DrainRuns: drain, CreatedAt: now, UpdatedAt: now}
	if err := tx.WithContext(ctx).Create(job).Error; err != nil {
		return nil, err
	}
	return job, nil
}

// ReadContext preserves bound in-flight reads and resolves unbound reads from current SQL state.
func (s *Store) ReadContext(ctx context.Context, baseName, datasetID string) (context.Context, error) {
	if _, ok := types.DatasetIndexFromContext(ctx, datasetID); ok {
		return ctx, nil
	}
	var kb entity.Knowledgebase
	err := s.db.WithContext(ctx).Select("id", "tenant_id", "embd_id", "tenant_embd_id", "index_generation", "status").
		Where("id = ? AND status = ?", datasetID, string(entity.StatusValid)).Take(&kb).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ctx, nil
	}
	if err != nil {
		return nil, err
	}
	if baseName != "ragflow_"+kb.TenantID {
		return ctx, nil
	}
	return types.WithDatasetIndexSnapshots(ctx, snapshot(&kb))
}

func liveDrain(ctx context.Context, tx *gorm.DB, job *entity.EmbeddingMigration, run runScope) (bool, error) {
	if job.Phase != Waiting || run.taskID == "" {
		return false, nil
	}
	expected, ok := job.DrainRuns[run.taskID].(string)
	if !ok || expected != run.runID {
		return false, nil
	}
	var count int64
	query := tx.WithContext(ctx).Model(&entity.IngestionTask{}).Where("id = ? AND dataset_id = ? AND status = ?", run.taskID, job.DatasetID, common.RUNNING)
	if run.runID == "" {
		query = query.Where("pipeline_log_id IS NULL OR pipeline_log_id = ''")
	} else {
		query = query.Where("pipeline_log_id = ?", run.runID)
	}
	if err := query.Count(&count).Error; err != nil {
		return false, err
	}
	return count == 1, nil
}

// WithWrite serializes the physical mutation with migration admission/cutover.
// Ordinary readers do not take this lock and keep using their bound generation.
func (s *Store) WithWrite(ctx context.Context, datasetID string, apply func(context.Context) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		kb, err := lockDataset(ctx, tx, datasetID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return types.ErrIndexNotFound
		}
		if err != nil {
			return err
		}
		var bound types.DatasetIndexSnapshot
		if scope, ok := ctx.Value(buildKey{}).(buildScope); ok {
			var job entity.EmbeddingMigration
			if err := tx.Where("id = ? AND dataset_id = ?", scope.id, datasetID).Take(&job).Error; err != nil {
				return err
			}
			if !s.owns(&job, scope.worker) || job.VerifiedAt != nil {
				return ErrLeaseLost
			}
			bound = Target(&job)
		} else {
			mutation, err := liveMutation(ctx, tx, kb, s.now())
			if err != nil {
				return err
			}
			var deleting int64
			if err := tx.Model(&entity.DatasetMutation{}).Where("dataset_id = ? AND deleting = ? AND expires_at > ?", datasetID, true, s.now()).Count(&deleting).Error; err != nil {
				return err
			}
			ownDeletion, _ := ctx.Value(deletionKey{}).(bool)
			if deleting != 0 && !(mutation && ownDeletion) {
				return ErrPaused
			}
			job, err := active(ctx, tx, datasetID)
			if err != nil {
				return err
			}
			if job != nil {
				run, _ := ctx.Value(runKey{}).(runScope)
				allowed, err := liveDrain(ctx, tx, job, run)
				if err != nil {
					return err
				}
				if !allowed && !(mutation && job.Phase == Waiting) {
					return ErrPaused
				}
			}
			bound = snapshot(kb)
		}
		writeContext, err := types.WithDatasetIndexSnapshots(ctx, bound)
		if err != nil {
			return err
		}
		return apply(writeContext)
	})
}

func (s *Store) owns(job *entity.EmbeddingMigration, worker string) bool {
	return job.Phase == Building && job.ActiveDatasetID != nil && *job.ActiveDatasetID == job.DatasetID && worker != "" && job.WorkerID == worker && job.LeaseUntil != nil && job.LeaseUntil.After(s.now())
}

// AdmitIngestion must run under the same dataset lock as CREATED -> RUNNING.
func (s *Store) AdmitIngestion(ctx context.Context, tx *gorm.DB, task *entity.IngestionTask) error {
	var deleting int64
	if err := tx.WithContext(ctx).Model(&entity.DatasetMutation{}).Where("dataset_id = ? AND deleting = ? AND expires_at > ?", task.DatasetID, true, s.now()).Count(&deleting).Error; err != nil {
		return err
	}
	if deleting != 0 {
		return ErrPaused
	}
	job, err := active(ctx, tx, task.DatasetID)
	if err != nil || job == nil {
		return err
	}
	runID := ""
	if task.PipelineLogID != nil {
		runID = *task.PipelineLogID
	}
	allowed, err := liveDrain(ctx, tx, job, runScope{task.ID, runID})
	if err != nil {
		return err
	}
	if !allowed {
		return ErrPaused
	}
	return nil
}

func (s *Store) LockDataset(ctx context.Context, tx *gorm.DB, datasetID string) error {
	_, err := lockDataset(ctx, tx, datasetID)
	return err
}
