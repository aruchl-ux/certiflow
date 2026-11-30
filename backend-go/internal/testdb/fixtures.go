package testdb

import (
	"context"
	"testing"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/store"
)

func Ptr[T any](v T) *T { return &v }

// CreateUser inserts a user with a bcrypt hash of password and returns its id.
func CreateUser(t testing.TB, st *store.Store, email, role, password string) string {
	t.Helper()
	h, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateUser(context.Background(), store.NewUser{Email: email, PasswordHash: h, Role: role})
	if err != nil {
		t.Fatalf("create user %s: %v", email, err)
	}
	return id
}

// CreateEmployee inserts an employee for userID, filling required fields when empty.
func CreateEmployee(t testing.TB, st *store.Store, userID string, e store.NewEmployee) string {
	t.Helper()
	e.UserID = userID
	if e.EmployeeID == "" {
		e.EmployeeID = "EMP-" + userID[:8]
	}
	if e.FirstName == "" {
		e.FirstName = "Test"
	}
	if e.LastName == "" {
		e.LastName = "User"
	}
	id, err := st.CreateEmployee(context.Background(), e)
	if err != nil {
		t.Fatalf("create employee: %v", err)
	}
	return id
}
