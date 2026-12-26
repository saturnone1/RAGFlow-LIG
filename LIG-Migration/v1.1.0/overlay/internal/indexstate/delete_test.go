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

func TestDeletionAdmissionFencesEnqueueAndListsAllGenerations(t *testing.T) {
	s, kb := fixture(t)
	job := queue(t, s, kb, "discarded")
	if err := s.Cancel(t.Context(), job.ID); err != nil {
		t.Fatal(err)
	}
	var stores []types.DatasetIndexSnapshot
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
		return s.db.Transaction(func(tx *gorm.DB) error {
			var err error
			stores, err = DeletionStores(tx, kb)
			return err
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	var generations []uint64
	for _, store := range stores {
		if store.DatasetID != kb.ID || store.TenantID != kb.TenantID {
			t.Fatalf("store names another dataset: %+v", store)
		}
		generations = append(generations, store.Generation)
	}
	if !reflect.DeepEqual(generations, []uint64{0, 1}) {
		t.Fatalf("generation listing incomplete: %v", generations)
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
