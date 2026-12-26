//go:build cgo

package document

import (
	"context"
	"errors"

	"ragflow/internal/deepdoc/parser/pdf/pdfium"
)

// inspectPDF checks the already-loaded upload without rewriting the original or
// loading OCR models. The response informs password collection before parsing.
func inspectPDF(ctx context.Context, data []byte) string {
	document, err := pdfium.Open(ctx, data)
	if err == nil {
		document.Close()
		return "readable"
	}
	if ctx.Err() != nil {
		return "inspection_unavailable"
	}
	if errors.Is(err, pdfium.ErrPasswordRequired) {
		return "password_required"
	}
	return "invalid_pdf"
}
