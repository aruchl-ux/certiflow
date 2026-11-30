package store

import (
	"context"

	"github.com/google/uuid"
)

// InsertAuditLog writes a "SystemAuditLog" row. id has no DB default (Prisma generated it client-side).
func (s *Store) InsertAuditLog(ctx context.Context, actorID, actorRole, action string, targetID *string, details []byte) error {
	var d *string
	if details != nil {
		str := string(details)
		d = &str
	}
	_, err := s.db.Exec(ctx, `INSERT INTO "SystemAuditLog" (id, actor_id, actor_role, action, target_id, details)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb)`, uuid.NewString(), actorID, actorRole, action, targetID, d)
	return err
}
