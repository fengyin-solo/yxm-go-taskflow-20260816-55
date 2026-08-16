package validator

import (
	"strings"
	"testing"
	"time"

	"github.com/example/taskflow/internal/model"
)

func TestCreateTaskRequestValidate(t *testing.T) {
	valid := CreateTaskRequest{ProjectID: "p1", Title: "Do it"}
	if errs := valid.Validate(); errs.HasErrors() {
		t.Errorf("valid request rejected: %v", errs)
	}

	missing := CreateTaskRequest{}
	errs := missing.Validate()
	if !errs.HasErrors() {
		t.Fatal("empty request should fail")
	}
	// Both project_id and title must be reported.
	fields := map[string]bool{}
	for _, e := range errs {
		fields[e.Field] = true
	}
	if !fields["project_id"] || !fields["title"] {
		t.Errorf("expected project_id and title errors, got %v", errs)
	}
}

func TestCreateTaskRequestLongFields(t *testing.T) {
	req := CreateTaskRequest{
		ProjectID: "p1",
		Title:     strings.Repeat("x", MaxTitleLength+1),
	}
	errs := req.Validate()
	if !errs.HasErrors() {
		t.Error("overlong title should fail")
	}
}

func TestCreateTaskRequestBadPriority(t *testing.T) {
	req := CreateTaskRequest{ProjectID: "p1", Title: "t", Priority: "extreme"}
	errs := req.Validate()
	if !errs.HasErrors() {
		t.Error("bad priority should fail")
	}
}

func TestCreateTaskRequestTooManyTags(t *testing.T) {
	tags := make([]string, MaxTagsPerTask+1)
	for i := range tags {
		tags[i] = "tag"
	}
	req := CreateTaskRequest{ProjectID: "p1", Title: "t", Tags: tags}
	if errs := req.Validate(); !errs.HasErrors() {
		t.Error("too many tags should fail")
	}
}

func TestCreateTaskRequestToTask(t *testing.T) {
	due := time.Date(2026, 7, 1, 10, 0, 0, 0, time.FixedZone("CST", 8*3600))
	req := CreateTaskRequest{
		ProjectID: " p1 ",
		Title:     " Build ",
		Priority:  "urgent",
		Tags:      []string{"Go"},
		DueAt:     &due,
	}
	task := req.ToTask()

	if task.ProjectID != "p1" {
		t.Errorf("ProjectID = %q", task.ProjectID)
	}
	if task.Title != "Build" {
		t.Errorf("Title = %q", task.Title)
	}
	if task.Priority != model.PriorityUrgent {
		t.Errorf("Priority = %v", task.Priority)
	}
	if task.DueAt == nil || task.DueAt.Location() != time.UTC {
		t.Errorf("DueAt should be converted to UTC, got %v", task.DueAt)
	}
	if len(task.Tags) != 1 || task.Tags[0] != "go" {
		t.Errorf("Tags = %v", task.Tags)
	}
}

func TestUpdateTaskRequestValidate(t *testing.T) {
	title := "ok"
	valid := UpdateTaskRequest{Title: &title}
	if errs := valid.Validate(); errs.HasErrors() {
		t.Errorf("valid update rejected: %v", errs)
	}

	empty := ""
	errs := (&UpdateTaskRequest{Title: &empty}).Validate()
	if !errs.HasErrors() {
		t.Error("empty title should fail")
	}

	badPrio := "extreme"
	errs = (&UpdateTaskRequest{Priority: &badPrio}).Validate()
	if !errs.HasErrors() {
		t.Error("bad priority should fail")
	}
}

func TestUpdateTaskRequestSetAndClearDue(t *testing.T) {
	due := time.Now()
	req := UpdateTaskRequest{DueAt: &due, ClearDueAt: true}
	if errs := req.Validate(); !errs.HasErrors() {
		t.Error("setting and clearing due_at together should fail")
	}
}

func TestUpdateTaskRequestApply(t *testing.T) {
	task := &model.Task{
		Title:       "Old",
		Description: "old desc",
		Priority:    model.PriorityLow,
	}

	newTitle := "New"
	newPrio := "high"
	req := UpdateTaskRequest{Title: &newTitle, Priority: &newPrio}
	req.Apply(task)

	if task.Title != "New" {
		t.Errorf("Title = %q", task.Title)
	}
	if task.Priority != model.PriorityHigh {
		t.Errorf("Priority = %v", task.Priority)
	}
	if task.Description != "old desc" {
		t.Errorf("untouched description changed: %q", task.Description)
	}
}

func TestUpdateTaskRequestApplyClearDue(t *testing.T) {
	due := time.Now().UTC()
	task := &model.Task{Title: "t", DueAt: &due}

	req := UpdateTaskRequest{ClearDueAt: true}
	req.Apply(task)
	if task.DueAt != nil {
		t.Error("ClearDueAt should nil out DueAt")
	}
}

func TestTransitionRequestValidate(t *testing.T) {
	if errs := (&TransitionRequest{Status: "done"}).Validate(); errs.HasErrors() {
		t.Errorf("valid status rejected: %v", errs)
	}
	if errs := (&TransitionRequest{Status: ""}).Validate(); !errs.HasErrors() {
		t.Error("empty status should fail")
	}
	if errs := (&TransitionRequest{Status: "bogus"}).Validate(); !errs.HasErrors() {
		t.Error("unknown status should fail")
	}
}

func TestCreateProjectRequestValidate(t *testing.T) {
	if errs := (&CreateProjectRequest{Name: "Alpha"}).Validate(); errs.HasErrors() {
		t.Error("valid project rejected")
	}
	if errs := (&CreateProjectRequest{Name: ""}).Validate(); !errs.HasErrors() {
		t.Error("empty name should fail")
	}
	long := CreateProjectRequest{Name: strings.Repeat("n", MaxNameLength+1)}
	if errs := long.Validate(); !errs.HasErrors() {
		t.Error("overlong name should fail")
	}
}

func TestCreateProjectRequestToProject(t *testing.T) {
	req := CreateProjectRequest{Name: " Alpha ", Description: " d ", OwnerID: " o "}
	p := req.ToProject()
	if p.Name != "Alpha" || p.Description != "d" || p.OwnerID != "o" {
		t.Errorf("ToProject did not normalize: %+v", p)
	}
}

func TestUpdateProjectRequestApply(t *testing.T) {
	p := &model.Project{Name: "Old", Description: "keep"}

	name := "New"
	archived := true
	req := UpdateProjectRequest{Name: &name, Archived: &archived}
	req.Apply(p)

	if p.Name != "New" {
		t.Errorf("Name = %q", p.Name)
	}
	if !p.Archived {
		t.Error("Archived should be true")
	}
	if p.Description != "keep" {
		t.Errorf("untouched description changed: %q", p.Description)
	}
}
