package indexstate

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"gorm.io/gorm"
	"ragflow/internal/common"
	"ragflow/internal/engine/types"
	"ragflow/internal/entity"
)

func TestDeletionAdmissionFencesEnqueueAndCleansAllGenerations(t *testing.T) {
	s, kb := fixture(t)
	job := queue(t, s, kb, "discarded")
	if err := s.Cancel(t.Context(), job.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteStores(t.Context(), kb.ID, func(types.DatasetIndexSnapshot) error { t.Error("unadmitted cleanup ran"); return nil }); !errors.Is(err, ErrPaused) {
		t.Fatal(err)
	}
	var generations []uint64
	err := s.WithMutation(WithDatasetDeletion(t.Context()), []string{kb.ID}, func(ctx context.Context) error {
		if err := s.WithMutation(t.Context(), []string{kb.ID}, func(context.Context) error { t.Error("write entered deleting dataset"); return nil }); !errors.Is(err, ErrPaused) {
			t.Fatal(err)
		}
		if err := s.WithWrite(t.Context(), kb.ID, func(context.Context) error { t.Error("worker wrote during deletion"); return nil }); !errors.Is(err, ErrPaused) {
			t.Fatal(err)
		}
		if err := s.AdmitIngestion(t.Context(), s.db, &entity.IngestionTask{DatasetID: kb.ID, ID: "queued", Status: common.CREATED}); !errors.Is(err, ErrPaused) {
			t.Fatal(err)
		}
		if err := s.db.Transaction(func(tx *gorm.DB) error {
			locked, err := lockDataset(ctx, tx, kb.ID)
			if err != nil {
				return err
			}
			_, err = s.EnqueueLocked(ctx, tx, locked, "owner", "new", "new-row")
			return err
		}); !errors.Is(err, ErrPaused) {
			t.Fatalf("model transition entered deletion: %v", err)
		}
		return s.DeleteStores(ctx, kb.ID, func(snapshot types.DatasetIndexSnapshot) error {
			generations = append(generations, snapshot.Generation)
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(generations, []uint64{0, 1}) {
		t.Fatalf("generation cleanup incomplete: %v", generations)
	}
}

func TestDeletionCannotPassActiveDocumentProcessing(t *testing.T) {
	s, kb := fixture(t)
	if err := s.db.Create(&entity.IngestionTask{ID: "running", DatasetID: kb.ID, DocumentID: "public-doc", Status: common.RUNNING}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.WithMutation(WithDatasetDeletion(t.Context()), []string{kb.ID}, func(context.Context) error { t.Error("deletion entered active processing"); return nil }); !errors.Is(err, ErrPaused) {
		t.Fatal(err)
	}
}
