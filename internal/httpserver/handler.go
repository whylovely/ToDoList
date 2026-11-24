package httpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"todoapi/internal/task"
	"todoapi/internal/taskstore"

	"github.com/google/uuid"
)

const maxRequestBody = 1 << 20

type createTaskRequest struct {
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Status      json.RawMessage `json:"status"`
}

func NewHandler(memory *taskstore.MemoryStore) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /tasks", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()

		var statusFilter task.Status
		hasStatus := false

		if values, exists := query["status"]; exists {
			if len(values) != 1 {
				writeAPIError(w, http.StatusBadRequest, "invalid_query", "status must appear once")
				return
			}

			statusFilter = task.Status(values[0])
			if !statusFilter.Valid() {
				writeAPIError(w, http.StatusBadRequest, "invalid_query", "unknown status")
				return
			}
			hasStatus = true
		}

		limit, err := parseQueryInt(query, "limit", 20, 1, 100)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_query", "limit must be between 1 and 100")
			return
		}

		offset, err := parseQueryInt(query, "offset", 0, 0, 0)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_query", "offset must be a non-negative integer")
			return
		}

		items := memory.List()
		filtered := make([]task.Task, 0, len(items))
		for _, item := range items {
			if !hasStatus || item.Status == statusFilter {
				filtered = append(filtered, item)
			}
		}

		sort.Slice(filtered, func(i, j int) bool {
			if filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
				return filtered[i].ID < filtered[j].ID
			}
			return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
		})

		start := offset
		if start > len(filtered) {
			start = len(filtered)
		}

		end := len(filtered)
		if len(filtered)-start > limit {
			end = start + limit
		}
		page := filtered[start:end]

		writeJSON(w, http.StatusOK, map[string]any{
			"items":  page,
			"limit":  limit,
			"offset": offset,
			"count":  len(page),
		})
	})

	mux.HandleFunc("GET /tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		parseID, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_id", "id must be a UUID")
			return
		}

		item, err := memory.Get(parseID.String())
		if errors.Is(err, taskstore.ErrNotFound) {
			writeAPIError(w, http.StatusNotFound, "task_not_found", "task not found")
			return
		}
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "could not get task")
			return
		}

		writeJSON(w, http.StatusOK, item)
	})

	mux.HandleFunc("POST /tasks", func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			writeAPIError(w, http.StatusBadRequest, "invalid_content_type", "Content-Type must be application/json")
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeAPIError(w, http.StatusBadRequest, "request_too_large", "request body exceeds 1 MiB")
			} else {
				writeAPIError(w, http.StatusBadRequest, "invalid_json", "could not read request body")
			}
			return
		}

		body = bytes.TrimSpace(body)
		if len(body) == 0 || body[0] != '{' || !json.Valid(body) {
			writeAPIError(w, http.StatusBadRequest, "invalid_json", "body must be one JSON object")
			return
		}

		var request createTaskRequest
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_json", "request body has invalid fields or values")
			return
		}

		title := strings.TrimSpace(request.Title)
		if title == "" {
			writeAPIError(w, http.StatusBadRequest, "validation_error", "title must be not be empty")
			return
		}

		status := task.StatusTodo
		if len(request.Status) > 0 {
			if bytes.Equal(bytes.TrimSpace(request.Status), []byte("null")) {
				writeAPIError(w, http.StatusBadRequest, "validation_error", "status must be a valid task status")
				return
			}
			if err := json.Unmarshal(request.Status, &status); err != nil || !status.Valid() {
				writeAPIError(w, http.StatusBadRequest, "validation_error", "status must be todo, in_progress or done")
				return
			}
		}

		created, err := memory.Create(task.Task{
			Title:       title,
			Description: request.Description,
			Status:      status,
		})
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "could not create task")
			return
		}

		w.Header().Set("Location", fmt.Sprintf("/tasks/%s", created.ID))
		writeJSON(w, http.StatusCreated, created)
	})

	return mux
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

func parseQueryInt(query url.Values, name string, defaultValue, minValue, maxValue int) (int, error) {
	values, exists := query[name]
	if !exists {
		return defaultValue, nil
	}
	if len(values) != 1 || values[0] == "" {
		return 0, fmt.Errorf("%s must appear once and have a value", name)
	}

	value, err := strconv.Atoi(values[0])
	if err != nil || value < minValue || (maxValue > 0 && value > maxValue) {
		return 0, fmt.Errorf("invalid %s", name)
	}

	return value, nil
}
