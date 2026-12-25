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
	"testing"

	"ragflow/internal/entity/models"
	componentpkg "ragflow/internal/ingestion/component"
)

func makeEmbeddingModelForResolver() *models.EmbeddingModel {
	return models.NewEmbeddingModel(nil, strPtr("embed"), &models.APIConfig{}, 128)
}

func TestEmbedderResolver_UsesKBEmbdID(t *testing.T) {
	var gotTenantID, gotEmbdID string
	resolver := newEmbedderResolver(
		func(ctx context.Context, kbID string) (string, error) {
			return "kb-embd-1", nil
		},
		func(ctx context.Context, tenantID, embdID string) (*models.EmbeddingModel, error) {
			gotTenantID, gotEmbdID = tenantID, embdID
			return makeEmbeddingModelForResolver(), nil
		},
	)
	ctx := t.Context()
	emb, embdID, err := resolver(ctx, "tenant-1", "kb-1")
	if err != nil {
		t.Fatalf("resolver: %v", err)
	}
	if emb == nil {
		t.Fatal("expected embedder")
	}
	if gotTenantID != "tenant-1" || gotEmbdID != "kb-embd-1" {
		t.Fatalf("resolver args = (%q, %q), want (tenant-1, kb-embd-1)", gotTenantID, gotEmbdID)
	}
	if embdID != "kb-embd-1" {
		t.Fatalf("resolver embdID = %q, want kb-embd-1", embdID)
	}
}

func TestEmbedderResolver_EmptyKBEmbdIDReturnsNil(t *testing.T) {
	resolver := newEmbedderResolver(
		func(ctx context.Context, kbID string) (string, error) {
			return "", nil
		},
		func(context.Context, string, string) (*models.EmbeddingModel, error) {
			t.Fatal("model resolver should not be called when kb embd_id is empty")
			return nil, nil
		},
	)
	ctx := t.Context()
	emb, embdID, err := resolver(ctx, "tenant-1", "kb-1")
	if err != nil {
		t.Fatalf("resolver: %v", err)
	}
	if emb != nil {
		t.Fatal("expected nil embedder when kb has no embd_id")
	}
	if embdID != "" {
		t.Fatalf("expected empty embdID when kb has no embd_id, got %q", embdID)
	}
}

// TestEmbedderResolverFailsFastWhenUninitialized guards the nil-db guard in the
// production resolver closure: if the server assembly point forgets to call
// InitEmbedderResolver, the resolver must fail loud instead of dereferencing a
// nil *gorm.DB at run time.
func TestEmbedderResolverFailsFastWhenUninitialized(t *testing.T) {
	saved := embedderResolverDB
	defer func() { embedderResolverDB = saved }()
	embedderResolverDB = nil
	if componentpkg.DefaultEmbedderResolver == nil {
		t.Fatal("DefaultEmbedderResolver was not wired by init()")
	}
	_, _, err := componentpkg.DefaultEmbedderResolver(t.Context(), "tenant-1", "kb-1")
	if err == nil {
		t.Fatal("expected fail-fast error when the resolver db is uninitialized, got nil")
	}
}
