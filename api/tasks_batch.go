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
	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
	"github.com/krau/SaveAny-Bot/pkg/enums/tasktype"
	"github.com/krau/mygotg/ext"
	"gorm.io/gorm"
)

const (
	batchTaskDefaultLimit = 20
	batchTaskMaxLimit     = 100
	batchTaskMaxIDs       = 200
)

// decodeBatchTaskRequest parses and validates a batch request. A request
// either lists explicit task_ids (selection mode, no paging) or filters by
// status/type using the id cursor (bulk mode).
func decodeBatchTaskRequest(w http.ResponseWriter, r *http.Request) (*BatchTaskRequest, bool) {
	var req BatchTaskRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid_request", "failed to decode request body: "+err.Error())
		return nil, false
	}
	if len(req.TaskIDs) > 0 {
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
		req.AfterID = 0
		req.Limit = 0
		return &req, true
	}
	if req.Status == "" {
		WriteError(w, http.StatusBadRequest, "invalid_request", "status or task_ids is required")
		return nil, false
	}
	if !isKnownTaskStatus(req.Status) {
		WriteError(w, http.StatusBadRequest, "invalid_request", "invalid status")
		return nil, false
	}
	if req.Limit <= 0 {
		req.Limit = batchTaskDefaultLimit
	}
	if req.Limit > batchTaskMaxLimit {
		req.Limit = batchTaskMaxLimit
	}
	return &req, true
}

func isKnownTaskStatus(status string) bool {
	for _, value := range taskstatus.Values() {
		if value.String() == status {
			return true
		}
	}
	return false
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

	if len(req.TaskIDs) > 0 {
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
		return
	}

	statuses := []string{req.Status}
	if req.DryRun {
		matched, err := database.CountTaskRecordsByStatuses(ctx, statuses, req.Type, req.AfterID)
		if err != nil {
			WriteError(w, http.StatusInternalServerError, "internal_error", err.Error())
			return
		}
		WriteJSON(w, http.StatusOK, BatchTaskResponse{Matched: int(matched), Items: []BatchTaskItemResult{}})
		return
	}

	records, err := database.ListTaskRecordsByStatuses(ctx, statuses, req.Type, req.AfterID, req.Limit+1)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	hasMore := len(records) > req.Limit
	if hasMore {
		records = records[:req.Limit]
	}
	resp := BatchTaskResponse{
		Items:   make([]BatchTaskItemResult, 0, len(records)),
		HasMore: hasMore,
	}
	if len(records) > 0 {
		resp.NextAfterID = records[len(records)-1].ID
	}
	for i := range records {
		record := &records[i]
		resp.Matched++
		newID, count, err := retry.FailedTask(s.deps.Ctx, extCtxs, record.TaskID)
		if err != nil {
			result, code := batchRetryOutcome(err)
			appendBatchResult(&resp, BatchTaskItemResult{
				TaskID: record.TaskID, Result: result, Code: code, Message: err.Error(),
			})
			continue
		}
		appendBatchResult(&resp, BatchTaskItemResult{
			TaskID: record.TaskID, Result: "succeeded", NewTaskID: newID, FileCount: count,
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

func (s *server) deleteTerminalTask(ctx context.Context, record *database.TaskRecord) BatchTaskItemResult {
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
	if err := database.DeleteTaskRecord(ctx, record.TaskID); err != nil {
		item.Result = "failed"
		item.Code = "internal_error"
		item.Message = err.Error()
		return item
	}
	deleteTaskArtifacts(ctx, record)
	item.Result = "succeeded"
	return item
}

func (s *server) batchDeleteTasks(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeBatchTaskRequest(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if len(req.TaskIDs) == 0 && !isTerminal(req.Status) {
		WriteError(w, http.StatusBadRequest, "invalid_request", "batch delete only supports terminal statuses")
		return
	}

	if len(req.TaskIDs) > 0 {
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
			appendBatchResult(&resp, s.deleteTerminalTask(ctx, record))
		}
		log.Infof("batch delete: matched=%d succeeded=%d skipped=%d failed=%d", resp.Matched, resp.Succeeded, resp.Skipped, resp.Failed)
		WriteJSON(w, http.StatusOK, resp)
		return
	}

	statuses := []string{req.Status}
	if req.DryRun {
		matched, err := database.CountTaskRecordsByStatuses(ctx, statuses, req.Type, req.AfterID)
		if err != nil {
			WriteError(w, http.StatusInternalServerError, "internal_error", err.Error())
			return
		}
		WriteJSON(w, http.StatusOK, BatchTaskResponse{Matched: int(matched), Items: []BatchTaskItemResult{}})
		return
	}

	records, err := database.ListTaskRecordsByStatuses(ctx, statuses, req.Type, req.AfterID, req.Limit+1)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	hasMore := len(records) > req.Limit
	if hasMore {
		records = records[:req.Limit]
	}
	resp := BatchTaskResponse{
		Items:   make([]BatchTaskItemResult, 0, len(records)),
		HasMore: hasMore,
	}
	if len(records) > 0 {
		resp.NextAfterID = records[len(records)-1].ID
	}
	for i := range records {
		record := &records[i]
		resp.Matched++
		appendBatchResult(&resp, s.deleteTerminalTask(ctx, record))
	}
	log.Infof("batch delete: matched=%d succeeded=%d skipped=%d failed=%d", resp.Matched, resp.Succeeded, resp.Skipped, resp.Failed)
	WriteJSON(w, http.StatusOK, resp)
}
