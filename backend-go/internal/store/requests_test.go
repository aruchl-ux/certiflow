package store_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"certiflow/backend/internal/store"
	"certiflow/backend/internal/testdb"
)

func newEmployee(t *testing.T, st *store.Store, email string) string {
	uid := testdb.CreateUser(t, st, email, "EMPLOYEE", "pw1234")
	return testdb.CreateEmployee(t, st, uid, store.NewEmployee{})
}

func TestRequestLifecycle(t *testing.T) {
	st := testdb.New(t)
	eid := newEmployee(t, st, "e@test.com")

	r1, err := st.CreateRequest(ctx, store.NewRequest{DocType: "salary_cert", DocLang: "EN", Reason: "financial",
		EmployeeID: eid, TemplateFields: map[string]string{"prefix": "Ms."}})
	if err != nil {
		t.Fatal(err)
	}
	if r1.RequestID != "REQ-001" || r1.Status != store.StatusPending || r1.ArrivalDate != nil {
		t.Errorf("r1 = %+v", r1)
	}
	var tf map[string]string
	if err := json.Unmarshal(r1.TemplateFields, &tf); err != nil || tf["prefix"] != "Ms." {
		t.Errorf("template_fields = %s", r1.TemplateFields)
	}

	dep := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	r2, err := st.CreateRequest(ctx, store.NewRequest{DocType: "visa_letter", DocLang: "EN", Reason: "visa",
		EmployeeID: eid, CountryPreferTravel: testdb.Ptr("Japan"), DepartureDate: &dep, OnDutyDate: testdb.Ptr("2026-12-20")})
	if err != nil {
		t.Fatal(err)
	}
	if r2.RequestID != "REQ-002" || !r2.DepartureDate.Equal(dep) || r2.TemplateFields != nil {
		t.Errorf("r2 = %+v", r2)
	}
	if b, _ := json.Marshal(r2); !json.Valid(b) {
		t.Error("request does not marshal")
	}

	// Deleting a request must not make its number come back.
	if err := st.DeleteRequest(ctx, r2.ID); err != nil {
		t.Fatal(err)
	}
	r3, _ := st.CreateRequest(ctx, store.NewRequest{DocType: "emp_cert", DocLang: "EN", Reason: "other", EmployeeID: eid})
	if r3.RequestID != "REQ-003" {
		t.Errorf("r3 id = %s, want REQ-003", r3.RequestID)
	}

	last, err := st.LatestRequestCreatedAt(ctx, eid, "salary_cert", time.Now().Add(-time.Hour))
	if err != nil || last == nil {
		t.Fatalf("latest = %v, %v", last, err)
	}
	none, err := st.LatestRequestCreatedAt(ctx, eid, "salary_cert", time.Now().Add(time.Hour))
	if err != nil || none != nil {
		t.Errorf("latest future = %v, %v", none, err)
	}

	up, err := st.TransitionRequestStatus(ctx, r1.ID, store.StatusPending, store.StatusWaitingForPickup)
	if err != nil || up.Status != store.StatusWaitingForPickup {
		t.Fatalf("transition = %+v, %v", up, err)
	}
	if _, err := st.TransitionRequestStatus(ctx, r1.ID, store.StatusPending, store.StatusWaitingForPickup); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("stale transition err = %v", err)
	}

	exp := time.Now().UTC().Add(72 * time.Hour)
	if err := st.SetRequestFile(ctx, r1.ID, "https://x/y.pdf", exp, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetRequest(ctx, r1.ID)
	if got.FileURL == nil || *got.FileURL != "https://x/y.pdf" || got.Status != store.StatusWaitingForPickup {
		t.Errorf("after SetRequestFile = %+v", got)
	}

	list, _ := st.ListRequestsWithEmployee(ctx)
	if len(list) != 2 || list[0].Employee == nil || list[0].Employee.ID != eid {
		t.Errorf("list = %+v", list)
	}
	mine, _ := st.ListRequestsByEmployee(ctx, eid)
	if len(mine) != 2 || mine[0].ID != r3.ID {
		t.Errorf("by employee (newest first) = %+v", mine)
	}
}

func TestRequestSequenceAbove999(t *testing.T) {
	st := testdb.New(t)
	eid := newEmployee(t, st, "e@test.com")
	if _, err := st.Pool().Exec(ctx, `SELECT setval('"DocumentRequest_request_no_seq"', 999, true)`); err != nil {
		t.Fatal(err)
	}
	r, err := st.CreateRequest(ctx, store.NewRequest{DocType: "emp_cert", DocLang: "EN", Reason: "other", EmployeeID: eid})
	if err != nil || r.RequestID != "REQ-1000" {
		t.Fatalf("got %+v, %v; want REQ-1000", r, err)
	}
}

func TestServiceCharges(t *testing.T) {
	st := testdb.New(t)
	e1 := newEmployee(t, st, "a@test.com")
	e2 := newEmployee(t, st, "b@test.com")

	id, err := st.CreateServiceCharge(ctx, e1, 10, 2026, 1500.25)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateServiceCharge(ctx, e1, 11, 2026, 2000); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.ServiceChargeExists(ctx, e1, 10, 2026); !ok {
		t.Error("exists = false")
	}
	latest, err := st.LatestServiceCharge(ctx, e1)
	if err != nil || latest.Month != 11 || latest.Amount != 2000 {
		t.Errorf("latest = %+v, %v", latest, err)
	}
	if _, err := st.LatestServiceCharge(ctx, e2); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("latest none err = %v", err)
	}
	if err := st.UpdateServiceChargeAmount(ctx, id, 99.5); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateServiceChargeAmount(ctx, "00000000-0000-0000-0000-000000000000", 1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("update missing err = %v", err)
	}
	sc, err := st.GetServiceChargeWithEmployee(ctx, id)
	if err != nil || sc.Amount != 99.5 || sc.Employee == nil || sc.Employee.ID != e1 {
		t.Errorf("with employee = %+v, %v", sc, err)
	}

	if err := st.ReplaceServiceChargesForPeriod(ctx, 10, 2026, []string{e1, e2}, 700); err != nil {
		t.Fatal(err)
	}
	all, _ := st.ListServiceChargesWithEmployee(ctx)
	if len(all) != 3 {
		t.Fatalf("after replace = %d rows, want 3", len(all))
	}
	if all[0].Month != 11 {
		t.Errorf("order: first month = %d, want 11 (year desc, month desc)", all[0].Month)
	}
	for _, r := range all {
		if r.Month == 10 && r.Amount != 700 {
			t.Errorf("replaced row amount = %v", r.Amount)
		}
	}
	if err := st.DeleteServiceCharge(ctx, all[0].ID); err != nil {
		t.Fatal(err)
	}
}

func TestInsertAuditLog(t *testing.T) {
	st := testdb.New(t)
	if err := st.InsertAuditLog(ctx, "actor", "SUPER_ADMIN", "TEST", nil, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	var n int
	st.Pool().QueryRow(ctx, `SELECT count(*) FROM "SystemAuditLog" WHERE details->>'a' = '1'`).Scan(&n)
	if n != 1 {
		t.Errorf("audit rows = %d", n)
	}
}

func TestCreateRequestSkipsUsedNumbers(t *testing.T) {
	st := testdb.New(t)
	eid := newEmployee(t, st, "e@test.com")
	n := store.NewRequest{DocType: "emp_cert", DocLang: "EN", Reason: "other", EmployeeID: eid}
	if r, err := st.CreateRequest(ctx, n); err != nil || r.RequestID != "REQ-001" {
		t.Fatalf("first: %+v, %v", r, err)
	}
	if _, err := st.Pool().Exec(ctx, `SELECT setval('"DocumentRequest_request_no_seq"', 1, false)`); err != nil {
		t.Fatal(err)
	}
	r, err := st.CreateRequest(ctx, n)
	if err != nil || r.RequestID != "REQ-002" {
		t.Fatalf("got %+v, %v; want REQ-002", r, err)
	}
}
