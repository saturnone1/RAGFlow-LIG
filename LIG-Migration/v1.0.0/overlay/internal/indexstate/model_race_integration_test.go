//go:build integration

package indexstate_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	"ragflow/internal/entity"
	"ragflow/internal/indexstate"

	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func TestMySQLModelMutationAndIndexTransitionDoNotDeadlock(t *testing.T) {
	dsn := os.Getenv("LIG_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("requires isolated MySQL")
	}
	cfg, err := mysqldriver.ParseDSN(dsn)
	if err != nil || !strings.HasPrefix(cfg.DBName, "lig_test_index_") {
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
	for iteration := 0; iteration < 16; iteration++ {
		cutover := iteration%2 == 1
		valid := "1"
		source := entity.TenantModel{ID: common.GenerateUUID(), ProviderID: common.GenerateUUID(), InstanceID: common.GenerateUUID(), ModelName: "source", ModelType: int(entity.ModelTypeEmbedding), Status: "active", Extra: "{}"}
		target := source
		target.ID = common.GenerateUUID()
		target.ModelName = "target"
		kb := entity.Knowledgebase{ID: common.GenerateUUID(), TenantID: common.GenerateUUID(), CreatedBy: common.GenerateUUID(), EmbdID: source.ID, TenantEmbdID: &source.ID, Status: &valid}
		for _, row := range []any{&source, &target, &kb} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		deleteID := source.ID
		var job *entity.EmbeddingMigration
		worker := common.GenerateUUID()
		if cutover {
			err := db.Transaction(func(tx *gorm.DB) error {
				var locked entity.Knowledgebase
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&locked, "id = ?", kb.ID).Error; err != nil {
					return err
				}
				var err error
				job, err = indexstate.New(db).EnqueueLocked(t.Context(), tx, &locked, kb.CreatedBy, target.ID, target.ID)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			store := indexstate.New(db)
			if claim, err := store.Claim(t.Context(), job.ID, worker); err != nil || claim == nil {
				t.Fatalf("claim: %v", err)
			}
			if err := store.SetPlan(t.Context(), job.ID, worker, 0, 12); err != nil {
				t.Fatal(err)
			}
			if err := store.Verify(t.Context(), job.ID, worker, 0, strings.Repeat("a", 64)); err != nil {
				t.Fatal(err)
			}
			deleteID = target.ID
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		modelHeld, kbHeld := make(chan struct{}), make(chan struct{})
		deleted, queued := make(chan error, 1), make(chan error, 1)
		go func() {
			deleted <- db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				var model entity.TenantModel
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&model, "id = ?", deleteID).Error; err != nil {
					return err
				}
				close(modelHeld)
				select {
				case <-kbHeld:
				case <-ctx.Done():
					return ctx.Err()
				}
				_, err := dao.NewTenantModelDAO().DeleteByIDs(ctx, tx, []string{deleteID})
				return err
			})
		}()
		go func() {
			queued <- db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				var locked entity.Knowledgebase
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&locked, "id = ?", kb.ID).Error; err != nil {
					return err
				}
				close(kbHeld)
				select {
				case <-modelHeld:
				case <-ctx.Done():
					return ctx.Err()
				}
				if cutover {
					return indexstate.New(tx).Activate(ctx, job.ID, worker)
				}
				_, err := indexstate.New(db).EnqueueLocked(ctx, tx, &locked, kb.CreatedBy, target.ID, target.ID)
				return err
			})
		}()
		deleteErr, queueErr := <-deleted, <-queued
		cancel()
		if !errors.Is(deleteErr, indexstate.ErrModelBusy) {
			t.Fatalf("iteration %d cutover=%t: model deletion should be a safe conflict, got %v", iteration, cutover, deleteErr)
		}
		if queueErr != nil {
			t.Fatalf("iteration %d cutover=%t: transition failed behind rejected model deletion: %v", iteration, cutover, queueErr)
		}
		var sourceCount int64
		if err := db.Model(&entity.TenantModel{}).Where("id = ?", source.ID).Count(&sourceCount).Error; err != nil || sourceCount != 1 {
			t.Fatal("serving source model disappeared")
		}
		if cutover {
			var active entity.Knowledgebase
			if err := db.Take(&active, "id = ?", kb.ID).Error; err != nil {
				t.Fatal(err)
			}
			if active.TenantEmbdID == nil || *active.TenantEmbdID != target.ID || active.IndexGeneration != job.TargetGeneration {
				t.Fatal("cutover did not preserve the verified model/index pair")
			}
		}
	}
}
