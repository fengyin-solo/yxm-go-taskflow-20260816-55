package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/example/taskflow/internal/model"
)

func newTestProjectStore(t *testing.T) *MemoryProjectStore {
	t.Helper()
	s, err := NewMemoryProjectStore()
	if err != nil {
		t.Fatalf("NewMemoryProjectStore: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func sampleProject(id, name string) *model.Project {
	return &model.Project{
		ID:        id,
		Name:      name,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
}

func TestProjectCreateGetUpdateDelete(t *testing.T) {
	s := newTestProjectStore(t)
	ctx := context.Background()

	if err := s.Create(ctx, sampleProject("p1", "Alpha")); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := s.Create(ctx, sampleProject("p1", "Dup")); err != model.ErrAlreadyExists {
		t.Errorf("duplicate err = %v", err)
	}

	got, err := s.Get(ctx, "p1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Name != "Alpha" {
		t.Errorf("Name = %q", got.Name)
	}

	got.Name = "Beta"
	if err := s.Update(ctx, got); err != nil {
		t.Fatalf("Update: %v", err)
	}
	again, _ := s.Get(ctx, "p1")
	if again.Name != "Beta" {
		t.Errorf("after update Name = %q", again.Name)
	}

	if err := s.Delete(ctx, "p1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := s.Get(ctx, "p1"); err != model.ErrNotFound {
		t.Errorf("after delete err = %v", err)
	}
}

func TestProjectListSortedByName(t *testing.T) {
	s := newTestProjectStore(t)
	ctx := context.Background()

	_ = s.Create(ctx, sampleProject("p2", "Zebra"))
	_ = s.Create(ctx, sampleProject("p1", "Apple"))
	_ = s.Create(ctx, sampleProject("p3", "Mango"))

	projects, err := s.List(ctx, model.ProjectFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(projects) != 3 {
		t.Fatalf("len = %d", len(projects))
	}
	if projects[0].Name != "Apple" || projects[2].Name != "Zebra" {
		t.Errorf("unexpected order: %v ... %v", projects[0].Name, projects[2].Name)
	}
}

func TestProjectListFilter(t *testing.T) {
	s := newTestProjectStore(t)
	ctx := context.Background()

	active := sampleProject("p1", "Active")
	archived := sampleProject("p2", "Archived")
	archived.Archived = true
	_ = s.Create(ctx, active)
	_ = s.Create(ctx, archived)

	fals := false
	projects, _ := s.List(ctx, model.ProjectFilter{Archived: &fals})
	if len(projects) != 1 || projects[0].ID != "p1" {
		t.Errorf("archived filter failed, got %d", len(projects))
	}

	projects, _ = s.List(ctx, model.ProjectFilter{Query: "arch"})
	if len(projects) != 1 || projects[0].ID != "p2" {
		t.Errorf("query filter failed, got %d", len(projects))
	}
}

func TestProjectPersistenceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "projects.json")

	s1, err := NewMemoryProjectStore(WithProjectFile(path))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	_ = s1.Create(context.Background(), sampleProject("p1", "Persisted"))
	if err := s1.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	s2, err := NewMemoryProjectStore(WithProjectFile(path))
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()

	got, err := s2.Get(context.Background(), "p1")
	if err != nil {
		t.Fatalf("Get after reload: %v", err)
	}
	if got.Name != "Persisted" {
		t.Errorf("Name = %q", got.Name)
	}
}
