//go:build cgo

package component

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"ragflow/internal/agent/runtime"
	"ragflow/internal/clientocr"
	"ragflow/internal/common"
	"ragflow/internal/deepdoc/parser/pdf/pdfium"
	"ragflow/internal/documentsecret"
	"ragflow/internal/entity"
	"ragflow/internal/ingestion/component/globals"
	"ragflow/internal/ingestion/component/schema"
	"ragflow/internal/parser/parser"
	"ragflow/internal/permission"
	"ragflow/internal/storage"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// This exercises the real bridge and HTTP protocol with shared in-memory storage.
// The submitted OCR result is a fixture; no inference model is loaded.
func TestPersonalOCRPullPipelineDecryptsAndResumesWithoutDuplicateJobs(t *testing.T) {
	t.Setenv("LIG_CLIENT_OCR_ONLY", "true")
	t.Setenv("LIG_DOCUMENT_PASSWORD_KEY", "")
	t.Setenv("LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS", "")
	t.Setenv("LIG_DOCUMENT_PASSWORD_KEY_ID", "")
	t.Setenv("LIG_PDF_PASSWORD_KEY", "")
	t.Setenv("RAGFLOW_SECRET_KEY", "public-bridge-test-secret")
	db, err := gorm.Open(sqlite.Open("file:"+url.QueryEscape(t.Name())+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if err := db.AutoMigrate(&entity.Document{}, &entity.IngestionTask{}, &entity.Knowledgebase{}, &entity.UserTenant{}); err != nil {
		t.Fatal(err)
	}
	valid, run := string(entity.StatusValid), "run-one"
	for _, row := range []any{
		&entity.Knowledgebase{ID: "dataset", TenantID: "alice", CreatedBy: "alice", Permission: "me", Status: &valid},
		&entity.UserTenant{ID: "membership", UserID: "alice", TenantID: "alice", Role: "owner", Status: &valid},
		&entity.Document{ID: "doc", KbID: "dataset", CreatedBy: "alice", Status: &valid, ParserConfig: entity.JSONMap{}},
		&entity.IngestionTask{ID: "task", DocumentID: "doc", DatasetID: "dataset", UserID: "alice", Status: common.RUNNING, PipelineLogID: &run},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	factory := storage.GetStorageFactory()
	previous := factory.GetStorage()
	objects := storage.NewMemoryStorage()
	factory.SetStorage(objects)
	t.Cleanup(func() { factory.SetStorage(previous) })
	engine := gin.New()
	authenticate := func(c *gin.Context) {
		c.Request = c.Request.WithContext(permission.WithIdentity(c.Request.Context(), "alice", ""))
		c.Next()
	}
	if err := clientocr.RegisterRoutes(engine, authenticate, db); err != nil {
		t.Fatal(err)
	}
	if err := documentsecret.RegisterRoutes(engine, authenticate, db); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, leased bool) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		if leased {
			request.Header.Set("X-OCR-Instance", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
			request.Header.Set("X-OCR-Lease", "11111111111111111111111111111111")
		}
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		return response
	}
	if response := call("PUT", "/v1/document_password/doc", `{"password":"open-password"}`, false); response.Code != 200 {
		t.Fatal("password save failed", response.Body)
	}
	if response := call("POST", "/v1/client_ocr/devices", `{"engine":"deepdoc","instance_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","name":"CPU client","ready":true}`, false); response.Code != 200 {
		t.Fatal("register failed", response.Body)
	}
	ctx := runtime.WithState(t.Context(), &runtime.CanvasState{Globals: map[string]any{}})
	globals.SetTaskID(ctx, "task")
	component := &ParserComponent{setups: map[string]schema.ParserSetup{"pdf": {"parse_method": "Client-DeepDOC"}}}
	original := passwordFixtureBytes(t, "AES-256")
	inputs := map[string]any{"binary": original, "name": "protected.pdf", "doc_id": "doc", "_lig_source_digest": "untrusted-input"}
	if _, err := component.Invoke(ctx, db, inputs); !errors.Is(err, clientocr.ErrPending) {
		t.Fatal("bridge did not release the worker while waiting", err)
	}
	wantDigest := fmt.Sprintf("%x", sha256.Sum256(original))
	if inputs["_lig_source_digest"] != wantDigest {
		t.Fatal("identity not bound to the original encrypted upload")
	}
	response := call("POST", "/v1/client_ocr/devices/deepdoc/claim", `{"instance_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","claim_id":"11111111111111111111111111111111"}`, false)
	var envelope struct {
		Data *clientocr.Claim `json:"data"`
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &envelope) != nil || envelope.Data == nil {
		t.Fatal("claim failed", response.Code, response.Body)
	}
	claim := envelope.Data
	response = call("GET", claim.InputPath, "", true)
	if response.Code != 200 {
		t.Fatal("input failed", response.Code, response.Body)
	}
	if _, err := pdfium.PreparePDF(ctx, response.Body.Bytes(), ""); err != nil {
		t.Fatal("PC received encrypted or invalid PDF", err)
	}
	response = call("PUT", claim.ResultPath, `{"protocol":2,"items":[{"doc_type_kwd":"text","text":"테스트 본문","page_number":1,"positions":[[1,10,100,20,40]]}]}`, true)
	if response.Code != 200 {
		t.Fatal("result rejected", response.Code, response.Body)
	}
	output, err := component.Invoke(ctx, db, inputs)
	if err != nil {
		t.Fatal("pipeline did not resume from the durable result", err)
	}
	items, ok := output["json"].([]parser.DocItem)
	if !ok || len(items) != 1 || items[0].ToMap()["text"] != "테스트 본문" {
		t.Fatal("OCR text did not reach canonical parser output")
	}
	var count int64
	if err := db.Table("lig_personal_ocr_job").Count(&count).Error; err != nil || count != 1 {
		t.Fatal("decryption/retry created duplicate OCR jobs", count, err)
	}
	if err := db.Model(&entity.IngestionTask{}).Where("id = ?", "task").Update("status", common.COMPLETED).Error; err != nil {
		t.Fatal(err)
	}
	if err := clientocr.CleanupTask(t.Context(), db, "task"); err != nil {
		t.Fatal(err)
	}
	remaining, err := objects.ListObjects(t.Context(), "lig-personal-ocr")
	if err != nil || len(remaining) != 0 {
		t.Fatal("staged plaintext PDF/result retained after completion", remaining, err)
	}
}
