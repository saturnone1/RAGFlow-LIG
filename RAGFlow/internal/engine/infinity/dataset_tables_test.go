package infinity

import "testing"

func TestParseDatasetTableOnlyAcceptsDatasetChunkTables(t *testing.T) {
	tenant := "0123456789abcdef0123456789abcdef"
	dataset := "fedcba9876543210fedcba9876543210"
	for name, want := range map[string]uint64{
		"ragflow_" + tenant + "_" + dataset:        0,
		"ragflow_" + tenant + "_g2a_" + dataset:    0x2a,
		"ragflow_" + tenant + "_g10_" + dataset:    0x10,
	} {
		table, ok := parseDatasetTable(name)
		if !ok || table.TenantID != tenant || table.DatasetID != dataset || table.Generation != want {
			t.Fatalf("%s parsed as %+v ok=%v", name, table, ok)
		}
		if table.ChunkTableName() != name {
			t.Fatalf("round trip %s -> %s", name, table.ChunkTableName())
		}
	}
	for _, name := range []string{
		"ragflow_" + tenant,
		"ragflow_doc_meta_" + tenant,
		"ragflow_" + tenant + "_g0_" + dataset,
		"ragflow_" + tenant + "_" + dataset + "x",
		"ragflow_tenant-1_" + dataset,
		"other_" + tenant + "_" + dataset,
	} {
		if table, ok := parseDatasetTable(name); ok {
			t.Fatalf("%s accepted as %+v", name, table)
		}
	}
}
