package taskstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"todoapi/internal/task"

	"github.com/google/uuid"
)

type PostgresStore struct {
	db *sql.DB
}

func NewPostgresStore(db *sql.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

var _ TaskStore = (*PostgresStore)(nil)

func (s *PostgresStore) Get(ctx context.Context, id string) (task.Task, error) {
	var item task.Task
	var status string

	err := s.db.QueryRowContext(
		ctx,
		`SELECT id::text, title, description, status, created_at, updated_at
		FROM tasks
		WHERE id = $1`,
		id,
	).Scan(
		&item.ID, &item.Title, &item.Description, &status, &item.CreatedAt, &item.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return task.Task{}, ErrNotFound
	}
	if err != nil {
		return task.Task{}, fmt.Errorf("get task: %w", err)
	}

	item.Status = task.Status(status)
	return item, nil
}

func (s *PostgresStore) Create(ctx context.Context, item task.Task) (task.Task, error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return task.Task{}, fmt.Errorf("generate task ID: %w", err)
	}

	item.ID = id.String()

	err = s.db.QueryRowContext(
		ctx,
		`INSERT INTO tasks (id, title, description, status)
		VALUES ($1, $2, $3, $4)
		RETURNING created_at, updated_at`,
		item.ID,
		item.Title,
		item.Description,
		string(item.Status),
	).Scan(&item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return task.Task{}, fmt.Errorf("create task: %w", err)
	}

	return item, nil
}

func (s *PostgresStore) List(ctx context.Context, status task.Status, limit, offset int) ([]task.Task, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id::text, title, description, status, created_at, updated_at
		FROM tasks
		WHERE ($1 = '' OR status = $1)
		ORDER BY created_at DESC, id ASC
		LIMIT $2 OFFSET $3`,
		string(status),
		limit,
		offset,
	)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	defer rows.Close()

	items := make([]task.Task, 0)
	for rows.Next() {
		var item task.Task
		var itemStatus string

		if err := rows.Scan(
			&item.ID,
			&item.Title,
			&item.Description,
			&itemStatus,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan task: %w", err)
		}

		item.Status = task.Status(itemStatus)
		items = append(items, item)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tasks: %w", err)
	}

	return items, nil
}

func (s *PostgresStore) Update(ctx context.Context, item task.Task) error {
	result, err := s.db.ExecContext(
		ctx,
		`UPDATE tasks
		SET title = $2,
			description = $3,
			status = $4,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`,
		item.ID,
		item.Title,
		item.Description,
		string(item.Status),
	)
	if err != nil {
		return fmt.Errorf("update task: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check updated task: %w", err)
	}
	if rowsAffected == 0 {
		return ErrNotFound
	}

	return nil
}

func (s *PostgresStore) Delete(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(
		ctx,
		`DELETE FROM tasks WHERE id = $1`,
		id,
	)
	if err != nil {
		return fmt.Errorf("delete task: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check deleted task: %w", err)
	}
	if rowsAffected == 0 {
		return ErrNotFound
	}

	return nil
}
