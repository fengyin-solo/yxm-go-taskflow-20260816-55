package httpapi

import (
	"net/http"

	"github.com/example/taskflow/internal/model"
	"github.com/example/taskflow/internal/service"
	"github.com/example/taskflow/internal/validator"
)

// ProjectHandler exposes project endpoints.
type ProjectHandler struct {
	svc     *service.ProjectService
	maxBody int64
}

// NewProjectHandler builds a ProjectHandler.
func NewProjectHandler(svc *service.ProjectService, maxBody int64) *ProjectHandler {
	return &ProjectHandler{svc: svc, maxBody: maxBody}
}

// Create handles POST /api/v1/projects.
func (h *ProjectHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req validator.CreateProjectRequest
	if err := decodeJSON(w, r, &req, h.maxBody); err != nil {
		writeError(w, err)
		return
	}

	project, err := h.svc.Create(r.Context(), &req)
	if err != nil {
		if errs, ok := err.(model.ValidationErrors); ok {
			writeValidationErrors(w, errs)
			return
		}
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, project)
}

// Get handles GET /api/v1/projects/{id}.
func (h *ProjectHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := pathSegment(r.URL.Path, 4)
	project, err := h.svc.Get(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, project)
}

// Update handles PUT /api/v1/projects/{id}.
func (h *ProjectHandler) Update(w http.ResponseWriter, r *http.Request) {
	id := pathSegment(r.URL.Path, 4)

	var req validator.UpdateProjectRequest
	if err := decodeJSON(w, r, &req, h.maxBody); err != nil {
		writeError(w, err)
		return
	}

	project, err := h.svc.Update(r.Context(), id, &req)
	if err != nil {
		if errs, ok := err.(model.ValidationErrors); ok {
			writeValidationErrors(w, errs)
			return
		}
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, project)
}

// Delete handles DELETE /api/v1/projects/{id}. Deleting a project that still
// contains tasks returns 409 so clients learn to move tasks first.
func (h *ProjectHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := pathSegment(r.URL.Path, 4)
	if err := h.svc.Delete(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// List handles GET /api/v1/projects with optional filters: q, owner_id,
// archived (true/false).
func (h *ProjectHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	filter := model.ProjectFilter{
		Query:   q.Get("q"),
		OwnerID: q.Get("owner_id"),
	}
	switch q.Get("archived") {
	case "true":
		v := true
		filter.Archived = &v
	case "false":
		v := false
		filter.Archived = &v
	}

	projects, err := h.svc.List(r.Context(), filter)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, listEnvelope{Total: len(projects), Items: projects})
}
