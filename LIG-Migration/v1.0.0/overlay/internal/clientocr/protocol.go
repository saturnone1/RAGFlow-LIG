// Package clientocr brokers account-owned OCR jobs fetched by personal clients.
package clientocr

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"regexp"
	"strings"
	"time"

	"ragflow/internal/parser/parser"
)

const ProtocolVersion = 2

var (
	ErrPending       = errors.New("personal OCR is queued or the owner's client is offline")
	errStale         = errors.New("personal OCR lease or registration is no longer current")
	errInactive      = errors.New("personal OCR document run is no longer active")
	errInvalidResult = errors.New("personal OCR returned invalid structured output")
	instancePattern  = regexp.MustCompile(`^[a-f0-9]{32}$`)
)

const (
	leaseDuration  = 90 * time.Second
	onlineDuration = 90 * time.Second
	jobBucket      = "lig-personal-ocr"
)

// Result carries canonical Go parser items, not engine-specific Python tuples.
type Result struct {
	Protocol int              `json:"protocol"`
	Items    []map[string]any `json:"items"`
	Warnings []string         `json:"warnings,omitempty"`
}

// Claim describes a leased job. Input and result paths stay on the same server.
type Claim struct {
	ID           string `json:"id"`
	Engine       string `json:"engine"`
	Lease        string `json:"lease"`
	LeaseSeconds int    `json:"lease_seconds"`
	InputPath    string `json:"input_path"`
	ResultPath   string `json:"result_path"`
	RenewPath    string `json:"renew_path"`
	FailurePath  string `json:"failure_path"`
	PageCount    int    `json:"page_count"`
}

func validEngine(engine string) bool { return engine == "deepdoc" || engine == "paddleocr-vl" }

// Engine resolves the saved parser selection, independently of model names.
func Engine(selection string) string {
	switch strings.ToLower(strings.TrimSpace(selection)) {
	case "client-deepdoc":
		return "deepdoc"
	case "client-paddleocr-vl":
		return "paddleocr-vl"
	default:
		return ""
	}
}

func digest(value string) string {
	return digestBytes([]byte(value))
}

func digestBytes(value []byte) string {
	hash := sha256.Sum256(value)
	return hex.EncodeToString(hash[:])
}

func number(value any) (float64, bool) {
	switch n := value.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case int:
		return float64(n), true
	default:
		return 0, false
	}
}

// ValidateResult checks canonical positions before a client result enters ingestion.
func ValidateResult(result *Result, pageCount int) error {
	if result == nil || result.Protocol != ProtocolVersion || result.Items == nil || pageCount < 1 {
		return errInvalidResult
	}
	for _, item := range result.Items {
		if item == nil {
			return errInvalidResult
		}
		if _, exists := item["media_ref"]; exists {
			return errInvalidResult
		}
		kind, _ := item[parser.DocTypeKey].(string)
		switch kind {
		case parser.DocTypeText:
			if _, ok := item["text"].(string); !ok {
				return errInvalidResult
			}
		case parser.DocTypeTable:
			if _, ok := item["table"].(map[string]any); !ok {
				return errInvalidResult
			}
		case parser.DocTypeImage:
			image, ok := item["image"].(string)
			if !ok {
				return errInvalidResult
			}
			if strings.HasPrefix(image, "data:") {
				prefix, payload, found := strings.Cut(image, ",")
				if !found || (prefix != "data:image/png;base64" && prefix != "data:image/jpeg;base64" && prefix != "data:image/webp;base64" && prefix != "data:image/gif;base64") {
					return errInvalidResult
				}
				image = payload
			}
			if _, err := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding.Strict(), strings.NewReader(image))); err != nil {
				return errInvalidResult
			}
		default:
			return errInvalidResult
		}
		if value, exists := item["page_number"]; exists {
			page, ok := number(value)
			if !ok || math.Trunc(page) != page || page < 1 || page > float64(pageCount) {
				return errInvalidResult
			}
		}
		if raw, exists := item["positions"]; exists {
			if raw == nil {
				continue
			}
			rows, ok := raw.([]any)
			if !ok {
				return errInvalidResult
			}
			for _, row := range rows {
				values, ok := row.([]any)
				if !ok || len(values) != 5 {
					return errInvalidResult
				}
				coordinates := [5]float64{}
				for index, value := range values {
					if coordinates[index], ok = number(value); !ok {
						return errInvalidResult
					}
				}
				if math.Trunc(coordinates[0]) != coordinates[0] || coordinates[0] < 1 || coordinates[0] > float64(pageCount) ||
					coordinates[1] < 0 || coordinates[2] < coordinates[1] || coordinates[3] < 0 || coordinates[4] < coordinates[3] {
					return errInvalidResult
				}
			}
		}
	}
	return nil
}
