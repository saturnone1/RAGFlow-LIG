package types

import (
	"context"
	"errors"
	"fmt"
)

// ErrDatasetIndexChanged prevents a request from mixing two model/index pairs.
var ErrDatasetIndexChanged = errors.New("dataset embedding index changed; retry the operation")

// DatasetIndexSnapshot binds one SQL knowledgebase row's model and index generation.
// Generation zero names the existing dataset table; nonzero generations are
// separate stores and do not replace tables still read by in-flight requests.
type DatasetIndexSnapshot struct {
	DatasetID         string
	TenantID          string
	Generation        uint64
	EmbeddingID       string
	TenantEmbeddingID string
}

type datasetIndexKey struct{}

// WithDatasetIndexSnapshots copies bindings instead of sharing a mutable cache
// between requests, users or concurrently executing agent branches.
func WithDatasetIndexSnapshots(ctx context.Context, snapshots ...DatasetIndexSnapshot) (context.Context, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	prior, _ := ctx.Value(datasetIndexKey{}).(map[string]DatasetIndexSnapshot)
	bindings := make(map[string]DatasetIndexSnapshot, len(prior)+len(snapshots))
	for id, snapshot := range prior {
		bindings[id] = snapshot
	}
	for _, snapshot := range snapshots {
		if snapshot.DatasetID == "" || snapshot.TenantID == "" {
			return nil, errors.New("dataset index binding requires a dataset and tenant")
		}
		if existing, ok := bindings[snapshot.DatasetID]; ok && existing != snapshot {
			return nil, ErrDatasetIndexChanged
		}
		bindings[snapshot.DatasetID] = snapshot
	}
	return context.WithValue(ctx, datasetIndexKey{}, bindings), nil
}

// DatasetIndexFromContext returns the request's immutable dataset binding.
func DatasetIndexFromContext(ctx context.Context, datasetID string) (DatasetIndexSnapshot, bool) {
	if ctx == nil {
		return DatasetIndexSnapshot{}, false
	}
	bindings, _ := ctx.Value(datasetIndexKey{}).(map[string]DatasetIndexSnapshot)
	snapshot, ok := bindings[datasetID]
	return snapshot, ok
}

// ChunkTableName keeps logical dataset IDs stable across physical index builds.
func (snapshot DatasetIndexSnapshot) ChunkTableName() string {
	base := "ragflow_" + snapshot.TenantID
	if snapshot.Generation != 0 {
		base = fmt.Sprintf("%s_g%x", base, snapshot.Generation)
	}
	return base + "_" + snapshot.DatasetID
}
