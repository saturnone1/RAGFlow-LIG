//go:build integration

package indexstate

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
	"ragflow/internal/entity"

	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestMySQLWriteAdmissionAndAtomicCutover(t *testing.T) {
	dsn := os.Getenv("LIG_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("requires isolated MySQL")
	}
	cfg, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid isolated DSN")
	}
	if !strings.HasPrefix(cfg.DBName, "lig_test_index_") {
		t.Fatal("refusing non-fixture database")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	for _, model := range []any{&entity.Knowledgebase{}, &entity.IngestionTask{}, &entity.EmbeddingMigration{}, &entity.DatasetMutation{}, &entity.TenantModel{}, &entity.TenantModelProvider{}, &entity.TenantModelInstance{}} {
		if !db.Migrator().HasTable(model) {
			if err := db.AutoMigrate(model); err != nil {
				t.Fatal(err)
			}
		}
	}
	valid, sourceModel := "1", common.GenerateUUID()
	kb := &entity.Knowledgebase{ID: common.GenerateUUID(), TenantID: common.GenerateUUID(),
		EmbdID: "fixture-source", TenantEmbdID: &sourceModel, Status: &valid}
	if err := db.Create(kb).Error; err != nil {
		t.Fatal(err)
	}
	s := New(db)
	if err := s.CheckSchema(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Real MySQL reports zero changed rows for the no-op row-lock UPDATE.
	unchanged := db.Model(kb).UpdateColumn("index_generation", gorm.Expr("index_generation"))
	if unchanged.Error != nil || unchanged.RowsAffected != 0 {
		t.Fatalf("changed-row fixture: %d, %v", unchanged.RowsAffected, unchanged.Error)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	finishWrite := func() { releaseOnce.Do(func() { close(release) }) }
	defer finishWrite()
	writeResult := make(chan error, 1)
	go func() {
		writeResult <- s.WithWrite(t.Context(), kb.ID, func(context.Context) error {
			close(entered)
			select {
			case <-release:
				return nil
			case <-t.Context().Done():
				return t.Context().Err()
			}
		})
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("writer did not enter")
	}
	type queued struct {
		job *entity.EmbeddingMigration
		err error
	}
	queuedResult := make(chan queued, 1)
	targetModel := common.GenerateUUID()
	if err := db.Create(&entity.TenantModel{ID: targetModel, ModelName: "fixture-target", ModelType: int(entity.ModelTypeEmbedding), Extra: "{}"}).Error; err != nil {
		t.Fatal(err)
	}
	go func() {
		var job *entity.EmbeddingMigration
		err := db.Transaction(func(tx *gorm.DB) error {
			locked, err := lockDataset(t.Context(), tx, kb.ID)
			if err != nil {
				return err
			}
			job, err = s.EnqueueLocked(t.Context(), tx, locked, "fixture-owner", "fixture-target", targetModel)
			return err
		})
		queuedResult <- queued{job, err}
	}()
	// Search resolves committed serving state without waiting for a writer lock.
	readCtx, cancelRead := context.WithTimeout(t.Context(), 2*time.Second)
	bound, err := s.ReadContext(readCtx, "ragflow_"+kb.TenantID, kb.ID)
	cancelRead()
	if err != nil {
		t.Fatalf("search blocked behind writer: %v", err)
	}
	if got, ok := types.DatasetIndexFromContext(bound, kb.ID); !ok || got != snapshot(kb) {
		t.Fatal("search lost serving state")
	}
	select {
	case <-queuedResult:
		t.Fatal("migration crossed an in-flight source writer")
	default:
	}
	finishWrite()
	if err := <-writeResult; err != nil {
		t.Fatal(err)
	}
	var result queued
	select {
	case result = <-queuedResult:
	case <-time.After(10 * time.Second):
		t.Fatal("enqueue did not resume")
	}
	if result.err != nil {
		t.Fatal(result.err)
	}
	job := result.job
	var target entity.TenantModel
	if err := db.Take(&target, "id = ?", targetModel).Error; err != nil {
		t.Fatal(err)
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := lockModels(t.Context(), tx, sourceModel, targetModel); err != nil {
			return err
		}
		return GuardModelChange(t.Context(), tx, []entity.TenantModel{target}, false)
	})
	if !errors.Is(err, ErrModelBusy) {
		t.Fatalf("active target configuration was not protected: %v", err)
	}
	if err := s.WithWrite(t.Context(), kb.ID, func(context.Context) error { t.Error("late source writer entered"); return nil }); !errors.Is(err, ErrPaused) {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	owners := make(chan string, 8)
	for range 8 {
		group.Go(func() {
			worker := common.GenerateUUID()
			claim, err := s.Claim(t.Context(), job.ID, worker)
			if err != nil {
				t.Error(err)
			}
			if claim != nil {
				owners <- worker
			}
		})
	}
	group.Wait()
	close(owners)
	var workers []string
	for worker := range owners {
		workers = append(workers, worker)
	}
	if len(workers) != 1 {
		t.Fatalf("concurrent claims = %d", len(workers))
	}
	worker := workers[0]
	if err := s.SetPlan(t.Context(), job.ID, worker, 0, 4096); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(t.Context(), job.ID, worker, 0, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	// Start a repeatable-read snapshot before activation. Model deletion must use
	// current locking reads rather than this stale serving-model snapshot.
	stale := db.Begin()
	if stale.Error != nil {
		t.Fatal(stale.Error)
	}
	defer stale.Rollback()
	var before entity.Knowledgebase
	if err := stale.Take(&before, "id = ?", kb.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.Activate(t.Context(), job.ID, worker); err != nil {
		t.Fatal(err)
	}
	if err := lockModels(t.Context(), stale, sourceModel, targetModel); err != nil {
		t.Fatal(err)
	}
	if err := GuardModelChange(t.Context(), stale, []entity.TenantModel{target}, true); !errors.Is(err, ErrModelBusy) {
		t.Fatalf("stale snapshot allowed deletion of newly serving model: %v", err)
	}
	if err := stale.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	var active entity.Knowledgebase
	if err := db.Take(&active, "id = ?", kb.ID).Error; err != nil {
		t.Fatal(err)
	}
	if snapshot(&active) != Target(job) {
		t.Fatal("model and generation did not switch together")
	}
	if err := s.WithWrite(context.WithoutCancel(bound), kb.ID, func(context.Context) error { t.Error("late old-model vector entered"); return nil }); !errors.Is(err, types.ErrDatasetIndexChanged) {
		t.Fatal(err)
	}
}
