package models

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"sort"
	"strconv"
	"strings"
)

func aisOCRPayload(data []byte) (map[string]any, error) {
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") {
		return nil, errors.New("AIS OCR requires a PNG or JPEG image; use page-image input for PDFs")
	}
	return map[string]any{
		"image":        "data:image/" + format + ";base64," + base64.StdEncoding.EncodeToString(data),
		"merge_layout": true, "merge_ocr": true, "with_score": false,
	}, nil
}

func aisBBox(raw json.RawMessage) ([]float64, error) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	var values []json.RawMessage
	if json.Unmarshal(raw, &values) != nil || len(values) != 4 {
		return nil, errors.New("AIS OCR returned an invalid bounding box")
	}
	box := make([]float64, 4)
	for i, value := range values {
		text := string(value)
		if len(value) > 0 && value[0] == '"' && json.Unmarshal(value, &text) != nil {
			return nil, errors.New("AIS OCR returned an invalid coordinate")
		}
		number, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
			return nil, errors.New("AIS OCR returned an invalid coordinate")
		}
		box[i] = number
	}
	if box[2] < box[0] || box[3] < box[1] {
		return nil, errors.New("AIS OCR returned an inverted bounding box")
	}
	return box, nil
}

func parseAISResponse(content, source []byte) (*OCRFileResponse, error) {
	type line struct {
		Text string          `json:"text"`
		BBox json.RawMessage `json:"bbox"`
	}
	type block struct {
		Label string          `json:"label"`
		BBox  json.RawMessage `json:"bbox"`
		Data  []line          `json:"data"`
	}
	var envelope struct {
		Message string           `json:"message"`
		Data    map[string]block `json:"data"`
	}
	if json.Unmarshal(content, &envelope) != nil || envelope.Data == nil || strings.TrimSpace(envelope.Message) != "" {
		return nil, errors.New("AIS OCR returned a failed or invalid inference response")
	}
	geometry, _, err := image.DecodeConfig(bytes.NewReader(source))
	if err != nil {
		return nil, errors.New("cannot read AIS OCR source image dimensions")
	}
	page := OCRPage{Width: float64(geometry.Width), Height: float64(geometry.Height), Blocks: []OCRBlock{}}
	keys := make([]string, 0, len(envelope.Data))
	for key := range envelope.Data {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, ea := strconv.ParseUint(keys[i], 10, 64)
		b, eb := strconv.ParseUint(keys[j], 10, 64)
		if ea == nil && eb == nil && a != b {
			return a < b
		}
		if (ea == nil) != (eb == nil) {
			return ea == nil
		}
		return keys[i] < keys[j]
	})
	var texts []string
	for _, key := range keys {
		region := envelope.Data[key]
		if region.Data == nil {
			return nil, errors.New("AIS OCR returned a block without text data")
		}
		box, err := aisBBox(region.BBox)
		if err != nil {
			return nil, err
		}
		var lines []string
		for _, item := range region.Data {
			lineBox, err := aisBBox(item.BBox)
			if err != nil {
				return nil, err
			}
			if box == nil {
				box = lineBox
			} else if len(lineBox) == 4 {
				box = []float64{math.Min(box[0], lineBox[0]), math.Min(box[1], lineBox[1]), math.Max(box[2], lineBox[2]), math.Max(box[3], lineBox[3])}
			}
			if text := strings.TrimSpace(item.Text); text != "" {
				lines = append(lines, text)
			}
		}
		text := strings.Join(lines, "\n")
		page.Blocks = append(page.Blocks, OCRBlock{Text: text, Label: region.Label, BBox: box})
		if text != "" {
			texts = append(texts, text)
		}
	}
	text := strings.Join(texts, "\n\n")
	return &OCRFileResponse{Text: &text, Pages: []OCRPage{page}}, nil
}
