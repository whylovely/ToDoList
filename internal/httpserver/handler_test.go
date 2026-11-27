package httpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"todoapi/internal/task"
	"todoapi/internal/taskstore"
)

func TestCreateTask(t *testing.T) {
	handler := NewHandler(taskstore.NewMemoryStore())

	req := httptest.NewRequest(
		http.MethodPost,
		"/tasks",
		strings.NewReader(`{"title":" Проверка теста ","description":"Черновик"}`),
	)
	req.Header.Set("Content-Type", "application/json")

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status: got %d, want %d; body: %s", recorder.Code, http.StatusCreated, recorder.Body.String())
	}

	var created task.Task
	if err := json.NewDecoder(recorder.Body).Decode(&created); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if created.ID == "" {
		t.Fatal("response ID is empty")
	}
	if got, want := created.Title, "Проверка теста"; got != want {
		t.Errorf("title: got %q, want %q", got, want)
	}
	if got, want := recorder.Header().Get("Location"), "/tasks/"+created.ID; got != want {
		t.Errorf("Location: got %q, want %q", got, want)
	}
	if created.Description != "Черновик" {
		t.Errorf("description: got %q, want %q", created.Description, "Черновик")
	}
	if created.Status != task.StatusTodo {
		t.Errorf("status: got %q, want %q", created.Status, task.StatusTodo)
	}
	if created.CreatedAt.IsZero() || !created.CreatedAt.Equal(created.UpdatedAt) {
		t.Errorf("expected equal, non-zero timestamps; created_at=%v updated_at=%v", created.CreatedAt, created.UpdatedAt)
	}
}
