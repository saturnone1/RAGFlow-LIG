package migration

import (
	"context"
	"strings"
	"testing"

	"gorm.io/gorm"

	"ragflow/internal/entity"
)

type boundedModelInstanceAPIKey struct {
	APIKey string `gorm:"column:api_key;type:varchar(4096);not null"`
}

func (boundedModelInstanceAPIKey) TableName() string { return "tenant_model_instance" }

func apiKeyIsText(t *testing.T, db *gorm.DB) bool {
	t.Helper()
	needs, err := modelInstanceAPIKeyNeedsWidening(db)
	if err != nil {
		t.Fatal(err)
	}
	return !needs
}

func TestMigrateWidensBoundedAPIKeyWithoutVersionNumber(t *testing.T) {
	ctx := t.Context()
	db := openMigrationTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().AlterColumn(&boundedModelInstanceAPIKey{}, "APIKey"); err != nil {
		t.Fatal(err)
	}
	if apiKeyIsText(t, db) {
		t.Fatal("test setup did not narrow api_key")
	}
	before, _, _ := readVersion(ctx, db)
	if needed, err := NeedsMigration(ctx, db, false); err != nil || !needed {
		t.Fatalf("narrow api_key needs migration = %v, err = %v", needed, err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if !apiKeyIsText(t, db) {
		t.Fatal("api_key was not widened")
	}
	if after, _, _ := readVersion(ctx, db); after != before {
		t.Fatalf("widening changed the version from %d to %d", before, after)
	}
	if needed, err := NeedsMigration(ctx, db, false); err != nil || needed {
		t.Fatalf("widened database needs migration = %v, err = %v", needed, err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}
}

func TestMigrateRemovesRetiredLIGVersionRecord(t *testing.T) {
	ctx := t.Context()
	db := openMigrationTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&entity.DatabaseVersion{}).Where("id = ?", ligLegacyVersionID).
		Update("summary", ligLegacyVersionSummary).Error; err != nil {
		t.Fatal(err)
	}
	if needed, err := NeedsMigration(ctx, db, false); err != nil || !needed {
		t.Fatalf("database with retired record needs migration = %v, err = %v", needed, err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if latest, _, err := readVersion(ctx, db); err != nil || latest != appDatabaseVersion {
		t.Fatalf("version after cleanup = %d, err = %v", latest, err)
	}
	if needed, err := NeedsMigration(ctx, db, false); err != nil || needed {
		t.Fatalf("cleaned database needs migration = %v, err = %v", needed, err)
	}
}

// An upstream step may later take the number LIG once used; a database that
// carries the retired record must still apply it.
func TestMigrateAppliesUpstreamStepOnRetiredLIGNumber(t *testing.T) {
	ctx := t.Context()
	db := openMigrationTestDB(t)
	noBaseline := func(context.Context, *gorm.DB) error { return nil }
	one := migrationStep{id: 1, summary: "First step", apply: func(context.Context, *gorm.DB) error { return nil }}
	if err := migrate(ctx, db, noBaseline, []migrationStep{one}); err != nil {
		t.Fatal(err)
	}
	if err := recordVersion(db, ligLegacyVersionID, ligLegacyVersionSummary); err != nil {
		t.Fatal(err)
	}
	applied := false
	upstream := migrationStep{id: 2, summary: "Upstream step", apply: func(context.Context, *gorm.DB) error {
		applied = true
		return nil
	}}
	if err := migrate(ctx, db, noBaseline, []migrationStep{one, upstream}); err != nil {
		t.Fatal(err)
	}
	if !applied {
		t.Fatal("upstream step was skipped")
	}
	var row entity.DatabaseVersion
	if err := db.Take(&row, ligLegacyVersionID).Error; err != nil || !strings.Contains(row.Summary, "Upstream") {
		t.Fatalf("version 2 record = %+v, err = %v", row, err)
	}
}

func TestMigrateCopiesLegacyDocumentPasswords(t *testing.T) {
	ctx := t.Context()
	db := openMigrationTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE lig_document_secret (document_id varchar(32) PRIMARY KEY, ciphertext text NOT NULL, updated_at datetime NOT NULL)").Error; err != nil {
		t.Fatal(err)
	}
	if needed, err := NeedsMigration(ctx, db, false); err != nil || needed {
		t.Fatalf("empty earlier table needs migration = %v, err = %v", needed, err)
	}
	if err := db.Exec("INSERT INTO lig_document_secret VALUES ('doc', 'v4:primary:AAAA', '2026-12-30 01:02:03')").Error; err != nil {
		t.Fatal(err)
	}
	if needed, err := NeedsMigration(ctx, db, false); err != nil || !needed {
		t.Fatalf("earlier passwords need migration = %v, err = %v", needed, err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	var ciphertext string
	if err := db.Table("document_secret").Select("ciphertext").Where("document_id = ?", "doc").Scan(&ciphertext).Error; err != nil || ciphertext != "v4:primary:AAAA" {
		t.Fatalf("copied ciphertext = %q, err = %v", ciphertext, err)
	}
	if needed, err := NeedsMigration(ctx, db, false); err != nil || needed {
		t.Fatalf("migrated database needs migration = %v, err = %v", needed, err)
	}
}
