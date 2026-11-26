package indexstate

import (
	"context"
	"errors"

	"ragflow/internal/engine/types"
	"ragflow/internal/entity"
)

// BindDatasetIndexes carries one SQL model/generation snapshot through every
// query embedding and downstream read, including chat and agent branches.
func BindDatasetIndexes(ctx context.Context, datasets ...*entity.Knowledgebase) (context.Context, error) {
	snapshots := make([]types.DatasetIndexSnapshot, 0, len(datasets))
	for _, dataset := range datasets {
		if dataset == nil {
			return nil, errors.New("cannot bind a missing dataset index")
		}
		snapshot := types.DatasetIndexSnapshot{DatasetID: dataset.ID, TenantID: dataset.TenantID,
			Generation: dataset.IndexGeneration, EmbeddingID: dataset.EmbdID}
		if dataset.TenantEmbdID != nil {
			snapshot.TenantEmbeddingID = *dataset.TenantEmbdID
		}
		snapshots = append(snapshots, snapshot)
	}
	return types.WithDatasetIndexSnapshots(ctx, snapshots...)
}
