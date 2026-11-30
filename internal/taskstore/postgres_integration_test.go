package taskstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
	"todoapi/internal/task"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func openIntegrationStore(t *testing.T) (*sql.DB, *PostgresStore) {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL integration test")
	}

	if err := validateIntegrationDatabaseURLs(dsn, os.Getenv("DATABASE_URL")); err != nil {
		t.Fatal(err)
	}

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal("could not open PostgreSQL test database")
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal("could not connect to PostgreSQL test database")
	}

	runGoose(t, dsn, "up")
	return db, NewPostgresStore(db)
}

func validateIntegrationDatabaseURLs(testDSN, applicationDSN string) error {
	testURL, err := url.Parse(testDSN)
	if err != nil || testURL.Scheme != "postgres" && testURL.Scheme != "postgresql" {
		return errors.New("TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	testDatabaseName := strings.TrimPrefix(testURL.Path, "/")
	if !strings.HasSuffix(testDatabaseName, "_test") {
		return errors.New("TEST_DATABASE_URL must point to a database whose name ends in _test")
	}
	if applicationDSN == "" {
		return nil
	}

	applicationURL, err := url.Parse(applicationDSN)
	if err != nil || applicationURL.Scheme != "postgres" && applicationURL.Scheme != "postgresql" {
		return errors.New("DATABASE_URL must be a PostgreSQL URL to safely verify the test database")
	}
	applicationDatabaseName := strings.TrimPrefix(applicationURL.Path, "/")
	if testDatabaseName == applicationDatabaseName {
		return errors.New("TEST_DATABASE_URL must be different from DATABASE_URL")
	}
	return nil
}

func TestValidateIntegrationDatabaseURLs(t *testing.T) {
	tests := []struct {
		name, testDSN, applicationDSN string
		wantErr                       bool
	}{
		{
			name:           "separate test database",
			testDSN:        "postgres://user:pass@localhost:5433/taskapi_test?sslmode=disable",
			applicationDSN: "postgres://user:pass@127.0.0.1:5433/taskapi?sslmode=disable",
		},
		{
			name:           "reject same database through another host alias",
			testDSN:        "postgres://user:pass@127.0.0.1:5433/taskapi_test?sslmode=disable",
			applicationDSN: "postgres://user:pass@localhost:5433/taskapi_test?sslmode=disable",
			wantErr:        true,
		},
		{
			name:    "reject non-test database",
			testDSN: "postgres://user:pass@localhost:5433/taskapi?sslmode=disable",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateIntegrationDatabaseURLs(tt.testDSN, tt.applicationDSN)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateIntegrationDatabaseURLs() error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestPostgresStoreCRUDAndNotFound(t *testing.T) {
	db, store := openIntegrationStore(t)
	ctx := context.Background()

	created, err := store.Create(ctx, task.Task{
		Title:       "Integration task",
		Description: "Created in the isolated test database",
		Status:      task.StatusTodo,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(context.Background(), `DELETE FROM tasks WHERE id = $1`, created.ID) })
	if created.ID == "" || created.CreatedAt.IsZero() || !created.CreatedAt.Equal(created.UpdatedAt) {
		t.Fatalf("Create() returned incomplete identity or timestamps: %+v", created)
	}

	got, err := store.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.Title != created.Title || got.Description != created.Description || got.Status != created.Status {
		t.Errorf("Get() = %+v, want %+v", got, created)
	}

	previousUpdatedAt := time.Now().Add(-time.Minute).UTC()
	if _, err := db.ExecContext(ctx, `UPDATE tasks SET created_at = $1, updated_at = $1 WHERE id = $2`, previousUpdatedAt, created.ID); err != nil {
		t.Fatalf("set deterministic prior timestamp: %v", err)
	}
	created.Title = "Updated integration task"
	created.Status = task.StatusDone
	if err := store.Update(ctx, created); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	got, err = store.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("Get() after Update() error = %v", err)
	}
	if got.Title != created.Title || got.Status != task.StatusDone || !got.UpdatedAt.After(previousUpdatedAt) {
		t.Errorf("updated task = %+v, want changed fields and advanced updated_at", got)
	}

	if err := store.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := store.Get(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get() after Delete() error = %v, want ErrNotFound", err)
	}

	missingID := "00000000-0000-0000-0000-000000000001"
	if _, err := store.Get(ctx, missingID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get() missing ID error = %v, want ErrNotFound", err)
	}
	if err := store.Update(ctx, task.Task{ID: missingID, Title: "Missing", Status: task.StatusTodo}); !errors.Is(err, ErrNotFound) {
		t.Errorf("Update() missing ID error = %v, want ErrNotFound", err)
	}
	if err := store.Delete(ctx, missingID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete() missing ID error = %v, want ErrNotFound", err)
	}
}

func TestPostgresStoreListFilterOrderAndPagination(t *testing.T) {
	db, store := openIntegrationStore(t)
	ctx := context.Background()
	// This database is explicitly reserved for integration tests, so remove
	// leftovers from interrupted runs before asserting global list ordering.
	if _, err := db.ExecContext(ctx, `DELETE FROM tasks`); err != nil {
		t.Fatalf("clear leftover test tasks: %v", err)
	}
	created := make([]task.Task, 0, 4)
	cleanup := func() {
		for _, item := range created {
			_, _ = db.ExecContext(context.Background(), `DELETE FROM tasks WHERE id = $1`, item.ID)
		}
	}
	t.Cleanup(cleanup)

	base := time.Date(2026, time.January, 2, 12, 0, 0, 0, time.UTC)
	fixtures := []struct {
		title     string
		status    task.Status
		createdAt time.Time
	}{
		{title: "Older todo", status: task.StatusTodo, createdAt: base},
		{title: "Tie todo A", status: task.StatusTodo, createdAt: base.Add(time.Minute)},
		{title: "Tie todo B", status: task.StatusTodo, createdAt: base.Add(time.Minute)},
		{title: "Newest done", status: task.StatusDone, createdAt: base.Add(2 * time.Minute)},
	}
	for _, fixture := range fixtures {
		item, err := store.Create(ctx, task.Task{Title: fixture.title, Status: fixture.status})
		if err != nil {
			t.Fatalf("Create(%q) error = %v", fixture.title, err)
		}
		created = append(created, item)
		if _, err := db.ExecContext(ctx, `UPDATE tasks SET created_at = $1 WHERE id = $2`, fixture.createdAt, item.ID); err != nil {
			t.Fatalf("set deterministic created_at: %v", err)
		}
	}

	wantTodo := make([]task.Task, 0, 3)
	wantAll := make([]task.Task, 0, len(created))
	for i, item := range created {
		item.CreatedAt = fixtures[i].createdAt
		wantAll = append(wantAll, item)
		if item.Status == task.StatusTodo {
			wantTodo = append(wantTodo, item)
		}
	}
	byCreatedAndID := func(items []task.Task) {
		sort.Slice(items, func(i, j int) bool {
			if items[i].CreatedAt.Equal(items[j].CreatedAt) {
				return items[i].ID < items[j].ID
			}
			return items[i].CreatedAt.After(items[j].CreatedAt)
		})
	}
	byCreatedAndID(wantTodo)
	byCreatedAndID(wantAll)

	page, err := store.List(ctx, task.StatusTodo, 1, 1)
	if err != nil {
		t.Fatalf("List() filtered page error = %v", err)
	}
	if len(page) != 1 || page[0].ID != wantTodo[1].ID {
		t.Fatalf("List() filtered page = %+v, want task %q", page, wantTodo[1].ID)
	}

	all, err := store.List(ctx, "", 10, 0)
	if err != nil {
		t.Fatalf("List() all error = %v", err)
	}
	if len(all) != len(wantAll) {
		t.Fatalf("List() all length = %d, want %d", len(all), len(wantAll))
	}
	for i := range wantAll {
		if all[i].ID != wantAll[i].ID {
			t.Errorf("List() all item %d ID = %q, want %q", i, all[i].ID, wantAll[i].ID)
		}
	}

	empty, err := store.List(ctx, task.StatusTodo, 10, 10)
	if err != nil {
		t.Fatalf("List() out-of-range page error = %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("List() out-of-range page length = %d, want 0", len(empty))
	}
}

func TestPostgresStoreEnforcesSchemaConstraints(t *testing.T) {
	_, store := openIntegrationStore(t)
	ctx := context.Background()

	if _, err := store.Create(ctx, task.Task{Title: "", Status: task.StatusTodo}); err == nil {
		t.Error("Create() with an empty title succeeded, want database constraint error")
	}
	if _, err := store.Create(ctx, task.Task{Title: "Invalid status", Status: task.Status("blocked")}); err == nil {
		t.Error("Create() with an unknown status succeeded, want database constraint error")
	}
}

func TestPostgresStoreHonorsCanceledContext(t *testing.T) {
	_, store := openIntegrationStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := store.Get(ctx, "00000000-0000-0000-0000-000000000001")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Get() with canceled context error = %v, want context.Canceled", err)
	}
}

func TestPostgresMigrationsUpDownUp(t *testing.T) {
	db, _ := openIntegrationStore(t)
	dsn := os.Getenv("TEST_DATABASE_URL")

	t.Cleanup(func() {
		if err := runGooseCommand(dsn, "up"); err != nil {
			t.Errorf("restore test schema with goose up: %v", err)
		}
	})

	runGoose(t, dsn, "down-to", "0")
	assertTasksTable(t, db, false)

	runGoose(t, dsn, "up")
	assertTasksTable(t, db, true)
	assertTasksSchema(t, db)

	runGoose(t, dsn, "down")
	assertTasksTable(t, db, false)

	runGoose(t, dsn, "up")
	assertTasksTable(t, db, true)
	assertTasksSchema(t, db)
}

func assertTasksTable(t *testing.T, db *sql.DB, want bool) {
	t.Helper()
	var exists bool
	if err := db.QueryRow(`SELECT to_regclass('public.tasks') IS NOT NULL`).Scan(&exists); err != nil {
		t.Fatalf("check tasks table: %v", err)
	}
	if exists != want {
		t.Fatalf("tasks table exists = %t, want %t", exists, want)
	}
}

func assertTasksSchema(t *testing.T, db *sql.DB) {
	t.Helper()
	var columns int
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'tasks'`).Scan(&columns); err != nil {
		t.Fatalf("count tasks columns: %v", err)
	}
	if columns != 6 {
		t.Errorf("tasks columns = %d, want 6", columns)
	}

	var indexExists bool
	if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND tablename = 'tasks' AND indexname = 'tasks_status_created_at_id_idx')`).Scan(&indexExists); err != nil {
		t.Fatalf("check tasks index: %v", err)
	}
	if !indexExists {
		t.Error("tasks status/order index is missing")
	}

	var constraints int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pg_constraint WHERE conrelid = 'public.tasks'::regclass AND conname IN ('tasks_title_check', 'tasks_status_check')`).Scan(&constraints); err != nil {
		t.Fatalf("check tasks constraints: %v", err)
	}
	if constraints != 2 {
		t.Errorf("tasks check constraints = %d, want 2", constraints)
	}
}

func runGoose(t *testing.T, dsn string, args ...string) {
	t.Helper()
	if err := runGooseCommand(dsn, args...); err != nil {
		t.Fatalf("goose %s failed: %v", strings.Join(args, " "), err)
	}
}

func runGooseCommand(dsn string, args ...string) error {
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		return errors.New("locate integration test source")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(sourceFile), "../.."))
	cmd := exec.Command("goose", args...)
	cmd.Dir = root
	cmd.Env = environmentWithoutGooseSettings(os.Environ())
	cmd.Env = append(cmd.Env,
		"GOOSE_DRIVER=postgres",
		"GOOSE_DBSTRING="+dsn,
		"GOOSE_MIGRATION_DIR=./db/migrations",
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, redactTestOutput(string(output), dsn))
	}
	return nil
}

func environmentWithoutGooseSettings(environment []string) []string {
	clean := make([]string, 0, len(environment))
	for _, entry := range environment {
		if strings.HasPrefix(entry, "GOOSE_DRIVER=") || strings.HasPrefix(entry, "GOOSE_DBSTRING=") || strings.HasPrefix(entry, "GOOSE_MIGRATION_DIR=") {
			continue
		}
		clean = append(clean, entry)
	}
	return clean
}

func redactTestOutput(output, dsn string) string {
	output = strings.ReplaceAll(output, dsn, "[redacted database URL]")
	parsed, err := url.Parse(dsn)
	if err == nil && parsed.User != nil {
		if password, ok := parsed.User.Password(); ok && password != "" {
			output = strings.ReplaceAll(output, password, "[redacted]")
		}
	}
	return strings.TrimSpace(output)
}
