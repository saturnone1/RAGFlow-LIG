package infinity

import (
	"context"
	"testing"

	"ragflow/internal/engine/types"
)

func TestBoundChunkTableDoesNotChangeOtherStores(t *testing.T) {
	ctx, err := types.WithDatasetIndexSnapshots(context.Background(), types.DatasetIndexSnapshot{
		DatasetID: "dataset", TenantID: "owner", Generation: 2, EmbeddingID: "new-model",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ base, dataset, want string }{
		{"ragflow_owner", "dataset", "ragflow_owner_g2_dataset"},
		{"ragflow_other", "dataset", "ragflow_other_dataset"},
		{"ragflow_owner", "unrelated", "ragflow_owner_unrelated"},
		{"skill_owner", "skill", "skill_owner"},
		{"memory_owner", "dataset", "memory_owner_dataset"},
	} {
		if got := resolveChunkTableName(ctx, test.base, test.dataset); got != test.want {
			t.Errorf("%s/%s = %q, want %q", test.base, test.dataset, got, test.want)
		}
	}
}
