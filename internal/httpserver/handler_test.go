package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"
	"todoapi/internal/task"
	"todoapi/internal/taskservice"
	"todoapi/internal/taskstore"
)

func TestCreateTask(t *testing.T) {
	handler := NewHandler(taskservice.New(taskstore.NewMemoryStore()))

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
	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type: got %q, want %q", got, "application/json")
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

func TestGetTask(t *testing.T) {
	store := taskstore.NewMemoryStore()
	want, err := store.Create(context.Background(), task.Task{
		Title:       "Проверить GET",
		Description: "Тестовая задача",
		Status:      task.StatusTodo,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	handler := NewHandler(taskservice.New(store))
	req := httptest.NewRequest(http.MethodGet, "/tasks/"+want.ID, nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status: got %d, want %d; body: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type: got %q, want %q", got, "application/json")
	}

	var got task.Task
	if err := json.NewDecoder(recorder.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.ID != want.ID || got.Title != want.Title || got.Description != want.Description || got.Status != want.Status {
		t.Errorf("task: got %+v, want %+v", got, want)
	}
}

type failingGetStore struct {
	taskstore.TaskStore
	err error
}

func (s failingGetStore) Get(context.Context, string) (task.Task, error) {
	return task.Task{}, s.err
}

func TestDatabaseErrorDetailsAreNotExposed(t *testing.T) {
	internalErr := errors.New("postgres query failed: password=sample-secret SQLSTATE 08006")
	store := failingGetStore{TaskStore: taskstore.NewMemoryStore(), err: internalErr}
	handler := NewHandler(taskservice.New(store))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/tasks/00000000-0000-0000-0000-000000000001", nil)

	handler.ServeHTTP(recorder, request)

	assertAPIError(t, recorder, http.StatusInternalServerError, "internal_error")
	if strings.Contains(recorder.Body.String(), internalErr.Error()) || strings.Contains(recorder.Body.String(), "sample-secret") {
		t.Errorf("response exposed internal database error: %s", recorder.Body.String())
	}
}

func TestListTasks(t *testing.T) {
	store := taskstore.NewMemoryStore()
	created := make([]task.Task, 0, 3)
	for _, item := range []task.Task{
		{Title: "Первая задача", Status: task.StatusTodo},
		{Title: "Завершённая задача", Status: task.StatusDone},
		{Title: "Вторая задача", Status: task.StatusTodo},
	} {
		got, err := store.Create(context.Background(), item)
		if err != nil {
			t.Fatalf("create task: %v", err)
		}
		created = append(created, got)
	}

	wantTodo := make([]task.Task, 0, 2)
	for _, item := range created {
		if item.Status == task.StatusTodo {
			wantTodo = append(wantTodo, item)
		}
	}
	sort.Slice(wantTodo, func(i, j int) bool {
		if wantTodo[i].CreatedAt.Equal(wantTodo[j].CreatedAt) {
			return wantTodo[i].ID < wantTodo[j].ID
		}
		return wantTodo[i].CreatedAt.After(wantTodo[j].CreatedAt)
	})

	handler := NewHandler(taskservice.New(store))
	req := httptest.NewRequest(http.MethodGet, "/tasks?status=todo&limit=1&offset=1", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status: got %d, want %d; body: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type: got %q, want %q", got, "application/json")
	}

	var got struct {
		Items  []task.Task `json:"items"`
		Count  int         `json:"count"`
		Limit  int         `json:"limit"`
		Offset int         `json:"offset"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Count != 1 || got.Limit != 1 || got.Offset != 1 {
		t.Errorf("pagination metadata: got count=%d limit=%d offset=%d, want 1, 1, 1", got.Count, got.Limit, got.Offset)
	}
	if len(got.Items) != 1 {
		t.Fatalf("items length: got %d, want 1", len(got.Items))
	}
	if got.Items[0].ID != wantTodo[1].ID {
		t.Errorf("item ID: got %q, want %q", got.Items[0].ID, wantTodo[1].ID)
	}
}

func TestPatchTask(t *testing.T) {
	store := taskstore.NewMemoryStore()
	want, err := store.Create(context.Background(), task.Task{
		Title:       "Исходное название",
		Description: "Исходное описание",
		Status:      task.StatusTodo,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	handler := NewHandler(taskservice.New(store))
	time.Sleep(time.Millisecond)
	req := httptest.NewRequest(http.MethodPatch, "/tasks/"+want.ID, strings.NewReader(`{"status":"done"}`))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status: got %d, want %d; body: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type: got %q, want %q", got, "application/json")
	}

	var got task.Task
	if err := json.NewDecoder(recorder.Body).Decode(&got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Status != task.StatusDone {
		t.Errorf("status: got %q, want %q", got.Status, task.StatusDone)
	}
	if got.Title != want.Title || got.Description != want.Description {
		t.Errorf("PATCH changed fields that were not sent: got title=%q description=%q", got.Title, got.Description)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("created_at changed: got %v, want %v", got.CreatedAt, want.CreatedAt)
	}
	if !got.UpdatedAt.After(want.UpdatedAt) {
		t.Errorf("updated_at was not advanced: got %v, was %v", got.UpdatedAt, want.UpdatedAt)
	}
}

func TestDeleteTask(t *testing.T) {
	store := taskstore.NewMemoryStore()
	created, err := store.Create(context.Background(), task.Task{
		Title:  "Удалить задачу",
		Status: task.StatusTodo,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	handler := NewHandler(taskservice.New(store))
	deleteReq := httptest.NewRequest(http.MethodDelete, "/tasks/"+created.ID, nil)
	deleteRecorder := httptest.NewRecorder()
	handler.ServeHTTP(deleteRecorder, deleteReq)

	if deleteRecorder.Code != http.StatusNoContent {
		t.Fatalf("DELETE status: got %d, want %d; body: %s", deleteRecorder.Code, http.StatusNoContent, deleteRecorder.Body.String())
	}
	if deleteRecorder.Body.Len() != 0 {
		t.Errorf("DELETE body should be empty, got %q", deleteRecorder.Body.String())
	}

	getReq := httptest.NewRequest(http.MethodGet, "/tasks/"+created.ID, nil)
	getRecorder := httptest.NewRecorder()
	handler.ServeHTTP(getRecorder, getReq)
	if getRecorder.Code != http.StatusNotFound {
		t.Errorf("GET after DELETE status: got %d, want %d; body: %s", getRecorder.Code, http.StatusNotFound, getRecorder.Body.String())
	}
}

func TestPostTaskErrors(t *testing.T) {
	largeBody := `{"title":"` + strings.Repeat("a", 1<<20) + `"}`
	tests := []struct {
		name        string
		contentType string
		body        string
		wantCode    string
	}{
		{name: "invalid JSON", contentType: "application/json", body: `{`, wantCode: "invalid_json"},
		{name: "missing Content-Type", body: `{"title":"Task"}`, wantCode: "invalid_content_type"},
		{name: "wrong Content-Type", contentType: "text/plain", body: `{"title":"Task"}`, wantCode: "invalid_content_type"},
		{name: "body too large", contentType: "application/json", body: largeBody, wantCode: "request_too_large"},
		{name: "unknown field", contentType: "application/json", body: `{"title":"Task","extra":true}`, wantCode: "invalid_json"},
		{name: "blank title", contentType: "application/json", body: `{"title":"  "}`, wantCode: "validation_error"},
		{name: "unknown status", contentType: "application/json", body: `{"title":"Task","status":"blocked"}`, wantCode: "validation_error"},
		{name: "null status", contentType: "application/json", body: `{"title":"Task","status":null}`, wantCode: "validation_error"},
		{name: "wrong status type", contentType: "application/json", body: `{"title":"Task","status":42}`, wantCode: "validation_error"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := NewHandler(taskservice.New(taskstore.NewMemoryStore()))
			req := httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(tt.body))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, req)
			assertAPIError(t, recorder, http.StatusBadRequest, tt.wantCode)
		})
	}
}

func TestPatchTaskErrors(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		wantCode    string
	}{
		{name: "invalid JSON", contentType: "application/json", body: `{`, wantCode: "invalid_json"},
		{name: "missing Content-Type", body: `{"status":"done"}`, wantCode: "invalid_content_type"},
		{name: "wrong Content-Type", contentType: "text/plain", body: `{"status":"done"}`, wantCode: "invalid_content_type"},
		{name: "body too large", contentType: "application/json", body: `{"title":"` + strings.Repeat("a", 1<<20) + `"}`, wantCode: "request_too_large"},
		{name: "unknown field", contentType: "application/json", body: `{"unexpected":true}`, wantCode: "invalid_json"},
		{name: "empty patch", contentType: "application/json", body: `{}`, wantCode: "validation_error"},
		{name: "blank title", contentType: "application/json", body: `{"title":"  "}`, wantCode: "validation_error"},
		{name: "null title", contentType: "application/json", body: `{"title":null}`, wantCode: "validation_error"},
		{name: "null description", contentType: "application/json", body: `{"description":null}`, wantCode: "validation_error"},
		{name: "null status", contentType: "application/json", body: `{"status":null}`, wantCode: "validation_error"},
		{name: "wrong title type", contentType: "application/json", body: `{"title":42}`, wantCode: "validation_error"},
		{name: "wrong description type", contentType: "application/json", body: `{"description":42}`, wantCode: "validation_error"},
		{name: "wrong status type", contentType: "application/json", body: `{"status":42}`, wantCode: "validation_error"},
		{name: "unknown status", contentType: "application/json", body: `{"status":"blocked"}`, wantCode: "validation_error"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := taskstore.NewMemoryStore()
			created, err := store.Create(context.Background(), task.Task{Title: "Original", Description: "Keep", Status: task.StatusTodo})
			if err != nil {
				t.Fatalf("create task: %v", err)
			}
			handler := NewHandler(taskservice.New(store))
			req := httptest.NewRequest(http.MethodPatch, "/tasks/"+created.ID, strings.NewReader(tt.body))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, req)
			assertAPIError(t, recorder, http.StatusBadRequest, tt.wantCode)

			unchanged, err := store.Get(context.Background(), created.ID)
			if err != nil {
				t.Fatalf("get task after rejected patch: %v", err)
			}
			if unchanged.Title != created.Title || unchanged.Description != created.Description || unchanged.Status != created.Status {
				t.Errorf("invalid PATCH changed task: got %+v, want %+v", unchanged, created)
			}
		})
	}
}

func TestListTasksInvalidQueries(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{name: "unknown status", path: "/tasks?status=blocked"},
		{name: "repeated status", path: "/tasks?status=todo&status=done"},
		{name: "zero limit", path: "/tasks?limit=0"},
		{name: "negative offset", path: "/tasks?offset=-1"},
		{name: "repeated limit", path: "/tasks?limit=1&limit=2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := NewHandler(taskservice.New(taskstore.NewMemoryStore()))
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tt.path, nil))
			assertAPIError(t, recorder, http.StatusBadRequest, "invalid_query")
		})
	}
}

func TestTaskIDAndRouteErrors(t *testing.T) {
	tests := []struct {
		name     string
		method   string
		path     string
		wantCode int
		apiCode  string
	}{
		{name: "invalid task ID", method: http.MethodGet, path: "/tasks/not-a-uuid", wantCode: http.StatusBadRequest, apiCode: "invalid_id"},
		{name: "invalid task ID on PATCH", method: http.MethodPatch, path: "/tasks/not-a-uuid", wantCode: http.StatusBadRequest, apiCode: "invalid_id"},
		{name: "invalid task ID on DELETE", method: http.MethodDelete, path: "/tasks/not-a-uuid", wantCode: http.StatusBadRequest, apiCode: "invalid_id"},
		{name: "missing task", method: http.MethodGet, path: "/tasks/00000000-0000-0000-0000-000000000001", wantCode: http.StatusNotFound, apiCode: "task_not_found"},
		{name: "unknown route", method: http.MethodGet, path: "/nope", wantCode: http.StatusNotFound, apiCode: "route_not_found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := NewHandler(taskservice.New(taskstore.NewMemoryStore()))
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(tt.method, tt.path, nil))
			assertAPIError(t, recorder, tt.wantCode, tt.apiCode)
		})
	}
}

func assertAPIError(t *testing.T, recorder *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if recorder.Code != wantStatus {
		t.Fatalf("status: got %d, want %d; body: %s", recorder.Code, wantStatus, recorder.Body.String())
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type: got %q, want %q", got, "application/json")
	}
	var response struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if response.Error.Code != wantCode || response.Error.Message == "" {
		t.Errorf("error payload: got %+v, want code %q and non-empty message", response.Error, wantCode)
	}
}
