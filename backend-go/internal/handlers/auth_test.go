package handlers

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"certiflow/backend/internal/audit"
	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/config"
	"certiflow/backend/internal/store"
)

func TestHealth(t *testing.T) {
	e := newEnv(t)
	expect(t, e.do("GET", "/health", "", nil), 200, `"service":"certiflow-backend-go"`)
}

func TestLoginEmployee(t *testing.T) {
	e := newEnv(t)
	e.seed()
	rec := e.do("POST", "/api/auth/login", "", map[string]string{"email": "emp@test.com", "password": "admin123"})
	expect(t, rec, 200, `"success":true`)
	ck := rec.Result().Cookies()
	if len(ck) != 1 || ck[0].Name != "token" || !ck[0].HttpOnly || ck[0].MaxAge != 8*3600 || ck[0].Secure {
		t.Errorf("cookie = %+v", ck)
	}
	out := decode[struct {
		User  auth.Payload `json:"user"`
		Token string       `json:"token"`
	}](t, rec)
	if out.User.Name != "Somchai Jaidee" || out.User.EmployeeID == nil || *out.User.EmpID != "EMP-1" || !out.User.MustChangePassword {
		t.Errorf("user = %+v", out.User)
	}
	if out.Token != ck[0].Value {
		t.Error("body token differs from cookie")
	}
}

func TestLoginAdminPayload(t *testing.T) {
	e := newEnv(t)
	e.seed()
	rec := e.do("POST", "/api/auth/login", "", map[string]string{"email": "super@test.com", "password": "admin123"})
	expect(t, rec, 200, `"name":"Admin"`)
	if strings.Contains(rec.Body.String(), "employeeId") {
		t.Errorf("admin payload has employeeId: %s", rec.Body.String())
	}
}

func TestLoginFailures(t *testing.T) {
	e := newEnv(t)
	e.seed()
	expect(t, e.do("POST", "/api/auth/login", "", map[string]string{"email": "emp@test.com", "password": "bad"}), 401, "Invalid credentials")
	expect(t, e.do("POST", "/api/auth/login", "", map[string]string{"email": "nobody@test.com", "password": "x"}), 401, "Invalid credentials")
	expect(t, e.do("POST", "/api/auth/login", "", map[string]string{"email": "not-an-email", "password": ""}), 400, `"message":"Validation failed"`)
	expect(t, e.do("POST", "/api/auth/login", "", "{garbage"), 400, "Validation failed")
}

func TestLoginUpgradesLegacyHash(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	id, err := e.st.CreateUser(ctx, store.NewUser{Email: "old@test.com", PasswordHash: auth.LegacyHash("legacy1"), Role: "GENERAL_ADMIN"})
	if err != nil {
		t.Fatal(err)
	}
	e.login("old@test.com", "legacy1")
	u, _ := e.st.GetUserByID(ctx, id)
	if !strings.HasPrefix(u.Password, "$2") {
		t.Fatalf("hash not upgraded: %q", u.Password)
	}
	e.login("old@test.com", "legacy1") // still works with bcrypt hash
}

func TestChangePassword(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	expect(t, e.do("POST", "/api/auth/change-password", "", map[string]string{"currentPassword": "admin123", "newPassword": "newpass1"}), 401, "Access denied. No token provided.")
	expect(t, e.do("POST", "/api/auth/change-password", "garbage", map[string]string{}), 403, "Invalid or expired token")
	expect(t, e.do("POST", "/api/auth/change-password", s.empTok, map[string]string{"currentPassword": "admin123"}), 400, "currentPassword and newPassword are required")
	expect(t, e.do("POST", "/api/auth/change-password", s.empTok, map[string]string{"currentPassword": "admin123", "newPassword": "123"}), 400, "Password must be at least 6 characters")
	expect(t, e.do("POST", "/api/auth/change-password", s.empTok, map[string]string{"currentPassword": "wrong", "newPassword": "newpass1"}), 401, "Current password is incorrect")
	expect(t, e.do("POST", "/api/auth/change-password", s.empTok, map[string]string{"currentPassword": "admin123", "newPassword": "newpass1"}), 200, "Password changed successfully")
	e.login("emp@test.com", "newpass1")
	u, _ := e.st.GetUserByID(context.Background(), s.empUserID)
	if u.MustChangePassword {
		t.Error("must_change_password still true")
	}
}

func TestLogoutClearsCookie(t *testing.T) {
	e := newEnv(t)
	rec := e.do("POST", "/api/auth/logout", "", nil)
	expect(t, rec, 200, "Logged out successfully")
	if sc := rec.Header().Get("Set-Cookie"); !strings.Contains(sc, "token=") || !strings.Contains(sc, "Max-Age=0") {
		t.Errorf("Set-Cookie = %q", sc)
	}
}

func TestCORSPreflight(t *testing.T) {
	e := newEnv(t)
	req := httptest.NewRequest("OPTIONS", "/api/auth/login", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "content-type")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" || rec.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("CORS headers = %v", rec.Header())
	}
}

func TestCookiesInProduction(t *testing.T) {
	e := newEnv(t)
	e.seed()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewRouter(&Deps{
		Config:    config.Config{JWTSecret: "test-secret", Env: "production", FrontendOrigins: []string{"http://localhost:5173"}},
		Store:     e.st,
		Audit:     audit.New(e.st, log),
		Generator: e.gen,
		Jobs:      syncJobs{},
		Objects:   e.objects,
		Log:       log,
	})
	call := func(path, body string) string {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Header().Get("Set-Cookie")
	}
	login := call("/api/auth/login", `{"email":"emp@test.com","password":"admin123"}`)
	for _, want := range []string{"Secure", "SameSite=None"} {
		if !strings.Contains(login, want) {
			t.Errorf("login Set-Cookie %q lacks %s", login, want)
		}
	}
	logout := call("/api/auth/logout", "")
	for _, want := range []string{"Secure", "SameSite=None", "Max-Age=0"} {
		if !strings.Contains(logout, want) {
			t.Errorf("logout Set-Cookie %q lacks %s", logout, want)
		}
	}
}
