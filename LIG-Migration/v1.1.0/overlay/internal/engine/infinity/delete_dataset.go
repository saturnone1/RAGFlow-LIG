package infinity

import (
	"context"
	"errors"
	"fmt"

	"ragflow/internal/engine/types"
)

// DropDatasetStores removes the serving, retired and cancelled candidate stores
// that a deleted dataset owned. The stores come from the deletion transaction's
// plan, so no relational row is read or locked here: the dataset row is already
// gone when this runs. Every store is attempted and failures are joined.
func (e *Engine) DropDatasetStores(ctx context.Context, baseName string, stores []types.DatasetIndexSnapshot) error {
	var failures []error
	for _, store := range stores {
		if baseName != "ragflow_"+store.TenantID {
			failures = append(failures, errors.New("dataset deletion tenant mismatch"))
			continue
		}
		if err := e.dropTable(ctx, store.ChunkTableName()); err != nil {
			failures = append(failures, fmt.Errorf("drop %s: %w", store.ChunkTableName(), err))
		}
	}
	return errors.Join(failures...)
}
