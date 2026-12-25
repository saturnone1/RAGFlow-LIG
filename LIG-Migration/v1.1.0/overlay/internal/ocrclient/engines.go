//go:build cgo

package ocrclient

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"math"
	"net/http"
	"net/url"
	"runtime"
	"time"

	"ragflow/internal/clientocr"
	"ragflow/internal/common"
	"ragflow/internal/deepdoc/native"
	deepdocpdf "ragflow/internal/deepdoc/parser/pdf"
	infnative "ragflow/internal/deepdoc/parser/pdf/inference/native_analyzer"
	"ragflow/internal/deepdoc/parser/pdf/pdfium"
	doctype "ragflow/internal/deepdoc/parser/type"
	"ragflow/internal/entity/models"
	"ragflow/internal/parser/parser"
)

type localEngine struct {
	cfg         engineConfig
	initialized bool
}

// engineConfig deliberately contains no RAGFlow address, API key or CA path.
type engineConfig struct {
	Engine               string  `json:"engine"`
	ModelDir             string  `json:"model_dir"`
	PaddleURL            string  `json:"paddle_url"`
	DPI                  float64 `json:"dpi"`
	CPUCores             int     `json:"cpu_cores"`
	InferenceConcurrency int     `json:"inference_concurrency"`
	PageConcurrency      int     `json:"page_concurrency"`
}

func (c config) engineConfig() engineConfig {
	return engineConfig{c.Engine, c.ModelDir, c.PaddleURL, c.DPI, c.CPUCores, c.InferenceConcurrency, c.PageConcurrency}
}

func (e *localEngine) Ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.cfg.Engine == "deepdoc" {
		if !e.initialized {
			cores, _, err := native.ValidateInferenceConfig(runtime.GOMAXPROCS(0), e.cfg.CPUCores, e.cfg.InferenceConcurrency)
			if err != nil {
				return errors.New("invalid DeepDOC CPU configuration")
			}
			native.SetIntraOpThreads(cores)
			doctype.SetInferenceLimit(e.cfg.InferenceConcurrency)
			doctype.SetLocalInferenceLimit(doctype.LocalInferenceCapacity(e.cfg.InferenceConcurrency, runtime.GOMAXPROCS(0)))
			deepdocpdf.SetDeepDocConcurrency(e.cfg.InferenceConcurrency)
			deepdocpdf.SetPageConcurrency(e.cfg.PageConcurrency)
			if err := infnative.Register(e.cfg.ModelDir, infnative.DefaultDropScore); err != nil {
				return errors.New("DeepDOC native runtime initialization failed")
			}
			e.initialized = true
		}
		if !infnative.Serving() {
			return errors.New("DeepDOC model files are missing")
		}
		return nil
	}
	if e.cfg.Engine != "paddleocr-vl" {
		return errors.New("unsupported personal OCR engine")
	}
	u, err := url.Parse(e.cfg.PaddleURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid local PaddleOCR-VL endpoint")
	}
	u.Path, u.RawPath = "/health", ""
	check, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(check, http.MethodGet, u.String(), nil)
	if err != nil {
		return errors.New("invalid local PaddleOCR-VL health request")
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	response, err := client.Do(req)
	if err != nil {
		return errors.New("local PaddleOCR-VL is unreachable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("local PaddleOCR-VL is not healthy")
	}
	return nil
}

func (e *localEngine) Parse(ctx context.Context, data []byte) (*clientocr.Result, error) {
	if err := e.Ready(ctx); err != nil {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		return nil, errEngineNotReady
	}
	document, err := pdfium.Open(ctx, data)
	if err != nil {
		return nil, errInputInvalid
	}
	defer document.Close()
	count := document.PageCount()
	var parsed parser.ParseResult
	if e.cfg.Engine == "deepdoc" {
		p := parser.NewPDFParser()
		p.RenderDPI = e.cfg.DPI
		parsed = p.ParseWithResult(ctx, "document.pdf", data)
	} else {
		driver := models.NewPaddleOCRLocalModel(nil, models.URLSuffix{})
		model := "PaddleOCR-VL"
		encoded, err := json.Marshal(map[string]any{
			"paddleocr_endpoint_mode": "endpoint",
			"paddleocr_input_mode":    "images",
			"paddleocr_render_dpi":    e.cfg.DPI,
		})
		if err != nil {
			return nil, errors.New("invalid local PaddleOCR-VL configuration")
		}
		options := string(encoded)
		pages, err := driver.OCRFile(ctx, &model, data, nil, &models.APIConfig{BaseURL: &e.cfg.PaddleURL, ApiKey: &options}, &models.OCRConfig{Algorithm: "PaddleOCR-VL"}, &common.ModelUsage{})
		if err != nil {
			return nil, errEngineNotReady
		}
		parsed = parser.OCRPDFResult(ctx, "PaddleOCR-VL", "document.pdf", data, pages)
	}
	if parsed.Err != nil {
		return nil, errors.New("personal OCR PDF parsing failed")
	}
	result := &clientocr.Result{Protocol: clientocr.ProtocolVersion, Items: make([]map[string]any, 0, len(parsed.JSON))}
	for _, item := range parsed.JSON {
		fields := item.ToMap()
		if fields["doc_type_kwd"] == "image" {
			if inline, _ := fields["image"].(string); inline == "" {
				crop, err := cropImage(ctx, document, fields, e.cfg.DPI)
				if err != nil {
					return nil, err
				}
				fields["image"] = crop
			}
			delete(fields, "media_ref")
		}
		result.Items = append(result.Items, fields)
	}
	// Normalize typed tables/positions exactly as the network JSON decoder does.
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, errors.New("cannot encode personal OCR result")
	}
	if err := json.Unmarshal(encoded, &result); err != nil {
		return nil, errors.New("cannot normalize personal OCR result")
	}
	if err := clientocr.ValidateResult(result, count); err != nil {
		return nil, errors.New("personal OCR produced invalid structured output")
	}
	return result, nil
}

func numeric(value any) (float64, bool) {
	switch n := value.(type) {
	case int:
		return float64(n), true
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	default:
		return 0, false
	}
}

func cropImage(ctx context.Context, document *pdfium.Source, fields map[string]any, dpi float64) (string, error) {
	rows := parser.PDFPositionRows(fields["positions"])
	if len(rows) == 0 {
		rows = parser.PDFPositionRows(fields["_pdf_positions"])
	}
	var crops []image.Image
	width, height := 0, 0
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		var coords [5]float64
		for i, v := range row {
			var ok bool
			if coords[i], ok = numeric(v); !ok {
				return "", errors.New("invalid personal OCR figure coordinates")
			}
		}
		if coords[0] < 1 || math.Trunc(coords[0]) != coords[0] {
			return "", errors.New("invalid personal OCR figure page")
		}
		raster, err := document.RenderPage(ctx, int(coords[0])-1, dpi)
		if err != nil {
			return "", errors.New("cannot rasterize personal OCR figure")
		}
		scale := dpi / 72
		box := image.Rect(int(math.Floor(coords[1]*scale)), int(math.Floor(coords[3]*scale)), int(math.Ceil(coords[2]*scale)), int(math.Ceil(coords[4]*scale))).Intersect(raster.Bounds())
		if box.Empty() {
			return "", errors.New("personal OCR figure has no crop region")
		}
		crop := image.NewRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
		draw.Draw(crop, crop.Bounds(), raster, box.Min, draw.Src)
		crops = append(crops, crop)
		width = max(width, box.Dx())
		height += box.Dy()
	}
	if len(crops) == 0 {
		return "", errors.New("personal OCR figure is missing image bytes and coordinates")
	}
	combined := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(combined, combined.Bounds(), image.White, image.Point{}, draw.Src)
	y := 0
	for _, crop := range crops {
		box := image.Rect(0, y, crop.Bounds().Dx(), y+crop.Bounds().Dy())
		draw.Draw(combined, box, crop, crop.Bounds().Min, draw.Src)
		y += crop.Bounds().Dy()
	}
	var output bytes.Buffer
	if err := png.Encode(&output, combined); err != nil {
		return "", errors.New("cannot encode personal OCR figure")
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(output.Bytes()), nil
}
