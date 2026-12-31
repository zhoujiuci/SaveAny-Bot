package api

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestBatchRetryOutcomeClassifiesContextErrors(t *testing.T) {
	cases := []struct {
		err  error
		code string
	}{
		{context.Canceled, "cancelled"},
		{context.DeadlineExceeded, "timeout"},
	}
	for _, tc := range cases {
		result, code := batchRetryOutcome(tc.err)
		if result != "failed" || code != tc.code {
			t.Fatalf("batchRetryOutcome(%v) = (%s, %s), want (failed, %s)", tc.err, result, code, tc.code)
		}
	}
}

func TestBatchRetryJobManagerRejectsConcurrentStart(t *testing.T) {
	manager := newBatchRetryJobManager()
	active := &batchRetryJob{
		id:        "active",
		status:    BatchRetryJobRunning,
		total:     1,
		results:   make([]BatchTaskItemResult, 1),
		createdAt: time.Now(),
	}
	manager.jobs[active.id] = active
	manager.activeID = active.id

	if _, err := manager.start(context.Background(), []string{"task-1"}); !errors.Is(err, ErrBatchRetryRunning) {
		t.Fatalf("start error = %v, want ErrBatchRetryRunning", err)
	}
}

func TestBatchRetryJobRecordsCanceledItemsAfterContextCancellation(t *testing.T) {
	manager := newBatchRetryJobManager()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	job, err := manager.start(ctx, []string{"task-1", "task-2"})
	if err != nil {
		t.Fatalf("start failed: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snapshot, err := manager.get(job.JobID)
		if err != nil {
			t.Fatalf("get failed: %v", err)
		}
		if snapshot.Status == BatchRetryJobCompleted {
			if snapshot.Total != 2 || snapshot.Processed != 2 || snapshot.Failed != 2 {
				t.Fatalf("unexpected completed snapshot: %+v", snapshot)
			}
			for _, item := range snapshot.Items {
				if item.Code != "cancelled" {
					t.Fatalf("item code = %q, want cancelled", item.Code)
				}
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("batch retry job did not complete in time")
}

func TestBatchRetryJobManagerPrunesExpiredJobs(t *testing.T) {
	manager := newBatchRetryJobManager()
	finished := time.Now().Add(-batchRetryJobRetention - time.Minute)
	manager.jobs["expired"] = &batchRetryJob{
		id:         "expired",
		status:     BatchRetryJobCompleted,
		total:      1,
		results:    make([]BatchTaskItemResult, 1),
		createdAt:  finished.Add(-time.Minute),
		finishedAt: &finished,
	}
	manager.jobs["running"] = &batchRetryJob{
		id:        "running",
		status:    BatchRetryJobRunning,
		total:     1,
		results:   make([]BatchTaskItemResult, 1),
		createdAt: time.Now(),
	}
	manager.pruneLocked(time.Now())
	if _, ok := manager.jobs["expired"]; ok {
		t.Fatal("expired job was not pruned")
	}
	if _, ok := manager.jobs["running"]; !ok {
		t.Fatal("running job should not be pruned")
	}
}

func TestIsTrashFilterStatus(t *testing.T) {
	for _, status := range []string{"completed", "partial", "failed", "cancelled"} {
		if !isTrashFilterStatus(status) {
			t.Fatalf("status %q should be accepted", status)
		}
	}
	for _, status := range []string{"", "all", "running", "queued", "unknown"} {
		if isTrashFilterStatus(status) {
			t.Fatalf("status %q should be rejected", status)
		}
	}
}
