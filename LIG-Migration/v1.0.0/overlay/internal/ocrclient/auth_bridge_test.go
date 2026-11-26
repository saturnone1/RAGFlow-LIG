//go:build !ee

package ocrclient

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"ragflow/internal/clientocr"
	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/handler"
	"ragflow/internal/server"
	"ragflow/internal/server/local"
	"ragflow/internal/storage"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPersonalClientUsesRealAPIKeyAuthenticationAndAccountScope(t *testing.T) {
	t.Setenv("RAGFLOW_SECRET_KEY", "public-auth-bridge-server-secret")
	configPath := filepath.Join(t.TempDir(), "service_conf.yaml")
	if err := os.WriteFile(configPath, []byte("billing:\n  enabled: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := server.Init(configPath); err != nil {
		t.Fatal(err)
	}
	local.InitAdminStatus()
	previousAdmin := local.GetAdminStatus()
	local.SetAdminStatus(local.Available, "test admin ready")
	defer func() {
		status := previousAdmin.Status
		if status == local.NotInitialized {
			status = local.Unavailable
		}
		local.SetAdminStatus(status, previousAdmin.Reason)
	}()
	db, err := gorm.Open(sqlite.Open("file:"+url.QueryEscape(t.Name())+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if err := db.AutoMigrate(&entity.User{}, &entity.APIToken{}, &entity.Document{}, &entity.IngestionTask{}, &entity.Knowledgebase{}, &entity.UserTenant{}); err != nil {
		t.Fatal(err)
	}
	previousDB := dao.DB
	dao.DB = db
	defer func() { dao.DB = previousDB }()
	factory := storage.GetStorageFactory()
	previousStorage := factory.GetStorage()
	factory.SetStorage(storage.NewMemoryStorage())
	defer factory.SetStorage(previousStorage)
	owner, bob, datasetID, docID, taskID, runID := common.GenerateUUID(), common.GenerateUUID(), common.GenerateUUID(), common.GenerateUUID(), common.GenerateUUID(), common.GenerateUUID()
	valid, session := string(entity.StatusValid), "INVALID_public-session-after-web-logout"
	for _, row := range []any{
		&entity.User{ID: owner, Email: "owner@example.test", Nickname: "owner", Status: &valid, IsActive: "1", AccessToken: &session},
		&entity.User{ID: bob, Email: "member@example.test", Nickname: "member", Status: &valid, IsActive: "1", AccessToken: &session},
		&entity.APIToken{TenantID: owner, UserID: &owner, Token: testKey},
		&entity.APIToken{TenantID: bob, UserID: &bob, Token: "public-bob-personal-key"},
		&entity.Knowledgebase{ID: datasetID, TenantID: owner, CreatedBy: owner, Permission: "team", Status: &valid},
		&entity.UserTenant{ID: common.GenerateUUID(), UserID: owner, TenantID: owner, Role: "owner", Status: &valid},
		&entity.UserTenant{ID: common.GenerateUUID(), UserID: bob, TenantID: owner, Role: "normal", Status: &valid},
		&entity.Document{ID: docID, KbID: datasetID, CreatedBy: owner, Status: &valid, ParserConfig: entity.JSONMap{}},
		&entity.IngestionTask{ID: taskID, DocumentID: docID, DatasetID: datasetID, UserID: owner, Status: common.RUNNING, PipelineLogID: &runID},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	router := gin.New()
	if err := clientocr.RegisterRoutes(router, handler.NewAuthHandler().AuthMiddleware(), db); err != nil {
		t.Fatal(err)
	}
	tlsServer := httptest.NewTLSServer(router)
	defer tlsServer.Close()
	if _, err := clientocr.Parse(t.Context(), db, docID, taskID, "deepdoc", func(context.Context) ([]byte, error) { return []byte("public input bytes"), nil }, "source-one", 1); !errors.Is(err, clientocr.ErrPending) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var attempts atomic.Int32
	a := makeTestAgent(t, tlsServer, testExecutor{parse: func(context.Context, []byte) (*clientocr.Result, error) {
		if attempts.Add(1) == 1 {
			return nil, errEngineNotReady
		}
		return testResult(), nil
	}}, func(event Event) {
		if event.State == "job_submitted" {
			cancel()
		}
	})
	if err := a.run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("real authenticated agent failed", err)
	}
	if attempts.Load() != 2 {
		t.Fatal("real broker did not requeue and complete transiently failed work")
	}
	if result, err := clientocr.Parse(t.Context(), db, docID, taskID, "deepdoc", nil, "source-one", 1); err != nil || result.Items[0]["text"] != "public OCR result" {
		t.Fatal("real API-key result did not reach the server", err)
	}
	var devices []struct {
		Ready  bool `json:"ready"`
		Online bool `json:"online"`
	}
	if err := a.rpc(t.Context(), "GET", "/v1/client_ocr/devices", nil, "", &devices); err != nil || len(devices) != 1 || devices[0].Ready || devices[0].Online {
		t.Fatal("clean shutdown did not immediately mark the client offline", err)
	}
	if _, err := clientocr.Parse(t.Context(), db, docID, taskID, "deepdoc", func(context.Context) ([]byte, error) { return []byte("another public input"), nil }, "source-two", 1); !errors.Is(err, clientocr.ErrPending) {
		t.Fatal(err)
	}
	bobConfig := testConfig(t, tlsServer)
	if err := os.WriteFile(bobConfig.APIKeyFile, []byte("public-bob-personal-key"), 0600); err != nil {
		t.Fatal(err)
	}
	other, err := newAgent(bobConfig, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer other.http.CloseIdleConnections()
	if err := other.register(t.Context()); err != nil {
		t.Fatal(err)
	}
	other.ready.Store(true)
	if err := other.heartbeat(t.Context()); err != nil {
		t.Fatal(err)
	}
	token, err := requestID()
	if err != nil {
		t.Fatal(err)
	}
	if claim, _, err := other.claim(t.Context(), token); err != nil || claim != nil {
		t.Fatal("team member claimed another uploader's OCR job", err)
	}
	if err := db.Model(&entity.User{}).Where("id = ?", owner).Update("is_active", "0").Error; err != nil {
		t.Fatal(err)
	}
	if err := a.rpc(t.Context(), "GET", "/v1/client_ocr/devices", nil, "", &devices); statusOf(err) != 401 {
		t.Fatal("disabled account's old API key still authenticated", err)
	}
}
