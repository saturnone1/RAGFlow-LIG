package clientocr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/storage"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type device struct {
	ID         string    `gorm:"column:id;size:32;primaryKey" json:"id"`
	OwnerID    string    `gorm:"size:32;not null;uniqueIndex:lig_ocr_client_owner_engine" json:"-"`
	Engine     string    `gorm:"size:32;not null;uniqueIndex:lig_ocr_client_owner_engine" json:"engine"`
	InstanceID string    `gorm:"size:32;not null" json:"-"`
	Name       string    `gorm:"size:128;not null" json:"name"`
	Ready      bool      `gorm:"not null" json:"ready"`
	LastSeen   time.Time `gorm:"not null" json:"last_seen"`
}

func (device) TableName() string { return "lig_personal_ocr_client" }

type job struct {
	ID         string    `gorm:"size:64;primaryKey"`
	OwnerID    string    `gorm:"size:32;not null;index:lig_ocr_queue,priority:1"`
	Engine     string    `gorm:"size:32;not null;index:lig_ocr_queue,priority:2"`
	DocumentID string    `gorm:"size:32;not null;index"`
	TaskID     string    `gorm:"size:32;not null;index"`
	RunID      string    `gorm:"size:32;not null"`
	State      string    `gorm:"size:16;not null;index:lig_ocr_queue,priority:3"`
	PageCount  int       `gorm:"not null"`
	InputKey   string    `gorm:"size:256;not null"`
	ResultKey  string    `gorm:"size:256;not null"`
	ResultHash string    `gorm:"size:64;not null"`
	InstanceID string    `gorm:"size:32;not null"`
	LeaseHash  string    `gorm:"size:64;not null"`
	LeaseUntil time.Time `gorm:"not null"`
	Failure    string    `gorm:"size:32;not null"`
	CreatedAt  time.Time `gorm:"not null;index:lig_ocr_queue,priority:4"`
	UpdatedAt  time.Time `gorm:"not null"`
}

func (job) TableName() string { return "lig_personal_ocr_job" }

type objectStore interface {
	Put(context.Context, string, string, []byte, ...string) error
	Get(context.Context, string, string, ...string) ([]byte, error)
	Remove(context.Context, string, string, ...string) error
}

type broker struct {
	db    *gorm.DB
	store objectStore
	now   func() time.Time
}

func currentBroker(db *gorm.DB) *broker {
	return &broker{db: db, store: storage.GetStorageFactory().GetStorage(), now: func() time.Time { return time.Now().UTC() }}
}

func (b *broker) live(ctx context.Context, row job) error {
	var doc entity.Document
	if err := b.db.WithContext(ctx).Select("id", "created_by", "status").Where("id = ?", row.DocumentID).Take(&doc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errInactive
		}
		return err
	}
	if doc.CreatedBy != row.OwnerID || doc.Status == nil || *doc.Status != string(entity.StatusValid) {
		return errInactive
	}
	var task entity.IngestionTask
	if err := b.db.WithContext(ctx).Select("id", "document_id", "pipeline_log_id", "status").Where("id = ? AND document_id = ?", row.TaskID, row.DocumentID).Take(&task).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errInactive
		}
		return err
	}
	if task.PipelineLogID == nil || *task.PipelineLogID != row.RunID || (task.Status != common.CREATED && task.Status != common.RUNNING) {
		return errInactive
	}
	return nil
}

// Parse stages a page window or returns its durable result. It never calls a PC
// or waits in a worker for the PC to finish. loadPDF is evaluated only while
// staging input; queued/running/completed retries do not rebuild page windows.
func Parse(ctx context.Context, db *gorm.DB, documentID, taskID, engine string, loadPDF func(context.Context) ([]byte, error), sourceID string, pageCount int) (*Result, error) {
	return currentBroker(db).parse(ctx, documentID, taskID, engine, loadPDF, sourceID, pageCount)
}

func (b *broker) parse(ctx context.Context, documentID, taskID, engine string, loadPDF func(context.Context) ([]byte, error), sourceID string, pageCount int) (*Result, error) {
	if b.db == nil || documentID == "" || taskID == "" || sourceID == "" || !validEngine(engine) || pageCount < 1 {
		return nil, errors.New("personal OCR requires a document and its active ingestion run")
	}
	if b.store == nil {
		return nil, fmt.Errorf("%w: shared OCR storage is unavailable", ErrPending)
	}
	var doc entity.Document
	if err := b.db.WithContext(ctx).Select("id", "created_by").Where("id = ?", documentID).Take(&doc).Error; err != nil {
		return nil, errors.New("personal OCR source document is unavailable")
	}
	var task entity.IngestionTask
	if err := b.db.WithContext(ctx).Where("id = ? AND document_id = ?", taskID, documentID).Take(&task).Error; err != nil || task.PipelineLogID == nil {
		return nil, errInactive
	}
	row := job{OwnerID: doc.CreatedBy, DocumentID: documentID, TaskID: taskID, RunID: *task.PipelineLogID, Engine: engine, PageCount: pageCount}
	if err := b.live(ctx, row); err != nil {
		return nil, err
	}
	identity, _ := json.Marshal([]string{row.OwnerID, engine, documentID, taskID, row.RunID, sourceID})
	row.ID = digest(string(identity))
	var existing job
	err := b.db.WithContext(ctx).Where("id = ?", row.ID).Take(&existing).Error
	if err == nil {
		if existing.State == "staging" {
			return b.stageInput(ctx, existing, loadPDF)
		}
		return b.result(ctx, existing)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	row.InputKey = row.ID + "/input.pdf"
	row.State, row.CreatedAt, row.UpdatedAt = "staging", b.now(), b.now()
	row.LeaseUntil = time.Unix(0, 0).UTC()
	created := b.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).Create(&row)
	if created.Error != nil {
		return nil, created.Error
	}
	if err := b.db.WithContext(ctx).Where("id = ?", row.ID).Take(&existing).Error; err != nil {
		return nil, err
	}
	if existing.State == "staging" {
		return b.stageInput(ctx, existing, loadPDF)
	}
	return b.result(ctx, existing)
}

func (b *broker) stageInput(ctx context.Context, row job, loadPDF func(context.Context) ([]byte, error)) (*Result, error) {
	// The durable row owns this key before I/O begins. A crash during upload
	// leaves a recoverable staging row, never a silently lost queue entry.
	if loadPDF == nil {
		return nil, errors.New("personal OCR input loader is missing")
	}
	pdf, err := loadPDF(ctx)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(pdf) == 0 {
		return nil, errors.New("personal OCR input is empty")
	}
	if err := b.trackObject(ctx, row, row.InputKey, ""); err != nil {
		return nil, err
	}
	err = b.withJob(ctx, row.ID, func(locked *broker, current *job) error {
		if current == nil {
			return errInactive
		}
		if err := locked.live(ctx, *current); err != nil {
			return err
		}
		if current.State != "staging" {
			return nil
		}
		if err := locked.store.Put(ctx, jobBucket, current.InputKey, pdf); err != nil {
			return fmt.Errorf("%w: shared OCR input storage is unavailable", ErrPending)
		}
		updated := locked.runOperation(ctx, *current).Where("state = ?", "staging").Updates(map[string]any{"state": "queued", "updated_at": b.now()})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return errInactive
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var current job
	if err := b.db.WithContext(ctx).Where("id = ?", row.ID).Take(&current).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errInactive
		}
		return nil, err
	}
	if err := b.live(ctx, current); errors.Is(err, errInactive) {
		_ = b.remove(context.WithoutCancel(ctx), current)
		return nil, errInactive
	} else if err != nil {
		return nil, err
	}
	return b.result(ctx, current)
}

func (b *broker) result(ctx context.Context, row job) (*Result, error) {
	switch row.State {
	case "done":
		data, err := b.store.Get(ctx, jobBucket, row.ResultKey)
		if err != nil {
			return nil, fmt.Errorf("%w: shared OCR result storage is unavailable", ErrPending)
		}
		var result Result
		if digestBytes(data) != row.ResultHash || json.Unmarshal(data, &result) != nil {
			return nil, errInvalidResult
		}
		if err := ValidateResult(&result, row.PageCount); err != nil {
			return nil, err
		}
		return &result, nil
	case "failed":
		return nil, fmt.Errorf("personal OCR failed (%s); check the owner's client", row.Failure)
	case "cancelled":
		return nil, errInactive
	default:
		return nil, ErrPending
	}
}

func (b *broker) remove(ctx context.Context, row job) error {
	return b.withJob(ctx, row.ID, func(locked *broker, current *job) error {
		if current == nil {
			return nil
		}
		if err := locked.live(ctx, *current); !errors.Is(err, errInactive) {
			return err
		}
		return locked.removeObjects(ctx, *current)
	})
}

// CleanupTask removes staged OCR material after a run is terminal. Live runs,
// including a superseding run with the same task ID, are retained.
func CleanupTask(ctx context.Context, db *gorm.DB, taskID string) error {
	b := currentBroker(db)
	return b.cleanupTask(ctx, taskID)
}

func (b *broker) cleanupTask(ctx context.Context, taskID string) error {
	if b.db == nil || b.store == nil {
		return nil
	}
	var rows []job
	if err := b.db.WithContext(ctx).Where("task_id = ?", taskID).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if err := b.live(ctx, row); errors.Is(err, errInactive) {
			if err := b.remove(ctx, row); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}
