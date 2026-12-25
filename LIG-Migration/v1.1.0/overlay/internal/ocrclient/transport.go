package ocrclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"

	"ragflow/internal/clientocr"
)

var (
	errProtocol   = errors.New("personal OCR protocol mismatch; use matching server and client images")
	errSuperseded = errors.New("this personal OCR instance was removed or replaced; it will not take registration back automatically")
	errLeaseLost  = errors.New("personal OCR job lease is no longer current")
	jobIDPattern  = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type httpError struct{ status int }

func (err *httpError) Error() string { return fmt.Sprintf("OCR server returned HTTP %d", err.status) }

type connectionError struct{ reason string }

func (err *connectionError) Error() string {
	return "personal OCR server connection failed: " + err.reason
}

func statusOf(err error) int {
	var response *httpError
	if errors.As(err, &response) {
		return response.status
	}
	return 0
}

func requestID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", errors.New("cannot generate personal OCR request identity")
	}
	return hex.EncodeToString(value[:]), nil
}

func (a *agent) request(ctx context.Context, method, path string, data []byte, lease string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, a.origin+path, bytes.NewReader(data))
	if err != nil {
		return nil, errProtocol
	}
	request.Header.Set("Authorization", "Bearer "+a.key)
	request.Header.Set("X-OCR-Instance", a.instance)
	if data != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if lease != "" {
		request.Header.Set("X-OCR-Lease", lease)
	}
	response, err := a.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Do not retain an http.Request in an error: it contains Authorization.
		return nil, &connectionError{reason: "network_unavailable"}
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, &httpError{status: response.StatusCode}
	}
	return response, nil
}

func (a *agent) rpc(ctx context.Context, method, path string, payload any, lease string, target any) error {
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return errProtocol
		}
	}
	return a.rpcBytes(ctx, method, path, body, lease, target)
}

func (a *agent) rpcBytes(ctx context.Context, method, path string, body []byte, lease string, target any) error {
	response, err := a.request(ctx, method, path, body, lease)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var envelope struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	decoder := json.NewDecoder(response.Body)
	if decoder.Decode(&envelope) != nil || envelope.Code == nil || *envelope.Code != 0 || decoder.Decode(new(any)) != io.EOF {
		return errProtocol
	}
	if target != nil && json.Unmarshal(envelope.Data, target) != nil {
		return errProtocol
	}
	return nil
}

func (a *agent) register(ctx context.Context) error {
	var registered struct {
		Engine    string `json:"engine"`
		Protocol  int    `json:"protocol"`
		Transport string `json:"transport"`
	}
	err := a.rpc(ctx, "POST", "/v1/client_ocr/devices", map[string]any{"engine": a.cfg.Engine, "instance_id": a.instance, "name": a.cfg.Name, "ready": a.ready.Load()}, "", &registered)
	if err != nil {
		return err
	}
	if registered.Protocol != clientocr.ProtocolVersion || registered.Engine != a.cfg.Engine || registered.Transport != "pull" {
		return errProtocol
	}
	return nil
}

func (a *agent) heartbeat(ctx context.Context) error {
	a.heartbeatMu.Lock()
	defer a.heartbeatMu.Unlock()
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return a.rpc(ctx, "POST", "/v1/client_ocr/devices/"+a.cfg.Engine+"/heartbeat", map[string]any{"instance_id": a.instance, "ready": a.ready.Load()}, "", nil)
}

func validateClaim(claim *clientocr.Claim, engine, token string) error {
	if claim == nil {
		return nil
	}
	if !jobIDPattern.MatchString(claim.ID) || claim.Engine != engine || claim.Lease != token || claim.PageCount < 1 || claim.LeaseSeconds < 1 || claim.LeaseSeconds > 3600 {
		return errProtocol
	}
	base := "/v1/client_ocr/jobs/" + claim.ID
	if claim.InputPath != base+"/input" || claim.ResultPath != base+"/result" || claim.RenewPath != base+"/renew" || claim.FailurePath != base+"/failure" {
		return errProtocol
	}
	return nil
}

func (a *agent) claim(ctx context.Context, token string) (*clientocr.Claim, time.Time, error) {
	started := time.Now()
	var claimed *clientocr.Claim
	err := a.rpc(ctx, "POST", "/v1/client_ocr/devices/"+a.cfg.Engine+"/claim", map[string]any{"instance_id": a.instance, "claim_id": token}, "", &claimed)
	if err != nil {
		return nil, started, err
	}
	if err := validateClaim(claimed, a.cfg.Engine, token); err != nil {
		return nil, started, err
	}
	return claimed, started, nil
}
