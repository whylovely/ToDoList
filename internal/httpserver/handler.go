package httpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"todoapi/internal/task"
	"todoapi/internal/taskservice"

	"github.com/google/uuid"
)

const maxRequestBody = 1 << 20

type createTaskRequest struct {
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Status      json.RawMessage `json:"status"`
}

type patchTaskRequest struct {
	Title       json.RawMessage `json:"title"`
	Description json.RawMessage `json:"description"`
	Status      json.RawMessage `json:"status"`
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

func NewHandler(memory *taskservice.Service) http.Handler {
	return NewHandlerWithLogger(memory, slog.Default())
}

func NewHandlerWithLogger(memory *taskservice.Service, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("GET /tasks", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()

		var statusFilter task.Status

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

		items, err := memory.List(r.Context(), statusFilter, limit, offset)
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "could not list tasks")
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"items":  items,
			"limit":  limit,
			"offset": offset,
			"count":  len(items),
		})
	})

	mux.HandleFunc("GET /tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		parseID, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_id", "id must be a UUID")
			return
		}

		item, err := memory.Get(r.Context(), parseID.String())
		if errors.Is(err, taskservice.ErrNotFound) {
			writeAPIError(w, http.StatusNotFound, "task_not_found", "task not found")
			return
		}
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "could not get task")
			return
		}

		writeJSON(w, http.StatusOK, item)
	})

	mux.HandleFunc("PATCH /tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		parseID, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_id", "id must be a UUID")
			return
		}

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

		var patch patchTaskRequest
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&patch); err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_json", "request body has invalid fields or values")
			return
		}

		servicePatch, err := decodePatchRequest(patch)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "validation_error", err.Error())
			return
		}

		updated, err := memory.Patch(r.Context(), parseID.String(), servicePatch)
		if err != nil {
			var validationErr taskservice.ValidationError
			switch {
			case errors.As(err, &validationErr):
				writeAPIError(w, http.StatusBadRequest, "validation_error", validationErr.Error())
			case errors.Is(err, taskservice.ErrNotFound):
				writeAPIError(w, http.StatusNotFound, "task_not_found", "task not found")
			default:
				writeAPIError(w, http.StatusInternalServerError, "internal_error", "could not update task")
			}
			return
		}

		writeJSON(w, http.StatusOK, updated)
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

		var status *task.Status
		if len(request.Status) > 0 {
			rawStatus := bytes.TrimSpace(request.Status)
			if bytes.Equal(rawStatus, []byte("null")) {
				writeAPIError(w, http.StatusBadRequest, "validation_error", "status must be a valid task status")
				return
			}

			var parsedStatus task.Status
			if err := json.Unmarshal(rawStatus, &parsedStatus); err != nil {
				writeAPIError(w, http.StatusBadRequest, "validation_error", "status must be todo, in_progress or done")
				return
			}
			status = &parsedStatus
		}

		created, err := memory.Create(r.Context(), taskservice.CreateInput{
			Title:       request.Title,
			Description: request.Description,
			Status:      status,
		})
		if err != nil {
			var validationErr taskservice.ValidationError
			if errors.As(err, &validationErr) {
				writeAPIError(w, http.StatusBadRequest, "validation_error", validationErr.Error())
				return
			}
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "could not create task")
			return
		}

		w.Header().Set("Location", fmt.Sprintf("/tasks/%s", created.ID))
		writeJSON(w, http.StatusCreated, created)
	})

	mux.HandleFunc("DELETE /tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "invalid_id", "id must be a UUID")
			return
		}

		err = memory.Delete(r.Context(), id.String())
		if errors.Is(err, taskservice.ErrNotFound) {
			writeAPIError(w, http.StatusNotFound, "task_not_found", "task not found")
			return
		}

		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "could not delete task")
			return
		}

		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeAPIError(w, http.StatusNotFound, "route_not_found", "route not found")
	})

	return requestLoggingMiddleware(logger, mux)
}

func decodePatchRequest(request patchTaskRequest) (taskservice.Patch, error) {
	var patch taskservice.Patch

	if len(request.Title) > 0 {
		if bytes.Equal(bytes.TrimSpace(request.Title), []byte("null")) {
			return patch, errors.New("title must be a string")
		}
		var value string
		if err := json.Unmarshal(request.Title, &value); err != nil {
			return patch, errors.New("title must be a string")
		}
		patch.Title = &value
	}

	if len(request.Description) > 0 {
		if bytes.Equal(bytes.TrimSpace(request.Description), []byte("null")) {
			return patch, errors.New("description must be a string")
		}
		var value string
		if err := json.Unmarshal(request.Description, &value); err != nil {
			return patch, errors.New("description must be a string")
		}
		patch.Description = &value
	}

	if len(request.Status) > 0 {
		if bytes.Equal(bytes.TrimSpace(request.Status), []byte("null")) {
			return patch, errors.New("status must be a string")
		}
		var value task.Status
		if err := json.Unmarshal(request.Status, &value); err != nil {
			return patch, errors.New("status must be a string")
		}
		patch.Status = &value
	}

	return patch, nil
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
