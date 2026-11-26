package indexstate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
	"ragflow/internal/entity"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func fixture(t *testing.T) (*Store, *entity.Knowledgebase) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&entity.Knowledgebase{}, &entity.IngestionTask{}, &entity.EmbeddingMigration{}, &entity.DatasetMutation{}, &entity.TenantModel{}); err != nil {
		t.Fatal(err)
	}
	valid, model := "1", "old-model-row"
	kb := &entity.Knowledgebase{ID: "dataset", TenantID: "owner", CreatedBy: "owner", Name: "Public fixture",
		EmbdID: "old-model", TenantEmbdID: &model, Status: &valid}
	if err := db.Create(kb).Error; err != nil {
		t.Fatal(err)
	}
	return New(db), kb
}

func queue(t *testing.T, s *Store, kb *entity.Knowledgebase, target string) *entity.EmbeddingMigration {
	t.Helper()
	if err := s.db.Where("id = ?", target+"-row").FirstOrCreate(&entity.TenantModel{ID: target + "-row", ModelName: target, ModelType: int(entity.ModelTypeEmbedding), Extra: "{}"}).Error; err != nil {
		t.Fatal(err)
	}
	var job *entity.EmbeddingMigration
	err := s.db.Transaction(func(tx *gorm.DB) error {
		locked, err := lockDataset(t.Context(), tx, kb.ID)
		if err != nil {
			return err
		}
		job, err = s.EnqueueLocked(t.Context(), tx, locked, "owner", target, target+"-row")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func current(t *testing.T, s *Store, id string) *entity.Knowledgebase {
	t.Helper()
	var kb entity.Knowledgebase
	if err := s.db.Where("id = ?", id).Take(&kb).Error; err != nil {
		t.Fatal(err)
	}
	return &kb
}

func TestTransitionKeepsServingModelUntilVerifiedAtomicActivation(t *testing.T) {
	s, kb := fixture(t)
	oldContext, err := types.WithDatasetIndexSnapshots(t.Context(), snapshot(kb))
	if err != nil {
		t.Fatal(err)
	}
	job := queue(t, s, kb, "new-model")
	if repeated := queue(t, s, kb, "new-model"); repeated.ID != job.ID {
		t.Fatal("duplicate migration")
	}
	called := false
	if err := s.WithWrite(t.Context(), kb.ID, func(context.Context) error { called = true; return nil }); !errors.Is(err, ErrPaused) || called {
		t.Fatal("unapplied write was accepted during transition")
	}
	worker := strings.Repeat("a", 32)
	claimed, err := s.Claim(t.Context(), job.ID, worker)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v", err)
	}
	if snapshot(current(t, s, kb.ID)) != Source(job) {
		t.Fatal("claim changed the serving model/index")
	}
	if err := s.SetPlan(t.Context(), job.ID, worker, 2, 3); err != nil {
		t.Fatal(err)
	}
	buildContext := WithBuild(t.Context(), job.ID, worker)
	if err := s.WithWrite(buildContext, kb.ID, func(ctx context.Context) error {
		got, ok := types.DatasetIndexFromContext(ctx, kb.ID)
		if !ok || got != Target(job) {
			t.Error("candidate write used serving generation")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Checkpoint(t.Context(), job.ID, worker, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(t.Context(), job.ID, worker, 2, strings.Repeat("a", 64)); err == nil {
		t.Fatal("incomplete index verified")
	}
	if err := s.Activate(t.Context(), job.ID, worker); err == nil {
		t.Fatal("unverified index activated")
	}
	if err := s.Checkpoint(t.Context(), job.ID, worker, 2); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(t.Context(), job.ID, worker, 2, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if err := s.WithWrite(buildContext, kb.ID, func(context.Context) error { return nil }); !errors.Is(err, ErrLeaseLost) {
		t.Fatal("verified candidate remained mutable")
	}
	if err := s.Activate(t.Context(), job.ID, worker); err != nil {
		t.Fatal(err)
	}
	if got := snapshot(current(t, s, kb.ID)); got != Target(job) {
		t.Fatalf("model/index did not switch together: %v", got)
	}
	bound, err := s.ReadContext(oldContext, "ragflow_owner", kb.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := types.DatasetIndexFromContext(bound, kb.ID)
	if got != Source(job) {
		t.Fatal("in-flight old search lost its generation")
	}
	if err := s.WithWrite(oldContext, kb.ID, func(context.Context) error { t.Error("stale vector was written"); return nil }); !errors.Is(err, types.ErrDatasetIndexChanged) {
		t.Fatal(err)
	}
	bound, err = s.ReadContext(t.Context(), "ragflow_owner", kb.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = types.DatasetIndexFromContext(bound, kb.ID)
	if got != Target(job) {
		t.Fatal("new search did not resolve the active generation")
	}
	if active, err := s.Active(t.Context(), kb.ID); err != nil || active != nil {
		t.Fatal("completed job still paused writes")
	}
}

func TestDrainAllowsOnlyCapturedLiveRunsAndDefersNewAdmission(t *testing.T) {
	s, kb := fixture(t)
	run := "old-run"
	old := entity.IngestionTask{ID: "old-task", DatasetID: kb.ID, DocumentID: "doc-old", Status: common.RUNNING, PipelineLogID: &run}
	if err := s.db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	job := queue(t, s, kb, "next")
	ctx := WithIngestionRun(t.Context(), old.ID, run)
	if err := s.WithWrite(ctx, kb.ID, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("captured run could not finish: %v", err)
	}
	freshRun := "new-run"
	fresh := entity.IngestionTask{ID: "new-task", DatasetID: kb.ID, DocumentID: "doc-new", Status: common.CREATED, PipelineLogID: &freshRun}
	if err := s.db.Create(&fresh).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.AdmitIngestion(t.Context(), s.db, &fresh); !errors.Is(err, ErrPaused) {
		t.Fatal("new task was admitted during drain")
	}
	if err := s.AdmitIngestion(t.Context(), s.db, &old); err != nil {
		t.Fatal(err)
	}
	if claimed, err := s.Claim(t.Context(), job.ID, strings.Repeat("a", 32)); err != nil || claimed != nil {
		t.Fatal("migration started before old run finished")
	}
	if err := s.db.Model(&old).Update("status", common.STOPPING).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.WithWrite(ctx, kb.ID, func(context.Context) error { return nil }); !errors.Is(err, ErrPaused) {
		t.Fatal("stopping run still wrote")
	}
	if claimed, err := s.Claim(t.Context(), job.ID, strings.Repeat("a", 32)); err != nil || claimed != nil {
		t.Fatal("STOPPING run was ignored")
	}
	if err := s.db.Model(&old).Update("status", common.STOPPED).Error; err != nil {
		t.Fatal(err)
	}
	if claimed, err := s.Claim(t.Context(), job.ID, strings.Repeat("a", 32)); err != nil || claimed == nil {
		t.Fatal("queued new task prevented a drained build")
	}
}

func TestRestartLeaseFencesOldWorkerAndCancellationNeverReusesCandidate(t *testing.T) {
	s, kb := fixture(t)
	now := time.Now().UTC()
	s.now = func() time.Time { return now }
	job := queue(t, s, kb, "next")
	first, second := strings.Repeat("a", 32), strings.Repeat("b", 32)
	if _, err := s.Claim(t.Context(), job.ID, first); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPlan(t.Context(), job.ID, first, 4, 2); err != nil {
		t.Fatal(err)
	}
	if err := s.Checkpoint(t.Context(), job.ID, first, 2); err != nil {
		t.Fatal(err)
	}
	if claim, err := s.Claim(t.Context(), job.ID, second); err != nil || claim != nil {
		t.Fatal("live lease stolen")
	}
	now = now.Add(leaseTime + time.Second)
	restarted := New(s.db)
	restarted.now = s.now
	claim, err := restarted.Claim(t.Context(), job.ID, second)
	if err != nil || claim == nil || claim.ProcessedChunks != 2 || claim.TargetGeneration != job.TargetGeneration {
		t.Fatalf("restart lost checkpoint: %v", err)
	}
	if err := s.WithWrite(WithBuild(t.Context(), job.ID, first), kb.ID, func(context.Context) error { return nil }); !errors.Is(err, ErrLeaseLost) {
		t.Fatal("old worker was not fenced")
	}
	if err := restarted.Cancel(t.Context(), job.ID); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Activate(t.Context(), job.ID, second); !errors.Is(err, ErrLeaseLost) {
		t.Fatal("cancelled build activated")
	}
	if snapshot(current(t, s, kb.ID)) != Source(job) {
		t.Fatal("cancellation changed serving index")
	}
	if retry := queue(t, restarted, kb, "next"); retry.TargetGeneration <= job.TargetGeneration {
		t.Fatal("cancelled generation was reused")
	}
}

func TestActivationRollsBackModelWhenJobCompletionWriteFails(t *testing.T) {
	s, kb := fixture(t)
	job := queue(t, s, kb, "next")
	worker := strings.Repeat("a", 32)
	if _, err := s.Claim(t.Context(), job.ID, worker); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPlan(t.Context(), job.ID, worker, 0, 2); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(t.Context(), job.ID, worker, 0, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	injected := errors.New("fixture write failed")
	if err := s.db.Callback().Update().Before("gorm:update").Register("fixture:fail_completion", func(tx *gorm.DB) {
		if tx.Statement.Table == "lig_embedding_migration" {
			if values, ok := tx.Statement.Dest.(map[string]interface{}); ok && values["phase"] == Completed {
				tx.AddError(injected)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Activate(t.Context(), job.ID, worker); !errors.Is(err, injected) {
		t.Fatal(err)
	}
	if snapshot(current(t, s, kb.ID)) != Source(job) {
		t.Fatal("failed activation left half-switched model metadata")
	}
	s.db.Callback().Update().Remove("fixture:fail_completion")
	if err := s.Activate(t.Context(), job.ID, worker); err != nil {
		t.Fatal(err)
	}
}
