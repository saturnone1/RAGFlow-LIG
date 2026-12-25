//go:build cgo

package ocrclient

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"ragflow/internal/clientocr"
	"ragflow/internal/common"
)

type workerRequest struct {
	Operation string        `json:"operation"`
	Config    *engineConfig `json:"config,omitempty"`
	PDF       []byte        `json:"pdf,omitempty"`
}

type workerResponse struct {
	Ready   bool              `json:"ready"`
	Result  *clientocr.Result `json:"result,omitempty"`
	Failure engineFailure     `json:"failure,omitempty"`
}

type isolatedExecutor struct {
	cfg        engineConfig
	mu         sync.Mutex
	command    *exec.Cmd
	input      io.WriteCloser
	output     *os.File
	reader     *json.Decoder
	waited     chan error
	grace      time.Duration
	newCommand func() (*exec.Cmd, error)
}

func newIsolatedExecutor(cfg engineConfig) *isolatedExecutor {
	return &isolatedExecutor{cfg: cfg, grace: 5 * time.Second, newCommand: func() (*exec.Cmd, error) {
		binary, err := os.Executable()
		if err != nil {
			return nil, err
		}
		return exec.Command(binary, "--personal-ocr-worker"), nil
	}}
}

func (e *isolatedExecutor) stopLocked() {
	if e.command == nil {
		return
	}
	_ = e.input.Close()
	_ = e.command.Process.Signal(os.Interrupt)
	timer := time.NewTimer(e.grace)
	select {
	case <-e.waited:
	case <-timer.C:
		_ = e.command.Process.Kill()
		<-e.waited
	}
	timer.Stop()
	_ = e.input.Close()
	_ = e.output.Close()
	e.command = nil
	e.input = nil
	e.output = nil
	e.reader = nil
	e.waited = nil
}

func (e *isolatedExecutor) close() { e.mu.Lock(); defer e.mu.Unlock(); e.stopLocked() }

func (e *isolatedExecutor) startLocked() error {
	if e.command != nil {
		return nil
	}
	command, err := e.newCommand()
	if err != nil {
		return errors.New("cannot locate personal OCR worker executable")
	}
	input, err := command.StdinPipe()
	if err != nil {
		return errors.New("cannot create personal OCR worker input")
	}
	output, childOutput, err := os.Pipe()
	if err != nil {
		_ = input.Close()
		return errors.New("cannot create personal OCR worker output")
	}
	command.ExtraFiles = []*os.File{childOutput}
	command.Env = []string{}
	for _, name := range []string{"PATH", "LD_LIBRARY_PATH", "LANG", "LC_ALL", "TZ"} {
		if value, ok := os.LookupEnv(name); ok {
			command.Env = append(command.Env, name+"="+value)
		}
	}
	// Native libraries may write to stdout/stderr. Only FD 3 carries the RPC;
	// raw inference diagnostics must not become document/API-key log output.
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	if err := command.Start(); err != nil {
		_ = input.Close()
		_ = output.Close()
		_ = childOutput.Close()
		return errors.New("cannot start personal OCR worker")
	}
	_ = childOutput.Close()
	e.command = command
	e.input = input
	e.output = output
	e.reader = json.NewDecoder(output)
	e.waited = make(chan error, 1)
	waited := e.waited
	go func() { waited <- command.Wait() }()
	return nil
}

func (e *isolatedExecutor) exchange(ctx context.Context, request workerRequest) (workerResponse, error) {
	var result workerResponse
	finished := make(chan error, 1)
	input, reader := e.input, e.reader
	go func() {
		err := json.NewEncoder(input).Encode(request)
		if err == nil {
			err = reader.Decode(&result)
		}
		finished <- err
	}()
	select {
	case err := <-finished:
		if err != nil {
			e.stopLocked()
			return workerResponse{}, errEngineNotReady
		}
		return result, nil
	case <-ctx.Done():
		e.stopLocked()
		<-finished
		return workerResponse{}, context.Cause(ctx)
	}
}

func (e *isolatedExecutor) readyLocked(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.command != nil {
		response, err := e.exchange(ctx, workerRequest{Operation: "ready"})
		if err != nil {
			return err
		}
		if !response.Ready || response.Failure != "" {
			return errEngineNotReady
		}
		return nil
	}
	if err := e.startLocked(); err != nil {
		return err
	}
	response, err := e.exchange(ctx, workerRequest{Operation: "initialize", Config: &e.cfg})
	if err != nil {
		return err
	}
	if !response.Ready || response.Failure != "" {
		e.stopLocked()
		return errEngineNotReady
	}
	return nil
}

func (e *isolatedExecutor) Ready(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.readyLocked(ctx)
}

func (e *isolatedExecutor) Parse(ctx context.Context, pdf []byte) (*clientocr.Result, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.readyLocked(ctx); err != nil {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		return nil, errEngineNotReady
	}
	response, err := e.exchange(ctx, workerRequest{Operation: "parse", PDF: pdf})
	if err != nil {
		return nil, err
	}
	if response.Failure != "" {
		return nil, failureCode(response.Failure)
	}
	if response.Result == nil {
		return nil, errParseFailed
	}
	return response.Result, nil
}

func runWorker(ctx context.Context) error {
	output := os.NewFile(3, "ocr_result")
	if output == nil {
		return errors.New("personal OCR worker output is missing")
	}
	defer output.Close()
	if err := common.InitLogger("error", common.FileOutput{}, "personal_ocr_worker"); err != nil {
		return errors.New("cannot initialize personal OCR worker logging")
	}
	decoder, encoder := json.NewDecoder(os.Stdin), json.NewEncoder(output)
	var engine *localEngine
	for {
		var request workerRequest
		if err := decoder.Decode(&request); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return errors.New("invalid personal OCR worker input")
		}
		var response workerResponse
		switch request.Operation {
		case "initialize":
			if engine != nil || request.Config == nil {
				return errors.New("invalid personal OCR worker initialization")
			}
			engine = &localEngine{cfg: *request.Config}
			if err := engine.Ready(ctx); err != nil {
				response.Failure = errEngineNotReady
			}
			response.Ready = response.Failure == ""
		case "ready":
			if engine == nil {
				return errors.New("personal OCR worker is not initialized")
			}
			if err := engine.Ready(ctx); err != nil {
				response.Failure = errEngineNotReady
			}
			response.Ready = response.Failure == ""
		case "parse":
			if engine == nil {
				return errors.New("personal OCR worker is not initialized")
			}
			result, err := engine.Parse(ctx, request.PDF)
			response.Result = result
			response.Failure = failureCode(err)
		default:
			return errors.New("unknown personal OCR worker operation")
		}
		if err := encoder.Encode(response); err != nil {
			return errors.New("personal OCR worker output closed")
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
	}
}

// Run handles the two personal-OCR modes before normal server bootstrap.
// The worker has no network registration credentials and opens no listener.
func Run(ctx context.Context, args []string, report func(Event)) (bool, error) {
	if len(args) == 0 || args[0] != "--personal-ocr" && args[0] != "--personal-ocr-worker" {
		return false, nil
	}
	if args[0] == "--personal-ocr-worker" {
		if len(args) != 1 {
			return true, errors.New("worker accepts no configuration flags")
		}
		return true, runWorker(ctx)
	}
	flags := flag.NewFlagSet("personal-ocr", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	path := flags.String("config", "/state/client.json", "personal OCR configuration JSON")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return true, errors.New("usage: --personal-ocr --config /state/client.json")
	}
	cfg, err := readConfig(*path)
	if err != nil {
		return true, err
	}
	engine := newIsolatedExecutor(cfg.engineConfig())
	defer engine.close()
	a, err := newAgent(cfg, engine, report)
	if err != nil {
		return true, err
	}
	err = a.run(ctx)
	engine.close()
	if ctx.Err() == nil && (errors.Is(err, errSuperseded) || statusOf(err) == 409 || isFatalControl(err)) {
		// Keep the supervisor alive: Docker's restart policy must not turn a
		// revoked registration into a new instance that takes ownership back.
		a.emitFailure("control_stopped", err, "")
		a.emit(Event{State: "restart_required", HTTPStatus: statusOf(err)})
		<-ctx.Done()
		return true, context.Cause(ctx)
	}
	return true, err
}
