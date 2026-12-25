package clientocr

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	"ragflow/internal/storage"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func testPDFInput(value string) func(context.Context) ([]byte, error) {
	return func(context.Context) ([]byte, error) { return []byte(value), nil }
}

func TestRegistrationNameUsesCharactersRatherThanUTF8Bytes(t *testing.T) {
	b := newTestBroker(t)
	for _, count := range []int{128, 129} {
		body, _ := json.Marshal(map[string]any{"engine": "deepdoc", "instance_id": aliceInstance, "name": strings.Repeat("한", count)})
		response := b.call("alice", "POST", "/v1/client_ocr/devices", string(body), "", "")
		expected := 200
		if count > 128 {
			expected = 400
		}
		if response.Code != expected {
			t.Fatalf("name %d characters: status=%d expected=%d", count, response.Code, expected)
		}
	}
}

func TestPullQueuedRunningAndCompletedJobsDoNotRebuildPDFWindows(t *testing.T) {
	b := newTestBroker(t)
	loads := 0
	load := func(context.Context) ([]byte, error) {
		loads++
		return []byte("public PDF window"), nil
	}
	for range 3 {
		if _, err := b.parse(t.Context(), "doc-alice", "task-alice", "deepdoc", load, "same-source", 2); !errors.Is(err, ErrPending) {
			t.Fatal(err)
		}
	}
	if loads != 1 {
		t.Fatalf("queued retries rebuilt the PDF %d times", loads)
	}
	b.enroll(t, "alice", aliceInstance)
	claim := b.claimHTTP(t, "alice", aliceInstance, firstToken)
	if claim == nil {
		t.Fatal("job not claimable")
	}
	if _, err := b.parse(t.Context(), "doc-alice", "task-alice", "deepdoc", load, "same-source", 2); !errors.Is(err, ErrPending) {
		t.Fatal(err)
	}
	response := b.call("alice", "PUT", claim.ResultPath, validResult, aliceInstance, firstToken)
	if response.Code != 200 {
		t.Fatal(response.Code, response.Body)
	}
	if _, err := b.parse(t.Context(), "doc-alice", "task-alice", "deepdoc", load, "same-source", 2); err != nil {
		t.Fatal(err)
	}
	if loads != 1 {
		t.Fatal("running or completed window was rebuilt", loads)
	}
}

const (
	aliceInstance = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	bobInstance   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	newInstance   = "cccccccccccccccccccccccccccccccc"
	firstToken    = "11111111111111111111111111111111"
	secondToken   = "22222222222222222222222222222222"
)

type testBroker struct {
	*broker
	engine *gin.Engine
	clock  time.Time
}

func newTestBroker(t *testing.T) *testBroker {
	t.Helper()
	t.Setenv("LIG_DOCUMENT_PASSWORD_KEY", "")
	t.Setenv("RAGFLOW_SECRET_KEY", "")
	db, err := gorm.Open(sqlite.Open("file:"+url.QueryEscape(t.Name())+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	if err := db.AutoMigrate(&entity.Document{}, &entity.IngestionTask{}, &entity.Knowledgebase{}, &entity.UserTenant{}); err != nil {
		t.Fatal(err)
	}
	valid := string(entity.StatusValid)
	for _, owner := range []string{"alice", "bob"} {
		run := "run-" + owner
		for _, row := range []any{
			&entity.Knowledgebase{ID: "kb-" + owner, TenantID: owner, CreatedBy: owner, Permission: "team", Status: &valid},
			&entity.UserTenant{ID: "member-" + owner, UserID: owner, TenantID: owner, Role: "owner", Status: &valid},
			&entity.Document{ID: "doc-" + owner, KbID: "kb-" + owner, CreatedBy: owner, Status: &valid, ParserConfig: entity.JSONMap{}},
			&entity.IngestionTask{ID: "task-" + owner, DocumentID: "doc-" + owner, DatasetID: "kb-" + owner, UserID: owner, Status: common.RUNNING, PipelineLogID: &run},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.Create(&entity.UserTenant{ID: "bob-in-alice-team", UserID: "bob", TenantID: "alice", Role: "normal", Status: &valid}).Error; err != nil {
		t.Fatal(err)
	}
	test := &testBroker{clock: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC), engine: gin.New()}
	test.broker = &broker{db: db, store: storage.NewMemoryStorage(), now: func() time.Time { return test.clock }}
	authenticate := func(c *gin.Context) {
		c.Request = c.Request.WithContext(permission.WithIdentity(c.Request.Context(), c.GetHeader("X-Test-User"), ""))
		c.Next()
	}
	if err := registerRoutes(test.engine, authenticate, test.broker); err != nil {
		t.Fatal(err)
	}
	return test
}

func (b *testBroker) call(user, method, path, body, instance, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Test-User", user)
	request.Header.Set("X-OCR-Instance", instance)
	request.Header.Set("X-OCR-Lease", token)
	response := httptest.NewRecorder()
	b.engine.ServeHTTP(response, request)
	return response
}

func (b *testBroker) enroll(t *testing.T, owner, instance string) {
	t.Helper()
	response := b.call(owner, "POST", "/v1/client_ocr/devices", `{"engine":"deepdoc","instance_id":"`+instance+`","name":"Personal PC","ready":true}`, "", "")
	if response.Code != 200 {
		t.Fatalf("enroll: %d %s", response.Code, response.Body)
	}
}

func (b *testBroker) stage(t *testing.T, owner, source string) job {
	t.Helper()
	if _, err := b.parse(t.Context(), "doc-"+owner, "task-"+owner, "deepdoc", testPDFInput("public PDF job input"), source, 2); !errors.Is(err, ErrPending) {
		t.Fatalf("stage: %v", err)
	}
	var row job
	if err := b.db.Where("owner_id = ?", owner).Order("created_at DESC, id").Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row
}

func (b *testBroker) claimHTTP(t *testing.T, owner, instance, token string) *Claim {
	t.Helper()
	response := b.call(owner, "POST", "/v1/client_ocr/devices/deepdoc/claim", `{"instance_id":"`+instance+`","claim_id":"`+token+`"}`, "", "")
	if response.Code != 200 {
		t.Fatalf("claim: %d %s", response.Code, response.Body)
	}
	var envelope struct {
		Data *Claim `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.Data
}

const validResult = `{"protocol":2,"items":[{"doc_type_kwd":"text","text":"한국어 본문","page_number":1,"positions":[[1,10,100,20,40]]},{"doc_type_kwd":"table","positions":[[2,10,100,50,80]],"table":{"rows":[{"cells":[{"text":"표"}]}]}}]}`

func TestPullProtocolPreservesOwnershipAndHasNoDeviceKeyring(t *testing.T) {
	b := newTestBroker(t)
	b.enroll(t, "alice", aliceInstance)
	b.enroll(t, "bob", bobInstance)
	alice := b.stage(t, "alice", "source-a")
	if claim := b.claimHTTP(t, "bob", bobInstance, secondToken); claim != nil {
		t.Fatal("team member received uploader's job")
	}
	claim := b.claimHTTP(t, "alice", aliceInstance, firstToken)
	if claim == nil || claim.ID != alice.ID || claim.PageCount != 2 || !strings.HasPrefix(claim.InputPath, "/v1/client_ocr/jobs/") {
		t.Fatal("invalid claim", claim)
	}
	if again := b.claimHTTP(t, "alice", aliceInstance, firstToken); again == nil || again.ID != claim.ID {
		t.Fatal("lost-response claim not idempotent")
	}
	response := b.call("bob", "GET", claim.InputPath, "", bobInstance, firstToken)
	if response.Code != 409 || strings.Contains(response.Body.String(), "public PDF") {
		t.Fatal("input leaked across accounts")
	}
	response = b.call("alice", "GET", claim.InputPath, "", aliceInstance, firstToken)
	if response.Code != 200 || response.Body.String() != "public PDF job input" {
		t.Fatal("input unavailable", response.Code, response.Body)
	}
	for _, body := range []string{validResult, validResult} {
		response = b.call("alice", "PUT", claim.ResultPath, body, aliceInstance, firstToken)
		if response.Code != 200 {
			t.Fatalf("result/duplicate: %d %s", response.Code, response.Body)
		}
	}
	result, err := b.parse(t.Context(), "doc-alice", "task-alice", "deepdoc", nil, "source-a", 2)
	if err != nil || len(result.Items) != 2 || result.Items[0]["text"] != "한국어 본문" {
		t.Fatalf("durable result: %v", err)
	}
	response = b.call("alice", "GET", "/v1/client_ocr/devices", "", "", "")
	for _, forbidden := range []string{"lease", "token", "certificate", "config", bobInstance, "owner_id"} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Fatal("registry leaked internal/foreign state", forbidden)
		}
	}
	if response.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("registry is cacheable")
	}
	if b.call("", "GET", "/v1/client_ocr/devices", "", "", "").Code != 401 {
		t.Fatal("anonymous registry access")
	}
}

func TestPullLeaseExpiryRestartAndStaleResults(t *testing.T) {
	b := newTestBroker(t)
	b.enroll(t, "alice", aliceInstance)
	b.stage(t, "alice", "source-a")
	first := b.claimHTTP(t, "alice", aliceInstance, firstToken)
	b.clock = b.clock.Add(leaseDuration + time.Second)
	if response := b.call("alice", "POST", first.RenewPath, "", aliceInstance, firstToken); response.Code != 409 {
		t.Fatal("expired lease renewed", response.Code)
	}
	b.enroll(t, "alice", newInstance)
	second := b.claimHTTP(t, "alice", newInstance, secondToken)
	if second == nil || second.ID != first.ID {
		t.Fatal("restart did not recover queued work")
	}
	if response := b.call("alice", "PUT", first.ResultPath, validResult, aliceInstance, firstToken); response.Code != 409 {
		t.Fatal("previous client result accepted")
	}
	if response := b.call("alice", "POST", second.RenewPath, "", newInstance, secondToken); response.Code != 200 {
		t.Fatal("current lease not renewed", response.Code)
	}
	if response := b.call("alice", "PUT", second.ResultPath, validResult, newInstance, secondToken); response.Code != 200 {
		t.Fatal("recovered job failed", response.Code, response.Body)
	}
}

func TestPullCancellationRunReplacementAndCleanup(t *testing.T) {
	b := newTestBroker(t)
	b.enroll(t, "alice", aliceInstance)
	row := b.stage(t, "alice", "source-a")
	claim := b.claimHTTP(t, "alice", aliceInstance, firstToken)
	if err := b.db.Model(&entity.IngestionTask{}).Where("id = ?", "task-alice").Update("pipeline_log_id", "replacement-run").Error; err != nil {
		t.Fatal(err)
	}
	if response := b.call("alice", "PUT", claim.ResultPath, validResult, aliceInstance, firstToken); response.Code != 409 {
		t.Fatal("superseded result accepted")
	}
	if err := b.cleanupTask(t.Context(), "task-alice"); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := b.db.Model(&job{}).Where("id = ?", row.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("stale job retained", err)
	}
	if _, err := b.store.Get(t.Context(), jobBucket, row.InputKey); err == nil {
		t.Fatal("decrypted staged PDF retained after cleanup")
	}
	b.stage(t, "alice", "source-a")
	if err := b.cleanupTask(t.Context(), "task-alice"); err != nil {
		t.Fatal(err)
	}
	if err := b.db.Model(&job{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("live replacement run removed")
	}
	if err := b.db.Model(&entity.IngestionTask{}).Where("id = ?", "task-alice").Update("status", common.STOPPING).Error; err != nil {
		t.Fatal(err)
	}
	if claim := b.claimHTTP(t, "alice", aliceInstance, secondToken); claim != nil {
		t.Fatal("cancelled run assigned")
	}
}

func TestPullRejectsInvalidResultsAndInjectedRegistrationFields(t *testing.T) {
	b := newTestBroker(t)
	for _, extra := range []string{`"owner_id":"bob"`, `"url":"https://127.0.0.1:9380"`, `"token":"extra-device-key"`, `"certificate":"unused"`} {
		response := b.call("alice", "POST", "/v1/client_ocr/devices", `{"engine":"deepdoc","instance_id":"`+aliceInstance+`",`+extra+`}`, "", "")
		if response.Code != 400 {
			t.Fatal("obsolete/injected field accepted", extra)
		}
	}
	b.enroll(t, "alice", aliceInstance)
	b.stage(t, "alice", "source-a")
	claim := b.claimHTTP(t, "alice", aliceInstance, firstToken)
	for _, result := range []string{`{"sections":[]}`, `{"protocol":2,"items":null}`, `{"protocol":2,"items":[{"doc_type_kwd":"text","text":"x","positions":[[3,1,2,3,4]]}]}`, `{"protocol":2,"items":[{"doc_type_kwd":"text","text":"x","page_number":1.5}]}`, `{"protocol":2,"items":[{"doc_type_kwd":"text","text":"x","positions":[[1,4,2,3,4]]}]}`, `{"protocol":2,"items":[{"doc_type_kwd":"image","image":"http://127.0.0.1/private"}]}`, `{"protocol":2,"items":[{"doc_type_kwd":"image","media_ref":{"path":"/etc/passwd"}}]}`, validResult + `{}`} {
		if response := b.call("alice", "PUT", claim.ResultPath, result, aliceInstance, firstToken); response.Code != 400 {
			t.Fatal("invalid result accepted", response.Code, result)
		}
	}
}

func TestPullTransientFailureRetriesAndPermanentFailureIsReported(t *testing.T) {
	b := newTestBroker(t)
	b.enroll(t, "alice", aliceInstance)
	b.stage(t, "alice", "source-a")
	claim := b.claimHTTP(t, "alice", aliceInstance, firstToken)
	response := b.call("alice", "POST", claim.FailurePath, `{"code":"OUT_OF_MEMORY"}`, aliceInstance, firstToken)
	if response.Code != 200 {
		t.Fatal(response.Code, response.Body)
	}
	claim = b.claimHTTP(t, "alice", aliceInstance, secondToken)
	response = b.call("alice", "POST", claim.FailurePath, `{"code":"PARSE_FAILED"}`, aliceInstance, secondToken)
	if response.Code != 200 {
		t.Fatal(response.Code, response.Body)
	}
	_, err := b.parse(t.Context(), "doc-alice", "task-alice", "deepdoc", nil, "source-a", 2)
	if err == nil || errors.Is(err, ErrPending) || !strings.Contains(err.Error(), "PARSE_FAILED") {
		t.Fatal("permanent failure hidden", err)
	}
}

func TestPullClaimsDoNotGiveOneClientMultipleJobs(t *testing.T) {
	b := newTestBroker(t)
	b.enroll(t, "alice", aliceInstance)
	b.stage(t, "alice", "source-a")
	b.stage(t, "alice", "source-b")
	var group sync.WaitGroup
	for _, token := range []string{firstToken, secondToken} {
		group.Go(func() {
			ctx := permission.WithIdentity(context.Background(), "alice", "")
			_, _ = b.claim(ctx, "alice", "deepdoc", aliceInstance, token)
		})
	}
	group.Wait()
	var count int64
	if err := b.db.Model(&job{}).Where("state = ?", "running").Count(&count).Error; err != nil || count != 1 {
		t.Fatal("one client received multiple concurrent leases", count, err)
	}
}

type failingInputStore struct {
	objectStore
	fail bool
}

func (s *failingInputStore) Put(ctx context.Context, bucket, key string, data []byte, tenant ...string) error {
	if s.fail {
		return errors.New("simulated object storage restart")
	}
	return s.objectStore.Put(ctx, bucket, key, data, tenant...)
}

func TestPullInputUploadRecoversFromSharedStorageRestart(t *testing.T) {
	b := newTestBroker(t)
	store := &failingInputStore{objectStore: b.store, fail: true}
	b.store = store
	if _, err := b.parse(t.Context(), "doc-alice", "task-alice", "deepdoc", testPDFInput("public PDF input"), "source-a", 2); !errors.Is(err, ErrPending) {
		t.Fatal("storage outage permanently failed a document", err)
	}
	var row job
	if err := b.db.Take(&row).Error; err != nil || row.State != "staging" || row.InputKey == "" {
		t.Fatal("staging intent lost", err)
	}
	store.fail = false
	if _, err := b.parse(t.Context(), "doc-alice", "task-alice", "deepdoc", testPDFInput("public PDF input"), "source-a", 2); !errors.Is(err, ErrPending) {
		t.Fatal("recovered input could not queue", err)
	}
	if err := b.db.Where("id = ?", row.ID).Take(&row).Error; err != nil || row.State != "queued" {
		t.Fatal("staging row did not recover", err)
	}
	var count int64
	if err := b.db.Model(&job{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("storage restart duplicated queue entries", err)
	}
}

func TestPullClaimDiscardsSupersededActiveRunWithoutWaitingForExpiry(t *testing.T) {
	b := newTestBroker(t)
	b.enroll(t, "alice", aliceInstance)
	b.stage(t, "alice", "source-a")
	old := b.claimHTTP(t, "alice", aliceInstance, firstToken)
	if err := b.db.Model(&entity.IngestionTask{}).Where("id = ?", "task-alice").Update("pipeline_log_id", "replacement").Error; err != nil {
		t.Fatal(err)
	}
	b.stage(t, "alice", "source-a")
	current := b.claimHTTP(t, "alice", aliceInstance, secondToken)
	if current == nil || current.ID == old.ID {
		t.Fatal("new run waited for an obsolete active lease")
	}
	if response := b.call("alice", "GET", old.InputPath, "", aliceInstance, firstToken); response.Code != 409 {
		t.Fatal("superseded input remained accessible")
	}
}
