package database

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
	"github.com/krau/SaveAny-Bot/pkg/enums/tasktype"
)

func TestClassifyFailureReason(t *testing.T) {
	tests := []struct {
		name     string
		status   string
		errMsg   string
		hasItems bool
		want     string
	}{
		{"failed without items wins over error text", "failed", "storage path already exists", false, FailReasonNoItems},
		{"failed without items and context canceled", "failed", "get file: get next chunk: client closed: context canceled", false, FailReasonNoItems},
		{"path exists with items", "failed", "storage path already exists", true, FailReasonPathExists},
		{"context canceled with items", "failed", "get file: get next chunk: client closed: context canceled", true, FailReasonInterrupted},
		{"dc closed with items", "partial", "get file: get next chunk: acquire connection: DC closed: context canceled", true, FailReasonInterrupted},
		{"deadline exceeded with items", "failed", "request failed: context deadline exceeded", true, FailReasonInterrupted},
		{"keyword matching is case-insensitive", "failed", "Storage Path Already Exists", true, FailReasonPathExists},
		{"other error", "failed", "permission denied", true, FailReasonOther},
		{"empty error with items", "failed", "", true, FailReasonOther},
		{"completed task has no reason", "completed", "storage path already exists", true, ""},
		{"running task has no reason", "running", "context canceled", false, ""},
		{"cancelled task has no reason", "cancelled", "context canceled", true, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyFailureReason(tc.status, tc.errMsg, tc.hasItems); got != tc.want {
				t.Fatalf("ClassifyFailureReason(%q, %q, %v) = %q, want %q", tc.status, tc.errMsg, tc.hasItems, got, tc.want)
			}
		})
	}
}

func TestListTaskRecordsFiltersByFailureReason(t *testing.T) {
	ctx := context.Background()
	Init(ctx, filepath.Join(t.TempDir(), "tasks.db"))
	t.Cleanup(func() { _ = Close() })

	// Each fixture is a queued task finished with the given status/error. Only
	// tasks with hasItems get a task_items row, mirroring real persistence.
	fixtures := []struct {
		id       string
		status   string
		errMsg   string
		hasItems bool
		want     string
	}{
		{"no-items-path", "failed", "storage path already exists", false, FailReasonNoItems},
		{"no-items-canceled", "failed", "client closed: context canceled", false, FailReasonNoItems},
		{"path-exists", "failed", "storage path already exists", true, FailReasonPathExists},
		{"interrupted", "failed", "client closed: context canceled", true, FailReasonInterrupted},
		{"partial-interrupted", "partial", "context deadline exceeded", true, FailReasonInterrupted},
		{"other", "failed", "permission denied", true, FailReasonOther},
		{"completed", "completed", "", true, ""},
	}
	for _, f := range fixtures {
		if err := CreateTaskRecord(ctx, &TaskRecord{
			TaskID:      f.id,
			Type:        tasktype.TaskTypeTgfiles.String(),
			Status:      taskstatus.Queued.String(),
			Source:      "bot",
			Path:        "视频/" + f.id + ".mp4",
			StorageName: "save",
		}); err != nil {
			t.Fatal(err)
		}
		var items []TaskItemRecord
		if f.hasItems {
			items = []TaskItemRecord{{
				Index:  1,
				Name:   f.id + ".mp4",
				Path:   "视频/" + f.id + ".mp4",
				Status: string(taskstatus.Failed),
			}}
		}
		ok, err := FinishTaskRecord(ctx, f.id, []taskstatus.Status{taskstatus.Queued}, map[string]any{
			"status": f.status,
			"error":  f.errMsg,
		}, items, nil)
		if err != nil || !ok {
			t.Fatalf("finish %s: ok=%v err=%v", f.id, ok, err)
		}
	}

	for _, reason := range []string{FailReasonNoItems, FailReasonPathExists, FailReasonInterrupted, FailReasonOther} {
		var want []string
		for _, f := range fixtures {
			if f.want == reason {
				want = append(want, f.id)
			}
		}
		records, total, err := ListTaskRecords(ctx, TaskFilter{Reason: reason, Limit: 50})
		if err != nil {
			t.Fatal(err)
		}
		if int(total) != len(want) || len(records) != len(want) {
			t.Fatalf("reason %s: total=%d records=%d, want %d (%v)", reason, total, len(records), len(want), want)
		}
		got := map[string]bool{}
		for _, r := range records {
			got[r.TaskID] = true
			if classified := ClassifyFailureReason(r.Status, r.Error, r.TaskID != "no-items-path" && r.TaskID != "no-items-canceled"); classified != reason {
				t.Fatalf("reason %s: SQL-selected task %s classifies as %s", reason, r.TaskID, classified)
			}
		}
		for _, id := range want {
			if !got[id] {
				t.Fatalf("reason %s: missing task %s", reason, id)
			}
		}
	}
}
