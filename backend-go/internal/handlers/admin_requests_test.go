package handlers

import (
	"context"
	"errors"
	"testing"
	"time"

	"certiflow/backend/internal/store"
)

func newRequest(t *testing.T, e *env, tok, docType string) store.DocumentRequest {
	t.Helper()
	rec := e.do("POST", "/api/employee/requests", tok, map[string]any{"doc_type": docType, "doc_lang": "EN", "reason": "other"})
	expect(t, rec, 201, "request_id")
	return decode[store.DocumentRequest](t, rec)
}

func TestAdminRequiresAdminRole(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	expect(t, e.do("GET", "/api/admin/requests", s.empTok, nil), 403, "Forbidden: Insufficient role")
}

func TestAdminListRequestsEmbedsEmployee(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	newRequest(t, e, s.empTok, "emp_cert")
	list := decode[[]store.RequestWithEmployee](t, e.do("GET", "/api/admin/requests", s.adminTok, nil))
	if len(list) != 1 || list[0].Employee == nil || list[0].Employee.FirstName != "Somchai" {
		t.Fatalf("list = %+v", list)
	}
}

func TestIssueAndPickupFlow(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	r := newRequest(t, e, s.empTok, "emp_cert")
	base := "/api/admin/requests/" + r.ID

	expect(t, e.do("POST", base+"/pickup", s.adminTok, nil), 400, "Cannot confirm pickup for a request in PENDING status")
	rec := e.do("POST", base+"/issue", s.adminTok, nil)
	expect(t, rec, 200, "Document marked as issued — waiting for pickup")
	if got := decode[struct{ Request store.DocumentRequest }](t, rec).Request.Status; got != "WAITING_FOR_PICKUP" {
		t.Errorf("status after issue = %s", got)
	}
	expect(t, e.do("POST", base+"/issue", s.adminTok, nil), 400, "Cannot issue a request in WAITING_FOR_PICKUP status")
	expect(t, e.do("POST", base+"/pickup", s.adminTok, nil), 200, `"status":"DONE"`)
	expect(t, e.do("POST", "/api/admin/requests/nope/issue", s.adminTok, nil), 404, "Request not found")

	if auditCount(t, e.st, "REQUEST_ISSUED") != 1 || auditCount(t, e.st, "REQUEST_PICKED_UP") != 1 {
		t.Error("audit rows missing")
	}
}

func TestTrigger(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	r := newRequest(t, e, s.empTok, "emp_cert")
	e.gen.calls = nil
	expect(t, e.do("POST", "/api/admin/requests/"+r.ID+"/trigger", s.superTok, nil), 200, "Document triggered successfully")
	if len(e.gen.calls) != 1 || e.gen.calls[0] != r.ID {
		t.Errorf("calls = %v", e.gen.calls)
	}
	e.gen.err = errors.New("render failed")
	expect(t, e.do("POST", "/api/admin/requests/"+r.ID+"/trigger", s.superTok, nil), 500, "Internal Server Error")
}

func TestDeleteRequestRemovesFile(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	r := newRequest(t, e, s.empTok, "emp_cert")
	if err := e.st.SetRequestFile(context.Background(), r.ID, "https://x", time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	expect(t, e.do("DELETE", "/api/admin/requests/"+r.ID, s.adminTok, nil), 200, "Request deleted")
	if len(e.objects.removed) != 1 || e.objects.removed[0] != "documents/"+r.ID+".pdf" {
		t.Errorf("removed = %v", e.objects.removed)
	}
	expect(t, e.do("DELETE", "/api/admin/requests/"+r.ID, s.adminTok, nil), 404, "Request not found")
}
