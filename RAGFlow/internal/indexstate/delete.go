package indexstate

import (
	"sort"

	"ragflow/internal/engine/types"
	"ragflow/internal/entity"

	"gorm.io/gorm"
)

// DeletionStores lists every index generation a dataset owns: the one kb
// serves plus the source and target of each embedding migration. A generation
// switch always comes from a migration row, so rows read here cover a kb that
// was loaded just before it. The caller passes its own deletion transaction
// and must call it before the migration rows are removed, because those rows
// are the only record of which generations exist. The returned snapshots name
// the stores to drop after that transaction commits; dropping them needs no
// row lock.
func DeletionStores(tx *gorm.DB, kb *entity.Knowledgebase) ([]types.DatasetIndexSnapshot, error) {
	var jobs []entity.EmbeddingMigration
	if err := tx.Select("source_generation", "target_generation").Where("dataset_id = ?", kb.ID).Find(&jobs).Error; err != nil {
		return nil, err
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
	stores := make([]types.DatasetIndexSnapshot, 0, len(ordered))
	for _, generation := range ordered {
		stores = append(stores, types.DatasetIndexSnapshot{DatasetID: kb.ID, TenantID: kb.TenantID, Generation: generation})
	}
	return stores, nil
}
