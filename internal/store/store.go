// Package store defines persistence abstractions and provides an in-memory
// implementation with optional JSON file backing.
//
// The store layer owns all concurrency control. Callers receive deep copies of
// entities and may never observe mutations made by other goroutines through a
// previously returned pointer.
package store

import (
	"context"

	"github.com/example/taskflow/internal/model"
)

// TaskStore is the persistence contract for tasks. Implementations must be
// safe for concurrent use.
type TaskStore interface {
	// Create inserts a new task. It returns model.ErrAlreadyExists when the
	// ID is already taken.
	Create(ctx context.Context, task *model.Task) error

	// Get returns a copy of the task with the given ID or model.ErrNotFound.
	Get(ctx context.Context, id string) (*model.Task, error)

	// Update replaces the mutable fields of an existing task. It returns
	// model.ErrNotFound when the task does not exist.
	Update(ctx context.Context, task *model.Task) error

	// Delete removes a task by ID. Deleting a missing task returns
	// model.ErrNotFound.
	Delete(ctx context.Context, id string) error

	// List returns copies of all tasks matching the filter, sorted by
	// creation time descending.
	List(ctx context.Context, filter model.TaskFilter) ([]*model.Task, error)

	// Count returns the number of tasks matching the filter.
	Count(ctx context.Context, filter model.TaskFilter) (int, error)

	// Stats computes aggregate statistics over all stored tasks.
	Stats(ctx context.Context) (*model.TaskStats, error)

	// Close flushes pending state and releases resources.
	Close() error
}

// ProjectStore is the persistence contract for projects.
type ProjectStore interface {
	Create(ctx context.Context, project *model.Project) error
	Get(ctx context.Context, id string) (*model.Project, error)
	Update(ctx context.Context, project *model.Project) error
	Delete(ctx context.Context, id string) error
	List(ctx context.Context, filter model.ProjectFilter) ([]*model.Project, error)
	Close() error
}
