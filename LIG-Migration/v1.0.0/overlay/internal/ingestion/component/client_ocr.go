package component

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"ragflow/internal/agent/runtime"
	"ragflow/internal/clientocr"
	"ragflow/internal/deepdoc/parser/pdf/pdfium"
	"ragflow/internal/ingestion/component/globals"
	"ragflow/internal/ingestion/component/schema"
	"ragflow/internal/parser/parser"

	"gorm.io/gorm"
)

func maybeDispatchPersonalPDF(ctx context.Context, db *gorm.DB, filename string, pdf []byte, inputs map[string]any, setup schema.ParserSetup) (parser.ParseResult, bool, error) {
	method, _ := setup["parse_method"].(string)
	if selector, _ := setup["layout_recognizer"].(string); selector != "" {
		method = selector
	}
	method = strings.TrimSpace(method)
	private := strings.EqualFold(os.Getenv("LIG_CLIENT_OCR_ONLY"), "true")
	if private && (method == "" || strings.EqualFold(method, "deepdoc")) {
		method = "Client-DeepDOC"
	}
	engine := clientocr.Engine(method)
	if engine == "" {
		if private && parser.IsPDFParseMethod(method) && !strings.EqualFold(method, "paddleocr") && !strings.EqualFold(method, "plain text") && !strings.EqualFold(method, "plain_text") && !strings.EqualFold(method, "plaintext") {
			return parser.ParseResult{}, true, errors.New("server built-in PDF engines are disabled; select My PC OCR, Plain Text or a registered external OCR model")
		}
		// Tenant model references must reach the authenticated remote-model
		// resolver. The PaddleOCR name also resolves a tenant HTTP model, never
		// local inference. Disabling server inference must not disable corporate OCR.
		return parser.ParseResult{}, false, nil
	}
	documentID, _ := inputs["doc_id"].(string)
	normalizer := parser.PDFParser{}
	normalizer.ConfigureFromSetup(map[string]any(setup))
	slicer, err := pdfium.Open(ctx, pdf)
	if err != nil {
		return parser.ParseResult{}, true, err
	}
	defer slicer.Close()
	batchSize := 40
	if value := os.Getenv("LIG_CLIENT_OCR_PAGE_BATCH_SIZE"); value != "" {
		batchSize, err = strconv.Atoi(value)
		if err != nil || batchSize < 1 {
			return parser.ParseResult{}, true, errors.New("LIG_CLIENT_OCR_PAGE_BATCH_SIZE must be a positive integer")
		}
	}
	pages := personalOCRPages(slicer.PageCount(), normalizer.Pages)
	if len(pages) == 0 {
		return parser.ParseResult{}, true, errors.New("personal OCR page selection contains no pages in this PDF")
	}
	sourceDigest, _ := inputs["_lig_source_digest"].(string)
	if sourceDigest == "" {
		sourceDigest = fmt.Sprintf("%x", sha256.Sum256(pdf))
	}
	parsed := parser.ParseResult{JSON: []parser.DocItem{}, File: map[string]any{"page_count": slicer.PageCount(), "parse_method": method}}
	for start := 0; start < len(pages); {
		if err := ctx.Err(); err != nil {
			return parser.ParseResult{}, true, err
		}
		stop := start + min(batchSize, len(pages)-start)
		window := pages[start:stop]
		runtime.ReportProgressMessage(ctx, "Parser", fmt.Sprintf("[개인 OCR] 본인 PC에서 %d/%d 페이지 구간 분석", start+1, len(pages)))
		result, err := clientocr.Parse(ctx, db, documentID, globals.TaskID(ctx), engine, func(loadCtx context.Context) ([]byte, error) {
			return slicer.Extract(loadCtx, window)
		}, fmt.Sprintf("%s/%v", sourceDigest, window), len(window))
		if err != nil {
			if errors.Is(err, clientocr.ErrPending) {
				runtime.ReportProgressMessage(ctx, "Parser", fmt.Sprintf("[개인 OCR] %v · 실행 슬롯을 반환하고 자동 재시도합니다.", err))
			}
			return parser.ParseResult{}, true, err
		}
		converted, err := personalOCRResult(result, len(window))
		if err != nil {
			return parser.ParseResult{}, true, err
		}
		parsed.Warnings = append(parsed.Warnings, converted.Warnings...)
		for _, item := range converted.JSON {
			fields := item.ToMap()
			positions := parser.PDFPositionRows(fields["positions"])
			for _, position := range positions {
				page, ok := position[0].(float64)
				if !ok || math.IsNaN(page) || math.IsInf(page, 0) || math.Trunc(page) != page || page < 1 || page > float64(len(window)) {
					return parser.ParseResult{}, true, errors.New("personal OCR returned a page outside its submitted window")
				}
				position[0] = float64(window[int(page)-1] + 1)
			}
			fields["positions"] = positions
			if len(positions) > 0 {
				fields["page_number"] = positions[0][0]
			} else if page, ok := fields["page_number"].(float64); ok {
				fields["page_number"] = float64(window[int(page)-1] + 1)
			}
			parsed.JSON = append(parsed.JSON, parser.RawItem{M: fields})
		}
		start = stop
	}
	parsed = parser.AttachPDFOutlines(normalizer.NormalizeResult(ctx, filename, parsed), pdf)
	return parsed, true, parsed.Err
}

func personalOCRPages(count int, ranges [][]int) []int {
	pages := make([]int, 0, count)
	for index := 0; index < count; index++ {
		included := len(ranges) == 0
		for _, bounds := range ranges {
			if len(bounds) == 2 && index+1 >= bounds[0] && index+1 <= bounds[1] {
				included = true
			}
		}
		if included {
			pages = append(pages, index)
		}
	}
	return pages
}

func personalOCRResult(result *clientocr.Result, pageCount int) (parser.ParseResult, error) {
	if err := clientocr.ValidateResult(result, pageCount); err != nil {
		return parser.ParseResult{}, err
	}
	items := make([]parser.DocItem, 0, len(result.Items))
	for _, fields := range result.Items {
		fields["_preserve_order"] = true
		items = append(items, parser.RawItem{M: fields})
	}
	return parser.ParseResult{JSON: items, File: map[string]any{"page_count": pageCount}, Warnings: result.Warnings}, nil
}
