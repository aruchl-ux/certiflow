package generator

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"certiflow/backend/internal/store"
	"certiflow/backend/internal/testdb"
)

type fakeObjects struct {
	uploaded  map[string][]byte
	uploadErr error
}

func (f *fakeObjects) EnsureBucket(ctx context.Context, bucket string) error { return nil }
func (f *fakeObjects) Upload(ctx context.Context, bucket, name, ct string, data []byte) error {
	if f.uploadErr != nil {
		return f.uploadErr
	}
	f.uploaded[bucket+"/"+name] = data
	return nil
}
func (f *fakeObjects) SignedURL(ctx context.Context, bucket, name string, exp int) (string, error) {
	return "https://signed/" + name, nil
}

var ctx = context.Background()

func setup(t *testing.T) (*store.Store, string) {
	st := testdb.New(t)
	uid := testdb.CreateUser(t, st, "e@test.com", "EMPLOYEE", "pw1234")
	eid := testdb.CreateEmployee(t, st, uid, store.NewEmployee{Prefix: testdb.Ptr("Mr."), FirstName: "Somchai",
		LastName: "Jaidee", Salary: testdb.Ptr(50000.0)})
	return st, eid
}

func newGen(st *store.Store, obj ObjectStore) *Generator {
	g := New(st, obj, slog.New(slog.NewTextHandler(io.Discard, nil)))
	g.now = func() time.Time { return time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC) }
	return g
}

func TestGenerateSalaryCert(t *testing.T) {
	st, eid := setup(t)
	scID, _ := st.CreateServiceCharge(ctx, eid, 10, 2026, 1500)
	req, _ := st.CreateRequest(ctx, store.NewRequest{DocType: "salary_cert", DocLang: "EN", Reason: "financial", EmployeeID: eid})
	obj := &fakeObjects{uploaded: map[string][]byte{}}

	if err := newGen(st, obj).Generate(ctx, req.ID); err != nil {
		t.Fatal(err)
	}
	pdf := obj.uploaded["documents/"+req.ID+".pdf"]
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("no PDF uploaded")
	}
	got, _ := st.GetRequest(ctx, req.ID)
	if got.Status != store.StatusPending {
		t.Errorf("status = %s, want PENDING (generation must not advance status)", got.Status)
	}
	if got.FileURL == nil || *got.FileURL != "https://signed/"+req.ID+".pdf" {
		t.Errorf("file_url = %v", got.FileURL)
	}
	if got.ServiceChargeID == nil || *got.ServiceChargeID != scID {
		t.Errorf("service_charge_id = %v, want %s", got.ServiceChargeID, scID)
	}
	if want := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC); got.ExpiresAt == nil || !got.ExpiresAt.Equal(want) {
		t.Errorf("expires_at = %v, want %v", got.ExpiresAt, want)
	}
}

func TestGenerateUnsupportedTypeIsNoop(t *testing.T) {
	st, eid := setup(t)
	req, _ := st.CreateRequest(ctx, store.NewRequest{DocType: "payslip_copy", DocLang: "EN", Reason: "other", EmployeeID: eid})
	obj := &fakeObjects{uploaded: map[string][]byte{}}
	if err := newGen(st, obj).Generate(ctx, req.ID); err != nil {
		t.Fatal(err)
	}
	if len(obj.uploaded) != 0 {
		t.Error("uploaded for unsupported type")
	}
}

func TestGenerateUploadErrorLeavesRequestUntouched(t *testing.T) {
	st, eid := setup(t)
	req, _ := st.CreateRequest(ctx, store.NewRequest{DocType: "emp_cert", DocLang: "EN", Reason: "other", EmployeeID: eid})
	obj := &fakeObjects{uploaded: map[string][]byte{}, uploadErr: errors.New("down")}
	if err := newGen(st, obj).Generate(ctx, req.ID); err == nil {
		t.Fatal("want error")
	}
	got, _ := st.GetRequest(ctx, req.ID)
	if got.FileURL != nil || got.Status != store.StatusPending {
		t.Errorf("request changed: %+v", got)
	}
}

func TestGenerateMissingRequest(t *testing.T) {
	st, _ := setup(t)
	err := newGen(st, &fakeObjects{uploaded: map[string][]byte{}}).Generate(ctx, "00000000-0000-0000-0000-000000000000")
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}
