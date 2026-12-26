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

package task

import (
	"context"
	"fmt"
	"gorm.io/gorm"
	"ragflow/internal/dao"
	"ragflow/internal/embedding"
	"ragflow/internal/engine/types"
	"ragflow/internal/entity/models"
	componentpkg "ragflow/internal/ingestion/component"
	"ragflow/internal/permission"
	"ragflow/internal/service"
	"strings"
)

// newEmbedderResolver builds the production embedder resolver used by the
// Tokenizer component. It always resolves the embedder from the dataset's
// configured embd_id (looked up by kbID) and returns that embd_id alongside the
// embedder, so the Tokenizer can key its per-chunk cache on the dataset-bound
// model. If the dataset has no embd_id configured, it returns a nil embedder and
// an empty embd_id (no embedding). Kept as a constructor over injectable deps so
// the resolution logic stays unit-testable without a live model provider / DB.
func newEmbedderResolver(
	getKBEmbdID func(ctx context.Context, kbID string) (string, error),
	getEmbeddingModel func(ctx context.Context, tenantID, embdID string) (*models.EmbeddingModel, error),
) componentpkg.EmbedderResolver {
	// The resolver derives the embedding model exclusively from the
	// knowledgebase's configured embd_id — never from any DSL-supplied
	// identifier. It returns embdID alongside the embedder so the tokenizer can
	// key its per-chunk cache on the dataset-bound model: when a KB's embedding
	// model changes, embdID changes, the cache key changes, and no stale vector
	// is ever served.
	return func(ctx context.Context, tenantID, kbID string) (componentpkg.Embedder, string, error) {
		var embdID string
		var err error
		if bound, ok := types.DatasetIndexFromContext(ctx, kbID); ok {
			if bound.TenantID != tenantID {
				return nil, "", fmt.Errorf("embedder: dataset index tenant mismatch")
			}
			embdID = bound.TenantEmbeddingID
			if embdID == "" {
				embdID = bound.EmbeddingID
			}
		} else {
			embdID, err = getKBEmbdID(ctx, kbID)
		}
		if err != nil {
			return nil, "", fmt.Errorf("embedder: resolve kb embd_id for kb_id=%s: %w", kbID, err)
		}
		embdID = strings.TrimSpace(embdID)
		if embdID == "" {
			return nil, "", nil
		}
		model, err := getEmbeddingModel(ctx, tenantID, embdID)
		if err != nil {
			return nil, "", err
		}
		if model == nil {
			return nil, "", fmt.Errorf("embedder: resolved embedding model is nil for embd_id=%s", embdID)
		}
		return embedding.NewGroupEncoder(model, tenantID, embdID, embedderResolverDB, getEmbeddingModel), embdID, nil
	}
}

// embedderResolverDB is the relational handle the production embedder resolver
// uses to read a knowledgebase's configured embedding model id. It is bound once
// at the server assembly point via InitEmbedderResolver; a nil value makes the
// resolver return an error at call time instead of silently reading zero rows.
// It replaces the previous process-wide dao.DB lookup so the task package (the
// composition root for ingestion runs) no longer reaches the global directly
// (arch_test.go guards that rule).
var embedderResolverDB *gorm.DB

// InitEmbedderResolver binds the relational handle used by the production
// embedder resolver. The task package is the composition root for ingestion
// runs; the server assembly point passes the process-wide db here rather than
// letting the resolver read dao.DB. Call it once during server startup, before
// any ingestion run.
func InitEmbedderResolver(db *gorm.DB) {
	embedderResolverDB = db
}

// init wires the production embedder resolver into the component package. The
// component package must not import internal/service (dependency direction),
// so the concrete resolver is injected here - the task package is the
// composition root for ingestion runs.
func init() {
	modelFactory := service.NewModelFactory()
	componentpkg.DefaultEmbedderResolver = newEmbedderResolver(
		func(ctx context.Context, kbID string) (string, error) {
			if embedderResolverDB == nil {
				return "", fmt.Errorf("embedder: resolver not initialized; call task.InitEmbedderResolver(dao.DB) at server startup")
			}
			kb, err := dao.NewKnowledgebaseDAO().GetByID(ctx, embedderResolverDB, kbID)
			if err != nil {
				return "", err
			}
			if kb == nil {
				return "", nil
			}
			return kb.EmbdID, nil
		},
		func(ctx context.Context, tenantID, embdID string) (*models.EmbeddingModel, error) {
			embeddingModel, err := modelFactory.NewEmbeddingModel(permission.WithTenantID(ctx, tenantID), embdID)
			if err != nil {
				return nil, err
			}
			return embeddingModel, nil
		},
	)
}
