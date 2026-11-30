// Package audit records admin actions. Failures are logged, never returned (same as the TS SystemLogger).
package audit

import (
	"context"
	"encoding/json"
	"log/slog"

	"certiflow/backend/internal/store"
)

type Logger struct {
	st  *store.Store
	log *slog.Logger
}

func New(st *store.Store, log *slog.Logger) *Logger { return &Logger{st: st, log: log} }

// Log writes an audit row. targetID "" is stored as NULL; nil details is stored as NULL.
func (l *Logger) Log(ctx context.Context, actorID, actorRole, action, targetID string, details any) {
	ctx = context.WithoutCancel(ctx)
	var tid *string
	if targetID != "" {
		tid = &targetID
	}
	var b []byte
	if details != nil {
		var err error
		if b, err = json.Marshal(details); err != nil {
			l.log.Error("audit details marshal failed", "action", action, "err", err)
			b = nil
		}
	}
	if err := l.st.InsertAuditLog(ctx, actorID, actorRole, action, tid, b); err != nil {
		l.log.Error("audit write failed", "action", action, "actor", actorID, "err", err)
		return
	}
	l.log.Info("audit", "actor", actorID, "role", actorRole, "action", action)
}
