package handlers

import (
	"context"
	"testing"
	"time"

	"certiflow/backend/internal/store"
)

func TestEmployeeRequiresEmployeeProfile(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	expect(t, e.do("GET", "/api/employee/requests", s.adminTok, nil), 403, "User is not linked to an employee profile")
	expect(t, e.do("GET", "/api/employee/requests", "", nil), 401, "Access denied")
}

func TestCreateRequestAndCooldown(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	rec := e.do("POST", "/api/employee/requests", s.empTok, map[string]any{
		"doc_type": "salary_cert", "doc_lang": "EN", "reason": "financial", "template_fields": map[string]string{"prefix": "Mr."},
	})
	expect(t, rec, 201, `"request_id":"REQ-001"`)
	created := decode[store.DocumentRequest](t, rec)
	if created.Status != "PENDING" || created.EmployeeID != s.empID {
		t.Errorf("created = %+v", created)
	}
	if len(e.gen.calls) != 1 || e.gen.calls[0] != created.ID {
		t.Errorf("generator calls = %v", e.gen.calls)
	}

	rec = e.do("POST", "/api/employee/requests", s.empTok, map[string]any{"doc_type": "salary_cert", "doc_lang": "EN", "reason": "financial"})
	expect(t, rec, 429, `"error":"cooldown"`)
	na := decode[map[string]string](t, rec)["next_available"]
	when, err := time.Parse(time.RFC3339, na)
	if err != nil || when.Sub(created.CreatedAt) != 7*24*time.Hour {
		t.Errorf("next_available = %q (%v)", na, err)
	}

	expect(t, e.do("POST", "/api/employee/requests", s.empTok, map[string]any{"doc_type": "emp_cert", "doc_lang": "TH", "reason": "other"}), 201, "REQ-002")

	list := decode[[]store.DocumentRequest](t, e.do("GET", "/api/employee/requests", s.empTok, nil))
	if len(list) != 2 || list[0].RequestID != "REQ-002" {
		t.Errorf("list = %+v", list)
	}
}

func TestCreateRequestValidation(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	expect(t, e.do("POST", "/api/employee/requests", s.empTok, map[string]any{"doc_type": "payslip", "doc_lang": "EN", "reason": "other"}), 400, `"doc_type"`)
	expect(t, e.do("POST", "/api/employee/requests", s.empTok, map[string]any{"doc_type": "emp_cert", "doc_lang": "FR", "reason": "other"}), 400, `"doc_lang"`)
	expect(t, e.do("POST", "/api/employee/requests", s.empTok, map[string]any{"doc_type": "emp_cert", "doc_lang": "EN", "reason": "other", "template_fields": map[string]int{"x": 1}}), 400, "Invalid request data")
	expect(t, e.do("POST", "/api/employee/requests", s.empTok, map[string]any{"doc_type": "visa_letter", "doc_lang": "EN", "reason": "visa", "country_prefer_travel": "Japan"}), 400,
		"Visa letter requires: country_prefer_travel, departure_date, last_travel_date, arrival_date, on_duty_date")
	expect(t, e.do("POST", "/api/employee/requests", s.empTok, map[string]any{"doc_type": "visa_letter", "doc_lang": "EN", "reason": "visa",
		"country_prefer_travel": "Japan", "departure_date": "soon", "last_travel_date": "2026-12-18", "arrival_date": "2026-12-19", "on_duty_date": "2026-12-20"}), 400, `"departure_date"`)
}

func TestCreateVisaRequest(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	rec := e.do("POST", "/api/employee/requests", s.empTok, map[string]any{"doc_type": "visa_letter", "doc_lang": "EN", "reason": "visa",
		"country_prefer_travel": "Japan", "departure_date": "2026-12-10", "last_travel_date": "2026-12-18", "arrival_date": "2026-12-19", "on_duty_date": "2026-12-20"})
	expect(t, rec, 201, `"departure_date":"2026-12-10T00:00:00Z"`)
	r := decode[store.DocumentRequest](t, rec)
	if *r.OnDutyDate != "2026-12-20" || *r.CountryPreferTravel != "Japan" {
		t.Errorf("visa fields = %+v", r)
	}
}

func TestDownload(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	ctx := context.Background()
	r := decode[store.DocumentRequest](t, e.do("POST", "/api/employee/requests", s.empTok, map[string]any{"doc_type": "emp_cert", "doc_lang": "EN", "reason": "other"}))
	path := "/api/employee/downloads/" + r.ID

	expect(t, e.do("GET", "/api/employee/downloads/nope", s.empTok, nil), 404, "Request not found")
	expect(t, e.do("GET", path, s.empTok, nil), 404, "Document not ready")
	if err := e.st.SetRequestFile(ctx, r.ID, "https://signed/x.pdf", time.Now().Add(time.Hour), nil); err != nil {
		t.Fatal(err)
	}
	expect(t, e.do("GET", path, s.empTok, nil), 404, "Document not ready") // still PENDING until HR issues
	if _, err := e.st.TransitionRequestStatus(ctx, r.ID, "PENDING", "WAITING_FOR_PICKUP"); err != nil {
		t.Fatal(err)
	}
	expect(t, e.do("GET", path, s.empTok, nil), 200, `"url":"https://signed/x.pdf"`)

	otherTok := e.seedOtherEmployee()
	expect(t, e.do("GET", path, otherTok, nil), 403, "Forbidden")
}

// seedOtherEmployee creates other@test.com with a profile and returns its token.
func (e *env) seedOtherEmployee() string {
	uid := testdbCreateUser(e, "other@test.com", "EMPLOYEE")
	testdbCreateEmployee(e, uid)
	return e.login("other@test.com", "admin123")
}
