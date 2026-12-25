//go:build integration

package clientocr

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	"ragflow/internal/storage"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMySQLPullNoopUpdatesAndConcurrentClaims(t *testing.T) {
	dsn := os.Getenv("LIG_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("requires an isolated MySQL test database")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	// Core schema migrations belong to dao.InitDB. This fixture only creates
	// missing core tables, and exercises our own schema on repeated startups.
	for _, model := range []any{&entity.Document{}, &entity.IngestionTask{}, &entity.Knowledgebase{}, &entity.UserTenant{}} {
		if !db.Migrator().HasTable(model) {
			if err := db.AutoMigrate(model); err != nil {
				t.Fatal(err)
			}
		}
	}
	owner := common.GenerateUUID()
	docID, taskID, datasetID, runID := common.GenerateUUID(), common.GenerateUUID(), common.GenerateUUID(), common.GenerateUUID()
	valid := string(entity.StatusValid)
	for _, row := range []any{
		&entity.Knowledgebase{ID: datasetID, TenantID: owner, CreatedBy: owner, Permission: "me", Status: &valid},
		&entity.UserTenant{ID: common.GenerateUUID(), UserID: owner, TenantID: owner, Role: "owner", Status: &valid},
		&entity.Document{ID: docID, KbID: datasetID, CreatedBy: owner, Status: &valid, ParserConfig: entity.JSONMap{}},
		&entity.IngestionTask{ID: taskID, DocumentID: docID, DatasetID: datasetID, UserID: owner, Status: common.RUNNING, PipelineLogID: &runID},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	fixed := time.Now().UTC().Truncate(time.Millisecond)
	b := &broker{db: db, store: storage.NewMemoryStorage(), now: func() time.Time { return fixed }}
	engine := gin.New()
	if err := registerRoutes(engine, func(c *gin.Context) {
		c.Request = c.Request.WithContext(permission.WithIdentity(c.Request.Context(), owner, ""))
		c.Next()
	}, b); err != nil {
		t.Fatal(err)
	}
	row := device{ID: common.GenerateUUID(), OwnerID: owner, Engine: "deepdoc", InstanceID: aliceInstance, Ready: true, Name: "MySQL integration", LastSeen: fixed}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	noop := db.Model(&device{}).Where("id = ?", row.ID).UpdateColumn("last_seen", gorm.Expr("last_seen"))
	if noop.Error != nil || noop.RowsAffected != 0 {
		t.Fatalf("fixture must use MySQL changed-row semantics, got %d, %v", noop.RowsAffected, noop.Error)
	}
	control := func(path, body string) {
		t.Helper()
		request := httptest.NewRequest("POST", "/v1/client_ocr/devices/deepdoc/"+path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		if response.Code != 200 {
			t.Fatalf("idempotent MySQL %s rejected: %d %s", path, response.Code, response.Body)
		}
	}
	for range 2 {
		control("heartbeat", `{"instance_id":"`+aliceInstance+`","ready":true}`)
	}
	for range 2 {
		control("disconnect", `{"instance_id":"`+aliceInstance+`"}`)
	}
	control("heartbeat", `{"instance_id":"`+aliceInstance+`","ready":true}`)
	ctx := permission.WithIdentity(context.Background(), owner, "")
	for _, source := range []string{"first-window", "second-window"} {
		if _, err := b.parse(ctx, docID, taskID, "deepdoc", testPDFInput("public PDF test data"), source, 2); !errors.Is(err, ErrPending) {
			t.Fatal("stage failed", err)
		}
	}
	var group sync.WaitGroup
	var mutex sync.Mutex
	var claimed []*Claim
	for _, token := range []string{firstToken, secondToken} {
		group.Go(func() {
			claim, err := b.claim(ctx, owner, "deepdoc", aliceInstance, token)
			if err != nil && !errors.Is(err, errStale) {
				t.Errorf("concurrent claim failed: %v", err)
			}
			if claim != nil {
				mutex.Lock()
				claimed = append(claimed, claim)
				mutex.Unlock()
			}
		})
	}
	group.Wait()
	if len(claimed) != 1 {
		t.Fatalf("expected one leased job despite no-op MySQL row count, got %d", len(claimed))
	}
	claim := claimed[0]
	bound, err := b.bound(ctx, owner, aliceInstance, claim.Lease, claim.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	// fixed clocks intentionally make the renewal a no-op SQL UPDATE.
	for range 2 {
		if err := b.renew(ctx, bound); err != nil {
			t.Fatal("unchanged renewal rejected", err)
		}
	}
	var result Result
	if err := json.Unmarshal([]byte(validResult), &result); err != nil {
		t.Fatal(err)
	}
	if err := b.complete(ctx, bound, &result); err != nil {
		t.Fatal("result completion failed", err)
	}
	var completed job
	if err := db.Where("id = ?", bound.ID).Take(&completed).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := b.result(ctx, completed); err != nil {
		t.Fatal("durable result failed", err)
	}
	if err := b.sweep(ctx); err != nil {
		t.Fatal("MySQL object-reference sweep failed", err)
	}
	if _, err := b.result(ctx, completed); err != nil {
		t.Fatal("sweep deleted a published MySQL result", err)
	}
	if err := db.Model(&entity.IngestionTask{}).Where("id = ?", taskID).Update("status", common.COMPLETED).Error; err != nil {
		t.Fatal(err)
	}
	if err := b.cleanupTask(ctx, taskID); err != nil {
		t.Fatal(err)
	}
	if err := b.sweep(ctx); err != nil {
		t.Fatal("MySQL terminal sweep failed", err)
	}
	var intents int64
	if err := db.Model(&storedObject{}).Where("job_id = ?", bound.ID).Count(&intents).Error; err != nil || intents != 0 {
		t.Fatal("MySQL cleanup retained object intents", intents, err)
	}
}
