package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/charmbracelet/log"
	"github.com/krau/SaveAny-Bot/client/bot"
	userclient "github.com/krau/SaveAny-Bot/client/user"
	"github.com/krau/SaveAny-Bot/core"
	"github.com/krau/SaveAny-Bot/core/retry"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/tasktype"
	"github.com/krau/mygotg/ext"
	"gorm.io/gorm"
)

const batchTaskMaxIDs = 200

// decodeBatchTaskRequest parses and validates a selected-task batch request.
func decodeBatchTaskRequest(w http.ResponseWriter, r *http.Request) (*BatchTaskRequest, bool) {
	var req BatchTaskRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid_request", "failed to decode request body: "+err.Error())
		return nil, false
	}
	ids := make([]string, 0, len(req.TaskIDs))
	seen := make(map[string]struct{}, len(req.TaskIDs))
	for _, id := range req.TaskIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		WriteError(w, http.StatusBadRequest, "invalid_request", "task_ids must not be empty")
		return nil, false
	}
	if len(ids) > batchTaskMaxIDs {
		WriteError(w, http.StatusBadRequest, "invalid_request", "too many task_ids (max 200)")
		return nil, false
	}
	req.TaskIDs = ids
	return &req, true
}

func appendBatchResult(resp *BatchTaskResponse, item BatchTaskItemResult) {
	switch item.Result {
	case "succeeded":
		resp.Succeeded++
	case "skipped":
		resp.Skipped++
	default:
		resp.Failed++
	}
	resp.Items = append(resp.Items, item)
}

func batchRetryOutcome(err error) (result, code string) {
	switch {
	case errors.Is(err, retry.ErrTaskActive):
		return "skipped", "task_active"
	case errors.Is(err, retry.ErrAlreadyRetrying):
		return "skipped", "already_retrying"
	case errors.Is(err, retry.ErrNothingToRetry):
		return "skipped", "nothing_to_retry"
	case errors.Is(err, retry.ErrUnsupportedType):
		return "skipped", "retry_unsupported"
	case errors.Is(err, retry.ErrStorageMissing):
		return "failed", "storage_missing"
	case errors.Is(err, retry.ErrSourceUnavailable):
		return "failed", "source_unavailable"
	case errors.Is(err, retry.ErrClientUnavailable):
		return "failed", "client_unavailable"
	default:
		return "failed", "retry_failed"
	}
}

func canAttemptRetry(record *database.TaskRecord) bool {
	if record == nil || !isTerminal(record.Status) || core.IsTaskRunning(record.TaskID) {
		return false
	}
	return record.Type == tasktype.TaskTypeTgfiles.String()
}

func (s *server) batchRetryTasks(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeBatchTaskRequest(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	extCtxs := []*ext.Context{bot.ExtContext(), userclient.GetCtx()}

	if req.DryRun {
		matched := 0
		for _, taskID := range req.TaskIDs {
			record, err := database.GetTaskRecord(ctx, taskID)
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				WriteError(w, http.StatusInternalServerError, "internal_error", err.Error())
				return
			}
			if canAttemptRetry(record) {
				matched++
			}
		}
		WriteJSON(w, http.StatusOK, BatchTaskResponse{Matched: matched, Items: []BatchTaskItemResult{}})
		return
	}

	resp := BatchTaskResponse{Items: make([]BatchTaskItemResult, 0, len(req.TaskIDs))}
	for _, taskID := range req.TaskIDs {
		resp.Matched++
		record, err := database.GetTaskRecord(ctx, taskID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				appendBatchResult(&resp, BatchTaskItemResult{
					TaskID: taskID, Result: "failed", Code: "task_not_found", Message: "task not found",
				})
			} else {
				appendBatchResult(&resp, BatchTaskItemResult{
					TaskID: taskID, Result: "failed", Code: "internal_error", Message: err.Error(),
				})
			}
			continue
		}
		newID, count, err := retry.FailedTask(s.deps.Ctx, extCtxs, record.TaskID)
		if err != nil {
			result, code := batchRetryOutcome(err)
			appendBatchResult(&resp, BatchTaskItemResult{
				TaskID: taskID, Result: result, Code: code, Message: err.Error(),
			})
			continue
		}
		appendBatchResult(&resp, BatchTaskItemResult{
			TaskID: taskID, Result: "succeeded", NewTaskID: newID, FileCount: count,
		})
	}
	log.Infof("batch retry: matched=%d succeeded=%d skipped=%d failed=%d", resp.Matched, resp.Succeeded, resp.Skipped, resp.Failed)
	WriteJSON(w, http.StatusOK, resp)
}

func isBatchDeletable(record *database.TaskRecord) bool {
	if !isTerminal(record.Status) {
		return false
	}
	return !(record.Status == string(TaskStatusCancelled) && core.IsTaskRunning(record.TaskID))
}

func (s *server) moveTerminalTaskToTrash(ctx context.Context, record *database.TaskRecord) BatchTaskItemResult {
	item := BatchTaskItemResult{TaskID: record.TaskID}
	if !isTerminal(record.Status) {
		item.Result = "skipped"
		item.Code = "task_active"
		item.Message = "cancel the task before deleting it"
		return item
	}
	if record.Status == string(TaskStatusCancelled) && core.IsTaskRunning(record.TaskID) {
		item.Result = "skipped"
		item.Code = "task_active"
		item.Message = "wait for task cancellation to finish before deleting it"
		return item
	}
	if err := database.MoveTaskRecordToTrash(ctx, record.TaskID); err != nil {
		item.Result = "failed"
		item.Code = "internal_error"
		item.Message = err.Error()
		return item
	}
	item.Result = "succeeded"
	return item
}

func (s *server) batchDeleteTasks(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeBatchTaskRequest(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	if req.DryRun {
		matched := 0
		for _, taskID := range req.TaskIDs {
			record, err := database.GetTaskRecord(ctx, taskID)
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				WriteError(w, http.StatusInternalServerError, "internal_error", err.Error())
				return
			}
			if isBatchDeletable(record) {
				matched++
			}
		}
		WriteJSON(w, http.StatusOK, BatchTaskResponse{Matched: matched, Items: []BatchTaskItemResult{}})
		return
	}

	resp := BatchTaskResponse{Items: make([]BatchTaskItemResult, 0, len(req.TaskIDs))}
	for _, taskID := range req.TaskIDs {
		resp.Matched++
		record, err := database.GetTaskRecord(ctx, taskID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				appendBatchResult(&resp, BatchTaskItemResult{
					TaskID: taskID, Result: "failed", Code: "task_not_found", Message: "task not found",
				})
			} else {
				appendBatchResult(&resp, BatchTaskItemResult{
					TaskID: taskID, Result: "failed", Code: "internal_error", Message: err.Error(),
				})
			}
			continue
		}
		appendBatchResult(&resp, s.moveTerminalTaskToTrash(ctx, record))
	}
	log.Infof("batch trash: matched=%d succeeded=%d skipped=%d failed=%d", resp.Matched, resp.Succeeded, resp.Skipped, resp.Failed)
	WriteJSON(w, http.StatusOK, resp)
}
