package taskstore

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
	"todoapi/internal/task"

	"github.com/google/uuid"
)

type MemoryStore struct {
	mu    sync.RWMutex
	tasks map[string]task.Task
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		tasks: make(map[string]task.Task),
	}
}

var ErrNotFound = errors.New("task not found")

func (s *MemoryStore) Get(ctx context.Context, id string) (task.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	item, ok := s.tasks[id]

	if !ok {
		return task.Task{}, ErrNotFound
	}

	return item, nil
}

func (s *MemoryStore) Create(ctx context.Context, item task.Task) (task.Task, error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return task.Task{}, err
	}

	now := time.Now().UTC()
	item.ID = id.String()
	item.CreatedAt = now
	item.UpdatedAt = now

	s.mu.Lock()
	defer s.mu.Unlock()

	s.tasks[item.ID] = item
	return item, nil
}

func (s *MemoryStore) List(ctx context.Context, status task.Status, limit, offset int) ([]task.Task, error) {
	s.mu.RLock()
	items := make([]task.Task, 0, len(s.tasks))
	for _, item := range s.tasks {
		if status == "" || item.Status == status {
			items = append(items, item)
		}
	}
	s.mu.RUnlock()

	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID < items[j].ID
		}
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})

	if offset >= len(items) {
		return []task.Task{}, nil
	}

	items = items[offset:]
	if limit < len(items) {
		items = items[:limit]
	}

	return items, nil
}

func (s *MemoryStore) Update(ctx context.Context, item task.Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	existing, ok := s.tasks[item.ID]
	if !ok {
		return ErrNotFound
	}

	item.CreatedAt = existing.CreatedAt
	item.UpdatedAt = time.Now().UTC()
	s.tasks[item.ID] = item

	return nil
}

func (s *MemoryStore) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.tasks[id]; !ok {
		return ErrNotFound
	}

	delete(s.tasks, id)

	return nil
}
