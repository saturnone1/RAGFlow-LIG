package dao

import (
	"errors"
	"testing"

	"ragflow/internal/entity"
	"ragflow/internal/indexstate"
)

func TestServingEmbeddingIdentityCannotBeMutated(t *testing.T) {
	for name, updates := range map[string]map[string]any{
		"rename":    {"model_name": "other-model"},
		"dimension": {"extra": `{"dimension":12}`},
		"disable":   {"status": "inactive"},
		"type":      {"model_type": int(entity.ModelTypeChat)},
	} {
		t.Run(name, func(t *testing.T) {
			db := setupTenantModelDAOTestDB(t)
			model := entity.TenantModel{ID: "serving-model", ProviderID: "provider", InstanceID: "instance", ModelName: "embedding", ModelType: int(entity.ModelTypeEmbedding), Status: "active", Extra: `{"dimension":8}`}
			seedTenantModel(t, db, &model)
			valid := string(entity.StatusValid)
			if err := db.Create(&entity.Knowledgebase{ID: "dataset", TenantID: "tenant", TenantEmbdID: &model.ID, EmbdID: model.ID, Status: &valid}).Error; err != nil {
				t.Fatal(err)
			}
			err := NewTenantModelDAO().UpdateByID(t.Context(), db, model.ID, updates)
			if !errors.Is(err, indexstate.ErrModelBusy) {
				t.Fatalf("identity change allowed: %v", err)
			}
			var after entity.TenantModel
			if err := db.First(&after, "id = ?", model.ID).Error; err != nil {
				t.Fatal(err)
			}
			if after.ModelName != model.ModelName || after.Extra != model.Extra || after.Status != model.Status || after.ModelType != model.ModelType {
				t.Fatal("rejected identity change partially committed")
			}
		})
	}
}

func TestServingEmbeddingAllowsBatchTuning(t *testing.T) {
	db := setupTenantModelDAOTestDB(t)
	model := entity.TenantModel{ID: "serving-model", ModelType: int(entity.ModelTypeEmbedding), Status: "active", Extra: `{"dimension":8,"batch_size":1}`}
	seedTenantModel(t, db, &model)
	valid := string(entity.StatusValid)
	if err := db.Create(&entity.Knowledgebase{ID: "dataset", TenantID: "tenant", TenantEmbdID: &model.ID, Status: &valid}).Error; err != nil {
		t.Fatal(err)
	}
	if err := NewTenantModelDAO().UpdateByID(t.Context(), db, model.ID, map[string]any{"extra": `{"dimension":8,"batch_size":4}`}); err != nil {
		t.Fatalf("batch tuning rejected: %v", err)
	}
}
