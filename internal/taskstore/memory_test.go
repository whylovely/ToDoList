package taskstore

import (
	"fmt"
	"sync"
	"testing"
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
			created, err := store.Create(task.Task{
				Title:  fmt.Sprintf("Task %d", i),
				Status: task.StatusTodo,
			})
			if err != nil {
				errorsFound <- fmt.Errorf("create: %w", err)
				return
			}

			got, err := store.Get(created.ID)
			if err != nil || got.Title != created.Title {
				errorsFound <- fmt.Errorf("get task %s: got %q, err %v", created.ID, got.Title, err)
				return
			}

			_ = store.List()
			created.Status = task.StatusDone
			if err := store.Update(created); err != nil {
				errorsFound <- fmt.Errorf("update task %s: %w", created.ID, err)
				return
			}
			got, err = store.Get(created.ID)
			if err != nil || got.Status != task.StatusDone {
				errorsFound <- fmt.Errorf("get updated task %s: status %q, err %v", created.ID, got.Status, err)
				return
			}

			if err := store.Delete(created.ID); err != nil {
				errorsFound <- fmt.Errorf("delete task %s: %w", created.ID, err)
				return
			}
			if _, err := store.Get(created.ID); err != ErrNotFound {
				errorsFound <- fmt.Errorf("get deleted task %s: got err %v, want %v", created.ID, err, ErrNotFound)
			}
		}(i)
	}

	wg.Wait()
	close(errorsFound)
	for err := range errorsFound {
		t.Error(err)
	}
	if got := len(store.List()); got != 0 {
		t.Errorf("remaining task count: got %d, want 0", got)
	}
}
