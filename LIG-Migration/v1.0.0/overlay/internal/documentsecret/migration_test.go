package documentsecret

import (
	"encoding/json"
	"strings"
	"testing"

	"ragflow/internal/entity"
)

func TestClearRemovesUnreadablePreviousPasswordWithoutKeyOrResurrection(t *testing.T) {
	db, _ := passwordDatabase(t)
	config := entity.JSONMap{"_lig_document_password_v2": "unreadable-previous-record", "_lig_pdf_password_v1": "another-unreadable-record", "keep": "unchanged"}
	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&entity.Document{}).Where("id = ?", "document").Update("parser_config", string(encoded)).Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("RAGFLOW_SECRET_KEY", "")
	if err := save(t.Context(), db, "document", "", true); err != nil {
		t.Fatal(err)
	}
	var doc entity.Document
	if err := db.Where("id = ?", "document").Take(&doc).Error; err != nil {
		t.Fatal(err)
	}
	if len(doc.ParserConfig) != 1 || doc.ParserConfig["keep"] != "unchanged" {
		t.Fatal("clear changed unrelated configuration or retained passwords")
	}
	if value, err := Load(t.Context(), db, "document"); err != nil || value != "" {
		t.Fatal("cleared password resurrected")
	}
}

func TestPasswordMigrationRollsBackWhenConfigurationCleanupFails(t *testing.T) {
	db, _ := passwordDatabase(t)
	ring, err := FromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := ring.Seal("document", "public-migration-password")
	if err != nil {
		t.Fatal(err)
	}
	config := entity.JSONMap{"_lig_document_password_v2": sealed, "keep": map[string]any{"setting": "value"}}
	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&entity.Document{}).Where("id = ?", "document").Update("parser_config", string(encoded)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TRIGGER fail_password_cleanup BEFORE UPDATE ON document BEGIN SELECT RAISE(ABORT, 'simulated cleanup failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	if value, err := Load(t.Context(), db, "document"); err == nil || value != "" {
		t.Fatal("failed cleanup returned a password as migrated")
	}
	var count int64
	if err := db.Model(&passwordRecord{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("partial password migration committed")
	}
	var doc entity.Document
	if err := db.Where("id = ?", "document").Take(&doc).Error; err != nil || storedPassword(doc.ParserConfig) != sealed {
		t.Fatal("failed migration destroyed previous password")
	}
	if err := db.Exec("DROP TRIGGER fail_password_cleanup").Error; err != nil {
		t.Fatal(err)
	}
	if value, err := Load(t.Context(), db, "document"); err != nil || value != "public-migration-password" {
		t.Fatal("migration retry failed", err)
	}
	var migrated passwordRecord
	if err := db.Where("document_id = ?", "document").Take(&migrated).Error; err != nil || !strings.HasPrefix(migrated.Ciphertext, "v4:") {
		t.Fatal("retry did not commit bound password")
	}
}
