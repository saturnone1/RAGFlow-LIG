package service

import (
	"sync/atomic"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/dao"
	taskpkg "ragflow/internal/ingestion/task"
	"ragflow/internal/ingestion/testutil"
)

// countedHandle adds the optional broker capabilities (delivery count, Term,
// delayed Nack) that the NATS handle exposes to fakeTaskHandle.
type countedHandle struct {
	fakeTaskHandle
	delivered  uint64
	terms      atomic.Int64
	nackDelays []time.Duration
}

func (h *countedHandle) DeliveryCount() uint64 { return h.delivered }
func (h *countedHandle) Term() error           { h.terms.Add(1); return nil }
func (h *countedHandle) NackAfter(d time.Duration) error {
	h.nackDelays = append(h.nackDelays, d)
	h.nacks.Add(1)
	return nil
}

func newCountedTaskCtx(t *testing.T, taskID, docID string, handle *countedHandle) *taskpkg.TaskContext {
	t.Helper()
	taskCtx := newAckTaskCtx(t.Context(), taskID, docID, &handle.fakeTaskHandle)
	taskCtx.Handle = handle
	return taskCtx
}

func TestUnsettledRedeliveryDelayBacksOffToOneMinute(t *testing.T) {
	cases := map[uint64]time.Duration{
		1: 5 * time.Second, 2: 10 * time.Second, 3: 20 * time.Second,
		4: 40 * time.Second, 5: time.Minute, 29: time.Minute,
	}
	for delivered, want := range cases {
		if got := unsettledRedeliveryDelay(delivered); got != want {
			t.Errorf("unsettledRedeliveryDelay(%d) = %v, want %v", delivered, got, want)
		}
	}
}

// A failure whose terminal write did not land is redelivered with a delay
// while the delivery count is below the limit, and never Termed.
func TestAckOrNack_UnsettledBelowLimitIsDelayedNotTermed(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer testutil.ReplaceDBForTest(t, db)()
	_, _, docID, taskID := testutil.SeedTestData(t, db, testutil.WithPipelineID("flow-1"), testutil.WithTenantID("tenant-1"))

	handle := &countedHandle{delivered: maxUnsettledDeliveries - 1}
	newUnitIngestor("test", 1).ackOrNack(newCountedTaskCtx(t, taskID, docID, handle), false)

	if handle.nacks.Load() != 1 || handle.terms.Load() != 0 || handle.acks.Load() != 0 {
		t.Fatalf("want 1 nack, 0 term, 0 ack; got nacks=%d terms=%d acks=%d", handle.nacks.Load(), handle.terms.Load(), handle.acks.Load())
	}
	if len(handle.nackDelays) != 1 || handle.nackDelays[0] != time.Minute {
		t.Fatalf("nack delays = %v, want [1m]", handle.nackDelays)
	}
}

// Once the delivery limit is reached the delivery is closed with Term and
// the task is recorded FAILED instead of looping forever.
func TestAckOrNack_UnsettledAtLimitTermsAndMarksFailed(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer testutil.ReplaceDBForTest(t, db)()
	_, _, docID, taskID := testutil.SeedTestData(t, db, testutil.WithPipelineID("flow-1"), testutil.WithTenantID("tenant-1"))

	handle := &countedHandle{delivered: maxUnsettledDeliveries}
	newUnitIngestor("test", 1).ackOrNack(newCountedTaskCtx(t, taskID, docID, handle), false)

	if handle.terms.Load() != 1 || handle.nacks.Load() != 0 || handle.acks.Load() != 0 {
		t.Fatalf("want 1 term, 0 nack, 0 ack; got terms=%d nacks=%d acks=%d", handle.terms.Load(), handle.nacks.Load(), handle.acks.Load())
	}
	task, err := dao.NewIngestionTaskDAO().GetByID(t.Context(), db, taskID)
	if err != nil {
		t.Fatalf("load task: %v", err)
	}
	if task.Status != common.FAILED {
		t.Fatalf("status = %s, want %s", task.Status, common.FAILED)
	}
}

// An intentional wait (personal OCR PC offline) requests a retry delay and
// must stay redeliverable no matter how many deliveries have passed.
func TestAckOrNack_IntentionalWaitIsNeverTermed(t *testing.T) {
	db := testutil.SetupTestDB(t)
	defer testutil.ReplaceDBForTest(t, db)()
	_, _, docID, taskID := testutil.SeedTestData(t, db, testutil.WithPipelineID("flow-1"), testutil.WithTenantID("tenant-1"))

	handle := &countedHandle{delivered: maxUnsettledDeliveries * 100}
	taskCtx := newCountedTaskCtx(t, taskID, docID, handle)
	taskCtx.Ctx = taskpkg.WithRetryState(taskCtx.Ctx)
	taskpkg.RequestRetry(taskCtx.Ctx, 5*time.Second)
	newUnitIngestor("test", 1).ackOrNack(taskCtx, false)

	if handle.terms.Load() != 0 || handle.nacks.Load() != 1 {
		t.Fatalf("want 0 term, 1 nack; got terms=%d nacks=%d", handle.terms.Load(), handle.nacks.Load())
	}
	if len(handle.nackDelays) != 1 || handle.nackDelays[0] != 5*time.Second {
		t.Fatalf("nack delays = %v, want [5s]", handle.nackDelays)
	}
}
