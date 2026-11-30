// Package httpapi holds JSON response helpers and HTTP middleware shared by all handlers.
package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
)

const maxBodyBytes = 5 << 20 // bulk import can be large

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Error writes {"error": msg}, the shape every TS route used.
func Error(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, map[string]string{"error": msg})
}

// InternalError mirrors the TS errorHandler: generic message unless dev.
func InternalError(w http.ResponseWriter, dev bool, err error) {
	body := map[string]any{"success": false, "message": "Internal Server Error"}
	if dev && err != nil {
		body["message"] = err.Error()
	}
	WriteJSON(w, http.StatusInternalServerError, body)
}

func DecodeJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes)).Decode(v)
}
