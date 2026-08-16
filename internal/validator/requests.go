// Package validator centralises request payload validation. Keeping the rules
// in one place means the HTTP layer stays thin and the same constraints can
// be reused by tests and future CLI clients.
package validator

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/example/taskflow/internal/model"
)

// Field length limits. They are exported so API documentation and tests can
// reference the same constants the validator enforces.
const (
	MaxTitleLength       = 200
	MaxDescriptionLength = 4000
	MaxNameLength        = 120
	MaxTagLength         = 40
	MaxTagsPerTask       = 10
	MaxIDLength          = 64
)

// CreateTaskRequest is the payload accepted by POST /api/v1/tasks.
type CreateTaskRequest struct {
	ProjectID   string     `json:"project_id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Priority    string     `json:"priority"`
	Tags        []string   `json:"tags"`
	AssigneeID  string     `json:"assignee_id"`
	DueAt       *time.Time `json:"due_at"`
}

// Validate checks the request and returns aggregated field errors.
func (r *CreateTaskRequest) Validate() model.ValidationErrors {
	var errs model.ValidationErrors

	if strings.TrimSpace(r.ProjectID) == "" {
		errs.Add("project_id", "is required")
	} else if utf8.RuneCountInString(r.ProjectID) > MaxIDLength {
		errs.Add("project_id", "is too long")
	}

	title := strings.TrimSpace(r.Title)
	if title == "" {
		errs.Add("title", "is required")
	} else if utf8.RuneCountInString(title) > MaxTitleLength {
		errs.Add("title", "exceeds maximum length")
	}

	if utf8.RuneCountInString(r.Description) > MaxDescriptionLength {
		errs.Add("description", "exceeds maximum length")
	}

	if r.Priority != "" {
		if _, ok := model.ParsePriority(r.Priority); !ok {
			errs.Add("priority", "must be one of low, medium, high, urgent")
		}
	}

	if len(r.Tags) > MaxTagsPerTask {
		errs.Add("tags", "too many tags")
	} else {
		for _, tag := range r.Tags {
			if utf8.RuneCountInString(strings.TrimSpace(tag)) > MaxTagLength {
				errs.Add("tags", "tag exceeds maximum length")
				break
			}
		}
	}

	if utf8.RuneCountInString(r.AssigneeID) > MaxIDLength {
		errs.Add("assignee_id", "is too long")
	}

	if r.DueAt != nil && r.DueAt.IsZero() {
		errs.Add("due_at", "must be a valid timestamp or omitted")
	}

	return errs
}

// ToTask converts a validated request into a domain task. The caller must run
// Validate first; the ID and timestamps are filled in by the service layer.
func (r *CreateTaskRequest) ToTask() *model.Task {
	priority := model.PriorityMedium
	if r.Priority != "" {
		if p, ok := model.ParsePriority(r.Priority); ok {
			priority = p
		}
	}
	t := &model.Task{
		ProjectID:   r.ProjectID,
		Title:       r.Title,
		Description: r.Description,
		Status:      model.StatusTodo,
		Priority:    priority,
		Tags:        r.Tags,
		AssigneeID:  r.AssigneeID,
	}
	if r.DueAt != nil {
		due := r.DueAt.UTC()
		t.DueAt = &due
	}
	t.Normalize()
	return t
}

// UpdateTaskRequest is the payload accepted by PUT /api/v1/tasks/{id}. Every
// field is optional; nil pointers mean "leave unchanged".
type UpdateTaskRequest struct {
	Title       *string    `json:"title"`
	Description *string    `json:"description"`
	Priority    *string    `json:"priority"`
	Tags        *[]string  `json:"tags"`
	AssigneeID  *string    `json:"assignee_id"`
	DueAt       *time.Time `json:"due_at"`
	ClearDueAt  bool       `json:"clear_due_at"`
}

// Validate checks the update payload.
func (r *UpdateTaskRequest) Validate() model.ValidationErrors {
	var errs model.ValidationErrors

	if r.Title != nil {
		title := strings.TrimSpace(*r.Title)
		if title == "" {
			errs.Add("title", "must not be empty")
		} else if utf8.RuneCountInString(title) > MaxTitleLength {
			errs.Add("title", "exceeds maximum length")
		}
	}
	if r.Description != nil && utf8.RuneCountInString(*r.Description) > MaxDescriptionLength {
		errs.Add("description", "exceeds maximum length")
	}
	if r.Priority != nil {
		if _, ok := model.ParsePriority(*r.Priority); !ok {
			errs.Add("priority", "must be one of low, medium, high, urgent")
		}
	}
	if r.Tags != nil {
		if len(*r.Tags) > MaxTagsPerTask {
			errs.Add("tags", "too many tags")
		}
	}
	if r.AssigneeID != nil && utf8.RuneCountInString(*r.AssigneeID) > MaxIDLength {
		errs.Add("assignee_id", "is too long")
	}
	if r.ClearDueAt && r.DueAt != nil {
		errs.Add("due_at", "cannot set and clear at the same time")
	}
	return errs
}

// Apply merges the update into an existing task. Only non-nil fields are
// applied, which gives the endpoint PATCH-like semantics over PUT.
func (r *UpdateTaskRequest) Apply(t *model.Task) {
	if r.Title != nil {
		t.Title = *r.Title
	}
	if r.Description != nil {
		t.Description = *r.Description
	}
	if r.Priority != nil {
		if p, ok := model.ParsePriority(*r.Priority); ok {
			t.Priority = p
		}
	}
	if r.Tags != nil {
		t.Tags = *r.Tags
	}
	if r.AssigneeID != nil {
		t.AssigneeID = *r.AssigneeID
	}
	if r.ClearDueAt {
		t.DueAt = nil
	} else if r.DueAt != nil {
		due := r.DueAt.UTC()
		t.DueAt = &due
	}
	t.Normalize()
}

// TransitionRequest is the payload for POST /api/v1/tasks/{id}/transition.
type TransitionRequest struct {
	Status string `json:"status"`
}

// Validate checks the transition payload.
func (r *TransitionRequest) Validate() model.ValidationErrors {
	var errs model.ValidationErrors
	status := model.TaskStatus(strings.TrimSpace(r.Status))
	if status == "" {
		errs.Add("status", "is required")
	} else if !status.Valid() {
		errs.Add("status", "is not a valid status")
	}
	return errs
}

// CreateProjectRequest is the payload accepted by POST /api/v1/projects.
type CreateProjectRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	OwnerID     string `json:"owner_id"`
}

// Validate checks the project creation payload.
func (r *CreateProjectRequest) Validate() model.ValidationErrors {
	var errs model.ValidationErrors

	name := strings.TrimSpace(r.Name)
	if name == "" {
		errs.Add("name", "is required")
	} else if utf8.RuneCountInString(name) > MaxNameLength {
		errs.Add("name", "exceeds maximum length")
	}
	if utf8.RuneCountInString(r.Description) > MaxDescriptionLength {
		errs.Add("description", "exceeds maximum length")
	}
	if utf8.RuneCountInString(r.OwnerID) > MaxIDLength {
		errs.Add("owner_id", "is too long")
	}
	return errs
}

// ToProject converts a validated request into a domain project.
func (r *CreateProjectRequest) ToProject() *model.Project {
	p := &model.Project{
		Name:        r.Name,
		Description: r.Description,
		OwnerID:     r.OwnerID,
	}
	p.Normalize()
	return p
}

// UpdateProjectRequest is the payload accepted by PUT /api/v1/projects/{id}.
type UpdateProjectRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	OwnerID     *string `json:"owner_id"`
	Archived    *bool   `json:"archived"`
}

// Validate checks the project update payload.
func (r *UpdateProjectRequest) Validate() model.ValidationErrors {
	var errs model.ValidationErrors
	if r.Name != nil {
		name := strings.TrimSpace(*r.Name)
		if name == "" {
			errs.Add("name", "must not be empty")
		} else if utf8.RuneCountInString(name) > MaxNameLength {
			errs.Add("name", "exceeds maximum length")
		}
	}
	if r.Description != nil && utf8.RuneCountInString(*r.Description) > MaxDescriptionLength {
		errs.Add("description", "exceeds maximum length")
	}
	if r.OwnerID != nil && utf8.RuneCountInString(*r.OwnerID) > MaxIDLength {
		errs.Add("owner_id", "is too long")
	}
	return errs
}

// Apply merges the update into an existing project.
func (r *UpdateProjectRequest) Apply(p *model.Project) {
	if r.Name != nil {
		p.Name = *r.Name
	}
	if r.Description != nil {
		p.Description = *r.Description
	}
	if r.OwnerID != nil {
		p.OwnerID = *r.OwnerID
	}
	if r.Archived != nil {
		p.Archived = *r.Archived
	}
	p.Normalize()
}
