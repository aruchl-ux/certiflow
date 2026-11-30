package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"certiflow/backend/internal/audit"
	"certiflow/backend/internal/config"
	"certiflow/backend/internal/format"
	"certiflow/backend/internal/store"
	"certiflow/backend/internal/testdb"
)

type fakeGenerator struct {
	mu    sync.Mutex
	calls []string
	err   error
}

func (f *fakeGenerator) Generate(ctx context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, id)
	return f.err
}

// syncJobs runs jobs inline so tests are deterministic.
type syncJobs struct{}

func (syncJobs) Submit(name string, fn func(context.Context) error) bool {
	_ = fn(context.Background())
	return true
}

type fakeObjects struct{ removed []string }

func (f *fakeObjects) Remove(ctx context.Context, bucket string, names ...string) error {
	for _, n := range names {
		f.removed = append(f.removed, bucket+"/"+n)
	}
	return nil
}

type env struct {
	t       *testing.T
	h       http.Handler
	st      *store.Store
	gen     *fakeGenerator
	objects *fakeObjects
}

func newEnv(t *testing.T) *env {
	st := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := &env{t: t, st: st, gen: &fakeGenerator{}, objects: &fakeObjects{}}
	e.h = NewRouter(&Deps{
		Config:    config.Config{JWTSecret: "test-secret", Env: "test", FrontendOrigins: []string{"http://localhost:5173"}},
		Store:     st,
		Audit:     audit.New(st, log),
		Generator: e.gen,
		Jobs:      syncJobs{},
		Objects:   e.objects,
		Log:       log,
	})
	return e
}

func (e *env) do(method, path, token string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var rdr io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rdr = strings.NewReader(b)
	default:
		j, err := json.Marshal(b)
		if err != nil {
			e.t.Fatal(err)
		}
		rdr = bytes.NewReader(j)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *env) login(email, password string) string {
	e.t.Helper()
	rec := e.do("POST", "/api/auth/login", "", map[string]string{"email": email, "password": password})
	if rec.Code != 200 {
		e.t.Fatalf("login %s: %d %s", email, rec.Code, rec.Body.String())
	}
	return decode[struct {
		Token string `json:"token"`
	}](e.t, rec).Token
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func expect(t *testing.T, rec *httptest.ResponseRecorder, status int, bodyContains string) {
	t.Helper()
	if rec.Code != status || !strings.Contains(rec.Body.String(), bodyContains) {
		t.Fatalf("got %d %s; want %d containing %q", rec.Code, rec.Body.String(), status, bodyContains)
	}
}

type seeded struct {
	superID, adminID, empUserID, empID string
	superTok, adminTok, empTok         string
}

// seed creates super@/admin@/emp@test.com (password admin123); emp has Thai ID 1234567890123.
func (e *env) seed() seeded {
	s := seeded{
		superID:   testdb.CreateUser(e.t, e.st, "super@test.com", "SUPER_ADMIN", "admin123"),
		adminID:   testdb.CreateUser(e.t, e.st, "admin@test.com", "GENERAL_ADMIN", "admin123"),
		empUserID: testdb.CreateUser(e.t, e.st, "emp@test.com", "EMPLOYEE", "admin123"),
	}
	s.empID = testdb.CreateEmployee(e.t, e.st, s.empUserID, store.NewEmployee{
		EmployeeID: "EMP-1", Prefix: testdb.Ptr("Mr."), FirstName: "Somchai", LastName: "Jaidee",
		ThaiID: testdb.Ptr("1234567890123"), Department: testdb.Ptr("Engineering"), Position: testdb.Ptr("Developer"),
		Salary: testdb.Ptr(50000.0), EmploymentDate: format.ParseDate("2022-07-01"),
	})
	s.superTok = e.login("super@test.com", "admin123")
	s.adminTok = e.login("admin@test.com", "admin123")
	s.empTok = e.login("emp@test.com", "admin123")
	return s
}

func auditCount(t *testing.T, st *store.Store, action string) int {
	var n int
	if err := st.Pool().QueryRow(context.Background(), `SELECT count(*) FROM "SystemAuditLog" WHERE action = $1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func testdbCreateUser(e *env, email, role string) string {
	return testdb.CreateUser(e.t, e.st, email, role, "admin123")
}

func testdbCreateEmployee(e *env, userID string) string {
	return testdb.CreateEmployee(e.t, e.st, userID, store.NewEmployee{})
}
