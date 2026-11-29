package taskservice

import (
	"context"
	"strings"
	"todoapi/internal/task"
	"todoapi/internal/taskstore"
)

type Service struct {
	store taskstore.TaskStore
}

func New(store taskstore.TaskStore) *Service {
	return &Service{store: store}
}

type CreateInput struct {
	Title       string
	Description string
	Status      *task.Status
}

type Patch struct {
	Title       *string
	Description *string
	Status      *task.Status
}

type ValidationError string

func (e ValidationError) Error() string {
	return string(e)
}

func (s *Service) Create(ctx context.Context, input CreateInput) (task.Task, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return task.Task{}, ValidationError("title must not be empty")
	}

	status := task.StatusTodo
	if input.Status != nil {
		status = *input.Status
	}
	if !status.Valid() {
		return task.Task{}, ValidationError("status must be todo, in_progress or done")
	}

	return s.store.Create(ctx, task.Task{
		Title:       title,
		Description: input.Description,
		Status:      status,
	})
}

func (s *Service) Patch(ctx context.Context, id string, patch Patch) (task.Task, error) {
	if patch.Title == nil && patch.Description == nil && patch.Status == nil {
		return task.Task{}, ValidationError("patch body must not be empty")
	}

	current, err := s.store.Get(ctx, id)
	if err != nil {
		return task.Task{}, err
	}

	if patch.Title != nil {
		title := strings.TrimSpace(*patch.Title)
		if title == "" {
			return task.Task{}, ValidationError("title must not be empty")
		}
		current.Title = title
	}

	if patch.Description != nil {
		current.Description = *patch.Description
	}

	if patch.Status != nil {
		if !patch.Status.Valid() {
			return task.Task{}, ValidationError("unknown status")
		}
		current.Status = *patch.Status
	}

	if err := s.store.Update(ctx, current); err != nil {
		return task.Task{}, err
	}

	return s.store.Get(ctx, id)
}

var ErrNotFound = taskstore.ErrNotFound

func (s *Service) Get(ctx context.Context, id string) (task.Task, error) {
	return s.store.Get(ctx, id)
}

func (s *Service) List(ctx context.Context, status task.Status, limit, offset int) ([]task.Task, error) {
	return s.store.List(ctx, status, limit, offset)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	return s.store.Delete(ctx, id)
}
