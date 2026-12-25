package types

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestDatasetIndexSnapshotsAreRequestScoped(t *testing.T) {
	first := DatasetIndexSnapshot{DatasetID: "dataset", TenantID: "owner", EmbeddingID: "old-model"}
	ctx, err := WithDatasetIndexSnapshots(context.Background(), first)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := DatasetIndexFromContext(context.Background(), first.DatasetID); ok {
		t.Fatal("binding leaked outside its request")
	}
	updated := first
	updated.Generation, updated.EmbeddingID = 7, "new-model"
	newRequest, err := WithDatasetIndexSnapshots(context.Background(), updated)
	if err != nil {
		t.Fatal(err)
	}
	old, _ := DatasetIndexFromContext(ctx, first.DatasetID)
	current, _ := DatasetIndexFromContext(newRequest, first.DatasetID)
	if old != first || current != updated {
		t.Fatal("in-flight request changed with the active index")
	}
	if old.ChunkTableName() != "ragflow_owner_dataset" || current.ChunkTableName() != "ragflow_owner_g7_dataset" {
		t.Fatal("logical ID was not preserved in the physical table name")
	}
	if _, err := WithDatasetIndexSnapshots(ctx, updated); !errors.Is(err, ErrDatasetIndexChanged) {
		t.Fatal("one request accepted incompatible model/index generations")
	}
	foreign := first
	foreign.TenantID = "other-owner"
	if _, err := WithDatasetIndexSnapshots(ctx, foreign); !errors.Is(err, ErrDatasetIndexChanged) {
		t.Fatal("one request rebound a dataset to another tenant")
	}
}

func TestDatasetIndexSnapshotRejectsIncompleteIdentity(t *testing.T) {
	if _, ok := DatasetIndexFromContext(nil, "dataset"); ok {
		t.Fatal("unbound nil context returned a snapshot")
	}
	if _, err := WithDatasetIndexSnapshots(nil, DatasetIndexSnapshot{DatasetID: "dataset"}); err == nil {
		t.Fatal("binding without a tenant was accepted")
	}
	if _, err := WithDatasetIndexSnapshots(nil, DatasetIndexSnapshot{DatasetID: "dataset", TenantID: "owner"}); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentDatasetIndexBindingsDoNotMutateParent(t *testing.T) {
	initial := DatasetIndexSnapshot{DatasetID: "original", TenantID: "owner"}
	ctx, err := WithDatasetIndexSnapshots(context.Background(), initial)
	if err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for index := range 24 {
		workers.Go(func() {
			snapshot := DatasetIndexSnapshot{DatasetID: "branch", TenantID: "owner", Generation: uint64(index + 1)}
			branch, err := WithDatasetIndexSnapshots(ctx, snapshot)
			if err != nil {
				t.Error(err)
				return
			}
			got, _ := DatasetIndexFromContext(branch, snapshot.DatasetID)
			if got != snapshot {
				t.Error("concurrent branches shared a mutable index binding")
			}
		})
	}
	workers.Wait()
	if _, ok := DatasetIndexFromContext(ctx, "branch"); ok {
		t.Fatal("child request modified its parent")
	}
}
