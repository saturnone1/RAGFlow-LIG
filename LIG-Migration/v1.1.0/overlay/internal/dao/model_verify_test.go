package dao

import (
	"testing"

	"ragflow/internal/entity"
)

func TestVerificationDoesNotChangeEmbeddingIdentity(t *testing.T) {
	empty := entity.TenantModel{ModelType: int(entity.ModelTypeEmbedding)}
	if changesEmbeddingIdentity(empty, map[string]any{"extra": `{"verify":"success"}`}) {
		t.Fatal("verification failed for a model without optional metadata")
	}
	model := entity.TenantModel{ModelType: int(entity.ModelTypeEmbedding), Extra: `{"dimension":4096}`}
	if changesEmbeddingIdentity(model, map[string]any{"extra": `{"dimension":4096,"verify":"success"}`}) {
		t.Fatal("verification metadata incorrectly treated as an embedding identity change")
	}
	if !changesEmbeddingIdentity(model, map[string]any{"extra": `{"dimension":1024,"verify":"success"}`}) {
		t.Fatal("dimension change incorrectly allowed")
	}
	if !verificationOnlyChange(model, map[string]any{"extra": `{"dimension":4096,"verify":"success"}`}) || !verificationOnlyChange(empty, map[string]any{"extra": `{"verify":"success"}`}) {
		t.Fatal("verification-only update would be blocked by index migration")
	}
	if verificationOnlyChange(model, map[string]any{"extra": `{"dimension":1024,"verify":"success"}`}) {
		t.Fatal("dimension update bypassed model protection")
	}
}

func TestServingEmbeddingAllowsVerification(t *testing.T) {
	db := setupTenantModelDAOTestDB(t)
	model := entity.TenantModel{ID: "verified-model", ModelType: int(entity.ModelTypeEmbedding), Status: "active", Extra: `{"dimension":4096}`}
	seedTenantModel(t, db, &model)
	valid := string(entity.StatusValid)
	if err := db.Create(&entity.Knowledgebase{ID: "verified-dataset", TenantID: "tenant", TenantEmbdID: &model.ID, EmbdID: model.ID, Status: &valid}).Error; err != nil {
		t.Fatal(err)
	}
	updated := `{"dimension":4096,"verify":"success"}`
	if err := NewTenantModelDAO().UpdateByID(t.Context(), db, model.ID, map[string]any{"extra": updated}); err != nil {
		t.Fatal(err)
	}
	var after entity.TenantModel
	if err := db.First(&after, "id = ?", model.ID).Error; err != nil || after.Extra != updated {
		t.Fatal("verification metadata was not persisted")
	}
}
