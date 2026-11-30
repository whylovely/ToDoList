package httpserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"todoapi/internal/taskservice"
	"todoapi/internal/taskstore"

	"github.com/google/uuid"
	"log/slog"
)

func TestRequestLoggingMiddleware(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	handler := NewHandlerWithLogger(taskservice.New(taskstore.NewMemoryStore()), logger)
	paths := []struct {
		path       string
		wantStatus int
	}{
		{path: "/health", wantStatus: http.StatusOK},
		{path: "/missing", wantStatus: http.StatusNotFound},
	}
	requestIDs := make([]string, 0, len(paths))
	for _, tc := range paths {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if recorder.Code != tc.wantStatus {
			t.Fatalf("%s status: got %d, want %d", tc.path, recorder.Code, tc.wantStatus)
		}
		id := recorder.Header().Get("X-Request-ID")
		if _, err := uuid.Parse(id); err != nil {
			t.Fatalf("X-Request-ID %q is not a UUID: %v", id, err)
		}
		requestIDs = append(requestIDs, id)
	}
	if requestIDs[0] == requestIDs[1] {
		t.Fatalf("requests received the same ID %q", requestIDs[0])
	}

	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("log line count: got %d, want 2; logs: %s", len(lines), logs.String())
	}
	for i, line := range lines {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("decode JSON log: %v", err)
		}
		if record["request_id"] != requestIDs[i] {
			t.Errorf("log request_id: got %v, want %q", record["request_id"], requestIDs[i])
		}
		if record["method"] != http.MethodGet {
			t.Errorf("log method: got %v, want GET", record["method"])
		}
		if record["path"] != paths[i].path {
			t.Errorf("log path: got %v, want %q", record["path"], paths[i].path)
		}
		if record["status"] != float64(paths[i].wantStatus) {
			t.Errorf("log status: got %v, want %d", record["status"], paths[i].wantStatus)
		}
		if _, ok := record["duration"]; !ok {
			t.Errorf("log is missing duration: %v", record)
		}
	}
}

func TestRequestLogDoesNotContainRequestBody(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	handler := NewHandlerWithLogger(taskservice.New(taskstore.NewMemoryStore()), logger)
	req := httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"private task title"}`))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status: got %d, want %d; body: %s", recorder.Code, http.StatusCreated, recorder.Body.String())
	}
	if strings.Contains(logs.String(), "private task title") {
		t.Fatalf("request body leaked into access log: %s", logs.String())
	}
}

func TestRequestLoggingImplicitOKStatus(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	handler := requestLoggingMiddleware(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/implicit-ok", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("response status: got %d, want %d", recorder.Code, http.StatusOK)
	}

	var record map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &record); err != nil {
		t.Fatalf("decode JSON log: %v", err)
	}
	if record["status"] != float64(http.StatusOK) {
		t.Errorf("logged status: got %v, want %d", record["status"], http.StatusOK)
	}
}
