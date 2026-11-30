package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/format"
	"certiflow/backend/internal/httpapi"
	"certiflow/backend/internal/store"
)

func (d *Deps) adminUserRoutes(r chi.Router) {
	r.Get("/users", d.listUsers)
	r.Post("/users", d.createUser)
	r.Patch("/users/{id}", d.updateUser)
	r.Delete("/users/{id}", d.deleteUser)
	r.Post("/users/{id}/reset-password", d.resetPassword)
	r.Post("/employees/bulk", d.bulkImport)
}

// employeeFields are the optional employee columns accepted by create and update.
type employeeFields struct {
	EmpID           *string         `json:"emp_id,omitempty"`
	Prefix          *string         `json:"prefix,omitempty"`
	FirstName       *string         `json:"first_name,omitempty"`
	LastName        *string         `json:"last_name,omitempty"`
	Gender          *string         `json:"gender,omitempty"`
	ThaiID          *string         `json:"thai_id,omitempty"`
	PassportNo      *string         `json:"passport_no,omitempty"`
	Department      *string         `json:"department,omitempty"`
	Position        *string         `json:"position,omitempty"`
	Salary          json.RawMessage `json:"salary,omitempty"`
	EmploymentDate  *string         `json:"employment_date,omitempty"`
	ResignationDate *string         `json:"resignation_date,omitempty"`
}

// employeeInput is the normalized form used to insert an Employee.
type employeeInput struct {
	EmpID, Prefix, FirstName, LastName, Gender, ThaiID, PassportNo, Department, Position string
	EmploymentDate, ResignationDate                                                      string
	Salary                                                                               *float64
}

func (f employeeFields) input() employeeInput {
	return employeeInput{
		EmpID: deref(f.EmpID), Prefix: deref(f.Prefix), FirstName: deref(f.FirstName), LastName: deref(f.LastName),
		Gender: deref(f.Gender), ThaiID: deref(f.ThaiID), PassportNo: deref(f.PassportNo),
		Department: deref(f.Department), Position: deref(f.Position),
		EmploymentDate: deref(f.EmploymentDate), ResignationDate: deref(f.ResignationDate),
		Salary: parseSalary(f.Salary),
	}
}

func (in employeeInput) toNew(userID string) store.NewEmployee {
	return store.NewEmployee{
		EmployeeID: orDefault(in.EmpID, randomEmployeeID()),
		Prefix:     normalizePrefix(in.Prefix),
		FirstName:  orDefault(in.FirstName, "New"),
		LastName:   orDefault(in.LastName, "Employee"),
		Gender:     normalizeGender(in.Gender),
		ThaiID:     nilIfEmpty(in.ThaiID), PassportNo: nilIfEmpty(in.PassportNo),
		Department: nilIfEmpty(in.Department), Position: nilIfEmpty(in.Position),
		Salary:          in.Salary,
		EmploymentDate:  format.ParseDate(in.EmploymentDate),
		ResignationDate: format.ParseDate(in.ResignationDate),
		UserID:          userID,
	}
}

// updateSet maps present fields to columns (TS: `if (x !== undefined) update.x = ...`).
func (f employeeFields) updateSet() map[string]any {
	set := map[string]any{}
	if f.Prefix != nil {
		set["prefix"] = normalizePrefix(*f.Prefix)
	}
	if f.Gender != nil {
		set["gender"] = normalizeGender(*f.Gender)
	}
	for col, v := range map[string]*string{
		"first_name": f.FirstName, "last_name": f.LastName, "employee_id": f.EmpID, "thai_id": f.ThaiID,
		"passport_no": f.PassportNo, "department": f.Department, "position": f.Position,
	} {
		if v != nil {
			set[col] = *v
		}
	}
	if f.Salary != nil {
		set["salary"] = parseSalary(f.Salary)
	}
	if f.EmploymentDate != nil {
		set["employment_date"] = format.ParseDate(*f.EmploymentDate)
	}
	if f.ResignationDate != nil {
		set["resignation_date"] = format.ParseDate(*f.ResignationDate)
	}
	return set
}

// createUserWithEmployee inserts the user and, when withEmployee, its profile in one transaction.
func (d *Deps) createUserWithEmployee(r *http.Request, email, hash, role string, in employeeInput, withEmployee bool) (string, error) {
	var userID string
	err := d.Store.WithTx(r.Context(), func(tx *store.Store) error {
		id, err := tx.CreateUser(r.Context(), store.NewUser{Email: email, PasswordHash: hash, Role: role})
		if err != nil {
			return err
		}
		userID = id
		if withEmployee {
			_, err = tx.CreateEmployee(r.Context(), in.toNew(id))
		}
		return err
	})
	return userID, err
}

func (d *Deps) listUsers(w http.ResponseWriter, r *http.Request) {
	list, err := d.Store.ListUsersWithEmployee(r.Context(), r.URL.Query().Get("role"))
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

func (d *Deps) loadUser(w http.ResponseWriter, r *http.Request) (*store.User, bool) {
	u, err := d.Store.GetUserByID(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusNotFound, "User not found")
		return nil, false
	}
	if err != nil {
		d.dbError(w, r, err)
		return nil, false
	}
	return u, true
}

type createUserBody struct {
	Email string `json:"email"`
	Role  string `json:"role"`
	employeeFields
}

func (d *Deps) createUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	var b createUserBody
	if err := httpapi.DecodeJSON(r, &b); err != nil {
		invalid(w, "Invalid payload", map[string]string{"body": err.Error()})
		return
	}
	errs := map[string]string{}
	if !validEmail(b.Email) {
		errs["email"] = "Invalid email"
	}
	if !slices.Contains([]string{auth.RoleEmployee, auth.RoleGeneralAdmin, auth.RoleSuperAdmin}, b.Role) {
		errs["role"] = "Invalid enum value"
	}
	if len(errs) > 0 {
		invalid(w, "Invalid payload", errs)
		return
	}
	if b.Role == auth.RoleSuperAdmin {
		httpapi.Error(w, http.StatusForbidden, "Forbidden: Super Admins must be created via direct database access")
		return
	}
	if c.Role == auth.RoleGeneralAdmin && b.Role != auth.RoleEmployee {
		httpapi.Error(w, http.StatusForbidden, "Forbidden: General Admins can only create Employees")
		return
	}
	exists, err := d.Store.EmailExists(ctx, b.Email)
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	if exists {
		httpapi.Error(w, http.StatusBadRequest, "User with this email already exists")
		return
	}

	in := b.employeeFields.input()
	pw := defaultPassword(firstNonEmpty(in.ThaiID, in.PassportNo))
	hash, err := auth.HashPassword(pw)
	if err != nil {
		d.internal(w, err)
		return
	}
	userID, err := d.createUserWithEmployee(r, b.Email, hash, b.Role, in, b.Role == auth.RoleEmployee || in.EmpID != "")
	if store.IsUniqueViolation(err) {
		httpapi.Error(w, http.StatusConflict, "A user or employee with these details already exists")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "USER_CREATED", userID, map[string]string{"role": b.Role})
	httpapi.WriteJSON(w, http.StatusCreated, map[string]string{
		"message": "User created successfully", "userId": userID, "defaultPassword": pw,
	})
}

type updateUserBody struct {
	Email *string `json:"email,omitempty"`
	Role  *string `json:"role,omitempty"`
	employeeFields
}

func (d *Deps) updateUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	target, ok := d.loadUser(w, r)
	if !ok {
		return
	}
	if c.Role == auth.RoleGeneralAdmin && target.Role != auth.RoleEmployee {
		httpapi.Error(w, http.StatusForbidden, "Forbidden: General Admins can only edit Employee records")
		return
	}
	var b updateUserBody
	if err := httpapi.DecodeJSON(r, &b); err != nil {
		invalid(w, "Invalid payload", map[string]string{"body": err.Error()})
		return
	}
	errs := map[string]string{}
	if b.Email != nil && !validEmail(*b.Email) {
		errs["email"] = "Invalid email"
	}
	if b.Role != nil && *b.Role != auth.RoleEmployee && *b.Role != auth.RoleGeneralAdmin {
		errs["role"] = "Invalid enum value"
	}
	if len(errs) > 0 {
		invalid(w, "Invalid payload", errs)
		return
	}
	var email, role *string
	if deref(b.Email) != "" {
		email = b.Email
	}
	if b.Role != nil && c.Role == auth.RoleSuperAdmin { // only Super Admins can change roles
		role = b.Role
	}
	var updated *store.User
	err := d.Store.WithTx(ctx, func(tx *store.Store) error {
		u, err := tx.UpdateUser(ctx, target.ID, email, role)
		if err != nil {
			return err
		}
		updated = u
		return tx.UpdateEmployeeByUserID(ctx, target.ID, b.employeeFields.updateSet())
	})
	if store.IsUniqueViolation(err) {
		httpapi.Error(w, http.StatusConflict, "A user or employee with these details already exists")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "USER_UPDATED", target.ID, b)
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"message": "User updated successfully", "role": updated.Role})
}

func (d *Deps) deleteUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	target, ok := d.loadUser(w, r)
	if !ok {
		return
	}
	if target.Role == auth.RoleSuperAdmin {
		httpapi.Error(w, http.StatusForbidden, "Forbidden: Super Admins can only be deleted via direct database access")
		return
	}
	if c.Role == auth.RoleGeneralAdmin && target.Role != auth.RoleEmployee {
		httpapi.Error(w, http.StatusForbidden, "Forbidden: General Admins can only delete Employee accounts")
		return
	}
	if target.ID == c.UserID {
		httpapi.Error(w, http.StatusBadRequest, "Self-deletion is not permitted")
		return
	}
	err := d.Store.WithTx(ctx, func(tx *store.Store) error {
		if err := tx.DeleteEmployeeByUserID(ctx, target.ID); err != nil {
			return err
		}
		return tx.DeleteUser(ctx, target.ID)
	})
	if store.IsForeignKeyViolation(err) {
		httpapi.Error(w, http.StatusConflict, "User has document requests or service charges; remove those first")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "USER_DELETED", target.ID, nil)
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"message": "User deleted successfully from database"})
}

func (d *Deps) resetPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	target, ok := d.loadUser(w, r)
	if !ok {
		return
	}
	if c.Role == auth.RoleGeneralAdmin && target.Role != auth.RoleEmployee {
		httpapi.Error(w, http.StatusForbidden, "Forbidden: General Admins can only reset Employee passwords")
		return
	}
	emp, err := d.Store.GetEmployeeByUserID(ctx, target.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		d.dbError(w, r, err)
		return
	}
	src := ""
	if emp != nil {
		src = firstNonEmpty(deref(emp.ThaiID), deref(emp.PassportNo))
	}
	pw := defaultPassword(src)
	hash, err := auth.HashPassword(pw)
	if err != nil {
		d.internal(w, err)
		return
	}
	if err := d.Store.ResetPassword(ctx, target.ID, hash); err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "PASSWORD_RESET", target.ID, map[string]string{"targetRole": target.Role})
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"message": "Password reset successfully", "defaultPassword": pw})
}

type importResult struct {
	Email  string `json:"email"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

func (d *Deps) bulkImport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	var rows []map[string]json.RawMessage
	if err := httpapi.DecodeJSON(r, &rows); err != nil || len(rows) == 0 {
		httpapi.Error(w, http.StatusBadRequest, "No employee data provided")
		return
	}
	results := make([]importResult, 0, len(rows))
	var created, skipped, failed int
	for _, row := range rows {
		email := strings.TrimSpace(rowStr(row, "email"))
		if email == "" {
			results = append(results, importResult{Email: "(missing)", Status: "skipped", Error: "No email"})
			skipped++
			continue
		}
		exists, err := d.Store.EmailExists(ctx, email)
		if err != nil {
			d.Log.Error("bulk import: email check", "err", err)
			results = append(results, importResult{Email: email, Status: "error", Error: "Database error"})
			failed++
			continue
		}
		if exists {
			results = append(results, importResult{Email: email, Status: "skipped", Error: "Email already exists"})
			skipped++
			continue
		}
		trim := func(k string) string { return strings.TrimSpace(rowStr(row, k)) }
		in := employeeInput{
			EmpID: trim("emp_id"), Prefix: rowStr(row, "prefix"), FirstName: trim("first_name"), LastName: trim("last_name"),
			Gender: rowStr(row, "gender"), ThaiID: trim("thai_id"), PassportNo: trim("passport_no"),
			Department: trim("department"), Position: trim("position"),
			EmploymentDate: rowStr(row, "employment_date"), ResignationDate: rowStr(row, "resignation_date"),
			Salary: parseSalaryString(rowStr(row, "salary")),
		}
		pw := defaultPassword(firstNonEmpty(rowStr(row, "thai_id"), rowStr(row, "passport_no")))
		hash, err := auth.HashPassword(pw)
		if err == nil {
			_, err = d.createUserWithEmployee(r, email, hash, auth.RoleEmployee, in, true)
		}
		switch {
		case err == nil:
			results = append(results, importResult{Email: email, Status: "created"})
			created++
		case store.IsUniqueViolation(err):
			results = append(results, importResult{Email: email, Status: "error", Error: "Duplicate email or employee ID"})
			failed++
		default:
			d.Log.Error("bulk import: create", "email", email, "err", err)
			results = append(results, importResult{Email: email, Status: "error", Error: "Database error"})
			failed++
		}
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "BULK_IMPORT", "", map[string]int{"created": created, "failed": failed, "skipped": skipped})
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"message": fmt.Sprintf("Import complete: %d created, %d skipped, %d failed", created, skipped, failed),
		"results": results,
	})
}
