package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"ragflow/internal/dao"
	"ragflow/internal/engine"
	"ragflow/internal/engine/infinity"
	"ragflow/internal/engine/types"
	"ragflow/internal/entity"
)

// orphanTableStore is the part of the Infinity engine the pruning pass needs.
type orphanTableStore interface {
	ListDatasetTables(context.Context) ([]types.DatasetIndexSnapshot, error)
	DropDatasetTable(context.Context, types.DatasetIndexSnapshot) error
}

// datasetExists reports whether any row, valid or not, still names the dataset.
type datasetExists func(ctx context.Context, datasetID string) (bool, error)

// pruneOrphanChunkTables lists Infinity chunk tables whose dataset id has no
// knowledgebase row. It only reports them unless drop is true. Existence is
// checked again immediately before each drop, so a dataset created after the
// listing is never touched.
func pruneOrphanChunkTables(ctx context.Context, store orphanTableStore, exists datasetExists, drop bool, out io.Writer) error {
	tables, err := store.ListDatasetTables(ctx)
	if err != nil {
		return err
	}
	orphans := 0
	var failures []error
	for _, table := range tables {
		present, err := exists(ctx, table.DatasetID)
		if err != nil {
			return fmt.Errorf("check dataset %s: %w", table.DatasetID, err)
		}
		if present {
			continue
		}
		orphans++
		if !drop {
			fmt.Fprintf(out, "orphan\t%s\n", table.ChunkTableName())
			continue
		}
		if err := store.DropDatasetTable(ctx, table); err != nil {
			failures = append(failures, err)
			fmt.Fprintf(out, "failed\t%s\t%v\n", table.ChunkTableName(), err)
			continue
		}
		fmt.Fprintf(out, "dropped\t%s\n", table.ChunkTableName())
	}
	if drop {
		fmt.Fprintf(out, "orphan tables dropped: %d of %d\n", orphans-len(failures), orphans)
	} else {
		fmt.Fprintf(out, "orphan tables: %d (dry run; rerun with --delete-orphan-chunk-tables to drop them)\n", orphans)
	}
	return errors.Join(failures...)
}

// runPruneOrphanChunkTables wires the pruning pass to the running configuration.
func runPruneOrphanChunkTables(ctx context.Context, drop bool, out io.Writer) error {
	infinityEngine, ok := engine.Get().(*infinity.Engine)
	if !ok {
		return errors.New("orphan chunk table pruning requires the Infinity document engine")
	}
	exists := func(ctx context.Context, datasetID string) (bool, error) {
		var count int64
		err := dao.DB.WithContext(ctx).Unscoped().Model(&entity.Knowledgebase{}).Where("id = ?", datasetID).Count(&count).Error
		return count > 0, err
	}
	return pruneOrphanChunkTables(ctx, infinityEngine, exists, drop, out)
}
