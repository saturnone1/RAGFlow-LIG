package reembedding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
	"ragflow/internal/entity"
	"ragflow/internal/indexstate"
	"ragflow/internal/ingestion/component"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type memoryChunks struct {
	mu      sync.Mutex
	indexes *indexstate.Store
	rows    map[uint64]map[string]map[string]any
	fail    bool
	corrupt bool
}

func cloneRow(row map[string]any) map[string]any {
	data, _ := json.Marshal(row)
	var result map[string]any
	json.Unmarshal(data, &result)
	return result
}
func (m *memoryChunks) Search(ctx context.Context, req *types.SearchRequest) (*types.SearchResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	bound, ok := types.DatasetIndexFromContext(ctx, req.KbIDs[0])
	if !ok {
		return nil, errors.New("unbound read")
	}
	var ids []string
	for id := range m.rows[bound.Generation] {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	result := &types.SearchResult{Total: int64(len(ids))}
	for i := req.Offset; i < min(len(ids), req.Offset+req.Limit); i++ {
		result.Chunks = append(result.Chunks, cloneRow(m.rows[bound.Generation][ids[i]]))
	}
	return result, nil
}
func (m *memoryChunks) CreateChunkStore(ctx context.Context, _ string, dataset string, _ int, _, _ string) error {
	return m.indexes.WithWrite(ctx, dataset, func(ctx context.Context) error {
		bound, _ := types.DatasetIndexFromContext(ctx, dataset)
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.rows[bound.Generation] == nil {
			m.rows[bound.Generation] = make(map[string]map[string]any)
		}
		return nil
	})
}
func (m *memoryChunks) InsertStoredChunks(ctx context.Context, rows []map[string]any, _, dataset, _ string) ([]string, error) {
	err := m.indexes.WithWrite(ctx, dataset, func(ctx context.Context) error {
		if m.fail {
			return errors.New("fixture candidate unavailable")
		}
		bound, _ := types.DatasetIndexFromContext(ctx, dataset)
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, row := range rows {
			copyRow := cloneRow(row)
			if m.corrupt {
				copyRow["position_int"] = "lost positions"
			}
			m.rows[bound.Generation][row["id"].(string)] = copyRow
		}
		return nil
	})
	return nil, err
}

type testEncoder struct {
	fail    bool
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (e *testEncoder) BatchSize() int                 { return 4 }
func (e *testEncoder) MaxTokens() int                 { return 1000 }
func (e *testEncoder) Trim(text string) (string, int) { return text, len(text) }
func (e *testEncoder) Encode(ctx context.Context, texts []string) ([]component.EmbeddingResult, error) {
	if e.fail {
		return nil, errors.New("fixture model failed")
	}
	if e.started != nil {
		e.once.Do(func() { close(e.started) })
		select {
		case <-e.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	result := make([]component.EmbeddingResult, len(texts))
	for i := range texts {
		result[i].Vector = []float64{1, 2, float64(len(texts[i]))}
	}
	return result, nil
}

func fixture(t *testing.T, count int) (*Runner, *memoryChunks, *entity.EmbeddingMigration) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, _ := db.DB()
	connection.SetMaxOpenConns(1)
	t.Cleanup(func() { connection.Close() })
	if err := db.AutoMigrate(&entity.Knowledgebase{}, &entity.IngestionTask{}, &entity.Document{}, &entity.EmbeddingMigration{}, &entity.DatasetMutation{}, &entity.TenantModel{}); err != nil {
		t.Fatal(err)
	}
	valid := "1"
	kb := &entity.Knowledgebase{ID: "dataset", TenantID: "owner", CreatedBy: "owner", EmbdID: "source", Status: &valid, ParserConfig: entity.JSONMap{}}
	if err := db.Create(kb).Error; err != nil {
		t.Fatal(err)
	}
	indexes := indexstate.New(db)
	if err := db.Create(&entity.TenantModel{ID: "target-row", ModelName: "target", ModelType: int(entity.ModelTypeEmbedding), Extra: "{}"}).Error; err != nil {
		t.Fatal(err)
	}
	var job *entity.EmbeddingMigration
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := indexes.LockDataset(t.Context(), tx, kb.ID); err != nil {
			return err
		}
		var err error
		job, err = indexes.EnqueueLocked(t.Context(), tx, kb, "owner", "target", "target-row")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	job, err = indexes.Claim(t.Context(), job.ID, common.GenerateUUID())
	if err != nil || job == nil {
		t.Fatalf("claim: %v", err)
	}
	chunks := &memoryChunks{indexes: indexes, rows: map[uint64]map[string]map[string]any{0: {}}}
	for i := range count {
		id := fmt.Sprintf("chunk%05d", i)
		chunks.rows[0][id] = map[string]any{"id": id, "kb_id": "dataset", "content_with_weight": "공개 fixture",
			"docnm_kwd": "fixture.pdf", "q_2_vec": []float64{1, 2}, "available_int": i % 2,
			"position_int": [][]int{{i + 1, 2, 3, 4, 5}}, "parent_id": "keep-parent"}
	}
	r := &Runner{db: db, indexes: indexes, chunks: chunks,
		resolve: func(context.Context, *entity.EmbeddingMigration) (component.Embedder, error) {
			return &testEncoder{}, nil
		}}
	return r, chunks, job
}

func TestBuildStreamsEveryChunkAndKeepsOldSearchUntilCutover(t *testing.T) {
	r, chunks, job := fixture(t, scanBatchSize+7)
	encoder := &testEncoder{started: make(chan struct{}), release: make(chan struct{})}
	r.resolve = func(context.Context, *entity.EmbeddingMigration) (component.Embedder, error) { return encoder, nil }
	done := make(chan struct{})
	go func() { defer close(done); r.run(t.Context(), job) }()
	select {
	case <-encoder.started:
	case <-time.After(10 * time.Second):
		t.Fatal("build did not start")
	}
	bound, err := r.indexes.ReadContext(t.Context(), "ragflow_owner", "dataset")
	if err != nil {
		t.Fatal(err)
	}
	before, err := chunks.Search(bound, &types.SearchRequest{KbIDs: []string{"dataset"}, Limit: scanBatchSize + 7})
	if err != nil || len(before.Chunks) != scanBatchSize+7 {
		t.Fatal("old search unavailable during build", err)
	}
	if _, ok := before.Chunks[0]["q_2_vec"]; !ok {
		t.Fatal("search switched to incomplete target")
	}
	close(encoder.release)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("build did not finish")
	}
	var saved entity.EmbeddingMigration
	if err := r.db.Take(&saved, "id = ?", job.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Phase != indexstate.Completed || saved.ProcessedChunks != scanBatchSize+7 {
		t.Fatalf("build incomplete: %+v", saved)
	}
	fresh, err := r.indexes.ReadContext(t.Context(), "ragflow_owner", "dataset")
	if err != nil {
		t.Fatal(err)
	}
	after, _ := chunks.Search(fresh, &types.SearchRequest{KbIDs: []string{"dataset"}, Limit: scanBatchSize + 7})
	if _, ok := after.Chunks[0]["q_3_vec"]; !ok {
		t.Fatal("new vector unavailable after switch")
	}
	if len(chunks.rows[0]) != scanBatchSize+7 {
		t.Fatal("old in-flight search index was removed")
	}
}

func TestFailedOrCorruptedCandidateNeverReplacesServingIndex(t *testing.T) {
	for _, mode := range []string{"model", "write", "metadata"} {
		t.Run(mode, func(t *testing.T) {
			r, chunks, job := fixture(t, 2)
			switch mode {
			case "model":
				r.resolve = func(context.Context, *entity.EmbeddingMigration) (component.Embedder, error) {
					return &testEncoder{fail: true}, nil
				}
			case "write":
				chunks.fail = true
			case "metadata":
				chunks.corrupt = true
			}
			r.run(t.Context(), job)
			var saved entity.EmbeddingMigration
			if err := r.db.Take(&saved, "id = ?", job.ID).Error; err != nil {
				t.Fatal(err)
			}
			if saved.Phase != indexstate.Failed {
				t.Fatalf("failed build not settled: %+v", saved)
			}
			var kb entity.Knowledgebase
			if err := r.db.Take(&kb, "id = ?", "dataset").Error; err != nil {
				t.Fatal(err)
			}
			if kb.IndexGeneration != 0 || kb.EmbdID != "source" || len(chunks.rows[0]) != 2 {
				t.Fatal("failure changed source")
			}
		})
	}
}

func TestEmptyDatasetSwitchesOnlyAfterTargetModelVerification(t *testing.T) {
	r, _, job := fixture(t, 0)
	r.run(t.Context(), job)
	var saved entity.EmbeddingMigration
	if err := r.db.Take(&saved, "id = ?", job.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Phase != indexstate.Completed || saved.VectorDimension != 3 || saved.TotalChunks != 0 {
		t.Fatalf("empty build: %+v", saved)
	}
}
