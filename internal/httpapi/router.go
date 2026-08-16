package httpapi

import (
	"net/http"
	"strings"
)

// Router wires handlers onto URL patterns using only the standard library.
// It performs method and path dispatch manually so the routing logic is easy
// to read and extend without a framework.
type Router struct {
	tasks    *TaskHandler
	projects *ProjectHandler
}

// NewRouter builds a Router from the two handlers.
func NewRouter(tasks *TaskHandler, projects *ProjectHandler) *Router {
	return &Router{tasks: tasks, projects: projects}
}

// Handler returns the root http.Handler with health checks and API routes.
func (rt *Router) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/healthz", rt.healthz)
	mux.HandleFunc("/api/v1/tasks", rt.dispatchTasksCollection)
	mux.HandleFunc("/api/v1/tasks/", rt.dispatchTaskItem)
	mux.HandleFunc("/api/v1/projects", rt.dispatchProjectsCollection)
	mux.HandleFunc("/api/v1/projects/", rt.dispatchProjectItem)

	return mux
}

// healthz is a trivial liveness probe. It returns 200 with a small JSON body
// so load balancers and orchestrators can verify the process is up.
func (rt *Router) healthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// dispatchTasksCollection routes /api/v1/tasks (exact match).
func (rt *Router) dispatchTasksCollection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rt.tasks.List(w, r)
	case http.MethodPost:
		rt.tasks.Create(w, r)
	default:
		methodNotAllowed(w)
	}
}

// dispatchTaskItem routes everything under /api/v1/tasks/...:
//
//	GET    /api/v1/tasks/stats
//	GET    /api/v1/tasks/{id}
//	PUT    /api/v1/tasks/{id}
//	DELETE /api/v1/tasks/{id}
//	POST   /api/v1/tasks/{id}/transition
func (rt *Router) dispatchTaskItem(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/tasks/")
	rest = strings.Trim(rest, "/")

	if rest == "" {
		// Trailing slash on the collection: treat as collection.
		rt.dispatchTasksCollection(w, r)
		return
	}

	segments := strings.Split(rest, "/")
	switch {
	case len(segments) == 1 && segments[0] == "stats":
		if r.Method != http.MethodGet {
			methodNotAllowed(w)
			return
		}
		rt.tasks.Stats(w, r)

	case len(segments) == 1:
		switch r.Method {
		case http.MethodGet:
			rt.tasks.Get(w, r)
		case http.MethodPut:
			rt.tasks.Update(w, r)
		case http.MethodDelete:
			rt.tasks.Delete(w, r)
		default:
			methodNotAllowed(w)
		}

	case len(segments) == 2 && segments[1] == "transition":
		if r.Method != http.MethodPost {
			methodNotAllowed(w)
			return
		}
		rt.tasks.Transition(w, r)

	default:
		notFound(w)
	}
}

// dispatchProjectsCollection routes /api/v1/projects (exact match).
func (rt *Router) dispatchProjectsCollection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rt.projects.List(w, r)
	case http.MethodPost:
		rt.projects.Create(w, r)
	default:
		methodNotAllowed(w)
	}
}

// dispatchProjectItem routes /api/v1/projects/{id}.
func (rt *Router) dispatchProjectItem(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/v1/projects/")
	rest = strings.Trim(rest, "/")

	if rest == "" {
		rt.dispatchProjectsCollection(w, r)
		return
	}
	if strings.Contains(rest, "/") {
		notFound(w)
		return
	}

	switch r.Method {
	case http.MethodGet:
		rt.projects.Get(w, r)
	case http.MethodPut:
		rt.projects.Update(w, r)
	case http.MethodDelete:
		rt.projects.Delete(w, r)
	default:
		methodNotAllowed(w)
	}
}

// methodNotAllowed writes a 405 with the standard error envelope.
func methodNotAllowed(w http.ResponseWriter) {
	writeJSON(w, http.StatusMethodNotAllowed, apiError{Error: "method not allowed"})
}

// notFound writes a 404 with the standard error envelope.
func notFound(w http.ResponseWriter) {
	writeJSON(w, http.StatusNotFound, apiError{Error: "not found"})
}
