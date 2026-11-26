package ocrclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ragflow/internal/clientocr"
)

func TestConfigIgnoresRemovedCAAndCountsDeviceNameCharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.json")
	for _, ca := range []string{"", "/missing/server-ca.crt"} {
		body, _ := json.Marshal(map[string]any{"server_url": " http://127.0.0.1:9380/ ", "api_key_file": "api-key.txt", "ca_file": ca, "name": strings.Repeat("한", 128)})
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := readConfig(path)
		if err != nil || cfg.ServerURL != "http://127.0.0.1:9380/" || cfg.IgnoredCAFile != nil {
			t.Fatalf("unnecessary CA/name restriction: %v", err)
		}
		encoded, _ := json.Marshal(cfg)
		if strings.Contains(string(encoded), "ca_file") {
			t.Fatal("removed CA option was emitted again")
		}
	}
	for _, extra := range []map[string]any{{"name": strings.Repeat("한", 129)}, {"device_token": "not-needed"}} {
		extra["api_key_file"] = "key"
		body, _ := json.Marshal(extra)
		_ = os.WriteFile(path, body, 0600)
		if _, err := readConfig(path); err == nil {
			t.Fatal("invalid/unknown option accepted")
		}
	}
}

func TestRegistrationAndHeartbeatRecoverFromTransient404(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var registrations, heartbeats atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/client_ocr/devices":
			if registrations.Add(1) == 1 {
				w.WriteHeader(404)
				return
			}
			response(w, map[string]any{"engine": "deepdoc", "protocol": 2, "transport": "pull"})
		case strings.HasSuffix(r.URL.Path, "/heartbeat"):
			if heartbeats.Add(1) == 1 {
				w.WriteHeader(404)
				return
			}
			response(w, nil)
		case strings.HasSuffix(r.URL.Path, "/claim"):
			response(w, nil)
			cancel()
		default:
			response(w, nil)
		}
	}))
	defer server.Close()
	a := makeTestAgent(t, server, testExecutor{ready: func(context.Context) error {
		if heartbeats.Load() < 2 {
			return errEngineNotReady
		}
		return nil
	}}, nil)
	if err := a.run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("transient route failure stopped client: %v", err)
	}
	if registrations.Load() != 2 || heartbeats.Load() < 2 {
		t.Fatal("route did not recover without manual restart")
	}
}

func TestEngineOutageQueuesWorkAndWaitsForRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var healthy atomic.Bool
	healthy.Store(true)
	var claims, parses, submitted atomic.Int32
	var coldReported, prematureClaim atomic.Bool
	cold := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/client_ocr/devices":
			response(w, map[string]any{"engine": "deepdoc", "protocol": 2, "transport": "pull"})
		case strings.HasSuffix(r.URL.Path, "/heartbeat"):
			var body struct {
				Ready bool `json:"ready"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if !body.Ready && parses.Load() > 0 && coldReported.CompareAndSwap(false, true) {
				cold <- struct{}{}
			}
			response(w, nil)
		case strings.HasSuffix(r.URL.Path, "/claim"):
			claims.Add(1)
			if !healthy.Load() {
				prematureClaim.Store(true)
			}
			var body struct {
				ClaimID string `json:"claim_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			response(w, testClaim(body.ClaimID))
		case strings.HasSuffix(r.URL.Path, "/input"):
			_, _ = io.WriteString(w, "public fixture")
		case strings.HasSuffix(r.URL.Path, "/failure"):
			var body struct {
				Code string `json:"code"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Code != "ENGINE_NOT_READY" {
				t.Errorf("temporary outage failed document: %s", body.Code)
			}
			response(w, nil)
		case strings.HasSuffix(r.URL.Path, "/result"):
			submitted.Add(1)
			response(w, nil)
		default:
			response(w, nil)
		}
	}))
	defer server.Close()
	go func() {
		select {
		case <-cold:
			if wait(ctx, 40*time.Millisecond) == nil {
				healthy.Store(true)
			}
		case <-ctx.Done():
		}
	}()
	a := makeTestAgent(t, server, testExecutor{
		ready: func(context.Context) error {
			if !healthy.Load() {
				return errEngineNotReady
			}
			return nil
		},
		parse: func(context.Context, []byte) (*clientocr.Result, error) {
			if parses.Add(1) == 1 {
				healthy.Store(false)
				return nil, fmt.Errorf("temporary outage: %w", errEngineNotReady)
			}
			return testResult(), nil
		},
	}, func(event Event) {
		if event.State == "job_submitted" {
			cancel()
		}
	})
	if err := a.run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if !coldReported.Load() || prematureClaim.Load() || submitted.Load() != 1 || claims.Load() != 2 {
		t.Fatalf("failed recovery: cold=%v premature=%v submitted=%d claims=%d", coldReported.Load(), prematureClaim.Load(), submitted.Load(), claims.Load())
	}
}

func TestHeartbeatReadinessCannotBeOverwrittenByAnOlderRequest(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var calls, active, peak atomic.Int32
	var serverReady atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); now > old && !peak.CompareAndSwap(old, now); old = peak.Load() {
		}
		var body struct {
			Ready bool `json:"ready"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		serverReady.Store(body.Ready)
		response(w, nil)
	}))
	defer server.Close()
	a := makeTestAgent(t, server, nil, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 2)
	go func() { done <- a.heartbeat(ctx) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("first heartbeat did not arrive")
	}
	go func() { done <- a.setReady(ctx, true) }()
	_ = wait(ctx, 20*time.Millisecond)
	close(release)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 2 || peak.Load() != 1 || !serverReady.Load() {
		t.Fatalf("heartbeat order lost: calls=%d peak=%d ready=%v", calls.Load(), peak.Load(), serverReady.Load())
	}
}
