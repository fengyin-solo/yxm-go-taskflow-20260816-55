package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/example/taskflow/internal/auth"
	"github.com/example/taskflow/internal/config"
	"github.com/example/taskflow/internal/logger"
	"github.com/example/taskflow/internal/middleware"
	"github.com/example/taskflow/internal/service"
	"github.com/example/taskflow/internal/store"
)

// Server bundles the HTTP server with its dependencies so main can start and
// shut it down cleanly.
type Server struct {
	httpServer *http.Server
	cfg        config.Config
	log        *logger.Logger
	taskStore  *store.MemoryTaskStore
	projStore  *store.MemoryProjectStore
}

// NewServer wires every layer together: stores, services, handlers,
// middleware chain and the HTTP server. It returns a ready-to-run Server.
func NewServer(cfg config.Config, log *logger.Logger) (*Server, error) {
	taskStore, err := store.NewMemoryTaskStore(
		store.WithTaskFile(cfg.DataFile),
		store.WithTaskLogger(log),
	)
	if err != nil {
		return nil, fmt.Errorf("init task store: %w", err)
	}

	projectStore, err := store.NewMemoryProjectStore(
		store.WithProjectFile(projectFileFor(cfg.DataFile)),
		store.WithProjectLogger(log),
	)
	if err != nil {
		_ = taskStore.Close()
		return nil, fmt.Errorf("init project store: %w", err)
	}

	now := func() time.Time { return time.Now().UTC() }
	taskSvc := service.NewTaskService(taskStore, projectStore, now)
	projectSvc := service.NewProjectService(projectStore, taskStore, now)

	taskHandler := NewTaskHandler(taskSvc, cfg.MaxBodyBytes)
	projectHandler := NewProjectHandler(projectSvc, cfg.MaxBodyBytes)
	router := NewRouter(taskHandler, projectHandler)

	// Build the authenticator only when a token is configured.
	var authenticator *auth.Authenticator
	if cfg.AuthEnabled() {
		authenticator = auth.NewAuthenticator()
		authenticator.Register(cfg.AuthToken, auth.TokenInfo{Name: "default"})
		log.Info("authentication enabled")
	} else {
		log.Warn("authentication disabled: set TASKFLOW_AUTH_TOKEN to enable")
	}

	limiter := middleware.NewRateLimiter(cfg.RateLimit, cfg.RateWindow)

	handler := chain(router.Handler(),
		middleware.RequestID,
		middleware.Recovery(log),
		middleware.Logging(log),
		middleware.RateLimit(limiter),
		middleware.Auth(authenticator),
		middleware.Timeout(cfg.RequestTimeout),
	)

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	return &Server{
		httpServer: httpServer,
		cfg:        cfg,
		log:        log,
		taskStore:  taskStore,
		projStore:  projectStore,
	}, nil
}

// projectFileFor derives the project data file from the task data file so a
// single configuration knob covers both stores. Empty input stays empty,
// keeping persistence disabled.
func projectFileFor(taskFile string) string {
	if taskFile == "" {
		return ""
	}
	return taskFile + ".projects"
}

// chain wraps a handler with middlewares in order: the first middleware in
// the list becomes the outermost layer.
func chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

// Start runs the HTTP server until it is closed. It returns nil on graceful
// shutdown and the listen error otherwise.
func (s *Server) Start() error {
	s.log.Info("taskflow server starting", "addr", s.cfg.Addr)
	err := s.httpServer.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown gracefully stops the server and flushes both stores. It honours
// the configured shutdown timeout.
func (s *Server) Shutdown(ctx context.Context) error {
	s.log.Info("taskflow server shutting down")

	shutdownCtx, cancel := context.WithTimeout(ctx, s.cfg.ShutdownTimeout)
	defer cancel()

	httpErr := s.httpServer.Shutdown(shutdownCtx)

	taskErr := s.taskStore.Close()
	projectErr := s.projStore.Close()

	// Report the first error encountered; all three are independent.
	if httpErr != nil {
		return httpErr
	}
	if taskErr != nil {
		return taskErr
	}
	return projectErr
}
