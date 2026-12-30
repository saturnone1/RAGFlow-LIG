package models

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func httpPaddleConfig(t *testing.T, endpoint, token, algorithm, format string) *APIConfig {
	t.Helper()
	value, err := json.Marshal(map[string]any{"paddleocr_access_token": token, "paddleocr_endpoint_mode": "endpoint", "paddleocr_algorithm": algorithm, "paddleocr_request_format": format, "paddleocr_input_mode": "images", "paddleocr_render_dpi": 144})
	if err != nil {
		t.Fatal(err)
	}
	key := string(value)
	return &APIConfig{BaseURL: &endpoint, ApiKey: &key}
}

func TestPaddleHTTPGatewayExactEndpointsAndInstanceAuthentication(t *testing.T) {
	withSSRFBypass(t)
	t.Setenv("PADDLEOCR_BASE_URL", "http://wrong.example")
	t.Setenv("PADDLEOCR_ALGORITHM", "wrong-global-algorithm")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Error("not a POST")
			w.WriteHeader(405)
			return
		}
		var expected string
		switch r.URL.Path {
		case "/ai_infra/llm_api/gateway/agent/PaddleOCR":
			expected = "PaddleOCR"
		case "/ai_infra/llm_api/gateway/agent/PaddleOCRVL":
			expected = "PaddleOCR-VL"
		default:
			t.Error("driver appended or guessed an endpoint:", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		if r.Header.Get("Authorization") != "Bearer key-"+expected {
			t.Error("instance token was not isolated")
		}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
				return
			}
			defer r.MultipartForm.RemoveAll()
			file, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			defer file.Close()
			if data, _ := io.ReadAll(file); string(data) != "page-image" {
				t.Error("wrong multipart content")
			}
			if r.FormValue("algorithm") != expected || r.FormValue("fileType") != "1" {
				t.Error("wrong multipart options")
			}
		} else {
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("invalid JSON")
				return
			}
			if body["algorithm"] != expected || body["fileType"] != float64(1) {
				t.Error("wrong JSON options", body["algorithm"])
			}
		}
		calls.Add(1)
		fmt.Fprint(w, `{"result":{"layoutParsingResults":[{"markdown":{"text":"한국어 문장"}}]}}`)
	}))
	defer server.Close()
	driver := NewPaddleOCRLocalModel(nil, URLSuffix{OCR: "layout-parsing"})
	for _, algorithm := range []string{"PaddleOCR", "PaddleOCR-VL"} {
		for _, format := range []string{"json", "multipart"} {
			path := "PaddleOCR"
			if algorithm == "PaddleOCR-VL" {
				path = "PaddleOCRVL"
			}
			api := httpPaddleConfig(t, server.URL+"/ai_infra/llm_api/gateway/agent/"+path, "Bearer key-"+algorithm, algorithm, format)
			result, err := driver.OCRFile(t.Context(), &algorithm, []byte("page-image"), nil, api, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if result.Text == nil || !strings.Contains(*result.Text, "한국어") {
				t.Fatal("missing inference output")
			}
		}
	}
	if calls.Load() != 4 {
		t.Fatalf("POST count=%d, want 4", calls.Load())
	}
}

func TestPaddleHTTPNoRedirectOrSecretReflection(t *testing.T) {
	withSSRFBypass(t)
	var redirected atomic.Int32
	const secret = "do-not-echo-this-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			w.Header().Set("Location", "/leak")
			w.WriteHeader(307)
		case "/leak":
			redirected.Add(1)
		case "/failed":
			w.WriteHeader(401)
			fmt.Fprint(w, secret)
		case "/bad-inference":
			fmt.Fprintf(w, `{"errorCode":9,"errorMsg":%q}`, secret)
		}
	}))
	defer server.Close()
	driver := NewPaddleOCRLocalModel(nil, URLSuffix{OCR: "layout-parsing"})
	for _, path := range []string{"redirect", "failed", "bad-inference"} {
		api := httpPaddleConfig(t, server.URL+"/"+path+"?token="+secret, secret, "PaddleOCR", "json")
		_, err := driver.OCRFile(t.Context(), nil, []byte("page-image"), nil, api, nil, nil)
		if err == nil || strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "?token=") {
			t.Fatalf("unsafe or missing error: %v", err)
		}
	}
	if redirected.Load() != 0 {
		t.Fatal("redirect followed with authentication")
	}
}

func TestPaddleHTTPSavedPlainTokenAndNonSecretOptions(t *testing.T) {
	driver := NewPaddleOCRLocalModel(nil, URLSuffix{OCR: "layout-parsing"})
	endpoint := "https://gateway.example/ocr"
	key := `{"api_key":"saved-plain-token","paddleocr_endpoint_mode":"endpoint","paddleocr_input_mode":"images","paddleocr_render_dpi":200}`
	options, err := driver.httpOptions(&APIConfig{BaseURL: &endpoint, ApiKey: &key}, nil, nil)
	if err != nil || options.token != "saved-plain-token" || options.endpoint != endpoint || options.dpi != 200 {
		t.Fatalf("lost stored token or options: %v", err)
	}
	key = `{"api_key":{"PADDLEOCR_ACCESS_TOKEN":"nested-token","PADDLEOCR_BASE_URL":"https://old.example"},"paddleocr_endpoint_mode":"endpoint","paddleocr_render_dpi":216}`
	options, err = driver.httpOptions(&APIConfig{BaseURL: &endpoint, ApiKey: &key}, nil, nil)
	if err != nil || options.token != "nested-token" || options.dpi != 216 || options.endpoint != endpoint {
		t.Fatalf("persisted nested credentials or current instance overrides were lost: %v", err)
	}
	key = `{"paddleocr_endpoint_mode":"endpoint"}`
	options, err = driver.httpOptions(&APIConfig{BaseURL: &endpoint, ApiKey: &key}, nil, nil)
	if err != nil || options.token != "" {
		t.Fatal("non-secret JSON was used as a Bearer token")
	}
	for _, key := range []string{`{"paddleocr_endpoint_mode":"auto"}`, `{"paddleocr_request_format":"guess"}`, `{"paddleocr_render_dpi":-1}`, `{"paddleocr_access_token":"a\nb"}`, `{invalid`} {
		if _, err := driver.httpOptions(&APIConfig{BaseURL: &endpoint, ApiKey: &key}, nil, nil); err == nil {
			t.Fatal("invalid HTTP settings accepted")
		}
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := driver.OCRFile(cancelled, nil, []byte("page-image"), nil, &APIConfig{BaseURL: &endpoint}, nil, nil); err == nil {
		t.Fatal("cancelled request accepted")
	}
}

func TestPaddleJobProtocolErrorsDoNotEchoTokensOrFollowRedirects(t *testing.T) {
	withSSRFBypass(t)
	const secret = "private-job-test-token"
	var leaked atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/leak" {
			leaked.Add(1)
			return
		}
		if strings.Contains(r.URL.Path, "redirect") {
			w.Header().Set("Location", "/leak")
			w.WriteHeader(307)
			return
		}
		w.WriteHeader(503)
		fmt.Fprint(w, secret)
	}))
	defer server.Close()
	driver := NewPaddleOCRModel(nil, URLSuffix{OCR: "v2/ocr/jobs"})
	key, model := "Bearer "+secret, "PaddleOCR-VL"
	for _, path := range []string{"/failed", "/redirect"} {
		endpoint := server.URL + path
		_, err := driver.OCRFile(t.Context(), &model, []byte("image"), nil, &APIConfig{BaseURL: &endpoint, ApiKey: &key}, nil, nil)
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Fatal("job protocol exposed a reflected token or accepted a redirect")
		}
	}
	if leaked.Load() != 0 {
		t.Fatal("job API followed a redirect")
	}
}

func TestPaddleHTTPReportsUntrustedServerCertificate(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("untrusted TLS server received document content")
	}))
	defer server.Close()
	driver := NewPaddleOCRLocalModel(nil, URLSuffix{OCR: "layout-parsing"})
	api := httpPaddleConfig(t, server.URL+"/ocr", "test-token", "PaddleOCR", "json")
	_, err := driver.OCRFile(t.Context(), nil, []byte("image"), nil, api, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "certificate") || strings.Contains(err.Error(), "test-token") {
		t.Fatalf("TLS trust failure was not distinguished safely: %v", err)
	}
}
