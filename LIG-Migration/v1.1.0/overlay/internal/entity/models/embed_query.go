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
	"strings"
)

// envQwenQueryInstruction overrides the task instruction for deployments whose
// model server handles the prompt itself: unset uses the model card's task,
// blank sends queries unchanged, and any other value replaces the task.
const envQwenQueryInstruction = "LIG_QWEN_QUERY_INSTRUCTION"

// defaultQwen3QueryTask is the retrieval task from the Qwen3-Embedding model
// card. https://huggingface.co/Qwen/Qwen3-Embedding-0.6B
const defaultQwen3QueryTask = "Given a web search query, retrieve relevant passages that answer the query"

// qwen3QueryPrefix returns the text put before a query, in the model card's
// format: "Instruct: {task}\nQuery:" followed directly by the query.
func qwen3QueryPrefix() string {
	task, configured := os.LookupEnv(envQwenQueryInstruction)
	if !configured {
		task = defaultQwen3QueryTask
	}
	task = strings.TrimSpace(task)
	if task == "" {
		return ""
	}
	return "Instruct: " + task + "\nQuery:"
}

// queryTexts returns the texts that embed search queries for modelName.
// Qwen3-Embedding expects every query to start with a task instruction, and its
// model card reports a 1% to 5% retrieval drop without one. The built-in TEI
// service runs without a default prompt and the providers that list the model
// take only the text, so the instruction has to come from the caller. Documents
// carry no instruction. Other models get the texts unchanged, including
// Qwen3-VL-Embedding, which frames its inputs differently. The caller's slice
// is never modified.
func queryTexts(modelName *string, texts []string) []string {
	if modelName == nil || !strings.Contains(strings.ToLower(*modelName), "qwen3-embedding") {
		return texts
	}
	prefix := qwen3QueryPrefix()
	if prefix == "" {
		return texts
	}
	out := make([]string, len(texts))
	for i, text := range texts {
		out[i] = prefix + text
	}
	return out
}
