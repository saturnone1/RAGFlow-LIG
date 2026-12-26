package indexstate

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
	"ragflow/internal/entity"

	"gorm.io/gorm"
)

type mutationKey struct{}
type mutationScope map[string]string
type deletionKey struct{}

func WithDatasetDeletion(ctx context.Context) context.Context {
	return context.WithValue(ctx, deletionKey{}, true)
}

// WithMutation admits an entire API mutation before any SQL/object-store side
// effect. Admission and enqueue share the dataset lock; captured requests drain
// before the shadow build starts. The lease is internal and automatic.
func (s *Store) WithMutation(ctx context.Context, datasetIDs []string, apply func(context.Context) error) error {
	ids := append([]string(nil), datasetIDs...)
	sort.Strings(ids)
	bindings := make([]types.DatasetIndexSnapshot, 0, len(ids))
	scope := make(mutationScope)
	var leases []string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, id := range ids {
			if id == "" {
				return errors.New("missing mutation dataset")
			}
		}
		locked := map[string]*entity.Knowledgebase{}
		if len(ids) > 0 {
			var err error
			if locked, err = lockDatasets(ctx, tx, ids); err != nil {
				return err
			}
		}
		for _, id := range ids {
			if _, exists := scope[id]; exists {
				continue
			}
			kb := locked[id]
			job, err := active(ctx, tx, id)
			if err != nil {
				return err
			}
			if job != nil {
				return ErrPaused
			}
			deleting, _ := ctx.Value(deletionKey{}).(bool)
			var busy int64
			query := tx.Model(&entity.DatasetMutation{}).Where("dataset_id = ? AND expires_at > ?", id, s.now())
			if !deleting {
				query = query.Where("deleting = ?", true)
			}
			if err := query.Count(&busy).Error; err != nil {
				return err
			}
			if busy != 0 {
				return ErrPaused
			}
			if deleting {
				if err := tx.Model(&entity.IngestionTask{}).Where("dataset_id = ? AND status IN ?", id, []string{common.RUNNING, common.STOPPING}).Count(&busy).Error; err != nil {
					return err
				}
				if busy != 0 {
					return ErrPaused
				}
			}
			lease := entity.DatasetMutation{ID: common.GenerateUUID(), DatasetID: id, Generation: kb.IndexGeneration, Deleting: deleting, ExpiresAt: s.now().Add(leaseTime)}
			if err := tx.Create(&lease).Error; err != nil {
				return err
			}
			scope[id] = lease.ID
			leases = append(leases, lease.ID)
			bindings = append(bindings, snapshot(kb))
		}
		return nil
	})
	if err != nil {
		return err
	}
	bound, err := types.WithDatasetIndexSnapshots(ctx, bindings...)
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = s.db.WithContext(cleanup).Where("id IN ?", leases).Delete(&entity.DatasetMutation{}).Error
		return err
	}
	bound, cancel := context.WithCancel(context.WithValue(bound, mutationKey{}, scope))
	defer cancel()
	done := make(chan struct{})
	var group sync.WaitGroup
	group.Go(func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-bound.Done():
				return
			case <-ticker.C:
				result := s.db.WithContext(bound).Model(&entity.DatasetMutation{}).Where("id IN ? AND expires_at > ?", leases, s.now()).Update("expires_at", s.now().Add(leaseTime))
				if result.Error != nil || result.RowsAffected != int64(len(leases)) {
					cancel()
					return
				}
			}
		}
	})
	defer func() {
		close(done)
		cancel()
		group.Wait()
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer stop()
		_ = s.db.WithContext(cleanup).Where("id IN ?", leases).Delete(&entity.DatasetMutation{}).Error
	}()
	return apply(bound)
}

func liveMutation(ctx context.Context, tx *gorm.DB, kb *entity.Knowledgebase, now time.Time) (bool, error) {
	scope, _ := ctx.Value(mutationKey{}).(mutationScope)
	id := scope[kb.ID]
	if id == "" {
		return false, nil
	}
	var count int64
	err := tx.WithContext(ctx).Model(&entity.DatasetMutation{}).Where("id = ? AND dataset_id = ? AND generation = ? AND expires_at > ?", id, kb.ID, kb.IndexGeneration, now).Count(&count).Error
	if err != nil {
		return false, err
	}
	if count != 1 {
		return false, ErrPaused
	}
	return true, nil
}
