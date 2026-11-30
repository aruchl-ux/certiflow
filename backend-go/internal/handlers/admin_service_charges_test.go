package handlers

import (
	"testing"
	"time"

	"certiflow/backend/internal/store"
	"certiflow/backend/internal/testdb"
)

func TestServiceChargeCRUD(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	path := "/api/admin/service-charges"

	rec := e.do("POST", path, s.adminTok, map[string]any{"employee_id": s.empID, "month": 10, "year": 2026, "amount": "1500.50"})
	expect(t, rec, 201, `"amount":1500.5`)
	sc := decode[store.ServiceChargeWithEmployee](t, rec)
	if sc.Employee == nil || sc.Employee.FirstName != "Somchai" {
		t.Errorf("created = %+v", sc)
	}
	expect(t, e.do("POST", path, s.adminTok, map[string]any{"employee_id": s.empID, "month": 10, "year": 2026, "amount": 1}), 400, "already exists")
	expect(t, e.do("POST", path, s.adminTok, map[string]any{"employee_id": "not-a-uuid", "month": 10, "year": 2026, "amount": 1}), 400, `"employee_id"`)
	expect(t, e.do("POST", path, s.adminTok, map[string]any{"employee_id": s.empID, "month": 13, "year": 2026, "amount": 1}), 400, `"month"`)
	expect(t, e.do("POST", path, s.adminTok, map[string]any{"employee_id": "00000000-0000-0000-0000-000000000000", "month": 1, "year": 2026, "amount": 1}), 400, "Employee not found")

	expect(t, e.do("POST", path, s.adminTok, map[string]any{"employee_id": s.empID, "month": 9, "year": 2026, "amount": nil}), 400, `"amount"`)
	expect(t, e.do("PATCH", path+"/"+sc.ID, s.adminTok, map[string]any{"amount": nil}), 400, "Invalid amount")
	expect(t, e.do("PATCH", path+"/"+sc.ID, s.adminTok, map[string]any{"amount": -1}), 400, "Invalid amount")
	expect(t, e.do("PATCH", path+"/00000000-0000-0000-0000-000000000000", s.adminTok, map[string]any{"amount": 5}), 404, "Service charge not found")
	expect(t, e.do("PATCH", path+"/"+sc.ID, s.adminTok, map[string]any{"amount": 2000}), 200, `"amount":2000`)

	e.do("POST", path, s.adminTok, map[string]any{"employee_id": s.empID, "month": 11, "year": 2026, "amount": 1})
	list := decode[[]store.ServiceChargeWithEmployee](t, e.do("GET", path, s.adminTok, nil))
	if len(list) != 2 || list[0].Month != 11 {
		t.Errorf("list = %+v", list)
	}
	expect(t, e.do("DELETE", path+"/"+sc.ID, s.adminTok, nil), 200, "Service charge deleted")
	if auditCount(t, e.st, "SERVICE_CHARGE_DELETED") != 1 {
		t.Error("no audit row")
	}
}

func TestDistribute(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	uid := testdbCreateUser(e, "two@test.com", "EMPLOYEE")
	testdbCreateEmployee(e, uid)
	gone := testdbCreateUser(e, "gone@test.com", "EMPLOYEE")
	past := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	testdb.CreateEmployee(t, e.st, gone, store.NewEmployee{ResignationDate: &past})

	path := "/api/admin/service-charges/distribute"
	expect(t, e.do("POST", path, s.adminTok, map[string]any{"month": 0, "year": 2026, "total_pool": 100}), 400, "Invalid payload: month, year, total_pool required")
	expect(t, e.do("POST", path, s.adminTok, map[string]any{"month": 10, "year": 2026, "total_pool": -5}), 400, "Invalid payload")
	rec := e.do("POST", path, s.adminTok, map[string]any{"month": "10", "year": 2026, "total_pool": 1500})
	expect(t, rec, 200, "Distributed THB 1,500 across 2 employees")
	out := decode[map[string]any](t, rec)
	if out["per_employee"] != 1500.0 || out["employee_count"] != 2.0 || out["month"] != 10.0 {
		t.Errorf("out = %v", out)
	}
	// Re-running replaces rather than duplicates.
	e.do("POST", path, s.adminTok, map[string]any{"month": 10, "year": 2026, "total_pool": 700})
	list := decode[[]store.ServiceChargeWithEmployee](t, e.do("GET", "/api/admin/service-charges", s.adminTok, nil))
	if len(list) != 2 || list[0].Amount != 700 {
		t.Errorf("after rerun = %+v", list)
	}
}
