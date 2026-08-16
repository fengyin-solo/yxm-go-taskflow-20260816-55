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

// MemoryProjectStore is the ProjectStore counterpart of MemoryTaskStore. It
// shares the same design: mutex guarded map, deep copies at the boundary and
// atomic JSON persistence.
type MemoryProjectStore struct {
	mu       sync.RWMutex
	projects map[string]*model.Project
	path     string
	dirty    bool
	log      *logger.Logger
	stopSave chan struct{}
	saveDone chan struct{}
}

// MemoryProjectStoreOption customises a MemoryProjectStore.
type MemoryProjectStoreOption func(*MemoryProjectStore)

// WithProjectFile enables JSON persistence at the given path.
func WithProjectFile(path string) MemoryProjectStoreOption {
	return func(s *MemoryProjectStore) {
		s.path = path
	}
}

// WithProjectLogger attaches a logger used for persistence diagnostics.
func WithProjectLogger(log *logger.Logger) MemoryProjectStoreOption {
	return func(s *MemoryProjectStore) {
		s.log = log
	}
}

// NewMemoryProjectStore builds the store and loads existing data when present.
func NewMemoryProjectStore(opts ...MemoryProjectStoreOption) (*MemoryProjectStore, error) {
	s := &MemoryProjectStore{
		projects: make(map[string]*model.Project),
		log:      logger.Default(),
		stopSave: make(chan struct{}),
		saveDone: make(chan struct{}),
	}
	for _, opt := range opts {
		opt(s)
	}

	if s.path != "" {
		if err := s.loadFromDisk(); err != nil {
			return nil, fmt.Errorf("load project data: %w", err)
		}
		go s.saveLoop(30 * time.Second)
	} else {
		close(s.saveDone)
	}
	return s, nil
}

// Create inserts a new project.
func (s *MemoryProjectStore) Create(ctx context.Context, project *model.Project) error {
	if project == nil || project.ID == "" {
		return model.ErrInvalidInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.projects[project.ID]; exists {
		return model.ErrAlreadyExists
	}
	s.projects[project.ID] = project.Clone()
	s.dirty = true
	return nil
}

// Get returns a copy of the project with the given ID.
func (s *MemoryProjectStore) Get(ctx context.Context, id string) (*model.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.projects[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return p.Clone(), nil
}

// Update replaces the stored project.
func (s *MemoryProjectStore) Update(ctx context.Context, project *model.Project) error {
	if project == nil || project.ID == "" {
		return model.ErrInvalidInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.projects[project.ID]; !ok {
		return model.ErrNotFound
	}
	s.projects[project.ID] = project.Clone()
	s.dirty = true
	return nil
}

// Delete removes a project by ID.
func (s *MemoryProjectStore) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.projects[id]; !ok {
		return model.ErrNotFound
	}
	delete(s.projects, id)
	s.dirty = true
	return nil
}

// List returns copies of matching projects sorted by name ascending so the
// output is stable and easy to scan.
func (s *MemoryProjectStore) List(ctx context.Context, filter model.ProjectFilter) ([]*model.Project, error) {
	s.mu.RLock()
	matched := make([]*model.Project, 0, len(s.projects))
	for _, p := range s.projects {
		if filter.Matches(p) {
			matched = append(matched, p.Clone())
		}
	}
	s.mu.RUnlock()

	sort.Slice(matched, func(i, j int) bool {
		if matched[i].Name == matched[j].Name {
			return matched[i].ID < matched[j].ID
		}
		return matched[i].Name < matched[j].Name
	})
	return matched, nil
}

// Close stops the saver goroutine and performs a final flush.
func (s *MemoryProjectStore) Close() error {
	if s.path == "" {
		return nil
	}
	s.mu.Lock()
	select {
	case <-s.stopSave:
	default:
		close(s.stopSave)
	}
	s.mu.Unlock()

	<-s.saveDone
	return s.flush()
}

// saveLoop periodically flushes dirty state.
func (s *MemoryProjectStore) saveLoop(interval time.Duration) {
	defer close(s.saveDone)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopSave:
			return
		case <-ticker.C:
			if err := s.flushIfDirty(); err != nil {
				s.log.Error("project store flush failed", "err", err.Error())
			}
		}
	}
}

// flushIfDirty writes only when state changed since the previous flush.
func (s *MemoryProjectStore) flushIfDirty() error {
	s.mu.RLock()
	dirty := s.dirty
	s.mu.RUnlock()
	if !dirty {
		return nil
	}
	return s.flush()
}

// flush atomically serialises projects to the configured path.
func (s *MemoryProjectStore) flush() error {
	if s.path == "" {
		return nil
	}

	s.mu.Lock()
	snapshot := make([]*model.Project, 0, len(s.projects))
	for _, p := range s.projects {
		snapshot = append(snapshot, p.Clone())
	}
	s.dirty = false
	s.mu.Unlock()

	sort.Slice(snapshot, func(i, j int) bool { return snapshot[i].ID < snapshot[j].ID })

	payload, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal projects: %w", err)
	}

	dir := filepath.Dir(s.path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create data dir: %w", err)
		}
	}

	tmp, err := os.CreateTemp(dir, ".taskflow-projects-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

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

// loadFromDisk reads the JSON data file when it exists.
func (s *MemoryProjectStore) loadFromDisk() error {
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

	var projects []*model.Project
	if err := json.Unmarshal(data, &projects); err != nil {
		return fmt.Errorf("corrupt data file %s: %w", s.path, err)
	}
	for _, p := range projects {
		if p == nil || p.ID == "" {
			continue
		}
		s.projects[p.ID] = p
	}
	s.log.Info("project store loaded from disk", "path", s.path, "count", fmt.Sprintf("%d", len(s.projects)))
	return nil
}
