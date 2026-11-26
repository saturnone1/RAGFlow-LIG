//go:build integration

package documentsecret

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/entity"

	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMySQLPasswordMigrationIsAtomicAcrossWorkers(t *testing.T) {
	dsn := os.Getenv("LIG_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("requires an isolated MySQL database")
	}
	connectionConfig, err := mysqldriver.ParseDSN(dsn)
	if err != nil || !strings.HasPrefix(connectionConfig.DBName, "lig_test_") {
		t.Fatal("database name must start with lig_test_")
	}
	t.Setenv("LIG_DOCUMENT_PASSWORD_KEY", "")
	t.Setenv("LIG_DOCUMENT_PASSWORD_KEY_ID", "")
	t.Setenv("LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS", "")
	t.Setenv("LIG_PDF_PASSWORD_KEY", "")
	t.Setenv("RAGFLOW_SECRET_KEY", "public-mysql-password-test-secret")
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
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
	aead, err := gcm(ring.keys[ring.activeID])
	if err != nil {
		t.Fatal(err)
	}
	nonce := bytes.Repeat([]byte{3}, 12)
	ciphertext := aead.Seal(nonce, nonce, []byte("public-mysql-document-password"), []byte("lig-ragflow/document-password/v3/primary"))
	config := entity.JSONMap{"_lig_document_password_v2": "v3:primary:" + base64.StdEncoding.EncodeToString(ciphertext), "keep": "unchanged"}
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
	var record passwordRecord
	if err := db.Where("document_id = ?", id).Take(&record).Error; err != nil || !strings.HasPrefix(record.Ciphertext, "v4:") {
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
