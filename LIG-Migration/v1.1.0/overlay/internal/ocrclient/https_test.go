package ocrclient

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHTTPSExpiredCertificateDoesNotRequireCA(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"wrong.invalid"},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(-24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			t.Error("user authentication was removed")
		}
		response(w, nil)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	server.StartTLS()
	defer server.Close()
	if !server.Certificate().NotAfter.Before(time.Now()) {
		t.Fatal("test certificate is not expired")
	}
	a := makeTestAgent(t, server, nil, nil)
	if err := a.rpc(t.Context(), "GET", "/v1/client_ocr/policy", nil, "", nil); err != nil {
		t.Fatal("expired, self-signed, mismatched certificate blocked personal OCR", err)
	}
}

func TestHTTPUpgradeToHTTPSPreservesOCRPost(t *testing.T) {
	var hits atomic.Int32
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if r.Method != "POST" || r.URL.Path != "/v1/client_ocr/devices" ||
			r.Header.Get("Authorization") != "Bearer "+testKey ||
			json.NewDecoder(r.Body).Decode(&body) != nil || body["engine"] != "deepdoc" {
			t.Error("HTTPS upgrade lost path, method, credentials or request body")
		}
		hits.Add(1)
		response(w, nil)
	}))
	defer secure.Close()
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, secure.URL+r.URL.RequestURI(), http.StatusPermanentRedirect)
	}))
	defer plain.Close()
	a := makeTestAgent(t, plain, nil, nil)
	if err := a.rpc(t.Context(), "POST", "/v1/client_ocr/devices", map[string]string{"engine": "deepdoc"}, "", nil); err != nil || hits.Load() != 1 {
		t.Fatalf("same-host HTTPS upgrade failed: %v", err)
	}
}

func TestHTTPSUpgradeRejectsChangedOriginPathMethodAndLoops(t *testing.T) {
	original, _ := http.NewRequest("POST", "http://server.internal/v1/client_ocr/devices", strings.NewReader("body"))
	for _, destination := range []string{"https://other.internal/v1/client_ocr/devices", "http://server.internal/v1/client_ocr/devices", "https://server.internal/capture", "https://server.internal/v1/client_ocr/devices?token=capture", "https://user@server.internal/v1/client_ocr/devices"} {
		parsed, _ := url.Parse(destination)
		next := &http.Request{Method: "POST", URL: parsed}
		if followHTTPSUpgrade(next, []*http.Request{original}) != http.ErrUseLastResponse {
			t.Fatal("unsafe redirect accepted")
		}
	}
	next, _ := http.NewRequest("GET", "https://server.internal/v1/client_ocr/devices", nil)
	if followHTTPSUpgrade(next, []*http.Request{original}) != http.ErrUseLastResponse {
		t.Fatal("POST to GET redirect accepted")
	}
	next.Method = "POST"
	if followHTTPSUpgrade(next, []*http.Request{original, original}) != http.ErrUseLastResponse {
		t.Fatal("redirect loop accepted")
	}
}
