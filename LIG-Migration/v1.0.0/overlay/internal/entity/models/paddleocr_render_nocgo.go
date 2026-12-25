//go:build !cgo

package models

import (
	"context"
	"errors"
)

func (p *PaddleOCRLocalModel) postPDFPages(context.Context, []byte, paddleHTTPOptions) (*OCRFileResponse, error) {
	return nil, errors.New("PaddleOCR PDF image conversion requires the native PDF runtime")
}
