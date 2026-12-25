package task

import (
	"context"
	"testing"

	"ragflow/internal/engine/types"
	"ragflow/internal/entity/models"
)

func TestEmbedderResolverKeepsBoundIndexModel(t *testing.T) {
	for _, modelID := range []string{"", "model-row-source"} {
		t.Run(modelID, func(t *testing.T) {
			ctx, err := types.WithDatasetIndexSnapshots(t.Context(), types.DatasetIndexSnapshot{
				DatasetID: "dataset", TenantID: "tenant", Generation: 7,
				EmbeddingID: "source-embedding", TenantEmbeddingID: modelID,
			})
			if err != nil {
				t.Fatal(err)
			}
			want := modelID
			if want == "" {
				want = "source-embedding"
			}
			resolver := newEmbedderResolver(
				func(context.Context, string) (string, error) {
					t.Fatal("bound request must not reread a potentially switched model")
					return "", nil
				},
				func(_ context.Context, tenant, model string) (*models.EmbeddingModel, error) {
					if tenant != "tenant" || model != want {
						t.Fatalf("mixed model/index: %s/%s", tenant, model)
					}
					return makeEmbeddingModelForResolver(), nil
				},
			)
			if _, key, err := resolver(ctx, "tenant", "dataset"); err != nil || key != want {
				t.Fatalf("resolve: %q, %v", key, err)
			}
			if _, _, err := resolver(ctx, "other-tenant", "dataset"); err == nil {
				t.Fatal("accepted a cross-tenant bound model")
			}
		})
	}
}
