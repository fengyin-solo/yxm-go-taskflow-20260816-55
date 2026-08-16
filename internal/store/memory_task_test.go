package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/example/taskflow/internal/model"
)

func newTestTaskStore(t *testing.T) *MemoryTaskStore {
	t.Helper()
	s, err := NewMemoryTaskStore()
	if err != nil {
		t.Fatalf("NewMemoryTaskStore: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func sampleTask(id string) *model.Task {
	return &model.Task{
		ID:        id,
		ProjectID: "p1",
		Title:     "Task " + id,
		Status:    model.StatusTodo,
		Priority:  model.PriorityMedium,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
}

func TestTaskCreateAndGet(t *testing.T) {
	s := newTestTaskStore(t)
	ctx := context.Background()

	task := sampleTask("t1")
	if err := s.Create(ctx, task); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := s.Get(ctx, "t1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Title != "Task t1" {
		t.Errorf("Title = %q", got.Title)
	}
}

func TestTaskCreateDuplicate(t *testing.T) {
	s := newTestTaskStore(t)
	ctx := context.Background()

	if err := s.Create(ctx, sampleTask("t1")); err != nil {
		t.Fatalf("first Create: %v", err)
	}
	if err := s.Create(ctx, sampleTask("t1")); err != model.ErrAlreadyExists {
		t.Errorf("duplicate Create err = %v, want ErrAlreadyExists", err)
	}
}

func TestTaskCreateInvalid(t *testing.T) {
	s := newTestTaskStore(t)
	ctx := context.Background()

	if err := s.Create(ctx, nil); err != model.ErrInvalidInput {
		t.Errorf("nil task err = %v", err)
	}
	if err := s.Create(ctx, &model.Task{}); err != model.ErrInvalidInput {
		t.Errorf("empty id err = %v", err)
	}
}

func TestTaskGetMissing(t *testing.T) {
	s := newTestTaskStore(t)
	if _, err := s.Get(context.Background(), "nope"); err != model.ErrNotFound {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestTaskGetReturnsCopy(t *testing.T) {
	s := newTestTaskStore(t)
	ctx := context.Background()
	_ = s.Create(ctx, sampleTask("t1"))

	got, _ := s.Get(ctx, "t1")
	got.Title = "mutated"

	again, _ := s.Get(ctx, "t1")
	if again.Title != "Task t1" {
		t.Error("Get must return a copy; store state was mutated")
	}
}

func TestTaskUpdate(t *testing.T) {
	s := newTestTaskStore(t)
	ctx := context.Background()
	_ = s.Create(ctx, sampleTask("t1"))

	updated := sampleTask("t1")
	updated.Title = "Updated"
	if err := s.Update(ctx, updated); err != nil {
		t.Fatalf("Update: %v", err)
	}

	got, _ := s.Get(ctx, "t1")
	if got.Title != "Updated" {
		t.Errorf("Title = %q", got.Title)
	}
}

func TestTaskUpdateMissing(t *testing.T) {
	s := newTestTaskStore(t)
	if err := s.Update(context.Background(), sampleTask("ghost")); err != model.ErrNotFound {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestTaskDelete(t *testing.T) {
	s := newTestTaskStore(t)
	ctx := context.Background()
	_ = s.Create(ctx, sampleTask("t1"))

	if err := s.Delete(ctx, "t1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := s.Get(ctx, "t1"); err != model.ErrNotFound {
		t.Errorf("after delete err = %v", err)
	}
	if err := s.Delete(ctx, "t1"); err != model.ErrNotFound {
		t.Errorf("double delete err = %v", err)
	}
}

func TestTaskListSortedByCreatedDesc(t *testing.T) {
	s := newTestTaskStore(t)
	ctx := context.Background()

	base := time.Now().UTC()
	for i, id := range []string{"a", "b", "c"} {
		task := sampleTask(id)
		task.CreatedAt = base.Add(time.Duration(i) * time.Minute)
		_ = s.Create(ctx, task)
	}

	tasks, err := s.List(ctx, model.TaskFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(tasks) != 3 {
		t.Fatalf("len = %d", len(tasks))
	}
	// Newest first: c, b, a.
	if tasks[0].ID != "c" || tasks[2].ID != "a" {
		t.Errorf("unexpected order: %v, %v", tasks[0].ID, tasks[2].ID)
	}
}

func TestTaskListFilter(t *testing.T) {
	s := newTestTaskStore(t)
	ctx := context.Background()

	t1 := sampleTask("t1")
	t1.ProjectID = "p1"
	t2 := sampleTask("t2")
	t2.ProjectID = "p2"
	_ = s.Create(ctx, t1)
	_ = s.Create(ctx, t2)

	tasks, _ := s.List(ctx, model.TaskFilter{ProjectID: "p1"})
	if len(tasks) != 1 || tasks[0].ID != "t1" {
		t.Errorf("filter by project failed, got %d tasks", len(tasks))
	}
}

func TestTaskCount(t *testing.T) {
	s := newTestTaskStore(t)
	ctx := context.Background()
	_ = s.Create(ctx, sampleTask("t1"))
	_ = s.Create(ctx, sampleTask("t2"))

	n, err := s.Count(ctx, model.TaskFilter{})
	if err != nil {
		t.Fatalf("Count: %v", err)
	}
	if n != 2 {
		t.Errorf("Count = %d", n)
	}
}

func TestTaskStats(t *testing.T) {
	s := newTestTaskStore(t)
	ctx := context.Background()

	done := sampleTask("t1")
	done.Status = model.StatusDone
	open := sampleTask("t2")
	open.Status = model.StatusTodo
	_ = s.Create(ctx, done)
	_ = s.Create(ctx, open)

	stats, err := s.Stats(ctx)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if stats.Total != 2 {
		t.Errorf("Total = %d", stats.Total)
	}
	if stats.Completed != 1 {
		t.Errorf("Completed = %d", stats.Completed)
	}
	if stats.CompletionPct != 50 {
		t.Errorf("CompletionPct = %v", stats.CompletionPct)
	}
	if stats.ByStatus["done"] != 1 {
		t.Errorf("ByStatus[done] = %d", stats.ByStatus["done"])
	}
}

func TestTaskPersistenceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tasks.json")

	// Write phase.
	s1, err := NewMemoryTaskStore(WithTaskFile(path))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	_ = s1.Create(context.Background(), sampleTask("persisted"))
	if err := s1.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("data file not written: %v", err)
	}

	// Read phase.
	s2, err := NewMemoryTaskStore(WithTaskFile(path))
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer s2.Close()

	got, err := s2.Get(context.Background(), "persisted")
	if err != nil {
		t.Fatalf("Get after reload: %v", err)
	}
	if got.Title != "Task persisted" {
		t.Errorf("Title = %q", got.Title)
	}
}

func TestTaskLoadCorruptFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewMemoryTaskStore(WithTaskFile(path)); err == nil {
		t.Error("expected error loading corrupt file")
	}
}
