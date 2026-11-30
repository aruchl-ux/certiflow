package audit_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"certiflow/backend/internal/audit"
	"certiflow/backend/internal/testdb"
)

func TestLog(t *testing.T) {
	st := testdb.New(t)
	l := audit.New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()
	l.Log(ctx, "u1", "SUPER_ADMIN", "USER_CREATED", "t1", map[string]string{"role": "EMPLOYEE"})
	l.Log(ctx, "u1", "SUPER_ADMIN", "BULK_IMPORT", "", nil)

	var withTarget, withoutTarget int
	st.Pool().QueryRow(ctx, `SELECT count(*) FROM "SystemAuditLog" WHERE target_id = 't1' AND details->>'role' = 'EMPLOYEE'`).Scan(&withTarget)
	st.Pool().QueryRow(ctx, `SELECT count(*) FROM "SystemAuditLog" WHERE target_id IS NULL AND details IS NULL`).Scan(&withoutTarget)
	if withTarget != 1 || withoutTarget != 1 {
		t.Errorf("rows: target=%d none=%d", withTarget, withoutTarget)
	}
}
