package embedding

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"

	"ragflow/internal/entity/models"
)

const failoverGroupRef = "gp-0123456789abcdef0123456789abcdef"

func failoverMember(id string, driver *flakyDriver) *models.EmbeddingModel {
	model := models.NewEmbeddingModel(driver, strPtr(id), &models.APIConfig{}, 128)
	model.ModelID = id
	return model
}

func TestEncoderGroupFailover_SwitchesToNextMemberOnTerminalError(t *testing.T) {
	freezeBackoff(t)
	bad := &flakyDriver{failures: 99, err: errors.New("SILICONFLOW API error: 401 Unauthorized")}
	good := &flakyDriver{}
	resolves := 0
	enc := NewGroupEncoder(failoverMember("member-a", bad), "tenant", failoverGroupRef, &gorm.DB{},
		func(context.Context, string, string) (*models.EmbeddingModel, error) {
			resolves++
			return failoverMember("member-b", good), nil
		})

	vecs, err := enc.Encode(t.Context(), []string{"a", "b"})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if len(vecs) != 2 || resolves != 1 || bad.calls != 1 || good.calls != 1 {
		t.Fatalf("vectors=%d resolves=%d bad=%d good=%d, want 2/1/1/1", len(vecs), resolves, bad.calls, good.calls)
	}
	if enc.currentModelID() != "member-b" {
		t.Fatalf("current member = %q, want member-b", enc.currentModelID())
	}
}

func TestEncoderGroupFailover_ExhaustedGroupReportsLastFailure(t *testing.T) {
	freezeBackoff(t)
	bad := &flakyDriver{failures: 99, err: errors.New("SILICONFLOW API error: 401 Unauthorized")}
	enc := NewGroupEncoder(failoverMember("member-a", bad), "tenant", failoverGroupRef, &gorm.DB{},
		func(context.Context, string, string) (*models.EmbeddingModel, error) {
			return failoverMember("member-a", bad), nil
		})

	_, err := enc.Encode(t.Context(), []string{"a"})
	if err == nil || !strings.Contains(err.Error(), "exhausted") || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v, want an exhausted-group error carrying the member failure", err)
	}
}

func TestEncoderGroupFailover_NonGroupReferenceNeverResolvesAgain(t *testing.T) {
	freezeBackoff(t)
	bad := &flakyDriver{failures: 99, err: errors.New("SILICONFLOW API error: 401 Unauthorized")}
	resolved := false
	enc := NewGroupEncoder(failoverMember("member-a", bad), "tenant", "plain-model", &gorm.DB{},
		func(context.Context, string, string) (*models.EmbeddingModel, error) {
			resolved = true
			return failoverMember("member-b", &flakyDriver{}), nil
		})

	if _, err := enc.Encode(t.Context(), []string{"a"}); err == nil {
		t.Fatal("expected the member failure to surface")
	}
	if resolved || bad.calls != 1 {
		t.Fatalf("resolved=%v calls=%d, want a plain pass-through", resolved, bad.calls)
	}
}
