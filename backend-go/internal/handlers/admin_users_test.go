package handlers

import (
	"context"
	"strings"
	"testing"

	"certiflow/backend/internal/store"
)

var bg = context.Background()

func TestCreateUser(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	rec := e.do("POST", "/api/admin/users", s.adminTok, map[string]any{
		"email": "new@test.com", "role": "EMPLOYEE", "emp_id": "EMP-9", "prefix": "mrs", "first_name": "Ann",
		"last_name": "Lee", "gender": "f", "thai_id": "9999988887777", "salary": "42000", "employment_date": "2024-02-01",
	})
	expect(t, rec, 201, `"defaultPassword":"887777"`)
	out := decode[map[string]string](t, rec)
	e.login("new@test.com", "887777")
	emp, err := e.st.GetEmployeeByUserID(bg, out["userId"])
	if err != nil || *emp.Prefix != "Mrs." || *emp.Gender != "Female" || *emp.Salary != 42000 || emp.EmployeeID != "EMP-9" {
		t.Errorf("employee = %+v, %v", emp, err)
	}
	if auditCount(t, e.st, "USER_CREATED") != 1 {
		t.Error("no audit row")
	}

	expect(t, e.do("POST", "/api/admin/users", s.adminTok, map[string]any{"email": "x@test.com", "role": "GENERAL_ADMIN"}), 403, "Forbidden: General Admins can only create Employees")
	expect(t, e.do("POST", "/api/admin/users", s.superTok, map[string]any{"email": "x@test.com", "role": "SUPER_ADMIN"}), 403, "Forbidden: Super Admins must be created via direct database access")
	expect(t, e.do("POST", "/api/admin/users", s.superTok, map[string]any{"email": "new@test.com", "role": "EMPLOYEE"}), 400, "User with this email already exists")
	expect(t, e.do("POST", "/api/admin/users", s.superTok, map[string]any{"email": "bad", "role": "EMPLOYEE"}), 400, "Invalid payload")
	expect(t, e.do("POST", "/api/admin/users", s.superTok, map[string]any{"email": "ga@test.com", "role": "GENERAL_ADMIN"}), 201, `"defaultPassword":"admin123"`)
	expect(t, e.do("POST", "/api/admin/users", s.superTok, map[string]any{"email": "dup@test.com", "role": "EMPLOYEE", "emp_id": "EMP-9"}), 409, "already exists")
}

func TestListUsers(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	rec := e.do("GET", "/api/admin/users", s.adminTok, nil)
	expect(t, rec, 200, `"Employee":null`)
	if strings.Contains(rec.Body.String(), "password") {
		t.Fatal("password leaked in user list")
	}
	list := decode[[]store.UserWithEmployee](t, rec)
	if len(list) != 3 {
		t.Errorf("len = %d", len(list))
	}
	admins := decode[[]store.UserWithEmployee](t, e.do("GET", "/api/admin/users?role=GENERAL_ADMIN", s.adminTok, nil))
	if len(admins) != 1 || admins[0].Email != "admin@test.com" {
		t.Errorf("filtered = %+v", admins)
	}
}

func TestUpdateUser(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	expect(t, e.do("PATCH", "/api/admin/users/"+s.superID, s.adminTok, map[string]any{"email": "z@test.com"}), 403, "Forbidden: General Admins can only edit Employee records")
	expect(t, e.do("PATCH", "/api/admin/users/nope", s.adminTok, map[string]any{}), 404, "User not found")

	// GA role change is ignored; employee fields apply.
	rec := e.do("PATCH", "/api/admin/users/"+s.empUserID, s.adminTok, map[string]any{"role": "GENERAL_ADMIN", "first_name": "Sam", "salary": ""})
	expect(t, rec, 200, `"role":"EMPLOYEE"`)
	emp, _ := e.st.GetEmployeeByUserID(bg, s.empUserID)
	if emp.FirstName != "Sam" || emp.Salary != nil {
		t.Errorf("employee = %+v", emp)
	}
	expect(t, e.do("PATCH", "/api/admin/users/"+s.empUserID, s.superTok, map[string]any{"role": "GENERAL_ADMIN"}), 200, `"role":"GENERAL_ADMIN"`)
	expect(t, e.do("PATCH", "/api/admin/users/"+s.empUserID, s.superTok, map[string]any{"role": "SUPER_ADMIN"}), 400, "Invalid payload")
}

func TestResetPassword(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	expect(t, e.do("POST", "/api/admin/users/"+s.superID+"/reset-password", s.adminTok, nil), 403, "Forbidden: General Admins can only reset Employee passwords")
	expect(t, e.do("POST", "/api/admin/users/"+s.empUserID+"/reset-password", s.adminTok, nil), 200, `"defaultPassword":"890123"`)
	e.login("emp@test.com", "890123")
	u, _ := e.st.GetUserByID(bg, s.empUserID)
	if !u.MustChangePassword {
		t.Error("must_change_password not set")
	}
	expect(t, e.do("POST", "/api/admin/users/"+s.adminID+"/reset-password", s.superTok, nil), 200, `"defaultPassword":"admin123"`)
}

func TestDeleteUser(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	expect(t, e.do("DELETE", "/api/admin/users/"+s.superID, s.superTok, nil), 403, "Forbidden: Super Admins can only be deleted via direct database access")
	expect(t, e.do("DELETE", "/api/admin/users/"+s.adminID, s.adminTok, nil), 403, "Forbidden: General Admins can only delete Employee accounts")

	newRequest(t, e, s.empTok, "emp_cert")
	expect(t, e.do("DELETE", "/api/admin/users/"+s.empUserID, s.adminTok, nil), 409, "remove those first")

	e.seedOtherEmployee()
	other, _ := e.st.GetUserByEmail(bg, "other@test.com")
	expect(t, e.do("DELETE", "/api/admin/users/"+other.ID, s.adminTok, nil), 200, "User deleted successfully from database")
	if _, err := e.st.GetEmployeeByUserID(bg, other.ID); err != store.ErrNotFound {
		t.Errorf("employee still present: %v", err)
	}
}

func TestBulkImport(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	expect(t, e.do("POST", "/api/admin/employees/bulk", s.adminTok, []any{}), 400, "No employee data provided")
	rec := e.do("POST", "/api/admin/employees/bulk", s.adminTok, []map[string]any{
		{"email": " b1@test.com ", "thai_id": "1111112222333", "first_name": " Bee ", "salary": 12000, "employment_date": "5/13/2024"},
		{"email": ""},
		{"email": "emp@test.com"},
	})
	expect(t, rec, 200, "Import complete: 1 created, 2 skipped, 0 failed")
	b1, err := e.st.GetUserByEmail(bg, "b1@test.com")
	if err != nil {
		t.Fatal(err)
	}
	emp, _ := e.st.GetEmployeeByUserID(bg, b1.ID)
	if emp.FirstName != "Bee" || emp.LastName != "Employee" || *emp.Salary != 12000 || emp.EmploymentDate == nil {
		t.Errorf("employee = %+v", emp)
	}
	e.login("b1@test.com", "222333")
	if auditCount(t, e.st, "BULK_IMPORT") != 1 {
		t.Error("no audit row")
	}
}
