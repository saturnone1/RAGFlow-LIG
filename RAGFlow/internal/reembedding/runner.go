package reembedding

import (
	"context"
	"errors"
	"sync"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/embedding"
	"ragflow/internal/engine"
	"ragflow/internal/engine/types"
	"ragflow/internal/entity"
	"ragflow/internal/entity/models"
	"ragflow/internal/indexstate"
	"ragflow/internal/ingestion/component"
	"ragflow/internal/permission"
	"ragflow/internal/service"

	"go.uber.org/zap"
	"gorm.io/gorm"
)

type chunkStore interface {
	Search(context.Context, *types.SearchRequest) (*types.SearchResult, error)
	CreateChunkStore(context.Context, string, string, int, string, string) error
	InsertStoredChunks(context.Context, []map[string]any, string, string, string) ([]string, error)
}

// Runner owns durable shadow builds in the ingestion process, not the API server.
// SQL leases fence competing processes; ordinary task delivery remains available
// while model requests run. Each build streams bounded batches, not a corpus copy.
type Runner struct {
	db      *gorm.DB
	indexes *indexstate.Store
	chunks  chunkStore
	resolve func(context.Context, *entity.EmbeddingMigration) (component.Embedder, error)
}

func NewRunner(db *gorm.DB, docEngine engine.DocEngine) (*Runner, error) {
	if db == nil || docEngine == nil {
		return nil, errors.New("reembedding requires database and document engine")
	}
	if engine.Type(docEngine) != engine.EngineInfinity {
		return nil, errors.New("shadow reembedding requires Infinity")
	}
	chunks, ok := docEngine.(chunkStore)
	if !ok {
		return nil, errors.New("document engine does not support stored chunk copies")
	}
	factory := service.NewModelFactory()
	return &Runner{db: db, indexes: indexstate.New(db), chunks: chunks,
		resolve: func(ctx context.Context, job *entity.EmbeddingMigration) (component.Embedder, error) {
			ref := job.TargetTenantModelID
			if ref == "" {
				ref = job.TargetEmbeddingID
			}
			resolve := func(ctx context.Context, _, embdID string) (*models.EmbeddingModel, error) {
				return factory.NewEmbeddingModel(permission.WithIdentity(ctx, job.OwnerID, job.TenantID), embdID)
			}
			model, err := resolve(ctx, job.TenantID, ref)
			if err != nil {
				return nil, err
			}
			return embedding.NewGroupEncoder(model, job.TenantID, ref, db, resolve), nil
		}}, nil
}

func (r *Runner) Run(ctx context.Context) {
	var group sync.WaitGroup
	defer group.Wait()
	active := make(map[string]bool)
	var mutex sync.Mutex
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		jobs, err := r.indexes.Pending(ctx)
		if err != nil && ctx.Err() == nil {
			common.Warn("Cannot read pending embedding migrations")
		}
		for _, pending := range jobs {
			mutex.Lock()
			alreadyRunning := active[pending.ID]
			if !alreadyRunning {
				active[pending.ID] = true
			}
			mutex.Unlock()
			if alreadyRunning {
				continue
			}
			group.Go(func() {
				defer func() { mutex.Lock(); delete(active, pending.ID); mutex.Unlock() }()
				job, err := r.indexes.Claim(ctx, pending.ID, common.GenerateUUID())
				if err != nil || job == nil {
					return
				}
				r.run(ctx, job)
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *Runner) run(ctx context.Context, job *entity.EmbeddingMigration) {
	buildCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	renewed := make(chan struct{})
	go func() {
		defer close(renewed)
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-buildCtx.Done():
				return
			case <-ticker.C:
				if err := r.indexes.Renew(buildCtx, job.ID, job.WorkerID); err != nil {
					cancel()
					return
				}
			}
		}
	}()
	category, err := r.build(buildCtx, job)
	cancel()
	<-renewed
	if err == nil {
		return
	}
	// Shutdown or a revoked lease is resumed/replaced by the durable owner;
	// neither may release another worker's write barrier or alter serving data.
	if ctx.Err() != nil || errors.Is(err, indexstate.ErrLeaseLost) || errors.Is(err, context.Canceled) {
		return
	}
	if failErr := r.indexes.Fail(ctx, job.ID, job.WorkerID, category); failErr != nil {
		common.Warn("Embedding migration lease ended before failure was recorded", zap.String("migration_id", job.ID))
		return
	}
	// Provider errors can contain credentials or request bodies. Persist/log
	// only the stage category; connection diagnostics live in model validation.
	common.Warn("Embedding migration failed; serving index retained", zap.String("migration_id", job.ID), zap.String("stage", category))
}
