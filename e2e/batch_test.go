//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

type batchTaskResponse struct {
	Matched     int  `json:"matched"`
	Succeeded   int  `json:"succeeded"`
	Skipped     int  `json:"skipped"`
	Failed      int  `json:"failed"`
	NextAfterID uint `json:"next_after_id"`
	HasMore     bool `json:"has_more"`
	Items       []struct {
		TaskID    string `json:"task_id"`
		Result    string `json:"result"`
		Code      string `json:"code"`
		Message   string `json:"message"`
		NewTaskID string `json:"new_task_id"`
		FileCount int    `json:"file_count"`
	} `json:"items"`
}

func TestBatchTaskOperations(t *testing.T) {
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = fmt.Fprintf(w, "batch e2e %s\n", r.URL.Path)
	}))
	defer source.Close()

	client := sharedClient(t)
	storageID := storageIDByName(t, client, "e2e-local")
	createdIDs := make([]string, 0, 3)
	defer func() {
		for _, id := range createdIDs {
			client.do(http.MethodDelete, "/api/v1/tasks/"+id, nil, true, nil)
		}
	}()
	createCompleted := func(name string) string {
		t.Helper()
		var created struct {
			TaskID string `json:"task_id"`
		}
		status := client.do(http.MethodPost, "/api/v1/tasks", map[string]any{
			"type":       "directlinks",
			"storage_id": storageID,
			"path":       "e2e-batch/" + name,
			"params":     map[string]any{"urls": []string{source.URL + "/" + name + ".txt"}},
		}, true, &created)
		if status != http.StatusCreated || created.TaskID == "" {
			t.Fatalf("create batch source task %s = %d %+v", name, status, created)
		}
		createdIDs = append(createdIDs, created.TaskID)
		info := waitForTask(t, client, created.TaskID)
		if info.Status != "completed" {
			t.Fatalf("source task %s status = %q, want completed", name, info.Status)
		}
		return created.TaskID
	}

	firstID := createCompleted("first")
	secondID := createCompleted("second")
	thirdID := createCompleted("third")

	var retryDryRun batchTaskResponse
	if status := client.do(http.MethodPost, "/api/v1/tasks/batch/retry", map[string]any{
		"task_ids": []string{firstID},
		"dry_run":  true,
	}, true, &retryDryRun); status != http.StatusOK {
		t.Fatalf("batch retry dry-run = %d", status)
	}
	if retryDryRun.Matched != 0 {
		t.Fatalf("directlinks retry dry-run matched = %d, want 0", retryDryRun.Matched)
	}

	var retryUnsupported batchTaskResponse
	if status := client.do(http.MethodPost, "/api/v1/tasks/batch/retry", map[string]any{
		"task_ids": []string{firstID},
	}, true, &retryUnsupported); status != http.StatusOK {
		t.Fatalf("batch retry unsupported = %d", status)
	}
	if retryUnsupported.Matched != 1 || retryUnsupported.Skipped != 1 || retryUnsupported.Failed != 0 ||
		len(retryUnsupported.Items) != 1 || retryUnsupported.Items[0].Result != "skipped" ||
		retryUnsupported.Items[0].Code != "retry_unsupported" {
		t.Fatalf("batch retry unsupported = %+v", retryUnsupported)
	}

	var deleteDryRun batchTaskResponse
	if status := client.do(http.MethodPost, "/api/v1/tasks/batch/delete", map[string]any{
		"task_ids": []string{firstID, secondID, "missing-task-id"},
		"dry_run":  true,
	}, true, &deleteDryRun); status != http.StatusOK {
		t.Fatalf("batch delete dry-run = %d", status)
	}
	if deleteDryRun.Matched != 2 {
		t.Fatalf("batch delete dry-run matched = %d, want 2", deleteDryRun.Matched)
	}

	var deleted batchTaskResponse
	if status := client.do(http.MethodPost, "/api/v1/tasks/batch/delete", map[string]any{
		"task_ids": []string{firstID, firstID, secondID, "missing-task-id"},
	}, true, &deleted); status != http.StatusOK {
		t.Fatalf("batch delete = %d", status)
	}
	if deleted.Matched != 3 || deleted.Succeeded != 2 || deleted.Failed != 1 || len(deleted.Items) != 3 {
		t.Fatalf("batch delete = %+v", deleted)
	}
	foundMissing := false
	for _, item := range deleted.Items {
		if item.TaskID == "missing-task-id" && item.Result == "failed" && item.Code == "task_not_found" {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Fatalf("batch delete missing result = %+v", deleted.Items)
	}
	if status := client.do(http.MethodGet, "/api/v1/tasks/"+firstID, nil, false, nil); status != http.StatusNotFound {
		t.Fatalf("deleted first task GET = %d, want 404", status)
	}
	if status := client.do(http.MethodGet, "/api/v1/tasks/"+secondID, nil, false, nil); status != http.StatusNotFound {
		t.Fatalf("deleted second task GET = %d, want 404", status)
	}

	if status := client.do(http.MethodPost, "/api/v1/tasks/batch/delete", map[string]any{
		"status": "running",
	}, true, nil); status != http.StatusBadRequest {
		t.Fatalf("batch delete running status = %d, want 400", status)
	}

	var filterDryRun batchTaskResponse
	if status := client.do(http.MethodPost, "/api/v1/tasks/batch/delete", map[string]any{
		"status":  "completed",
		"type":    "directlinks",
		"dry_run": true,
	}, true, &filterDryRun); status != http.StatusOK {
		t.Fatalf("batch delete filter dry-run = %d", status)
	}
	if filterDryRun.Matched < 1 {
		t.Fatalf("batch delete filter dry-run matched = %d, want at least 1", filterDryRun.Matched)
	}

	afterID := uint(0)
	for page := 0; page < 10; page++ {
		body := map[string]any{
			"status": "completed",
			"type":   "directlinks",
			"limit":  1,
		}
		if afterID > 0 {
			body["after_id"] = afterID
		}
		var pageResp batchTaskResponse
		if status := client.do(http.MethodPost, "/api/v1/tasks/batch/delete", body, true, &pageResp); status != http.StatusOK {
			t.Fatalf("batch delete page = %d", status)
		}
		if !pageResp.HasMore {
			break
		}
		if pageResp.NextAfterID == 0 || pageResp.NextAfterID <= afterID {
			t.Fatalf("batch delete cursor = %d, previous %d", pageResp.NextAfterID, afterID)
		}
		afterID = pageResp.NextAfterID
	}
	if status := client.do(http.MethodGet, "/api/v1/tasks/"+thirdID, nil, false, nil); status != http.StatusNotFound {
		t.Fatalf("deleted third task GET = %d, want 404", status)
	}
}
