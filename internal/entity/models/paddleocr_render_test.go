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

func TestPaddleHTTPPDFPageImagesPreserveGeometryAndOrder(t *testing.T) {
	withSSRFBypass(t)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/corporate-ocr" || r.Header.Get("Authorization") != "Bearer gateway-key" {
			t.Error("wrong endpoint/authentication")
			w.WriteHeader(401)
			return
		}
		var body struct {
			File     string `json:"file"`
			FileType int    `json:"fileType"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.FileType != 1 {
			t.Error("PDF was not sent as a page image")
			return
		}
		image, err := png.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(body.File)))
		if err != nil {
			t.Error(err)
			return
		}
		page := calls.Add(1)
		if page == 2 {
			fmt.Fprintf(w, `{"result":{"layoutParsingResults":[{"prunedResult":{"width":%d,"height":%d,"parsing_res_list":[]}}]}}`, image.Width, image.Height)
			return
		}
		fmt.Fprintf(w, `{"result":{"layoutParsingResults":[{"prunedResult":{"width":%d,"height":%d,"parsing_res_list":[{"block_label":"text","block_content":"page %d 한국어","block_bbox":[10,20,100,50]}]}}]}}`, image.Width, image.Height, page)
	}))
	defer server.Close()
	data, err := os.ReadFile("../../deepdoc/parser/pdf/pdfium/testdata/page_sizes.pdf")
	if err != nil {
		t.Fatal(err)
	}
	driver := NewPaddleOCRLocalModel(nil, URLSuffix{OCR: "layout-parsing"})
	api := httpPaddleConfig(t, server.URL+"/corporate-ocr", "gateway-key", "PaddleOCR", "json")
	result, err := driver.OCRFile(t.Context(), nil, data, nil, api, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Pages) != 3 || calls.Load() != 3 {
		t.Fatalf("pages=%d requests=%d", len(result.Pages), calls.Load())
	}
	for index, page := range result.Pages {
		if index == 1 {
			if page.Index != 1 || len(page.Blocks) != 0 {
				t.Fatal("blank source page was lost or filled with invented text")
			}
			continue
		}
		if page.Index != index || page.Width <= 0 || page.Height <= 0 || len(page.Blocks) != 1 || len(page.Blocks[0].BBox) != 4 || !strings.Contains(page.Blocks[0].Text, fmt.Sprintf("page %d", index+1)) {
			t.Fatalf("lost page identity/geometry: %+v", page)
		}
	}
}
