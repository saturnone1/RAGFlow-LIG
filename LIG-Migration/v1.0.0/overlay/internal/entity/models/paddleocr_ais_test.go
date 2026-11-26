package models

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func aisTestPNG(t *testing.T) []byte {
	t.Helper()
	var output bytes.Buffer
	canvas := image.NewRGBA(image.Rect(0, 0, 640, 480))
	canvas.Set(100, 180, color.Black)
	if err := png.Encode(&output, canvas); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestAISGatewayPacketContract(t *testing.T) {
	withSSRFBypass(t)
	imageBytes := aisTestPNG(t)
	for _, algorithm := range []string{"PaddleOCR", "PaddleOCRVL"} {
		t.Run(algorithm, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/agent/"+algorithm || r.Header.Get("Authorization") != "Bearer ais-test-key" {
					t.Error("wrong endpoint or bearer header")
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if len(body) != 4 || body["image"] != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(imageBytes) || body["merge_layout"] != true || body["merge_ocr"] != true || body["with_score"] != false {
					t.Error("request differs from captured AIS contract")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"message":"","data":{"001":{"bbox":["93","165","381","280"],"data":[{"text":"TEST","bbox":["93","165","380","279"]}],"label":"paragraph_title"}},"cache_hit":false}`))
			}))
			defer server.Close()
			api := httpPaddleConfig(t, server.URL+"/agent/"+algorithm, "ais-test-key", algorithm, "ais")
			driver := NewPaddleOCRLocalModel(nil, URLSuffix{OCR: "layout-parsing"})
			result, err := driver.OCRFile(t.Context(), &algorithm, imageBytes, nil, api, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if *result.Text != "TEST" || len(result.Pages) != 1 || result.Pages[0].Width != 640 || result.Pages[0].Height != 480 || result.Pages[0].Blocks[0].BBox[0] != 93 || result.Pages[0].Blocks[0].Label != "paragraph_title" {
				t.Fatal("lost AIS text, page geometry, label or coordinates")
			}
		})
	}
}

func TestAISResponseOrderBlankAndInvalid(t *testing.T) {
	source := aisTestPNG(t)
	result, err := parseAISResponse([]byte(`{"message":"","data":{"10":{"data":[{"text":"last"}]},"2":{"data":[{"text":"first"}]}}}`), source)
	if err != nil || *result.Text != "first\n\nlast" {
		t.Fatalf("reading order: %v %v", result, err)
	}
	result, err = parseAISResponse([]byte(`{"message":"","data":{}}`), source)
	if err != nil || len(result.Pages) != 1 || *result.Text != "" {
		t.Fatal("blank page not preserved")
	}
	for _, body := range []string{`{"message":"secret-error","data":{}}`, `{"data":null}`, `{"data":{"1":{"bbox":["NaN",0,1,2]}}}`, `{"data":{"1":{"bbox":[0,1]}}}`} {
		_, err := parseAISResponse([]byte(body), source)
		if err == nil || strings.Contains(err.Error(), "secret-error") {
			t.Fatal("invalid response accepted or upstream data leaked")
		}
	}
}

func TestAISIgnoresInactiveStandardMappingAndKeepsExactURL(t *testing.T) {
	endpoint := "http://ais.test/agent/PaddleOCRVL"
	key := `{"paddleocr_request_format":"ais","paddleocr_endpoint_mode":"base","paddleocr_input_mode":"pdf","paddleocr_request_template":"not-json","paddleocr_response_pointer":"not-a-pointer","paddleocr_file_field":"bad\r\nfield"}`
	driver := NewPaddleOCRLocalModel(nil, URLSuffix{OCR: "layout-parsing"})
	options, err := driver.httpOptions(&APIConfig{BaseURL: &endpoint, ApiKey: &key}, nil, nil)
	if err != nil {
		t.Fatal("inactive standard settings blocked AIS", err)
	}
	if options.endpoint != endpoint || options.inputMode != "images" || options.responseFormat != "ais" || options.requestTemplate != nil || len(options.responsePath) != 0 {
		t.Fatal("AIS did not use its own exact endpoint and mapping")
	}
}
