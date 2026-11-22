package taskstore

import (
	"errors"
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

func (s *MemoryStore) Get(id string) (task.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	item, ok := s.tasks[id]

	if !ok {
		return task.Task{}, ErrNotFound
	}

	return item, nil
}

func (s *MemoryStore) Create(item task.Task) (task.Task, error) {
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

func (s *MemoryStore) List() []task.Task {
	s.mu.RLock()
	defer s.mu.RUnlock()

	items := make([]task.Task, 0, len(s.tasks))
	for _, item := range s.tasks {
		items = append(items, item)
	}

	return items
}

func (s *MemoryStore) Update(item task.Task) error {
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

func (s *MemoryStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.tasks[id]; !ok {
		return ErrNotFound
	}

	delete(s.tasks, id)

	return nil
}
