package database

import (
	"strings"

	"gorm.io/gorm"

	"github.com/krau/SaveAny-Bot/pkg/enums/taskstatus"
)

// Failure reason codes derived for failed or partial tasks. They are computed
// on read from the task record and its task_items rows; nothing is persisted.
const (
	// FailReasonNoItems marks a failed task without any task_items rows, so it
	// cannot be retried (usually left over from an incomplete recovery).
	FailReasonNoItems = "no_items"
	// FailReasonPathExists marks a task that failed because the destination
	// path already exists.
	FailReasonPathExists = "path_exists"
	// FailReasonInterrupted marks a task whose transfer was aborted by a
	// canceled context or a closed connection.
	FailReasonInterrupted = "interrupted"
	// FailReasonOther covers every remaining failure.
	FailReasonOther = "other"
)

// failureErrorRules matches the task error text to a failure reason, in
// priority order. Keywords are lowercase; matching is case-insensitive.
var failureErrorRules = []struct {
	reason   string
	keywords []string
}{
	{
		reason:   FailReasonPathExists,
		keywords: []string{"storage path already exists"},
	},
	{
		reason: FailReasonInterrupted,
		keywords: []string{
			"context canceled",
			"client closed",
			"dc closed",
			"context deadline exceeded",
		},
	},
}

func IsValidFailReason(reason string) bool {
	switch reason {
	case FailReasonNoItems, FailReasonPathExists, FailReasonInterrupted, FailReasonOther:
		return true
	default:
		return false
	}
}

func isFailureStatus(status string) bool {
	switch taskstatus.Status(status) {
	case taskstatus.Failed, taskstatus.Partial:
		return true
	default:
		return false
	}
}

// ClassifyFailureReason returns the display category for a failed or partial
// task. hasItems reports whether the task has persisted task_items rows.
// Other statuses return an empty string.
func ClassifyFailureReason(status, errMsg string, hasItems bool) string {
	if !isFailureStatus(status) {
		return ""
	}
	if !hasItems {
		return FailReasonNoItems
	}
	lowered := strings.ToLower(errMsg)
	for _, rule := range failureErrorRules {
		for _, keyword := range rule.keywords {
			if strings.Contains(lowered, keyword) {
				return rule.reason
			}
		}
	}
	return FailReasonOther
}

// failureReasonItemExists is the SQL mirror of the "task has task_items rows"
// half of ClassifyFailureReason.
const failureReasonItemExists = "EXISTS (SELECT 1 FROM task_items WHERE task_items.task_id = task_records.task_id)"

// applyFailureReasonFilter restricts a task_records query to failed/partial
// tasks whose classified failure reason equals reason. It must stay in sync
// with ClassifyFailureReason.
func applyFailureReasonFilter(query *gorm.DB, reason string) *gorm.DB {
	query = query.Where("status IN ?", []string{taskstatus.Failed.String(), taskstatus.Partial.String()})
	switch reason {
	case FailReasonNoItems:
		return query.Where("NOT " + failureReasonItemExists)
	case FailReasonPathExists:
		cond := failureReasonErrorCondition(failureErrorRules[0])
		return query.Where(failureReasonItemExists).Where(cond.clause, cond.args...)
	case FailReasonInterrupted:
		cond := failureReasonErrorCondition(failureErrorRules[1])
		return query.Where(failureReasonItemExists).Where(cond.clause, cond.args...)
	case FailReasonOther:
		first := failureReasonErrorCondition(failureErrorRules[0])
		second := failureReasonErrorCondition(failureErrorRules[1])
		clause := "NOT (" + first.clause + " OR " + second.clause + ")"
		args := append(append([]any{}, first.args...), second.args...)
		return query.Where(failureReasonItemExists).Where(clause, args...)
	default:
		return query
	}
}

type failureReasonCondition struct {
	clause string
	args   []any
}

func failureReasonErrorCondition(rule struct {
	reason   string
	keywords []string
}) failureReasonCondition {
	parts := make([]string, 0, len(rule.keywords))
	args := make([]any, 0, len(rule.keywords))
	for _, keyword := range rule.keywords {
		parts = append(parts, "LOWER(COALESCE(error, '')) LIKE ?")
		args = append(args, "%"+keyword+"%")
	}
	return failureReasonCondition{
		clause: "(" + strings.Join(parts, " OR ") + ")",
		args:   args,
	}
}
