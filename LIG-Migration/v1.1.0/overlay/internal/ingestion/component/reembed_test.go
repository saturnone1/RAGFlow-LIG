package component

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type rebuildEncoder struct{ fail bool }

func (e rebuildEncoder) BatchSize() int                 { return 4 }
func (e rebuildEncoder) MaxTokens() int                 { return 1000 }
func (e rebuildEncoder) Trim(text string) (string, int) { return text, len(text) }
func (e rebuildEncoder) Encode(_ context.Context, texts []string) ([]EmbeddingResult, error) {
	if e.fail {
		return nil, errors.New("fixture model unavailable")
	}
	result := make([]EmbeddingResult, len(texts))
	for i, text := range texts {
		result[i] = EmbeddingResult{Vector: []float64{float64(len(text)), 2, 3}, TokenCount: len(text)}
	}
	return result, nil
}

func TestReembedStoredChunksPreservesEverythingExceptVectors(t *testing.T) {
	rows := []map[string]any{{"id": "stable-id", "content_with_weight": "공개 시험 문장",
		"q_2_vec": []float64{1, 2}, "title_tks": []any{"not", "a scalar"},
		"available_int": 0, "chunk_order_int": 97, "position_int": [][]int{{2, 3, 4, 5, 6}},
		"knowledge_graph_kwd": "entity", "parent_id": "parent", "extra": `{"embedding_input":{"title":"old.pdf","fields":["text"],"title_weight":0.1}}`, "custom": map[string]any{"keep": true}}}
	original := make(map[string]any, len(rows[0]))
	for key, value := range rows[0] {
		original[key] = value
	}
	resolver := func(_ context.Context, tenant, dataset string) (Embedder, string, error) {
		if tenant != "tenant" || dataset != "dataset" {
			t.Fatal("incorrect scope")
		}
		return rebuildEncoder{}, "target-model-row", nil
	}
	out, tokens, err := ReembedStoredChunks(t.Context(), rows, "tenant", "dataset", "fixture.pdf", map[string]any{"fields": "text"}, resolver)
	if err != nil {
		t.Fatal(err)
	}
	if tokens == 0 || len(out) != 1 {
		t.Fatal("missing result")
	}
	if !reflect.DeepEqual(original, rows[0]) {
		t.Fatal("serving row was mutated")
	}
	for key, value := range original {
		if key == "q_2_vec" {
			continue
		}
		if !reflect.DeepEqual(out[0][key], value) {
			t.Fatalf("changed %s", key)
		}
	}
	if _, exists := out[0]["q_2_vec"]; exists {
		t.Fatal("old dimensional vector survived")
	}
	if vector, ok := out[0]["q_3_vec"].([]float64); !ok || len(vector) != 3 {
		t.Fatal("new vector missing")
	}
	resolver = func(context.Context, string, string) (Embedder, string, error) {
		return rebuildEncoder{fail: true}, "target", nil
	}
	if out, _, err := ReembedStoredChunks(t.Context(), rows, "tenant", "dataset", "fixture.pdf", nil, resolver); err == nil || out != nil {
		t.Fatal("partial candidate returned on model failure")
	}
	if !reflect.DeepEqual(original, rows[0]) {
		t.Fatal("failed model modified source")
	}
}
