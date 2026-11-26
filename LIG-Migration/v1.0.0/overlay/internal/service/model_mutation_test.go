package service

import (
	"encoding/json"
	"errors"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/indexstate"

	"gorm.io/gorm"
)

func seedServingEmbedding(t *testing.T, db *gorm.DB) {
	t.Helper()
	seedModelProviderServiceScope(t, db)
	if err := db.Model(&entity.TenantModel{}).Where("id = ?", "model-1").Updates(map[string]any{
		"model_type": int(entity.ModelTypeEmbedding), "extra": `{}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	id := "model-1"
	status := string(entity.StatusValid)
	if err := db.Create(&entity.Knowledgebase{
		ID: "serving-dataset", TenantID: "user-1", CreatedBy: "user-1",
		EmbdID: "gpt-test@default@OpenAI", TenantEmbdID: &id, Status: &status,
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestProviderModelListDistinguishesOmittedAndExplicitEmpty(t *testing.T) {
	for _, input := range []string{`{}`, `{"model_info":null}`, `{"model_info":[]}`} {
		var request AlterProviderInstanceRequest
		if err := json.Unmarshal([]byte(input), &request); err != nil {
			t.Fatal(err)
		}
		if (request.ModelInfo != nil) != (input == `{"model_info":[]}`) {
			t.Fatal("omitted and explicit empty model lists were conflated")
		}
	}
}

func TestProviderPatchOmittedModelsPreservesServingModel(t *testing.T) {
	db := setupModelProviderServiceTestDB(t)
	useModelProviderServiceTestDB(t, db)
	seedServingEmbedding(t, db)
	code, err := NewModelProviderService().AlterProviderInstance(
		serviceTestContext(t, "user-1", "user-1"), "OpenAI", "default", "",
		nil, false, "https://fixture.invalid/v1", "", nil,
	)
	if err != nil || code != common.CodeSuccess {
		t.Fatalf("patch: %v %v", code, err)
	}
	var count int64
	if err := db.Model(&entity.TenantModel{}).Where("id = ?", "model-1").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("omitted model list removed serving model: count=%d err=%v", count, err)
	}
}

func TestProviderPatchExplicitRemovalRollsBackCredentials(t *testing.T) {
	db := setupModelProviderServiceTestDB(t)
	useModelProviderServiceTestDB(t, db)
	seedServingEmbedding(t, db)
	before := reloadTenantModelInstance(t, db, "instance-1")
	code, err := NewModelProviderService().AlterProviderInstance(
		serviceTestContext(t, "user-1", "user-1"), "OpenAI", "default", "",
		json.RawMessage(`"synthetic-new-key"`), false, "https://fixture.invalid/v1", "", []CreateInstanceModelInfo{},
	)
	if code != common.CodeConflict || !errors.Is(err, indexstate.ErrModelBusy) {
		t.Fatalf("remove: %v %v", code, err)
	}
	after := reloadTenantModelInstance(t, db, "instance-1")
	if before.APIKey != after.APIKey || before.Extra != after.Extra {
		t.Fatal("rejected model removal partially changed provider configuration")
	}
}

func TestDeleteServingProviderIsAtomic(t *testing.T) {
	db := setupModelProviderServiceTestDB(t)
	useModelProviderServiceTestDB(t, db)
	seedServingEmbedding(t, db)
	code, err := NewModelProviderService().DeleteModelProvider(serviceTestContext(t, "user-1", "user-1"), "OpenAI")
	if code != common.CodeConflict || !errors.Is(err, indexstate.ErrModelBusy) {
		t.Fatalf("delete: %v %v", code, err)
	}
	for _, row := range []any{&entity.TenantModelProvider{}, &entity.TenantModelInstance{}, &entity.TenantModel{}} {
		var count int64
		if err := db.Model(row).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("partial provider deletion: %T count=%d err=%v", row, count, err)
		}
	}
}

func TestActiveMigrationRejectsProviderEndpointChange(t *testing.T) {
	db := setupModelProviderServiceTestDB(t)
	useModelProviderServiceTestDB(t, db)
	seedServingEmbedding(t, db)
	datasetID := "serving-dataset"
	if err := db.Create(&entity.EmbeddingMigration{
		ID: "active-job", DatasetID: datasetID, ActiveDatasetID: &datasetID,
		TenantID: "user-1", OwnerID: "user-1", Phase: indexstate.Waiting,
		SourceTenantModelID: "model-1", TargetTenantModelID: "model-1", DrainRuns: entity.JSONMap{},
	}).Error; err != nil {
		t.Fatal(err)
	}
	before := reloadTenantModelInstance(t, db, "instance-1")
	code, err := NewModelProviderService().AlterProviderInstance(
		serviceTestContext(t, "user-1", "user-1"), "OpenAI", "default", "",
		nil, false, "https://fixture.invalid/changed", "", nil,
	)
	if code != common.CodeConflict || !errors.Is(err, indexstate.ErrModelBusy) {
		t.Fatalf("active patch: %v %v", code, err)
	}
	if after := reloadTenantModelInstance(t, db, "instance-1"); after.Extra != before.Extra {
		t.Fatal("active migration endpoint changed")
	}
}
