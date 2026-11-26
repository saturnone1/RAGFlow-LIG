package indexstate

import (
	"context"
	"ragflow/internal/engine/types"
	"ragflow/internal/entity"
	"testing"
)

func TestDatasetIndexBindingCopiesPersistedModelAndGeneration(t *testing.T) {
	modelID := "owner-model"
	dataset := &entity.Knowledgebase{ID: "dataset", TenantID: "owner", EmbdID: "old-name", TenantEmbdID: &modelID, IndexGeneration: 4}
	ctx, err := BindDatasetIndexes(context.Background(), dataset)
	if err != nil {
		t.Fatal(err)
	}
	modelID, dataset.EmbdID, dataset.IndexGeneration = "next-model", "next-name", 5
	bound, ok := types.DatasetIndexFromContext(ctx, dataset.ID)
	if !ok || bound.Generation != 4 || bound.EmbeddingID != "old-name" || bound.TenantEmbeddingID != "owner-model" {
		t.Fatal("SQL reload changed in-flight model/index pair")
	}
	if _, err := BindDatasetIndexes(context.Background(), nil); err == nil {
		t.Fatal("missing dataset accepted")
	}
}
