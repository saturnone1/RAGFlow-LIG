//go:build cgo

package ocrclient

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"ragflow/internal/clientocr"
)

func TestOCRWorkerSubprocess(t *testing.T) {
	if os.Args[len(os.Args)-1] != "ocr-worker-subprocess" {
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if err := runWorker(ctx); err != nil && ctx.Err() == nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func paddleFixture(t *testing.T, block <-chan struct{}) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var pages atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(200)
			return
		}
		if r.URL.Path != "/layout-parsing" || r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		var request struct {
			File      string `json:"file"`
			FileType  int    `json:"fileType"`
			Algorithm string `json:"algorithm"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if request.FileType != 1 || request.Algorithm != "PaddleOCR-VL" {
			t.Errorf("wrong image contract: type=%d algorithm=%s", request.FileType, request.Algorithm)
		}
		raster, err := png.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(request.File)))
		if err != nil {
			t.Error("request was not one PNG page")
			w.WriteHeader(400)
			return
		}
		pages.Add(1)
		if block != nil {
			select {
			case <-block:
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		response := map[string]any{"result": map[string]any{"layoutParsingResults": []any{map[string]any{"prunedResult": map[string]any{
			"width": raster.Width, "height": raster.Height, "parsing_res_list": []any{
				map[string]any{"block_label": "text", "block_content": "한국어 본문", "block_bbox": []int{10, 10, 100, 40}},
				map[string]any{"block_label": "image", "block_content": "", "block_bbox": []int{10, 50, 100, 100}},
				map[string]any{"block_label": "table", "block_content": "| A | B |\n|---|---|\n| 1 | 2 |", "block_bbox": []int{10, 110, 150, 160}},
			},
		}}}}}
		if err := json.NewEncoder(w).Encode(response); err != nil && r.Context().Err() == nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	return server, &pages
}

func pageFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../deepdoc/parser/pdf/pdfium/testdata/page_sizes.pdf")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func testIsolated(cfg engineConfig) *isolatedExecutor {
	e := newIsolatedExecutor(cfg)
	e.newCommand = func() (*exec.Cmd, error) {
		return exec.Command(os.Args[0], "-test.run=TestOCRWorkerSubprocess", "--", "ocr-worker-subprocess"), nil
	}
	return e
}

func TestPaddleVLPagesAndMediaThroughIsolatedWorker(t *testing.T) {
	server, pages := paddleFixture(t, nil)
	e := testIsolated(engineConfig{Engine: "paddleocr-vl", PaddleURL: server.URL + "/layout-parsing", DPI: 144})
	defer e.close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if err := e.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	firstPID := e.command.Process.Pid
	for range 2 {
		result, err := e.Parse(ctx, pageFixture(t))
		if err != nil {
			t.Fatal(err)
		}
		if err := clientocr.ValidateResult(result, 3); err != nil {
			t.Fatal(err)
		}
		images, tables, texts := 0, 0, 0
		for _, item := range result.Items {
			switch item["doc_type_kwd"] {
			case "image":
				images++
				if !strings.HasPrefix(item["image"].(string), "data:image/png;base64,") {
					t.Fatal("figure lost inline pixels")
				}
			case "table":
				tables++
			case "text":
				if strings.Contains(item["text"].(string), "한국어") {
					texts++
				}
			}
		}
		if images != 3 || tables != 3 || texts != 3 {
			t.Fatalf("lost pages, figures or tables: images=%d tables=%d texts=%d", images, tables, texts)
		}
		if e.command.Process.Pid != firstPID {
			t.Fatal("worker was restarted between documents")
		}
	}
	if pages.Load() != 6 {
		t.Fatalf("OCR calls=%d, want exactly one per PDF page", pages.Load())
	}
}

func TestIsolatedWorkerCancellationStopsAndRestarts(t *testing.T) {
	unblock := make(chan struct{})
	server, pages := paddleFixture(t, unblock)
	e := testIsolated(engineConfig{Engine: "paddleocr-vl", PaddleURL: server.URL + "/layout-parsing", DPI: 144})
	e.grace = 100 * time.Millisecond
	defer e.close()
	ctx, cancel := context.WithCancel(t.Context())
	finished := make(chan error, 1)
	go func() { _, err := e.Parse(ctx, pageFixture(t)); finished <- err }()
	deadline := time.After(10 * time.Second)
	for pages.Load() == 0 {
		select {
		case <-deadline:
			cancel()
			t.Fatal("worker did not start OCR")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-finished:
		if err == nil {
			t.Fatal("cancelled result accepted")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("native worker cancellation did not finish")
	}
	if e.command != nil {
		t.Fatal("cancelled worker retained")
	}
	close(unblock)
	fresh, done := context.WithTimeout(t.Context(), 10*time.Second)
	defer done()
	if _, err := e.Parse(fresh, pageFixture(t)); err != nil {
		t.Fatal("worker did not recover after cancellation:", err)
	}
}

func TestIsolatedWorkerDistinguishesServiceOutageAndInvalidInput(t *testing.T) {
	upstream, _ := paddleFixture(t, nil)
	upstreamURL, _ := url.Parse(upstream.URL)
	proxy := httputil.NewSingleHostReverseProxy(upstreamURL)
	var unavailable, inferenceUnavailable atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if unavailable.Load() || (inferenceUnavailable.Load() && r.URL.Path == "/layout-parsing") {
			w.WriteHeader(503)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer server.Close()
	e := testIsolated(engineConfig{Engine: "paddleocr-vl", PaddleURL: server.URL + "/layout-parsing", DPI: 144})
	defer e.close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if err := e.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	unavailable.Store(true)
	if err := e.Ready(ctx); !errors.Is(err, errEngineNotReady) {
		t.Fatalf("running worker concealed unhealthy service: %v", err)
	}
	if _, err := e.Parse(ctx, pageFixture(t)); !errors.Is(err, errEngineNotReady) {
		t.Fatalf("outage became document error: %v", err)
	}
	unavailable.Store(false)
	if _, err := e.Parse(ctx, []byte("not a PDF")); !errors.Is(err, errInputInvalid) {
		t.Fatalf("bad PDF became transient outage: %v", err)
	}
	inferenceUnavailable.Store(true)
	if _, err := e.Parse(ctx, pageFixture(t)); !errors.Is(err, errEngineNotReady) {
		t.Fatalf("503 lost its transient classification across RPC: %v", err)
	}
	inferenceUnavailable.Store(false)
	if _, err := e.Parse(ctx, pageFixture(t)); err != nil {
		t.Fatalf("worker did not recover: %v", err)
	}
}

func TestPersonalCLIBypassesServerConfiguration(t *testing.T) {
	handled, err := Run(t.Context(), []string{"--personal-ocr", "--invalid"}, nil)
	if !handled || err == nil {
		t.Fatal("invalid personal configuration did not fail before server bootstrap")
	}
	handled, err = Run(t.Context(), []string{"--api"}, nil)
	if handled || err != nil {
		t.Fatal("normal server mode intercepted")
	}
}
