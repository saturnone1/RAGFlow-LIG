package ocrclient

import "errors"

// engineFailure carries a safe classification across the isolated worker RPC.
// It never includes provider responses, credentials or document content.
type engineFailure string

const (
	errEngineNotReady engineFailure = "ENGINE_NOT_READY"
	errOutOfMemory    engineFailure = "OUT_OF_MEMORY"
	errInputInvalid   engineFailure = "INPUT_INVALID"
	errParseFailed    engineFailure = "PARSE_FAILED"
)

func (err engineFailure) Error() string { return "personal OCR engine failure: " + string(err) }

func failureCode(err error) engineFailure {
	if err == nil {
		return ""
	}
	var failure engineFailure
	if errors.As(err, &failure) {
		switch failure {
		case errEngineNotReady, errOutOfMemory, errInputInvalid, errParseFailed:
			return failure
		}
	}
	return errParseFailed
}
