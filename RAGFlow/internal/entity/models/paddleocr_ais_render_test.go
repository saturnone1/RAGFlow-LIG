//go:build cgo

package models

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAISPDFPageImagesUseGatewayContract(t *testing.T) {
	withSSRFBypass(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid request JSON")
			return
		}
		uri, _ := body["image"].(string)
		if !strings.HasPrefix(uri, "data:image/png;base64,") || len(body) != 4 || r.Header.Get("Authorization") != "Bearer ais-key" {
			t.Error("PDF image request does not match AIS contract")
			w.WriteHeader(400)
			return
		}
		if _, err := png.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(strings.TrimPrefix(uri, "data:image/png;base64,")))); err != nil {
			t.Error("invalid rendered PNG")
		}
		page := calls.Add(1)
		if page == 2 {
			fmt.Fprint(w, `{"message":"","data":{}}`)
		} else {
			fmt.Fprintf(w, `{"message":"","data":{"001":{"label":"text","bbox":["10","20","100","50"],"data":[{"text":"page %d 한국어"}]}}}`, page)
		}
	}))
	defer server.Close()
	data, err := os.ReadFile("../../deepdoc/parser/pdf/pdfium/testdata/page_sizes.pdf")
	if err != nil {
		t.Fatal(err)
	}
	driver := NewPaddleOCRLocalModel(nil, URLSuffix{})
	api := httpPaddleConfig(t, server.URL, "ais-key", "PaddleOCR", "ais")
	result, err := driver.OCRFile(t.Context(), nil, data, nil, api, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 || len(result.Pages) != 3 || len(result.Pages[1].Blocks) != 0 {
		t.Fatal("PDF page or blank-page identity was lost")
	}
	for index, page := range result.Pages {
		if page.Index != index || page.Width <= 0 || page.Height <= 0 {
			t.Fatal("PDF page geometry was lost")
		}
	}
}
