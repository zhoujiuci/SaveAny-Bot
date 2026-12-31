package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/krau/SaveAny-Bot/common/upload"
	"github.com/krau/SaveAny-Bot/config"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
	"github.com/krau/SaveAny-Bot/pkg/queue"
	"github.com/krau/SaveAny-Bot/pkg/storagetypes"
	"github.com/krau/SaveAny-Bot/pkg/taskspec"
	"github.com/rs/xid"
)

func setupPauseTest(t *testing.T) context.Context {
	t.Helper()
	ctx := t.Context()
	database.Init(ctx, filepath.Join(t.TempDir(), "tasks.db"))
	oldCfg := config.C()
	cfg := oldCfg
	cfg.Temp.BasePath = t.TempDir()
	config.Set(cfg)
	globalPaused.Store(false)
	initQueue().SetPaused(false)
	_ = database.SetSetting(ctx, globalPauseSettingKey, "false")
	t.Cleanup(func() {
		globalPaused.Store(false)
		initQueue().SetPaused(false)
		config.Set(oldCfg)
		_ = database.Close()
	})
	return ctx
}

func createUploadPauseTask(t *testing.T, ctx context.Context, enqueue bool, run func(context.Context) error) (string, *uploadLifecycleTask, string) {
	t.Helper()
	id := xid.New().String()
	stagingRoot := filepath.Join(t.TempDir(), "web-upload")
	payload, err := upload.StagingPayloadPath(stagingRoot, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(payload), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(payload, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	params, err := json.Marshal(taskspec.Upload{StagingRoot: stagingRoot})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.CreateTaskRecord(ctx, &database.TaskRecord{
		TaskID: id, Type: "upload", Status: taskstatus.Queued.String(), Params: string(params),
	}); err != nil {
		t.Fatal(err)
	}
	task := &uploadLifecycleTask{
		id:    id,
		run:   run,
		items: []ItemResult{{Index: 1, Path: "actual.txt", Status: ItemStatusCompleted}},
	}
	if enqueue {
		if err := initQueue().Add(queue.NewTask[Executable](t.Context(), id, id, task)); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		initQueue().Done(id)
		_ = database.DeleteTaskRecord(ctx, id)
	})
	return id, task, payload
}

func TestPauseQueuedTaskRemovesItFromQueue(t *testing.T) {
	ctx := setupPauseTest(t)
	id, _, payload := createUploadPauseTask(t, ctx, true, func(ctx context.Context) error {
		t.Fatal("paused queued task must not execute")
		return nil
	})
	if err := PauseTask(ctx, id); err != nil {
		t.Fatal(err)
	}
	record, err := database.GetTaskRecord(ctx, id)
	if err != nil || record.Status != taskstatus.Paused.String() || record.PauseBy != PauseByUser {
		t.Fatalf("record = %+v, %v", record, err)
	}
	if initQueue().Has(id) || initQueue().IsRunning(id) {
		t.Fatal("queued task should be removed from queue after pause")
	}
	if _, err := os.Stat(payload); err != nil {
		t.Fatalf("paused task staging payload should be retained: %v", err)
	}
}

func TestPauseRunningTaskRetainsResumeData(t *testing.T) {
	ctx := setupPauseTest(t)
	entered := make(chan struct{})
	finished := make(chan struct{})
	published := false
	id, _, payload := createUploadPauseTask(t, ctx, true, func(ctx context.Context) error {
		close(entered)
		<-ctx.Done()
		_ = storagetypes.Publish(ctx, func() error { published = true; return nil })
		return ctx.Err()
	})
	qtask, err := initQueue().Get()
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer close(finished)
		runTask(ctx, qtask)
		initQueue().Done(id)
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("task did not start")
	}
	if err := PauseTask(ctx, id); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("running task did not stop after pause")
	}
	record, err := database.GetTaskRecord(ctx, id)
	if err != nil || record.Status != taskstatus.Paused.String() || record.PauseBy != PauseByUser {
		t.Fatalf("record = %+v, %v", record, err)
	}
	if published {
		t.Fatal("paused task must not publish results")
	}
	if _, err := os.Stat(payload); err != nil {
		t.Fatalf("paused task staging payload should be retained: %v", err)
	}
	if initQueue().Has(id) || initQueue().IsRunning(id) {
		t.Fatal("paused task should not remain in queue")
	}
}

func TestPauseAllMarksActiveTasksAndBlocksNewOnes(t *testing.T) {
	ctx := setupPauseTest(t)
	id1, _, _ := createUploadPauseTask(t, ctx, true, func(ctx context.Context) error { return nil })
	id2, _, _ := createUploadPauseTask(t, ctx, false, func(ctx context.Context) error { return nil })
	count, err := PauseAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("PauseAll paused %d tasks, want 2 active tasks", count)
	}
	if !IsGlobalPaused() {
		t.Fatal("global pause flag should be enabled")
	}
	if TaskCreationStatus() != taskstatus.Paused {
		t.Fatalf("TaskCreationStatus = %s, want paused", TaskCreationStatus())
	}
	record, err := database.GetTaskRecord(ctx, id1)
	if err != nil || record.Status != taskstatus.Paused.String() || record.PauseBy != PauseByGlobal {
		t.Fatalf("record = %+v, %v", record, err)
	}
	record2, err := database.GetTaskRecord(ctx, id2)
	if err != nil || record2.Status != taskstatus.Paused.String() || record2.PauseBy != PauseByGlobal {
		t.Fatalf("record2 = %+v, %v", record2, err)
	}
	if err := SetGlobalPaused(ctx, false); err != nil {
		t.Fatal(err)
	}
}
