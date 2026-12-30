package models

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPaddleTemplateUsesTypedDataWithoutEvaluatingCode(t *testing.T) {
	template, err := decodePaddleTemplate(json.RawMessage(`{"payload":{"Image":"data:image/png;base64,{{file_base64}}","fileType":"{{file_type}}","model":"{{model}}","algorithm":"{{algorithm}}","literal":"$(not-a-command)"}}`))
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]any{"{{file_base64}}": "YWJj", "{{file_type}}": 1, "{{model}}": "/home/models/Qwen", "{{algorithm}}": "한글 \"quote\""}
	actual, hasFile, err := expandPaddleTemplate(template, values)
	if err != nil || !hasFile {
		t.Fatal(err)
	}
	wanted := map[string]any{"payload": map[string]any{"Image": "data:image/png;base64,YWJj", "fileType": 1, "model": "/home/models/Qwen", "algorithm": "한글 \"quote\"", "literal": "$(not-a-command)"}}
	if !reflect.DeepEqual(actual, wanted) {
		t.Fatal("typed template values were changed", actual)
	}
	if _, _, err := expandPaddleTemplate(map[string]any{"file": "{{file_base64}}", "extra": "{{exec command}}"}, values); err == nil {
		t.Fatal("unknown template variable accepted")
	}
	if _, _, err := expandPaddleTemplate(map[string]any{"file": "{{file_base64"}, values); err == nil {
		t.Fatal("unclosed template variable accepted")
	}
}

func TestPaddleResponseMappingPreservesCanonicalContent(t *testing.T) {
	full := `{"result":{"layoutParsingResults":[{"markdown":{"text":"한국어 표와 문장"}}]}}`
	for _, test := range []struct{ name, body, pointer, format string }{
		{"root", full, "", "paddle"},
		{"envelope", `{"data":{"a/b":{"~key":[` + full + `]}}}`, "/data/a~1b/~0key/0", "paddle"},
		{"result", `{"payload":{"layoutParsingResults":[{"markdown":{"text":"한국어 표와 문장"}}]}}`, "/payload", "paddle_result"},
		{"text", `{"data":{"text":"한국어 표와 문장"}}`, "/data/text", "text"},
		{"plain text", "한국어 표와 문장", "", "text"},
	} {
		t.Run(test.name, func(t *testing.T) {
			tokens, err := paddlePointerTokens(test.pointer)
			if err != nil {
				t.Fatal(err)
			}
			mapped, err := mapPaddleResponse([]byte(test.body), paddleHTTPOptions{responsePath: tokens, responseFormat: test.format})
			if err != nil {
				t.Fatal(err)
			}
			result, err := parsePaddleOCRResultBody(mapped)
			if err != nil || result.Text == nil || *result.Text != "한국어 표와 문장" {
				t.Fatal("mapped response did not enter canonical OCR parsing", err)
			}
		})
	}
	for _, body := range []string{`{"text":""}`, `{"text":"123"}`} {
		tokens, _ := paddlePointerTokens("/text")
		mapped, err := mapPaddleResponse([]byte(body), paddleHTTPOptions{responsePath: tokens, responseFormat: "text"})
		if err != nil {
			t.Fatal(err)
		}
		if result, err := parsePaddleOCRResultBody(mapped); err != nil || len(result.Pages) != 1 {
			t.Fatal("a blank page lost its identity", err)
		}
	}
}

func TestPaddleResponsePointerRejectsMalformedAndWrongTypes(t *testing.T) {
	for _, pointer := range []string{"data/output", "/bad~", "/bad~2escape"} {
		if _, err := paddlePointerTokens(pointer); err == nil {
			t.Fatal("invalid JSON pointer accepted", pointer)
		}
	}
	for _, pointer := range []string{"/items/01", "/items/+1", "/items/-1", "/items/99999999999999999999999999", "/missing", "/items/0/x"} {
		tokens, err := paddlePointerTokens(pointer)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := selectPaddleResponse([]byte(`{"items":["private-response-value",1]}`), tokens); err == nil {
			t.Fatal("invalid response selection accepted", pointer)
		} else if strings.Contains(err.Error(), "private-response-value") {
			t.Fatal("response content leaked in a mapping error")
		}
	}
	if _, err := mapPaddleResponse([]byte(`{"code":0,"data":"body"}`), paddleHTTPOptions{responseFormat: "text"}); err == nil {
		t.Fatal("entire gateway JSON would have been indexed as OCR text")
	}
	if _, err := mapPaddleResponse([]byte(`[]`), paddleHTTPOptions{responseFormat: "paddle_result"}); err == nil {
		t.Fatal("result-object mapping accepted an array")
	}
}

func TestPaddleHTTPGatewayMappingSendsOneConfiguredRequest(t *testing.T) {
	withSSRFBypass(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/exact" || r.Header.Get("Authorization") != "Bearer mapped-key" {
			t.Error("endpoint or token changed")
		}
		var body struct {
			Payload struct {
				Image    string `json:"Image"`
				FileType int    `json:"fileType"`
				Model    string `json:"model"`
			} `json:"payload"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Payload.Image != "data:image/png;base64,YWJj" || body.Payload.FileType != 1 || body.Payload.Model != "PaddleOCR" {
			t.Error("wrong mapped request")
		}
		fmt.Fprint(w, `{"data":{"output":{"result":{"layoutParsingResults":[{"markdown":{"text":"mapped inference"}}]}}}}`)
	}))
	defer server.Close()
	key := `{"paddleocr_access_token":"mapped-key","paddleocr_endpoint_mode":"endpoint","paddleocr_input_mode":"images","paddleocr_request_template":{"payload":{"Image":"data:image/png;base64,{{file_base64}}","fileType":"{{file_type}}","model":"{{model}}"}},"paddleocr_response_pointer":"/data/output","paddleocr_response_format":"paddle"}`
	endpoint, model := server.URL+"/exact", "PaddleOCR"
	driver := NewPaddleOCRLocalModel(nil, URLSuffix{OCR: "layout-parsing"})
	result, err := driver.OCRFile(t.Context(), &model, []byte("abc"), nil, &APIConfig{BaseURL: &endpoint, ApiKey: &key}, nil, nil)
	if err != nil || result.Text == nil || *result.Text != "mapped inference" {
		t.Fatal("gateway mapping failed", err)
	}
	if calls.Load() != 1 {
		t.Fatal("driver guessed another POST format or endpoint")
	}
}

func TestPaddleHTTPMappingSettingsRejectInvalidCombinations(t *testing.T) {
	driver := NewPaddleOCRLocalModel(nil, URLSuffix{OCR: "layout-parsing"})
	endpoint := "https://example.test/ocr"
	for _, key := range []string{
		`{"paddleocr_request_template":{"text":"no image"}}`,
		`{"paddleocr_request_format":"multipart","paddleocr_request_template":{"file":"{{file_base64}}"}}`,
		`{"paddleocr_response_pointer":"not/a/pointer"}`,
		`{"paddleocr_response_format":"text","paddleocr_input_mode":"pdf"}`,
		`{"paddleocr_request_format":"multipart","paddleocr_file_field":"bad\r\nfield"}`,
		`{"paddleocr_request_template":"{invalid"}`,
	} {
		if _, err := driver.httpOptions(&APIConfig{BaseURL: &endpoint, ApiKey: &key}, nil, nil); err == nil {
			t.Fatal("invalid gateway mapping accepted")
		}
	}
}

func TestPaddleHTTPJSONStatusIsNotOCRText(t *testing.T) {
	withSSRFBypass(t)
	for _, body := range []string{`null`, `true`, `123`, `{"code":0}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, body)
		}))
		endpoint := server.URL
		key := `{"paddleocr_endpoint_mode":"endpoint","paddleocr_input_mode":"images","paddleocr_response_format":"text"}`
		driver := NewPaddleOCRLocalModel(nil, URLSuffix{OCR: "layout-parsing"})
		_, err := driver.OCRFile(t.Context(), nil, []byte("image"), nil, &APIConfig{BaseURL: &endpoint, ApiKey: &key}, nil, nil)
		server.Close()
		if err == nil {
			t.Fatal("JSON status/null was accepted as recognized OCR text")
		}
	}
}

func TestPaddleHTTPMultipartUsesConfiguredFileField(t *testing.T) {
	withSSRFBypass(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, _, err := r.FormFile("upload[image]")
		if err != nil {
			t.Error("configured file field was ignored")
			w.WriteHeader(422)
			return
		}
		defer file.Close()
		defer r.MultipartForm.RemoveAll()
		fmt.Fprint(w, `{"result":{"layoutParsingResults":[{"markdown":{"text":"custom multipart"}}]}}`)
	}))
	defer server.Close()
	key := `{"paddleocr_endpoint_mode":"endpoint","paddleocr_request_format":"multipart","paddleocr_file_field":"upload[image]"}`
	endpoint := server.URL
	driver := NewPaddleOCRLocalModel(nil, URLSuffix{OCR: "layout-parsing"})
	if _, err := driver.OCRFile(t.Context(), nil, []byte("image"), nil, &APIConfig{BaseURL: &endpoint, ApiKey: &key}, nil, nil); err != nil {
		t.Fatal(err)
	}
}
