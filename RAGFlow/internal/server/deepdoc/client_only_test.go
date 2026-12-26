package deepdoc

import (
	"path/filepath"
	"testing"

	pdf "ragflow/internal/deepdoc/parser/pdf"
	infnative "ragflow/internal/deepdoc/parser/pdf/inference/native_analyzer"
	"ragflow/internal/server/bootstrap"
	serverconfig "ragflow/internal/server/config"

	"github.com/spf13/viper"
)

func TestPersonalOCROnlyNeedsNoNativeModels(t *testing.T) {
	t.Setenv("LIG_CLIENT_OCR_ONLY", "true")
	t.Setenv("DEEPDOC_MODEL_DIR", filepath.Join(t.TempDir(), "missing-models"))
	cfg := &serverconfig.Config{}
	if err := cfg.ParseIngestorConfig(viper.New()); err != nil {
		t.Fatal(err)
	}
	want, err := cfg.GetIngestorPageConcurrency()
	if err != nil {
		t.Fatal(err)
	}
	before := pdf.PageConcurrency()
	t.Cleanup(func() { pdf.SetPageConcurrency(before) })
	if err := configureDeepDoc(&bootstrap.ServerArgs{}, cfg); err != nil {
		t.Fatalf("personal OCR server requires local models: %v", err)
	}
	if infnative.Serving() {
		t.Fatal("personal OCR server registered local inference")
	}
	if pdf.PageConcurrency() != want {
		t.Fatal("personal OCR server ignored the PDF page concurrency setting")
	}
}
