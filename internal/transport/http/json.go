package httptransport

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"github.com/letsssgooo/supportsessions/internal/service"
)

const maxJSONBytes = 16 << 10

type errorResponse struct {
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func decodeRequest(w http.ResponseWriter, r *http.Request, target any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Ожидается Content-Type application/json")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBytes))
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "Ожидается корректный JSON")
		return false
	}
	if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "Ожидается один объект JSON")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("write JSON response", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Message: message})
}

func writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	var fields service.FieldErrors
	var conflict service.ConflictError
	switch {
	case errors.As(err, &fields):
		writeJSON(w, http.StatusBadRequest, errorResponse{Message: "Проверьте поля заявки", Fields: fields})
	case errors.Is(err, service.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "Выберите учебный профиль")
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "Действие недоступно для этого профиля")
	case errors.Is(err, service.ErrInvalidTicketNumber):
		writeError(w, http.StatusBadRequest, "Некорректный номер заявки")
	case errors.As(err, &conflict):
		writeError(w, http.StatusConflict, conflict.Error())
	default:
		slog.ErrorContext(r.Context(), "HTTP request failed", "method", r.Method, "error", err)
		writeError(w, http.StatusInternalServerError, "Не удалось выполнить запрос")
	}
}
