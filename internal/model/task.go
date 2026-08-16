// Package model defines the core domain entities for the taskflow service.
//
// The model package is deliberately kept free of business logic and storage
// concerns. It only describes the data shapes that flow between the HTTP
// layer, the service layer and the persistence layer. Keeping the entities
// here makes it easy for every other package to share a single source of
// truth for field names, JSON tags and validation constraints.
package model

import (
	"strings"
	"time"
)

// TaskStatus represents the lifecycle state of a task.
type TaskStatus string

// The set of valid task statuses. A task always starts in StatusTodo and can
// only move forward through the defined transitions, which are enforced by the
// service layer rather than the model itself.
const (
	StatusTodo       TaskStatus = "todo"
	StatusInProgress TaskStatus = "in_progress"
	StatusBlocked    TaskStatus = "blocked"
	StatusDone       TaskStatus = "done"
	StatusArchived   TaskStatus = "archived"
)

// Valid reports whether the status is one of the known values.
func (s TaskStatus) Valid() bool {
	switch s {
	case StatusTodo, StatusInProgress, StatusBlocked, StatusDone, StatusArchived:
		return true
	}
	return false
}

// String implements fmt.Stringer so statuses print cleanly in logs.
func (s TaskStatus) String() string {
	return string(s)
}

// TaskPriority captures how urgent a task is relative to others.
type TaskPriority int

// Priority levels. Higher numeric value means more urgent. The ordering is
// used by the store when sorting tasks by priority.
const (
	PriorityLow    TaskPriority = 1
	PriorityMedium TaskPriority = 2
	PriorityHigh   TaskPriority = 3
	PriorityUrgent TaskPriority = 4
)

// Valid reports whether the priority falls within the supported range.
func (p TaskPriority) Valid() bool {
	return p >= PriorityLow && p <= PriorityUrgent
}

// String returns a human readable label for the priority.
func (p TaskPriority) String() string {
	switch p {
	case PriorityLow:
		return "low"
	case PriorityMedium:
		return "medium"
	case PriorityHigh:
		return "high"
	case PriorityUrgent:
		return "urgent"
	default:
		return "unknown"
	}
}

// ParsePriority converts a textual priority into the enum value. The lookup is
// case-insensitive and returns false when the text is not recognised.
func ParsePriority(text string) (TaskPriority, bool) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "low":
		return PriorityLow, true
	case "medium", "med":
		return PriorityMedium, true
	case "high":
		return PriorityHigh, true
	case "urgent", "critical":
		return PriorityUrgent, true
	}
	return 0, false
}

// Task is the central unit of work tracked by the service.
//
// All timestamp fields are stored in UTC. The JSON tags are stable because
// external clients depend on them; changing a tag is a breaking API change.
type Task struct {
	ID          string       `json:"id"`
	ProjectID   string       `json:"project_id"`
	Title       string       `json:"title"`
	Description string       `json:"description,omitempty"`
	Status      TaskStatus   `json:"status"`
	Priority    TaskPriority `json:"priority"`
	Tags        []string     `json:"tags,omitempty"`
	AssigneeID  string       `json:"assignee_id,omitempty"`
	DueAt       *time.Time   `json:"due_at,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
	CompletedAt *time.Time   `json:"completed_at,omitempty"`
}

// Clone returns a deep copy of the task. The store hands out clones so callers
// can never mutate internal state by holding onto a returned pointer.
func (t *Task) Clone() *Task {
	if t == nil {
		return nil
	}
	cp := *t
	if t.Tags != nil {
		cp.Tags = make([]string, len(t.Tags))
		copy(cp.Tags, t.Tags)
	}
	if t.DueAt != nil {
		due := *t.DueAt
		cp.DueAt = &due
	}
	if t.CompletedAt != nil {
		done := *t.CompletedAt
		cp.CompletedAt = &done
	}
	return &cp
}

// IsTerminal reports whether the task has reached a state where no further
// work is expected. Archived and done tasks are both considered terminal.
func (t *Task) IsTerminal() bool {
	return t.Status == StatusDone || t.Status == StatusArchived
}

// IsOverdue reports whether the task has a due date in the past and has not
// been completed. Tasks without a due date are never overdue.
func (t *Task) IsOverdue(now time.Time) bool {
	if t.DueAt == nil || t.IsTerminal() {
		return false
	}
	return now.After(*t.DueAt)
}

// Normalize cleans up user supplied text fields. It trims whitespace, removes
// empty tags and de-duplicates tags while preserving first-seen order.
func (t *Task) Normalize() {
	t.Title = strings.TrimSpace(t.Title)
	t.Description = strings.TrimSpace(t.Description)
	t.AssigneeID = strings.TrimSpace(t.AssigneeID)
	t.ProjectID = strings.TrimSpace(t.ProjectID)

	if len(t.Tags) == 0 {
		t.Tags = nil
		return
	}
	seen := make(map[string]struct{}, len(t.Tags))
	cleaned := make([]string, 0, len(t.Tags))
	for _, raw := range t.Tags {
		tag := strings.ToLower(strings.TrimSpace(raw))
		if tag == "" {
			continue
		}
		if _, dup := seen[tag]; dup {
			continue
		}
		seen[tag] = struct{}{}
		cleaned = append(cleaned, tag)
	}
	if len(cleaned) == 0 {
		t.Tags = nil
		return
	}
	t.Tags = cleaned
}

// TaskFilter describes the optional constraints applied when listing tasks.
// A zero value filter matches every task.
type TaskFilter struct {
	ProjectID  string
	Status     TaskStatus
	Priority   TaskPriority
	AssigneeID string
	Tag        string
	Query      string
	Overdue    bool
}

// Matches reports whether the given task satisfies every constraint that is
// set on the filter. Empty constraints are ignored.
func (f *TaskFilter) Matches(t *Task, now time.Time) bool {
	if f.ProjectID != "" && t.ProjectID != f.ProjectID {
		return false
	}
	if f.Status != "" && t.Status != f.Status {
		return false
	}
	if f.Priority != 0 && t.Priority != f.Priority {
		return false
	}
	if f.AssigneeID != "" && t.AssigneeID != f.AssigneeID {
		return false
	}
	if f.Tag != "" && !containsTag(t.Tags, f.Tag) {
		return false
	}
	if f.Query != "" && !matchesQuery(t, f.Query) {
		return false
	}
	if f.Overdue && !t.IsOverdue(now) {
		return false
	}
	return true
}

// containsTag reports whether the tag slice contains the wanted value. The
// comparison is case-insensitive because tags are normalised to lower case.
func containsTag(tags []string, want string) bool {
	want = strings.ToLower(want)
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}

// matchesQuery performs a simple substring search across the title and
// description. It is intentionally naive to keep the dependency footprint at
// zero; a full text engine can be swapped in behind the store interface later.
func matchesQuery(t *Task, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	if strings.Contains(strings.ToLower(t.Title), q) {
		return true
	}
	return strings.Contains(strings.ToLower(t.Description), q)
}

// TaskStats summarises the current state of a collection of tasks. It is
// returned by the statistics endpoint and computed by the service layer.
type TaskStats struct {
	Total         int            `json:"total"`
	ByStatus      map[string]int `json:"by_status"`
	ByPriority    map[string]int `json:"by_priority"`
	Overdue       int            `json:"overdue"`
	Completed     int            `json:"completed"`
	CompletionPct float64        `json:"completion_pct"`
}

// NewTaskStats builds an empty stats container with initialised maps so the
// JSON output always contains the nested objects even when there are no tasks.
func NewTaskStats() *TaskStats {
	return &TaskStats{
		ByStatus:   make(map[string]int),
		ByPriority: make(map[string]int),
	}
}
