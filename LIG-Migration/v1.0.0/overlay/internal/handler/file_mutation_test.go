package handler

import (
	"errors"
	"fmt"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/indexstate"
)

func TestFileMutationConflictCodePreservesWrappedPause(t *testing.T) {
	if code := fileMutationErrorCode(fmt.Errorf("linked file: %w", indexstate.ErrPaused)); code != common.CodeConflict {
		t.Fatalf("pause code=%v", code)
	}
	if code := fileMutationErrorCode(errors.New("invalid file name")); code != common.CodeBadRequest {
		t.Fatalf("validation code=%v", code)
	}
}
