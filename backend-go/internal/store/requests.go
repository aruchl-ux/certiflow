package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const requestCols = `id, request_id, doc_type, doc_lang, reason, status::text, file_url, expires_at, template_fields,
	employee_id, service_charge_id, on_duty_date, departure_date, last_travel_date, arrival_date,
	created_at, updated_at, country_prefer_travel`

// nextRequestID yields REQ-001..REQ-999, then REQ-1000 (lpad alone would truncate).
const nextRequestID = `(SELECT 'REQ-' || CASE WHEN n < 1000 THEN lpad(n::text, 3, '0') ELSE n::text END
	FROM (SELECT nextval('"DocumentRequest_request_no_seq"') AS n) seq)`

func scanRequest(row pgx.Row) (*DocumentRequest, error) {
	var r DocumentRequest
	var tf []byte
	err := row.Scan(&r.ID, &r.RequestID, &r.DocType, &r.DocLang, &r.Reason, &r.Status, &r.FileURL,
		&r.ExpiresAt, &tf, &r.EmployeeID, &r.ServiceChargeID, &r.OnDutyDate, &r.DepartureDate,
		&r.LastTravelDate, &r.ArrivalDate, &r.CreatedAt, &r.UpdatedAt, &r.CountryPreferTravel)
	if err != nil {
		return nil, notFound(err)
	}
	if tf != nil {
		r.TemplateFields = json.RawMessage(tf)
	}
	return &r, nil
}

func (s *Store) listRequests(ctx context.Context, sql string, args ...any) ([]DocumentRequest, error) {
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DocumentRequest{}
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) ListRequestsByEmployee(ctx context.Context, employeeID string) ([]DocumentRequest, error) {
	return s.listRequests(ctx, `SELECT `+requestCols+` FROM "DocumentRequest" WHERE employee_id = $1
		ORDER BY created_at DESC`, employeeID)
}

func (s *Store) ListRequestsWithEmployee(ctx context.Context) ([]RequestWithEmployee, error) {
	reqs, err := s.listRequests(ctx, `SELECT `+requestCols+` FROM "DocumentRequest" ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(reqs))
	for _, r := range reqs {
		ids = append(ids, r.EmployeeID)
	}
	emps, err := s.EmployeesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]RequestWithEmployee, len(reqs))
	for i, r := range reqs {
		out[i] = RequestWithEmployee{DocumentRequest: r, Employee: emps[r.EmployeeID]}
	}
	return out, nil
}

func (s *Store) GetRequest(ctx context.Context, id string) (*DocumentRequest, error) {
	return scanRequest(s.db.QueryRow(ctx, `SELECT `+requestCols+` FROM "DocumentRequest" WHERE id = $1`, id))
}

// LatestRequestCreatedAt returns the newest created_at for employee+docType at or after since, or nil.
func (s *Store) LatestRequestCreatedAt(ctx context.Context, employeeID, docType string, since time.Time) (*time.Time, error) {
	var t *time.Time
	err := s.db.QueryRow(ctx, `SELECT max(created_at) FROM "DocumentRequest"
		WHERE employee_id = $1 AND doc_type = $2 AND created_at >= $3::timestamp(3)`,
		employeeID, docType, since.UTC()).Scan(&t)
	return t, err
}

type NewRequest struct {
	DocType, DocLang, Reason, EmployeeID       string
	TemplateFields                             map[string]string
	CountryPreferTravel                        *string
	DepartureDate, LastTravelDate, ArrivalDate *time.Time
	OnDutyDate                                 *string
}

func (s *Store) CreateRequest(ctx context.Context, n NewRequest) (*DocumentRequest, error) {
	var tf *string
	if n.TemplateFields != nil {
		b, err := json.Marshal(n.TemplateFields)
		if err != nil {
			return nil, err
		}
		str := string(b)
		tf = &str
	}
	// The TS backend may have taken numbers after the sequence was seeded; each retry calls nextval again,
	// so the sequence skips used numbers and heals.
	var (
		r   *DocumentRequest
		err error
	)
	for attempt := 0; attempt < 5; attempt++ {
		r, err = scanRequest(s.db.QueryRow(ctx, `INSERT INTO "DocumentRequest" (id, request_id, doc_type, doc_lang, reason,
		employee_id, template_fields, country_prefer_travel, departure_date, last_travel_date, arrival_date,
		on_duty_date, updated_at)
		VALUES ($1, `+nextRequestID+`, $2, $3, $4, $5, $6::jsonb, $7, $8::timestamp(3), $9::timestamp(3),
		$10::timestamp(3), $11, `+nowUTC+`) RETURNING `+requestCols,
			uuid.NewString(), n.DocType, n.DocLang, n.Reason, n.EmployeeID, tf, n.CountryPreferTravel,
			utcPtr(n.DepartureDate), utcPtr(n.LastTravelDate), utcPtr(n.ArrivalDate), n.OnDutyDate))
		if !isUniqueViolationOn(err, "DocumentRequest_request_id_key") {
			return r, err
		}
	}
	return nil, err
}

// TransitionRequestStatus moves id from → to atomically. It returns ErrNotFound if the id is missing or not in from.
func (s *Store) TransitionRequestStatus(ctx context.Context, id, from, to string) (*DocumentRequest, error) {
	return scanRequest(s.db.QueryRow(ctx, `UPDATE "DocumentRequest" SET status = $3::"RequestStatus",
		updated_at = `+nowUTC+` WHERE id = $1 AND status = $2::"RequestStatus" RETURNING `+requestCols, id, from, to))
}

// SetRequestFile records a generated document. It never touches status (spec behavior change 2).
func (s *Store) SetRequestFile(ctx context.Context, id, fileURL string, expiresAt time.Time, serviceChargeID *string) error {
	return affected(s.db.Exec(ctx, `UPDATE "DocumentRequest" SET file_url = $2, expires_at = $3::timestamp(3),
		service_charge_id = $4, updated_at = `+nowUTC+` WHERE id = $1`, id, fileURL, expiresAt.UTC(), serviceChargeID))
}

func (s *Store) DeleteRequest(ctx context.Context, id string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM "DocumentRequest" WHERE id = $1`, id)
	return err
}
