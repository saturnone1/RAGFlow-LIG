package infinity

import (
	"context"
	"errors"
	"strings"

	"ragflow/internal/engine/types"
	"ragflow/internal/indexstate"
)

// ConfigureDatasetIndexes binds the application's relational index state once
// at bootstrap. Direct SDK engines can still own stores without a RAGFlow DB.
func (e *Engine) ConfigureDatasetIndexes(ctx context.Context, state *indexstate.Store) error {
	if state == nil {
		return errors.New("dataset index state is required")
	}
	if err := state.CheckSchema(ctx); err != nil {
		return err
	}
	e.indexes = state
	return nil
}

func isDatasetStore(baseName, datasetID string) bool {
	return datasetID != "" && datasetID != "skill" && strings.HasPrefix(baseName, "ragflow_") && !strings.HasPrefix(baseName, "ragflow_doc_meta_")
}

func (e *Engine) readIndexContext(ctx context.Context, baseName string, datasetIDs ...string) (context.Context, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if e.indexes == nil {
		return ctx, nil
	}
	for _, id := range datasetIDs {
		if !isDatasetStore(baseName, id) {
			continue
		}
		var err error
		ctx, err = e.indexes.ReadContext(ctx, baseName, id)
		if err != nil {
			return nil, err
		}
	}
	return ctx, nil
}

func (e *Engine) withIndexWrite(ctx context.Context, baseName, datasetID string, apply func(context.Context) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if e.indexes == nil || !isDatasetStore(baseName, datasetID) {
		return apply(ctx)
	}
	return e.indexes.WithWrite(ctx, datasetID, apply)
}

func indexWriteResult[T any](e *Engine, ctx context.Context, baseName, datasetID string, apply func(context.Context) (T, error)) (T, error) {
	var result T
	err := e.withIndexWrite(ctx, baseName, datasetID, func(bound context.Context) error {
		var err error
		result, err = apply(bound)
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}

// resolveChunkTableName keeps every read/write of a bound request on one
// physical generation. Skill/memory stores and unrelated tenant prefixes are
// not dataset-generation aliases.
func resolveChunkTableName(ctx context.Context, baseName, datasetID string) string {
	if datasetID == "skill" || isMemoryIndexName(baseName) {
		return buildChunkTableName(baseName, datasetID)
	}
	if snapshot, ok := types.DatasetIndexFromContext(ctx, datasetID); ok && baseName == "ragflow_"+snapshot.TenantID {
		return snapshot.ChunkTableName()
	}
	return buildChunkTableName(baseName, datasetID)
}
