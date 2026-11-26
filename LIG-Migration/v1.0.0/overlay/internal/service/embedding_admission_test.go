package service

import (
	"errors"
	"testing"

	"gorm.io/gorm"
	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/indexstate"
)

func TestIngestionAdmissionPausesNewWorkAndDrainsCapturedRuns(t *testing.T) {
	db := setupServiceTestDB(t)
	pushServiceDB(t, db)
	insertTestKB(t, "kb-1", "tenant-1", 2, 0, 0)
	insertTestDoc(t, "doc-new", "kb-1", 0, 0)
	insertTestDoc(t, "doc-running", "kb-1", 0, 0)
	insertTestIngestionTaskWithStatus(t, "new", "user-1", "doc-new", "kb-1", common.CREATED)
	insertTestIngestionTaskWithStatus(t, "running", "user-1", "doc-running", "kb-1", common.RUNNING)
	indexes := indexstate.New(db)
	if err := db.AutoMigrate(&entity.TenantModel{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.TenantModel{ID: "new-model-row", ModelName: "new-model", ModelType: int(entity.ModelTypeEmbedding), Extra: "{}"}).Error; err != nil {
		t.Fatal(err)
	}
	var job *entity.EmbeddingMigration
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := indexes.LockDataset(t.Context(), tx, "kb-1"); err != nil {
			return err
		}
		var kb entity.Knowledgebase
		if err := tx.Take(&kb, "id = ?", "kb-1").Error; err != nil {
			return err
		}
		var err error
		job, err = indexes.EnqueueLocked(t.Context(), tx, &kb, "user-1", "new-model", "new-model-row")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	svc := NewIngestionTaskService()
	if _, err := svc.TransitionTaskToRunning(t.Context(), "new"); !errors.Is(err, indexstate.ErrPaused) {
		t.Fatalf("new work not paused: %v", err)
	}
	var queued entity.IngestionTask
	if err := db.Take(&queued, "id = ?", "new").Error; err != nil {
		t.Fatal(err)
	}
	if queued.Status != common.CREATED {
		t.Fatalf("pause changed state to %s", queued.Status)
	}
	if task, err := svc.TransitionTaskToRunning(t.Context(), "running"); err != nil || task.Status != common.RUNNING {
		t.Fatalf("captured run cannot drain: %+v, %v", task, err)
	}
	if err := indexes.Cancel(t.Context(), job.ID); err != nil {
		t.Fatal(err)
	}
	if task, err := svc.TransitionTaskToRunning(t.Context(), "new"); err != nil || task.Status != common.RUNNING {
		t.Fatalf("queued work did not resume: %+v, %v", task, err)
	}
}
