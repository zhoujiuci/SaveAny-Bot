package retry

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
	"github.com/krau/SaveAny-Bot/pkg/enums/tasktype"
	"github.com/rs/xid"
)

func TestAlreadyRetryingMovesOriginalToTrash(t *testing.T) {
	ctx := t.Context()
	database.Init(ctx, filepath.Join(t.TempDir(), "tasks.db"))
	t.Cleanup(func() { _ = database.Close() })

	originalID := xid.New().String()
	if err := database.CreateTaskRecord(ctx, &database.TaskRecord{
		TaskID: originalID,
		Type:   tasktype.TaskTypeTgfiles.String(),
		Status: taskstatus.Failed.String(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := database.CreateTaskRecord(ctx, &database.TaskRecord{
		TaskID:        xid.New().String(),
		Type:          tasktype.TaskTypeTgfiles.String(),
		Status:        taskstatus.Queued.String(),
		RetryOfTaskID: originalID,
	}); err != nil {
		t.Fatal(err)
	}

	if _, _, err := FailedTask(ctx, nil, originalID); !errors.Is(err, ErrAlreadyRetrying) {
		t.Fatalf("FailedTask error = %v, want ErrAlreadyRetrying", err)
	}
	trashed, err := database.GetTrashTaskRecord(ctx, originalID)
	if err != nil || trashed.Status != taskstatus.Failed.String() {
		t.Fatalf("original task should be soft-deleted in trash, record=%+v err=%v", trashed, err)
	}
	if err := database.RestoreTaskRecord(ctx, originalID); err != nil {
		t.Fatal(err)
	}
	if record, err := database.GetTaskRecord(ctx, originalID); err != nil || record.Status != taskstatus.Failed.String() {
		t.Fatalf("restored record = %+v, %v", record, err)
	}
}
