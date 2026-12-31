//go:build integration

package documentsecret

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/entity"

	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func mysqlPasswordDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("LIG_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("requires an isolated MySQL database")
	}
	connectionConfig, err := mysqldriver.ParseDSN(dsn)
	if err != nil || !strings.HasPrefix(connectionConfig.DBName, "lig_test_") {
		t.Fatal("database name must start with lig_test_")
	}
	t.Setenv("DOCUMENT_PASSWORD_KEY", "")
	t.Setenv("DOCUMENT_PASSWORD_KEY_ID", "")
	t.Setenv("DOCUMENT_PASSWORD_PREVIOUS_KEYS", "")
	t.Setenv("RAGFLOW_SECRET_KEY", "public-mysql-password-test-secret")
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	return db
}

func TestMySQLPasswordMigrationIsAtomicAcrossWorkers(t *testing.T) {
	db := mysqlPasswordDatabase(t)
	for _, model := range []any{&entity.Document{}, &passwordRecord{}} {
		if !db.Migrator().HasTable(model) {
			if err := db.AutoMigrate(model); err != nil {
				t.Fatal(err)
			}
		}
	}
	id := common.GenerateUUID()
	defer db.Where("document_id = ?", id).Delete(&passwordRecord{})
	defer db.Where("id = ?", id).Delete(&entity.Document{})
	ring, err := FromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	record := legacySeal(t, ring.legacy.derived, "v3:primary", "lig-ragflow/document-password/v3/primary", "public-mysql-document-password")
	config := entity.JSONMap{"_lig_document_password_v2": record, "keep": "unchanged"}
	if err := db.Create(&entity.Document{ID: id, ParserConfig: config}).Error; err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for i := 0; i < 16; i++ {
		workers.Go(func() {
			password, err := Load(t.Context(), db, id)
			if err != nil || password != "public-mysql-document-password" {
				t.Errorf("concurrent migration failed: %v", err)
			}
		})
	}
	workers.Wait()
	var stored passwordRecord
	if err := db.Where("document_id = ?", id).Take(&stored).Error; err != nil || !strings.HasPrefix(stored.Ciphertext, "v1:primary:") {
		t.Fatal("document-bound migration not committed", err)
	}
	var doc entity.Document
	if err := db.Where("id = ?", id).Take(&doc).Error; err != nil || len(doc.ParserConfig) != 1 || doc.ParserConfig["keep"] != "unchanged" {
		t.Fatal("configuration was not selectively cleaned", err)
	}
	if err := save(t.Context(), db, id, "", true); err != nil {
		t.Fatal(err)
	}
	// A delayed settings writer must not revive the previous password.
	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&entity.Document{}).Where("id = ?", id).Update("parser_config", string(encoded)).Error; err != nil {
		t.Fatal(err)
	}
	if password, err := Load(t.Context(), db, id); err != nil || password != "" {
		t.Fatal("stale configuration revived a cleared password", err)
	}
}

func TestMySQLLegacyTableIsCopied(t *testing.T) {
	db := mysqlPasswordDatabase(t)
	if db.Migrator().HasTable(legacyTable) {
		t.Fatal("requires a database without lig_document_secret")
	}
	// The earlier table may carry another collation than the database default.
	if err := db.Exec("CREATE TABLE lig_document_secret (document_id varchar(32) PRIMARY KEY, ciphertext text NOT NULL, updated_at datetime(3) NOT NULL) CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci").Error; err != nil {
		t.Fatal(err)
	}
	defer db.Migrator().DropTable(legacyTable)
	id := common.GenerateUUID()
	defer db.Where("document_id = ?", id).Delete(&passwordRecord{})
	record := legacyV4(t, legacyDerivedKey("public-mysql-password-test-secret"), "primary", id, "public-copied-password")
	if err := db.Create(&legacyRecord{DocumentID: id, Ciphertext: record, UpdatedAt: time.Now().UTC()}).Error; err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacyRecords(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if pending, err := LegacyRecordsPending(t.Context(), db); err != nil || pending {
		t.Fatal("copied rows still pending; the server would refuse to start", err)
	}
	if password, err := Load(t.Context(), db, id); err != nil || password != "public-copied-password" {
		t.Fatal("copied password unreadable", err)
	}
}
