package ocrclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"ragflow/internal/clientocr"
)

// Event contains operational metadata only, never credentials or document text.
type Event struct {
	State      string
	JobID      string
	HTTPStatus int
}

type executor interface {
	Ready(context.Context) error
	Parse(context.Context, []byte) (*clientocr.Result, error)
}

type agent struct {
	cfg                                   config
	http                                  *http.Client
	origin, key, instance                 string
	engine                                executor
	ready                                 atomic.Bool
	report                                func(Event)
	reportMu                              sync.Mutex
	heartbeatMu                           sync.Mutex
	heartbeatEvery, pollEvery, retryEvery time.Duration
}

func newAgent(cfg config, engine executor, report func(Event)) (*agent, error) {
	client, origin, key, err := makeHTTPClient(cfg)
	if err != nil {
		return nil, err
	}
	instance, err := requestID()
	if err != nil {
		client.CloseIdleConnections()
		return nil, err
	}
	if report == nil {
		report = func(Event) {}
	}
	return &agent{cfg: cfg, http: client, origin: origin, key: key, instance: instance, engine: engine, report: report,
		heartbeatEvery: 20 * time.Second, pollEvery: 2 * time.Second, retryEvery: 3 * time.Second}, nil
}

func wait(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-timer.C:
		return nil
	}
}

func isFatalControl(err error) bool {
	status := statusOf(err)
	return errors.Is(err, errProtocol) || status == 400 || status == 401 || status == 403 || (status >= 300 && status < 400)
}

func (a *agent) setReady(ctx context.Context, ready bool) error {
	if a.ready.Swap(ready) == ready {
		return nil
	}
	call, done := context.WithTimeout(ctx, 10*time.Second)
	err := a.heartbeat(call)
	done()
	if statusOf(err) == 409 {
		return errSuperseded
	}
	if isFatalControl(err) {
		return err
	}
	return nil
}

func (a *agent) waitForEngine(ctx context.Context) error {
	for {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err := a.engine.Ready(ctx); err == nil {
			if err := a.setReady(ctx, true); err != nil {
				return err
			}
			return nil
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err := a.setReady(ctx, false); err != nil {
			return err
		}
		a.emit(Event{State: "engine_not_ready"})
		if err := wait(ctx, a.retryEvery); err != nil {
			return err
		}
	}
}

func (a *agent) emit(event Event) {
	a.reportMu.Lock()
	defer a.reportMu.Unlock()
	a.report(event)
}

func (a *agent) emitFailure(state string, err error, id string) {
	var connection *connectionError
	if errors.As(err, &connection) {
		state = connection.reason
	}
	a.emit(Event{State: state, JobID: id, HTTPStatus: statusOf(err)})
}

func (a *agent) run(parent context.Context) error {
	ctx, cancel := context.WithCancelCause(parent)
	var background sync.WaitGroup
	registered := false
	defer func() {
		cancel(context.Canceled)
		background.Wait()
		if registered {
			a.ready.Store(false)
			cleanup, done := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
			_ = a.rpc(cleanup, "POST", "/v1/client_ocr/devices/"+a.cfg.Engine+"/disconnect", map[string]string{"instance_id": a.instance}, "", nil)
			done()
		}
		a.http.CloseIdleConnections()
	}()
	for {
		call, done := context.WithTimeout(ctx, 30*time.Second)
		err := a.register(call)
		done()
		if err == nil {
			break
		}
		a.emitFailure("registration_unavailable", err, "")
		if isFatalControl(err) {
			return err
		}
		if err := wait(ctx, a.retryEvery); err != nil {
			return err
		}
	}
	registered = true
	a.emit(Event{State: "connected"})
	background.Go(func() { a.keepHeartbeat(ctx, cancel) })
	token, err := requestID()
	if err != nil {
		return err
	}
	for {
		wasReady := a.ready.Load()
		if err := a.waitForEngine(ctx); err != nil {
			return err
		}
		if !wasReady {
			a.emit(Event{State: "ready"})
		}
		call, done := context.WithTimeout(ctx, 30*time.Second)
		claim, started, err := a.claim(call, token)
		done()
		if err != nil {
			if isFatalControl(err) {
				return err
			}
			a.emitFailure("claim_unavailable", err, "")
			// A transport failure may have lost a successful claim response.
			// Preserve the claim ID until a definitive response is received.
			if statusOf(err) == 409 {
				token, err = requestID()
				if err != nil {
					return err
				}
			}
			if err := wait(ctx, a.retryEvery); err != nil {
				return err
			}
			continue
		}
		if claim == nil {
			if err := wait(ctx, a.pollEvery); err != nil {
				return err
			}
			continue
		}
		err = a.runJob(ctx, claim, started)
		if statusOf(err) == 401 || errors.Is(err, errProtocol) {
			return err
		}
		if err != nil {
			a.emitFailure("job_abandoned", err, claim.ID)
		}
		if err := ctx.Err(); err != nil {
			return context.Cause(ctx)
		}
		token, err = requestID()
		if err != nil {
			return err
		}
	}
}

func (a *agent) keepHeartbeat(ctx context.Context, cancel context.CancelCauseFunc) {
	for wait(ctx, a.heartbeatEvery) == nil {
		call, done := context.WithTimeout(ctx, 10*time.Second)
		err := a.heartbeat(call)
		done()
		if err == nil {
			continue
		}
		a.emitFailure("heartbeat_unavailable", err, "")
		if statusOf(err) == 409 {
			cancel(errSuperseded)
			return
		}
		if isFatalControl(err) {
			cancel(err)
			return
		}
	}
}

func (a *agent) keepLease(ctx context.Context, claim *clientocr.Claim, started time.Time, cancel context.CancelCauseFunc) {
	period := time.Duration(claim.LeaseSeconds) * time.Second / 3
	expires := started.Add(time.Duration(claim.LeaseSeconds) * time.Second)
	for {
		if err := wait(ctx, period); err != nil {
			return
		}
		remaining := time.Until(expires)
		if remaining <= 0 {
			cancel(errLeaseLost)
			return
		}
		call, done := context.WithTimeout(ctx, min(10*time.Second, remaining))
		requestStarted := time.Now()
		err := a.rpc(call, "POST", claim.RenewPath, nil, claim.Lease, nil)
		done()
		if err == nil {
			expires = requestStarted.Add(time.Duration(claim.LeaseSeconds) * time.Second)
			period = time.Duration(claim.LeaseSeconds) * time.Second / 3
			continue
		}
		if status := statusOf(err); status == 409 || status == 401 || status == 403 || isFatalControl(err) {
			cancel(err)
			return
		}
		period = min(a.retryEvery, time.Until(expires))
		if period <= 0 {
			cancel(errLeaseLost)
			return
		}
	}
}

func (a *agent) runJob(parent context.Context, claim *clientocr.Claim, started time.Time) error {
	ctx, cancel := context.WithCancelCause(parent)
	var background sync.WaitGroup
	background.Go(func() { a.keepLease(ctx, claim, started, cancel) })
	defer func() { cancel(context.Canceled); background.Wait() }()
	a.emit(Event{State: "job_received", JobID: claim.ID})
	var input []byte
	for {
		response, err := a.request(ctx, "GET", claim.InputPath, nil, claim.Lease)
		if err == nil {
			input, err = io.ReadAll(response.Body)
			response.Body.Close()
		}
		if err == nil {
			break
		}
		if status := statusOf(err); status == 409 || status == 403 || isFatalControl(err) {
			return err
		}
		if err := wait(ctx, a.retryEvery); err != nil {
			return err
		}
	}
	result, err := a.engine.Parse(ctx, input)
	input = nil
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if err != nil {
		a.emit(Event{State: "parse_failed", JobID: claim.ID})
		code := failureCode(err)
		if err := a.publishFailure(ctx, claim, string(code)); err != nil {
			return err
		}
		if code == errEngineNotReady || code == errOutOfMemory {
			if err := a.setReady(ctx, false); err != nil {
				return err
			}
			return code
		}
		return nil
	}
	if err := clientocr.ValidateResult(result, claim.PageCount); err != nil {
		a.emit(Event{State: "invalid_engine_result", JobID: claim.ID})
		return a.publishFailure(ctx, claim, "PARSE_FAILED")
	}
	data, err := json.Marshal(result)
	if err != nil {
		return a.publishFailure(ctx, claim, "PARSE_FAILED")
	}
	for {
		err := a.rpcBytes(ctx, "PUT", claim.ResultPath, data, claim.Lease, nil)
		if err == nil {
			a.emit(Event{State: "job_submitted", JobID: claim.ID})
			return nil
		}
		if status := statusOf(err); status == 409 || status == 403 || isFatalControl(err) {
			return err
		}
		a.emitFailure("result_upload_retry", err, claim.ID)
		if err := wait(ctx, a.retryEvery); err != nil {
			return err
		}
	}
}

func (a *agent) publishFailure(ctx context.Context, claim *clientocr.Claim, code string) error {
	for {
		err := a.rpc(ctx, "POST", claim.FailurePath, map[string]string{"code": code}, claim.Lease, nil)
		if err == nil {
			return nil
		}
		if status := statusOf(err); status == 409 || status == 403 || isFatalControl(err) {
			return err
		}
		if err := wait(ctx, a.retryEvery); err != nil {
			return err
		}
	}
}
