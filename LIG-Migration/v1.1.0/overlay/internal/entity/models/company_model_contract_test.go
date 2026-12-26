package models

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ragflow/internal/common"
)

func TestCompanyEmbeddingHTTPContract(t *testing.T) {
	withSSRFBypass(t)
	for _, provider := range []string{"VLLM", "OpenAI-API-Compatible", "OpenAI"} {
		t.Run(provider, func(t *testing.T) {
			const modelID = "/home/work/AILAB/EmbeddingModels/Qwen3-Embedding-8B"
			key := "fixture-embedding-key"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/v1/embeddings" || r.Header.Get("Authorization") != "Bearer "+key {
					t.Error("wrong embedding endpoint, method, or authentication")
					w.WriteHeader(400)
					return
				}
				var payload struct {
					Model      string   `json:"model"`
					Input      []string `json:"input"`
					Dimensions int      `json:"dimensions"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
					return
				}
				if payload.Model != modelID || payload.Dimensions != 4096 || len(payload.Input) != 2 || payload.Input[0] != "한국어 문서" {
					t.Error("embedding payload lost absolute model ID, dimensions, or input")
				}
				first, second := make([]float64, 4096), make([]float64, 4096)
				first[0], second[0] = 1, 2
				_ = json.NewEncoder(w).Encode(map[string]any{"data": []EmbeddingData{{Index: 1, Embedding: second}, {Index: 0, Embedding: first}}, "usage": map[string]int{"prompt_tokens": 7, "total_tokens": 7}})
			}))
			defer server.Close()
			base := server.URL + "/v1"
			suffix := URLSuffix{Embedding: "embeddings"}
			var driver ModelDriver
			switch provider {
			case "VLLM":
				driver = NewVllmModel(map[string]string{"default": base}, suffix)
			case "OpenAI-API-Compatible":
				driver = NewOpenAIAPICompatibleModel(map[string]string{"default": base}, suffix)
			case "OpenAI":
				driver = NewOpenAIModel(map[string]string{"default": base}, suffix)
			}
			name := modelID
			usage := &common.ModelUsage{}
			vectors, err := driver.Embed(t.Context(), &name, EmbedRequest{Texts: []string{"한국어 문서", "다른 문서"}}, &APIConfig{ApiKey: &key, BaseURL: &base}, &EmbeddingConfig{Dimension: 4096}, usage)
			if err != nil {
				t.Fatal(err)
			}
			if len(vectors) != 2 || vectors[0].Index != 0 || vectors[0].Embedding[0] != 1 || vectors[1].Index != 1 || vectors[1].Embedding[0] != 2 {
				t.Fatal("vectors not bound to input order")
			}
			if usage.TotalTokens != 7 {
				t.Fatalf("usage lost: %d", usage.TotalTokens)
			}
		})
	}
}

func TestCompanyChatAndRerankUseIndependentEndpoints(t *testing.T) {
	withSSRFBypass(t)
	chatKey, rerankKey := "fixture-chat-key", "fixture-rerank-key"
	chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/llm/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+chatKey {
			t.Error("chat request used another model's route or credentials")
			w.WriteHeader(404)
			return
		}
		var payload struct {
			Model    string    `json:"model"`
			Messages []Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		if payload.Model != "qwen-2.5" || len(payload.Messages) != 1 || payload.Messages[0].Content != "사내 지식" {
			t.Error("chat model or input lost")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "테스트 응답"}, "finish_reason": "stop"}}, "usage": map[string]int{"prompt_tokens": 3, "completion_tokens": 2, "total_tokens": 5}})
	}))
	defer chatServer.Close()
	rerankServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/rank/v1/rerank" || r.Header.Get("Authorization") != "Bearer "+rerankKey {
			t.Error("rerank request used another model's route or credentials")
			w.WriteHeader(404)
			return
		}
		var payload struct {
			Model     string   `json:"model"`
			Query     string   `json:"query"`
			Documents []string `json:"documents"`
			TopN      int      `json:"top_n"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		if payload.Model != "/models/company-reranker" || payload.Query != "검색" || len(payload.Documents) != 2 || payload.TopN != 1 {
			t.Error("rerank request contract changed")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{map[string]any{"index": 1, "relevance_score": 0.92}}, "usage": map[string]int{"prompt_tokens": 6, "total_tokens": 6}})
	}))
	defer rerankServer.Close()
	chatBase, rerankBase := chatServer.URL+"/llm/v1", rerankServer.URL+"/rank/v1"
	chat := NewOpenAIAPICompatibleModel(map[string]string{"default": chatBase}, URLSuffix{Chat: "chat/completions"})
	answer, err := chat.ChatWithMessages(t.Context(), "qwen-2.5", []Message{{Role: "user", Content: "사내 지식"}}, &APIConfig{ApiKey: &chatKey, BaseURL: &chatBase}, &ChatConfig{}, &common.ModelUsage{})
	if err != nil {
		t.Fatal(err)
	}
	if answer.Answer == nil || *answer.Answer != "테스트 응답" {
		t.Fatal("chat response lost")
	}
	name := "/models/company-reranker"
	rerank := NewOpenAIAPICompatibleModel(map[string]string{"default": rerankBase}, URLSuffix{Rerank: "rerank"})
	ranking, err := rerank.Rerank(t.Context(), &name, RerankRequest{Query: "검색", Documents: []string{"문서 하나", "문서 둘"}}, &APIConfig{ApiKey: &rerankKey, BaseURL: &rerankBase}, &RerankConfig{TopN: 1}, &common.ModelUsage{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ranking.Data) != 1 || ranking.Data[0].Index != 1 || ranking.Data[0].RelevanceScore != 0.92 {
		t.Fatal("rerank response lost")
	}
}

func TestCompanyEmbeddingRejectsHTTPDimensionMismatch(t *testing.T) {
	withSSRFBypass(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []EmbeddingData{{Index: 0, Embedding: []float64{1, 2, 3}}}})
	}))
	defer server.Close()
	base := server.URL + "/v1"
	name := "/home/work/AILAB/EmbeddingModels/Qwen3-Embedding-8B"
	driver := NewOpenAIAPICompatibleModel(map[string]string{"default": base}, URLSuffix{Embedding: "embeddings"})
	if _, err := driver.Embed(t.Context(), &name, EmbedRequest{Texts: []string{"문서"}}, &APIConfig{BaseURL: &base}, &EmbeddingConfig{Dimension: 4096}, nil); err == nil {
		t.Fatal("wrong-dimensional server output accepted")
	}
}

func TestCompanyChatStreamKeepsConfiguredOpenAIEndpoint(t *testing.T) {
	withSSRFBypass(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Error("model name replaced configured chat endpoint")
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"응답\"},\"finish_reason\":null}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	base := server.URL + "/v1"
	for _, name := range []string{"qwen-2.5", "glm-4"} {
		t.Run(name, func(t *testing.T) {
			driver := NewOpenAIAPICompatibleModel(map[string]string{"default": base}, URLSuffix{Chat: "chat/completions"})
			var response strings.Builder
			err := driver.ChatStreamlyWithSender(t.Context(), name, []Message{{Role: "user", Content: "질문"}}, &APIConfig{BaseURL: &base}, &ChatConfig{}, &common.ModelUsage{}, func(chunk, reasoning *string) error {
				if chunk != nil && *chunk != "[DONE]" {
					response.WriteString(*chunk)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if response.String() != "응답" {
				t.Fatalf("stream lost: %q", response.String())
			}
		})
	}
}
