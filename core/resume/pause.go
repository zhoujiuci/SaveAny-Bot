package resume

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/charmbracelet/log"
	"github.com/krau/SaveAny-Bot/core"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
)

var ErrTaskNotPaused = errors.New("task is not paused")

// ResumeTask rebuilds one paused task from its persisted parameters and
// enqueues it again. It returns the resulting status ("queued" or "completed").
func ResumeTask(ctx context.Context, taskID string) (string, error) {
	if core.IsGlobalPaused() {
		return "", core.ErrGlobalPaused
	}
	record, err := database.GetTaskRecord(ctx, taskID)
	if err != nil {
		return "", fmt.Errorf("get task %s: %w", taskID, err)
	}
	if record.Status != taskstatus.Paused.String() {
		return "", ErrTaskNotPaused
	}
	if core.IsTaskRunning(taskID) || core.HasTask(taskID) {
		return "", core.ErrTaskNotActive
	}
	task, taskCtx, err := rebuild(ctx, record)
	switch {
	case errors.Is(err, ErrNeedsClient):
		return "", err
	case errors.Is(err, ErrAlreadyDone):
		updated, dbErr := database.TransitionTaskRecord(ctx, taskID, []taskstatus.Status{taskstatus.Paused}, map[string]any{
			"status":      taskstatus.Completed.String(),
			"pause_by":    "",
			"error":       "",
			"started_at":  nil,
			"finished_at": time.Now(),
		})
		if dbErr != nil {
			return "", dbErr
		}
		if !updated {
			return "", ErrTaskNotPaused
		}
		core.CleanupTaskArtifacts(ctx, record)
		return taskstatus.Completed.String(), nil
	case err != nil:
		_, _ = database.TransitionTaskRecord(ctx, taskID, []taskstatus.Status{taskstatus.Paused}, map[string]any{
			"status":      taskstatus.Failed.String(),
			"pause_by":    "",
			"error":       "cannot resume: " + err.Error(),
			"finished_at": time.Now(),
		})
		core.CleanupTaskArtifacts(ctx, record)
		return "", fmt.Errorf("cannot resume task %s: %w", taskID, err)
	}
	if core.IsGlobalPaused() {
		return "", core.ErrGlobalPaused
	}
	updated, err := database.TransitionTaskRecord(ctx, taskID, []taskstatus.Status{taskstatus.Paused}, map[string]any{
		"status":      taskstatus.Queued.String(),
		"pause_by":    "",
		"error":       "",
		"started_at":  nil,
		"finished_at": nil,
	})
	if err != nil {
		return "", err
	}
	if !updated {
		return "", ErrTaskNotPaused
	}
	if err := core.EnqueueExisting(taskCtx, task); err != nil {
		_, _ = database.TransitionTaskRecord(ctx, taskID, []taskstatus.Status{taskstatus.Queued}, map[string]any{
			"status":   taskstatus.Paused.String(),
			"pause_by": record.PauseBy,
		})
		return "", fmt.Errorf("enqueue resumed task %s: %w", taskID, err)
	}
	log.FromContext(ctx).WithPrefix("resume").Infof("Resumed paused task %s", taskID)
	return taskstatus.Queued.String(), nil
}

// ResumeAll clears the global pause and resumes tasks paused by that global
// pause. Tasks paused manually remain paused.
func ResumeAll(ctx context.Context) (resumed int, failed int, errs []error) {
	if err := core.SetGlobalPaused(ctx, false); err != nil {
		return 0, 0, []error{err}
	}
	records, err := database.ListPausedTaskRecordsByReason(ctx, core.PauseByGlobal)
	if err != nil {
		return 0, 0, []error{err}
	}
	for i := range records {
		if _, err := ResumeTask(ctx, records[i].TaskID); err != nil {
			if errors.Is(err, ErrTaskNotPaused) || errors.Is(err, core.ErrTaskNotActive) {
				continue
			}
			log.FromContext(ctx).WithPrefix("resume").Errorf("Failed to resume paused task %s: %v", records[i].TaskID, err)
			failed++
			errs = append(errs, fmt.Errorf("%s: %w", records[i].TaskID, err))
			continue
		}
		resumed++
	}
	return resumed, failed, errs
}
