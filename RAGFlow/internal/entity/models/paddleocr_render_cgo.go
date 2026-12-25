//go:build cgo

package models

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"strings"

	"ragflow/internal/deepdoc/parser/pdf/pdfium"
)

func (p *PaddleOCRLocalModel) postPDFPages(ctx context.Context, data []byte, options paddleHTTPOptions) (*OCRFileResponse, error) {
	document, err := pdfium.Open(ctx, data)
	if err != nil {
		return nil, errors.New("PaddleOCR cannot read the PDF before image conversion; check password or file integrity")
	}
	defer document.Close()
	count := document.PageCount()
	result := &OCRFileResponse{Pages: make([]OCRPage, 0, count)}
	texts := make([]string, 0, count)
	for page := 0; page < count; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		raster, err := document.RenderPage(ctx, page, options.dpi)
		if err != nil {
			return nil, fmt.Errorf("PaddleOCR PDF page %d could not be rendered", page+1)
		}
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, raster); err != nil {
			return nil, fmt.Errorf("PaddleOCR PDF page %d could not be encoded", page+1)
		}
		response, err := p.postHTTP(ctx, encoded.Bytes(), 1, options)
		if err != nil {
			return nil, fmt.Errorf("PaddleOCR PDF page %d: %w", page+1, err)
		}
		if len(response.Pages) > 1 {
			return nil, fmt.Errorf("PaddleOCR PDF page %d returned multiple pages for one image", page+1)
		}
		var output OCRPage
		if len(response.Pages) == 1 {
			output = response.Pages[0]
		} else if response.Text != nil && strings.TrimSpace(*response.Text) != "" {
			output.Blocks = []OCRBlock{{Text: *response.Text}}
		} else {
			return nil, fmt.Errorf("PaddleOCR PDF page %d returned no recognizable output", page+1)
		}
		output.Index = page
		if output.Width <= 0 || output.Height <= 0 {
			output.Width = float64(raster.Bounds().Dx())
			output.Height = float64(raster.Bounds().Dy())
		}
		result.Pages = append(result.Pages, output)
		if response.Text != nil {
			texts = append(texts, *response.Text)
		}
	}
	text := strings.Join(texts, "\n\n")
	result.Text = &text
	return result, nil
}
