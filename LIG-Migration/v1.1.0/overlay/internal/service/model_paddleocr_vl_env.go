package service

import (
	"context"
	"os"
	"strings"

	"ragflow/internal/common"
)

// PaddleOCR-VL is registered next to the general PaddleOCR model as a separate
// instance with its own endpoint, token and algorithm. It never reads the
// PADDLEOCR_BASE_URL / PADDLEOCR_ACCESS_TOKEN / PADDLEOCR_ALGORITHM variables
// of the general model.
const (
	envPaddleOCRVLBaseURL     = "PADDLEOCR_VL_BASE_URL"
	envPaddleOCRVLAccessToken = "PADDLEOCR_VL_ACCESS_TOKEN"
	paddleOCRVLAlgorithm      = "PaddleOCR-VL"
	paddleOCRVLModelName      = "paddleocr-vl-from-env"
)

// paddleOCRVLConfigFromEnv returns the PaddleOCR-VL instance settings, or nil
// when PADDLEOCR_VL_BASE_URL is not set.
func paddleOCRVLConfigFromEnv() map[string]interface{} {
	baseURL := strings.TrimSpace(os.Getenv(envPaddleOCRVLBaseURL))
	if baseURL == "" {
		return nil
	}
	config := map[string]interface{}{
		common.EnvPaddleOCRBaseUrl:   baseURL,
		common.EnvPaddleOCRAlgorithm: paddleOCRVLAlgorithm,
	}
	if token := strings.TrimSpace(os.Getenv(envPaddleOCRVLAccessToken)); token != "" {
		config[common.EnvPaddleOCRAccessToken] = token
	}
	return config
}

func (m *ModelProviderService) ensurePaddleOCRVLFromEnv(ctx context.Context, tenantID string) error {
	return m.ensureOCRProviderFromEnv(ctx, tenantID, "PaddleOCR", paddleOCRVLModelName, paddleOCRVLConfigFromEnv())
}
