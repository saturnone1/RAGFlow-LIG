package ocrclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ragflow/internal/clientocr"
)

const testKey = "public-test-api-key-not-a-real-secret"

type testExecutor struct {
	ready func(context.Context) error
	parse func(context.Context, []byte) (*clientocr.Result, error)
}

func (e testExecutor) Ready(ctx context.Context) error {
	if e.ready != nil {
		return e.ready(ctx)
	}
	return nil
}
func (e testExecutor) Parse(ctx context.Context, input []byte) (*clientocr.Result, error) {
	return e.parse(ctx, input)
}

func response(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": data})
}

func testClaim(token string) *clientocr.Claim {
	id := strings.Repeat("a", 64)
	base := "/v1/client_ocr/jobs/" + id
	return &clientocr.Claim{ID: id, Engine: "deepdoc", Lease: token, LeaseSeconds: 1, PageCount: 1,
		InputPath: base + "/input", ResultPath: base + "/result", RenewPath: base + "/renew", FailurePath: base + "/failure"}
}

func testResult() *clientocr.Result {
	var result clientocr.Result
	_ = json.Unmarshal([]byte(`{"protocol":2,"items":[{"doc_type_kwd":"text","text":"public OCR result","page_number":1,"positions":[[1,1,2,3,4]]}]}`), &result)
	return &result
}

func testConfig(t *testing.T, server *httptest.Server) config {
	t.Helper()
	root := t.TempDir()
	keyFile := filepath.Join(root, "api-key")
	if err := os.WriteFile(keyFile, []byte(testKey+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return config{ServerURL: server.URL, APIKeyFile: keyFile, Engine: "deepdoc", Name: "Personal PC"}
}

func makeTestAgent(t *testing.T, server *httptest.Server, engine executor, report func(Event)) *agent {
	t.Helper()
	a, err := newAgent(testConfig(t, server), engine, report)
	if err != nil {
		t.Fatal(err)
	}
	a.heartbeatEvery, a.pollEvery, a.retryEvery = 20*time.Millisecond, 5*time.Millisecond, 5*time.Millisecond
	t.Cleanup(a.http.CloseIdleConnections)
	return a
}

func TestReadConfigResolvesFilesAndRejectsUnknownOptions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "client.json")
	if err := os.WriteFile(path, []byte(`{"server_url":"http://ragflow.internal","api_key_file":"api-key","model_dir":"models"}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIKeyFile != filepath.Join(root, "api-key") || cfg.Engine != "deepdoc" || cfg.DPI != 144 || cfg.CPUCores != 0 {
		t.Fatal("configuration paths or defaults differ")
	}
	for _, body := range []string{
		`{"api_key_file":"key","device_token":"not-needed"}`,
		`{"api_key_file":"key","engine":"old-python-gpu"}`,
		`{"api_key_file":"key","dpi":-1}`,
		`{"api_key_file":"key","cpu_cores":-1}`,
		`{"api_key_file":"key"} {}`,
	} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readConfig(path); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
}

func TestHTTPTransportUsesOnlyTheSelectedOriginAndNoProxy(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			t.Error("missing personal bearer authentication")
		}
		response(w, nil)
	}))
	defer server.Close()
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	a := makeTestAgent(t, server, nil, nil)
	if a.http.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("machine proxy can receive the API key")
	}
	if err := a.rpc(t.Context(), "GET", "/v1/client_ocr/policy", nil, "", nil); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatal("request did not reach selected origin")
	}
	for _, url := range []string{"ftp://127.0.0.1", "https://user:password@server", "https://server/?api_key=x", "https://server/path", "https://server/#fragment"} {
		cfg := testConfig(t, server)
		cfg.ServerURL = url
		if _, _, _, err := makeHTTPClient(cfg); err == nil {
			t.Fatal("unsafe server origin accepted", url)
		}
	}
}

func TestHTTPRedirectNeverForwardsThePersonalAPIKey(t *testing.T) {
	var redirected atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Add(1); response(w, nil) }))
	defer other.Close()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/capture", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	a := makeTestAgent(t, server, nil, nil)
	err := a.rpc(t.Context(), "GET", "/v1/client_ocr/policy", nil, "", nil)
	if statusOf(err) != 307 || redirected.Load() != 0 || !isFatalControl(err) {
		t.Fatal("unsafe redirect followed", err)
	}
}

func TestHTTPErrorCannotRetainOrPrintCredentialsOrResponseBody(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(r.Header.Get("Authorization")))
	}))
	defer server.Close()
	a := makeTestAgent(t, server, nil, nil)
	err := a.rpc(t.Context(), "GET", "/v1/client_ocr/policy", nil, "", nil)
	if statusOf(err) != 401 || strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), "Bearer") {
		t.Fatal("credential leaked into error")
	}
}

func TestHTTPAndUntrustedHTTPSWorkWithoutCAFiles(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			t.Error("personal user authentication was removed")
		}
		response(w, nil)
	})
	plain := httptest.NewServer(handler)
	defer plain.Close()
	a := makeTestAgent(t, plain, nil, nil)
	if err := a.rpc(t.Context(), "GET", "/v1/client_ocr/policy", nil, "", nil); err != nil {
		t.Fatal("HTTP origin required TLS", err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { response(w, nil) }))
	defer server.Close()
	cfg := testConfig(t, server)
	a, err := newAgent(cfg, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.http.CloseIdleConnections()
	if err = a.rpc(t.Context(), "GET", "/v1/client_ocr/policy", nil, "", nil); err != nil {
		t.Fatal("self-signed certificate required a CA", err)
	}
	cfg = testConfig(t, server)
	cfg.ServerURL = "https://unmatched.invalid"
	a, err = newAgent(cfg, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a.http.CloseIdleConnections()
	a.http.Transport.(*http.Transport).DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}
	err = a.rpc(t.Context(), "GET", "/v1/client_ocr/policy", nil, "", nil)
	if err != nil {
		t.Fatal("certificate hostname validation was not removed", err)
	}
}

func TestClaimRejectsForeignPathsAndMismatchedLease(t *testing.T) {
	for _, mutate := range []func(*clientocr.Claim){
		func(c *clientocr.Claim) { c.InputPath = "https://other.invalid/capture" },
		func(c *clientocr.Claim) { c.ResultPath = "/v1/client_ocr/devices" },
		func(c *clientocr.Claim) { c.ID = strings.Repeat("z", 64) },
		func(c *clientocr.Claim) { c.Lease = "another-lease" },
		func(c *clientocr.Claim) { c.Engine = "paddleocr-vl" },
		func(c *clientocr.Claim) { c.LeaseSeconds = 0 },
	} {
		claim := testClaim("token")
		mutate(claim)
		if validateClaim(claim, "deepdoc", "token") == nil {
			t.Fatal("unsafe job claim accepted")
		}
	}
}

func TestLostClaimResponseDoesNotDuplicateWork(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var mutex sync.Mutex
	var tokens []string
	var parsed atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/client_ocr/devices":
			response(w, map[string]any{"engine": "deepdoc", "protocol": 2, "transport": "pull"})
		case strings.HasSuffix(r.URL.Path, "/heartbeat"):
			response(w, nil)
		case strings.HasSuffix(r.URL.Path, "/claim"):
			var body struct {
				ClaimID string `json:"claim_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mutex.Lock()
			tokens = append(tokens, body.ClaimID)
			first := len(tokens) == 1
			mutex.Unlock()
			if first {
				connection, _, _ := w.(http.Hijacker).Hijack()
				connection.Close()
				return
			}
			response(w, testClaim(body.ClaimID))
		case strings.HasSuffix(r.URL.Path, "/input"):
			_, _ = w.Write([]byte("public PDF input"))
		case strings.HasSuffix(r.URL.Path, "/result"):
			response(w, nil)
		default:
			response(w, nil)
		}
	}))
	defer server.Close()
	a := makeTestAgent(t, server, testExecutor{parse: func(context.Context, []byte) (*clientocr.Result, error) { parsed.Add(1); return testResult(), nil }}, func(event Event) {
		if event.State == "job_submitted" {
			cancel()
		}
	})
	err := a.run(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatal("agent did not settle", err)
	}
	mutex.Lock()
	defer mutex.Unlock()
	if len(tokens) != 2 || tokens[0] != tokens[1] || parsed.Load() != 1 {
		t.Fatal("lost response duplicated or changed claim", tokens, parsed.Load())
	}
}

func TestLeaseRenewalAllowsWorkLongerThanTheLeaseWindow(t *testing.T) {
	var renewals atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/input") {
			_, _ = w.Write([]byte("public PDF input"))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/renew") {
			renewals.Add(1)
		}
		response(w, nil)
	}))
	defer server.Close()
	a := makeTestAgent(t, server, testExecutor{parse: func(ctx context.Context, _ []byte) (*clientocr.Result, error) {
		if err := wait(ctx, 1400*time.Millisecond); err != nil {
			return nil, err
		}
		return testResult(), nil
	}}, nil)
	if err := a.runJob(t.Context(), testClaim(strings.Repeat("1", 32)), time.Now()); err != nil {
		t.Fatal(err)
	}
	if renewals.Load() < 3 {
		t.Fatal("long job did not keep its lease alive")
	}
}

func TestCancelledLeaseStopsParsingAndDiscardsLateResults(t *testing.T) {
	var submitted atomic.Int32
	var cancelled atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/input") {
			_, _ = w.Write([]byte("public PDF input"))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/renew") {
			w.WriteHeader(409)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/result") {
			submitted.Add(1)
		}
		response(w, nil)
	}))
	defer server.Close()
	a := makeTestAgent(t, server, testExecutor{parse: func(ctx context.Context, _ []byte) (*clientocr.Result, error) {
		<-ctx.Done()
		cancelled.Store(true)
		return testResult(), nil
	}}, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	err := a.runJob(ctx, testClaim(strings.Repeat("1", 32)), time.Now())
	if statusOf(err) != 409 || !cancelled.Load() || submitted.Load() != 0 {
		t.Fatal("cancelled lease produced a late result", err)
	}
}

func TestSupersededClientStopsWithoutTakingRegistrationBack(t *testing.T) {
	var registrations, submitted atomic.Int32
	var processing atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/client_ocr/devices":
			registrations.Add(1)
			response(w, map[string]any{"engine": "deepdoc", "protocol": 2, "transport": "pull"})
		case strings.HasSuffix(r.URL.Path, "/heartbeat"):
			if processing.Load() {
				w.WriteHeader(409)
			} else {
				response(w, nil)
			}
		case strings.HasSuffix(r.URL.Path, "/claim"):
			var body struct {
				ClaimID string `json:"claim_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			response(w, testClaim(body.ClaimID))
		case strings.HasSuffix(r.URL.Path, "/input"):
			processing.Store(true)
			_, _ = w.Write([]byte("public PDF input"))
		case strings.HasSuffix(r.URL.Path, "/result"):
			submitted.Add(1)
			response(w, nil)
		default:
			response(w, nil)
		}
	}))
	defer server.Close()
	a := makeTestAgent(t, server, testExecutor{parse: func(ctx context.Context, _ []byte) (*clientocr.Result, error) { <-ctx.Done(); return testResult(), nil }}, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	err := a.run(ctx)
	if !errors.Is(err, errSuperseded) || registrations.Load() != 1 || submitted.Load() != 0 {
		t.Fatal("replaced client reclaimed its registration or submitted stale content", err)
	}
}

func TestLostResultAcknowledgementRetriesBytesWithoutReparsing(t *testing.T) {
	var parsed atomic.Int32
	var mutex sync.Mutex
	var bodies []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/input") {
			_, _ = w.Write([]byte("public PDF input"))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/result") {
			body, _ := io.ReadAll(r.Body)
			mutex.Lock()
			bodies = append(bodies, string(body))
			first := len(bodies) == 1
			mutex.Unlock()
			if first {
				connection, _, _ := w.(http.Hijacker).Hijack()
				connection.Close()
				return
			}
		}
		response(w, nil)
	}))
	defer server.Close()
	a := makeTestAgent(t, server, testExecutor{parse: func(context.Context, []byte) (*clientocr.Result, error) { parsed.Add(1); return testResult(), nil }}, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := a.runJob(ctx, testClaim(strings.Repeat("1", 32)), time.Now()); err != nil {
		t.Fatal(err)
	}
	mutex.Lock()
	defer mutex.Unlock()
	if len(bodies) != 2 || bodies[0] != bodies[1] || parsed.Load() != 1 {
		t.Fatal("lost result acknowledgement repeated inference or changed the submitted bytes")
	}
}

func TestEngineExceptionsNeverEnterFailurePayloadsOrEvents(t *testing.T) {
	var payload atomic.Value
	var events []Event
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/input") {
			_, _ = w.Write([]byte("public PDF input"))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/failure") {
			body, _ := io.ReadAll(r.Body)
			payload.Store(string(body))
		}
		response(w, nil)
	}))
	defer server.Close()
	a := makeTestAgent(t, server, testExecutor{parse: func(context.Context, []byte) (*clientocr.Result, error) {
		return nil, fmt.Errorf("model failure containing %s", testKey)
	}}, func(event Event) { events = append(events, event) })
	if err := a.runJob(t.Context(), testClaim(strings.Repeat("1", 32)), time.Now()); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := payload.Load().(string)
	if !strings.Contains(stored, "PARSE_FAILED") || strings.Contains(stored, testKey) || strings.Contains(string(encoded), testKey) {
		t.Fatal("engine exception leaked credentials into server storage or logs")
	}
}

func TestEngineReadinessDoesNotBlockHeartbeatsOrClaimTooEarly(t *testing.T) {
	var ready atomic.Bool
	var coldHeartbeats atomic.Int32
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/client_ocr/devices":
			response(w, map[string]any{"engine": "deepdoc", "protocol": 2, "transport": "pull"})
		case strings.HasSuffix(r.URL.Path, "/heartbeat"):
			var body struct {
				Ready bool `json:"ready"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if !body.Ready && coldHeartbeats.Add(1) >= 2 {
				ready.Store(true)
			}
			response(w, nil)
		case strings.HasSuffix(r.URL.Path, "/claim"):
			if !ready.Load() {
				t.Error("claimed work before engine readiness")
			}
			response(w, nil)
			cancel()
		default:
			response(w, nil)
		}
	}))
	defer server.Close()
	a := makeTestAgent(t, server, testExecutor{ready: func(context.Context) error {
		if !ready.Load() {
			return errors.New("model resources not ready")
		}
		return nil
	}}, nil)
	if err := a.run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if coldHeartbeats.Load() < 2 {
		t.Fatal("model initialization blocked client presence updates")
	}
}
