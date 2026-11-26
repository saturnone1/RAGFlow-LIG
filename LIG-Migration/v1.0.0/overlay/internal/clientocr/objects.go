package clientocr

import (
	"context"
	"errors"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/entity"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// An intent is committed before object I/O. A failed DB update or process exit
// cannot lose the only reference to an uploaded PDF or result candidate.
type storedObject struct {
	ObjectKey string `gorm:"size:256;primaryKey"`
	JobID     string `gorm:"size:64;not null;index"`
	LeaseHash string `gorm:"size:64;not null"`
}

func (storedObject) TableName() string { return "lig_personal_ocr_object" }

func (b *broker) trackObject(ctx context.Context, row job, key, leaseHash string) error {
	return b.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&storedObject{ObjectKey: key, JobID: row.ID, LeaseHash: leaseHash}).Error
}

// Object writers and collectors serialize on the job, including across API
// pods. No-op UPDATE also acquires SQLite's write lock before its read snapshot;
// zero changed rows on MySQL is not evidence that the row is missing.
func (b *broker) withJob(ctx context.Context, id string, apply func(*broker, *job) error) error {
	return b.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&job{}).Where("id = ?", id).UpdateColumn("updated_at", gorm.Expr("updated_at")).Error; err != nil {
			return err
		}
		var row job
		err := tx.Where("id = ?", id).Take(&row).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		locked := *b
		locked.db = tx
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apply(&locked, nil)
		}
		return apply(&locked, &row)
	})
}

func (b *broker) removeObject(ctx context.Context, key string) error {
	if err := b.store.Remove(ctx, jobBucket, key); err != nil {
		return err
	}
	return b.db.WithContext(ctx).Where("object_key = ?", key).Delete(&storedObject{}).Error
}

func (b *broker) removeObjects(ctx context.Context, row job) error {
	var objects []storedObject
	if err := b.db.WithContext(ctx).Where("job_id = ?", row.ID).Find(&objects).Error; err != nil {
		return err
	}
	keys := map[string]struct{}{}
	for _, object := range objects {
		keys[object.ObjectKey] = struct{}{}
	}
	// Existing rows already own these keys, even if no intent was recorded.
	for _, key := range []string{row.InputKey, row.ResultKey} {
		if key != "" {
			keys[key] = struct{}{}
		}
	}
	for key := range keys {
		if err := b.removeObject(ctx, key); err != nil {
			return err
		}
	}
	return b.db.WithContext(ctx).Where("id = ?", row.ID).Delete(&job{}).Error
}

func (b *broker) sweep(ctx context.Context) error {
	if b.db == nil || b.store == nil {
		return nil
	}
	// Filter in SQL so live jobs cannot starve abandoned material in a large queue.
	task := b.db.Model(&entity.IngestionTask{}).Select("1").Where("id = lig_personal_ocr_job.task_id AND document_id = lig_personal_ocr_job.document_id AND pipeline_log_id = lig_personal_ocr_job.run_id AND status IN ?", []string{common.CREATED, common.RUNNING})
	doc := b.db.Model(&entity.Document{}).Select("1").Where("id = lig_personal_ocr_job.document_id AND created_by = lig_personal_ocr_job.owner_id AND status = ?", string(entity.StatusValid))
	var rows []job
	if err := b.db.WithContext(ctx).Where("NOT EXISTS (?) OR NOT EXISTS (?)", task, doc).Order("id").Limit(100).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if err := b.remove(ctx, row); err != nil {
			return err
		}
	}
	reference := b.db.Model(&job{}).Select("1").Where("id = lig_personal_ocr_object.job_id").Where("input_key = lig_personal_ocr_object.object_key OR (state = ? AND result_key = lig_personal_ocr_object.object_key) OR (state = ? AND lease_hash = lig_personal_ocr_object.lease_hash AND lease_until > ?)", "done", "running", b.now())
	var objects []storedObject
	if err := b.db.WithContext(ctx).Where("NOT EXISTS (?)", reference).Order("object_key").Limit(100).Find(&objects).Error; err != nil {
		return err
	}
	for _, object := range objects {
		if err := b.withJob(ctx, object.JobID, func(locked *broker, current *job) error {
			if current != nil && (current.InputKey == object.ObjectKey || (current.State == "done" && current.ResultKey == object.ObjectKey) || (current.State == "running" && current.LeaseHash == object.LeaseHash && current.LeaseUntil.After(b.now()))) {
				return nil
			}
			return locked.removeObject(ctx, object.ObjectKey)
		}); err != nil {
			return err
		}
	}
	return nil
}

// RunCleanup retries terminal material and uncommitted result candidates after
// storage/DB outages and server restarts. It stops with the API server context.
func RunCleanup(ctx context.Context, db *gorm.DB) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		passCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := currentBroker(db).sweep(passCtx)
		cancel()
		if err != nil && ctx.Err() == nil {
			common.Warn("Personal OCR object cleanup will retry")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
