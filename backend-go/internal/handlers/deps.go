// Package handlers implements the HTTP API with the same contract as the TS backend.
package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"certiflow/backend/internal/audit"
	"certiflow/backend/internal/config"
	"certiflow/backend/internal/httpapi"
	"certiflow/backend/internal/store"
)

type Generator interface {
	Generate(ctx context.Context, requestID string) error
}

type JobSubmitter interface {
	Submit(name string, fn func(context.Context) error) bool
}

type ObjectRemover interface {
	Remove(ctx context.Context, bucket string, names ...string) error
}

type Deps struct {
	Config    config.Config
	Store     *store.Store
	Audit     *audit.Logger
	Generator Generator
	Jobs      JobSubmitter
	Objects   ObjectRemover
	Log       *slog.Logger
	Now       func() time.Time
}

func (d *Deps) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC()
	}
	return time.Now().UTC()
}

// dbError logs the real error and returns a generic 500 (never leak SQL errors).
func (d *Deps) dbError(w http.ResponseWriter, r *http.Request, err error) {
	d.Log.Error("database error", "method", r.Method, "path", r.URL.Path, "err", err)
	httpapi.Error(w, http.StatusInternalServerError, "Database error")
}

func (d *Deps) internal(w http.ResponseWriter, err error) {
	d.Log.Error("internal error", "err", err)
	httpapi.InternalError(w, d.Config.IsDevelopment(), err)
}

// invalid writes the zod-style 400 {"error": msg, "details": details}.
func invalid(w http.ResponseWriter, msg string, details any) {
	httpapi.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": msg, "details": details})
}
