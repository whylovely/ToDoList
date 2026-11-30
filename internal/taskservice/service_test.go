package taskservice

import (
	"context"
	"errors"
	"testing"
	"time"

	"todoapi/internal/task"
	"todoapi/internal/taskstore"
)

type fakeStore struct {
	tasks       map[string]task.Task
	created     task.Task
	createCalls int
	updated     task.Task
	updateCalls int
	listStatus  task.Status
	listLimit   int
	listOffset  int
	listItems   []task.Task
	createErr   error
	getErr      error
	listErr     error
	updateErr   error
	deleteErr   error
}

func newFakeStore() *fakeStore {
	return &fakeStore{tasks: make(map[string]task.Task)}
}

func (s *fakeStore) Create(_ context.Context, item task.Task) (task.Task, error) {
	s.createCalls++
	s.created = item
	if s.createErr != nil {
		return task.Task{}, s.createErr
	}

	item.ID = "created-id"
	item.CreatedAt = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	item.UpdatedAt = item.CreatedAt
	s.tasks[item.ID] = item
	return item, nil
}

func (s *fakeStore) Get(_ context.Context, id string) (task.Task, error) {
	if s.getErr != nil {
		return task.Task{}, s.getErr
	}
	item, ok := s.tasks[id]
	if !ok {
		return task.Task{}, taskstore.ErrNotFound
	}
	return item, nil
}

func (s *fakeStore) List(_ context.Context, status task.Status, limit, offset int) ([]task.Task, error) {
	s.listStatus = status
	s.listLimit = limit
	s.listOffset = offset
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.listItems, nil
}

func (s *fakeStore) Update(_ context.Context, item task.Task) error {
	s.updateCalls++
	s.updated = item
	if s.updateErr != nil {
		return s.updateErr
	}
	if _, ok := s.tasks[item.ID]; !ok {
		return taskstore.ErrNotFound
	}
	item.UpdatedAt = time.Date(2026, time.January, 1, 0, 1, 0, 0, time.UTC)
	s.tasks[item.ID] = item
	return nil
}

func (s *fakeStore) Delete(_ context.Context, id string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	if _, ok := s.tasks[id]; !ok {
		return taskstore.ErrNotFound
	}
	delete(s.tasks, id)
	return nil
}

var _ taskstore.TaskStore = (*fakeStore)(nil)

func TestCreateTrimsTitleAndDefaultsStatus(t *testing.T) {
	store := newFakeStore()
	service := New(store)

	created, err := service.Create(context.Background(), CreateInput{
		Title:       "  Buy milk  ",
		Description: "Oat milk",
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if store.created.Title != "Buy milk" {
		t.Errorf("stored title = %q, want %q", store.created.Title, "Buy milk")
	}
	if store.created.Status != task.StatusTodo {
		t.Errorf("stored status = %q, want %q", store.created.Status, task.StatusTodo)
	}
	if created.ID != "created-id" || created.Description != "Oat milk" {
		t.Errorf("created task = %+v, want assigned ID and description", created)
	}
}

func TestCreateUsesProvidedStatus(t *testing.T) {
	store := newFakeStore()
	service := New(store)
	status := task.StatusInProgress

	_, err := service.Create(context.Background(), CreateInput{Title: "Task", Status: &status})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if store.created.Status != task.StatusInProgress {
		t.Errorf("stored status = %q, want %q", store.created.Status, task.StatusInProgress)
	}
}

func TestCreateRejectsInvalidInputBeforeStore(t *testing.T) {
	unknownStatus := task.Status("blocked")
	tests := []struct {
		name  string
		input CreateInput
	}{
		{name: "empty title", input: CreateInput{Title: ""}},
		{name: "whitespace title", input: CreateInput{Title: " \t\n "}},
		{name: "unknown status", input: CreateInput{Title: "Task", Status: &unknownStatus}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			_, err := New(store).Create(context.Background(), tt.input)
			var validationErr ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("Create() error = %v, want ValidationError", err)
			}
			if store.createCalls != 0 {
				t.Errorf("store Create() calls = %d, want 0", store.createCalls)
			}
		})
	}
}

func TestCreatePropagatesStoreError(t *testing.T) {
	wantErr := errors.New("storage unavailable")
	store := newFakeStore()
	store.createErr = wantErr

	_, err := New(store).Create(context.Background(), CreateInput{Title: "Task"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Create() error = %v, want wrapped %v", err, wantErr)
	}
}

func TestPatchChangesOnlyProvidedFields(t *testing.T) {
	store := newFakeStore()
	createdAt := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	store.tasks["task-id"] = task.Task{
		ID:          "task-id",
		Title:       "Original title",
		Description: "Original description",
		Status:      task.StatusTodo,
		CreatedAt:   createdAt,
		UpdatedAt:   createdAt,
	}
	newTitle := "  New title  "
	service := New(store)

	updated, err := service.Patch(context.Background(), "task-id", Patch{Title: &newTitle})
	if err != nil {
		t.Fatalf("Patch() error = %v", err)
	}
	if updated.Title != "New title" {
		t.Errorf("updated title = %q, want %q", updated.Title, "New title")
	}
	if updated.Description != "Original description" || updated.Status != task.StatusTodo {
		t.Errorf("PATCH changed omitted fields: %+v", updated)
	}
	if !updated.CreatedAt.Equal(createdAt) {
		t.Errorf("created_at = %v, want unchanged %v", updated.CreatedAt, createdAt)
	}
	if !updated.UpdatedAt.After(createdAt) {
		t.Errorf("updated_at = %v, want after %v", updated.UpdatedAt, createdAt)
	}
	if store.updateCalls != 1 {
		t.Errorf("store Update() calls = %d, want 1", store.updateCalls)
	}
}

func TestPatchRejectsInvalidInputBeforeUpdate(t *testing.T) {
	store := newFakeStore()
	store.tasks["task-id"] = task.Task{ID: "task-id", Title: "Original", Status: task.StatusTodo}
	blankTitle := "  "
	unknownStatus := task.Status("blocked")
	tests := []struct {
		name  string
		patch Patch
	}{
		{name: "empty patch", patch: Patch{}},
		{name: "blank title", patch: Patch{Title: &blankTitle}},
		{name: "unknown status", patch: Patch{Status: &unknownStatus}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store.updateCalls = 0
			_, err := New(store).Patch(context.Background(), "task-id", tt.patch)
			var validationErr ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("Patch() error = %v, want ValidationError", err)
			}
			if store.updateCalls != 0 {
				t.Errorf("store Update() calls = %d, want 0", store.updateCalls)
			}
		})
	}
}

func TestPatchReturnsNotFound(t *testing.T) {
	_, err := New(newFakeStore()).Patch(context.Background(), "missing", Patch{Description: ptr("new")})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Patch() error = %v, want ErrNotFound", err)
	}
}

func TestPatchPropagatesUpdateError(t *testing.T) {
	store := newFakeStore()
	store.tasks["task-id"] = task.Task{ID: "task-id", Title: "Original", Status: task.StatusTodo}
	wantErr := errors.New("storage unavailable")
	store.updateErr = wantErr

	_, err := New(store).Patch(context.Background(), "task-id", Patch{Description: ptr("new")})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Patch() error = %v, want wrapped %v", err, wantErr)
	}
}

func TestGetListAndDeleteDelegateToStore(t *testing.T) {
	store := newFakeStore()
	item := task.Task{ID: "task-id", Title: "Task", Status: task.StatusDone}
	store.tasks[item.ID] = item
	store.listItems = []task.Task{item}
	service := New(store)

	got, err := service.Get(context.Background(), item.ID)
	if err != nil || got.ID != item.ID {
		t.Fatalf("Get() = %+v, %v; want task %q", got, err, item.ID)
	}

	items, err := service.List(context.Background(), task.StatusDone, 7, 3)
	if err != nil || len(items) != 1 || items[0].ID != item.ID {
		t.Fatalf("List() = %+v, %v; want configured item", items, err)
	}
	if store.listStatus != task.StatusDone || store.listLimit != 7 || store.listOffset != 3 {
		t.Errorf("List() args = (%q, %d, %d), want (%q, 7, 3)", store.listStatus, store.listLimit, store.listOffset, task.StatusDone)
	}

	if err := service.Delete(context.Background(), item.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, ok := store.tasks[item.ID]; ok {
		t.Errorf("Delete() left task %q in store", item.ID)
	}
}

func ptr[T any](value T) *T {
	return &value
}
