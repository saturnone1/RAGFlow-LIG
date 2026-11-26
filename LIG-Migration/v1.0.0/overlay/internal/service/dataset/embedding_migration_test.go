package dataset

import (
	"encoding/json"
	"strings"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/service"
)

func TestEmbeddingMigrationScopesAndRepeatedSettingsSaves(t *testing.T) {
	db := setupDatasetUpdateTestDB(t)
	pushServiceDB(t, db)
	insertDatasetUpdateKB(t, "kb-1", "tenant-1", "Shared migration fixture")
	if err := db.Model(&entity.Knowledgebase{}).Where("id = ?", "kb-1").Update("permission", "team").Error; err != nil {
		t.Fatal(err)
	}
	insertDatasetUpdateTeamMember(t, "member", "tenant-1")
	insertDatasetUpdateModelProvider(t, "provider-1", "tenant-1", "ZHIPU-AI")
	insertDatasetUpdateModelInstance(t, "instance-1", "provider-1", "test")
	target, other := strings.Repeat("a", 32), strings.Repeat("b", 32)
	insertDatasetUpdateTenantModel(t, target, "provider-1", "instance-1", "embedding-target", int(entity.ModelTypeEmbedding))
	insertDatasetUpdateTenantModel(t, other, "provider-1", "instance-1", "embedding-other", int(entity.ModelTypeEmbedding))
	owner := withDatasetTestContext(t.Context(), "tenant-1", "tenant-1")
	member := withDatasetTestContext(t.Context(), "member", "tenant-1")
	outsider := withDatasetTestContext(t.Context(), "outsider", "outsider")
	svc := testDatasetUpdateService(t)
	first, code, err := svc.UpdateDataset(owner, "kb-1", service.UpdateDatasetRequest{EmbeddingModel: &target})
	if err != nil || code != common.CodeSuccess {
		t.Fatalf("queue target: %v", err)
	}
	job := first["embedding_migration"].(*entity.EmbeddingMigration)
	if _, code, err := svc.GetEmbeddingMigration(outsider, "kb-1"); err == nil || code == common.CodeSuccess {
		t.Fatal("outsider read migration")
	}
	if memberJob, _, err := svc.GetEmbeddingMigration(member, "kb-1"); err != nil || memberJob.ID != job.ID {
		t.Fatalf("member cannot read shared status: %v", err)
	}
	if _, err := svc.CancelEmbeddingMigration(member, "kb-1", job.ID); err == nil {
		t.Fatal("read-only member cancelled owner migration")
	}
	second, _, err := svc.UpdateDataset(owner, "kb-1", service.UpdateDatasetRequest{EmbeddingModel: &target})
	if err != nil || second["embedding_migration"].(*entity.EmbeddingMigration).ID != job.ID {
		t.Fatal("same save created duplicate job", err)
	}
	if _, code, err := svc.UpdateDataset(owner, "kb-1", service.UpdateDatasetRequest{EmbeddingModel: &other}); err == nil || code != common.CodeConflict {
		t.Fatal("competing target was accepted")
	}
	source := "BAAI/bge-large-zh-v1.5@Builtin"
	description := "metadata can still be saved"
	if _, _, err := svc.UpdateDataset(owner, "kb-1", service.UpdateDatasetRequest{EmbeddingModel: &source, Description: &description}); err != nil {
		t.Fatal("unrelated metadata save blocked", err)
	}
	latest, _, err := svc.GetEmbeddingMigration(owner, "kb-1")
	if err != nil || latest.ID != job.ID || latest.Phase != "waiting" {
		t.Fatal("saving serving model reset pending target")
	}
	raw, err := json.Marshal(latest)
	if err != nil {
		t.Fatal(err)
	}
	for _, hidden := range []string{"owner_id", "tenant_id", "drain_runs", "source_generation", "worker_id", "lease_until"} {
		if strings.Contains(string(raw), `"`+hidden+`"`) {
			t.Fatalf("internal field exposed: %s", hidden)
		}
	}
	if _, err := svc.CancelEmbeddingMigration(owner, "kb-1", job.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.UpdateDataset(owner, "kb-1", service.UpdateDatasetRequest{EmbeddingModel: &other}); err != nil {
		t.Fatal("new target not accepted after cancel", err)
	}
}
