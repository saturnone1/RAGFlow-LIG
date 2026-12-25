package infinity

import (
	"context"
	"errors"
	"ragflow/internal/engine/types"
)

// DropDatasetStores removes serving, retired and cancelled candidate stores
// during an explicitly admitted dataset deletion, including empty datasets.
func (e *Engine) DropDatasetStores(ctx context.Context, baseName, datasetID string) error {
	if e.indexes == nil {
		return errors.New("dataset deletion requires relational index state")
	}
	return e.indexes.DeleteStores(ctx, datasetID, func(snapshot types.DatasetIndexSnapshot) error {
		if baseName != "ragflow_"+snapshot.TenantID {
			return errors.New("dataset deletion tenant mismatch")
		}
		return e.dropTable(ctx, snapshot.ChunkTableName())
	})
}
