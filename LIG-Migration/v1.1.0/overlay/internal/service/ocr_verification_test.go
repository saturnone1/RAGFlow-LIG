package service

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/entity/models"
)

func TestAISModelConnectionUsesActualOCRProtocol(t *testing.T) {
	t.Setenv(common.EnvAllowAnyHost, "true")
	for _, name := range []string{"PaddleOCR", "PaddleOCRVL"} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 4 || r.URL.Path != "/"+name || r.Header.Get("Authorization") != "Bearer test-ais-key" {
					t.Error("model connection did not use AIS endpoint, auth and fields")
					w.WriteHeader(400)
					return
				}
				uri, _ := body["image"].(string)
				if !strings.HasPrefix(uri, "data:image/png;base64,") {
					t.Error("model connection did not send a PNG data URI")
				}
				_, _ = w.Write([]byte(`{"message":"","data":{"001":{"data":[{"text":"TEST"}],"label":"text"}}}`))
			}))
			defer server.Close()
			endpoint := server.URL + "/" + name
			key := `{"paddleocr_access_token":"test-ais-key","paddleocr_endpoint_mode":"endpoint","paddleocr_request_format":"ais"}`
			driver := models.NewPaddleOCRLocalModel(nil, models.URLSuffix{OCR: "layout-parsing"})
			if err := verifyOCRModel(t.Context(), driver, name, &models.APIConfig{BaseURL: &endpoint, ApiKey: &key}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type textOCRProbeDriver struct {
	*models.DummyModel
	input []byte
	text  string
}

func (d *textOCRProbeDriver) OCRFile(_ context.Context, _ *string, input []byte, _ *string, _ *models.APIConfig, _ *models.OCRConfig, _ *common.ModelUsage) (*models.OCRFileResponse, error) {
	d.input = append([]byte(nil), input...)
	return &models.OCRFileResponse{Text: &d.text}, nil
}

func TestOCRVerificationRequiresRecognizedProbeText(t *testing.T) {
	driver := &textOCRProbeDriver{DummyModel: models.NewDummyModel(nil, models.URLSuffix{})}
	if err := verifyOCRModel(t.Context(), driver, "test-ocr", nil); err == nil {
		t.Fatal("blank OCR result was reported as a verified model")
	}
	image, err := png.Decode(bytes.NewReader(driver.input))
	if err != nil || image.Bounds().Dx() != 720 {
		t.Fatal("verification did not submit a real text image")
	}
	driver.text = "RAGFLOW OCR TEST 123"
	if err := verifyOCRModel(t.Context(), driver, "test-ocr", nil); err != nil {
		t.Fatal(err)
	}
}

func TestOCRVerificationPNGContainsReadableText(t *testing.T) {
	data, err := ocrVerificationPNG()
	if err != nil {
		t.Fatal(err)
	}
	probe, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if probe.Bounds().Dx() != 720 || probe.Bounds().Dy() != 160 {
		t.Fatal("OCR probe has wrong dimensions")
	}
	dark := 0
	for y := 0; y < 160; y++ {
		for x := 0; x < 720; x++ {
			r, g, b, _ := probe.At(x, y).RGBA()
			if r == 0 && g == 0 && b == 0 {
				dark++
			}
		}
	}
	if dark < 1000 {
		t.Fatal("OCR verification image is blank")
	}
}
