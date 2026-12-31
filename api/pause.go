package api

import (
	"errors"
	"net/http"

	"github.com/krau/SaveAny-Bot/core"
	"github.com/krau/SaveAny-Bot/core/resume"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
)

func (s *server) pauseAllTasks(w http.ResponseWriter, r *http.Request) {
	count, err := core.PauseAll(r.Context())
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "pause_failed", err.Error())
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"global_paused": true,
		"paused":        count,
	})
}

func (s *server) resumeAllTasks(w http.ResponseWriter, r *http.Request) {
	resumed, failed, errs := resume.ResumeAll(s.deps.Ctx)
	if resumed == 0 && failed == 0 && len(errs) > 0 && core.IsGlobalPaused() {
		WriteError(w, http.StatusInternalServerError, "resume_failed", errs[0].Error())
		return
	}
	msgs := make([]string, 0, len(errs))
	for _, err := range errs {
		msgs = append(msgs, err.Error())
	}
	resp := map[string]any{
		"global_paused": core.IsGlobalPaused(),
		"resumed":       resumed,
		"failed":        failed,
	}
	if len(msgs) > 0 {
		resp["errors"] = msgs
	}
	WriteJSON(w, http.StatusOK, resp)
}

func (s *server) pauseTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	record, err := database.GetTaskRecord(r.Context(), taskID)
	if err != nil {
		WriteError(w, http.StatusNotFound, "task_not_found", "task not found")
		return
	}
	if isTerminal(record.Status) {
		WriteError(w, http.StatusConflict, "task_not_active", "task is not active")
		return
	}
	if record.Status != taskstatus.Paused.String() {
		if err := core.PauseTask(r.Context(), taskID); err != nil {
			if errors.Is(err, core.ErrTaskNotActive) {
				WriteError(w, http.StatusConflict, "task_not_active", err.Error())
				return
			}
			WriteError(w, http.StatusInternalServerError, "pause_failed", err.Error())
			return
		}
	}
	WriteJSON(w, http.StatusAccepted, map[string]any{"task_id": taskID, "status": TaskStatusPaused})
}

func (s *server) resumeTask(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	record, err := database.GetTaskRecord(r.Context(), taskID)
	if err != nil {
		WriteError(w, http.StatusNotFound, "task_not_found", "task not found")
		return
	}
	if record.Status != taskstatus.Paused.String() {
		WriteError(w, http.StatusConflict, "task_not_paused", "task is not paused")
		return
	}
	if core.IsGlobalPaused() {
		WriteError(w, http.StatusConflict, "global_paused", "global task pause is enabled")
		return
	}
	status, err := resume.ResumeTask(s.deps.Ctx, taskID)
	switch {
	case err == nil:
		WriteJSON(w, http.StatusAccepted, map[string]any{"task_id": taskID, "status": status})
	case errors.Is(err, core.ErrGlobalPaused):
		WriteError(w, http.StatusConflict, "global_paused", err.Error())
	case errors.Is(err, resume.ErrTaskNotPaused):
		WriteError(w, http.StatusConflict, "task_not_paused", err.Error())
	case errors.Is(err, core.ErrTaskNotActive):
		WriteError(w, http.StatusConflict, "task_active", "task is still stopping")
	case errors.Is(err, resume.ErrNeedsClient):
		WriteError(w, http.StatusServiceUnavailable, "client_unavailable", err.Error())
	default:
		WriteError(w, http.StatusInternalServerError, "resume_failed", err.Error())
	}
}
