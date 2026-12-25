package clientocr

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/entity"
)

type interruptedObjectStore struct {
	objectStore
	writeThenFail bool
	removeFails   bool
	lastResult    string
}

func (s *interruptedObjectStore) Put(ctx context.Context, bucket, key string, data []byte, tenant ...string) error {
	if err := s.objectStore.Put(ctx, bucket, key, data, tenant...); err != nil {
		return err
	}
	if strings.Contains(key, "/result/") {
		s.lastResult = key
		if s.writeThenFail {
			return errors.New("connection lost after writing object")
		}
	}
	return nil
}

func (s *interruptedObjectStore) Remove(ctx context.Context, bucket, key string, tenant ...string) error {
	if s.removeFails {
		return errors.New("storage unavailable")
	}
	return s.objectStore.Remove(ctx, bucket, key, tenant...)
}

func TestPullObjectIntentSurvivesInterruptedWriteAndRemovalOutage(t *testing.T) {
	b := newTestBroker(t)
	b.enroll(t, "alice", aliceInstance)
	row := b.stage(t, "alice", "source-a")
	claim := b.claimHTTP(t, "alice", aliceInstance, firstToken)
	store := &interruptedObjectStore{objectStore: b.store, writeThenFail: true}
	b.store = store
	if response := b.call("alice", "PUT", claim.ResultPath, validResult, aliceInstance, firstToken); response.Code != 503 {
		t.Fatal(response.Code, response.Body)
	}
	key := store.lastResult
	if _, err := b.store.Get(t.Context(), jobBucket, key); err != nil {
		t.Fatal("fixture did not persist partial write", err)
	}
	var count int64
	if err := b.db.Model(&storedObject{}).Where("object_key = ?", key).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("object intent lost", count, err)
	}
	// A restarted API uses the same durable intent table, not in-memory state.
	restarted := &broker{db: b.db, store: store, now: b.now}
	if err := restarted.sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.store.Get(t.Context(), jobBucket, key); err != nil {
		t.Fatal("current upload lease was collected", err)
	}
	b.clock = b.clock.Add(leaseDuration + time.Second)
	store.removeFails = true
	if err := restarted.sweep(t.Context()); err == nil {
		t.Fatal("cleanup outage was hidden")
	}
	if err := b.db.Model(&storedObject{}).Where("object_key = ?", key).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("failed cleanup lost its durable retry", count, err)
	}
	store.removeFails = false
	if err := restarted.sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.store.Get(t.Context(), jobBucket, key); err == nil {
		t.Fatal("abandoned result retained")
	}
	if err := b.db.Model(&storedObject{}).Where("object_key = ?", key).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("collected intent retained", count, err)
	}
	if _, err := b.store.Get(t.Context(), jobBucket, row.InputKey); err != nil {
		t.Fatal("live task input removed", err)
	}
}

func TestPullSweepRetainsPublishedResultsUntilRunIsTerminal(t *testing.T) {
	b := newTestBroker(t)
	b.enroll(t, "alice", aliceInstance)
	row := b.stage(t, "alice", "source-a")
	claim := b.claimHTTP(t, "alice", aliceInstance, firstToken)
	if response := b.call("alice", "PUT", claim.ResultPath, validResult, aliceInstance, firstToken); response.Code != 200 {
		t.Fatal(response.Code, response.Body)
	}
	var current job
	if err := b.db.Where("id = ?", row.ID).Take(&current).Error; err != nil {
		t.Fatal(err)
	}
	b.clock = b.clock.Add(2 * leaseDuration)
	if err := b.sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.store.Get(t.Context(), jobBucket, current.ResultKey); err != nil {
		t.Fatal("published OCR result removed", err)
	}
	if err := b.db.Model(&entity.IngestionTask{}).Where("id = ?", row.TaskID).Update("status", common.STOPPING).Error; err != nil {
		t.Fatal(err)
	}
	store := &interruptedObjectStore{objectStore: b.store, removeFails: true}
	b.store = store
	if err := b.sweep(t.Context()); err == nil {
		t.Fatal("terminal cleanup outage hidden")
	}
	var count int64
	if err := b.db.Model(&job{}).Where("id = ?", row.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("failed cleanup discarded the job", count, err)
	}
	store.removeFails = false
	if err := b.sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{row.InputKey, current.ResultKey} {
		if _, err := b.store.Get(t.Context(), jobBucket, key); err == nil {
			t.Fatal("terminal material retained", key)
		}
	}
	if err := b.db.Model(&storedObject{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("terminal intents retained", count, err)
	}
}

func TestPullSweepCollectsObjectsWhoseJobWasDeleted(t *testing.T) {
	b := newTestBroker(t)
	key := "deleted-job/result/candidate.json"
	if err := b.trackObject(t.Context(), job{ID: "deleted-job"}, key, digest(firstToken)); err != nil {
		t.Fatal(err)
	}
	if err := b.store.Put(t.Context(), jobBucket, key, []byte("unpublished result")); err != nil {
		t.Fatal(err)
	}
	if err := b.sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.store.Get(t.Context(), jobBucket, key); err == nil {
		t.Fatal("orphan object retained")
	}
}

func TestPullLateInputWriterCannotRecreateCollectedMaterial(t *testing.T) {
	b := newTestBroker(t)
	row := b.stage(t, "alice", "source-a")
	if err := b.db.Model(&entity.IngestionTask{}).Where("id = ?", row.TaskID).Update("status", common.STOPPING).Error; err != nil {
		t.Fatal(err)
	}
	if err := b.sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.stageInput(t.Context(), row, testPDFInput("late decrypted PDF")); !errors.Is(err, errInactive) {
		t.Fatal("late upload was accepted", err)
	}
	if _, err := b.store.Get(t.Context(), jobBucket, row.InputKey); err == nil {
		t.Fatal("late writer recreated deleted source")
	}
	if err := b.sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := b.db.Model(&storedObject{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("late writer retry intent retained", count, err)
	}
}
