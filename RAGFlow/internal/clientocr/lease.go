package clientocr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/permission"

	"gorm.io/gorm"
)

func (b *broker) registered(ctx context.Context, owner, engine, instance string) (device, error) {
	var row device
	if owner == "" || !validEngine(engine) || !instancePattern.MatchString(instance) {
		return row, errStale
	}
	err := b.db.WithContext(ctx).Where("owner_id = ? AND engine = ? AND instance_id = ?", owner, engine, instance).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, errStale
	}
	return row, err
}

func (b *broker) runOperation(ctx context.Context, row job) *gorm.DB {
	query := b.db.WithContext(ctx).Model(&job{}).Where("id = ?", row.ID)
	task := b.db.Model(&entity.IngestionTask{}).Select("1").Where("id = ? AND document_id = ? AND pipeline_log_id = ? AND status IN ?", row.TaskID, row.DocumentID, row.RunID, []string{common.CREATED, common.RUNNING})
	doc := b.db.Model(&entity.Document{}).Select("1").Where("id = ? AND created_by = ? AND status = ?", row.DocumentID, row.OwnerID, string(entity.StatusValid))
	return query.Where("EXISTS (?)", task).Where("EXISTS (?)", doc)
}

func (b *broker) currentOperation(ctx context.Context, row job) *gorm.DB {
	client := b.db.Model(&device{}).Select("1").Where("owner_id = ? AND engine = ? AND instance_id = ? AND ready = ? AND last_seen > ?", row.OwnerID, row.Engine, row.InstanceID, true, b.now().Add(-onlineDuration))
	return b.runOperation(ctx, row).Where("EXISTS (?)", client)
}

func (b *broker) claim(ctx context.Context, owner, engine, instance, token string) (*Claim, error) {
	var result *Claim
	err := b.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// A row write serializes claims for this account/engine across API pods.
		// SQLite also takes its writer lock before any read snapshot is opened.
		locked := tx.Model(&device{}).Where("owner_id = ? AND engine = ? AND instance_id = ?", owner, engine, instance).
			UpdateColumn("last_seen", gorm.Expr("last_seen"))
		if locked.Error != nil {
			return locked.Error
		}
		// MySQL reports zero changed rows for this no-op even when it acquired
		// the row lock. claimLocked verifies the registration from persisted data.
		broker := *b
		broker.db = tx
		var err error
		result, err = broker.claimLocked(ctx, owner, engine, instance, token)
		return err
	})
	return result, err
}

func (b *broker) claimLocked(ctx context.Context, owner, engine, instance, token string) (*Claim, error) {
	client, err := b.registered(ctx, owner, engine, instance)
	if err != nil {
		return nil, err
	}
	if !client.Ready || !client.LastSeen.After(b.now().Add(-onlineDuration)) {
		return nil, ErrPending
	}
	if !instancePattern.MatchString(token) {
		return nil, errStale
	}
	// A retried claim with a lost HTTP response returns the same job. A second
	// claim cannot make one personal client accumulate concurrent leases.
	var active job
	err = b.db.WithContext(ctx).Where("owner_id = ? AND engine = ? AND instance_id = ? AND state = ? AND lease_until > ?", owner, engine, instance, "running", b.now()).Order("created_at").Take(&active).Error
	if err == nil {
		if liveErr := b.live(ctx, active); errors.Is(liveErr, errInactive) {
			if err := b.remove(ctx, active); err != nil {
				return nil, err
			}
		} else if liveErr != nil {
			return nil, liveErr
		} else {
			if active.LeaseHash != digest(token) {
				return nil, errStale
			}
			return makeClaim(active, token), nil
		}
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	for range 16 {
		var row job
		err := b.db.WithContext(ctx).Where("owner_id = ? AND engine = ?", owner, engine).
			Where("state = ? OR (state = ? AND (lease_until <= ? OR instance_id <> ?))", "queued", "running", b.now(), instance).
			Order("created_at, id").Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if err := b.live(ctx, row); errors.Is(err, errInactive) {
			if err := b.remove(ctx, row); err != nil {
				return nil, err
			}
			continue
		} else if err != nil {
			return nil, err
		}
		if err := permission.NewDatabaseChecker(b.db).CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindDocument, ID: row.DocumentID}, permission.OperationRead); err != nil {
			return nil, err
		}
		if row.LeaseHash == digest(token) {
			return nil, errStale
		}
		previousState, previousInstance, previousHash := row.State, row.InstanceID, row.LeaseHash
		row.InstanceID, row.LeaseHash = instance, digest(token)
		row.LeaseUntil, row.State = b.now().Add(leaseDuration), "running"
		updated := b.currentOperation(ctx, row).Where("state = ? AND instance_id = ? AND lease_hash = ?", previousState, previousInstance, previousHash).
			Updates(map[string]any{"state": row.State, "instance_id": instance, "lease_hash": row.LeaseHash, "lease_until": row.LeaseUntil, "failure": "", "updated_at": b.now()})
		if updated.Error != nil {
			return nil, updated.Error
		}
		if updated.RowsAffected == 1 {
			return makeClaim(row, token), nil
		}
	}
	return nil, nil
}

func makeClaim(row job, token string) *Claim {
	base := "/v1/client_ocr/jobs/" + row.ID
	return &Claim{ID: row.ID, Engine: row.Engine, Lease: token, LeaseSeconds: int(leaseDuration / time.Second), PageCount: row.PageCount,
		InputPath: base + "/input", ResultPath: base + "/result", RenewPath: base + "/renew", FailurePath: base + "/failure"}
}

func (b *broker) bound(ctx context.Context, owner, instance, token, id string, acceptFinished bool) (job, error) {
	var row job
	if owner == "" || !instancePattern.MatchString(instance) || !instancePattern.MatchString(token) || len(id) != 64 {
		return row, errStale
	}
	err := b.db.WithContext(ctx).Where("id = ? AND owner_id = ?", id, owner).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, errStale
	}
	if err != nil {
		return row, err
	}
	if row.InstanceID != instance || row.LeaseHash != digest(token) {
		return row, errStale
	}
	client, err := b.registered(ctx, owner, row.Engine, instance)
	if err != nil {
		return row, err
	}
	if !client.Ready || !client.LastSeen.After(b.now().Add(-onlineDuration)) {
		return row, errStale
	}
	if row.State != "running" {
		if !acceptFinished || (row.State != "done" && row.State != "failed" && row.State != "queued") {
			return row, errStale
		}
	} else if !row.LeaseUntil.After(b.now()) {
		return row, errStale
	}
	if err := b.live(ctx, row); err != nil {
		return row, err
	}
	if err := permission.NewDatabaseChecker(b.db).CheckResource(ctx, permission.ResourceRef{Kind: permission.ResourceKindDocument, ID: row.DocumentID}, permission.OperationRead); err != nil {
		return row, err
	}
	return row, nil
}

func (b *broker) renew(ctx context.Context, row job) error {
	updated := b.currentOperation(ctx, row).Where("state = ? AND instance_id = ? AND lease_hash = ? AND lease_until > ?", "running", row.InstanceID, row.LeaseHash, b.now()).
		Updates(map[string]any{"lease_until": b.now().Add(leaseDuration), "updated_at": b.now()})
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected != 1 {
		var current int64
		err := b.currentOperation(ctx, row).Where("state = ? AND instance_id = ? AND lease_hash = ? AND lease_until > ?", "running", row.InstanceID, row.LeaseHash, b.now()).Count(&current).Error
		if err != nil {
			return err
		}
		if current != 1 {
			return errStale
		}
	}
	return nil
}

func (b *broker) complete(ctx context.Context, row job, result *Result) error {
	if err := ValidateResult(result, row.PageCount); err != nil {
		return err
	}
	data, err := json.Marshal(result)
	if err != nil {
		return errInvalidResult
	}
	hash := digestBytes(data)
	if row.State == "done" {
		if row.ResultHash == hash {
			return nil
		}
		return errStale
	}
	if row.State != "running" {
		return errStale
	}
	key := row.ID + "/result/" + row.LeaseHash + "/" + hash + ".json"
	if err := b.trackObject(ctx, row, key, row.LeaseHash); err != nil {
		return err
	}
	return b.withJob(ctx, row.ID, func(locked *broker, current *job) error {
		if current == nil {
			return errStale
		}
		if current.State == "done" && current.ResultKey == key && current.ResultHash == hash {
			return nil
		}
		var count int64
		operation := func() *gorm.DB {
			return locked.currentOperation(ctx, row).Where("state = ? AND instance_id = ? AND lease_hash = ? AND lease_until > ?", "running", row.InstanceID, row.LeaseHash, b.now())
		}
		if err := operation().Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			return errStale
		}
		if err := locked.store.Put(ctx, jobBucket, key, data); err != nil {
			return fmt.Errorf("store personal OCR result: %w", err)
		}
		updated := operation().Updates(map[string]any{"state": "done", "result_key": key, "result_hash": hash, "updated_at": b.now()})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return errStale
		}
		return nil
	})
}

func (b *broker) fail(ctx context.Context, row job, code string) error {
	state := "failed"
	switch code {
	case "ENGINE_NOT_READY", "OUT_OF_MEMORY":
		state = "queued"
	case "PARSE_FAILED", "INPUT_INVALID":
	default:
		return errors.New("invalid personal OCR failure code")
	}
	if row.State == state && row.Failure == code {
		return nil
	}
	if row.State != "running" {
		return errStale
	}
	updated := b.currentOperation(ctx, row).Where("state = ? AND instance_id = ? AND lease_hash = ? AND lease_until > ?", "running", row.InstanceID, row.LeaseHash, b.now()).
		Updates(map[string]any{"state": state, "failure": code, "lease_until": time.Unix(0, 0).UTC(), "updated_at": b.now()})
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected != 1 {
		return errStale
	}
	return nil
}
