package model

import (
	"testing"
)

func TestProjectClone(t *testing.T) {
	p := &Project{ID: "p1", Name: "Alpha"}
	cp := p.Clone()
	cp.Name = "Beta"
	if p.Name != "Alpha" {
		t.Error("clone leaked Name mutation")
	}

	var nilProject *Project
	if nilProject.Clone() != nil {
		t.Error("Clone of nil should be nil")
	}
}

func TestProjectNormalize(t *testing.T) {
	p := &Project{Name: "  name  ", Description: " d ", OwnerID: " o "}
	p.Normalize()
	if p.Name != "name" || p.Description != "d" || p.OwnerID != "o" {
		t.Errorf("Normalize failed: %+v", p)
	}
}

func TestProjectFilterMatches(t *testing.T) {
	p := &Project{ID: "p1", Name: "Website Redesign", Description: "New look", OwnerID: "alice", Archived: false}

	tru, fals := true, false
	cases := []struct {
		name   string
		filter ProjectFilter
		want   bool
	}{
		{"empty filter", ProjectFilter{}, true},
		{"owner match", ProjectFilter{OwnerID: "alice"}, true},
		{"owner mismatch", ProjectFilter{OwnerID: "bob"}, false},
		{"archived false matches", ProjectFilter{Archived: &fals}, true},
		{"archived true mismatch", ProjectFilter{Archived: &tru}, false},
		{"query in name", ProjectFilter{Query: "website"}, true},
		{"query in description", ProjectFilter{Query: "new look"}, true},
		{"query miss", ProjectFilter{Query: "mobile"}, false},
	}
	for _, c := range cases {
		if got := c.filter.Matches(p); got != c.want {
			t.Errorf("%s: Matches = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestValidationErrors(t *testing.T) {
	var errs ValidationErrors
	if errs.HasErrors() {
		t.Error("fresh ValidationErrors should have no errors")
	}
	if errs.Error() != "no validation errors" {
		t.Errorf("empty Error() = %q", errs.Error())
	}

	errs.Add("title", "is required")
	errs.Add("priority", "invalid")
	if !errs.HasErrors() {
		t.Error("should have errors after Add")
	}
	want := "title: is required; priority: invalid"
	if errs.Error() != want {
		t.Errorf("Error() = %q, want %q", errs.Error(), want)
	}
}
