package infinity

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"

	"ragflow/internal/engine/types"
)

// datasetTableName matches only the per-dataset chunk tables written by
// DatasetIndexSnapshot.ChunkTableName: ragflow_<tenant>[_g<hex generation>]_<dataset>
// with 32-hex tenant and dataset ids. Tenant-level base tables and metadata
// tables never match, so a listing built on it cannot name them.
var datasetTableName = regexp.MustCompile(`^ragflow_([0-9a-f]{32})(?:_g([0-9a-f]+))?_([0-9a-f]{32})$`)

// ListDatasetTables returns every per-dataset chunk table in the database.
func (e *Engine) ListDatasetTables(ctx context.Context) ([]types.DatasetIndexSnapshot, error) {
	db, release, err := e.client.checkoutDatabase(ctx, "dataset_tables.go")
	if err != nil {
		return nil, fmt.Errorf("failed to get database: %w", err)
	}
	defer release()
	response, err := db.ListTables()
	if err != nil {
		return nil, fmt.Errorf("failed to list tables: %w", err)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		return nil, err
	}
	var listing struct {
		TableNames []string `json:"table_names"`
	}
	if err := json.Unmarshal(encoded, &listing); err != nil {
		return nil, err
	}
	var tables []types.DatasetIndexSnapshot
	for _, name := range listing.TableNames {
		if table, ok := parseDatasetTable(name); ok {
			tables = append(tables, table)
		}
	}
	return tables, nil
}

// DropDatasetTable drops one table found by ListDatasetTables.
func (e *Engine) DropDatasetTable(ctx context.Context, table types.DatasetIndexSnapshot) error {
	if _, ok := parseDatasetTable(table.ChunkTableName()); !ok {
		return fmt.Errorf("refusing to drop %q: not a dataset chunk table", table.ChunkTableName())
	}
	return e.dropTable(ctx, table.ChunkTableName())
}

func parseDatasetTable(name string) (types.DatasetIndexSnapshot, bool) {
	match := datasetTableName.FindStringSubmatch(name)
	if match == nil {
		return types.DatasetIndexSnapshot{}, false
	}
	table := types.DatasetIndexSnapshot{TenantID: match[1], DatasetID: match[3]}
	if match[2] != "" {
		generation, err := strconv.ParseUint(match[2], 16, 64)
		if err != nil || generation == 0 {
			return types.DatasetIndexSnapshot{}, false
		}
		table.Generation = generation
	}
	return table, true
}
