package model

import (
	"testing"
	"time"
)

func TestTaskStatusValid(t *testing.T) {
	valid := []TaskStatus{StatusTodo, StatusInProgress, StatusBlocked, StatusDone, StatusArchived}
	for _, s := range valid {
		if !s.Valid() {
			t.Errorf("status %q should be valid", s)
		}
	}
	if TaskStatus("bogus").Valid() {
		t.Error("bogus status should be invalid")
	}
	if TaskStatus("").Valid() {
		t.Error("empty status should be invalid")
	}
}

func TestParsePriority(t *testing.T) {
	cases := []struct {
		input string
		want  TaskPriority
		ok    bool
	}{
		{"low", PriorityLow, true},
		{"MEDIUM", PriorityMedium, true},
		{"med", PriorityMedium, true},
		{"high", PriorityHigh, true},
		{"urgent", PriorityUrgent, true},
		{"critical", PriorityUrgent, true},
		{" high ", PriorityHigh, true},
		{"nope", 0, false},
		{"", 0, false},
	}
	for _, c := range cases {
		got, ok := ParsePriority(c.input)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("ParsePriority(%q) = (%v, %v), want (%v, %v)", c.input, got, ok, c.want, c.ok)
		}
	}
}

func TestPriorityString(t *testing.T) {
	if PriorityLow.String() != "low" {
		t.Errorf("PriorityLow.String() = %q", PriorityLow.String())
	}
	if TaskPriority(99).String() != "unknown" {
		t.Errorf("TaskPriority(99).String() = %q", TaskPriority(99).String())
	}
}

func TestTaskCloneIsDeep(t *testing.T) {
	due := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	done := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	orig := &Task{
		ID:          "t1",
		Title:       "original",
		Tags:        []string{"a", "b"},
		DueAt:       &due,
		CompletedAt: &done,
	}

	cp := orig.Clone()
	cp.Title = "changed"
	cp.Tags[0] = "mutated"
	*cp.DueAt = time.Time{}
	*cp.CompletedAt = time.Time{}

	if orig.Title != "original" {
		t.Error("clone leaked Title mutation")
	}
	if orig.Tags[0] != "a" {
		t.Error("clone leaked Tags mutation")
	}
	if !orig.DueAt.Equal(due) {
		t.Error("clone leaked DueAt mutation")
	}
	if !orig.CompletedAt.Equal(done) {
		t.Error("clone leaked CompletedAt mutation")
	}

	var nilTask *Task
	if nilTask.Clone() != nil {
		t.Error("Clone of nil should be nil")
	}
}

func TestTaskIsOverdue(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	past := now.Add(-24 * time.Hour)
	future := now.Add(24 * time.Hour)

	cases := []struct {
		name string
		task Task
		want bool
	}{
		{"no due date", Task{Status: StatusTodo}, false},
		{"due in future", Task{Status: StatusTodo, DueAt: &future}, false},
		{"due in past, open", Task{Status: StatusInProgress, DueAt: &past}, true},
		{"due in past, done", Task{Status: StatusDone, DueAt: &past}, false},
		{"due in past, archived", Task{Status: StatusArchived, DueAt: &past}, false},
	}
	for _, c := range cases {
		if got := c.task.IsOverdue(now); got != c.want {
			t.Errorf("%s: IsOverdue = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestTaskNormalize(t *testing.T) {
	task := &Task{
		Title:       "  padded title  ",
		Description: " desc ",
		AssigneeID:  " user1 ",
		ProjectID:   " p1 ",
		Tags:        []string{"Alpha", " beta ", "", "alpha", "ALPHA"},
	}
	task.Normalize()

	if task.Title != "padded title" {
		t.Errorf("Title = %q", task.Title)
	}
	if task.Description != "desc" {
		t.Errorf("Description = %q", task.Description)
	}
	if task.AssigneeID != "user1" {
		t.Errorf("AssigneeID = %q", task.AssigneeID)
	}
	if task.ProjectID != "p1" {
		t.Errorf("ProjectID = %q", task.ProjectID)
	}
	want := []string{"alpha", "beta"}
	if len(task.Tags) != len(want) {
		t.Fatalf("Tags = %v, want %v", task.Tags, want)
	}
	for i := range want {
		if task.Tags[i] != want[i] {
			t.Errorf("Tags[%d] = %q, want %q", i, task.Tags[i], want[i])
		}
	}

	// All-empty tags collapse to nil.
	task2 := &Task{Tags: []string{"", "  "}}
	task2.Normalize()
	if task2.Tags != nil {
		t.Errorf("empty tags should collapse to nil, got %v", task2.Tags)
	}
}

func TestTaskFilterMatches(t *testing.T) {
	now := time.Now().UTC()
	past := now.Add(-time.Hour)
	task := &Task{
		ID:         "t1",
		ProjectID:  "p1",
		Title:      "Fix Login Bug",
		Status:     StatusInProgress,
		Priority:   PriorityHigh,
		AssigneeID: "alice",
		Tags:       []string{"backend", "auth"},
		DueAt:      &past,
	}

	cases := []struct {
		name   string
		filter TaskFilter
		want   bool
	}{
		{"empty filter", TaskFilter{}, true},
		{"project match", TaskFilter{ProjectID: "p1"}, true},
		{"project mismatch", TaskFilter{ProjectID: "p2"}, false},
		{"status match", TaskFilter{Status: StatusInProgress}, true},
		{"status mismatch", TaskFilter{Status: StatusDone}, false},
		{"priority match", TaskFilter{Priority: PriorityHigh}, true},
		{"priority mismatch", TaskFilter{Priority: PriorityLow}, false},
		{"assignee match", TaskFilter{AssigneeID: "alice"}, true},
		{"assignee mismatch", TaskFilter{AssigneeID: "bob"}, false},
		{"tag match", TaskFilter{Tag: "backend"}, true},
		{"tag case-insensitive", TaskFilter{Tag: "AUTH"}, true},
		{"tag mismatch", TaskFilter{Tag: "frontend"}, false},
		{"query in title", TaskFilter{Query: "login"}, true},
		{"query miss", TaskFilter{Query: "database"}, false},
		{"overdue true", TaskFilter{Overdue: true}, true},
	}
	for _, c := range cases {
		if got := c.filter.Matches(task, now); got != c.want {
			t.Errorf("%s: Matches = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestTaskStatsInit(t *testing.T) {
	stats := NewTaskStats()
	if stats.ByStatus == nil || stats.ByPriority == nil {
		t.Error("NewTaskStats must initialise maps")
	}
}
