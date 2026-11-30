// Command seed upserts the three demo users (password admin123), like prisma/seed.ts.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/google/uuid"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "seed failed:", err)
		os.Exit(1)
	}
}

func run() error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, url)
	if err != nil {
		return err
	}
	defer st.Close()

	hash, err := auth.HashPassword("admin123")
	if err != nil {
		return err
	}
	users := []struct{ email, role string }{
		{"super@certiflow.com", "SUPER_ADMIN"},
		{"admin@certiflow.com", "GENERAL_ADMIN"},
		{"somchai@certiflow.com", "EMPLOYEE"},
	}
	ids := map[string]string{}
	for _, u := range users {
		var id string
		err := st.Pool().QueryRow(ctx, `INSERT INTO "User" (id, email, password, role, must_change_password, updated_at)
			VALUES ($1, $2, $3, $4::"Role", false, (now() AT TIME ZONE 'UTC'))
			ON CONFLICT (email) DO UPDATE SET password = EXCLUDED.password, updated_at = EXCLUDED.updated_at
			RETURNING id`, uuid.NewString(), u.email, hash, u.role).Scan(&id)
		if err != nil {
			return fmt.Errorf("upsert %s: %w", u.email, err)
		}
		ids[u.email] = id
		fmt.Printf("user %-24s %-14s %s\n", u.email, u.role, id)
	}
	_, err = st.Pool().Exec(ctx, `INSERT INTO "Employee" (id, employee_id, first_name, last_name, department, position, user_id, updated_at)
		VALUES ($1, 'EMP-10293', 'Somchai', 'Jaidee', 'Engineering', 'Software Developer', $2, (now() AT TIME ZONE 'UTC'))
		ON CONFLICT (user_id) DO NOTHING`, uuid.NewString(), ids["somchai@certiflow.com"])
	if err != nil {
		return fmt.Errorf("seed employee: %w", err)
	}
	fmt.Println("seeding finished")
	return nil
}
