package model

import (
	"strings"
	"time"
)

// Project groups related tasks under a single container. Projects are the
// primary organisational unit; every task must reference a project.
type Project struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	OwnerID     string    `json:"owner_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Archived    bool      `json:"archived"`
}

// Clone returns a deep copy of the project.
func (p *Project) Clone() *Project {
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
}

// Normalize trims whitespace from user editable text fields.
func (p *Project) Normalize() {
	p.Name = strings.TrimSpace(p.Name)
	p.Description = strings.TrimSpace(p.Description)
	p.OwnerID = strings.TrimSpace(p.OwnerID)
}

// ProjectFilter constrains project listing queries.
type ProjectFilter struct {
	Query    string
	OwnerID  string
	Archived *bool
}

// Matches reports whether the project satisfies the filter constraints.
func (f *ProjectFilter) Matches(p *Project) bool {
	if f.OwnerID != "" && p.OwnerID != f.OwnerID {
		return false
	}
	if f.Archived != nil && p.Archived != *f.Archived {
		return false
	}
	if f.Query != "" {
		q := strings.ToLower(strings.TrimSpace(f.Query))
		if q != "" &&
			!strings.Contains(strings.ToLower(p.Name), q) &&
			!strings.Contains(strings.ToLower(p.Description), q) {
			return false
		}
	}
	return true
}
