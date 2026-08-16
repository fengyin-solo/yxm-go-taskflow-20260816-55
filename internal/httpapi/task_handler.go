package httpapi

import (
	"net/http"
	"strings"

	"github.com/example/taskflow/internal/model"
	"github.com/example/taskflow/internal/service"
	"github.com/example/taskflow/internal/validator"
)

// TaskHandler exposes task endpoints. It holds a reference to the task
// service and the configured body size limit.
type TaskHandler struct {
	svc     *service.TaskService
	maxBody int64
}

// NewTaskHandler builds a TaskHandler.
func NewTaskHandler(svc *service.TaskService, maxBody int64) *TaskHandler {
	return &TaskHandler{svc: svc, maxBody: maxBody}
}

// Create handles POST /api/v1/tasks.
func (h *TaskHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req validator.CreateTaskRequest
	if err := decodeJSON(w, r, &req, h.maxBody); err != nil {
		writeError(w, err)
		return
	}

	task, err := h.svc.Create(r.Context(), &req)
	if err != nil {
		if errs, ok := err.(model.ValidationErrors); ok {
			writeValidationErrors(w, errs)
			return
		}
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

// Get handles GET /api/v1/tasks/{id}.
func (h *TaskHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := pathSegment(r.URL.Path, 4)
	task, err := h.svc.Get(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

// Update handles PUT /api/v1/tasks/{id}.
func (h *TaskHandler) Update(w http.ResponseWriter, r *http.Request) {
	id := pathSegment(r.URL.Path, 4)

	var req validator.UpdateTaskRequest
	if err := decodeJSON(w, r, &req, h.maxBody); err != nil {
		writeError(w, err)
		return
	}

	task, err := h.svc.Update(r.Context(), id, &req)
	if err != nil {
		if errs, ok := err.(model.ValidationErrors); ok {
			writeValidationErrors(w, errs)
			return
		}
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

// Delete handles DELETE /api/v1/tasks/{id}.
func (h *TaskHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := pathSegment(r.URL.Path, 4)
	if err := h.svc.Delete(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Transition handles POST /api/v1/tasks/{id}/transition.
func (h *TaskHandler) Transition(w http.ResponseWriter, r *http.Request) {
	id := pathSegment(r.URL.Path, 4)

	var req validator.TransitionRequest
	if err := decodeJSON(w, r, &req, h.maxBody); err != nil {
		writeError(w, err)
		return
	}

	task, err := h.svc.Transition(r.Context(), id, &req)
	if err != nil {
		if errs, ok := err.(model.ValidationErrors); ok {
			writeValidationErrors(w, errs)
			return
		}
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

// List handles GET /api/v1/tasks with optional query filters:
// project_id, status, priority, assignee_id, tag, q, overdue.
func (h *TaskHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	filter := model.TaskFilter{
		ProjectID:  q.Get("project_id"),
		Status:     model.TaskStatus(q.Get("status")),
		AssigneeID: q.Get("assignee_id"),
		Tag:        q.Get("tag"),
		Query:      q.Get("q"),
		Overdue:    q.Get("overdue") == "true",
	}
	if filter.Status != "" && !filter.Status.Valid() {
		writeError(w, model.ErrInvalidInput)
		return
	}
	if p := q.Get("priority"); p != "" {
		prio, ok := model.ParsePriority(p)
		if !ok {
			writeError(w, model.ErrInvalidInput)
			return
		}
		filter.Priority = prio
	}

	tasks, err := h.svc.List(r.Context(), filter)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, listEnvelope{Total: len(tasks), Items: tasks})
}

// Stats handles GET /api/v1/tasks/stats.
func (h *TaskHandler) Stats(w http.ResponseWriter, r *http.Request) {
	stats, err := h.svc.Stats(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// pathSegment splits a URL path and returns the segment at the given index,
// or an empty string when the path is too short. Segment 0 is always empty
// because paths start with a slash.
func pathSegment(path string, index int) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if index-1 < 0 || index-1 >= len(parts) {
		return ""
	}
	return parts[index-1]
}
