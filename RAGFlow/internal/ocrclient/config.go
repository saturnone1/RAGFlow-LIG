// Package ocrclient runs a personal OCR executor that only connects out to RAGFlow.
package ocrclient

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

type config struct {
	IgnoredCAFile        json.RawMessage `json:"ca_file,omitempty"`
	ServerURL            string          `json:"server_url"`
	APIKeyFile           string          `json:"api_key_file"`
	Engine               string          `json:"engine"`
	Name                 string          `json:"name"`
	ModelDir             string          `json:"model_dir"`
	PaddleURL            string          `json:"paddle_url"`
	DPI                  float64         `json:"dpi"`
	CPUCores             int             `json:"cpu_cores"`
	InferenceConcurrency int             `json:"inference_concurrency"`
	PageConcurrency      int             `json:"page_concurrency"`
}

func readConfig(path string) (config, error) {
	var cfg config
	file, err := os.Open(path)
	if err != nil {
		return cfg, errors.New("cannot open personal OCR configuration")
	}
	defer file.Close()
	reader := bufio.NewReader(file)
	if prefix, _ := reader.Peek(3); string(prefix) == "\xef\xbb\xbf" {
		_, _ = reader.Discard(3)
	}
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&cfg) != nil || decoder.Decode(new(any)) != io.EOF {
		return cfg, errors.New("invalid personal OCR configuration JSON or unknown option")
	}
	cfg.IgnoredCAFile = nil
	cfg.ServerURL = strings.TrimSpace(cfg.ServerURL)
	root := filepath.Dir(path)
	for _, field := range []*string{&cfg.APIKeyFile, &cfg.ModelDir} {
		if *field != "" && !filepath.IsAbs(*field) {
			*field = filepath.Join(root, *field)
		}
	}
	if cfg.ModelDir == "" {
		cfg.ModelDir = "/models/deepdoc"
	}
	if cfg.PaddleURL == "" {
		cfg.PaddleURL = "http://paddleocr-vl-api:8080/layout-parsing"
	}
	if cfg.Engine == "" {
		cfg.Engine = "deepdoc"
	}
	if cfg.Name == "" {
		cfg.Name = "Personal OCR"
	}
	if cfg.DPI == 0 {
		cfg.DPI = 144
	}
	if cfg.InferenceConcurrency == 0 {
		cfg.InferenceConcurrency = 1
	}
	if cfg.PageConcurrency == 0 {
		cfg.PageConcurrency = 2
	}
	if cfg.Engine != "deepdoc" && cfg.Engine != "paddleocr-vl" {
		return cfg, errors.New("personal OCR engine must be deepdoc or paddleocr-vl")
	}
	if cfg.APIKeyFile == "" || cfg.CPUCores < 0 || cfg.InferenceConcurrency < 1 || cfg.PageConcurrency < 1 || cfg.PageConcurrency > 16 || cfg.DPI <= 0 || utf8.RuneCountInString(cfg.Name) > 128 || strings.ContainsAny(cfg.Name, "\r\n\x00") {
		return cfg, errors.New("invalid personal OCR key file, name, DPI or inference settings (page_concurrency: 1 to 16)")
	}
	return cfg, nil
}

func makeHTTPClient(cfg config) (*http.Client, string, string, error) {
	server, err := url.Parse(cfg.ServerURL)
	if err != nil || (server.Scheme != "http" && server.Scheme != "https") || server.Hostname() == "" || server.User != nil || server.RawQuery != "" || server.Fragment != "" || (server.Path != "" && server.Path != "/") {
		return nil, "", "", errors.New("server_url must be the RAGFlow HTTP or HTTPS origin, without credentials, path or query")
	}
	keyBytes, err := os.ReadFile(cfg.APIKeyFile)
	if err != nil {
		return nil, "", "", errors.New("cannot read personal RAGFlow API key file")
	}
	key := strings.TrimSpace(strings.TrimPrefix(string(keyBytes), "\ufeff"))
	if strings.HasPrefix(strings.ToLower(key), "bearer ") {
		key = strings.TrimSpace(key[7:])
	}
	if key == "" {
		return nil, "", "", errors.New("personal RAGFlow API key file is empty")
	}
	for _, character := range key {
		if character < 33 || character > 126 {
			return nil, "", "", errors.New("personal API key must be one printable ASCII token")
		}
	}
	// Personal OCR is explicitly deployed on a trusted closed network. HTTPS is
	// optional and does not validate CA chains, hostnames or certificate expiry.
	options := &tls.Config{InsecureSkipVerify: true} //nolint:gosec // Explicit closed-network transport policy.
	transport := &http.Transport{
		// Never forward the personal API key through an inherited machine proxy.
		Proxy:           nil,
		DialContext:     (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig: options, TLSHandshakeTimeout: 10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second, IdleConnTimeout: 90 * time.Second,
		MaxIdleConnsPerHost: 4,
	}
	client := &http.Client{Transport: transport, CheckRedirect: followHTTPSUpgrade}
	return client, strings.TrimRight(server.String(), "/"), key, nil
}

func followHTTPSUpgrade(request *http.Request, via []*http.Request) error {
	if len(via) != 1 {
		return http.ErrUseLastResponse
	}
	original := via[0]
	if original.URL.Scheme != "http" || request.URL.Scheme != "https" ||
		!strings.EqualFold(original.URL.Hostname(), request.URL.Hostname()) ||
		request.URL.User != nil || request.URL.Fragment != "" ||
		request.Method != original.Method || request.URL.EscapedPath() != original.URL.EscapedPath() ||
		request.URL.RawQuery != original.URL.RawQuery {
		return http.ErrUseLastResponse
	}
	return nil
}
