package api

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/krau/SaveAny-Bot/client/bot"
	userclient "github.com/krau/SaveAny-Bot/client/user"
	"github.com/krau/SaveAny-Bot/core/retry"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/mygotg/ext"
	"github.com/rs/xid"
	"gorm.io/gorm"
)

const (
	batchRetryJobWorkers     = 4
	batchRetryJobRetention   = 30 * time.Minute
	batchRetryJobMaxRetained = 20
)

var (
	// ErrBatchRetryRunning indicates another batch retry job is still active.
	ErrBatchRetryRunning = errors.New("a batch retry job is already running")
	// ErrBatchRetryJobNotFound indicates the job is unknown or has expired.
	ErrBatchRetryJobNotFound = errors.New("batch retry job not found")
)

type batchRetryJob struct {
	mu         sync.Mutex
	id         string
	status     string
	total      int
	processed  int
	succeeded  int
	skipped    int
	failed     int
	results    []BatchTaskItemResult
	createdAt  time.Time
	finishedAt *time.Time
}

func (j *batchRetryJob) record(index int, item BatchTaskItemResult) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if index < 0 || index >= len(j.results) || j.results[index].TaskID != "" {
		return
	}
	j.results[index] = item
	j.processed++
	switch item.Result {
	case "succeeded":
		j.succeeded++
	case "skipped":
		j.skipped++
	default:
		j.failed++
	}
}

func (j *batchRetryJob) finish() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status != BatchRetryJobRunning {
		return
	}
	now := time.Now()
	j.status = BatchRetryJobCompleted
	j.finishedAt = &now
}

func (j *batchRetryJob) snapshot() BatchRetryJobResponse {
	j.mu.Lock()
	defer j.mu.Unlock()
	items := make([]BatchTaskItemResult, 0, j.processed)
	for _, item := range j.results {
		if item.TaskID == "" {
			continue
		}
		items = append(items, item)
	}
	resp := BatchRetryJobResponse{
		JobID:     j.id,
		Status:    j.status,
		Total:     j.total,
		Processed: j.processed,
		Succeeded: j.succeeded,
		Skipped:   j.skipped,
		Failed:    j.failed,
		Items:     items,
		CreatedAt: j.createdAt,
	}
	if j.finishedAt != nil {
		finished := *j.finishedAt
		resp.FinishedAt = &finished
	}
	return resp
}

func (j *batchRetryJob) isFinished() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.status != BatchRetryJobRunning
}

func (j *batchRetryJob) expireAt() time.Time {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.finishedAt != nil {
		return j.finishedAt.Add(batchRetryJobRetention)
	}
	return j.createdAt.Add(batchRetryJobRetention)
}

type batchRetryJobManager struct {
	mu       sync.Mutex
	jobs     map[string]*batchRetryJob
	activeID string
}

func newBatchRetryJobManager() *batchRetryJobManager {
	return &batchRetryJobManager{jobs: make(map[string]*batchRetryJob)}
}

func (m *batchRetryJobManager) pruneLocked(now time.Time) {
	for id, job := range m.jobs {
		if job.isFinished() && !now.Before(job.expireAt()) {
			delete(m.jobs, id)
		}
	}
	if len(m.jobs) < batchRetryJobMaxRetained {
		return
	}
	var oldestID string
	var oldestTime time.Time
	for id, job := range m.jobs {
		if !job.isFinished() {
			continue
		}
		expireAt := job.expireAt()
		if oldestID == "" || expireAt.Before(oldestTime) {
			oldestID = id
			oldestTime = expireAt
		}
	}
	if oldestID != "" {
		delete(m.jobs, oldestID)
	}
}

func (m *batchRetryJobManager) start(ctx context.Context, taskIDs []string) (BatchRetryJobResponse, error) {
	now := time.Now()
	m.mu.Lock()
	m.pruneLocked(now)
	if m.activeID != "" {
		if active, ok := m.jobs[m.activeID]; ok && !active.isFinished() {
			m.mu.Unlock()
			return BatchRetryJobResponse{}, ErrBatchRetryRunning
		}
		m.activeID = ""
	}
	job := &batchRetryJob{
		id:        xid.New().String(),
		status:    BatchRetryJobRunning,
		total:     len(taskIDs),
		results:   make([]BatchTaskItemResult, len(taskIDs)),
		createdAt: now,
	}
	m.jobs[job.id] = job
	m.activeID = job.id
	m.mu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	go m.run(ctx, job, append([]string(nil), taskIDs...))
	return job.snapshot(), nil
}

func (m *batchRetryJobManager) get(jobID string) (BatchRetryJobResponse, error) {
	now := time.Now()
	m.mu.Lock()
	m.pruneLocked(now)
	job, ok := m.jobs[jobID]
	m.mu.Unlock()
	if !ok {
		return BatchRetryJobResponse{}, ErrBatchRetryJobNotFound
	}
	return job.snapshot(), nil
}

func (m *batchRetryJobManager) run(ctx context.Context, job *batchRetryJob, taskIDs []string) {
	defer m.finish(job)
	extCtxs := []*ext.Context{bot.ExtContext(), userclient.GetCtx()}
	workers := batchRetryJobWorkers
	if len(taskIDs) < workers {
		workers = len(taskIDs)
	}
	if workers < 1 {
		workers = 1
	}
	indexes := make(chan int)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range indexes {
				item := runBatchRetryItem(ctx, extCtxs, taskIDs[index])
				job.record(index, item)
			}
		}()
	}
	for index := range taskIDs {
		indexes <- index
	}
	close(indexes)
	wg.Wait()
	resp := job.snapshot()
	log.Infof("batch retry job %s completed: total=%d succeeded=%d skipped=%d failed=%d", resp.JobID, resp.Total, resp.Succeeded, resp.Skipped, resp.Failed)
}

func (m *batchRetryJobManager) finish(job *batchRetryJob) {
	job.finish()
	m.mu.Lock()
	if m.activeID == job.id {
		m.activeID = ""
	}
	m.mu.Unlock()
}

func runBatchRetryItem(ctx context.Context, extCtxs []*ext.Context, taskID string) BatchTaskItemResult {
	if ctx.Err() != nil {
		return batchContextFailure(taskID, ctx.Err())
	}
	record, err := database.GetTaskRecord(ctx, taskID)
	if err != nil {
		if ctx.Err() != nil {
			return batchContextFailure(taskID, ctx.Err())
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return BatchTaskItemResult{TaskID: taskID, Result: "failed", Code: "task_not_found", Message: "task not found"}
		}
		return BatchTaskItemResult{TaskID: taskID, Result: "failed", Code: "internal_error", Message: err.Error()}
	}
	newID, count, err := retry.FailedTask(ctx, extCtxs, record.TaskID)
	if err != nil {
		if ctx.Err() != nil {
			return batchContextFailure(taskID, ctx.Err())
		}
		result, code := batchRetryOutcome(err)
		return BatchTaskItemResult{TaskID: taskID, Result: result, Code: code, Message: err.Error()}
	}
	return BatchTaskItemResult{TaskID: taskID, Result: "succeeded", NewTaskID: newID, FileCount: count}
}

func batchContextFailure(taskID string, err error) BatchTaskItemResult {
	code := "cancelled"
	if errors.Is(err, context.DeadlineExceeded) {
		code = "timeout"
	}
	return BatchTaskItemResult{TaskID: taskID, Result: "failed", Code: code, Message: err.Error()}
}

func (s *server) getBatchRetryJob(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("job_id")
	resp, err := s.batchRetryJobs.get(jobID)
	if err != nil {
		if errors.Is(err, ErrBatchRetryJobNotFound) {
			WriteError(w, http.StatusNotFound, "batch_job_not_found", "batch retry job not found")
			return
		}
		WriteError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	WriteJSON(w, http.StatusOK, resp)
}
