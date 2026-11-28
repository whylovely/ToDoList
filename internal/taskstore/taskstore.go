package taskstore

import (
	"context"
	"todoapi/internal/task"
)

type TaskStore interface {
	Create(ctx context.Context, item task.Task) (task.Task, error)
	Get(ctx context.Context, id string) (task.Task, error)
	List(ctx context.Context, status task.Status, limit, offset int) ([]task.Task, error)
	Update(ctx context.Context, item task.Task) error
	Delete(ctx context.Context, id string) error
}
