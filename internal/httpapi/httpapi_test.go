package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/example/taskflow/internal/config"
	"github.com/example/taskflow/internal/logger"
	"github.com/example/taskflow/internal/model"
)

// newTestServer builds a fully wired server with in-memory persistence and no
// auth, returning the root handler for request testing.
func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	cfg := config.Default()
	cfg.DataFile = "" // memory only
	cfg.AuthToken = ""
	cfg.RateLimit = 0 // disable rate limiting in tests

	log := logger.New(&bytes.Buffer{}, logger.LevelError)
	server, err := NewServer(cfg, log)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = server.Shutdown(t.Context()) })
	return server.httpServer.Handler
}

// doJSON performs a request with an optional JSON body and returns the
// recorder.
func doJSON(t *testing.T, h http.Handler, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(payload)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// createProject is a helper that creates a project and returns its ID.
func createProject(t *testing.T, h http.Handler, name string) string {
	t.Helper()
	rec := doJSON(t, h, http.MethodPost, "/api/v1/projects", map[string]string{"name": name})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create project status = %d body=%s", rec.Code, rec.Body.String())
	}
	var p model.Project
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("unmarshal project: %v", err)
	}
	return p.ID
}

func TestHealthz(t *testing.T) {
	h := newTestServer(t)
	rec := doJSON(t, h, http.MethodGet, "/healthz", nil)
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d", rec.Code)
	}
}

func TestProjectCRUDFlow(t *testing.T) {
	h := newTestServer(t)

	// Create.
	pid := createProject(t, h, "Website")

	// Get.
	rec := doJSON(t, h, http.MethodGet, "/api/v1/projects/"+pid, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}

	// Update.
	rec = doJSON(t, h, http.MethodPut, "/api/v1/projects/"+pid, map[string]string{"name": "Website v2"})
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d body=%s", rec.Code, rec.Body.String())
	}
	var updated model.Project
	_ = json.Unmarshal(rec.Body.Bytes(), &updated)
	if updated.Name != "Website v2" {
		t.Errorf("Name = %q", updated.Name)
	}

	// List.
	rec = doJSON(t, h, http.MethodGet, "/api/v1/projects", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	var env listEnvelope
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	if env.Total != 1 {
		t.Errorf("Total = %d", env.Total)
	}

	// Delete.
	rec = doJSON(t, h, http.MethodDelete, "/api/v1/projects/"+pid, nil)
	if rec.Code != http.StatusNoContent {
		t.Errorf("delete status = %d", rec.Code)
	}

	// Get after delete.
	rec = doJSON(t, h, http.MethodGet, "/api/v1/projects/"+pid, nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("get after delete status = %d", rec.Code)
	}
}

func TestTaskCRUDFlow(t *testing.T) {
	h := newTestServer(t)
	pid := createProject(t, h, "Tasks Project")

	// Create task.
	rec := doJSON(t, h, http.MethodPost, "/api/v1/tasks", map[string]interface{}{
		"project_id": pid,
		"title":      "First task",
		"priority":   "high",
		"tags":       []string{"backend"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create task status = %d body=%s", rec.Code, rec.Body.String())
	}
	var task model.Task
	_ = json.Unmarshal(rec.Body.Bytes(), &task)
	if task.ID == "" || task.Status != model.StatusTodo {
		t.Fatalf("bad task: %+v", task)
	}

	// Get.
	rec = doJSON(t, h, http.MethodGet, "/api/v1/tasks/"+task.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}

	// Update title.
	rec = doJSON(t, h, http.MethodPut, "/api/v1/tasks/"+task.ID, map[string]string{"title": "Renamed"})
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d body=%s", rec.Code, rec.Body.String())
	}

	// Transition to done.
	rec = doJSON(t, h, http.MethodPost, "/api/v1/tasks/"+task.ID+"/transition", map[string]string{"status": "done"})
	if rec.Code != http.StatusOK {
		t.Fatalf("transition status = %d body=%s", rec.Code, rec.Body.String())
	}
	var done model.Task
	_ = json.Unmarshal(rec.Body.Bytes(), &done)
	if done.Status != model.StatusDone || done.CompletedAt == nil {
		t.Errorf("transition result: %+v", done)
	}

	// Stats.
	rec = doJSON(t, h, http.MethodGet, "/api/v1/tasks/stats", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("stats status = %d", rec.Code)
	}
	var stats model.TaskStats
	_ = json.Unmarshal(rec.Body.Bytes(), &stats)
	if stats.Total != 1 || stats.Completed != 1 {
		t.Errorf("stats = %+v", stats)
	}

	// List with filter.
	rec = doJSON(t, h, http.MethodGet, "/api/v1/tasks?project_id="+pid+"&status=done", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	var listEnv listEnvelope
	_ = json.Unmarshal(rec.Body.Bytes(), &listEnv)
	if listEnv.Total != 1 {
		t.Errorf("filtered Total = %d", listEnv.Total)
	}

	// Delete.
	rec = doJSON(t, h, http.MethodDelete, "/api/v1/tasks/"+task.ID, nil)
	if rec.Code != http.StatusNoContent {
		t.Errorf("delete status = %d", rec.Code)
	}
}

func TestTaskCreateValidationFailure(t *testing.T) {
	h := newTestServer(t)

	// Missing project_id and title.
	rec := doJSON(t, h, http.MethodPost, "/api/v1/tasks", map[string]string{})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "details") {
		t.Errorf("response should carry field details: %s", rec.Body.String())
	}
}

func TestTaskCreateUnknownProject(t *testing.T) {
	h := newTestServer(t)
	rec := doJSON(t, h, http.MethodPost, "/api/v1/tasks", map[string]string{
		"project_id": "ghost",
		"title":      "Orphan",
	})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestTaskTransitionConflict(t *testing.T) {
	h := newTestServer(t)
	pid := createProject(t, h, "Conflict")

	rec := doJSON(t, h, http.MethodPost, "/api/v1/tasks", map[string]string{
		"project_id": pid,
		"title":      "Block me",
	})
	var task model.Task
	_ = json.Unmarshal(rec.Body.Bytes(), &task)

	// todo -> blocked
	_ = doJSON(t, h, http.MethodPost, "/api/v1/tasks/"+task.ID+"/transition", map[string]string{"status": "blocked"})

	// blocked -> done is illegal.
	rec = doJSON(t, h, http.MethodPost, "/api/v1/tasks/"+task.ID+"/transition", map[string]string{"status": "done"})
	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d, want 409", rec.Code)
	}
}

func TestProjectDeleteWithTasksConflicts(t *testing.T) {
	h := newTestServer(t)
	pid := createProject(t, h, "Guarded")

	_ = doJSON(t, h, http.MethodPost, "/api/v1/tasks", map[string]string{
		"project_id": pid,
		"title":      "Anchor",
	})

	rec := doJSON(t, h, http.MethodDelete, "/api/v1/projects/"+pid, nil)
	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d, want 409", rec.Code)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	h := newTestServer(t)
	rec := doJSON(t, h, http.MethodPatch, "/api/v1/tasks", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", rec.Code)
	}
}

func TestNotFoundRoute(t *testing.T) {
	h := newTestServer(t)
	rec := doJSON(t, h, http.MethodGet, "/api/v1/tasks/abc/def/ghi", nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestMalformedJSON(t *testing.T) {
	h := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects", strings.NewReader("{invalid"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestUnknownFieldsRejected(t *testing.T) {
	h := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects",
		strings.NewReader(`{"name":"x","bogus_field":1}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestRequestIDHeaderEchoed(t *testing.T) {
	h := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("X-Request-ID", "my-trace")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Header().Get("X-Request-ID") != "my-trace" {
		t.Errorf("X-Request-ID = %q", rec.Header().Get("X-Request-ID"))
	}
}

func TestAuthEnforcedWhenConfigured(t *testing.T) {
	cfg := config.Default()
	cfg.DataFile = ""
	cfg.AuthToken = "topsecret"
	cfg.RateLimit = 0

	log := logger.New(&bytes.Buffer{}, logger.LevelError)
	server, err := NewServer(cfg, log)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer server.Shutdown(t.Context())
	h := server.httpServer.Handler

	// Without token.
	rec := doJSON(t, h, http.MethodGet, "/api/v1/projects", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("no token status = %d, want 401", rec.Code)
	}

	// With wrong token.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong token status = %d, want 401", rec.Code)
	}

	// With correct token.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Header.Set("Authorization", "Bearer topsecret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("valid token status = %d, want 200", rec.Code)
	}
}
