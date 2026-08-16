// Package service implements the business logic of the taskflow API. It sits
// between the HTTP handlers and the stores, enforcing domain rules such as
// status transition validation, referential checks between tasks and projects
// and ID generation. Handlers stay thin: decode, validate, call the service,
// encode the result.
package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/example/taskflow/internal/model"
	"github.com/example/taskflow/internal/store"
	"github.com/example/taskflow/internal/validator"
)

// allowedTransitions defines the task status state machine. A task may only
// move along the edges listed here; any other move returns model.ErrConflict.
//
//	todo -> in_progress, blocked, done, archived
//	in_progress -> blocked, done, todo, archived
//	blocked -> in_progress, todo, archived
//	done -> archived, in_progress (reopen)
//	archived -> todo (restore)
var allowedTransitions = map[model.TaskStatus][]model.TaskStatus{
	model.StatusTodo:       {model.StatusInProgress, model.StatusBlocked, model.StatusDone, model.StatusArchived},
	model.StatusInProgress: {model.StatusBlocked, model.StatusDone, model.StatusTodo, model.StatusArchived},
	model.StatusBlocked:    {model.StatusInProgress, model.StatusTodo, model.StatusArchived},
	model.StatusDone:       {model.StatusArchived, model.StatusInProgress},
	model.StatusArchived:   {model.StatusTodo},
}

// CanTransition reports whether moving from one status to another is allowed
// by the state machine. It is exported so handlers and tests can reuse the
// same rules the service enforces.
func CanTransition(from, to model.TaskStatus) bool {
	for _, allowed := range allowedTransitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}

// TaskService implements task related business operations.
type TaskService struct {
	tasks    store.TaskStore
	projects store.ProjectStore
	now      func() time.Time
}

// NewTaskService wires a TaskService to its stores. The now function is
// injectable so tests can control time; production code passes time.Now.UTC.
func NewTaskService(tasks store.TaskStore, projects store.ProjectStore, now func() time.Time) *TaskService {
	if now == nil {
		now = time.Now
	}
	return &TaskService{tasks: tasks, projects: projects, now: now}
}

// Create validates the request, checks the referenced project exists and
// stores a brand new task. It returns the stored copy.
func (s *TaskService) Create(ctx context.Context, req *validator.CreateTaskRequest) (*model.Task, error) {
	if errs := req.Validate(); errs.HasErrors() {
		return nil, errs
	}

	if _, err := s.projects.Get(ctx, req.ProjectID); err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("%w: project %s does not exist", model.ErrInvalidInput, req.ProjectID)
		}
		return nil, err
	}

	now := s.now().UTC()
	task := req.ToTask()
	task.ID = NewID()
	task.CreatedAt = now
	task.UpdatedAt = now

	if err := s.tasks.Create(ctx, task); err != nil {
		return nil, err
	}
	return task.Clone(), nil
}

// Get fetches a single task by ID.
func (s *TaskService) Get(ctx context.Context, id string) (*model.Task, error) {
	if id == "" {
		return nil, model.ErrInvalidInput
	}
	return s.tasks.Get(ctx, id)
}

// Update applies a partial update to an existing task. The updated timestamp
// is refreshed on success.
func (s *TaskService) Update(ctx context.Context, id string, req *validator.UpdateTaskRequest) (*model.Task, error) {
	if id == "" {
		return nil, model.ErrInvalidInput
	}
	if errs := req.Validate(); errs.HasErrors() {
		return nil, errs
	}

	task, err := s.tasks.Get(ctx, id)
	if err != nil {
		return nil, err
	}

	req.Apply(task)
	task.UpdatedAt = s.now().UTC()

	if err := s.tasks.Update(ctx, task); err != nil {
		return nil, err
	}
	return task.Clone(), nil
}

// Transition moves a task to a new status following the state machine. It
// maintains the CompletedAt timestamp: set when entering done, cleared when
// leaving it.
func (s *TaskService) Transition(ctx context.Context, id string, req *validator.TransitionRequest) (*model.Task, error) {
	if id == "" {
		return nil, model.ErrInvalidInput
	}
	if errs := req.Validate(); errs.HasErrors() {
		return nil, errs
	}

	task, err := s.tasks.Get(ctx, id)
	if err != nil {
		return nil, err
	}

	target := model.TaskStatus(req.Status)
	if task.Status == target {
		// Idempotent no-op: re-requesting the current status succeeds.
		return task.Clone(), nil
	}
	if !CanTransition(task.Status, target) {
		return nil, fmt.Errorf("%w: cannot move from %s to %s", model.ErrConflict, task.Status, target)
	}

	now := s.now().UTC()
	task.Status = target
	task.UpdatedAt = now
	if target == model.StatusDone {
		task.CompletedAt = &now
	} else {
		task.CompletedAt = nil
	}

	if err := s.tasks.Update(ctx, task); err != nil {
		return nil, err
	}
	return task.Clone(), nil
}

// Delete removes a task by ID.
func (s *TaskService) Delete(ctx context.Context, id string) error {
	if id == "" {
		return model.ErrInvalidInput
	}
	return s.tasks.Delete(ctx, id)
}

// List returns tasks matching the filter.
func (s *TaskService) List(ctx context.Context, filter model.TaskFilter) ([]*model.Task, error) {
	return s.tasks.List(ctx, filter)
}

// Count returns the number of tasks matching the filter.
func (s *TaskService) Count(ctx context.Context, filter model.TaskFilter) (int, error) {
	return s.tasks.Count(ctx, filter)
}

// Stats returns aggregate statistics across all tasks.
func (s *TaskService) Stats(ctx context.Context) (*model.TaskStats, error) {
	return s.tasks.Stats(ctx)
}

// ProjectService implements project related business operations.
type ProjectService struct {
	projects store.ProjectStore
	tasks    store.TaskStore
	now      func() time.Time
}

// NewProjectService wires a ProjectService to its stores.
func NewProjectService(projects store.ProjectStore, tasks store.TaskStore, now func() time.Time) *ProjectService {
	if now == nil {
		now = time.Now
	}
	return &ProjectService{projects: projects, tasks: tasks, now: now}
}

// Create stores a new project.
func (s *ProjectService) Create(ctx context.Context, req *validator.CreateProjectRequest) (*model.Project, error) {
	if errs := req.Validate(); errs.HasErrors() {
		return nil, errs
	}

	now := s.now().UTC()
	project := req.ToProject()
	project.ID = NewID()
	project.CreatedAt = now
	project.UpdatedAt = now

	if err := s.projects.Create(ctx, project); err != nil {
		return nil, err
	}
	return project.Clone(), nil
}

// Get fetches a single project by ID.
func (s *ProjectService) Get(ctx context.Context, id string) (*model.Project, error) {
	if id == "" {
		return nil, model.ErrInvalidInput
	}
	return s.projects.Get(ctx, id)
}

// Update applies a partial update to an existing project.
func (s *ProjectService) Update(ctx context.Context, id string, req *validator.UpdateProjectRequest) (*model.Project, error) {
	if id == "" {
		return nil, model.ErrInvalidInput
	}
	if errs := req.Validate(); errs.HasErrors() {
		return nil, errs
	}

	project, err := s.projects.Get(ctx, id)
	if err != nil {
		return nil, err
	}

	req.Apply(project)
	project.UpdatedAt = s.now().UTC()

	if err := s.projects.Update(ctx, project); err != nil {
		return nil, err
	}
	return project.Clone(), nil
}

// Delete removes a project. It refuses to delete a project that still has
// tasks attached, protecting referential integrity; callers must delete or
// move the tasks first.
func (s *ProjectService) Delete(ctx context.Context, id string) error {
	if id == "" {
		return model.ErrInvalidInput
	}
	if _, err := s.projects.Get(ctx, id); err != nil {
		return err
	}

	remaining, err := s.tasks.Count(ctx, model.TaskFilter{ProjectID: id})
	if err != nil {
		return err
	}
	if remaining > 0 {
		return fmt.Errorf("%w: project still has %d task(s)", model.ErrConflict, remaining)
	}
	return s.projects.Delete(ctx, id)
}

// List returns projects matching the filter.
func (s *ProjectService) List(ctx context.Context, filter model.ProjectFilter) ([]*model.Project, error) {
	return s.projects.List(ctx, filter)
}

// NewID generates a random 16 byte hex identifier. crypto/rand is used so IDs
// are unpredictable, which matters because IDs appear in URLs.
func NewID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failing is a fatal environment problem; there is no
		// safe fallback for identifier generation.
		panic(fmt.Sprintf("service: id generation failed: %v", err))
	}
	return hex.EncodeToString(buf)
}
