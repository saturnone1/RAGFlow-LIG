package models

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ragflow/internal/common"
)

type paddleHTTPOptions struct {
	endpoint        string
	token           string
	algorithm       string
	timeout         time.Duration
	inputMode       string
	format          string
	dpi             float64
	requestTemplate any
	responsePath    []string
	responseFormat  string
	fileField       string
	model           string
}

func paddleOCRConfigValues(encoded string) (map[string]json.RawMessage, error) {
	var root map[string]json.RawMessage
	if json.Unmarshal([]byte(encoded), &root) != nil || root == nil {
		return nil, errors.New("PaddleOCR settings must be a JSON object")
	}
	normalize := func(input map[string]json.RawMessage) map[string]json.RawMessage {
		output := make(map[string]json.RawMessage, len(input))
		for key, value := range input {
			lower := strings.ToLower(key)
			if _, canonical := input[lower]; canonical && key != lower {
				continue
			}
			output[lower] = value
		}
		return output
	}
	root = normalize(root)
	if nested := bytes.TrimSpace(root["api_key"]); bytes.HasPrefix(nested, []byte("{")) {
		var values map[string]json.RawMessage
		if json.Unmarshal(nested, &values) != nil {
			return nil, errors.New("PaddleOCR api_key configuration is invalid")
		}
		values = normalize(values)
		for key, value := range root {
			if key != "api_key" {
				values[key] = value
			}
		}
		return values, nil
	}
	return root, nil
}

func (p *PaddleOCRLocalModel) httpOptions(api *APIConfig, ocr *OCRConfig, model *string) (paddleHTTPOptions, error) {
	options := paddleHTTPOptions{inputMode: "pdf", format: "json", dpi: 144, responseFormat: "paddle", fileField: "file"}
	mode := "base"
	var values map[string]json.RawMessage
	if api != nil && api.ApiKey != nil {
		options.token = strings.TrimSpace(*api.ApiKey)
		if strings.HasPrefix(options.token, "{") {
			var err error
			values, err = paddleOCRConfigValues(options.token)
			if err != nil {
				return options, err
			}
			options.token = ""
			read := func(name string) (string, error) {
				var value string
				if raw, ok := values[name]; ok {
					if json.Unmarshal(raw, &value) != nil {
						return "", fmt.Errorf("PaddleOCR %s must be text", name)
					}
				}
				return strings.TrimSpace(value), nil
			}
			if _, ok := values["api_key"]; ok {
				value, err := read("api_key")
				if err != nil {
					return options, err
				}
				options.token = value
			}
			for name, dest := range map[string]*string{"paddleocr_access_token": &options.token, "paddleocr_algorithm": &options.algorithm, "paddleocr_endpoint_mode": &mode, "paddleocr_input_mode": &options.inputMode, "paddleocr_request_format": &options.format, "paddleocr_response_format": &options.responseFormat, "paddleocr_file_field": &options.fileField} {
				if _, ok := values[name]; !ok {
					continue
				}
				value, err := read(name)
				if err != nil {
					return options, err
				}
				*dest = value
			}
			if raw, ok := values["paddleocr_render_dpi"]; ok {
				if json.Unmarshal(raw, &options.dpi) != nil || options.dpi <= 0 {
					return options, errors.New("PaddleOCR render DPI must be positive")
				}
			}
			if options.format != "ais" {
				options.requestTemplate, err = decodePaddleTemplate(values["paddleocr_request_template"])
				if err != nil {
					return options, err
				}
				var pointer string
				if raw, ok := values["paddleocr_response_pointer"]; ok && json.Unmarshal(raw, &pointer) != nil {
					return options, errors.New("PaddleOCR response path must be text")
				}
				options.responsePath, err = paddlePointerTokens(pointer)
				if err != nil {
					return options, err
				}
			}
		}
	}
	if options.format == "ais" {
		mode = "endpoint"
	}
	base := ""
	if api != nil && api.BaseURL != nil {
		base = strings.TrimSpace(*api.BaseURL)
	}
	if base == "" && values != nil {
		for _, key := range []string{"paddleocr_base_url", "paddleocr_api_url"} {
			if raw, ok := values[key]; ok {
				if json.Unmarshal(raw, &base) != nil {
					return options, errors.New("PaddleOCR endpoint must be text")
				}
				if strings.TrimSpace(base) != "" {
					break
				}
			}
		}
	}
	if base == "" {
		var err error
		base, err = p.baseModel.GetBaseURL(nil)
		if err != nil {
			return options, errors.New("PaddleOCR HTTP endpoint is not configured")
		}
	}
	endpoint, err := url.Parse(strings.TrimSpace(base))
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.Fragment != "" || endpoint.Scheme != "http" && endpoint.Scheme != "https" {
		return options, errors.New("PaddleOCR HTTP endpoint must be an HTTP(S) URL without credentials or fragment")
	}
	switch mode {
	case "endpoint":
	case "base":
		suffix := strings.Trim(p.baseModel.URLSuffix.OCR, "/")
		if suffix != "" && !strings.HasSuffix(strings.TrimRight(endpoint.Path, "/"), "/"+suffix) {
			endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/" + suffix
			endpoint.RawPath = ""
		}
	default:
		return options, errors.New("PaddleOCR endpoint mode must be endpoint or base")
	}
	options.endpoint = endpoint.String()
	if options.inputMode != "pdf" && options.inputMode != "images" {
		return options, errors.New("PaddleOCR input mode must be pdf or images")
	}
	if options.format != "json" && options.format != "multipart" && options.format != "ais" {
		return options, errors.New("PaddleOCR request format must be json, multipart or ais")
	}
	if options.format == "ais" {
		options.inputMode, options.responseFormat = "images", "ais"
	}
	if options.responseFormat == "ais" && options.format != "ais" {
		return options, errors.New("AIS response mapping requires AIS Gateway request format")
	}
	if options.responseFormat != "paddle" && options.responseFormat != "paddle_result" && options.responseFormat != "text" && options.responseFormat != "ais" {
		return options, errors.New("PaddleOCR response format must be paddle, paddle_result or text")
	}
	if options.responseFormat == "text" && options.inputMode != "images" {
		return options, errors.New("PaddleOCR text responses require page-image input mode to preserve PDF page identities")
	}
	if options.requestTemplate != nil {
		if options.format != "json" {
			return options, errors.New("PaddleOCR request templates require JSON request format")
		}
		_, hasFile, err := expandPaddleTemplate(options.requestTemplate, map[string]any{"{{file_base64}}": "probe", "{{file_type}}": 1, "{{algorithm}}": "probe", "{{model}}": "probe"})
		if err != nil {
			return options, err
		}
		if !hasFile {
			return options, errors.New("PaddleOCR request template must contain {{file_base64}}")
		}
	}
	if options.format == "multipart" && options.fileField == "" {
		return options, errors.New("PaddleOCR multipart file field is empty")
	}
	if options.format == "multipart" {
		for _, r := range options.fileField {
			if r < 33 || r > 126 || r == '"' || r == '\\' {
				return options, errors.New("PaddleOCR multipart file field contains unsafe characters")
			}
		}
	}
	if strings.HasPrefix(strings.ToLower(options.token), "bearer ") {
		options.token = strings.TrimSpace(options.token[7:])
	}
	for _, r := range options.token {
		if r < 33 || r > 126 {
			return options, errors.New("PaddleOCR Access Token must be one printable token")
		}
	}
	if ocr != nil && strings.TrimSpace(ocr.Algorithm) != "" {
		options.algorithm = strings.TrimSpace(ocr.Algorithm)
	}
	if ocr != nil && ocr.Timeout > 0 {
		options.timeout = ocr.Timeout
	}
	if options.algorithm == "" {
		options.algorithm = "PaddleOCR"
		if model != nil {
			name := strings.ToLower(*model)
			if strings.Contains(name, "vl") {
				options.algorithm = "PaddleOCR-VL"
			} else if strings.Contains(name, "structure") {
				options.algorithm = "PP-StructureV3"
			}
		}
	}
	options.model = options.algorithm
	if model != nil && strings.TrimSpace(*model) != "" {
		options.model = *model
	}
	return options, nil
}

func paddleEndpointLabel(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "invalid endpoint"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func paddleHTTPStatusError(endpoint string, status int) error {
	hint := "request rejected; check endpoint and selected request format"
	switch status {
	case 401, 403:
		hint = "authentication rejected; check Access Token"
	case 404:
		hint = "endpoint not found; check protocol and exact URL"
	case 405:
		hint = "endpoint does not accept this HTTP method"
	case 502, 503, 504:
		hint = "gateway or OCR service is unavailable"
	}
	return fmt.Errorf("PaddleOCR HTTP %d (%s): %s", status, paddleEndpointLabel(endpoint), hint)
}

func paddleHTTPTransportError(ctx context.Context, endpoint string, err error) error {
	label := paddleEndpointLabel(endpoint)
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("PaddleOCR request deadline exceeded (%s): %w", label, ctx.Err())
		}
		return fmt.Errorf("PaddleOCR request cancelled (%s): %w", label, ctx.Err())
	}
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var certificate x509.CertificateInvalidError
	switch {
	case errors.As(err, &authority):
		return fmt.Errorf("PaddleOCR TLS server certificate is not trusted; configure the server CA (%s)", label)
	case errors.As(err, &hostname):
		return fmt.Errorf("PaddleOCR TLS certificate does not match the endpoint hostname (%s)", label)
	case errors.As(err, &certificate):
		return fmt.Errorf("PaddleOCR TLS certificate is invalid or expired (%s)", label)
	}
	var network net.Error
	if errors.As(err, &network) && network.Timeout() {
		return fmt.Errorf("PaddleOCR network request timed out (%s)", label)
	}
	if strings.Contains(err.Error(), "non-public address") {
		return fmt.Errorf("PaddleOCR cloud protocol refuses a non-public address; use the HTTP provider for an internal gateway (%s)", label)
	}
	return fmt.Errorf("PaddleOCR HTTP endpoint is unreachable (%s)", label)
}

func paddleSecrets(api *APIConfig) []string {
	if api == nil || api.ApiKey == nil {
		return nil
	}
	key := strings.TrimSpace(*api.ApiKey)
	if key == "" {
		return nil
	}
	secrets := []string{key}
	trimmed := strings.TrimSpace(strings.TrimPrefix(strings.ToLower(key), "bearer"))
	if strings.HasPrefix(strings.ToLower(key), "bearer ") {
		secrets = append(secrets, trimmed)
	}
	return secrets
}

func redactPaddleSecrets(text string, secrets ...string) string {
	for _, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if secret == "" {
			continue
		}
		for _, variant := range []string{secret, url.QueryEscape(secret)} {
			if variant != "" {
				text = strings.ReplaceAll(text, variant, "[REDACTED]")
			}
		}
	}
	return text
}

func safePaddleStatusError(status int, body string, secrets ...string) *APIStatusError {
	body = strings.TrimSpace(redactPaddleSecrets(body, secrets...))
	if status == http.StatusRequestEntityTooLarge && body == "" {
		body = "file too large"
	}
	return &APIStatusError{Status: status, Body: body}
}

func (p *PaddleOCRLocalModel) postHTTP(ctx context.Context, data []byte, fileType int, options paddleHTTPOptions) (*OCRFileResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, paddleOCRCallTimeout(&OCRConfig{Timeout: options.timeout}))
	defer cancel()
	ctx = common.WithProviderMetadataOnly(ctx)
	var body bytes.Buffer
	contentType := "application/json"
	if options.format == "multipart" {
		writer := multipart.NewWriter(&body)
		part, err := writer.CreateFormFile(options.fileField, ocrUploadFilename(data))
		if err != nil {
			return nil, errors.New("cannot prepare PaddleOCR multipart file")
		}
		if _, err := part.Write(data); err != nil {
			return nil, errors.New("cannot prepare PaddleOCR multipart bytes")
		}
		for key, value := range map[string]string{"algorithm": options.algorithm, "fileType": fmt.Sprint(fileType), "useDocOrientationClassify": "false", "useDocUnwarping": "false"} {
			if writer.WriteField(key, value) != nil {
				return nil, errors.New("cannot prepare PaddleOCR multipart options")
			}
		}
		if writer.Close() != nil {
			return nil, errors.New("cannot finish PaddleOCR multipart request")
		}
		contentType = writer.FormDataContentType()
	} else if options.format == "ais" {
		payload, err := aisOCRPayload(data)
		if err != nil {
			return nil, err
		}
		if err := json.NewEncoder(&body).Encode(payload); err != nil {
			return nil, errors.New("cannot encode AIS OCR request")
		}
	} else {
		file := base64.StdEncoding.EncodeToString(data)
		var payload any = map[string]any{"file": file, "fileType": fileType, "algorithm": options.algorithm, "useDocOrientationClassify": false, "useDocUnwarping": false}
		if options.requestTemplate != nil {
			var err error
			payload, _, err = expandPaddleTemplate(options.requestTemplate, map[string]any{"{{file_base64}}": file, "{{file_type}}": fileType, "{{algorithm}}": options.algorithm, "{{model}}": options.model})
			if err != nil {
				return nil, err
			}
		}
		if err := json.NewEncoder(&body).Encode(payload); err != nil {
			return nil, errors.New("cannot encode PaddleOCR JSON request")
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, options.endpoint, &body)
	if err != nil {
		return nil, errors.New("cannot create PaddleOCR HTTP request")
	}
	request.Header.Set("Content-Type", contentType)
	if options.token != "" {
		request.Header.Set("Authorization", "Bearer "+options.token)
	}
	// The service answers only when OCR is done, so a configured timeout must
	// not be cut short by the shared client's response-header timeout.
	client := *p.baseModel.httpClient
	if options.timeout > 0 {
		client = *common.GetSchemeSafeLongCallHTTPClient()
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	label := paddleEndpointLabel(options.endpoint)
	secrets := append([]string{options.token}, paddleSecrets(&APIConfig{ApiKey: &options.token})...)
	if err != nil {
		return nil, fmt.Errorf("%w: failed to send request to local PaddleOCR: %w", ErrPaddleOCRNoReplay, paddleHTTPTransportError(ctx, options.endpoint, err))
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		readBody, _ := io.ReadAll(io.LimitReader(response.Body, 64*1024))
		statusErr := safePaddleStatusError(response.StatusCode, string(readBody), secrets...)
		return nil, fmt.Errorf("%w: %w", ErrPaddleOCRNoReplay, statusErr)
	}
	content, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: PaddleOCR HTTP response read failed (%s)", ErrPaddleOCRNoReplay, label)
	}
	if options.format == "ais" {
		return parseAISResponse(content, data)
	}
	if options.responseFormat == "text" && len(options.responsePath) == 0 && strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "json") {
		var text *string
		if json.Unmarshal(content, &text) != nil || text == nil {
			return nil, fmt.Errorf("%w: PaddleOCR HTTP text mapping requires a JSON string or a response path selecting text (%s)", ErrPaddleOCRNoReplay, label)
		}
	}
	mapped, err := mapPaddleResponse(content, options)
	if err != nil {
		return nil, fmt.Errorf("%w: PaddleOCR HTTP response mapping failed (%s): %s", ErrPaddleOCRNoReplay, label, redactPaddleSecrets(err.Error(), secrets...))
	}
	result, err := parsePaddleOCRResultBody(mapped)
	if err != nil {
		safe := strings.TrimSpace(redactPaddleSecrets(err.Error(), secrets...))
		if safe == "" {
			safe = "invalid or failed inference response"
		}
		return nil, fmt.Errorf("%w: PaddleOCR HTTP returned an invalid or failed inference response (%s): %s", ErrPaddleOCRNoReplay, label, safe)
	}
	if len(result.Warnings) > 0 {
		return nil, fmt.Errorf("%w: PaddleOCR HTTP returned partial page failures (%s)", ErrPaddleOCRNoReplay, label)
	}
	if result.Text != nil && strings.TrimSpace(*result.Text) == "" && options.inputMode != "images" {
		return nil, fmt.Errorf("%w: PaddleOCR HTTP returned an invalid or failed inference response (%s): parsed empty text", ErrPaddleOCRNoReplay, label)
	}
	return result, nil
}

func (p *PaddleOCRLocalModel) callHTTP(ctx context.Context, model *string, content []byte, api *APIConfig, ocr *OCRConfig) (*OCRFileResponse, error) {
	if len(content) == 0 {
		return nil, errors.New("PaddleOCR HTTP requires non-empty file content")
	}
	options, err := p.httpOptions(api, ocr, model)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(content, []byte("%PDF")) && options.inputMode == "images" {
		return p.postPDFPages(ctx, content, options)
	}
	fileType := 1
	if bytes.HasPrefix(content, []byte("%PDF")) {
		fileType = 0
	}
	result, err := p.postHTTP(ctx, content, fileType, options)
	if err == nil {
		common.Info("PaddleOCR HTTP inference completed")
	}
	return result, err
}
