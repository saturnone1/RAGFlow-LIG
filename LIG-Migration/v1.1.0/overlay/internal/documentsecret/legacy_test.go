package documentsecret

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"ragflow/internal/entity"

	"gorm.io/gorm"
)

func encodedKey(fill byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32))
}

// legacySeal writes a record exactly as releases up to v1.1.0-lig.4 did.
func legacySeal(t *testing.T, key []byte, prefix, aad, password string) string {
	t.Helper()
	aead, err := gcm(key)
	if err != nil {
		t.Fatal(err)
	}
	nonce := bytes.Repeat([]byte{2}, aead.NonceSize())
	return prefix + ":" + base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(password), []byte(aad)))
}

func legacyV4(t *testing.T, key []byte, id, documentID, password string) string {
	t.Helper()
	return legacySeal(t, key, "v4:"+id, "lig-ragflow/document-password/v4/"+id+"/"+documentID, password)
}

func legacyDerivedKey(secret string) []byte {
	digest := sha256.Sum256([]byte("lig-ragflow/document-password/key/v1\x00" + secret))
	return digest[:]
}

func setParserConfig(t *testing.T, db *gorm.DB, config entity.JSONMap) {
	t.Helper()
	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&entity.Document{}).Where("id = ?", "document").Update("parser_config", string(encoded)).Error; err != nil {
		t.Fatal(err)
	}
}

func createLegacyTable(t *testing.T, db *gorm.DB, rows ...legacyRecord) {
	t.Helper()
	if err := db.AutoMigrate(&legacyRecord{}); err != nil {
		t.Fatal(err)
	}
	if len(rows) > 0 {
		if err := db.Create(&rows).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestLegacyFormatsStayReadable(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	records := map[string]string{
		"v1": legacySeal(t, key, "v1", "lig-ragflow/pdf-password/v1", "이전 암호"),
		"v2": legacySeal(t, key, "v2", "lig-ragflow/document-password/v2", "이전 암호"),
		"v3": legacySeal(t, key, "v3:primary", "lig-ragflow/document-password/v3/primary", "이전 암호"),
		"v4": legacyV4(t, key, "primary", "doc", "이전 암호"),
	}
	for name, values := range map[string]map[string]string{
		"LIG names only":       {"LIG_DOCUMENT_PASSWORD_KEY": encodedKey(7)},
		"value moved to new":   {"DOCUMENT_PASSWORD_KEY": encodedKey(7)},
		"rotated under LIG":    {"LIG_DOCUMENT_PASSWORD_KEY": encodedKey(8), "LIG_DOCUMENT_PASSWORD_KEY_ID": "next", "LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS": "primary:" + encodedKey(7)},
		"new key, LIG kept":    {"DOCUMENT_PASSWORD_KEY": encodedKey(9), "LIG_DOCUMENT_PASSWORD_KEY": encodedKey(7)},
		"new default ID set":   {"DOCUMENT_PASSWORD_KEY_ID": "primary", "LIG_DOCUMENT_PASSWORD_KEY": encodedKey(8), "LIG_DOCUMENT_PASSWORD_KEY_ID": "next", "LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS": "primary:" + encodedKey(7)},
		"rotated under shared": {"DOCUMENT_PASSWORD_KEY": encodedKey(8), "DOCUMENT_PASSWORD_KEY_ID": "next", "DOCUMENT_PASSWORD_PREVIOUS_KEYS": "primary:" + encodedKey(7)},
	} {
		ring := loadTestRing(t, values)
		for version, record := range records {
			if plain, err := ring.Open("doc", record); err != nil || plain != "이전 암호" {
				t.Errorf("%s: %s record unreadable: %v", name, version, err)
			}
		}
		if _, err := ring.Open("another", records["v4"]); !errors.Is(err, ErrInvalidSecret) {
			t.Errorf("%s: v4 record accepted for another document", name)
		}
		sealed, err := ring.Seal("doc", "새 암호")
		if err != nil || !strings.HasPrefix(sealed, "v1:") || strings.Count(sealed, ":") != 2 {
			t.Fatalf("%s: new records must use the shared format: %v", name, err)
		}
		if plain, err := ring.Open("doc", sealed); err != nil || plain != "새 암호" {
			t.Errorf("%s: new record unreadable: %v", name, err)
		}
	}
	pdf := loadTestRing(t, map[string]string{"DOCUMENT_PASSWORD_KEY": encodedKey(9), "LIG_PDF_PASSWORD_KEY": encodedKey(7)})
	if plain, err := pdf.Open("doc", records["v1"]); err != nil || plain != "이전 암호" {
		t.Error("LIG_PDF_PASSWORD_KEY no longer opens its records", err)
	}
	for _, record := range []string{"v4:missing:abc", "v4:primary:!!!!", "v3:primary:AAAA", "v2:AAAA", "v5:primary:AAAA"} {
		if _, err := pdf.Open("doc", record); !errors.Is(err, ErrInvalidSecret) {
			t.Errorf("corrupt record %q accepted", record)
		}
	}
}

func TestLegacyRecordsUnderDerivedKeyStayReadable(t *testing.T) {
	const secret = "shared-server-secret"
	for _, id := range []string{"primary", "next"} {
		record := legacyV4(t, legacyDerivedKey(secret), id, "doc", "derived")
		ring := loadTestRing(t, map[string]string{"RAGFLOW_SECRET_KEY": secret})
		if plain, err := ring.Open("doc", record); err != nil || plain != "derived" {
			t.Errorf("record sealed under derived key %q unreadable: %v", id, err)
		}
	}
}

func TestMalformedLegacyKeysAreRejected(t *testing.T) {
	for _, values := range []map[string]string{
		{"LIG_DOCUMENT_PASSWORD_KEY": "invalid", "RAGFLOW_SECRET_KEY": "must-not-fallback"},
		{"LIG_DOCUMENT_PASSWORD_KEY": encodedKey(1), "LIG_DOCUMENT_PASSWORD_KEY_ID": "bad/id"},
		{"DOCUMENT_PASSWORD_KEY": encodedKey(1), "LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS": "old:invalid"},
		{"DOCUMENT_PASSWORD_KEY": encodedKey(1), "LIG_PDF_PASSWORD_KEY": "invalid"},
	} {
		if _, err := fromEnvironment(func(name string) string { return values[name] }); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("malformed key configuration accepted: %v", err)
		}
	}
}

func TestLegacyTableIsCopiedWithoutKeysAndKept(t *testing.T) {
	db, _ := passwordDatabase(t)
	ctx := t.Context()
	if pending, err := LegacyRecordsPending(ctx, db); err != nil || pending {
		t.Fatal("database without the earlier table reported pending rows", err)
	}
	if err := db.Migrator().DropTable(&passwordRecord{}); err != nil {
		t.Fatal(err)
	}
	stored := time.Date(2026, 12, 30, 1, 2, 3, 0, time.UTC)
	record := legacyV4(t, legacyDerivedKey("public-unit-test-secret"), "primary", "document", "kept-password")
	createLegacyTable(t, db,
		legacyRecord{DocumentID: "document", Ciphertext: record, UpdatedAt: stored},
		legacyRecord{DocumentID: "cleared", Ciphertext: "", UpdatedAt: stored})
	t.Setenv("RAGFLOW_SECRET_KEY", "")
	if pending, err := LegacyRecordsPending(ctx, db); err != nil || !pending {
		t.Fatal("earlier rows not reported", err)
	}
	for range 2 {
		if err := MigrateLegacyRecords(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	if pending, err := LegacyRecordsPending(ctx, db); err != nil || pending {
		t.Fatal("copied rows still pending", err)
	}
	var kept, copied int64
	db.Model(&legacyRecord{}).Count(&kept)
	db.Model(&passwordRecord{}).Count(&copied)
	if kept != 2 || copied != 2 {
		t.Fatalf("kept %d and copied %d rows, want 2 and 2", kept, copied)
	}
	t.Setenv("RAGFLOW_SECRET_KEY", "public-unit-test-secret")
	if plain, err := Load(ctx, db, "document"); err != nil || plain != "kept-password" {
		t.Fatal("copied password unreadable", err)
	}
	if plain, err := Load(ctx, db, "cleared"); err != nil || plain != "" {
		t.Fatal("cleared password resurrected", err)
	}

	// Clearing after the upgrade must survive the next start.
	if err := save(ctx, db, "document", "", true); err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacyRecords(ctx, db); err != nil {
		t.Fatal(err)
	}
	if plain, err := Load(ctx, db, "document"); err != nil || plain != "" {
		t.Fatal("earlier table overwrote a newer change", err)
	}

	// A password saved while the image was rolled back is newer and must win.
	later := time.Now().UTC().Add(time.Hour)
	replaced := legacyV4(t, legacyDerivedKey("public-unit-test-secret"), "primary", "document", "saved-during-rollback")
	if err := db.Model(&legacyRecord{}).Where("document_id = ?", "document").Updates(map[string]any{"ciphertext": replaced, "updated_at": later}).Error; err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacyRecords(ctx, db); err != nil {
		t.Fatal(err)
	}
	if plain, err := Load(ctx, db, "document"); err != nil || plain != "saved-during-rollback" {
		t.Fatal("password saved during a rollback was lost", err)
	}
}

func TestConfigPasswordMovesToTheTable(t *testing.T) {
	db, _ := passwordDatabase(t)
	key := bytes.Repeat([]byte{7}, 32)
	t.Setenv("LIG_DOCUMENT_PASSWORD_KEY", base64.RawURLEncoding.EncodeToString(key))
	record := legacySeal(t, key, "v3:primary", "lig-ragflow/document-password/v3/primary", "old-password")
	setParserConfig(t, db, entity.JSONMap{"_lig_document_password_v2": record, "unrelated": "preserve-this-setting"})
	if plain, err := Load(t.Context(), db, "document"); err != nil || plain != "old-password" {
		t.Fatal("persisted record unreadable", err)
	}
	var migrated passwordRecord
	if err := db.Where("document_id = ?", "document").Take(&migrated).Error; err != nil || !strings.HasPrefix(migrated.Ciphertext, "v1:primary:") {
		t.Fatal("password was not converted to document-bound storage", err)
	}
	var document entity.Document
	if err := db.Where("id = ?", "document").Take(&document).Error; err != nil || configPassword(document.ParserConfig) != "" || document.ParserConfig["unrelated"] != "preserve-this-setting" {
		t.Fatal("old password field retained or other settings lost", err)
	}
}

func TestClearRemovesUnreadableConfigPasswordWithoutKey(t *testing.T) {
	db, _ := passwordDatabase(t)
	setParserConfig(t, db, entity.JSONMap{"_lig_document_password_v2": "unreadable-previous-record", "_lig_pdf_password_v1": "another-unreadable-record", "keep": "unchanged"})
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

func TestConfigPasswordMigrationRollsBackWhenCleanupFails(t *testing.T) {
	db, _ := passwordDatabase(t)
	sealed := legacyV4(t, legacyDerivedKey("public-unit-test-secret"), "primary", "document", "public-migration-password")
	setParserConfig(t, db, entity.JSONMap{"_lig_document_password_v2": sealed, "keep": map[string]any{"setting": "value"}})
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
	if err := db.Where("id = ?", "document").Take(&doc).Error; err != nil || configPassword(doc.ParserConfig) != sealed {
		t.Fatal("failed migration destroyed previous password")
	}
	if err := db.Exec("DROP TRIGGER fail_password_cleanup").Error; err != nil {
		t.Fatal(err)
	}
	if value, err := Load(t.Context(), db, "document"); err != nil || value != "public-migration-password" {
		t.Fatal("migration retry failed", err)
	}
}
