package store

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const scWithEmployeeSelect = `SELECT sc.id, sc.employee_id, sc.month, sc.year, sc.amount::float8, sc.created_at, sc.updated_at,
	e.id, e.employee_id, e.first_name, e.last_name, e.department
	FROM "ServiceCharge" sc JOIN "Employee" e ON e.id = sc.employee_id`

func scanServiceChargeWithEmployee(row pgx.Row) (*ServiceChargeWithEmployee, error) {
	var r ServiceChargeWithEmployee
	var e EmployeeBrief
	err := row.Scan(&r.ID, &r.EmployeeID, &r.Month, &r.Year, &r.Amount, &r.CreatedAt, &r.UpdatedAt,
		&e.ID, &e.EmployeeID, &e.FirstName, &e.LastName, &e.Department)
	if err != nil {
		return nil, notFound(err)
	}
	r.Employee = &e
	return &r, nil
}

func (s *Store) ListServiceChargesWithEmployee(ctx context.Context) ([]ServiceChargeWithEmployee, error) {
	rows, err := s.db.Query(ctx, scWithEmployeeSelect+` ORDER BY sc.year DESC, sc.month DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ServiceChargeWithEmployee{}
	for rows.Next() {
		r, err := scanServiceChargeWithEmployee(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) GetServiceChargeWithEmployee(ctx context.Context, id string) (*ServiceChargeWithEmployee, error) {
	return scanServiceChargeWithEmployee(s.db.QueryRow(ctx, scWithEmployeeSelect+` WHERE sc.id = $1`, id))
}

func (s *Store) ServiceChargeExists(ctx context.Context, employeeID string, month, year int) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM "ServiceCharge"
		WHERE employee_id = $1 AND month = $2 AND year = $3)`, employeeID, month, year).Scan(&ok)
	return ok, err
}

func (s *Store) CreateServiceCharge(ctx context.Context, employeeID string, month, year int, amount float64) (string, error) {
	id := uuid.NewString()
	_, err := s.db.Exec(ctx, `INSERT INTO "ServiceCharge" (id, employee_id, month, year, amount, updated_at)
		VALUES ($1, $2, $3, $4, $5::numeric, `+nowUTC+`)`, id, employeeID, month, year, amount)
	return id, err
}

func (s *Store) UpdateServiceChargeAmount(ctx context.Context, id string, amount float64) error {
	return affected(s.db.Exec(ctx, `UPDATE "ServiceCharge" SET amount = $2::numeric, updated_at = `+nowUTC+`
		WHERE id = $1`, id, amount))
}

func (s *Store) DeleteServiceCharge(ctx context.Context, id string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM "ServiceCharge" WHERE id = $1`, id)
	return err
}

// ReplaceServiceChargesForPeriod deletes month/year rows and inserts one per employee, in one transaction.
// Call it on the root store.
func (s *Store) ReplaceServiceChargesForPeriod(ctx context.Context, month, year int, employeeIDs []string, amount float64) error {
	return s.WithTx(ctx, func(tx *Store) error {
		if _, err := tx.db.Exec(ctx, `DELETE FROM "ServiceCharge" WHERE month = $1 AND year = $2`, month, year); err != nil {
			return err
		}
		for _, eid := range employeeIDs {
			if _, err := tx.CreateServiceCharge(ctx, eid, month, year, amount); err != nil {
				return err
			}
		}
		return nil
	})
}

// LatestServiceCharge returns the newest by year, then month. It returns ErrNotFound when the employee has none.
func (s *Store) LatestServiceCharge(ctx context.Context, employeeID string) (*ServiceCharge, error) {
	var r ServiceCharge
	err := s.db.QueryRow(ctx, `SELECT id, employee_id, month, year, amount::float8, created_at, updated_at
		FROM "ServiceCharge" WHERE employee_id = $1 ORDER BY year DESC, month DESC LIMIT 1`, employeeID).
		Scan(&r.ID, &r.EmployeeID, &r.Month, &r.Year, &r.Amount, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &r, nil
}
