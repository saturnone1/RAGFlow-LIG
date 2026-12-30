package service

import (
	"encoding/json"
	"testing"
)

func TestPaddleHTTPSettingsRoundTripWithoutReturningSavedTokens(t *testing.T) {
	stored := `{"paddleocr_access_token":"private-ocr-test-token","paddleocr_algorithm":"PaddleOCR","paddleocr_endpoint_mode":"endpoint","paddleocr_input_mode":"images","paddleocr_request_format":"json","paddleocr_render_dpi":144,"paddleocr_request_template":"{\"image\":\"{{file_base64}}\"}","paddleocr_response_pointer":"/data","paddleocr_response_format":"paddle","paddleocr_file_field":"image"}`
	configured, config, status, _ := providerInstanceCredentialMetadata(stored)
	if !configured || !status["paddleocr_access_token"] {
		t.Fatal("saved token not detected")
	}
	if _, ok := config["paddleocr_access_token"]; ok {
		t.Fatal("saved token returned in public configuration")
	}
	for _, key := range []string{"paddleocr_algorithm", "paddleocr_endpoint_mode", "paddleocr_input_mode", "paddleocr_request_format", "paddleocr_render_dpi", "paddleocr_request_template", "paddleocr_response_pointer", "paddleocr_response_format", "paddleocr_file_field"} {
		if _, ok := config[key]; !ok {
			t.Fatal("safe OCR setting lost:", key)
		}
	}
	updated, err := mergeSavedProviderAPIKeyConfig(stored, json.RawMessage(`{"paddleocr_endpoint_mode":"base","paddleocr_input_mode":"pdf","paddleocr_request_format":"multipart","paddleocr_render_dpi":200}`))
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]any
	if err := json.Unmarshal([]byte(updated), &values); err != nil {
		t.Fatal(err)
	}
	if values["paddleocr_access_token"] != "private-ocr-test-token" || values["paddleocr_render_dpi"] != float64(200) || values["paddleocr_request_format"] != "multipart" {
		t.Fatal("changing OCR settings overwrote saved credentials")
	}
}
