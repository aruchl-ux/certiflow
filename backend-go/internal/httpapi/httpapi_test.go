package httpapi

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestWriteJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, 201, map[string]int{"a": 1})
	if rec.Code != 201 {
		t.Errorf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=UTF-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"a":1}` {
		t.Errorf("body = %q", rec.Body.String())
	}
}

func TestError(t *testing.T) {
	rec := httptest.NewRecorder()
	Error(rec, 404, "Request not found")
	if rec.Code != 404 || strings.TrimSpace(rec.Body.String()) != `{"error":"Request not found"}` {
		t.Errorf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestInternalErrorHidesMessageOutsideDev(t *testing.T) {
	rec := httptest.NewRecorder()
	InternalError(rec, false, errors.New("secret detail"))
	if strings.Contains(rec.Body.String(), "secret detail") {
		t.Fatalf("leaked error: %s", rec.Body.String())
	}
	if strings.TrimSpace(rec.Body.String()) != `{"message":"Internal Server Error","success":false}` {
		t.Errorf("body = %s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	InternalError(rec, true, errors.New("secret detail"))
	if !strings.Contains(rec.Body.String(), "secret detail") {
		t.Errorf("dev mode should include message: %s", rec.Body.String())
	}
}

func TestSecureHeaders(t *testing.T) {
	h := SecureHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	for k, want := range map[string]string{
		"X-Frame-Options":        "SAMEORIGIN",
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func TestRecoverer(t *testing.T) {
	h := Recoverer(discard, false)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), "Internal Server Error") {
		t.Errorf("got %d %s", rec.Code, rec.Body.String())
	}
}

func TestDecodeJSONRejectsGarbage(t *testing.T) {
	var v map[string]any
	r := httptest.NewRequest("POST", "/", strings.NewReader("{nope"))
	if err := DecodeJSON(r, &v); err == nil {
		t.Fatal("want error")
	}
}
