//go:build cgo

package pdfium_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"ragflow/internal/deepdoc/parser/pdf/pdfium"
	"ragflow/internal/deepdoc/parser/pdf/pdfoxide"
)

func TestPageSlicerDecryptsBeforeNativeTextParsing(t *testing.T) {
	fixtures, err := os.ReadFile("testdata/passwords.json")
	if err != nil {
		t.Fatal(err)
	}
	var encoded map[string]string
	if err := json.Unmarshal(fixtures, &encoded); err != nil {
		t.Fatal(err)
	}
	protected, err := base64.StdEncoding.DecodeString(encoded["AES-256"])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pdfium.Open(t.Context(), protected); !errors.Is(err, pdfium.ErrPasswordRequired) {
		t.Fatalf("password not requested: %v", err)
	}
	plain, err := pdfium.PreparePDF(t.Context(), protected, "open-password")
	if err != nil {
		t.Fatal(err)
	}
	source, err := pdfium.Open(t.Context(), plain)
	if err != nil {
		t.Fatal(err)
	}
	output, err := source.Extract(t.Context(), []int{0})
	source.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pdfium.PreparePDF(t.Context(), output, ""); err != nil {
		t.Fatal("exported page regained password protection:", err)
	}
	document, err := pdfoxide.OpenBytes(output)
	if err != nil {
		t.Fatal("normalized PDF is not readable by the native DeepDOC text parser:", err)
	}
	defer document.Close()
	text, err := document.GetPageText(0)
	if err != nil || strings.TrimSpace(text) == "" {
		t.Fatal("PDF page normalization lost source text:", err)
	}
}
