package core

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/log"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
)

const (
	globalPauseSettingKey = "tasks_global_paused"
	PauseByUser           = "user"
	PauseByGlobal         = "global"
)

// ErrGlobalPaused is returned when an operation cannot start work because the
// global task pause is active.
var ErrGlobalPaused = errors.New("task processing is globally paused")

var globalPaused atomic.Bool

// LoadPauseState restores the persisted global pause flag and applies it to
// the task queue before workers start.
func LoadPauseState(ctx context.Context) error {
	value, ok, err := database.GetSetting(context.WithoutCancel(ctx), globalPauseSettingKey)
	if err != nil {
		return err
	}
	paused := ok && value == "true"
	globalPaused.Store(paused)
	initQueue().SetPaused(paused)
	return nil
}

func IsGlobalPaused() bool {
	return globalPaused.Load()
}

// SetGlobalPaused persists and applies the global pause flag.
func SetGlobalPaused(ctx context.Context, paused bool) error {
	value := "false"
	if paused {
		value = "true"
	}
	if err := database.SetSetting(context.WithoutCancel(ctx), globalPauseSettingKey, value); err != nil {
		return err
	}
	globalPaused.Store(paused)
	initQueue().SetPaused(paused)
	return nil
}

// TaskCreationStatus is the initial status for a newly created task.
func TaskCreationStatus() taskstatus.Status {
	if IsGlobalPaused() {
		return taskstatus.Paused
	}
	return taskstatus.Queued
}

// PauseTask pauses one queued or running task. A paused task keeps its
// persisted parameters and completed elements so it can be rebuilt on resume.
func PauseTask(ctx context.Context, id string) error {
	return pauseTask(ctx, id, PauseByUser)
}

func pauseTask(ctx context.Context, id, reason string) error {
	recordCtx := context.WithoutCancel(ctx)
	record, err := database.GetTaskRecord(recordCtx, id)
	if err != nil {
		return fmt.Errorf("get task %s: %w", id, err)
	}
	if record.Status == taskstatus.Paused.String() {
		if reason == PauseByUser && record.PauseBy != PauseByUser {
			return database.UpdateTaskRecord(recordCtx, id, map[string]any{"pause_by": PauseByUser})
		}
		return nil
	}
	if record.Status != taskstatus.Queued.String() && record.Status != taskstatus.Running.String() {
		return ErrTaskNotActive
	}

	q := initQueue()
	task, _ := q.GetTask(id)
	// Cancel before touching the publication lock: a running task may be inside
	// an upload holding RunExclusive, and cancelling its context first lets the
	// upload abort immediately instead of waiting for it to finish.
	if task != nil {
		if q.IsRunning(id) {
			task.Cancel()
		} else if !q.RemoveQueued(id) && q.IsRunning(id) {
			task.Cancel()
		}
	}
	fields := map[string]any{
		"status":      taskstatus.Paused.String(),
		"pause_by":    reason,
		"error":       "",
		"started_at":  nil,
		"finished_at": nil,
	}
	// Persist paused before the worker finishes unwinding when possible. If the
	// worker writes queued first, the Queued -> Paused transition still applies.
	updated, err := database.TransitionTaskRecord(recordCtx, id, []taskstatus.Status{taskstatus.Queued, taskstatus.Running}, fields)
	if err != nil {
		return err
	}
	if !updated {
		current, getErr := database.GetTaskRecord(recordCtx, id)
		if getErr == nil && current.Status == taskstatus.Paused.String() {
			if reason == PauseByUser && current.PauseBy != PauseByUser {
				return database.UpdateTaskRecord(recordCtx, id, map[string]any{"pause_by": PauseByUser})
			}
			return nil
		}
		return ErrTaskNotActive
	}
	// Give an interrupted worker a short window to unwind so an immediate
	// resume can enqueue the same task ID without racing the old queue entry.
	if task != nil {
		deadline := time.Now().Add(5 * time.Second)
		for q.IsRunning(id) && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
	}
	return nil
}

// PauseAll enables the global pause and pauses every queued or running task.
func PauseAll(ctx context.Context) (int, error) {
	recordCtx := context.WithoutCancel(ctx)
	if err := SetGlobalPaused(recordCtx, true); err != nil {
		return 0, err
	}
	records, err := database.ListActiveTaskRecords(recordCtx)
	if err != nil {
		return 0, err
	}
	count := 0
	var errs []error
	for i := range records {
		err := pauseTask(recordCtx, records[i].TaskID, PauseByGlobal)
		switch {
		case err == nil:
			count++
		case errors.Is(err, ErrTaskNotActive):
			// The task finished between listing and pausing.
		default:
			log.FromContext(recordCtx).Errorf("Failed to pause task %s: %v", records[i].TaskID, err)
			errs = append(errs, fmt.Errorf("%s: %w", records[i].TaskID, err))
		}
	}
	return count, errors.Join(errs...)
}
