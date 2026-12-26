package indexstate

import (
	"context"
	"sort"

	"ragflow/internal/engine/types"
	"ragflow/internal/entity"

	"gorm.io/gorm"
)

// DeleteStores permits all generations only inside an admitted dataset deletion.
// It cannot be used by a builder or an ordinary chunk-edit request.
func (s *Store) DeleteStores(ctx context.Context, datasetID string, drop func(types.DatasetIndexSnapshot) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		kb, err := lockDataset(ctx, tx, datasetID)
		if err != nil {
			return err
		}
		valid, err := liveMutation(ctx, tx, kb, s.now())
		if err != nil {
			return err
		}
		scope, _ := ctx.Value(mutationKey{}).(mutationScope)
		var deleting int64
		if err := tx.Model(&entity.DatasetMutation{}).Where("id = ? AND deleting = ?", scope[datasetID], true).Count(&deleting).Error; err != nil {
			return err
		}
		if !valid || deleting != 1 {
			return ErrPaused
		}
		var jobs []entity.EmbeddingMigration
		if err := tx.Select("source_generation", "target_generation").Where("dataset_id = ?", datasetID).Find(&jobs).Error; err != nil {
			return err
		}
		generations := map[uint64]bool{kb.IndexGeneration: true}
		for _, job := range jobs {
			generations[job.SourceGeneration] = true
			generations[job.TargetGeneration] = true
		}
		ordered := make([]uint64, 0, len(generations))
		for generation := range generations {
			ordered = append(ordered, generation)
		}
		sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
		for _, generation := range ordered {
			bound := snapshot(kb)
			bound.Generation = generation
			if err := drop(bound); err != nil {
				return err
			}
		}
		return nil
	})
}
