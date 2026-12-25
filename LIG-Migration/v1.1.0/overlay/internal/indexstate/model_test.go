package indexstate

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	mysqldriver "github.com/go-sql-driver/mysql"
	"ragflow/internal/entity"
)

type modelLockUnavailable struct{}

func (modelLockUnavailable) Error() string    { return "fixture lock unavailable" }
func (modelLockUnavailable) SQLState() string { return "55P03" }

func TestModelGuardMapsOnlyNonblockingLockConflict(t *testing.T) {
	for _, err := range []error{&mysqldriver.MySQLError{Number: 3572}, modelLockUnavailable{}} {
		if got := modelGuardError(fmt.Errorf("fixture: %w", err)); !errors.Is(got, ErrModelBusy) {
			t.Fatalf("lock conflict not mapped: %v", got)
		}
	}
	other := errors.New("database unavailable")
	if got := modelGuardError(other); !errors.Is(got, other) {
		t.Fatal("unrelated database failure was hidden")
	}
}

func TestActivationRejectsMissingOrInactiveTargetModel(t *testing.T) {
	for _, invalid := range []string{"missing", "inactive", "not_embedding"} {
		t.Run(invalid, func(t *testing.T) {
			s, kb := fixture(t)
			job := queue(t, s, kb, "new-model")
			worker := strings.Repeat("b", 32)
			if claim, err := s.Claim(t.Context(), job.ID, worker); err != nil || claim == nil {
				t.Fatalf("claim: %v", err)
			}
			if err := s.SetPlan(t.Context(), job.ID, worker, 0, 12); err != nil {
				t.Fatal(err)
			}
			if err := s.Verify(t.Context(), job.ID, worker, 0, strings.Repeat("a", 64)); err != nil {
				t.Fatal(err)
			}
			// Simulate an out-of-band database change; public model mutations are
			// guarded separately, but activation must still fail closed.
			query := s.db.Model(&entity.TenantModel{}).Where("id = ?", job.TargetTenantModelID)
			switch invalid {
			case "missing":
				if err := query.Delete(&entity.TenantModel{}).Error; err != nil {
					t.Fatal(err)
				}
			case "inactive":
				if err := query.Update("status", "inactive").Error; err != nil {
					t.Fatal(err)
				}
			case "not_embedding":
				if err := query.Update("model_type", int(entity.ModelTypeChat)).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Activate(t.Context(), job.ID, worker); err == nil {
				t.Fatal("invalid target activated")
			}
			if snapshot(current(t, s, kb.ID)) != Source(job) {
				t.Fatal("failed activation changed serving model or generation")
			}
		})
	}
}
