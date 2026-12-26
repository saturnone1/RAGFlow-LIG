package component

import (
	"context"
	"testing"

	"ragflow/internal/entity"
	"ragflow/internal/entity/models"

	"gorm.io/gorm"
)

func TestPaddleCompositeSelectionKeepsExactInstance(t *testing.T) {
	previous := resolveModelConfig
	t.Cleanup(func() { resolveModelConfig = previous })
	called := false
	endpoint := "http://ais.test/agent/PaddleOCRVL"
	config := &models.APIConfig{BaseURL: &endpoint}
	driver := models.NewPaddleOCRLocalModel(nil, models.URLSuffix{})
	resolveModelConfig = func(ctx context.Context, db *gorm.DB, tenantID string, kind entity.ModelType, selector string) (models.ModelDriver, string, string, *models.APIConfig, int, error) {
		if tenantID != "owner" || selector != "vl@vl-instance@PaddleOCR.local" || kind != entity.ModelTypeOCR {
			t.Fatal("selected model reference changed")
		}
		called = true
		return driver, "selected-vl", "member-id", config, 0, nil
	}
	got, name, _, api, err := defaultResolvePaddleOCRModelForDispatch(t.Context(), nil, "owner", "vl@vl-instance@PaddleOCR.local")
	if err != nil || !called || got != driver || name != "selected-vl" || api != config {
		t.Fatal("PaddleOCR-VL silently fell back to a different OCR profile")
	}
}
