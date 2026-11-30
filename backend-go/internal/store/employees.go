package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const employeeCols = `id, employee_id, prefix::text, first_name, last_name, gender::text, thai_id, passport_no,
	department, position, salary::float8, employment_date, resignation_date, user_id, created_at, updated_at`

func scanEmployee(row pgx.Row) (*Employee, error) {
	var e Employee
	err := row.Scan(&e.ID, &e.EmployeeID, &e.Prefix, &e.FirstName, &e.LastName, &e.Gender, &e.ThaiID,
		&e.PassportNo, &e.Department, &e.Position, &e.Salary, &e.EmploymentDate, &e.ResignationDate,
		&e.UserID, &e.CreatedAt, &e.UpdatedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &e, nil
}

func (s *Store) GetEmployeeByID(ctx context.Context, id string) (*Employee, error) {
	return scanEmployee(s.db.QueryRow(ctx, `SELECT `+employeeCols+` FROM "Employee" WHERE id = $1`, id))
}

func (s *Store) GetEmployeeByUserID(ctx context.Context, userID string) (*Employee, error) {
	return scanEmployee(s.db.QueryRow(ctx, `SELECT `+employeeCols+` FROM "Employee" WHERE user_id = $1`, userID))
}

// EmployeesByIDs returns employees keyed by id.
func (s *Store) EmployeesByIDs(ctx context.Context, ids []string) (map[string]*Employee, error) {
	return s.employeesBy(ctx, "id", ids)
}

// employeesBy loads employees where col ("id" or "user_id") is in keys, keyed by that column.
func (s *Store) employeesBy(ctx context.Context, col string, keys []string) (map[string]*Employee, error) {
	out := map[string]*Employee{}
	if len(keys) == 0 {
		return out, nil
	}
	if col != "id" && col != "user_id" {
		return nil, fmt.Errorf("store: employeesBy invalid column %q", col)
	}
	// string_to_array avoids array parameters, which the simple protocol handles poorly. IDs are UUIDs (no commas).
	rows, err := s.db.Query(ctx, `SELECT `+employeeCols+` FROM "Employee" WHERE `+col+
		` = ANY(string_to_array($1, ','))`, strings.Join(keys, ","))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanEmployee(rows)
		if err != nil {
			return nil, err
		}
		if col == "id" {
			out[e.ID] = e
		} else {
			out[e.UserID] = e
		}
	}
	return out, rows.Err()
}

type NewEmployee struct {
	EmployeeID                                       string
	Prefix                                           *string
	FirstName, LastName                              string
	Gender, ThaiID, PassportNo, Department, Position *string
	Salary                                           *float64
	EmploymentDate, ResignationDate                  *time.Time
	UserID                                           string
}

func (s *Store) CreateEmployee(ctx context.Context, e NewEmployee) (string, error) {
	id := uuid.NewString()
	_, err := s.db.Exec(ctx, `INSERT INTO "Employee" (id, employee_id, prefix, first_name, last_name, gender,
		thai_id, passport_no, department, position, salary, employment_date, resignation_date, user_id, updated_at)
		VALUES ($1, $2, $3::"Prefix", $4, $5, $6::"Gender", $7, $8, $9, $10, $11::numeric,
		$12::timestamp(3), $13::timestamp(3), $14, `+nowUTC+`)`,
		id, e.EmployeeID, e.Prefix, e.FirstName, e.LastName, e.Gender, e.ThaiID, e.PassportNo,
		e.Department, e.Position, e.Salary, utcPtr(e.EmploymentDate), utcPtr(e.ResignationDate), e.UserID)
	return id, err
}

// employeeUpdateCasts whitelists columns for UpdateEmployeeByUserID, with their SQL casts.
var employeeUpdateCasts = map[string]string{
	"prefix": `::"Prefix"`, "first_name": "", "last_name": "", "gender": `::"Gender"`,
	"employee_id": "", "thai_id": "", "passport_no": "", "department": "", "position": "",
	"salary": "::numeric", "employment_date": "::timestamp(3)", "resignation_date": "::timestamp(3)",
}

// UpdateEmployeeByUserID sets the given columns. A nil value (or typed nil pointer) writes NULL.
// No matching row is not an error (the user may have no employee profile).
func (s *Store) UpdateEmployeeByUserID(ctx context.Context, userID string, set map[string]any) error {
	if len(set) == 0 {
		return nil
	}
	cols := make([]string, 0, len(set))
	for c := range set {
		if _, ok := employeeUpdateCasts[c]; !ok {
			return fmt.Errorf("store: column %q is not updatable", c)
		}
		cols = append(cols, c)
	}
	sort.Strings(cols)
	args := []any{userID}
	parts := make([]string, 0, len(cols)+1)
	for _, c := range cols {
		args = append(args, utcValue(set[c]))
		parts = append(parts, fmt.Sprintf("%s = $%d%s", c, len(args), employeeUpdateCasts[c]))
	}
	parts = append(parts, "updated_at = "+nowUTC)
	_, err := s.db.Exec(ctx, `UPDATE "Employee" SET `+strings.Join(parts, ", ")+` WHERE user_id = $1`, args...)
	return err
}

func (s *Store) DeleteEmployeeByUserID(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM "Employee" WHERE user_id = $1`, userID)
	return err
}

// ListActiveEmployeeIDs returns employees with no resignation date or one in the future.
func (s *Store) ListActiveEmployeeIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT id FROM "Employee"
		WHERE resignation_date IS NULL OR resignation_date > `+nowUTC+` ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
