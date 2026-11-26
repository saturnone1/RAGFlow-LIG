package indexstate

import (
	"context"
	"errors"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/entity"
)

func TestMutationDrainProtectsWholeRequestBeforeShadowBuild(t *testing.T) {
	s, kb := fixture(t)
	entered, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- s.WithMutation(t.Context(), []string{kb.ID}, func(ctx context.Context) error {
			close(entered)
			<-release
			return s.WithWrite(ctx, kb.ID, func(context.Context) error { return nil })
		})
	}()
	<-entered
	job := queue(t, s, kb, "new-model")
	if claim, err := s.Claim(t.Context(), job.ID, common.GenerateUUID()); err != nil || claim != nil {
		t.Fatalf("builder crossed live API mutation: %v", err)
	}
	if err := s.WithMutation(t.Context(), []string{kb.ID}, func(context.Context) error { t.Error("new API mutation ran after enqueue"); return nil }); !errors.Is(err, ErrPaused) {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("admitted source request cannot finish: %v", err)
	}
	var live int64
	if err := s.db.Model(&entity.DatasetMutation{}).Count(&live).Error; err != nil || live != 0 {
		t.Fatal("completed API lease was not removed", err)
	}
	if claim, err := s.Claim(t.Context(), job.ID, common.GenerateUUID()); err != nil || claim == nil {
		t.Fatalf("builder did not resume after request: %v", err)
	}
}

func TestExpiredMutationCannotWriteAndDoesNotBlockRecovery(t *testing.T) {
	s, kb := fixture(t)
	err := s.WithMutation(t.Context(), []string{kb.ID}, func(ctx context.Context) error {
		if err := s.db.Model(&entity.DatasetMutation{}).Where("dataset_id = ?", kb.ID).Update("expires_at", time.Now().Add(-time.Minute)).Error; err != nil {
			return err
		}
		return s.WithWrite(ctx, kb.ID, func(context.Context) error { t.Error("expired API writer entered"); return nil })
	})
	if !errors.Is(err, ErrPaused) {
		t.Fatalf("expired writer: %v", err)
	}
	job := queue(t, s, kb, "new-model")
	if claim, err := s.Claim(t.Context(), job.ID, common.GenerateUUID()); err != nil || claim == nil {
		t.Fatalf("expired request blocked recovery: %v", err)
	}
}
