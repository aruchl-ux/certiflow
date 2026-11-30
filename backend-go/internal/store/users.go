package store

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const userCols = `id, email, password, role::text, must_change_password, failed_login_attempts, lockout_until, created_at, updated_at`

func scanUser(row pgx.Row) (*User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.Password, &u.Role, &u.MustChangePassword,
		&u.FailedLoginAttempts, &u.LockoutUntil, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &u, nil
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	return scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+` FROM "User" WHERE email = $1`, email))
}

func (s *Store) GetUserByID(ctx context.Context, id string) (*User, error) {
	return scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+` FROM "User" WHERE id = $1`, id))
}

func (s *Store) EmailExists(ctx context.Context, email string) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM "User" WHERE email = $1)`, email).Scan(&ok)
	return ok, err
}

type NewUser struct {
	Email, PasswordHash, Role string
}

// CreateUser inserts a user (must_change_password defaults to true) and returns its id.
func (s *Store) CreateUser(ctx context.Context, u NewUser) (string, error) {
	id := uuid.NewString()
	_, err := s.db.Exec(ctx, `INSERT INTO "User" (id, email, password, role, updated_at)
		VALUES ($1, $2, $3, $4::"Role", `+nowUTC+`)`, id, u.Email, u.PasswordHash, u.Role)
	return id, err
}

// SetPasswordHash replaces only the hash (legacy → bcrypt upgrade).
func (s *Store) SetPasswordHash(ctx context.Context, id, hash string) error {
	return affected(s.db.Exec(ctx, `UPDATE "User" SET password = $2, updated_at = `+nowUTC+` WHERE id = $1`, id, hash))
}

func (s *Store) ChangePassword(ctx context.Context, id, hash string) error {
	return affected(s.db.Exec(ctx, `UPDATE "User" SET password = $2, must_change_password = false,
		updated_at = `+nowUTC+` WHERE id = $1`, id, hash))
}

func (s *Store) ResetPassword(ctx context.Context, id, hash string) error {
	return affected(s.db.Exec(ctx, `UPDATE "User" SET password = $2, failed_login_attempts = 0,
		lockout_until = NULL, must_change_password = true, updated_at = `+nowUTC+` WHERE id = $1`, id, hash))
}

// UpdateUser sets email and/or role when non-nil.
func (s *Store) UpdateUser(ctx context.Context, id string, email, role *string) (*User, error) {
	return scanUser(s.db.QueryRow(ctx, `UPDATE "User" SET email = COALESCE($2, email),
		role = COALESCE($3::"Role", role), updated_at = `+nowUTC+` WHERE id = $1 RETURNING `+userCols,
		id, email, role))
}

func (s *Store) DeleteUser(ctx context.Context, id string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM "User" WHERE id = $1`, id)
	return err
}

// ListUsersWithEmployee returns users newest first; role "" means all roles.
func (s *Store) ListUsersWithEmployee(ctx context.Context, role string) ([]UserWithEmployee, error) {
	q := `SELECT id, email, role::text, created_at FROM "User"`
	var args []any
	if role != "" {
		q += ` WHERE role::text = $1`
		args = append(args, role)
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY created_at DESC`, args...)
	if err != nil {
		return nil, err
	}
	out := []UserWithEmployee{}
	ids := []string{}
	for rows.Next() {
		var u UserWithEmployee
		if err := rows.Scan(&u.ID, &u.Email, &u.Role, &u.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, u)
		ids = append(ids, u.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	emps, err := s.employeesBy(ctx, "user_id", ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Employee = emps[out[i].ID]
	}
	return out, nil
}
