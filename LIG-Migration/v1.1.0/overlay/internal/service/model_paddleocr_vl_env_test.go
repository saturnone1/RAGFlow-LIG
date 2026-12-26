package service

import (
	"context"
	"testing"
)

func TestPaddleOCRVLConfigFromEnvIsSeparateFromGeneralPaddleOCR(t *testing.T) {
	t.Setenv("PADDLEOCR_BASE_URL", "http://paddleocr:8080")
	t.Setenv("PADDLEOCR_ACCESS_TOKEN", "general-token")
	t.Setenv("PADDLEOCR_ALGORITHM", "PP-OCRv5")
	t.Setenv(envPaddleOCRVLBaseURL, " http://paddleocr-vl:8080 ")
	t.Setenv(envPaddleOCRVLAccessToken, "vl-token")

	config := paddleOCRVLConfigFromEnv()
	if config["PADDLEOCR_BASE_URL"] != "http://paddleocr-vl:8080" ||
		config["PADDLEOCR_ACCESS_TOKEN"] != "vl-token" ||
		config["PADDLEOCR_ALGORITHM"] != "PaddleOCR-VL" {
		t.Fatalf("VL config must use only the VL variables: %v", config)
	}
	general := collectEnvConfig(paddleOCREnvKeys, paddleOCRDefaultConfig)
	if general["PADDLEOCR_BASE_URL"] != "http://paddleocr:8080" || general["PADDLEOCR_ACCESS_TOKEN"] != "general-token" {
		t.Fatalf("general config changed: %v", general)
	}
	if paddleOCRVLModelName == "paddleocr-from-env" {
		t.Fatal("VL and general models need distinct names")
	}
}

func TestPaddleOCRVLConfigFromEnvOmitsMissingToken(t *testing.T) {
	t.Setenv("PADDLEOCR_ACCESS_TOKEN", "general-token")
	t.Setenv(envPaddleOCRVLBaseURL, "http://paddleocr-vl:8080")
	t.Setenv(envPaddleOCRVLAccessToken, "")

	config := paddleOCRVLConfigFromEnv()
	if _, ok := config["PADDLEOCR_ACCESS_TOKEN"]; config == nil || ok {
		t.Fatalf("VL must not inherit the general token: %v", config)
	}
}

func TestEnsurePaddleOCRVLFromEnvSkipsWithoutBaseURL(t *testing.T) {
	t.Setenv("PADDLEOCR_BASE_URL", "http://paddleocr:8080")
	t.Setenv(envPaddleOCRVLBaseURL, "  ")

	if paddleOCRVLConfigFromEnv() != nil {
		t.Fatal("VL config must be nil without PADDLEOCR_VL_BASE_URL")
	}
	svc := &ModelProviderService{}
	if err := svc.ensurePaddleOCRVLFromEnv(context.Background(), "tenant-id"); err != nil {
		t.Fatalf("ensurePaddleOCRVLFromEnv: %v", err)
	}
}
