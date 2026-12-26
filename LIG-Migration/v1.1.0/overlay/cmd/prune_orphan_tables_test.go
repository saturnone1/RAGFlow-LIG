package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"ragflow/internal/engine/types"
)

type fakeOrphanStore struct {
	tables  []types.DatasetIndexSnapshot
	dropped []string
}

func (s *fakeOrphanStore) ListDatasetTables(context.Context) ([]types.DatasetIndexSnapshot, error) {
	return s.tables, nil
}

func (s *fakeOrphanStore) DropDatasetTable(_ context.Context, table types.DatasetIndexSnapshot) error {
	s.dropped = append(s.dropped, table.ChunkTableName())
	return nil
}

func TestPruneOrphanChunkTablesDryRunDropsNothingAndSkipsLiveDatasets(t *testing.T) {
	live := strings.Repeat("a", 32)
	gone := strings.Repeat("b", 32)
	tenant := strings.Repeat("c", 32)
	store := &fakeOrphanStore{tables: []types.DatasetIndexSnapshot{
		{TenantID: tenant, DatasetID: live},
		{TenantID: tenant, DatasetID: gone},
		{TenantID: tenant, DatasetID: gone, Generation: 3},
	}}
	exists := func(_ context.Context, id string) (bool, error) { return id == live, nil }

	var out bytes.Buffer
	if err := pruneOrphanChunkTables(t.Context(), store, exists, false, &out); err != nil {
		t.Fatal(err)
	}
	if len(store.dropped) != 0 {
		t.Fatalf("dry run dropped %v", store.dropped)
	}
	if got := strings.Count(out.String(), "orphan\t"); got != 2 || strings.Contains(out.String(), live) {
		t.Fatalf("dry run listing wrong:\n%s", out.String())
	}

	out.Reset()
	if err := pruneOrphanChunkTables(t.Context(), store, exists, true, &out); err != nil {
		t.Fatal(err)
	}
	if len(store.dropped) != 2 {
		t.Fatalf("dropped %v, want the two orphan tables only", store.dropped)
	}
	for _, name := range store.dropped {
		if strings.Contains(name, live) {
			t.Fatalf("live dataset table dropped: %s", name)
		}
	}
}
