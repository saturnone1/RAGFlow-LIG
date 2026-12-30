//
//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//  You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.
//

package models

import (
	"os"
	"slices"
	"testing"
)

// cardPrefix is the exact text the model card puts before a retrieval query.
const cardPrefix = "Instruct: Given a web search query, retrieve relevant passages that answer the query\nQuery:"

// unsetQueryInstruction removes the override for one test; t.Setenv restores
// the caller's value afterwards.
func unsetQueryInstruction(t *testing.T) {
	t.Helper()
	t.Setenv(envQwenQueryInstruction, "")
	if err := os.Unsetenv(envQwenQueryInstruction); err != nil {
		t.Fatal(err)
	}
}

func TestQueryTextsAddsTheQwen3EmbeddingInstruction(t *testing.T) {
	unsetQueryInstruction(t)
	texts := []string{"what does ragflow do", "who maintains it"}
	instructed := []string{cardPrefix + texts[0], cardPrefix + texts[1]}
	cases := []struct {
		model string
		want  []string
	}{
		{"Qwen/Qwen3-Embedding-0.6B", instructed},
		{"qwen/qwen3-embedding-8b", instructed},
		{"Qwen/Qwen3-Embedding-8B-batch", instructed},
		{"qwen3-embedding:0.6b", instructed},
		{"Qwen/Qwen3-VL-Embedding-8B", texts},
		{"BAAI/bge-m3", texts},
	}
	for _, tc := range cases {
		model := tc.model
		if got := queryTexts(&model, texts); !slices.Equal(got, tc.want) {
			t.Errorf("queryTexts(%q) = %q, want %q", tc.model, got, tc.want)
		}
	}
	if got := queryTexts(nil, texts); !slices.Equal(got, texts) {
		t.Errorf("queryTexts(nil) = %q, want the texts unchanged", got)
	}
	if texts[0] != "what does ragflow do" || texts[1] != "who maintains it" {
		t.Errorf("caller's texts changed to %q", texts)
	}
}

// TestEmbedSendsTheQwen3EmbeddingInstructionOnlyWithQueries drives Embed with a
// model name the catalog does not list (an Ollama tag), so the calibrated counter
// is used and no tokenizer asset is needed.
func TestEmbedSendsTheQwen3EmbeddingInstructionOnlyWithQueries(t *testing.T) {
	unsetQueryInstruction(t)
	const text = "what does ragflow do"
	for _, tc := range []struct {
		name  string
		query bool
		want  string
	}{
		{"query", true, cardPrefix + text},
		{"document", false, text},
	} {
		t.Run(tc.name, func(t *testing.T) {
			driver := &recordingEmbedDriver{}
			model := newEmbedModel(t, driver, "", 8192)
			modelName := "qwen3-embedding:0.6b"
			model.ModelName = &modelName

			if _, err := model.Embed(t.Context(), EmbedRequest{Texts: []string{text}, Query: tc.query}, nil, nil); err != nil {
				t.Fatalf("Embed: %v", err)
			}
			if len(driver.attempts) != 1 || !slices.Equal(driver.attempts[0], []string{tc.want}) {
				t.Errorf("driver attempts = %q, want one request with %q", driver.attempts, tc.want)
			}
		})
	}
}

func TestQueryTextsHonorsTheConfiguredInstruction(t *testing.T) {
	model := "/home/work/AILAB/EmbeddingModels/Qwen3-Embedding-8B"
	for _, tc := range []struct{ name, value, want string }{
		{"empty turns the prefix off", "", "query"},
		{"blank turns the prefix off", "  ", "query"},
		{"custom task", "Find the matching regulation", "Instruct: Find the matching regulation\nQuery:query"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(envQwenQueryInstruction, tc.value)
			if got := queryTexts(&model, []string{"query"}); !slices.Equal(got, []string{tc.want}) {
				t.Errorf("queryTexts = %q, want %q", got, tc.want)
			}
		})
	}
}
