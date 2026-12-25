package common

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestProviderMetadataOnlyNeverCapturesOCRPayloads(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	previous := Logger
	Logger = zap.New(core)
	t.Cleanup(func() { Logger = previous })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"message":"echo private-ocr-token","text":"private-document-text"}`)
	}))
	defer server.Close()
	now := time.Now()
	clock := func() time.Time { now = now.Add(time.Minute); return now }
	client := &http.Client{Transport: &providerLoggingTransport{base: http.DefaultTransport, debug: true, now: clock}}
	request, err := http.NewRequestWithContext(WithProviderMetadataOnly(t.Context()), "POST", server.URL, strings.NewReader(`{"file":"private-document-pixels"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer private-ocr-token")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if logs.Len() != 1 {
		t.Fatalf("expected a slow-call metadata event, got %d", logs.Len())
	}
	for _, entry := range logs.All() {
		output := entry.Message + " " + entry.ContextMap()["url"].(string)
		if strings.Contains(output, "private-") || entry.Message != "Provider call" {
			t.Fatal("OCR payload leaked into provider debugging")
		}
		for key := range entry.ContextMap() {
			if strings.Contains(strings.ToLower(key), "payload") || key == "body" {
				t.Fatal("OCR payload field retained")
			}
		}
	}
}
