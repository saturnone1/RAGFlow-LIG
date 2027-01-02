//
//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//  You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.
//

package models

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"

	"ragflow/internal/common"
)

// A lost response after the upload started cannot tell us whether the
// provider accepted the document. Failures before writing remain retryable.
func submitPaddleOCR(client *http.Client, req *http.Request) ([]byte, error) {
	return submitPaddleOCRWithLimit(client, req, 0)
}

// submitPaddleOCRWithLimit is submitPaddleOCR that fails when the response body
// is larger than maxBytes. Zero means no limit.
func submitPaddleOCRWithLimit(client *http.Client, req *http.Request, maxBytes int64) ([]byte, error) {
	var started atomic.Bool
	trace := &httptrace.ClientTrace{WroteHeaders: func() { started.Store(true) }}
	resp, err := client.Do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err != nil {
		if started.Load() {
			return nil, fmt.Errorf("%w: %w", ErrPaddleOCRNoReplay, err)
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		status := &APIStatusError{Status: resp.StatusCode, Body: readErrorBody(resp.Body)}
		// Even a direct error can come from a gateway after the provider
		// accepted the document. Neither driver has an idempotency key.
		return nil, fmt.Errorf("%w: %w", ErrPaddleOCRNoReplay, status)
	}
	var reader io.Reader = resp.Body
	if maxBytes > 0 {
		reader = io.LimitReader(resp.Body, maxBytes+1)
	}
	body, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("%w: failed to read response body: %w", ErrPaddleOCRNoReplay, err)
	}
	if maxBytes > 0 && int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("%w: response body exceeds %d bytes", ErrPaddleOCRNoReplay, maxBytes)
	}
	return body, nil
}

// paddleOCRCallTimeout returns the deadline for one OCR call: the caller's
// timeout when set, otherwise the shared long-operation default.
func paddleOCRCallTimeout(ocrConfig *OCRConfig) time.Duration {
	if ocrConfig != nil && ocrConfig.Timeout > 0 {
		return ocrConfig.Timeout
	}
	return longOpCallTimeout
}

// paddleOCRDetectFileType determines the input file type code expected by
// the PaddleX layout parsing endpoint: 0 for PDF, 1 for images.
func paddleOCRDetectFileType(content []byte, fileURL *string) int {
	if bytes.HasPrefix(content, []byte("%PDF")) {
		return 0
	}
	if fileURL != nil && *fileURL != "" {
		clean := strings.ToLower(strings.Split(*fileURL, "?")[0])
		if strings.HasSuffix(clean, ".pdf") {
			return 0
		}
	}
	return 1
}

// paddleOCRConfigFromAPIKey reads endpoint, token and algorithm from stored
// provider settings. Both OCR protocols share the same settings decoder.
func paddleOCRConfigFromAPIKey(apiKey string) (baseURL, accessToken, algorithm string) {
	if strings.TrimSpace(apiKey) == "" {
		return "", "", ""
	}
	raw, err := paddleOCRConfigValues(apiKey)
	if err != nil {
		return "", "", ""
	}
	get := func(key string) string {
		var value string
		_ = json.Unmarshal(raw[key], &value)
		return strings.TrimSpace(value)
	}
	baseURL = get("paddleocr_base_url")
	if baseURL == "" {
		baseURL = get("paddleocr_api_url")
	}
	return baseURL, get("paddleocr_access_token"), get("paddleocr_algorithm")
}

// paddleOCRResolvedAPIConfig resolves the wire config for the PaddleOCR
// drivers: the bearer token comes from the api_key JSON payload when present,
// and the base url falls back from the instance field through the payload to
// the PADDLEOCR_BASE_URL / PADDLEOCR_API_URL env vars. A plain-text api_key
// passes through untouched; an empty base url is left for the driver's catalog
// default.
func paddleOCRResolvedAPIConfig(apiConfig *APIConfig) *APIConfig {
	if apiConfig == nil {
		return nil
	}
	apiKey := ""
	if apiConfig.ApiKey != nil {
		apiKey = *apiConfig.ApiKey
	}
	baseURL := ""
	if apiConfig.BaseURL != nil {
		baseURL = strings.TrimSpace(*apiConfig.BaseURL)
	}
	keyBaseURL, keyAccessToken, _ := paddleOCRConfigFromAPIKey(apiKey)
	if keyAccessToken != "" {
		apiKey = keyAccessToken
	} else if values, err := paddleOCRConfigValues(apiKey); err == nil {
		apiKey = ""
		_ = json.Unmarshal(values["api_key"], &apiKey)
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(apiKey)), "bearer ") {
		apiKey = strings.TrimSpace(strings.TrimSpace(apiKey)[7:])
	}
	if baseURL == "" {
		baseURL = keyBaseURL
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(common.GetEnv(common.EnvPaddleOCRBaseUrl))
	}
	if baseURL == "" {
		baseURL = strings.TrimSpace(common.GetEnv(common.EnvPaddleOCRAPIURL))
	}
	return &APIConfig{ApiKey: &apiKey, Region: apiConfig.Region, BaseURL: &baseURL}
}

// paddleOCRAlgorithm resolves the OCR algorithm the drivers advertise: an
// explicit OCRConfig override (parser setup) wins, then the api_key payload,
// then the PADDLEOCR_ALGORITHM env var, then the PaddleOCR-VL default.
func paddleOCRAlgorithm(ocrConfig *OCRConfig, apiConfig *APIConfig) string {
	if ocrConfig != nil {
		if algorithm := strings.TrimSpace(ocrConfig.Algorithm); algorithm != "" {
			return algorithm
		}
	}
	apiKey := ""
	if apiConfig != nil && apiConfig.ApiKey != nil {
		apiKey = *apiConfig.ApiKey
	}
	if _, _, algorithm := paddleOCRConfigFromAPIKey(apiKey); strings.TrimSpace(algorithm) != "" {
		return strings.TrimSpace(algorithm)
	}
	if algorithm := strings.TrimSpace(common.GetEnv(common.EnvPaddleOCRAlgorithm)); algorithm != "" {
		return algorithm
	}
	return "PaddleOCR-VL"
}
