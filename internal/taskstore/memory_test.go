package taskstore

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
	"todoapi/internal/task"
)

func TestMemoryStoreConcurrentCRUD(t *testing.T) {
	store := NewMemoryStore()
	const workers = 32
	errorsFound := make(chan error, workers*5)
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			created, err := store.Create(context.Background(), task.Task{
				Title:  fmt.Sprintf("Task %d", i),
				Status: task.StatusTodo,
			})
			if err != nil {
				errorsFound <- fmt.Errorf("create: %w", err)
				return
			}

			got, err := store.Get(context.Background(), created.ID)
			if err != nil || got.Title != created.Title {
				errorsFound <- fmt.Errorf("get task %s: got %q, err %v", created.ID, got.Title, err)
				return
			}

			if _, err := store.List(context.Background(), "", 100, 0); err != nil {
				errorsFound <- fmt.Errorf("list tasks: %w", err)
				return
			}
			created.Status = task.StatusDone
			if err := store.Update(context.Background(), created); err != nil {
				errorsFound <- fmt.Errorf("update task %s: %w", created.ID, err)
				return
			}
			got, err = store.Get(context.Background(), created.ID)
			if err != nil || got.Status != task.StatusDone {
				errorsFound <- fmt.Errorf("get updated task %s: status %q, err %v", created.ID, got.Status, err)
				return
			}

			if err := store.Delete(context.Background(), created.ID); err != nil {
				errorsFound <- fmt.Errorf("delete task %s: %w", created.ID, err)
				return
			}
			if _, err := store.Get(context.Background(), created.ID); err != ErrNotFound {
				errorsFound <- fmt.Errorf("get deleted task %s: got err %v, want %v", created.ID, err, ErrNotFound)
			}
		}(i)
	}

	wg.Wait()
	close(errorsFound)
	for err := range errorsFound {
		t.Error(err)
	}
	items, err := store.List(context.Background(), "", 100, 0)
	if err != nil {
		t.Fatalf("list remaining tasks: %v", err)
	}
	if got := len(items); got != 0 {
		t.Errorf("remaining task count: got %d, want 0", got)
	}
}

func TestMemoryStoreListFilterSortAndPagination(t *testing.T) {
	store := NewMemoryStore()
	base := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	store.tasks = map[string]task.Task{
		"id-b":    {ID: "id-b", Title: "B", Status: task.StatusTodo, CreatedAt: base},
		"id-a":    {ID: "id-a", Title: "A", Status: task.StatusTodo, CreatedAt: base},
		"id-new":  {ID: "id-new", Title: "Newest", Status: task.StatusTodo, CreatedAt: base.Add(time.Minute)},
		"id-done": {ID: "id-done", Title: "Done", Status: task.StatusDone, CreatedAt: base.Add(2 * time.Minute)},
	}

	items, err := store.List(context.Background(), task.StatusTodo, 1, 1)
	if err != nil {
		t.Fatalf("list filtered tasks: %v", err)
	}
	if len(items) != 1 || items[0].ID != "id-a" {
		t.Fatalf("filtered page: got %+v, want only id-a", items)
	}

	items, err = store.List(context.Background(), "", 10, 0)
	if err != nil {
		t.Fatalf("list all tasks: %v", err)
	}
	if len(items) != 4 || items[0].ID != "id-done" || items[1].ID != "id-new" || items[2].ID != "id-a" || items[3].ID != "id-b" {
		t.Fatalf("sorted tasks: got %+v", items)
	}

	items, err = store.List(context.Background(), task.StatusTodo, 10, 10)
	if err != nil {
		t.Fatalf("list beyond end: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("out-of-range page: got %d items, want 0", len(items))
	}
}
