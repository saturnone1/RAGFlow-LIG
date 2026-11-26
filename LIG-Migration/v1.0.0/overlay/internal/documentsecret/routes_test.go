package documentsecret

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"ragflow/internal/entity"
	"ragflow/internal/permission"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func passwordDatabase(t *testing.T) (*gorm.DB, *gin.Engine) {
	t.Helper()
	t.Setenv("LIG_DOCUMENT_PASSWORD_KEY", "")
	t.Setenv("LIG_DOCUMENT_PASSWORD_KEY_ID", "")
	t.Setenv("LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS", "")
	t.Setenv("LIG_PDF_PASSWORD_KEY", "")
	t.Setenv("RAGFLOW_SECRET_KEY", "public-unit-test-secret")
	db, err := gorm.Open(sqlite.Open("file:"+url.QueryEscape(t.Name())+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	if err := db.AutoMigrate(&entity.Document{}, &entity.Knowledgebase{}, &entity.UserTenant{}); err != nil {
		t.Fatal(err)
	}
	valid := string(entity.StatusValid)
	name := "test.pdf"
	for _, row := range []any{
		&entity.Knowledgebase{ID: "dataset", TenantID: "tenant", CreatedBy: "owner", Permission: "me", Status: &valid},
		&entity.UserTenant{ID: "membership", UserID: "owner", TenantID: "tenant", Role: "owner", Status: &valid},
		&entity.Document{ID: "document", KbID: "dataset", CreatedBy: "owner", Name: &name, Status: &valid, ParserConfig: entity.JSONMap{}},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	engine := gin.New()
	authenticate := func(c *gin.Context) {
		c.Request = c.Request.WithContext(permission.WithIdentity(c.Request.Context(), c.GetHeader("X-Test-User"), ""))
		c.Next()
	}
	if err := RegisterRoutes(engine, authenticate, db); err != nil {
		t.Fatal(err)
	}
	return db, engine
}

func passwordRequest(engine *gin.Engine, method, user, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "/v1/document_password/document", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Test-User", user)
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	return response
}

func TestPasswordRoutesAreWriteOnlyAndAccountScoped(t *testing.T) {
	db, engine := passwordDatabase(t)
	for _, method := range []string{"GET", "PUT"} {
		for _, user := range []string{"", "stranger"} {
			response := passwordRequest(engine, method, user, `{"password":"must-not-save"}`)
			if response.Code != 401 && response.Code != 403 {
				t.Fatalf("unauthorized access: %d %s", response.Code, response.Body.String())
			}
		}
	}
	response := passwordRequest(engine, "PUT", "owner", `{"password":"public-test-password"}`)
	if response.Code != 200 {
		t.Fatalf("save failed: %d %s", response.Code, response.Body.String())
	}
	response = passwordRequest(engine, "GET", "owner", "")
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"configured":true`) {
		t.Fatal("status missing", response.Body.String())
	}
	if strings.Contains(response.Body.String(), "public-test-password") || strings.Contains(response.Body.String(), "v4:") {
		t.Fatal("secret leaked")
	}
	if response.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("password status is cacheable")
	}
	plain, err := Load(context.Background(), db, "document")
	if err != nil || plain != "public-test-password" {
		t.Fatalf("ingestor cannot read password: %v", err)
	}
	var record passwordRecord
	if err := db.First(&record).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(record.Ciphertext, "public-test-password") {
		t.Fatal("plaintext stored")
	}
	response = passwordRequest(engine, "PUT", "owner", `{"clear":true}`)
	if response.Code != 200 {
		t.Fatal("clear failed", response.Body.String())
	}
	plain, err = Load(context.Background(), db, "document")
	if err != nil || plain != "" {
		t.Fatal("clear ineffective", err)
	}
}

func TestPasswordRoutesRejectInvalidInput(t *testing.T) {
	_, engine := passwordDatabase(t)
	for _, body := range []string{`{`, `{}`, `{"password":"x","clear":true}`, `{"password":5}`, `{"password":"` + strings.Repeat("a", 1025) + `"}`} {
		if response := passwordRequest(engine, "PUT", "owner", body); response.Code != 400 {
			t.Fatal("invalid input accepted", response.Code)
		}
	}
	response := passwordRequest(engine, "PUT", "owner", `{"password":"`+strings.Repeat("x", 9000)+`"}`)
	if response.Code != 400 {
		t.Fatal("oversized request accepted", response.Code)
	}
}

func TestStoredPasswordSurvivesClearAndReplacement(t *testing.T) {
	db, _ := passwordDatabase(t)
	key := bytes.Repeat([]byte{7}, 32)
	t.Setenv("LIG_DOCUMENT_PASSWORD_KEY", base64.RawURLEncoding.EncodeToString(key))
	aead, err := gcm(key)
	if err != nil {
		t.Fatal(err)
	}
	nonce := bytes.Repeat([]byte{2}, 12)
	data := aead.Seal(nonce, nonce, []byte("old-password"), []byte("lig-ragflow/document-password/v3/primary"))
	config := entity.JSONMap{"_lig_document_password_v2": "v3:primary:" + base64.StdEncoding.EncodeToString(data), "unrelated": "preserve-this-setting"}
	encoded, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&entity.Document{}).Where("id = ?", "document").Update("parser_config", string(encoded)).Error; err != nil {
		t.Fatal(err)
	}
	if plain, err := Load(context.Background(), db, "document"); err != nil || plain != "old-password" {
		t.Fatal("persisted record unreadable", err)
	}
	var migrated passwordRecord
	if err := db.Where("document_id = ?", "document").Take(&migrated).Error; err != nil || !strings.HasPrefix(migrated.Ciphertext, "v4:") {
		t.Fatal("previous password was not converted to document-bound storage", err)
	}
	var document entity.Document
	if err := db.Where("id = ?", "document").Take(&document).Error; err != nil || storedPassword(document.ParserConfig) != "" || document.ParserConfig["unrelated"] != "preserve-this-setting" {
		t.Fatal("old password field retained or other settings lost", err)
	}
	if err := save(context.Background(), db, "document", "", true); err != nil {
		t.Fatal(err)
	}
	if plain, err := Load(context.Background(), db, "document"); err != nil || plain != "" {
		t.Fatal("cleared old record resurrected", err)
	}
	if err := save(context.Background(), db, "document", "new-password", false); err != nil {
		t.Fatal(err)
	}
	if plain, err := Load(context.Background(), db, "document"); err != nil || plain != "new-password" {
		t.Fatal("replacement unreadable", err)
	}
}
