package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/example/taskflow/internal/logger"
	"github.com/example/taskflow/internal/model"
)

// MemoryTaskStore is a TaskStore backed by an in-memory map with optional
// periodic JSON persistence. All operations are guarded by a mutex and the
// store hands out deep copies so callers can never corrupt internal state.
type MemoryTaskStore struct {
	mu       sync.RWMutex
	tasks    map[string]*model.Task
	path     string
	dirty    bool
	log      *logger.Logger
	stopSave chan struct{}
	saveDone chan struct{}
}

// MemoryTaskStoreOption customises a MemoryTaskStore.
type MemoryTaskStoreOption func(*MemoryTaskStore)

// WithTaskFile enables JSON persistence at the given path. When path is empty
// persistence stays disabled and the store is purely in-memory.
func WithTaskFile(path string) MemoryTaskStoreOption {
	return func(s *MemoryTaskStore) {
		s.path = path
	}
}

// WithTaskLogger attaches a logger used for persistence diagnostics.
func WithTaskLogger(log *logger.Logger) MemoryTaskStoreOption {
	return func(s *MemoryTaskStore) {
		s.log = log
	}
}

// NewMemoryTaskStore builds a store, loads any existing data file and starts
// the background saver when persistence is enabled.
func NewMemoryTaskStore(opts ...MemoryTaskStoreOption) (*MemoryTaskStore, error) {
	s := &MemoryTaskStore{
		tasks:    make(map[string]*model.Task),
		log:      logger.Default(),
		stopSave: make(chan struct{}),
		saveDone: make(chan struct{}),
	}
	for _, opt := range opts {
		opt(s)
	}

	if s.path != "" {
		if err := s.loadFromDisk(); err != nil {
			return nil, fmt.Errorf("load task data: %w", err)
		}
		go s.saveLoop(30 * time.Second)
	} else {
		close(s.saveDone)
	}
	return s, nil
}

// Create inserts a new task. The stored copy is independent of the caller's
// value so later mutations on the caller side do not leak into the store.
func (s *MemoryTaskStore) Create(ctx context.Context, task *model.Task) error {
	if task == nil || task.ID == "" {
		return model.ErrInvalidInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.tasks[task.ID]; exists {
		return model.ErrAlreadyExists
	}
	s.tasks[task.ID] = task.Clone()
	s.dirty = true
	return nil
}

// Get returns a copy of the task with the given ID.
func (s *MemoryTaskStore) Get(ctx context.Context, id string) (*model.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	t, ok := s.tasks[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return t.Clone(), nil
}

// Update replaces the stored task. The incoming task keeps its ID; every other
// field overwrites the previous value.
func (s *MemoryTaskStore) Update(ctx context.Context, task *model.Task) error {
	if task == nil || task.ID == "" {
		return model.ErrInvalidInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.tasks[task.ID]; !ok {
		return model.ErrNotFound
	}
	s.tasks[task.ID] = task.Clone()
	s.dirty = true
	return nil
}

// Delete removes a task by ID.
func (s *MemoryTaskStore) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.tasks[id]; !ok {
		return model.ErrNotFound
	}
	delete(s.tasks, id)
	s.dirty = true
	return nil
}

// List returns copies of matching tasks sorted by creation time descending so
// the newest tasks appear first, which matches the API contract.
func (s *MemoryTaskStore) List(ctx context.Context, filter model.TaskFilter) ([]*model.Task, error) {
	now := time.Now().UTC()

	s.mu.RLock()
	matched := make([]*model.Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		if filter.Matches(t, now) {
			matched = append(matched, t.Clone())
		}
	}
	s.mu.RUnlock()

	sort.Slice(matched, func(i, j int) bool {
		if matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
			return matched[i].ID < matched[j].ID
		}
		return matched[i].CreatedAt.After(matched[j].CreatedAt)
	})
	return matched, nil
}

// Count returns how many tasks match the filter.
func (s *MemoryTaskStore) Count(ctx context.Context, filter model.TaskFilter) (int, error) {
	now := time.Now().UTC()

	s.mu.RLock()
	defer s.mu.RUnlock()

	n := 0
	for _, t := range s.tasks {
		if filter.Matches(t, now) {
			n++
		}
	}
	return n, nil
}

// Stats aggregates counts by status and priority plus overdue and completion
// metrics. The snapshot is taken under the read lock so the numbers are
// consistent even while writers are active.
func (s *MemoryTaskStore) Stats(ctx context.Context) (*model.TaskStats, error) {
	now := time.Now().UTC()
	stats := model.NewTaskStats()

	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, t := range s.tasks {
		stats.Total++
		stats.ByStatus[string(t.Status)]++
		stats.ByPriority[t.Priority.String()]++
		if t.IsOverdue(now) {
			stats.Overdue++
		}
		if t.Status == model.StatusDone {
			stats.Completed++
		}
	}
	if stats.Total > 0 {
		stats.CompletionPct = float64(stats.Completed) / float64(stats.Total) * 100
	}
	return stats, nil
}

// Close stops the background saver, performs a final flush and waits for the
// saver goroutine to exit. It is safe to call Close multiple times.
func (s *MemoryTaskStore) Close() error {
	if s.path == "" {
		return nil
	}
	s.mu.Lock()
	select {
	case <-s.stopSave:
		// Already closed.
	default:
		close(s.stopSave)
	}
	s.mu.Unlock()

	<-s.saveDone
	return s.flush()
}

// saveLoop periodically flushes dirty state to disk until Close is called.
func (s *MemoryTaskStore) saveLoop(interval time.Duration) {
	defer close(s.saveDone)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopSave:
			return
		case <-ticker.C:
			if err := s.flushIfDirty(); err != nil {
				s.log.Error("task store flush failed", "err", err.Error())
			}
		}
	}
}

// flushIfDirty writes state to disk only when something changed since the
// last write, avoiding pointless disk churn.
func (s *MemoryTaskStore) flushIfDirty() error {
	s.mu.RLock()
	dirty := s.dirty
	s.mu.RUnlock()
	if !dirty {
		return nil
	}
	return s.flush()
}

// flush serialises the current task map to the configured path. The write is
// performed atomically: data goes to a temp file first and is then renamed
// over the target so a crash mid-write never leaves a truncated data file.
func (s *MemoryTaskStore) flush() error {
	if s.path == "" {
		return nil
	}

	s.mu.Lock()
	snapshot := make([]*model.Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		snapshot = append(snapshot, t.Clone())
	}
	s.dirty = false
	s.mu.Unlock()

	sort.Slice(snapshot, func(i, j int) bool { return snapshot[i].ID < snapshot[j].ID })

	payload, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal tasks: %w", err)
	}

	dir := filepath.Dir(s.path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create data dir: %w", err)
		}
	}

	tmp, err := os.CreateTemp(dir, ".taskflow-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after successful rename

	if _, err := tmp.Write(payload); err != nil {
		tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}

// loadFromDisk reads the JSON data file when it exists. A missing file is not
// an error; it simply means the store starts empty.
func (s *MemoryTaskStore) loadFromDisk() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if len(data) == 0 {
		return nil
	}

	var tasks []*model.Task
	if err := json.Unmarshal(data, &tasks); err != nil {
		return fmt.Errorf("corrupt data file %s: %w", s.path, err)
	}
	for _, t := range tasks {
		if t == nil || t.ID == "" {
			continue
		}
		s.tasks[t.ID] = t
	}
	s.log.Info("task store loaded from disk", "path", s.path, "count", fmt.Sprintf("%d", len(s.tasks)))
	return nil
}
