package database

import (
	"context"

	"gorm.io/gorm"

	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
)

func CreateTaskRecord(ctx context.Context, record *TaskRecord) error {
	return db.WithContext(ctx).Create(record).Error
}

func UpdateTaskRecord(ctx context.Context, taskID string, fields map[string]any) error {
	return db.WithContext(ctx).Model(&TaskRecord{}).Where("task_id = ?", taskID).Updates(fields).Error
}

func TransitionTaskRecord(ctx context.Context, taskID string, from []taskstatus.Status, fields map[string]any) (bool, error) {
	result := db.WithContext(ctx).Model(&TaskRecord{}).
		Where("task_id = ? AND status IN ?", taskID, from).Updates(fields)
	return result.RowsAffected > 0, result.Error
}

// FinishTaskRecord commits the outcome and its items together; a concurrent
// cancellation or deletion must not leave partial or orphaned results.
func FinishTaskRecord(ctx context.Context, taskID string, from []taskstatus.Status, fields map[string]any, items []TaskItemRecord, metadata []TaskItemMetadata) (bool, error) {
	var updated bool
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&TaskRecord{}).Where("task_id = ? AND status IN ?", taskID, from).Updates(fields)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		updated = true
		if len(items) == 0 {
			return nil
		}
		if err := replaceTaskItems(tx, taskID, items); err != nil {
			return err
		}
		return replaceTaskItemMetadata(tx, taskID, metadata)
	})
	return updated && err == nil, err
}

func GetTaskRecord(ctx context.Context, taskID string) (*TaskRecord, error) {
	var record TaskRecord
	if err := db.WithContext(ctx).Where("task_id = ?", taskID).First(&record).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

// MaxTaskListLimit caps page sizes for task listings (tasks and trash).
const MaxTaskListLimit = 1000

func ListTaskRecords(ctx context.Context, filter TaskFilter) ([]TaskRecord, int64, error) {
	query := db.WithContext(ctx).Model(&TaskRecord{})
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	if filter.Type != "" {
		query = query.Where("type = ?", filter.Type)
	}
	if filter.Reason != "" {
		query = applyFailureReasonFilter(query, filter.Reason)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > MaxTaskListLimit {
		limit = MaxTaskListLimit
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	var records []TaskRecord
	err := query.Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&records).Error
	return records, total, err
}

// ListTaskRecordsByStatuses returns task records in ascending ID order so
// batch operations can advance a cursor without re-processing earlier rows.
func ListTaskRecordsByStatuses(ctx context.Context, statuses []string, taskType string, afterID uint, limit int) ([]TaskRecord, error) {
	if len(statuses) == 0 {
		return []TaskRecord{}, nil
	}
	query := db.WithContext(ctx).Model(&TaskRecord{}).Where("status IN ?", statuses)
	if taskType != "" {
		query = query.Where("type = ?", taskType)
	}
	if afterID > 0 {
		query = query.Where("id > ?", afterID)
	}
	if limit <= 0 {
		limit = 50
	}
	var records []TaskRecord
	err := query.Order("id ASC").Limit(limit).Find(&records).Error
	return records, err
}

// CountTaskRecordsByStatuses counts records matching a batch operation filter,
// optionally including only rows after a cursor.
func CountTaskRecordsByStatuses(ctx context.Context, statuses []string, taskType string, afterID uint) (int64, error) {
	if len(statuses) == 0 {
		return 0, nil
	}
	query := db.WithContext(ctx).Model(&TaskRecord{}).Where("status IN ?", statuses)
	if taskType != "" {
		query = query.Where("type = ?", taskType)
	}
	if afterID > 0 {
		query = query.Where("id > ?", afterID)
	}
	var count int64
	err := query.Count(&count).Error
	return count, err
}

// ListQueuedTaskRecords returns every task that is queued for execution,
// including tasks requeued after an interrupted run, oldest first.
func ListQueuedTaskRecords(ctx context.Context) ([]TaskRecord, error) {
	var records []TaskRecord
	err := db.WithContext(ctx).
		Where("status = ?", taskstatus.Queued.String()).
		Order("created_at ASC").
		Find(&records).Error
	return records, err
}

// HasUnfinishedTasks reports whether any task is queued or running.
func HasUnfinishedTasks(ctx context.Context) (bool, error) {
	var count int64
	err := db.WithContext(ctx).Model(&TaskRecord{}).
		Where("status IN ?", []string{taskstatus.Queued.String(), taskstatus.Running.String()}).
		Count(&count).Error
	return count > 0, err
}

func DeleteTaskRecord(ctx context.Context, taskID string) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Unscoped().Where("task_id = ?", taskID).Delete(&TaskItemMetadata{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("task_id = ?", taskID).Delete(&TaskItemRecord{}).Error; err != nil {
			return err
		}
		return tx.Unscoped().Where("task_id = ?", taskID).Delete(&TaskRecord{}).Error
	})
}

// MoveTaskRecordToTrash soft-deletes a task while keeping its items and
// metadata so it can be restored later.
func MoveTaskRecordToTrash(ctx context.Context, taskID string) error {
	result := db.WithContext(ctx).Where("task_id = ?", taskID).Delete(&TaskRecord{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// GetTrashTaskRecord returns a soft-deleted task record.
func GetTrashTaskRecord(ctx context.Context, taskID string) (*TaskRecord, error) {
	var record TaskRecord
	if err := db.WithContext(ctx).Unscoped().
		Where("task_id = ? AND deleted_at IS NOT NULL", taskID).
		First(&record).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

// RestoreTaskRecord moves a soft-deleted task back to the active list.
func RestoreTaskRecord(ctx context.Context, taskID string) error {
	result := db.WithContext(ctx).Unscoped().Model(&TaskRecord{}).
		Where("task_id = ? AND deleted_at IS NOT NULL", taskID).
		Update("deleted_at", nil)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// TrashTaskCounts groups soft-deleted tasks by their original status.
type TrashTaskCounts struct {
	All       int64
	Completed int64
	Partial   int64
	Failed    int64
	Cancelled int64
}

// ListTrashTaskRecords returns soft-deleted task records, newest deletion first.
// status filters by the original task status when non-empty.
func ListTrashTaskRecords(ctx context.Context, status string, limit, offset int) ([]TaskRecord, int64, error) {
	query := db.WithContext(ctx).Unscoped().Model(&TaskRecord{}).Where("deleted_at IS NOT NULL")
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > MaxTaskListLimit {
		limit = MaxTaskListLimit
	}
	if offset < 0 {
		offset = 0
	}
	var records []TaskRecord
	err := query.Order("deleted_at DESC, id DESC").Limit(limit).Offset(offset).Find(&records).Error
	return records, total, err
}

// CountTrashTaskRecords returns the number of soft-deleted tasks in total and
// per original status.
func CountTrashTaskRecords(ctx context.Context) (TrashTaskCounts, error) {
	var counts TrashTaskCounts
	var rows []struct {
		Status string
		Count  int64
	}
	if err := db.WithContext(ctx).Unscoped().Model(&TaskRecord{}).
		Select("status, COUNT(*) AS count").
		Where("deleted_at IS NOT NULL").
		Group("status").
		Scan(&rows).Error; err != nil {
		return counts, err
	}
	for _, row := range rows {
		counts.All += row.Count
		switch row.Status {
		case taskstatus.Completed.String():
			counts.Completed = row.Count
		case taskstatus.Partial.String():
			counts.Partial = row.Count
		case taskstatus.Failed.String():
			counts.Failed = row.Count
		case taskstatus.Cancelled.String():
			counts.Cancelled = row.Count
		}
	}
	return counts, nil
}

// ListAllTrashTaskRecords returns every soft-deleted task record for cleanup.
func ListAllTrashTaskRecords(ctx context.Context) ([]TaskRecord, error) {
	var records []TaskRecord
	err := db.WithContext(ctx).Unscoped().
		Where("deleted_at IS NOT NULL").
		Order("id ASC").
		Find(&records).Error
	return records, err
}

// ClearTrashTaskRecords permanently removes every task in the recycle bin.
func ClearTrashTaskRecords(ctx context.Context) (int64, error) {
	var deleted int64
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Unscoped().
			Where("task_id IN (?)", tx.Unscoped().Model(&TaskRecord{}).Select("task_id").Where("deleted_at IS NOT NULL")).
			Delete(&TaskItemMetadata{}).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().
			Where("task_id IN (?)", tx.Unscoped().Model(&TaskRecord{}).Select("task_id").Where("deleted_at IS NOT NULL")).
			Delete(&TaskItemRecord{}).Error; err != nil {
			return err
		}
		result := tx.Unscoped().Where("deleted_at IS NOT NULL").Delete(&TaskRecord{})
		if result.Error != nil {
			return result.Error
		}
		deleted = result.RowsAffected
		return nil
	})
	return deleted, err
}

// HasActiveRetryTask reports whether originalTaskID already has a queued,
// running, or paused retry child task.
func HasActiveRetryTask(ctx context.Context, originalTaskID string) (bool, error) {
	var count int64
	err := db.WithContext(ctx).Model(&TaskRecord{}).
		Where("retry_of_task_id = ? AND status IN ?", originalTaskID, []string{
			taskstatus.Queued.String(),
			taskstatus.Running.String(),
			taskstatus.Paused.String(),
		}).
		Count(&count).Error
	return count > 0, err
}

// ListActiveTaskRecords returns queued and running task records.
func ListActiveTaskRecords(ctx context.Context) ([]TaskRecord, error) {
	var records []TaskRecord
	err := db.WithContext(ctx).
		Where("status IN ?", []string{taskstatus.Queued.String(), taskstatus.Running.String()}).
		Order("id ASC").
		Find(&records).Error
	return records, err
}

// ListPausedTaskRecordsByReason returns paused records for a pause reason.
func ListPausedTaskRecordsByReason(ctx context.Context, reason string) ([]TaskRecord, error) {
	var records []TaskRecord
	query := db.WithContext(ctx).Where("status = ?", taskstatus.Paused.String())
	if reason != "" {
		query = query.Where("pause_by = ?", reason)
	}
	err := query.Order("id ASC").Find(&records).Error
	return records, err
}

// PauseActiveTaskRecords marks queued and running records as paused in bulk.
// It is used at startup when the persisted global pause flag is still on.
func PauseActiveTaskRecords(ctx context.Context, reason string) (int64, error) {
	result := db.WithContext(ctx).Model(&TaskRecord{}).
		Where("status IN ?", []string{taskstatus.Queued.String(), taskstatus.Running.String()}).
		Updates(map[string]any{
			"status":      taskstatus.Paused.String(),
			"pause_by":    reason,
			"error":       "",
			"started_at":  nil,
			"finished_at": nil,
		})
	return result.RowsAffected, result.Error
}

func replaceTaskItems(tx *gorm.DB, taskID string, items []TaskItemRecord) error {
	if err := tx.Unscoped().Where("task_id = ?", taskID).Delete(&TaskItemRecord{}).Error; err != nil {
		return err
	}
	for i := range items {
		items[i].TaskID = taskID
	}
	return tx.CreateInBatches(items, 100).Error
}

// CountTaskItems returns the total number of persisted task_items rows per
// task. Tasks without any rows are absent from the map.
func CountTaskItems(ctx context.Context, taskIDs []string) (map[string]int, error) {
	counts := make(map[string]int, len(taskIDs))
	if len(taskIDs) == 0 {
		return counts, nil
	}
	var rows []struct {
		TaskID string
		Count  int
	}
	err := db.WithContext(ctx).Model(&TaskItemRecord{}).
		Select("task_id, COUNT(*) AS count").
		Where("task_id IN ?", taskIDs).
		Group("task_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.TaskID] = row.Count
	}
	return counts, nil
}

func CountFailedTaskItems(ctx context.Context, taskIDs []string) (map[string]int, error) {
	counts := make(map[string]int, len(taskIDs))
	if len(taskIDs) == 0 {
		return counts, nil
	}
	var rows []struct {
		TaskID string
		Count  int
	}
	err := db.WithContext(ctx).Model(&TaskItemRecord{}).
		Select("task_id, COUNT(*) AS count").
		Where("task_id IN ? AND status = ?", taskIDs, taskstatus.Failed.String()).
		Group("task_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.TaskID] = row.Count
	}
	return counts, nil
}

func ListTaskItems(ctx context.Context, taskID string) ([]TaskItemRecord, error) {
	var items []TaskItemRecord
	if err := db.WithContext(ctx).Where("task_id = ?", taskID).Order("id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ListFailedTaskItems returns failed items for the given task IDs, capped per
// task so a large batch cannot blow up a list response.
func ListFailedTaskItems(ctx context.Context, taskIDs []string, perTask int) (map[string][]TaskItemRecord, error) {
	out := make(map[string][]TaskItemRecord, len(taskIDs))
	if len(taskIDs) == 0 {
		return out, nil
	}
	if perTask <= 0 {
		perTask = 20
	}
	// Cap rows per task in SQL so a task with a large number of failures
	// cannot make every list request load all of them.
	const query = `
SELECT * FROM (
	SELECT task_items.*, ROW_NUMBER() OVER (PARTITION BY task_id ORDER BY id) AS row_num
	FROM task_items
	WHERE task_id IN ? AND status = ?
) WHERE row_num <= ?`
	var items []TaskItemRecord
	if err := db.WithContext(ctx).Raw(query, taskIDs, taskstatus.Failed.String(), perTask).Scan(&items).Error; err != nil {
		return nil, err
	}
	for _, item := range items {
		group := out[item.TaskID]
		if len(group) >= perTask {
			continue
		}
		out[item.TaskID] = append(group, item)
	}
	return out, nil
}

// MarkInterruptedTaskRecords requeues tasks that were running when the
// process stopped so they can be rebuilt from their persisted parameters.
func MarkInterruptedTaskRecords(ctx context.Context) error {
	return db.WithContext(ctx).Model(&TaskRecord{}).
		Where("status = ?", taskstatus.Running.String()).
		Updates(map[string]any{
			"status":      taskstatus.Queued.String(),
			"error":       "",
			"started_at":  nil,
			"finished_at": nil,
		}).Error
}
