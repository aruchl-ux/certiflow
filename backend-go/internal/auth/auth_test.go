package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var secret = []byte("test-secret")

func TestHashAndVerifyBcrypt(t *testing.T) {
	h, err := HashPassword("secret1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$2") {
		t.Fatalf("hash %q is not bcrypt", h)
	}
	if ok, up := VerifyPassword(h, "secret1"); !ok || up {
		t.Errorf("Verify(correct) = %v,%v want true,false", ok, up)
	}
	if ok, _ := VerifyPassword(h, "wrong"); ok {
		t.Error("Verify(wrong) = true")
	}
}

func TestVerifyLegacySHA256(t *testing.T) {
	sum := sha256.Sum256([]byte("admin123"))
	stored := hex.EncodeToString(sum[:])
	if LegacyHash("admin123") != stored {
		t.Fatal("LegacyHash mismatch")
	}
	if ok, up := VerifyPassword(stored, "admin123"); !ok || !up {
		t.Errorf("legacy correct = %v,%v want true,true", ok, up)
	}
	if ok, up := VerifyPassword(stored, "nope"); ok || up {
		t.Errorf("legacy wrong = %v,%v want false,false", ok, up)
	}
}

func TestHashPasswordTooLong(t *testing.T) {
	if _, err := HashPassword(strings.Repeat("a", 73)); err != ErrPasswordTooLong {
		t.Fatalf("err = %v, want ErrPasswordTooLong", err)
	}
}

func strp(s string) *string { return &s }

func TestSignAndParseToken(t *testing.T) {
	now := time.Now()
	p := Payload{UserID: "u1", Role: RoleEmployee, EmployeeID: strp("e1"), EmpID: strp("EMP-1"), Name: "A B", MustChangePassword: true}
	tok, err := SignToken(secret, p, now)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseToken(secret, tok)
	if err != nil {
		t.Fatal(err)
	}
	if c.UserID != "u1" || *c.EmployeeID != "e1" || !c.MustChangePassword {
		t.Errorf("claims = %+v", c)
	}
	if got := c.ExpiresAt.Time.Sub(c.IssuedAt.Time); got != TokenTTL {
		t.Errorf("ttl = %v", got)
	}
	if _, err := ParseToken([]byte("other"), tok); err == nil {
		t.Error("wrong secret accepted")
	}
	expired, _ := SignToken(secret, p, now.Add(-9*time.Hour))
	if _, err := ParseToken(secret, expired); err == nil {
		t.Error("expired token accepted")
	}
}

func TestAdminPayloadOmitsEmployeeFields(t *testing.T) {
	tok, _ := SignToken(secret, Payload{UserID: "u", Role: RoleSuperAdmin, Name: "Admin"}, time.Now())
	c, err := ParseToken(secret, tok)
	if err != nil {
		t.Fatal(err)
	}
	if c.EmployeeID != nil || c.EmpID != nil {
		t.Errorf("admin claims carry employee fields: %+v", c)
	}
}

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(UserFrom(r.Context()).Role))
	})
}

func TestAuthenticate(t *testing.T) {
	h := Authenticate(secret)(okHandler())
	tok, _ := SignToken(secret, Payload{UserID: "u", Role: RoleGeneralAdmin}, time.Now())

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), "Access denied. No token provided.") {
		t.Errorf("no token: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer garbage")
	h.ServeHTTP(rec, req)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "Invalid or expired token") {
		t.Errorf("bad token: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{Name: "token", Value: tok})
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != RoleGeneralAdmin {
		t.Errorf("cookie token: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("bearer token: %d %s", rec.Code, rec.Body.String())
	}
}

func TestRequireRole(t *testing.T) {
	h := RequireRole(RoleSuperAdmin, RoleGeneralAdmin)(okHandler())
	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(WithUser(req.Context(), &Claims{Payload: Payload{Role: RoleEmployee}}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "Forbidden: Insufficient role") {
		t.Errorf("employee: %d %s", rec.Code, rec.Body.String())
	}
	req = req.WithContext(WithUser(req.Context(), &Claims{Payload: Payload{Role: RoleSuperAdmin}}))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("super admin: %d", rec.Code)
	}
}

func TestDummyVerify(t *testing.T) {
	start := time.Now()
	DummyVerify("anything")
	if time.Since(start) <= 0 {
		t.Error("DummyVerify took no time")
	}
}
