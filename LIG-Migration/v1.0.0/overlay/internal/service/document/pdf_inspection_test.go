//go:build cgo

package document

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

func TestUploadPDFInspectionReportsProtectionWithoutChangingOriginal(t *testing.T) {
	data, err := os.ReadFile("../../deepdoc/parser/pdf/pdfium/testdata/passwords.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures map[string]string
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"plain", "RC4-40", "RC4-128", "AES-128", "AES-256-R5", "AES-256", "permissions", "unicode"} {
		t.Run(name, func(t *testing.T) {
			encoded, exists := fixtures[name]
			if !exists {
				t.Fatalf("missing native PDF fixture %s", name)
			}
			input, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				t.Fatal(err)
			}
			original := bytes.Clone(input)
			want := "password_required"
			if name == "plain" || name == "permissions" {
				want = "readable"
			}
			if actual := inspectPDF(t.Context(), input); actual != want {
				t.Fatalf("status=%s want=%s", actual, want)
			}
			if !bytes.Equal(input, original) {
				t.Fatal("inspection replaced original upload")
			}
		})
	}
	if inspectPDF(t.Context(), []byte("not a PDF")) != "invalid_pdf" {
		t.Fatal("damaged PDF classified as encrypted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if inspectPDF(ctx, []byte("%PDF")) != "inspection_unavailable" {
		t.Fatal("cancelled inspection classified as damaged PDF")
	}
}
