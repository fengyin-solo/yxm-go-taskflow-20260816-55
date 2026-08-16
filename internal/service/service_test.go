package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/example/taskflow/internal/model"
	"github.com/example/taskflow/internal/store"
	"github.com/example/taskflow/internal/validator"
)

// fixedNow gives tests a deterministic clock.
func fixedNow() time.Time {
	return time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
}

// newTestServices wires real in-memory stores with a fixed clock.
func newTestServices(t *testing.T) (*TaskService, *ProjectService) {
	t.Helper()
	taskStore, err := store.NewMemoryTaskStore()
	if err != nil {
		t.Fatalf("task store: %v", err)
	}
	projectStore, err := store.NewMemoryProjectStore()
	if err != nil {
		t.Fatalf("project store: %v", err)
	}
	t.Cleanup(func() {
		_ = taskStore.Close()
		_ = projectStore.Close()
	})

	now := func() time.Time { return fixedNow() }
	taskSvc := NewTaskService(taskStore, projectStore, now)
	projectSvc := NewProjectService(projectStore, taskStore, now)
	return taskSvc, projectSvc
}

// seedProject creates a project and returns its ID.
func seedProject(t *testing.T, svc *ProjectService) string {
	t.Helper()
	p, err := svc.Create(context.Background(), &validator.CreateProjectRequest{Name: "Seed"})
	if err != nil {
		t.Fatalf("seed project: %v", err)
	}
	return p.ID
}

func TestCanTransition(t *testing.T) {
	cases := []struct {
		from, to model.TaskStatus
		want     bool
	}{
		{model.StatusTodo, model.StatusInProgress, true},
		{model.StatusTodo, model.StatusDone, true},
		{model.StatusBlocked, model.StatusDone, false},
		{model.StatusDone, model.StatusInProgress, true}, // reopen
		{model.StatusDone, model.StatusTodo, false},
		{model.StatusArchived, model.StatusTodo, true}, // restore
		{model.StatusArchived, model.StatusDone, false},
	}
	for _, c := range cases {
		if got := CanTransition(c.from, c.to); got != c.want {
			t.Errorf("CanTransition(%s -> %s) = %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func TestTaskCreateRequiresProject(t *testing.T) {
	taskSvc, _ := newTestServices(t)

	_, err := taskSvc.Create(context.Background(), &validator.CreateTaskRequest{
		ProjectID: "missing",
		Title:     "Orphan",
	})
	if !errors.Is(err, model.ErrInvalidInput) {
		t.Errorf("err = %v, want ErrInvalidInput", err)
	}
}

func TestTaskCreateValidation(t *testing.T) {
	taskSvc, projectSvc := newTestServices(t)
	pid := seedProject(t, projectSvc)

	_, err := taskSvc.Create(context.Background(), &validator.CreateTaskRequest{
		ProjectID: pid,
		Title:     "",
	})
	var verrs model.ValidationErrors
	if !errors.As(err, &verrs) {
		t.Errorf("err = %v, want ValidationErrors", err)
	}
}

func TestTaskCreateSuccess(t *testing.T) {
	taskSvc, projectSvc := newTestServices(t)
	pid := seedProject(t, projectSvc)

	task, err := taskSvc.Create(context.Background(), &validator.CreateTaskRequest{
		ProjectID: pid,
		Title:     "Write tests",
		Priority:  "high",
		Tags:      []string{"QA"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if task.ID == "" {
		t.Error("ID should be generated")
	}
	if task.Status != model.StatusTodo {
		t.Errorf("Status = %s, want todo", task.Status)
	}
	if task.Priority != model.PriorityHigh {
		t.Errorf("Priority = %v", task.Priority)
	}
	if !task.CreatedAt.Equal(fixedNow()) {
		t.Errorf("CreatedAt = %v", task.CreatedAt)
	}
	// Tags normalised to lower case.
	if len(task.Tags) != 1 || task.Tags[0] != "qa" {
		t.Errorf("Tags = %v", task.Tags)
	}
}

func TestTaskTransition(t *testing.T) {
	taskSvc, projectSvc := newTestServices(t)
	pid := seedProject(t, projectSvc)

	task, _ := taskSvc.Create(context.Background(), &validator.CreateTaskRequest{
		ProjectID: pid,
		Title:     "Flow",
	})

	// todo -> in_progress
	moved, err := taskSvc.Transition(context.Background(), task.ID, &validator.TransitionRequest{Status: "in_progress"})
	if err != nil {
		t.Fatalf("Transition: %v", err)
	}
	if moved.Status != model.StatusInProgress {
		t.Errorf("Status = %s", moved.Status)
	}

	// in_progress -> done sets CompletedAt
	done, err := taskSvc.Transition(context.Background(), task.ID, &validator.TransitionRequest{Status: "done"})
	if err != nil {
		t.Fatalf("Transition to done: %v", err)
	}
	if done.CompletedAt == nil {
		t.Error("CompletedAt should be set on done")
	}

	// Idempotent: done -> done is a no-op success.
	again, err := taskSvc.Transition(context.Background(), task.ID, &validator.TransitionRequest{Status: "done"})
	if err != nil {
		t.Errorf("idempotent transition: %v", err)
	}
	if again.Status != model.StatusDone {
		t.Errorf("Status = %s", again.Status)
	}
}

func TestTaskTransitionConflict(t *testing.T) {
	taskSvc, projectSvc := newTestServices(t)
	pid := seedProject(t, projectSvc)

	task, _ := taskSvc.Create(context.Background(), &validator.CreateTaskRequest{
		ProjectID: pid,
		Title:     "Blocked flow",
	})
	// todo -> blocked
	_, _ = taskSvc.Transition(context.Background(), task.ID, &validator.TransitionRequest{Status: "blocked"})

	// blocked -> done is not allowed.
	_, err := taskSvc.Transition(context.Background(), task.ID, &validator.TransitionRequest{Status: "done"})
	if !errors.Is(err, model.ErrConflict) {
		t.Errorf("err = %v, want ErrConflict", err)
	}
}

func TestTaskTransitionInvalidStatus(t *testing.T) {
	taskSvc, projectSvc := newTestServices(t)
	pid := seedProject(t, projectSvc)
	task, _ := taskSvc.Create(context.Background(), &validator.CreateTaskRequest{ProjectID: pid, Title: "X"})

	_, err := taskSvc.Transition(context.Background(), task.ID, &validator.TransitionRequest{Status: "bogus"})
	var verrs model.ValidationErrors
	if !errors.As(err, &verrs) {
		t.Errorf("err = %v, want ValidationErrors", err)
	}
}

func TestTaskUpdate(t *testing.T) {
	taskSvc, projectSvc := newTestServices(t)
	pid := seedProject(t, projectSvc)

	task, _ := taskSvc.Create(context.Background(), &validator.CreateTaskRequest{ProjectID: pid, Title: "Old"})

	newTitle := "New title"
	updated, err := taskSvc.Update(context.Background(), task.ID, &validator.UpdateTaskRequest{Title: &newTitle})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Title != "New title" {
		t.Errorf("Title = %q", updated.Title)
	}
	if !updated.UpdatedAt.Equal(fixedNow()) {
		t.Errorf("UpdatedAt = %v", updated.UpdatedAt)
	}
}

func TestTaskUpdateMissing(t *testing.T) {
	taskSvc, _ := newTestServices(t)
	title := "x"
	_, err := taskSvc.Update(context.Background(), "ghost", &validator.UpdateTaskRequest{Title: &title})
	if !errors.Is(err, model.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestTaskDelete(t *testing.T) {
	taskSvc, projectSvc := newTestServices(t)
	pid := seedProject(t, projectSvc)
	task, _ := taskSvc.Create(context.Background(), &validator.CreateTaskRequest{ProjectID: pid, Title: "Doomed"})

	if err := taskSvc.Delete(context.Background(), task.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := taskSvc.Get(context.Background(), task.ID); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("after delete err = %v", err)
	}
}

func TestTaskListAndCount(t *testing.T) {
	taskSvc, projectSvc := newTestServices(t)
	pid := seedProject(t, projectSvc)

	for _, title := range []string{"A", "B", "C"} {
		_, err := taskSvc.Create(context.Background(), &validator.CreateTaskRequest{ProjectID: pid, Title: title})
		if err != nil {
			t.Fatalf("Create %s: %v", title, err)
		}
	}

	tasks, err := taskSvc.List(context.Background(), model.TaskFilter{ProjectID: pid})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(tasks) != 3 {
		t.Errorf("len = %d", len(tasks))
	}

	n, err := taskSvc.Count(context.Background(), model.TaskFilter{ProjectID: pid})
	if err != nil {
		t.Fatalf("Count: %v", err)
	}
	if n != 3 {
		t.Errorf("Count = %d", n)
	}
}

func TestTaskStats(t *testing.T) {
	taskSvc, projectSvc := newTestServices(t)
	pid := seedProject(t, projectSvc)

	task, _ := taskSvc.Create(context.Background(), &validator.CreateTaskRequest{ProjectID: pid, Title: "S"})
	_, _ = taskSvc.Transition(context.Background(), task.ID, &validator.TransitionRequest{Status: "done"})

	stats, err := taskSvc.Stats(context.Background())
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.Total != 1 || stats.Completed != 1 {
		t.Errorf("stats = %+v", stats)
	}
}

func TestProjectCreateValidation(t *testing.T) {
	_, projectSvc := newTestServices(t)
	_, err := projectSvc.Create(context.Background(), &validator.CreateProjectRequest{Name: ""})
	var verrs model.ValidationErrors
	if !errors.As(err, &verrs) {
		t.Errorf("err = %v, want ValidationErrors", err)
	}
}

func TestProjectDeleteBlockedByTasks(t *testing.T) {
	taskSvc, projectSvc := newTestServices(t)
	pid := seedProject(t, projectSvc)

	_, _ = taskSvc.Create(context.Background(), &validator.CreateTaskRequest{ProjectID: pid, Title: "Keeper"})

	err := projectSvc.Delete(context.Background(), pid)
	if !errors.Is(err, model.ErrConflict) {
		t.Errorf("err = %v, want ErrConflict", err)
	}
}

func TestProjectDeleteWhenEmpty(t *testing.T) {
	_, projectSvc := newTestServices(t)
	pid := seedProject(t, projectSvc)

	if err := projectSvc.Delete(context.Background(), pid); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := projectSvc.Get(context.Background(), pid); !errors.Is(err, model.ErrNotFound) {
		t.Errorf("after delete err = %v", err)
	}
}

func TestProjectUpdate(t *testing.T) {
	_, projectSvc := newTestServices(t)
	pid := seedProject(t, projectSvc)

	newName := "Renamed"
	updated, err := projectSvc.Update(context.Background(), pid, &validator.UpdateProjectRequest{Name: &newName})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Name != "Renamed" {
		t.Errorf("Name = %q", updated.Name)
	}
}

func TestNewIDUnique(t *testing.T) {
	seen := make(map[string]struct{})
	for i := 0; i < 1000; i++ {
		id := NewID()
		if len(id) != 32 {
			t.Fatalf("ID length = %d, want 32", len(id))
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate ID generated: %s", id)
		}
		seen[id] = struct{}{}
	}
}
