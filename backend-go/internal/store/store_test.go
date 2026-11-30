package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"certiflow/backend/internal/store"
	"certiflow/backend/internal/testdb"
)

var ctx = context.Background()

func TestUsersCRUD(t *testing.T) {
	st := testdb.New(t)
	id := testdb.CreateUser(t, st, "a@test.com", "EMPLOYEE", "pw1234")

	u, err := st.GetUserByEmail(ctx, "a@test.com")
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != id || u.Role != "EMPLOYEE" || !u.MustChangePassword {
		t.Errorf("user = %+v", u)
	}
	if u.CreatedAt.Location() != time.UTC {
		t.Errorf("CreatedAt location = %v, want UTC", u.CreatedAt.Location())
	}
	if _, err := st.GetUserByEmail(ctx, "missing@test.com"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("missing user err = %v", err)
	}
	if ok, _ := st.EmailExists(ctx, "a@test.com"); !ok {
		t.Error("EmailExists = false")
	}

	if err := st.ChangePassword(ctx, id, "h2"); err != nil {
		t.Fatal(err)
	}
	u, _ = st.GetUserByID(ctx, id)
	if u.Password != "h2" || u.MustChangePassword {
		t.Errorf("after ChangePassword: %+v", u)
	}
	if err := st.ResetPassword(ctx, id, "h3"); err != nil {
		t.Fatal(err)
	}
	u, _ = st.GetUserByID(ctx, id)
	if u.Password != "h3" || !u.MustChangePassword {
		t.Errorf("after ResetPassword: %+v", u)
	}
	if err := st.SetPasswordHash(ctx, "nope", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SetPasswordHash missing = %v", err)
	}

	role := "GENERAL_ADMIN"
	u, err = st.UpdateUser(ctx, id, nil, &role)
	if err != nil || u.Role != "GENERAL_ADMIN" || u.Email != "a@test.com" {
		t.Fatalf("UpdateUser = %+v, %v", u, err)
	}

	if _, err := st.CreateUser(ctx, store.NewUser{Email: "a@test.com", PasswordHash: "x", Role: "EMPLOYEE"}); !store.IsUniqueViolation(err) {
		t.Errorf("duplicate email err = %v", err)
	}
}

func TestEmployeesAndUserList(t *testing.T) {
	st := testdb.New(t)
	uid := testdb.CreateUser(t, st, "e@test.com", "EMPLOYEE", "pw1234")
	adminID := testdb.CreateUser(t, st, "admin@test.com", "GENERAL_ADMIN", "pw1234")
	resigned := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	eid := testdb.CreateEmployee(t, st, uid, store.NewEmployee{
		Prefix: testdb.Ptr("Mr."), Gender: testdb.Ptr("Male"), Salary: testdb.Ptr(50000.5),
		EmploymentDate: testdb.Ptr(time.Date(2022, 7, 1, 0, 0, 0, 0, time.UTC)),
	})
	otherUID := testdb.CreateUser(t, st, "r@test.com", "EMPLOYEE", "pw1234")
	testdb.CreateEmployee(t, st, otherUID, store.NewEmployee{ResignationDate: &resigned})

	e, err := st.GetEmployeeByUserID(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != eid || *e.Prefix != "Mr." || *e.Gender != "Male" || *e.Salary != 50000.5 {
		t.Errorf("employee = %+v", e)
	}

	if err := st.UpdateEmployeeByUserID(ctx, uid, map[string]any{
		"first_name": "Somchai", "salary": (*float64)(nil), "prefix": testdb.Ptr("Ms."),
	}); err != nil {
		t.Fatal(err)
	}
	e, _ = st.GetEmployeeByID(ctx, eid)
	if e.FirstName != "Somchai" || e.Salary != nil || *e.Prefix != "Ms." {
		t.Errorf("after update = %+v", e)
	}
	if err := st.UpdateEmployeeByUserID(ctx, uid, map[string]any{"password": "x"}); err == nil {
		t.Error("non-whitelisted column accepted")
	}

	active, err := st.ListActiveEmployeeIDs(ctx)
	if err != nil || len(active) != 1 || active[0] != eid {
		t.Errorf("active = %v, %v", active, err)
	}

	users, err := st.ListUsersWithEmployee(ctx, "")
	if err != nil || len(users) != 3 {
		t.Fatalf("users = %v, %v", users, err)
	}
	for _, u := range users {
		if u.ID == adminID && u.Employee != nil {
			t.Error("admin should have nil Employee")
		}
		if u.ID == uid && (u.Employee == nil || u.Employee.ID != eid) {
			t.Error("employee user missing Employee")
		}
	}
	admins, _ := st.ListUsersWithEmployee(ctx, "GENERAL_ADMIN")
	if len(admins) != 1 {
		t.Errorf("role filter = %d rows", len(admins))
	}

	err = st.WithTx(ctx, func(tx *store.Store) error {
		if err := tx.DeleteEmployeeByUserID(ctx, uid); err != nil {
			return err
		}
		return tx.DeleteUser(ctx, uid)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetUserByID(ctx, uid); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleted user still present: %v", err)
	}
}

func TestEmployeeNonUTCTimesNormalized(t *testing.T) {
	st := testdb.New(t)
	uid := testdb.CreateUser(t, st, "tz@test.com", "EMPLOYEE", "pw1234")
	bkk := time.FixedZone("ICT", 7*3600)
	eid := testdb.CreateEmployee(t, st, uid, store.NewEmployee{
		EmploymentDate: testdb.Ptr(time.Date(2022, 7, 1, 0, 0, 0, 0, bkk)),
	})
	want := time.Date(2022, 6, 30, 17, 0, 0, 0, time.UTC)
	e, err := st.GetEmployeeByID(ctx, eid)
	if err != nil || e.EmploymentDate == nil || !e.EmploymentDate.Equal(want) {
		t.Fatalf("create: %v, %v", e, err)
	}
	if err := st.UpdateEmployeeByUserID(ctx, uid, map[string]any{"resignation_date": time.Date(2023, 1, 1, 0, 0, 0, 0, bkk)}); err != nil {
		t.Fatal(err)
	}
	e, _ = st.GetEmployeeByID(ctx, eid)
	if e.ResignationDate == nil || !e.ResignationDate.Equal(time.Date(2022, 12, 31, 17, 0, 0, 0, time.UTC)) {
		t.Errorf("update resignation = %v", e.ResignationDate)
	}
}
