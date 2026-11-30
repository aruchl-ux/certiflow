# CertiFlow Go Backend Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the TypeScript/Hono backend with a Go backend in `backend-go/` that serves the same API to the unchanged frontend, deployed as a Docker container.

**Architecture:** chi router + pgx (direct Postgres, simple protocol for the PgBouncer pooler) + Supabase Storage REST for PDFs. `internal/docgen` is pure (data → PDF bytes). `internal/generator` orchestrates DB + storage + docgen. A bounded goroutine pool runs background generation. Handlers depend on a concrete `*store.Store` and small interfaces for generator, jobs and object storage, so tests can use fakes.

**Tech Stack:** Go 1.26, chi v5, go-chi/cors, pgx v5, golang-jwt v5, x/crypto/bcrypt, go-pdf/fpdf, google/uuid, Postgres 15 (Docker for tests), Prisma CLI (migrations only).

**Spec:** `docs/superpowers/specs/2026-11-30-go-backend-design.md`

## Global Constraints

- All new Go code lives in `backend-go/`, module path `certiflow/backend`. Never edit `backend/src/`.
- The only change allowed in `backend/` is the new migration folders under `backend/prisma/migrations/` (Task 4).
- Route paths, methods, status codes, JSON keys and error strings match the TS backend, except the behavior changes listed in the spec.
- Error strings the frontend matches on must be byte-identical: `"Access denied. No token provided."`, `"Invalid or expired token"`.
- JSON keys are DB column names (snake_case). The embedded relation key is `Employee`.
- Timestamps are serialized as RFC 3339 UTC (`time.Time` in UTC → `...Z`).
- Every SQL write sets `updated_at = (now() AT TIME ZONE 'UTC')` (constant `nowUTC`).
- Passwords: bcrypt cost 10. Legacy SHA-256 hex hashes are verified in constant time and upgraded on login. Passwords over 72 bytes are rejected.
- Document generation never changes `status` (spec behavior change 2).
- Request IDs come from the sequence `"DocumentRequest_request_no_seq"`. Below 1000 they are padded to 3 digits.
- DB errors return 500 `{"error":"Database error"}` and are logged. Never send raw DB error text to the client.
- Integration tests need `TEST_DATABASE_URL`. Run them with `go test -p 1 ./...` (packages share one database).
- Commands below are PowerShell, run from `backend-go/` unless stated otherwise.
- Run `gofmt -w .` and `go vet ./...` before every commit (code blocks in this plan may not be column-aligned).
- Commit after each task. Messages are conventional commits ending with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## File Map

```
backend/prisma/migrations/20261130000000_visa_dates_nullable/migration.sql   (new)
backend/prisma/migrations/20261130000100_request_id_sequence/migration.sql   (new)
backend-go/
  go.mod, go.sum, .dockerignore, Dockerfile, docker-compose.test.yml, README.md
  cmd/server/main.go                 wiring, graceful shutdown, -healthcheck
  cmd/seed/main.go                   3 seed users
  internal/config/config.go          env → Config
  internal/httpapi/json.go           WriteJSON, Error, InternalError, DecodeJSON
  internal/httpapi/middleware.go     SecureHeaders, Recoverer, RequestLogger
  internal/format/format.go          ParseDate, LongDate, Money, Number
  internal/auth/password.go          HashPassword, VerifyPassword
  internal/auth/jwt.go               Payload, Claims, SignToken, ParseToken
  internal/auth/middleware.go        Authenticate, RequireRole, UserFrom
  internal/store/db.go               Store, Open, WithTx, ErrNotFound, error helpers
  internal/store/models.go           row structs + JSON tags
  internal/store/users.go            "User" queries
  internal/store/employees.go        "Employee" queries
  internal/store/requests.go         "DocumentRequest" queries
  internal/store/service_charges.go  "ServiceCharge" queries
  internal/store/audit.go            "SystemAuditLog" insert
  internal/testdb/testdb.go          test DB reset + migrations + truncate
  internal/testdb/fixtures.go        CreateUser, CreateEmployee, Ptr
  internal/audit/audit.go            Logger.Log (never fails the request)
  internal/docgen/data.go            input types + data builders
  internal/docgen/paragraphs.go      paragraph text for 3 doc types
  internal/docgen/render.go          PDF rendering + Wrap
  internal/docgen/fonts/Sarabun-Regular.ttf
  internal/storage/storage.go        Supabase Storage REST client
  internal/jobs/runner.go            bounded background runner
  internal/generator/generator.go    request → PDF → storage → DB
  internal/handlers/deps.go          Deps + interfaces
  internal/handlers/router.go        NewRouter
  internal/handlers/util.go          validation/normalization helpers
  internal/handlers/auth.go          /api/auth/*
  internal/handlers/employee.go      /api/employee/*
  internal/handlers/admin_requests.go
  internal/handlers/admin_users.go
  internal/handlers/admin_service_charges.go
  scripts/parity/main.go             record + compare API scenario
docker-compose.yml                   (modify) backend → backend-go, add migrate
backend/.env.docker.example          (modify) add DIRECT_URL, SUPABASE_*
DEPLOYMENT.md                        (modify) Docker/Dokploy section
```

---

### Task 1: Module scaffold, config, HTTP helpers

**Files:**
- Create: `backend-go/go.mod`, `backend-go/internal/config/config.go`, `backend-go/internal/config/config_test.go`
- Create: `backend-go/internal/httpapi/json.go`, `backend-go/internal/httpapi/middleware.go`, `backend-go/internal/httpapi/httpapi_test.go`

**Interfaces:**
- Produces: `config.Config{DatabaseURL, SupabaseURL, SupabaseServiceRoleKey, JWTSecret string; FrontendOrigins []string; Env, Port string; DocgenConcurrency int}`, `config.Load(getenv func(string) string) (Config, error)`, `(Config).IsProduction() bool`, `(Config).IsDevelopment() bool`
- Produces: `httpapi.WriteJSON(w, status int, v any)`, `httpapi.Error(w, status int, msg string)`, `httpapi.InternalError(w, dev bool, err error)`, `httpapi.DecodeJSON(r *http.Request, v any) error`, `httpapi.SecureHeaders(http.Handler) http.Handler`, `httpapi.Recoverer(log *slog.Logger, dev bool) func(http.Handler) http.Handler`, `httpapi.RequestLogger(log *slog.Logger) func(http.Handler) http.Handler`

- [ ] **Step 1: Init module and add dependencies**

Run from the repo root:
```powershell
New-Item -ItemType Directory -Force backend-go | Out-Null
Set-Location backend-go
go mod init certiflow/backend
go get github.com/go-chi/chi/v5@latest github.com/go-chi/cors@latest github.com/jackc/pgx/v5@latest github.com/golang-jwt/jwt/v5@latest golang.org/x/crypto@latest github.com/go-pdf/fpdf@latest github.com/google/uuid@latest
```
Expected: `go.mod` lists all 7 modules. (`go mod tidy` in later tasks will move them from indirect to direct.)

- [ ] **Step 2: Write the failing config test**

`backend-go/internal/config/config_test.go`:
```go
package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func required() map[string]string {
	return map[string]string{
		"DATABASE_URL":              "postgres://x",
		"SUPABASE_URL":              "https://p.supabase.co/",
		"SUPABASE_SERVICE_ROLE_KEY": "k",
		"JWT_SECRET":                "s",
	}
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(required()))
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != "3001" {
		t.Errorf("Port = %q, want 3001", c.Port)
	}
	if c.SupabaseURL != "https://p.supabase.co" {
		t.Errorf("SupabaseURL = %q, want trailing slash trimmed", c.SupabaseURL)
	}
	if len(c.FrontendOrigins) != 1 || c.FrontendOrigins[0] != "http://localhost:5173" {
		t.Errorf("FrontendOrigins = %v", c.FrontendOrigins)
	}
	if c.DocgenConcurrency != 4 {
		t.Errorf("DocgenConcurrency = %d, want 4", c.DocgenConcurrency)
	}
	if c.IsProduction() || c.IsDevelopment() {
		t.Error("empty NODE_ENV must be neither production nor development")
	}
}

func TestLoadMissingRequired(t *testing.T) {
	m := required()
	delete(m, "JWT_SECRET")
	delete(m, "DATABASE_URL")
	_, err := Load(env(m))
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL, JWT_SECRET") {
		t.Fatalf("err = %v, want both names sorted", err)
	}
}

func TestLoadOverrides(t *testing.T) {
	m := required()
	m["FRONTEND_URL"] = " https://a.dev , ,https://b.dev"
	m["PORT"] = "8080"
	m["NODE_ENV"] = "production"
	m["DOCGEN_CONCURRENCY"] = "2"
	c, err := Load(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(c.FrontendOrigins, "|") != "https://a.dev|https://b.dev" {
		t.Errorf("FrontendOrigins = %v", c.FrontendOrigins)
	}
	if c.Port != "8080" || !c.IsProduction() || c.DocgenConcurrency != 2 {
		t.Errorf("overrides not applied: %+v", c)
	}
}

func TestLoadBadConcurrency(t *testing.T) {
	m := required()
	m["DOCGEN_CONCURRENCY"] = "0"
	if _, err := Load(env(m)); err == nil {
		t.Fatal("want error for DOCGEN_CONCURRENCY=0")
	}
}
```

- [ ] **Step 3: Run test to verify it fails**

Run: `go test ./internal/config/`
Expected: FAIL, `undefined: Load`

- [ ] **Step 4: Implement config**

`backend-go/internal/config/config.go`:
```go
// Package config loads server configuration from environment variables.
package config

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type Config struct {
	DatabaseURL            string
	SupabaseURL            string
	SupabaseServiceRoleKey string
	JWTSecret              string
	FrontendOrigins        []string
	Env                    string // value of NODE_ENV, kept for parity with existing env files
	Port                   string
	DocgenConcurrency      int
}

func (c Config) IsProduction() bool  { return c.Env == "production" }
func (c Config) IsDevelopment() bool { return c.Env == "development" }

// Load reads configuration using getenv (os.Getenv in production).
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		DatabaseURL:            getenv("DATABASE_URL"),
		SupabaseURL:            strings.TrimRight(getenv("SUPABASE_URL"), "/"),
		SupabaseServiceRoleKey: getenv("SUPABASE_SERVICE_ROLE_KEY"),
		JWTSecret:              getenv("JWT_SECRET"),
		Env:                    getenv("NODE_ENV"),
		Port:                   getenv("PORT"),
		DocgenConcurrency:      4,
	}

	var missing []string
	for name, v := range map[string]string{
		"DATABASE_URL":              c.DatabaseURL,
		"SUPABASE_URL":              c.SupabaseURL,
		"SUPABASE_SERVICE_ROLE_KEY": c.SupabaseServiceRoleKey,
		"JWT_SECRET":                c.JWTSecret,
	} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return Config{}, fmt.Errorf("missing required env: %s", strings.Join(missing, ", "))
	}

	if c.Port == "" {
		c.Port = "3001"
	}

	origins := getenv("FRONTEND_URL")
	if origins == "" {
		origins = "http://localhost:5173"
	}
	for _, o := range strings.Split(origins, ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.FrontendOrigins = append(c.FrontendOrigins, o)
		}
	}

	if v := getenv("DOCGEN_CONCURRENCY"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("DOCGEN_CONCURRENCY must be a positive integer, got %q", v)
		}
		c.DocgenConcurrency = n
	}
	return c, nil
}
```

- [ ] **Step 5: Run config tests**

Run: `go test ./internal/config/`
Expected: PASS

- [ ] **Step 6: Write the failing httpapi tests**

`backend-go/internal/httpapi/httpapi_test.go`:
```go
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
```

- [ ] **Step 7: Run to verify failure**

Run: `go test ./internal/httpapi/`
Expected: FAIL, `undefined: WriteJSON`

- [ ] **Step 8: Implement httpapi**

`backend-go/internal/httpapi/json.go`:
```go
// Package httpapi holds JSON response helpers and HTTP middleware shared by all handlers.
package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
)

const maxBodyBytes = 5 << 20 // bulk import can be large

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Error writes {"error": msg}, the shape every TS route used.
func Error(w http.ResponseWriter, status int, msg string) {
	WriteJSON(w, status, map[string]string{"error": msg})
}

// InternalError mirrors the TS errorHandler: generic message unless dev.
func InternalError(w http.ResponseWriter, dev bool, err error) {
	body := map[string]any{"success": false, "message": "Internal Server Error"}
	if dev && err != nil {
		body["message"] = err.Error()
	}
	WriteJSON(w, http.StatusInternalServerError, body)
}

func DecodeJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes)).Decode(v)
}
```

`backend-go/internal/httpapi/middleware.go`:
```go
package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

// SecureHeaders sets the same defaults as hono/secure-headers.
func SecureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Origin-Agent-Cluster", "?1")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Strict-Transport-Security", "max-age=15552000; includeSubDomains")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-DNS-Prefetch-Control", "off")
		h.Set("X-Download-Options", "noopen")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("X-Permitted-Cross-Domain-Policies", "none")
		h.Set("X-XSS-Protection", "0")
		next.ServeHTTP(w, r)
	})
}

func Recoverer(log *slog.Logger, dev bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if p := recover(); p != nil {
					if p == http.ErrAbortHandler {
						panic(p)
					}
					err := fmt.Errorf("panic: %v", p)
					log.Error("handler panic", "path", r.URL.Path, "err", err)
					InternalError(w, dev, err)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

func RequestLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			log.Info("request", "method", r.Method, "path", r.URL.Path,
				"status", ww.Status(), "duration_ms", time.Since(start).Milliseconds())
		})
	}
}
```

- [ ] **Step 9: Run tests**

Run: `go test ./internal/...`
Expected: PASS for config and httpapi

- [ ] **Step 10: Commit**

```powershell
go mod tidy
git add backend-go
git commit -m "feat(backend-go): scaffold module, config and HTTP helpers" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 2: Format helpers

**Files:**
- Create: `backend-go/internal/format/format.go`, `backend-go/internal/format/format_test.go`

**Interfaces:**
- Produces: `format.ParseDate(s string) *time.Time` (UTC, nil on empty/invalid), `format.LongDate(t *time.Time) string` ("January 05, 2026", "" for nil), `format.Money(v float64) string` ("1,234.50"), `format.Number(v float64) string` (JS `toLocaleString()` default: up to 3 decimals, trailing zeros trimmed)

- [ ] **Step 1: Write the failing test**

`backend-go/internal/format/format_test.go`:
```go
package format

import (
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	cases := map[string]string{
		"2026-05-13":               "2026-05-13T00:00:00Z",
		"2026-05-13T10:20:30.123Z": "2026-05-13T10:20:30.123Z",
		"2026-05-13T10:20:30":      "2026-05-13T10:20:30Z",
		"2026-05-13T10:20":         "2026-05-13T10:20:00Z",
		"2026/05/13":               "2026-05-13T00:00:00Z",
		"5/13/2026":                "2026-05-13T00:00:00Z",
		"05/13/2026":               "2026-05-13T00:00:00Z",
		" 2026-05-13 ":             "2026-05-13T00:00:00Z",
	}
	for in, want := range cases {
		got := ParseDate(in)
		if got == nil {
			t.Errorf("ParseDate(%q) = nil", in)
			continue
		}
		if s := got.Format(time.RFC3339Nano); s != want {
			t.Errorf("ParseDate(%q) = %s, want %s", in, s, want)
		}
	}
	for _, bad := range []string{"", "   ", "not a date", "2026-13-40"} {
		if got := ParseDate(bad); got != nil {
			t.Errorf("ParseDate(%q) = %v, want nil", bad, got)
		}
	}
}

func TestLongDate(t *testing.T) {
	d := time.Date(2026, 1, 5, 23, 0, 0, 0, time.UTC)
	if got := LongDate(&d); got != "January 05, 2026" {
		t.Errorf("LongDate = %q", got)
	}
	if got := LongDate(nil); got != "" {
		t.Errorf("LongDate(nil) = %q", got)
	}
}

func TestMoney(t *testing.T) {
	cases := map[float64]string{
		0: "0.00", 5: "5.00", 1234.5: "1,234.50", 1234567.891: "1,234,567.89", 999: "999.00", 1000: "1,000.00", -1500: "-1,500.00",
	}
	for in, want := range cases {
		if got := Money(in); got != want {
			t.Errorf("Money(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestNumber(t *testing.T) {
	cases := map[float64]string{
		50000: "50,000", 1234.5: "1,234.5", 1234.5678: "1,234.568", 12: "12", 0.25: "0.25",
	}
	for in, want := range cases {
		if got := Number(in); got != want {
			t.Errorf("Number(%v) = %q, want %q", in, got, want)
		}
	}
}
```

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/format/`
Expected: FAIL, `undefined: ParseDate`

- [ ] **Step 3: Implement**

`backend-go/internal/format/format.go`:
```go
// Package format holds date parsing and the en-US text formatting the TS backend
// got from Date/Number.toLocaleString.
package format

import (
	"math"
	"strconv"
	"strings"
	"time"
)

var dateLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04",
	"2006-01-02",
	"2006/01/02",
	"1/2/2006", // also accepts 05/13/2026
}

// ParseDate accepts the formats the frontend and CSV import send. It returns nil for empty or invalid input.
func ParseDate(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

// LongDate matches toLocaleDateString("en-US", {year:"numeric", month:"long", day:"2-digit"}) in UTC.
func LongDate(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format("January 02, 2006")
}

// Money matches toLocaleString("en-US", {minimumFractionDigits: 2}) for 2-decimal values.
func Money(v float64) string {
	return group(strconv.FormatFloat(v, 'f', 2, 64))
}

// Number matches the default toLocaleString(): at most 3 fraction digits, trailing zeros trimmed.
func Number(v float64) string {
	return group(strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64))
}

func group(s string) string {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	intPart, frac, hasFrac := strings.Cut(s, ".")
	var b strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	out := b.String()
	if hasFrac {
		out += "." + frac
	}
	if neg {
		out = "-" + out
	}
	return out
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/format/`
Expected: PASS

- [ ] **Step 5: Commit**

```powershell
git add backend-go/internal/format
git commit -m "feat(backend-go): add date and number formatting helpers" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 3: Auth (passwords, JWT, middleware)

**Files:**
- Create: `backend-go/internal/auth/password.go`, `backend-go/internal/auth/jwt.go`, `backend-go/internal/auth/middleware.go`, `backend-go/internal/auth/auth_test.go`

**Interfaces:**
- Consumes: `httpapi.Error`
- Produces:
  - `auth.ErrPasswordTooLong`, `auth.HashPassword(pw string) (string, error)`, `auth.VerifyPassword(stored, pw string) (ok, needsUpgrade bool)`, `auth.LegacyHash(pw string) string`
  - `auth.Payload{UserID, Role string; EmployeeID, EmpID *string; Name string; MustChangePassword bool}` (JSON keys `userId, role, employeeId, empId, name, mustChangePassword`)
  - `auth.Claims{Payload; jwt.RegisteredClaims}`, `auth.TokenTTL = 8h`, `auth.SignToken(secret []byte, p Payload, now time.Time) (string, error)`, `auth.ParseToken(secret []byte, token string) (*Claims, error)`
  - `auth.Authenticate(secret []byte) func(http.Handler) http.Handler`, `auth.RequireRole(roles ...string) func(http.Handler) http.Handler`, `auth.UserFrom(ctx) *Claims`, `auth.WithUser(ctx, *Claims) context.Context`
  - Role constants: `auth.RoleEmployee = "EMPLOYEE"`, `auth.RoleGeneralAdmin = "GENERAL_ADMIN"`, `auth.RoleSuperAdmin = "SUPER_ADMIN"`

- [ ] **Step 1: Write the failing tests**

`backend-go/internal/auth/auth_test.go`:
```go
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
```

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/auth/`
Expected: FAIL, `undefined: HashPassword`

- [ ] **Step 3: Implement passwords**

`backend-go/internal/auth/password.go`:
```go
// Package auth handles password hashing, JWTs and the auth middleware.
package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const bcryptCost = 10

var ErrPasswordTooLong = errors.New("password exceeds 72 bytes")

func HashPassword(pw string) (string, error) {
	if len(pw) > 72 {
		return "", ErrPasswordTooLong
	}
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcryptCost)
	return string(b), err
}

// LegacyHash is the unsalted SHA-256 hex the TS backend stored.
func LegacyHash(pw string) string {
	sum := sha256.Sum256([]byte(pw))
	return hex.EncodeToString(sum[:])
}

// VerifyPassword checks pw against a bcrypt or legacy SHA-256 hash.
// needsUpgrade is true when pw matched a legacy hash and should be re-hashed.
func VerifyPassword(stored, pw string) (ok, needsUpgrade bool) {
	if strings.HasPrefix(stored, "$2") {
		return bcrypt.CompareHashAndPassword([]byte(stored), []byte(pw)) == nil, false
	}
	ok = subtle.ConstantTimeCompare([]byte(LegacyHash(pw)), []byte(stored)) == 1
	return ok, ok
}
```

- [ ] **Step 4: Implement JWT**

`backend-go/internal/auth/jwt.go`:
```go
package auth

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	RoleEmployee     = "EMPLOYEE"
	RoleGeneralAdmin = "GENERAL_ADMIN"
	RoleSuperAdmin   = "SUPER_ADMIN"
)

const TokenTTL = 8 * time.Hour

// Payload is the token body and the "user" object in the login response.
type Payload struct {
	UserID             string  `json:"userId"`
	Role               string  `json:"role"`
	EmployeeID         *string `json:"employeeId,omitempty"`
	EmpID              *string `json:"empId,omitempty"`
	Name               string  `json:"name"`
	MustChangePassword bool    `json:"mustChangePassword"`
}

type Claims struct {
	Payload
	jwt.RegisteredClaims
}

func SignToken(secret []byte, p Payload, now time.Time) (string, error) {
	c := Claims{Payload: p, RegisteredClaims: jwt.RegisteredClaims{
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(TokenTTL)),
	}}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(secret)
}

func ParseToken(secret []byte, token string) (*Claims, error) {
	c := &Claims{}
	_, err := jwt.ParseWithClaims(token, c, func(*jwt.Token) (any, error) { return secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	return c, nil
}
```

- [ ] **Step 5: Implement middleware**

`backend-go/internal/auth/middleware.go`:
```go
package auth

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"certiflow/backend/internal/httpapi"
)

type ctxKey struct{}

func WithUser(ctx context.Context, c *Claims) context.Context {
	return context.WithValue(ctx, ctxKey{}, c)
}

// UserFrom returns the authenticated claims, or nil if the route is unauthenticated.
func UserFrom(ctx context.Context) *Claims {
	c, _ := ctx.Value(ctxKey{}).(*Claims)
	return c
}

// Authenticate reads the token from the "token" cookie, falling back to "Authorization: Bearer".
func Authenticate(secret []byte) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := ""
			if ck, err := r.Cookie("token"); err == nil {
				token = ck.Value
			}
			if token == "" {
				if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
					token = strings.TrimPrefix(h, "Bearer ")
				}
			}
			if token == "" {
				httpapi.Error(w, http.StatusUnauthorized, "Access denied. No token provided.")
				return
			}
			c, err := ParseToken(secret, token)
			if err != nil {
				httpapi.Error(w, http.StatusForbidden, "Invalid or expired token")
				return
			}
			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), c)))
		})
	}
}

func RequireRole(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := UserFrom(r.Context())
			if c == nil || !slices.Contains(roles, c.Role) {
				httpapi.Error(w, http.StatusForbidden, "Forbidden: Insufficient role")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
```

- [ ] **Step 6: Run tests**

Run: `go test ./internal/auth/`
Expected: PASS

- [ ] **Step 7: Commit**

```powershell
go mod tidy
git add backend-go
git commit -m "feat(backend-go): add bcrypt/legacy password hashing, JWT and auth middleware" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 4: Migrations, test database harness, store foundation (users, employees)

**Files:**
- Create: `backend/prisma/migrations/20261130000000_visa_dates_nullable/migration.sql`
- Create: `backend/prisma/migrations/20261130000100_request_id_sequence/migration.sql`
- Create: `backend-go/docker-compose.test.yml`
- Create: `backend-go/internal/store/db.go`, `models.go`, `users.go`, `employees.go`, `store_test.go`, `db_url_test.go`
- Create: `backend-go/internal/testdb/testdb.go`, `backend-go/internal/testdb/fixtures.go`

**Interfaces:**
- Consumes: `auth.HashPassword`
- Produces:
  - `store.Store`, `store.Open(ctx, dsn string) (*Store, error)` (strips Prisma-only URL params such as `pgbouncer=true`), `(*Store).Close()`, `(*Store).Pool() *pgxpool.Pool`, `(*Store).WithTx(ctx, fn func(tx *Store) error) error`
  - `store.ErrNotFound`, `store.IsUniqueViolation(err) bool`, `store.IsForeignKeyViolation(err) bool`
  - Models: `store.User`, `store.Employee`, `store.EmployeeBrief`, `store.UserWithEmployee`, `store.DocumentRequest`, `store.RequestWithEmployee`, `store.ServiceCharge`, `store.ServiceChargeWithEmployee` (fields below)
  - Users: `GetUserByEmail(ctx, email) (*User, error)`, `GetUserByID(ctx, id) (*User, error)`, `EmailExists(ctx, email) (bool, error)`, `CreateUser(ctx, NewUser{Email, PasswordHash, Role}) (string, error)`, `SetPasswordHash(ctx, id, hash) error`, `ChangePassword(ctx, id, hash) error`, `ResetPassword(ctx, id, hash) error`, `UpdateUser(ctx, id string, email, role *string) (*User, error)`, `DeleteUser(ctx, id) error`, `ListUsersWithEmployee(ctx, role string) ([]UserWithEmployee, error)`
  - Employees: `GetEmployeeByID(ctx, id)`, `GetEmployeeByUserID(ctx, userID)` → `(*Employee, error)`; `EmployeesByIDs(ctx, ids []string) (map[string]*Employee, error)`; `CreateEmployee(ctx, NewEmployee) (string, error)`; `UpdateEmployeeByUserID(ctx, userID string, set map[string]any) error`; `DeleteEmployeeByUserID(ctx, userID) error`; `ListActiveEmployeeIDs(ctx) ([]string, error)`
  - `testdb.New(t testing.TB) *store.Store`, `testdb.CreateUser(t, st, email, role, password string) string`, `testdb.CreateEmployee(t, st, userID string, e store.NewEmployee) string`, `testdb.Ptr[T any](v T) *T`

- [ ] **Step 1: Start test Postgres**

`backend-go/docker-compose.test.yml`:
```yaml
services:
  testdb:
    image: postgres:15-alpine
    environment:
      POSTGRES_USER: postgres
      POSTGRES_PASSWORD: postgres
      POSTGRES_DB: certiflow_test
    ports:
      - "55432:5432"
    tmpfs:
      - /var/lib/postgresql/data
```
Run:
```powershell
docker compose -f docker-compose.test.yml up -d
docker compose -f docker-compose.test.yml exec testdb sh -c "until pg_isready -U postgres; do sleep 1; done; createdb -U postgres certiflow_shadow"
$env:TEST_DATABASE_URL = "postgres://postgres:postgres@localhost:55432/certiflow_test?sslmode=disable"
```
Expected: container running, `certiflow_shadow` created.

- [ ] **Step 2: Add the two migrations**

`backend/prisma/migrations/20261130000000_visa_dates_nullable/migration.sql`:
```sql
-- schema.prisma declares these optional; 20260513161921 created them NOT NULL,
-- which rejects every non-visa request on a migrations-built database.
ALTER TABLE "DocumentRequest" ALTER COLUMN "arrival_date" DROP NOT NULL,
ALTER COLUMN "departure_date" DROP NOT NULL,
ALTER COLUMN "last_travel_date" DROP NOT NULL;
```

`backend/prisma/migrations/20261130000100_request_id_sequence/migration.sql`:
```sql
-- Request numbers for REQ-NNN, replacing count(*)+1 (raced and reused numbers after deletes).
CREATE SEQUENCE IF NOT EXISTS "DocumentRequest_request_no_seq";
SELECT setval('"DocumentRequest_request_no_seq"',
  GREATEST(COALESCE((SELECT MAX(NULLIF(regexp_replace(request_id, '\D', '', 'g'), '')::bigint)
                     FROM "DocumentRequest"), 0), 1),
  (SELECT COUNT(*) > 0 FROM "DocumentRequest"));
```

- [ ] **Step 3: Verify migrations now match schema.prisma**

Run from `backend/` (needs `npm install` there once):
```powershell
Set-Location ..\backend
npx prisma migrate diff --from-migrations prisma/migrations --to-schema-datamodel prisma/schema.prisma --shadow-database-url "postgres://postgres:postgres@localhost:55432/certiflow_shadow?sslmode=disable" --script
Set-Location ..\backend-go
```
Expected: `-- This is an empty migration.` If it prints other statements, the migrations have more drift. Append exactly those statements to `20261130000000_visa_dates_nullable/migration.sql` and re-run until it is empty. If it prints `DROP SEQUENCE "DocumentRequest_request_no_seq"`, stop and report: Prisma is tracking the standalone sequence, and the approach needs a decision.

- [ ] **Step 4: Write store foundation code**

`backend-go/internal/store/db.go`:
```go
// Package store holds all SQL. Table and column names match the Prisma schema.
package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// nowUTC matches Prisma, which stores UTC in timestamp(3) columns.
const nowUTC = `(now() AT TIME ZONE 'UTC')`

var ErrNotFound = errors.New("store: not found")

type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Store struct {
	pool *pgxpool.Pool
	db   querier
}

// prismaOnlyParams are DATABASE_URL query params Prisma understands. pgx would send them to
// Postgres as runtime parameters, which fails ("unrecognized configuration parameter").
var prismaOnlyParams = []string{"pgbouncer", "connection_limit", "pool_timeout", "socket_timeout", "statement_cache_size", "schema"}

// cleanURL strips Prisma-only params from a postgres:// URL. Keyword/value DSNs are returned unchanged.
func cleanURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return raw
	}
	q := u.Query()
	for _, k := range prismaOnlyParams {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// Open connects with the simple protocol so it works behind PgBouncer transaction mode (Supabase port 6543).
func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(cleanURL(dsn))
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return &Store{pool: pool, db: pool}, nil
}

func (s *Store) Close()              { s.pool.Close() }
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// WithTx runs fn in a transaction. Call it on the root store only (no nesting).
func (s *Store) WithTx(ctx context.Context, fn func(tx *Store) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return fn(&Store{pool: s.pool, db: tx})
	})
}

func IsUniqueViolation(err error) bool     { return pgCode(err) == "23505" }
func IsForeignKeyViolation(err error) bool { return pgCode(err) == "23503" }

func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func affected(tag pgconn.CommandTag, err error) error {
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
```

`backend-go/internal/store/models.go`:
```go
package store

import (
	"encoding/json"
	"time"
)

type User struct {
	ID                  string     `json:"id"`
	Email               string     `json:"email"`
	Password            string     `json:"-"`
	Role                string     `json:"role"`
	MustChangePassword  bool       `json:"must_change_password"`
	FailedLoginAttempts int        `json:"failed_login_attempts"`
	LockoutUntil        *time.Time `json:"lockout_until"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type Employee struct {
	ID              string     `json:"id"`
	EmployeeID      string     `json:"employee_id"`
	Prefix          *string    `json:"prefix"`
	FirstName       string     `json:"first_name"`
	LastName        string     `json:"last_name"`
	Gender          *string    `json:"gender"`
	ThaiID          *string    `json:"thai_id"`
	PassportNo      *string    `json:"passport_no"`
	Department      *string    `json:"department"`
	Position        *string    `json:"position"`
	Salary          *float64   `json:"salary"`
	EmploymentDate  *time.Time `json:"employment_date"`
	ResignationDate *time.Time `json:"resignation_date"`
	UserID          string     `json:"user_id"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// EmployeeBrief is the Employee(id, employee_id, first_name, last_name, department) embed on service charges.
type EmployeeBrief struct {
	ID         string  `json:"id"`
	EmployeeID string  `json:"employee_id"`
	FirstName  string  `json:"first_name"`
	LastName   string  `json:"last_name"`
	Department *string `json:"department"`
}

// UserWithEmployee is a GET /api/admin/users row. It never includes the password.
type UserWithEmployee struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
	Employee  *Employee `json:"Employee"`
}

type DocumentRequest struct {
	ID                  string          `json:"id"`
	RequestID           string          `json:"request_id"`
	DocType             string          `json:"doc_type"`
	DocLang             string          `json:"doc_lang"`
	Reason              string          `json:"reason"`
	Status              string          `json:"status"`
	FileURL             *string         `json:"file_url"`
	ExpiresAt           *time.Time      `json:"expires_at"`
	TemplateFields      json.RawMessage `json:"template_fields"` // nil marshals as null
	EmployeeID          string          `json:"employee_id"`
	ServiceChargeID     *string         `json:"service_charge_id"`
	OnDutyDate          *string         `json:"on_duty_date"`
	DepartureDate       *time.Time      `json:"departure_date"`
	LastTravelDate      *time.Time      `json:"last_travel_date"`
	ArrivalDate         *time.Time      `json:"arrival_date"`
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
	CountryPreferTravel *string         `json:"country_prefer_travel"`
}

type RequestWithEmployee struct {
	DocumentRequest
	Employee *Employee `json:"Employee"`
}

type ServiceCharge struct {
	ID         string    `json:"id"`
	EmployeeID string    `json:"employee_id"`
	Month      int       `json:"month"`
	Year       int       `json:"year"`
	Amount     float64   `json:"amount"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type ServiceChargeWithEmployee struct {
	ServiceCharge
	Employee *EmployeeBrief `json:"Employee"`
}

// Request status values ("RequestStatus" enum).
const (
	StatusPending          = "PENDING"
	StatusWaitingForPickup = "WAITING_FOR_PICKUP"
	StatusDone             = "DONE"
)
```

`backend-go/internal/store/users.go`:
```go
package store

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const userCols = `id, email, password, role::text, must_change_password, failed_login_attempts, lockout_until, created_at, updated_at`

func scanUser(row pgx.Row) (*User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.Password, &u.Role, &u.MustChangePassword,
		&u.FailedLoginAttempts, &u.LockoutUntil, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &u, nil
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	return scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+` FROM "User" WHERE email = $1`, email))
}

func (s *Store) GetUserByID(ctx context.Context, id string) (*User, error) {
	return scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+` FROM "User" WHERE id = $1`, id))
}

func (s *Store) EmailExists(ctx context.Context, email string) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM "User" WHERE email = $1)`, email).Scan(&ok)
	return ok, err
}

type NewUser struct {
	Email, PasswordHash, Role string
}

// CreateUser inserts a user (must_change_password defaults to true) and returns its id.
func (s *Store) CreateUser(ctx context.Context, u NewUser) (string, error) {
	id := uuid.NewString()
	_, err := s.db.Exec(ctx, `INSERT INTO "User" (id, email, password, role, updated_at)
		VALUES ($1, $2, $3, $4::"Role", `+nowUTC+`)`, id, u.Email, u.PasswordHash, u.Role)
	return id, err
}

// SetPasswordHash replaces only the hash (legacy → bcrypt upgrade).
func (s *Store) SetPasswordHash(ctx context.Context, id, hash string) error {
	return affected(s.db.Exec(ctx, `UPDATE "User" SET password = $2, updated_at = `+nowUTC+` WHERE id = $1`, id, hash))
}

func (s *Store) ChangePassword(ctx context.Context, id, hash string) error {
	return affected(s.db.Exec(ctx, `UPDATE "User" SET password = $2, must_change_password = false,
		updated_at = `+nowUTC+` WHERE id = $1`, id, hash))
}

func (s *Store) ResetPassword(ctx context.Context, id, hash string) error {
	return affected(s.db.Exec(ctx, `UPDATE "User" SET password = $2, failed_login_attempts = 0,
		lockout_until = NULL, must_change_password = true, updated_at = `+nowUTC+` WHERE id = $1`, id, hash))
}

// UpdateUser sets email and/or role when non-nil.
func (s *Store) UpdateUser(ctx context.Context, id string, email, role *string) (*User, error) {
	return scanUser(s.db.QueryRow(ctx, `UPDATE "User" SET email = COALESCE($2, email),
		role = COALESCE($3::"Role", role), updated_at = `+nowUTC+` WHERE id = $1 RETURNING `+userCols,
		id, email, role))
}

func (s *Store) DeleteUser(ctx context.Context, id string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM "User" WHERE id = $1`, id)
	return err
}

// ListUsersWithEmployee returns users newest first; role "" means all roles.
func (s *Store) ListUsersWithEmployee(ctx context.Context, role string) ([]UserWithEmployee, error) {
	q := `SELECT id, email, role::text, created_at FROM "User"`
	var args []any
	if role != "" {
		q += ` WHERE role::text = $1`
		args = append(args, role)
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY created_at DESC`, args...)
	if err != nil {
		return nil, err
	}
	out := []UserWithEmployee{}
	ids := []string{}
	for rows.Next() {
		var u UserWithEmployee
		if err := rows.Scan(&u.ID, &u.Email, &u.Role, &u.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, u)
		ids = append(ids, u.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	emps, err := s.employeesBy(ctx, "user_id", ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Employee = emps[out[i].ID]
	}
	return out, nil
}
```

`backend-go/internal/store/employees.go`:
```go
package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const employeeCols = `id, employee_id, prefix::text, first_name, last_name, gender::text, thai_id, passport_no,
	department, position, salary::float8, employment_date, resignation_date, user_id, created_at, updated_at`

func scanEmployee(row pgx.Row) (*Employee, error) {
	var e Employee
	err := row.Scan(&e.ID, &e.EmployeeID, &e.Prefix, &e.FirstName, &e.LastName, &e.Gender, &e.ThaiID,
		&e.PassportNo, &e.Department, &e.Position, &e.Salary, &e.EmploymentDate, &e.ResignationDate,
		&e.UserID, &e.CreatedAt, &e.UpdatedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &e, nil
}

func (s *Store) GetEmployeeByID(ctx context.Context, id string) (*Employee, error) {
	return scanEmployee(s.db.QueryRow(ctx, `SELECT `+employeeCols+` FROM "Employee" WHERE id = $1`, id))
}

func (s *Store) GetEmployeeByUserID(ctx context.Context, userID string) (*Employee, error) {
	return scanEmployee(s.db.QueryRow(ctx, `SELECT `+employeeCols+` FROM "Employee" WHERE user_id = $1`, userID))
}

// EmployeesByIDs returns employees keyed by id.
func (s *Store) EmployeesByIDs(ctx context.Context, ids []string) (map[string]*Employee, error) {
	return s.employeesBy(ctx, "id", ids)
}

// employeesBy loads employees where col ("id" or "user_id") is in keys, keyed by that column.
func (s *Store) employeesBy(ctx context.Context, col string, keys []string) (map[string]*Employee, error) {
	out := map[string]*Employee{}
	if len(keys) == 0 {
		return out, nil
	}
	if col != "id" && col != "user_id" {
		return nil, fmt.Errorf("store: employeesBy invalid column %q", col)
	}
	// string_to_array avoids array parameters, which the simple protocol handles poorly. IDs are UUIDs (no commas).
	rows, err := s.db.Query(ctx, `SELECT `+employeeCols+` FROM "Employee" WHERE `+col+
		` = ANY(string_to_array($1, ','))`, strings.Join(keys, ","))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanEmployee(rows)
		if err != nil {
			return nil, err
		}
		if col == "id" {
			out[e.ID] = e
		} else {
			out[e.UserID] = e
		}
	}
	return out, rows.Err()
}

type NewEmployee struct {
	EmployeeID                                  string
	Prefix                                      *string
	FirstName, LastName                         string
	Gender, ThaiID, PassportNo, Department, Position *string
	Salary                                      *float64
	EmploymentDate, ResignationDate             *time.Time
	UserID                                      string
}

func (s *Store) CreateEmployee(ctx context.Context, e NewEmployee) (string, error) {
	id := uuid.NewString()
	_, err := s.db.Exec(ctx, `INSERT INTO "Employee" (id, employee_id, prefix, first_name, last_name, gender,
		thai_id, passport_no, department, position, salary, employment_date, resignation_date, user_id, updated_at)
		VALUES ($1, $2, $3::"Prefix", $4, $5, $6::"Gender", $7, $8, $9, $10, $11::numeric,
		$12::timestamp(3), $13::timestamp(3), $14, `+nowUTC+`)`,
		id, e.EmployeeID, e.Prefix, e.FirstName, e.LastName, e.Gender, e.ThaiID, e.PassportNo,
		e.Department, e.Position, e.Salary, e.EmploymentDate, e.ResignationDate, e.UserID)
	return id, err
}

// employeeUpdateCasts whitelists columns for UpdateEmployeeByUserID, with their SQL casts.
var employeeUpdateCasts = map[string]string{
	"prefix": `::"Prefix"`, "first_name": "", "last_name": "", "gender": `::"Gender"`,
	"employee_id": "", "thai_id": "", "passport_no": "", "department": "", "position": "",
	"salary": "::numeric", "employment_date": "::timestamp(3)", "resignation_date": "::timestamp(3)",
}

// UpdateEmployeeByUserID sets the given columns. A nil value (or typed nil pointer) writes NULL.
// No matching row is not an error (the user may have no employee profile).
func (s *Store) UpdateEmployeeByUserID(ctx context.Context, userID string, set map[string]any) error {
	if len(set) == 0 {
		return nil
	}
	cols := make([]string, 0, len(set))
	for c := range set {
		if _, ok := employeeUpdateCasts[c]; !ok {
			return fmt.Errorf("store: column %q is not updatable", c)
		}
		cols = append(cols, c)
	}
	sort.Strings(cols)
	args := []any{userID}
	parts := make([]string, 0, len(cols)+1)
	for _, c := range cols {
		args = append(args, set[c])
		parts = append(parts, fmt.Sprintf("%s = $%d%s", c, len(args), employeeUpdateCasts[c]))
	}
	parts = append(parts, "updated_at = "+nowUTC)
	_, err := s.db.Exec(ctx, `UPDATE "Employee" SET `+strings.Join(parts, ", ")+` WHERE user_id = $1`, args...)
	return err
}

func (s *Store) DeleteEmployeeByUserID(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM "Employee" WHERE user_id = $1`, userID)
	return err
}

// ListActiveEmployeeIDs returns employees with no resignation date or one in the future.
func (s *Store) ListActiveEmployeeIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, `SELECT id FROM "Employee"
		WHERE resignation_date IS NULL OR resignation_date > `+nowUTC+` ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
```

- [ ] **Step 5: Write the test harness**

`backend-go/internal/testdb/testdb.go`:
```go
// Package testdb gives integration tests a migrated, empty database.
// Requires TEST_DATABASE_URL. Run with `go test -p 1 ./...` because packages share the database.
package testdb

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"certiflow/backend/internal/store"
)

var (
	once     sync.Once
	setupErr error
)

func New(t testing.TB) *store.Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; start backend-go/docker-compose.test.yml")
	}
	ctx := context.Background()
	once.Do(func() { setupErr = resetSchema(ctx, url) })
	if setupErr != nil {
		t.Fatalf("test schema: %v", setupErr)
	}
	st, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if _, err := st.Pool().Exec(ctx, `TRUNCATE "SystemAuditLog", "DocumentRequest", "ServiceCharge", "Employee", "User" CASCADE;
		SELECT setval('"DocumentRequest_request_no_seq"', 1, false);`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return st
}

// resetSchema rebuilds public from the Prisma migrations, once per test binary.
func resetSchema(ctx context.Context, url string) error {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return err
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		return err
	}
	files, err := migrationFiles()
	if err != nil {
		return err
	}
	for _, f := range files {
		sql, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if _, err := conn.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
	}
	return nil
}

func migrationFiles() ([]string, error) {
	root, err := moduleRoot()
	if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(root, "..", "backend", "prisma", "migrations", "*", "migration.sql"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no migrations found under %s", root)
	}
	sort.Strings(files) // folder names start with a timestamp
	return files, nil
}

func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found")
		}
		dir = parent
	}
}
```

`backend-go/internal/testdb/fixtures.go`:
```go
package testdb

import (
	"context"
	"testing"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/store"
)

func Ptr[T any](v T) *T { return &v }

// CreateUser inserts a user with a bcrypt hash of password and returns its id.
func CreateUser(t testing.TB, st *store.Store, email, role, password string) string {
	t.Helper()
	h, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateUser(context.Background(), store.NewUser{Email: email, PasswordHash: h, Role: role})
	if err != nil {
		t.Fatalf("create user %s: %v", email, err)
	}
	return id
}

// CreateEmployee inserts an employee for userID, filling required fields when empty.
func CreateEmployee(t testing.TB, st *store.Store, userID string, e store.NewEmployee) string {
	t.Helper()
	e.UserID = userID
	if e.EmployeeID == "" {
		e.EmployeeID = "EMP-" + userID[:8]
	}
	if e.FirstName == "" {
		e.FirstName = "Test"
	}
	if e.LastName == "" {
		e.LastName = "User"
	}
	id, err := st.CreateEmployee(context.Background(), e)
	if err != nil {
		t.Fatalf("create employee: %v", err)
	}
	return id
}
```

- [ ] **Step 6: Write store tests**

`backend-go/internal/store/store_test.go` (package `store_test`, so it can import testdb without an import cycle):
```go
package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"certiflow/backend/internal/store"
	"certiflow/backend/internal/testdb"
)

var ctx = context.Background()

func TestUsersCRUD(t *testing.T) {
	st := testdb.New(t)
	id := testdb.CreateUser(t, st, "a@test.com", "EMPLOYEE", "pw1234")

	u, err := st.GetUserByEmail(ctx, "a@test.com")
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != id || u.Role != "EMPLOYEE" || !u.MustChangePassword {
		t.Errorf("user = %+v", u)
	}
	if u.CreatedAt.Location() != time.UTC {
		t.Errorf("CreatedAt location = %v, want UTC", u.CreatedAt.Location())
	}
	if _, err := st.GetUserByEmail(ctx, "missing@test.com"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("missing user err = %v", err)
	}
	if ok, _ := st.EmailExists(ctx, "a@test.com"); !ok {
		t.Error("EmailExists = false")
	}

	if err := st.ChangePassword(ctx, id, "h2"); err != nil {
		t.Fatal(err)
	}
	u, _ = st.GetUserByID(ctx, id)
	if u.Password != "h2" || u.MustChangePassword {
		t.Errorf("after ChangePassword: %+v", u)
	}
	if err := st.ResetPassword(ctx, id, "h3"); err != nil {
		t.Fatal(err)
	}
	u, _ = st.GetUserByID(ctx, id)
	if u.Password != "h3" || !u.MustChangePassword {
		t.Errorf("after ResetPassword: %+v", u)
	}
	if err := st.SetPasswordHash(ctx, "nope", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SetPasswordHash missing = %v", err)
	}

	role := "GENERAL_ADMIN"
	u, err = st.UpdateUser(ctx, id, nil, &role)
	if err != nil || u.Role != "GENERAL_ADMIN" || u.Email != "a@test.com" {
		t.Fatalf("UpdateUser = %+v, %v", u, err)
	}

	if _, err := st.CreateUser(ctx, store.NewUser{Email: "a@test.com", PasswordHash: "x", Role: "EMPLOYEE"}); !store.IsUniqueViolation(err) {
		t.Errorf("duplicate email err = %v", err)
	}
}

func TestEmployeesAndUserList(t *testing.T) {
	st := testdb.New(t)
	uid := testdb.CreateUser(t, st, "e@test.com", "EMPLOYEE", "pw1234")
	adminID := testdb.CreateUser(t, st, "admin@test.com", "GENERAL_ADMIN", "pw1234")
	resigned := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	eid := testdb.CreateEmployee(t, st, uid, store.NewEmployee{
		Prefix: testdb.Ptr("Mr."), Gender: testdb.Ptr("Male"), Salary: testdb.Ptr(50000.5),
		EmploymentDate: testdb.Ptr(time.Date(2022, 7, 1, 0, 0, 0, 0, time.UTC)),
	})
	otherUID := testdb.CreateUser(t, st, "r@test.com", "EMPLOYEE", "pw1234")
	testdb.CreateEmployee(t, st, otherUID, store.NewEmployee{ResignationDate: &resigned})

	e, err := st.GetEmployeeByUserID(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != eid || *e.Prefix != "Mr." || *e.Gender != "Male" || *e.Salary != 50000.5 {
		t.Errorf("employee = %+v", e)
	}

	if err := st.UpdateEmployeeByUserID(ctx, uid, map[string]any{
		"first_name": "Somchai", "salary": (*float64)(nil), "prefix": testdb.Ptr("Ms."),
	}); err != nil {
		t.Fatal(err)
	}
	e, _ = st.GetEmployeeByID(ctx, eid)
	if e.FirstName != "Somchai" || e.Salary != nil || *e.Prefix != "Ms." {
		t.Errorf("after update = %+v", e)
	}
	if err := st.UpdateEmployeeByUserID(ctx, uid, map[string]any{"password": "x"}); err == nil {
		t.Error("non-whitelisted column accepted")
	}

	active, err := st.ListActiveEmployeeIDs(ctx)
	if err != nil || len(active) != 1 || active[0] != eid {
		t.Errorf("active = %v, %v", active, err)
	}

	users, err := st.ListUsersWithEmployee(ctx, "")
	if err != nil || len(users) != 3 {
		t.Fatalf("users = %v, %v", users, err)
	}
	for _, u := range users {
		if u.ID == adminID && u.Employee != nil {
			t.Error("admin should have nil Employee")
		}
		if u.ID == uid && (u.Employee == nil || u.Employee.ID != eid) {
			t.Error("employee user missing Employee")
		}
	}
	admins, _ := st.ListUsersWithEmployee(ctx, "GENERAL_ADMIN")
	if len(admins) != 1 {
		t.Errorf("role filter = %d rows", len(admins))
	}

	err = st.WithTx(ctx, func(tx *store.Store) error {
		if err := tx.DeleteEmployeeByUserID(ctx, uid); err != nil {
			return err
		}
		return tx.DeleteUser(ctx, uid)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetUserByID(ctx, uid); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleted user still present: %v", err)
	}
}
```

`backend-go/internal/store/db_url_test.go` (internal package, no database needed):
```go
package store

import "testing"

func TestCleanURL(t *testing.T) {
	cases := map[string]string{
		"postgresql://u:p@h:6543/postgres?pgbouncer=true&connection_limit=1&sslmode=require": "postgresql://u:p@h:6543/postgres?sslmode=require",
		"postgres://u:p@h:5432/db":         "postgres://u:p@h:5432/db",
		"host=h user=u dbname=db pgbouncer=true": "host=h user=u dbname=db pgbouncer=true",
	}
	for in, want := range cases {
		if got := cleanURL(in); got != want {
			t.Errorf("cleanURL(%q) = %q, want %q", in, got, want)
		}
	}
}
```

- [ ] **Step 7: Run store tests**

Run: `go test -p 1 ./internal/store/ ./internal/testdb/ -v`
Expected: PASS (`TestCleanURL`, `TestUsersCRUD`, `TestEmployeesAndUserList`). If migration replay fails, the error names the file. Fix it in the new migration only, never in an existing migration.

- [ ] **Step 8: Commit**

```powershell
go mod tidy
git add backend-go ..\backend\prisma\migrations\20261130000000_visa_dates_nullable ..\backend\prisma\migrations\20261130000100_request_id_sequence
git commit -m "feat(backend-go): add store foundation, test DB harness and schema migrations" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 5: Store for requests, service charges, audit + audit logger

**Files:**
- Create: `backend-go/internal/store/requests.go`, `backend-go/internal/store/service_charges.go`, `backend-go/internal/store/audit.go`, `backend-go/internal/store/requests_test.go`
- Create: `backend-go/internal/audit/audit.go`, `backend-go/internal/audit/audit_test.go`

**Interfaces:**
- Consumes: Task 4 store foundation and testdb
- Produces:
  - Requests: `ListRequestsByEmployee(ctx, employeeID) ([]DocumentRequest, error)`, `ListRequestsWithEmployee(ctx) ([]RequestWithEmployee, error)`, `GetRequest(ctx, id) (*DocumentRequest, error)`, `LatestRequestCreatedAt(ctx, employeeID, docType string, since time.Time) (*time.Time, error)` (nil when none), `CreateRequest(ctx, NewRequest) (*DocumentRequest, error)`, `TransitionRequestStatus(ctx, id, from, to string) (*DocumentRequest, error)` (ErrNotFound if id missing or status ≠ from), `SetRequestFile(ctx, id, fileURL string, expiresAt time.Time, serviceChargeID *string) error`, `DeleteRequest(ctx, id) error`
  - `store.NewRequest{DocType, DocLang, Reason, EmployeeID string; TemplateFields map[string]string; CountryPreferTravel *string; DepartureDate, LastTravelDate, ArrivalDate *time.Time; OnDutyDate *string}`
  - Service charges: `ListServiceChargesWithEmployee(ctx)`, `GetServiceChargeWithEmployee(ctx, id) (*ServiceChargeWithEmployee, error)`, `ServiceChargeExists(ctx, employeeID string, month, year int) (bool, error)`, `CreateServiceCharge(ctx, employeeID string, month, year int, amount float64) (string, error)`, `UpdateServiceChargeAmount(ctx, id string, amount float64) error`, `DeleteServiceCharge(ctx, id) error`, `ReplaceServiceChargesForPeriod(ctx, month, year int, employeeIDs []string, amount float64) error`, `LatestServiceCharge(ctx, employeeID) (*ServiceCharge, error)` (ErrNotFound when none)
  - `InsertAuditLog(ctx, actorID, actorRole, action string, targetID *string, details []byte) error`
  - `audit.New(st *store.Store, log *slog.Logger) *audit.Logger`, `(*Logger).Log(ctx, actorID, actorRole, action, targetID string, details any)` (targetID "" → NULL; never returns an error)

- [ ] **Step 1: Write failing tests**

`backend-go/internal/store/requests_test.go`:
```go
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
```

`backend-go/internal/audit/audit_test.go`:
```go
package audit_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"certiflow/backend/internal/audit"
	"certiflow/backend/internal/testdb"
)

func TestLog(t *testing.T) {
	st := testdb.New(t)
	l := audit.New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()
	l.Log(ctx, "u1", "SUPER_ADMIN", "USER_CREATED", "t1", map[string]string{"role": "EMPLOYEE"})
	l.Log(ctx, "u1", "SUPER_ADMIN", "BULK_IMPORT", "", nil)

	var withTarget, withoutTarget int
	st.Pool().QueryRow(ctx, `SELECT count(*) FROM "SystemAuditLog" WHERE target_id = 't1' AND details->>'role' = 'EMPLOYEE'`).Scan(&withTarget)
	st.Pool().QueryRow(ctx, `SELECT count(*) FROM "SystemAuditLog" WHERE target_id IS NULL AND details IS NULL`).Scan(&withoutTarget)
	if withTarget != 1 || withoutTarget != 1 {
		t.Errorf("rows: target=%d none=%d", withTarget, withoutTarget)
	}
}
```

- [ ] **Step 2: Run to verify failure**

Run: `go test -p 1 ./internal/store/ ./internal/audit/`
Expected: FAIL, `st.CreateRequest undefined`, `undefined: audit.New`

- [ ] **Step 3: Implement requests**

`backend-go/internal/store/requests.go`:
```go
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
	DocType, DocLang, Reason, EmployeeID      string
	TemplateFields                            map[string]string
	CountryPreferTravel                       *string
	DepartureDate, LastTravelDate, ArrivalDate *time.Time
	OnDutyDate                                *string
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
	return scanRequest(s.db.QueryRow(ctx, `INSERT INTO "DocumentRequest" (id, request_id, doc_type, doc_lang, reason,
		employee_id, template_fields, country_prefer_travel, departure_date, last_travel_date, arrival_date,
		on_duty_date, updated_at)
		VALUES ($1, `+nextRequestID+`, $2, $3, $4, $5, $6::jsonb, $7, $8::timestamp(3), $9::timestamp(3),
		$10::timestamp(3), $11, `+nowUTC+`) RETURNING `+requestCols,
		uuid.NewString(), n.DocType, n.DocLang, n.Reason, n.EmployeeID, tf, n.CountryPreferTravel,
		n.DepartureDate, n.LastTravelDate, n.ArrivalDate, n.OnDutyDate))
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
```

- [ ] **Step 4: Implement service charges and audit insert**

`backend-go/internal/store/service_charges.go`:
```go
package store

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const scWithEmployeeSelect = `SELECT sc.id, sc.employee_id, sc.month, sc.year, sc.amount::float8, sc.created_at, sc.updated_at,
	e.id, e.employee_id, e.first_name, e.last_name, e.department
	FROM "ServiceCharge" sc JOIN "Employee" e ON e.id = sc.employee_id`

func scanServiceChargeWithEmployee(row pgx.Row) (*ServiceChargeWithEmployee, error) {
	var r ServiceChargeWithEmployee
	var e EmployeeBrief
	err := row.Scan(&r.ID, &r.EmployeeID, &r.Month, &r.Year, &r.Amount, &r.CreatedAt, &r.UpdatedAt,
		&e.ID, &e.EmployeeID, &e.FirstName, &e.LastName, &e.Department)
	if err != nil {
		return nil, notFound(err)
	}
	r.Employee = &e
	return &r, nil
}

func (s *Store) ListServiceChargesWithEmployee(ctx context.Context) ([]ServiceChargeWithEmployee, error) {
	rows, err := s.db.Query(ctx, scWithEmployeeSelect+` ORDER BY sc.year DESC, sc.month DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ServiceChargeWithEmployee{}
	for rows.Next() {
		r, err := scanServiceChargeWithEmployee(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) GetServiceChargeWithEmployee(ctx context.Context, id string) (*ServiceChargeWithEmployee, error) {
	return scanServiceChargeWithEmployee(s.db.QueryRow(ctx, scWithEmployeeSelect+` WHERE sc.id = $1`, id))
}

func (s *Store) ServiceChargeExists(ctx context.Context, employeeID string, month, year int) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM "ServiceCharge"
		WHERE employee_id = $1 AND month = $2 AND year = $3)`, employeeID, month, year).Scan(&ok)
	return ok, err
}

func (s *Store) CreateServiceCharge(ctx context.Context, employeeID string, month, year int, amount float64) (string, error) {
	id := uuid.NewString()
	_, err := s.db.Exec(ctx, `INSERT INTO "ServiceCharge" (id, employee_id, month, year, amount, updated_at)
		VALUES ($1, $2, $3, $4, $5::numeric, `+nowUTC+`)`, id, employeeID, month, year, amount)
	return id, err
}

func (s *Store) UpdateServiceChargeAmount(ctx context.Context, id string, amount float64) error {
	return affected(s.db.Exec(ctx, `UPDATE "ServiceCharge" SET amount = $2::numeric, updated_at = `+nowUTC+`
		WHERE id = $1`, id, amount))
}

func (s *Store) DeleteServiceCharge(ctx context.Context, id string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM "ServiceCharge" WHERE id = $1`, id)
	return err
}

// ReplaceServiceChargesForPeriod deletes month/year rows and inserts one per employee, in one transaction.
// Call it on the root store.
func (s *Store) ReplaceServiceChargesForPeriod(ctx context.Context, month, year int, employeeIDs []string, amount float64) error {
	return s.WithTx(ctx, func(tx *Store) error {
		if _, err := tx.db.Exec(ctx, `DELETE FROM "ServiceCharge" WHERE month = $1 AND year = $2`, month, year); err != nil {
			return err
		}
		for _, eid := range employeeIDs {
			if _, err := tx.CreateServiceCharge(ctx, eid, month, year, amount); err != nil {
				return err
			}
		}
		return nil
	})
}

// LatestServiceCharge returns the newest by year, then month. It returns ErrNotFound when the employee has none.
func (s *Store) LatestServiceCharge(ctx context.Context, employeeID string) (*ServiceCharge, error) {
	var r ServiceCharge
	err := s.db.QueryRow(ctx, `SELECT id, employee_id, month, year, amount::float8, created_at, updated_at
		FROM "ServiceCharge" WHERE employee_id = $1 ORDER BY year DESC, month DESC LIMIT 1`, employeeID).
		Scan(&r.ID, &r.EmployeeID, &r.Month, &r.Year, &r.Amount, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &r, nil
}
```

`backend-go/internal/store/audit.go`:
```go
package store

import (
	"context"

	"github.com/google/uuid"
)

// InsertAuditLog writes a "SystemAuditLog" row. id has no DB default (Prisma generated it client-side).
func (s *Store) InsertAuditLog(ctx context.Context, actorID, actorRole, action string, targetID *string, details []byte) error {
	var d *string
	if details != nil {
		str := string(details)
		d = &str
	}
	_, err := s.db.Exec(ctx, `INSERT INTO "SystemAuditLog" (id, actor_id, actor_role, action, target_id, details)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb)`, uuid.NewString(), actorID, actorRole, action, targetID, d)
	return err
}
```

- [ ] **Step 5: Implement audit logger**

`backend-go/internal/audit/audit.go`:
```go
// Package audit records admin actions. Failures are logged, never returned (same as the TS SystemLogger).
package audit

import (
	"context"
	"encoding/json"
	"log/slog"

	"certiflow/backend/internal/store"
)

type Logger struct {
	st  *store.Store
	log *slog.Logger
}

func New(st *store.Store, log *slog.Logger) *Logger { return &Logger{st: st, log: log} }

// Log writes an audit row. targetID "" is stored as NULL; nil details is stored as NULL.
func (l *Logger) Log(ctx context.Context, actorID, actorRole, action, targetID string, details any) {
	ctx = context.WithoutCancel(ctx)
	var tid *string
	if targetID != "" {
		tid = &targetID
	}
	var b []byte
	if details != nil {
		var err error
		if b, err = json.Marshal(details); err != nil {
			l.log.Error("audit details marshal failed", "action", action, "err", err)
			b = nil
		}
	}
	if err := l.st.InsertAuditLog(ctx, actorID, actorRole, action, tid, b); err != nil {
		l.log.Error("audit write failed", "action", action, "actor", actorID, "err", err)
		return
	}
	l.log.Info("audit", "actor", actorID, "role", actorRole, "action", action)
}
```

- [ ] **Step 6: Run tests**

Run: `go test -p 1 ./internal/store/ ./internal/audit/ -v`
Expected: PASS for all tests, including `TestRequestSequenceAbove999`

- [ ] **Step 7: Commit**

```powershell
git add backend-go
git commit -m "feat(backend-go): add request, service charge and audit queries" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 6: Document text builders (pure)

**Files:**
- Create: `backend-go/internal/docgen/data.go`, `backend-go/internal/docgen/paragraphs.go`, `backend-go/internal/docgen/paragraphs_test.go`

**Interfaces:**
- Consumes: `format.LongDate`, `format.ParseDate`, `format.Money`
- Produces:
  - `docgen.Para{Text string; Size float64; Center, Blank bool}` (Size 0 means body size 11)
  - `docgen.EmployeeInfo{Prefix, FirstName, LastName, Position, Department string; Salary float64; EmploymentDate, ResignationDate *time.Time}`
  - `docgen.ServiceChargeInfo{Month, Year int; Amount float64}`
  - `docgen.VisaInfo{CreatedAt time.Time; Country, OnDutyDate string; DepartureDate, LastTravelDate, ArrivalDate *time.Time}`
  - `docgen.NewSalaryData(e EmployeeInfo, sc *ServiceChargeInfo, tf map[string]string, now time.Time) SalaryData`, `docgen.NewEmpCertData(e EmployeeInfo, tf map[string]string, now time.Time) EmpCertData`, `docgen.NewVisaData(e EmployeeInfo, sc *ServiceChargeInfo, v VisaInfo) VisaData`
  - `docgen.SalaryCert(SalaryData) []Para`, `docgen.EmpCert(EmpCertData) []Para`, `docgen.VisaLetter(VisaData) []Para`
  - Constants `docgen.DocSalaryCert = "salary_cert"`, `DocEmpCert = "emp_cert"`, `DocVisaLetter = "visa_letter"`; `docgen.Supported(docType string) bool`; `docgen.NeedsServiceCharge(docType string) bool`

- [ ] **Step 1: Write the failing golden tests**

Expected strings come verbatim from `backend/src/services/document.ts`.

`backend-go/internal/docgen/paragraphs_test.go`:
```go
package docgen

import (
	"strings"
	"testing"
	"time"
)

func d(y, m, day int) *time.Time {
	t := time.Date(y, time.Month(m), day, 0, 0, 0, 0, time.UTC)
	return &t
}

var emp = EmployeeInfo{
	Prefix: "Mr.", FirstName: "Somchai", LastName: "Jaidee", Position: "Developer", Department: "Engineering",
	Salary: 50000, EmploymentDate: d(2022, 7, 1), ResignationDate: d(2026, 10, 31),
}
var sc = &ServiceChargeInfo{Month: 10, Year: 2026, Amount: 1500.5}
var now = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)

func texts(ps []Para) []string {
	var out []string
	for _, p := range ps {
		if !p.Blank {
			out = append(out, p.Text)
		}
	}
	return out
}

func assertTexts(t *testing.T, got []Para, want []string) {
	t.Helper()
	g := texts(got)
	if len(g) != len(want) {
		t.Fatalf("got %d text paragraphs, want %d:\n%q", len(g), len(want), g)
	}
	for i := range want {
		if g[i] != want[i] {
			t.Errorf("para %d:\n got: %q\nwant: %q", i, g[i], want[i])
		}
	}
}

var wantSignature = []string{
	"Sincerely yours,", "Preechayaporn Poungponprom", "Assistant Director of Human Resources",
	"Bangkok Marriott Marquis Queen's Park",
}

func TestSalaryCertWithServiceCharge(t *testing.T) {
	ps := SalaryCert(NewSalaryData(emp, sc, nil, now))
	if len(ps) != 19 {
		t.Errorf("len = %d, want 19", len(ps))
	}
	if ps[0].Size != 15 || !ps[0].Center {
		t.Errorf("title = %+v", ps[0])
	}
	assertTexts(t, ps, append([]string{
		"SALARY CERTIFICATE",
		"November 30, 2026",
		"To Whom It May Concern",
		"This is to certify that Mr. Somchai Jaidee has been employed by TCC Hotel Asset Management Company Limited as the company managing Bangkok Marriott Marquis Queen's Park since July 01, 2022 to present in the position of Developer in the Engineering Department.",
		"His current monthly remuneration consists of a base salary of THB 50,000.00 and a service charge of THB 1,500.50 (as of October 2026), totalling THB 51,500.50 per month.",
		"During his stay, any assistance extended to him would be greatly appreciated. Should you require any further information, please feel free to contact me.",
	}, wantSignature...))
}

func TestSalaryCertOverridesAndNoServiceCharge(t *testing.T) {
	tf := map[string]string{"prefix": "Ms.", "employment_date": "2023-01-15"}
	ps := SalaryCert(NewSalaryData(emp, nil, tf, now))
	if len(ps) != 19 {
		t.Errorf("len = %d, want 19", len(ps))
	}
	g := texts(ps)
	if want := "This is to certify that Ms. Somchai Jaidee has been employed by TCC Hotel Asset Management Company Limited as the company managing Bangkok Marriott Marquis Queen's Park since January 15, 2023 to present in the position of Developer in the Engineering Department."; g[3] != want {
		t.Errorf("cert para = %q", g[3])
	}
	if want := "Her current monthly base salary is THB 50,000.00."; g[4] != want {
		t.Errorf("income = %q", g[4])
	}
}

func TestSalaryCertNoSalary(t *testing.T) {
	e := emp
	e.Salary = 0
	ps := SalaryCert(NewSalaryData(e, sc, nil, now))
	if len(ps) != 17 {
		t.Errorf("len = %d, want 17 (no income paragraph)", len(ps))
	}
}

func TestEmpCert(t *testing.T) {
	ps := EmpCert(NewEmpCertData(emp, nil, now))
	assertTexts(t, ps, append([]string{
		"EMPLOYMENT CERTIFICATE",
		"November 30, 2026",
		"To Whom It May Concern",
		"This is to certify that Mr. Somchai Jaidee has been employed by Bangkok Marriott Marquis Queen's Park since July 01, 2022 to October 31, 2026 in the position of Developer in the Engineering Department.",
		"Mr. Jaidee resigned on his own accord and we wish every success in his future endeavor. We wish to express our appreciation for his contribution during the employment with us and our best wishes are accompanying him for the future career.",
	}, wantSignature...))

	tf := map[string]string{"last_working_date": "2026-11-15"}
	g := texts(EmpCert(NewEmpCertData(emp, tf, now)))
	if want := "to November 15, 2026 in"; !strings.Contains(g[3], want) {
		t.Errorf("override not applied: %q", g[3])
	}
}

func TestVisaLetter(t *testing.T) {
	e := emp
	e.Prefix = "Mrs_" // underscores in stored prefix become dots
	v := VisaInfo{CreatedAt: time.Date(2026, 11, 29, 3, 0, 0, 0, time.UTC), Country: "Japan",
		DepartureDate: d(2026, 12, 10), LastTravelDate: d(2026, 12, 18), ArrivalDate: d(2026, 12, 19), OnDutyDate: "2026-12-20"}
	ps := VisaLetter(NewVisaData(e, sc, v))
	assertTexts(t, ps, append([]string{
		"VISA APPLICATION LETTER",
		"November 29, 2026",
		"To Whom It May Concern",
		"This is to certify that Mrs. Somchai Jaidee has been employed by TCC Hotel Asset Management Company Limited as the company managing Bangkok Marriott Marquis Queen's Park since July 1, 2022 to present in the position of Developer in the Engineering Department. Her current salary is THB 50,000.00 and service charge as of October 2026 is THB 1,500.50.",
		"Mrs. Somchai Jaidee has entitled to take the vacation for traveling to Japan on December 10, 2026 to December 18, 2026 and Mrs. will arrive to Thailand on December 19, 2026. After that, Mrs. will continue her duty on December 20, 2026.",
		"I hereby certify that the above mentioned are true and correct. Should you require any further information, please feel free to contact me.",
	}, wantSignature...))
}

func TestSupported(t *testing.T) {
	for _, dt := range []string{DocSalaryCert, DocEmpCert, DocVisaLetter} {
		if !Supported(dt) {
			t.Errorf("%s unsupported", dt)
		}
	}
	if Supported("payslip_copy") {
		t.Error("payslip_copy supported")
	}
	if !NeedsServiceCharge(DocSalaryCert) || !NeedsServiceCharge(DocVisaLetter) || NeedsServiceCharge(DocEmpCert) {
		t.Error("NeedsServiceCharge wrong")
	}
}

```

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/docgen/`
Expected: FAIL, `undefined: EmployeeInfo`

- [ ] **Step 3: Implement data builders**

`backend-go/internal/docgen/data.go`:
```go
// Package docgen turns employee/request data into certificate text and PDF bytes.
// It is pure: no database or network access.
package docgen

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"certiflow/backend/internal/format"
)

const (
	DocSalaryCert = "salary_cert"
	DocEmpCert    = "emp_cert"
	DocVisaLetter = "visa_letter"
)

func Supported(docType string) bool {
	return slices.Contains([]string{DocSalaryCert, DocEmpCert, DocVisaLetter}, docType)
}

func NeedsServiceCharge(docType string) bool {
	return docType == DocSalaryCert || docType == DocVisaLetter
}

type EmployeeInfo struct {
	Prefix, FirstName, LastName, Position, Department string
	Salary                                            float64
	EmploymentDate, ResignationDate                   *time.Time
}

type ServiceChargeInfo struct {
	Month, Year int
	Amount      float64
}

type VisaInfo struct {
	CreatedAt                                  time.Time
	Country, OnDutyDate                        string
	DepartureDate, LastTravelDate, ArrivalDate *time.Time
}

type SalaryData struct {
	DateNow, Prefix, FirstName, LastName, EmploymentDate, Position, Department string
	Salary, SvcMonthly, SvcPeriod, TotalIncome                                 string
}

type EmpCertData struct {
	DateNow, Prefix, FirstName, LastName, EmploymentDate, LastWorkingDate, Position, Department string
}

type VisaData struct {
	DateNow, Prefix, FirstName, LastName, Position, Department string
	Salary, SvcMonthly, SvcPeriod                              string
	Country, DepartureDate, LastTravelDate, ArrivalDate        string
	OnDutyDate                                                 string
}

func NewSalaryData(e EmployeeInfo, sc *ServiceChargeInfo, tf map[string]string, now time.Time) SalaryData {
	svc := 0.0
	if sc != nil {
		svc = sc.Amount
	}
	return SalaryData{
		DateNow:        format.LongDate(&now),
		Prefix:         resolvePrefix(e, tf),
		FirstName:      e.FirstName,
		LastName:       e.LastName,
		EmploymentDate: dateOrOverride(tf, "employment_date", e.EmploymentDate),
		Position:       e.Position,
		Department:     e.Department,
		Salary:         moneyOrEmpty(e.Salary),
		SvcMonthly:     moneyOrEmpty(svc),
		SvcPeriod:      period(sc),
		TotalIncome:    format.Money(e.Salary + svc),
	}
}

func NewEmpCertData(e EmployeeInfo, tf map[string]string, now time.Time) EmpCertData {
	return EmpCertData{
		DateNow:         format.LongDate(&now),
		Prefix:          resolvePrefix(e, tf),
		FirstName:       e.FirstName,
		LastName:        e.LastName,
		EmploymentDate:  dateOrOverride(tf, "employment_date", e.EmploymentDate),
		LastWorkingDate: dateOrOverride(tf, "last_working_date", e.ResignationDate),
		Position:        e.Position,
		Department:      e.Department,
	}
}

// NewVisaData ignores template_fields, same as the TS buildVisaData.
func NewVisaData(e EmployeeInfo, sc *ServiceChargeInfo, v VisaInfo) VisaData {
	svc := 0.0
	if sc != nil {
		svc = sc.Amount
	}
	return VisaData{
		DateNow:        format.LongDate(&v.CreatedAt),
		Prefix:         strings.ReplaceAll(e.Prefix, "_", "."),
		FirstName:      e.FirstName,
		LastName:       e.LastName,
		Position:       e.Position,
		Department:     e.Department,
		Salary:         moneyOrEmpty(e.Salary),
		SvcMonthly:     moneyOrEmpty(svc),
		SvcPeriod:      period(sc),
		Country:        v.Country,
		DepartureDate:  format.LongDate(v.DepartureDate),
		LastTravelDate: format.LongDate(v.LastTravelDate),
		ArrivalDate:    format.LongDate(v.ArrivalDate),
		OnDutyDate:     format.LongDate(format.ParseDate(v.OnDutyDate)),
	}
}

func resolvePrefix(e EmployeeInfo, tf map[string]string) string {
	if p := tf["prefix"]; p != "" {
		return p
	}
	return strings.ReplaceAll(e.Prefix, "_", ".")
}

func dateOrOverride(tf map[string]string, key string, fallback *time.Time) string {
	if v := tf[key]; v != "" {
		return format.LongDate(format.ParseDate(v))
	}
	return format.LongDate(fallback)
}

func moneyOrEmpty(v float64) string {
	if v == 0 {
		return ""
	}
	return format.Money(v)
}

func period(sc *ServiceChargeInfo) string {
	if sc == nil {
		return ""
	}
	m := sc.Month
	if m < 1 || m > 12 {
		m = 1
	}
	return time.Month(m).String() + " " + strconv.Itoa(sc.Year)
}
```

- [ ] **Step 4: Implement paragraphs**

`backend-go/internal/docgen/paragraphs.go`:
```go
package docgen

import (
	"fmt"
	"strings"
)

// Para is one paragraph. Blank paragraphs are vertical gaps.
type Para struct {
	Text   string
	Size   float64 // 0 means the body size (11pt)
	Center bool
	Blank  bool
}

var blank = Para{Blank: true}

func text(s string) Para  { return Para{Text: s} }
func title(s string) Para { return Para{Text: s, Size: 15, Center: true} }

func signature() []Para {
	return []Para{
		text("Sincerely yours,"), blank, blank, blank,
		text("Preechayaporn Poungponprom"),
		text("Assistant Director of Human Resources"),
		text("Bangkok Marriott Marquis Queen's Park"),
	}
}

type pronounSet struct{ subj, obj, poss string }

func pronouns(prefix string) pronounSet {
	p := strings.ToLower(prefix)
	if strings.Contains(p, "mrs") || strings.Contains(p, "ms") {
		return pronounSet{"she", "her", "her"}
	}
	return pronounSet{"he", "him", "his"}
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func SalaryCert(d SalaryData) []Para {
	p := pronouns(d.Prefix)
	income := ""
	switch {
	case d.Salary != "" && d.SvcMonthly != "":
		income = fmt.Sprintf("%s current monthly remuneration consists of a base salary of THB %s and a service charge of THB %s (as of %s), totalling THB %s per month.",
			capitalize(p.poss), d.Salary, d.SvcMonthly, d.SvcPeriod, d.TotalIncome)
	case d.Salary != "":
		income = fmt.Sprintf("%s current monthly base salary is THB %s.", capitalize(p.poss), d.Salary)
	}
	out := []Para{
		title("SALARY CERTIFICATE"), blank,
		text(d.DateNow), blank,
		text("To Whom It May Concern"), blank,
		text(fmt.Sprintf("This is to certify that %s %s %s has been employed by TCC Hotel Asset Management Company Limited as the company managing Bangkok Marriott Marquis Queen's Park since %s to present in the position of %s in the %s Department.",
			d.Prefix, d.FirstName, d.LastName, d.EmploymentDate, d.Position, d.Department)),
		blank,
	}
	if income != "" {
		out = append(out, text(income), blank)
	}
	out = append(out,
		text(fmt.Sprintf("During %s stay, any assistance extended to %s would be greatly appreciated. Should you require any further information, please feel free to contact me.", p.poss, p.obj)),
		blank)
	return append(out, signature()...)
}

func EmpCert(d EmpCertData) []Para {
	p := pronouns(d.Prefix)
	out := []Para{
		title("EMPLOYMENT CERTIFICATE"), blank,
		text(d.DateNow), blank,
		text("To Whom It May Concern"), blank,
		text(fmt.Sprintf("This is to certify that %s %s %s has been employed by Bangkok Marriott Marquis Queen's Park since %s to %s in the position of %s in the %s Department.",
			d.Prefix, d.FirstName, d.LastName, d.EmploymentDate, d.LastWorkingDate, d.Position, d.Department)),
		blank,
		text(fmt.Sprintf("%s %s resigned on %s own accord and we wish every success in %s future endeavor. We wish to express our appreciation for %s contribution during the employment with us and our best wishes are accompanying %s for the future career.",
			d.Prefix, d.LastName, p.poss, p.poss, p.poss, p.obj)),
		blank,
	}
	return append(out, signature()...)
}

func VisaLetter(d VisaData) []Para {
	p := pronouns(d.Prefix)
	out := []Para{
		title("VISA APPLICATION LETTER"), blank,
		text(d.DateNow), blank,
		text("To Whom It May Concern"), blank,
		text(fmt.Sprintf("This is to certify that %s %s %s has been employed by TCC Hotel Asset Management Company Limited as the company managing Bangkok Marriott Marquis Queen's Park since July 1, 2022 to present in the position of %s in the %s Department. %s current salary is THB %s and service charge as of %s is THB %s.",
			d.Prefix, d.FirstName, d.LastName, d.Position, d.Department, capitalize(p.poss), d.Salary, d.SvcPeriod, d.SvcMonthly)),
		blank,
		text(fmt.Sprintf("%s %s %s has entitled to take the vacation for traveling to %s on %s to %s and %s will arrive to Thailand on %s. After that, %s will continue %s duty on %s.",
			d.Prefix, d.FirstName, d.LastName, d.Country, d.DepartureDate, d.LastTravelDate, d.Prefix, d.ArrivalDate, d.Prefix, p.poss, d.OnDutyDate)),
		blank,
		text("I hereby certify that the above mentioned are true and correct. Should you require any further information, please feel free to contact me."),
		blank,
	}
	return append(out, signature()...)
}
```

- [ ] **Step 5: Run tests**

Run: `go test ./internal/docgen/ -v`
Expected: PASS for all 6 tests

- [ ] **Step 6: Commit**

```powershell
git add backend-go/internal/docgen
git commit -m "feat(backend-go): port certificate text builders" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 7: PDF rendering

**Files:**
- Create: `backend-go/internal/docgen/fonts/Sarabun-Regular.ttf` (copy)
- Create: `backend-go/internal/docgen/render.go`, `backend-go/internal/docgen/render_test.go`

**Interfaces:**
- Consumes: `docgen.Para`
- Produces: `docgen.Render(paras []Para) ([]byte, error)`, `docgen.Wrap(text string, maxWidth float64, width func(string) float64) []string`

- [ ] **Step 1: Copy the font**

```powershell
New-Item -ItemType Directory -Force internal\docgen\fonts | Out-Null
Copy-Item ..\backend\src\templates\Sarabun-Regular.ttf internal\docgen\fonts\
```

- [ ] **Step 2: Write the failing test**

`backend-go/internal/docgen/render_test.go`:
```go
package docgen

import (
	"bytes"
	"reflect"
	"testing"
)

func charWidth(s string) float64 { return float64(len(s)) }

func TestWrap(t *testing.T) {
	cases := []struct {
		text string
		max  float64
		want []string
	}{
		{"aaa bbb ccc", 7, []string{"aaa bbb", "ccc"}},
		{"abcdefghij k", 5, []string{"abcdefghij", "k"}}, // long word stays on its own line
		{"one", 100, []string{"one"}},
		{"a  b", 10, []string{"a  b"}}, // split on single spaces, like the TS split(" ")
	}
	for _, c := range cases {
		if got := Wrap(c.text, c.max, charWidth); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Wrap(%q, %v) = %q, want %q", c.text, c.max, got, c.want)
		}
	}
}

func TestRenderProducesPDF(t *testing.T) {
	pdf, err := Render(SalaryCert(NewSalaryData(emp, sc, nil, now)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("not a PDF: %q", pdf[:min(len(pdf), 16)])
	}
	if !bytes.Contains(pdf, []byte("/Count 1")) {
		t.Error("want exactly one page")
	}
}

func TestRenderThaiText(t *testing.T) {
	if _, err := Render([]Para{{Text: "สมชาย ใจดี"}, blank, {Text: "Title", Size: 15, Center: true}}); err != nil {
		t.Fatal(err)
	}
}
```

- [ ] **Step 3: Run to verify failure**

Run: `go test ./internal/docgen/ -run "Wrap|Render"`
Expected: FAIL, `undefined: Wrap`

- [ ] **Step 4: Implement render**

`backend-go/internal/docgen/render.go`:
```go
package docgen

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"
)

// Layout constants from the TS buildPDF.
const (
	pageW       = 595.28
	pageH       = 841.89
	margin      = 72.0
	bodySize    = 11.0
	lineSpacing = 1.55
	fontFamily  = "Sarabun"
)

//go:embed fonts/Sarabun-Regular.ttf
var sarabun []byte

// Render draws paragraphs on one A4 page and returns the PDF bytes.
// Coordinates follow pdf-lib (y measured up from the bottom) and are converted for fpdf (y from the top).
func Render(paras []Para) ([]byte, error) {
	pdf := fpdf.NewCustom(&fpdf.InitType{UnitStr: "pt", Size: fpdf.SizeType{Wd: pageW, Ht: pageH}})
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	pdf.AddUTF8FontFromBytes(fontFamily, "", sarabun)
	pdf.AddPage()

	maxW := pageW - 2*margin
	y := pageH - margin
	for _, p := range paras {
		if p.Blank {
			y -= bodySize * 1.4
			continue
		}
		size := p.Size
		if size == 0 {
			size = bodySize
		}
		pdf.SetFont(fontFamily, "", size)
		for _, line := range Wrap(p.Text, maxW, pdf.GetStringWidth) {
			x := margin
			if p.Center {
				x = (pageW - pdf.GetStringWidth(line)) / 2
			}
			pdf.Text(x, pageH-y, line)
			y -= size * lineSpacing
		}
		y -= size * 0.9
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("render pdf: %w", err)
	}
	return buf.Bytes(), nil
}

// Wrap is the TS greedy word wrap: split on single spaces, break when the next word would overflow.
func Wrap(text string, maxWidth float64, width func(string) float64) []string {
	var lines []string
	line := ""
	for _, word := range strings.Split(text, " ") {
		test := word
		if line != "" {
			test = line + " " + word
		}
		if line != "" && width(test) > maxWidth {
			lines = append(lines, line)
			line = word
		} else {
			line = test
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}
```

- [ ] **Step 5: Run tests**

Run: `go test ./internal/docgen/ -v`
Expected: PASS (all Task 6 and Task 7 tests)

- [ ] **Step 6: Eyeball one PDF**

Add a throwaway file `internal/docgen/sample_test.go` (do NOT commit it):
```go
package docgen

import (
	"os"
	"testing"
)

func TestWriteSample(t *testing.T) {
	b, _ := Render(SalaryCert(NewSalaryData(emp, sc, nil, now)))
	os.WriteFile(os.Getenv("TEMP")+"/certiflow-sample.pdf", b, 0o644)
}
```
Run `go test ./internal/docgen/ -run WriteSample`, open `$env:TEMP\certiflow-sample.pdf`, and check the title is centered, the margins are about 1 inch, and the text wraps inside the margins. Then delete `sample_test.go`.

- [ ] **Step 7: Commit**

```powershell
go mod tidy
git add backend-go/internal/docgen backend-go/go.mod backend-go/go.sum
git commit -m "feat(backend-go): render certificates to PDF with embedded Sarabun" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 8: Supabase Storage client

**Files:**
- Create: `backend-go/internal/storage/storage.go`, `backend-go/internal/storage/storage_test.go`

**Interfaces:**
- Produces: `storage.New(supabaseURL, serviceRoleKey string, hc *http.Client) *Client`; methods `EnsureBucket(ctx, bucket string) error` (nil if it already exists), `Upload(ctx, bucket, name, contentType string, data []byte) error` (upsert), `SignedURL(ctx, bucket, name string, expiresIn int) (string, error)` (absolute URL), `Remove(ctx, bucket string, names ...string) error`; `storage.Error{Status int; Body string}`

- [ ] **Step 1: Write the failing test**

`backend-go/internal/storage/storage_test.go`:
```go
package storage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

type call struct {
	Method, Path, Auth, APIKey, Upsert, ContentType string
	Body                                            []byte
}

func server(t *testing.T, status int, resp string) (*httptest.Server, *[]call) {
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		calls = append(calls, call{r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("apikey"),
			r.Header.Get("x-upsert"), r.Header.Get("Content-Type"), b})
		w.WriteHeader(status)
		io.WriteString(w, resp)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

var ctx = context.Background()

func TestUpload(t *testing.T) {
	srv, calls := server(t, 200, `{"Key":"documents/a.pdf"}`)
	c := New(srv.URL+"/", "svc-key", nil)
	if err := c.Upload(ctx, "documents", "a.pdf", "application/pdf", []byte("%PDF")); err != nil {
		t.Fatal(err)
	}
	got := (*calls)[0]
	if got.Method != "POST" || got.Path != "/storage/v1/object/documents/a.pdf" || got.Upsert != "true" ||
		got.Auth != "Bearer svc-key" || got.APIKey != "svc-key" || got.ContentType != "application/pdf" || string(got.Body) != "%PDF" {
		t.Errorf("call = %+v", got)
	}
}

func TestSignedURL(t *testing.T) {
	srv, calls := server(t, 200, `{"signedURL":"/object/sign/documents/a.pdf?token=abc"}`)
	c := New(srv.URL, "k", nil)
	url, err := c.SignedURL(ctx, "documents", "a.pdf", 259200)
	if err != nil {
		t.Fatal(err)
	}
	if want := srv.URL + "/storage/v1/object/sign/documents/a.pdf?token=abc"; url != want {
		t.Errorf("url = %q, want %q", url, want)
	}
	var body map[string]int
	json.Unmarshal((*calls)[0].Body, &body)
	if (*calls)[0].Path != "/storage/v1/object/sign/documents/a.pdf" || body["expiresIn"] != 259200 {
		t.Errorf("call = %+v body=%v", (*calls)[0], body)
	}
}

func TestEnsureBucketAlreadyExists(t *testing.T) {
	srv, calls := server(t, 400, `{"statusCode":"409","error":"Duplicate","message":"The resource already exists"}`)
	c := New(srv.URL, "k", nil)
	if err := c.EnsureBucket(ctx, "documents"); err != nil {
		t.Fatalf("already exists should be nil, got %v", err)
	}
	var body map[string]any
	json.Unmarshal((*calls)[0].Body, &body)
	if (*calls)[0].Path != "/storage/v1/bucket" || body["id"] != "documents" || body["public"] != false {
		t.Errorf("call = %+v", (*calls)[0])
	}
}

func TestErrorStatus(t *testing.T) {
	srv, _ := server(t, 500, `boom`)
	c := New(srv.URL, "k", nil)
	err := c.Upload(ctx, "documents", "a.pdf", "application/pdf", nil)
	se, ok := err.(*Error)
	if !ok || se.Status != 500 || se.Body != "boom" {
		t.Fatalf("err = %#v", err)
	}
}

func TestRemove(t *testing.T) {
	srv, calls := server(t, 200, `[]`)
	c := New(srv.URL, "k", nil)
	if err := c.Remove(ctx, "documents", "a.pdf"); err != nil {
		t.Fatal(err)
	}
	var body map[string][]string
	json.Unmarshal((*calls)[0].Body, &body)
	if (*calls)[0].Method != "DELETE" || (*calls)[0].Path != "/storage/v1/object/documents" || body["prefixes"][0] != "a.pdf" {
		t.Errorf("call = %+v", (*calls)[0])
	}
}
```

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/storage/`
Expected: FAIL, `undefined: New`

- [ ] **Step 3: Implement**

`backend-go/internal/storage/storage.go`:
```go
// Package storage is a minimal Supabase Storage REST client (service role).
package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type Client struct {
	base string // https://<ref>.supabase.co/storage/v1
	key  string
	hc   *http.Client
}

type Error struct {
	Status int
	Body   string
}

func (e *Error) Error() string { return fmt.Sprintf("storage: HTTP %d: %s", e.Status, e.Body) }

func New(supabaseURL, serviceRoleKey string, hc *http.Client) *Client {
	if hc == nil {
		hc = http.DefaultClient
	}
	return &Client{base: strings.TrimRight(supabaseURL, "/") + "/storage/v1", key: serviceRoleKey, hc: hc}
}

func (c *Client) do(ctx context.Context, method, path, contentType string, body []byte, extra map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("apikey", c.key)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("storage: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return b, &Error{Status: resp.StatusCode, Body: string(b)}
	}
	return b, nil
}

func jsonBody(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// EnsureBucket creates a private bucket. It returns nil if the bucket already exists.
func (c *Client) EnsureBucket(ctx context.Context, bucket string) error {
	_, err := c.do(ctx, http.MethodPost, "/bucket", "application/json",
		jsonBody(map[string]any{"id": bucket, "name": bucket, "public": false}), nil)
	if se, ok := err.(*Error); ok && strings.Contains(strings.ToLower(se.Body), "already exists") {
		return nil
	}
	return err
}

func (c *Client) Upload(ctx context.Context, bucket, name, contentType string, data []byte) error {
	_, err := c.do(ctx, http.MethodPost, "/object/"+bucket+"/"+url.PathEscape(name), contentType, data,
		map[string]string{"x-upsert": "true"})
	return err
}

// SignedURL returns an absolute URL, built like supabase-js: base + response.signedURL.
func (c *Client) SignedURL(ctx context.Context, bucket, name string, expiresIn int) (string, error) {
	b, err := c.do(ctx, http.MethodPost, "/object/sign/"+bucket+"/"+url.PathEscape(name), "application/json",
		jsonBody(map[string]int{"expiresIn": expiresIn}), nil)
	if err != nil {
		return "", err
	}
	var out struct {
		SignedURL string `json:"signedURL"`
	}
	if err := json.Unmarshal(b, &out); err != nil || out.SignedURL == "" {
		return "", fmt.Errorf("storage: bad sign response: %s", b)
	}
	return c.base + out.SignedURL, nil
}

func (c *Client) Remove(ctx context.Context, bucket string, names ...string) error {
	_, err := c.do(ctx, http.MethodDelete, "/object/"+bucket, "application/json",
		jsonBody(map[string][]string{"prefixes": names}), nil)
	return err
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/storage/ -v`
Expected: PASS

- [ ] **Step 5: Commit**

```powershell
git add backend-go/internal/storage
git commit -m "feat(backend-go): add Supabase Storage REST client" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 9: Background runner and document generator

**Files:**
- Create: `backend-go/internal/jobs/runner.go`, `backend-go/internal/jobs/runner_test.go`
- Create: `backend-go/internal/generator/generator.go`, `backend-go/internal/generator/generator_test.go`

**Interfaces:**
- Consumes: store (Tasks 4–5), docgen (Tasks 6–7), `storage.Client` method set (Task 8)
- Produces:
  - `jobs.NewRunner(workers, queueSize int, timeout time.Duration, log *slog.Logger) *Runner`, `(*Runner).Submit(name string, fn func(context.Context) error) bool`, `(*Runner).Shutdown(ctx) error`
  - `generator.ObjectStore` interface `{EnsureBucket; Upload; SignedURL}` (signatures as in Task 8), `generator.Bucket = "documents"`, `generator.SignedURLTTL = 72 * time.Hour`
  - `generator.New(st *store.Store, objects ObjectStore, log *slog.Logger) *Generator`, `(*Generator).Generate(ctx, requestID string) error`

- [ ] **Step 1: Write failing runner test**

`backend-go/internal/jobs/runner_test.go`:
```go
package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestRunsJobsAndDrainsOnShutdown(t *testing.T) {
	r := NewRunner(2, 10, time.Second, discard)
	var n atomic.Int32
	for i := 0; i < 5; i++ {
		ok := r.Submit("j", func(ctx context.Context) error {
			time.Sleep(10 * time.Millisecond)
			n.Add(1)
			return nil
		})
		if !ok {
			t.Fatal("submit rejected")
		}
	}
	if err := r.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 5 {
		t.Errorf("ran %d jobs, want 5", n.Load())
	}
	if r.Submit("late", func(context.Context) error { return nil }) {
		t.Error("submit after shutdown accepted")
	}
}

func TestQueueFull(t *testing.T) {
	block := make(chan struct{})
	r := NewRunner(1, 1, time.Second, discard)
	r.Submit("a", func(context.Context) error { <-block; return nil }) // taken by the worker
	time.Sleep(20 * time.Millisecond)
	r.Submit("b", func(context.Context) error { return nil }) // fills the queue
	if r.Submit("c", func(context.Context) error { return nil }) {
		t.Error("submit to full queue accepted")
	}
	close(block)
	r.Shutdown(context.Background())
}

func TestJobTimeoutAndPanicDoNotKillWorker(t *testing.T) {
	r := NewRunner(1, 10, 20*time.Millisecond, discard)
	var sawDeadline atomic.Bool
	r.Submit("slow", func(ctx context.Context) error {
		<-ctx.Done()
		sawDeadline.Store(errors.Is(ctx.Err(), context.DeadlineExceeded))
		return ctx.Err()
	})
	r.Submit("panic", func(context.Context) error { panic("boom") })
	var after atomic.Bool
	r.Submit("after", func(context.Context) error { after.Store(true); return nil })
	r.Shutdown(context.Background())
	if !sawDeadline.Load() || !after.Load() {
		t.Errorf("deadline=%v after=%v", sawDeadline.Load(), after.Load())
	}
}
```

- [ ] **Step 2: Run to verify failure**

Run: `go test ./internal/jobs/`
Expected: FAIL, `undefined: NewRunner`

- [ ] **Step 3: Implement runner**

`backend-go/internal/jobs/runner.go`:
```go
// Package jobs runs background work on a fixed worker pool (replaces Workers' waitUntil).
package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

type job struct {
	name string
	fn   func(context.Context) error
}

type Runner struct {
	mu      sync.Mutex
	closed  bool
	queue   chan job
	wg      sync.WaitGroup
	timeout time.Duration
	log     *slog.Logger
}

func NewRunner(workers, queueSize int, timeout time.Duration, log *slog.Logger) *Runner {
	r := &Runner{queue: make(chan job, queueSize), timeout: timeout, log: log}
	for i := 0; i < workers; i++ {
		r.wg.Add(1)
		go r.work()
	}
	return r
}

func (r *Runner) work() {
	defer r.wg.Done()
	for j := range r.queue {
		r.run(j)
	}
}

func (r *Runner) run(j job) {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("job panicked", "job", j.name, "panic", p)
		}
	}()
	start := time.Now()
	if err := j.fn(ctx); err != nil {
		r.log.Error("job failed", "job", j.name, "err", err)
		return
	}
	r.log.Info("job done", "job", j.name, "duration_ms", time.Since(start).Milliseconds())
}

// Submit enqueues fn without blocking. It returns false if the queue is full or the runner is shut down.
func (r *Runner) Submit(name string, fn func(context.Context) error) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	select {
	case r.queue <- job{name: name, fn: fn}:
		return true
	default:
		r.log.Warn("job queue full, dropping", "job", name)
		return false
	}
}

// Shutdown stops intake and waits for queued and running jobs until ctx ends.
func (r *Runner) Shutdown(ctx context.Context) error {
	r.mu.Lock()
	if !r.closed {
		r.closed = true
		close(r.queue)
	}
	r.mu.Unlock()
	done := make(chan struct{})
	go func() { r.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
```

- [ ] **Step 4: Run runner tests**

Run: `go test -race ./internal/jobs/` (if `-race` needs cgo on Windows and fails, run without it)
Expected: PASS

- [ ] **Step 5: Write failing generator test**

`backend-go/internal/generator/generator_test.go`:
```go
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
```

- [ ] **Step 6: Run to verify failure**

Run: `go test -p 1 ./internal/generator/`
Expected: FAIL, `undefined: New`

- [ ] **Step 7: Implement generator**

`backend-go/internal/generator/generator.go`:
```go
// Package generator builds a request's PDF, stores it, and records the signed URL.
package generator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"certiflow/backend/internal/docgen"
	"certiflow/backend/internal/store"
)

const (
	Bucket       = "documents"
	SignedURLTTL = 72 * time.Hour
)

type ObjectStore interface {
	EnsureBucket(ctx context.Context, bucket string) error
	Upload(ctx context.Context, bucket, name, contentType string, data []byte) error
	SignedURL(ctx context.Context, bucket, name string, expiresIn int) (string, error)
}

type Generator struct {
	st      *store.Store
	objects ObjectStore
	log     *slog.Logger
	now     func() time.Time
}

func New(st *store.Store, objects ObjectStore, log *slog.Logger) *Generator {
	return &Generator{st: st, objects: objects, log: log, now: time.Now}
}

// Generate renders and uploads the document for requestID. It never changes status.
func (g *Generator) Generate(ctx context.Context, requestID string) error {
	req, err := g.st.GetRequest(ctx, requestID)
	if err != nil {
		return fmt.Errorf("load request %s: %w", requestID, err)
	}
	if !docgen.Supported(req.DocType) {
		g.log.Info("doc type has no generator; left for HR", "request", requestID, "doc_type", req.DocType)
		return nil
	}
	emp, err := g.st.GetEmployeeByID(ctx, req.EmployeeID)
	if err != nil {
		return fmt.Errorf("load employee for request %s: %w", requestID, err)
	}
	var sc *store.ServiceCharge
	if docgen.NeedsServiceCharge(req.DocType) {
		sc, err = g.st.LatestServiceCharge(ctx, emp.ID)
		if errors.Is(err, store.ErrNotFound) {
			sc, err = nil, nil
		}
		if err != nil {
			return fmt.Errorf("load service charge: %w", err)
		}
	}

	now := g.now().UTC()
	pdf, err := docgen.Render(paragraphs(req, emp, sc, templateFields(req.TemplateFields), now))
	if err != nil {
		return err
	}

	name := req.ID + ".pdf"
	if err := g.objects.EnsureBucket(ctx, Bucket); err != nil {
		g.log.Warn("ensure bucket failed; trying upload anyway", "err", err)
	}
	if err := g.objects.Upload(ctx, Bucket, name, "application/pdf", pdf); err != nil {
		return fmt.Errorf("upload %s: %w", name, err)
	}
	url, err := g.objects.SignedURL(ctx, Bucket, name, int(SignedURLTTL.Seconds()))
	if err != nil {
		return fmt.Errorf("sign %s: %w", name, err)
	}
	var scID *string
	if sc != nil {
		scID = &sc.ID
	}
	return g.st.SetRequestFile(ctx, req.ID, url, now.Add(SignedURLTTL), scID)
}

func paragraphs(req *store.DocumentRequest, emp *store.Employee, sc *store.ServiceCharge, tf map[string]string, now time.Time) []docgen.Para {
	e := docgen.EmployeeInfo{
		Prefix: deref(emp.Prefix), FirstName: emp.FirstName, LastName: emp.LastName,
		Position: deref(emp.Position), Department: deref(emp.Department),
		EmploymentDate: emp.EmploymentDate, ResignationDate: emp.ResignationDate,
	}
	if emp.Salary != nil {
		e.Salary = *emp.Salary
	}
	var sci *docgen.ServiceChargeInfo
	if sc != nil {
		sci = &docgen.ServiceChargeInfo{Month: sc.Month, Year: sc.Year, Amount: sc.Amount}
	}
	switch req.DocType {
	case docgen.DocSalaryCert:
		return docgen.SalaryCert(docgen.NewSalaryData(e, sci, tf, now))
	case docgen.DocEmpCert:
		return docgen.EmpCert(docgen.NewEmpCertData(e, tf, now))
	default:
		return docgen.VisaLetter(docgen.NewVisaData(e, sci, docgen.VisaInfo{
			CreatedAt: req.CreatedAt, Country: deref(req.CountryPreferTravel), OnDutyDate: deref(req.OnDutyDate),
			DepartureDate: req.DepartureDate, LastTravelDate: req.LastTravelDate, ArrivalDate: req.ArrivalDate,
		}))
	}
}

// templateFields keeps string values only (the API only accepts strings; older rows may differ).
func templateFields(raw json.RawMessage) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	out := map[string]string{}
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
```

- [ ] **Step 8: Run tests**

Run: `go test -p 1 ./internal/jobs/ ./internal/generator/ -v`
Expected: PASS

- [ ] **Step 9: Commit**

```powershell
git add backend-go/internal/jobs backend-go/internal/generator
git commit -m "feat(backend-go): add background runner and document generator" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 10: Router, shared handler helpers, health and auth endpoints

**Files:**
- Create: `backend-go/internal/handlers/deps.go`, `router.go`, `util.go`, `auth.go`
- Create: `backend-go/internal/handlers/harness_test.go`, `backend-go/internal/handlers/auth_test.go`

**Interfaces:**
- Consumes: config, httpapi, auth, store, audit, format, testdb
- Produces:
  - `handlers.Generator` interface `{Generate(ctx, requestID string) error}`, `handlers.JobSubmitter` interface `{Submit(name string, fn func(context.Context) error) bool}`, `handlers.ObjectRemover` interface `{Remove(ctx, bucket string, names ...string) error}`
  - `handlers.Deps{Config config.Config; Store *store.Store; Audit *audit.Logger; Generator Generator; Jobs JobSubmitter; Objects ObjectRemover; Log *slog.Logger; Now func() time.Time}`
  - `handlers.NewRouter(d *Deps) http.Handler`
  - Helpers for later handler tasks (package-private): `(d *Deps) now() time.Time`, `(d *Deps) dbError(w, r, err)`, `(d *Deps) internal(w, err)`, `invalid(w, msg string, details any)`, `validEmail(s string) bool`, `defaultPassword(src string) string`, `normalizePrefix(s string) *string`, `normalizeGender(s string) *string`, `nilIfEmpty(s string) *string`, `deref(p *string) string`, `orDefault(s, def string) string`, `firstNonEmpty(vals ...string) string`, `randomEmployeeID() string`, `jsonNumber(raw json.RawMessage) (float64, bool)`, `parseSalary(raw json.RawMessage) *float64`, `parseSalaryString(s string) *float64`, `rowStr(row map[string]json.RawMessage, key string) string`
  - Test harness (package-private, in `harness_test.go`): `newEnv(t) *env`, `(*env).do(method, path, token string, body any) *httptest.ResponseRecorder`, `(*env).login(email, pw string) string`, `(*env).seed() seeded`, `decode[T](t, rec) T`, fakes `fakeGenerator`, `fakeObjects`

- [ ] **Step 1: Write deps, util and router**

`backend-go/internal/handlers/deps.go`:
```go
// Package handlers implements the HTTP API with the same contract as the TS backend.
package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"certiflow/backend/internal/audit"
	"certiflow/backend/internal/config"
	"certiflow/backend/internal/httpapi"
	"certiflow/backend/internal/store"
)

type Generator interface {
	Generate(ctx context.Context, requestID string) error
}

type JobSubmitter interface {
	Submit(name string, fn func(context.Context) error) bool
}

type ObjectRemover interface {
	Remove(ctx context.Context, bucket string, names ...string) error
}

type Deps struct {
	Config    config.Config
	Store     *store.Store
	Audit     *audit.Logger
	Generator Generator
	Jobs      JobSubmitter
	Objects   ObjectRemover
	Log       *slog.Logger
	Now       func() time.Time
}

func (d *Deps) now() time.Time {
	if d.Now != nil {
		return d.Now().UTC()
	}
	return time.Now().UTC()
}

// dbError logs the real error and returns a generic 500 (never leak SQL errors).
func (d *Deps) dbError(w http.ResponseWriter, r *http.Request, err error) {
	d.Log.Error("database error", "method", r.Method, "path", r.URL.Path, "err", err)
	httpapi.Error(w, http.StatusInternalServerError, "Database error")
}

func (d *Deps) internal(w http.ResponseWriter, err error) {
	d.Log.Error("internal error", "err", err)
	httpapi.InternalError(w, d.Config.IsDevelopment(), err)
}

// invalid writes the zod-style 400 {"error": msg, "details": details}.
func invalid(w http.ResponseWriter, msg string, details any) {
	httpapi.WriteJSON(w, http.StatusBadRequest, map[string]any{"error": msg, "details": details})
}
```

`backend-go/internal/handlers/util.go`:
```go
package handlers

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"net/mail"
	"strconv"
	"strings"
)

func validEmail(s string) bool {
	if s == "" || strings.ContainsAny(s, " <>") {
		return false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s {
		return false
	}
	at := strings.LastIndex(s, "@")
	return at > 0 && strings.Contains(s[at+1:], ".")
}

// defaultPassword is the last 6 characters of the Thai ID / passport, else "admin123" (TS rule).
func defaultPassword(src string) string {
	r := []rune(src)
	if len(r) >= 6 {
		return string(r[len(r)-6:])
	}
	return "admin123"
}

func normalizePrefix(s string) *string {
	v := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), ".", "")
	var out string
	switch v {
	case "mr":
		out = "Mr."
	case "ms":
		out = "Ms."
	case "mrs":
		out = "Mrs."
	default:
		return nil
	}
	return &out
}

func normalizeGender(s string) *string {
	var out string
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "male", "m":
		out = "Male"
	case "female", "f":
		out = "Female"
	default:
		return nil
	}
	return &out
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func randomEmployeeID() string { return fmt.Sprintf("EMP-%d", 1000+rand.IntN(9000)) }

// jsonNumber reads a JSON number or numeric string (zod z.union([z.string(), z.number()])).
func jsonNumber(raw json.RawMessage) (float64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	var f float64
	if json.Unmarshal(raw, &f) != nil {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return 0, false
		}
		var err error
		if f, err = strconv.ParseFloat(strings.TrimSpace(s), 64); err != nil {
			return 0, false
		}
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// parseSalary mirrors `salary ? parseFloat(salary) : null`: absent, "", 0 or invalid → nil.
func parseSalary(raw json.RawMessage) *float64 {
	f, ok := jsonNumber(raw)
	if !ok || f == 0 {
		return nil
	}
	return &f
}

func parseSalaryString(s string) *float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f == 0 || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

// rowStr reads a bulk-import cell that may be a JSON string or number.
func rowStr(row map[string]json.RawMessage, key string) string {
	raw, ok := row[key]
	if !ok {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return ""
}
```

`backend-go/internal/handlers/router.go`:
```go
package handlers

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/httpapi"
)

func NewRouter(d *Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   d.Config.FrontendOrigins,
		AllowedMethods:   []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"},
		AllowedHeaders:   []string{"*"},
		AllowCredentials: true,
		MaxAge:           600,
	}))
	r.Use(httpapi.RequestLogger(d.Log), httpapi.Recoverer(d.Log, d.Config.IsDevelopment()), httpapi.SecureHeaders)

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		httpapi.WriteJSON(w, http.StatusOK, map[string]string{
			"status": "ok", "service": "certiflow-backend-go", "timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		})
	})

	authn := auth.Authenticate([]byte(d.Config.JWTSecret))
	r.Route("/api/auth", func(r chi.Router) {
		r.Post("/login", d.login)
		r.With(authn).Post("/change-password", d.changePassword)
		r.Post("/logout", d.logout)
	})
	// Route groups added by later tasks go below this line.
	return r
}
```

- [ ] **Step 2: Write the test harness**

`backend-go/internal/handlers/harness_test.go`:
```go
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
```

- [ ] **Step 3: Write failing auth endpoint tests**

`backend-go/internal/handlers/auth_test.go`:
```go
package handlers

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"certiflow/backend/internal/auth"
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
```

- [ ] **Step 4: Run to verify failure**

Run: `go test -p 1 ./internal/handlers/`
Expected: FAIL, `d.login undefined`

- [ ] **Step 5: Implement auth handlers**

`backend-go/internal/handlers/auth.go`:
```go
package handlers

import (
	"errors"
	"net/http"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/httpapi"
	"certiflow/backend/internal/store"
)

func (d *Deps) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	_ = httpapi.DecodeJSON(r, &body) // invalid JSON validates as {} (TS validator behavior)
	errs := map[string]string{}
	if !validEmail(body.Email) {
		errs["email"] = "Invalid email address"
	}
	if body.Password == "" {
		errs["password"] = "Password is required"
	}
	if len(errs) > 0 {
		httpapi.WriteJSON(w, http.StatusBadRequest, map[string]any{
			"success": false, "message": "Validation failed", "errors": map[string]any{"body": errs},
		})
		return
	}

	ctx := r.Context()
	u, err := d.Store.GetUserByEmail(ctx, body.Email)
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusUnauthorized, "Invalid credentials")
		return
	}
	if err != nil {
		d.Log.Error("login: load user", "err", err)
		httpapi.Error(w, http.StatusInternalServerError, "Database connection failed")
		return
	}
	ok, upgrade := auth.VerifyPassword(u.Password, body.Password)
	if !ok {
		httpapi.Error(w, http.StatusUnauthorized, "Invalid credentials")
		return
	}
	if upgrade {
		if h, err := auth.HashPassword(body.Password); err != nil {
			d.Log.Warn("login: cannot upgrade legacy hash", "user", u.ID, "err", err)
		} else if err := d.Store.SetPasswordHash(ctx, u.ID, h); err != nil {
			d.Log.Error("login: save upgraded hash", "user", u.ID, "err", err)
		}
	}

	emp, err := d.Store.GetEmployeeByUserID(ctx, u.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		d.Log.Error("login: load employee", "err", err)
		httpapi.Error(w, http.StatusInternalServerError, "Database connection failed")
		return
	}
	p := auth.Payload{UserID: u.ID, Role: u.Role, Name: "Admin", MustChangePassword: u.MustChangePassword}
	if emp != nil {
		p.EmployeeID, p.EmpID = &emp.ID, &emp.EmployeeID
		p.Name = emp.FirstName + " " + emp.LastName
	}
	token, err := auth.SignToken([]byte(d.Config.JWTSecret), p, d.now())
	if err != nil {
		d.internal(w, err)
		return
	}
	prod := d.Config.IsProduction()
	sameSite := http.SameSiteLaxMode
	if prod {
		sameSite = http.SameSiteNoneMode
	}
	http.SetCookie(w, &http.Cookie{
		Name: "token", Value: token, Path: "/", MaxAge: int(auth.TokenTTL.Seconds()),
		HttpOnly: true, Secure: prod, SameSite: sameSite,
	})
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "user": p, "token": token})
}

func (d *Deps) changePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	_ = httpapi.DecodeJSON(r, &body)
	if body.CurrentPassword == "" || body.NewPassword == "" {
		httpapi.Error(w, http.StatusBadRequest, "currentPassword and newPassword are required")
		return
	}
	if len([]rune(body.NewPassword)) < 6 {
		httpapi.Error(w, http.StatusBadRequest, "Password must be at least 6 characters")
		return
	}
	if len(body.NewPassword) > 72 {
		httpapi.Error(w, http.StatusBadRequest, "Password must be at most 72 bytes")
		return
	}

	ctx := r.Context()
	c := auth.UserFrom(ctx)
	u, err := d.Store.GetUserByID(ctx, c.UserID)
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusNotFound, "User not found")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	if ok, _ := auth.VerifyPassword(u.Password, body.CurrentPassword); !ok {
		httpapi.Error(w, http.StatusUnauthorized, "Current password is incorrect")
		return
	}
	h, err := auth.HashPassword(body.NewPassword)
	if err != nil {
		d.internal(w, err)
		return
	}
	if err := d.Store.ChangePassword(ctx, u.ID, h); err != nil {
		d.dbError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Password changed successfully"})
}

func (d *Deps) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "token", Value: "", Path: "/", MaxAge: -1})
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Logged out successfully"})
}
```

- [ ] **Step 6: Run tests**

Run: `go test -p 1 ./internal/handlers/ -v`
Expected: PASS for all 8 tests

- [ ] **Step 7: Commit**

```powershell
go mod tidy
git add backend-go
git commit -m "feat(backend-go): add router, health and auth endpoints" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 11: Employee endpoints

**Files:**
- Create: `backend-go/internal/handlers/employee.go`, `backend-go/internal/handlers/employee_test.go`
- Modify: `backend-go/internal/handlers/router.go` (register the group)

**Interfaces:**
- Consumes: Task 10 helpers and harness; `store.CreateRequest`, `store.LatestRequestCreatedAt`, `store.ListRequestsByEmployee`, `store.GetRequest`
- Produces: `(d *Deps) employeeRoutes(r chi.Router)`

- [ ] **Step 1: Write failing tests**

`backend-go/internal/handlers/employee_test.go`:
```go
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
```

Add these two small wrappers to the end of `harness_test.go` (they keep test files short):
```go
func testdbCreateUser(e *env, email, role string) string {
	return testdb.CreateUser(e.t, e.st, email, role, "admin123")
}

func testdbCreateEmployee(e *env, userID string) string {
	return testdb.CreateEmployee(e.t, e.st, userID, store.NewEmployee{})
}
```

- [ ] **Step 2: Register the group in the router**

In `backend-go/internal/handlers/router.go` replace:
```go
	// Route groups added by later tasks go below this line.
```
with:
```go
	r.Route("/api/employee", func(r chi.Router) {
		r.Use(authn)
		d.employeeRoutes(r)
	})
	// Route groups added by later tasks go below this line.
```

- [ ] **Step 3: Run to verify failure**

Run: `go test -p 1 ./internal/handlers/`
Expected: FAIL, `d.employeeRoutes undefined`

- [ ] **Step 4: Implement**

`backend-go/internal/handlers/employee.go`:
```go
package handlers

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/format"
	"certiflow/backend/internal/httpapi"
	"certiflow/backend/internal/store"
)

const (
	requestCooldown = 7 * 24 * time.Hour
	jsISOFormat     = "2006-01-02T15:04:05.000Z" // Date.prototype.toISOString
)

var (
	docTypes = []string{"salary_cert", "emp_cert", "visa_letter"} // payslip_copy, tax_50: not implemented
	docLangs = []string{"TH", "EN"}
	reasons  = []string{"financial", "visa", "education", "other"}
)

func (d *Deps) employeeRoutes(r chi.Router) {
	r.Get("/requests", d.listMyRequests)
	r.Post("/requests", d.createRequest)
	r.Get("/downloads/{requestId}", d.download)
}

func (d *Deps) listMyRequests(w http.ResponseWriter, r *http.Request) {
	c := auth.UserFrom(r.Context())
	if c.EmployeeID == nil {
		httpapi.Error(w, http.StatusForbidden, "User is not linked to an employee profile")
		return
	}
	list, err := d.Store.ListRequestsByEmployee(r.Context(), *c.EmployeeID)
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

type createRequestBody struct {
	DocType             string            `json:"doc_type"`
	DocLang             string            `json:"doc_lang"`
	Reason              string            `json:"reason"`
	TemplateFields      map[string]string `json:"template_fields"`
	CountryPreferTravel *string           `json:"country_prefer_travel"`
	DepartureDate       *string           `json:"departure_date"`
	LastTravelDate      *string           `json:"last_travel_date"`
	ArrivalDate         *string           `json:"arrival_date"`
	OnDutyDate          *string           `json:"on_duty_date"`
}

func (d *Deps) createRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	if c.EmployeeID == nil {
		httpapi.Error(w, http.StatusForbidden, "User is not linked to an employee profile")
		return
	}
	var b createRequestBody
	if err := httpapi.DecodeJSON(r, &b); err != nil {
		invalid(w, "Invalid request data", map[string]string{"body": err.Error()})
		return
	}
	errs := map[string]string{}
	if !slices.Contains(docTypes, b.DocType) {
		errs["doc_type"] = "Invalid enum value"
	}
	if !slices.Contains(docLangs, b.DocLang) {
		errs["doc_lang"] = "Invalid enum value"
	}
	if !slices.Contains(reasons, b.Reason) {
		errs["reason"] = "Invalid enum value"
	}
	for name, v := range map[string]*string{"departure_date": b.DepartureDate, "last_travel_date": b.LastTravelDate, "arrival_date": b.ArrivalDate} {
		if deref(v) != "" && format.ParseDate(*v) == nil {
			errs[name] = "Invalid date"
		}
	}
	if len(errs) > 0 {
		invalid(w, "Invalid request data", errs)
		return
	}
	if b.DocType == "visa_letter" && (deref(b.CountryPreferTravel) == "" || deref(b.DepartureDate) == "" ||
		deref(b.LastTravelDate) == "" || deref(b.ArrivalDate) == "" || deref(b.OnDutyDate) == "") {
		httpapi.Error(w, http.StatusBadRequest, "Visa letter requires: country_prefer_travel, departure_date, last_travel_date, arrival_date, on_duty_date")
		return
	}

	empID := *c.EmployeeID
	last, err := d.Store.LatestRequestCreatedAt(ctx, empID, b.DocType, d.now().Add(-requestCooldown))
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	if last != nil {
		httpapi.WriteJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": "cooldown", "next_available": last.Add(requestCooldown).UTC().Format(jsISOFormat),
		})
		return
	}

	req, err := d.Store.CreateRequest(ctx, store.NewRequest{
		DocType: b.DocType, DocLang: b.DocLang, Reason: b.Reason, EmployeeID: empID,
		TemplateFields:      b.TemplateFields,
		CountryPreferTravel: nilIfEmpty(deref(b.CountryPreferTravel)),
		DepartureDate:       format.ParseDate(deref(b.DepartureDate)),
		LastTravelDate:      format.ParseDate(deref(b.LastTravelDate)),
		ArrivalDate:         format.ParseDate(deref(b.ArrivalDate)),
		OnDutyDate:          nilIfEmpty(deref(b.OnDutyDate)),
	})
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	id := req.ID
	if !d.Jobs.Submit("docgen:"+id, func(ctx context.Context) error { return d.Generator.Generate(ctx, id) }) {
		d.Log.Warn("document generation not queued; admin can trigger it", "request", id)
	}
	httpapi.WriteJSON(w, http.StatusCreated, req)
}

func (d *Deps) download(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	req, err := d.Store.GetRequest(ctx, chi.URLParam(r, "requestId"))
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusNotFound, "Request not found")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	if c.EmployeeID == nil || req.EmployeeID != *c.EmployeeID {
		httpapi.Error(w, http.StatusForbidden, "Forbidden")
		return
	}
	if req.Status == store.StatusPending || req.FileURL == nil {
		httpapi.Error(w, http.StatusNotFound, "Document not ready")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"url": *req.FileURL})
}
```

- [ ] **Step 5: Run tests**

Run: `go test -p 1 ./internal/handlers/ -v`
Expected: PASS (Task 10 and 11 tests)

- [ ] **Step 6: Commit**

```powershell
git add backend-go/internal/handlers
git commit -m "feat(backend-go): add employee request endpoints" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 12: Admin request endpoints

**Files:**
- Create: `backend-go/internal/handlers/admin_requests.go`, `backend-go/internal/handlers/admin_requests_test.go`
- Modify: `backend-go/internal/handlers/router.go`

**Interfaces:**
- Consumes: Task 10/11 harness, `store.ListRequestsWithEmployee`, `store.TransitionRequestStatus`, `store.DeleteRequest`, `generator.Bucket`
- Produces: `(d *Deps) adminRequestRoutes(r chi.Router)`. The `/api/admin` group in the router, with the anchor `// Admin route groups added by later tasks go below this line.`

- [ ] **Step 1: Write failing tests**

`backend-go/internal/handlers/admin_requests_test.go`:
```go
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
```

- [ ] **Step 2: Register the admin group**

In `backend-go/internal/handlers/router.go` replace:
```go
	// Route groups added by later tasks go below this line.
```
with:
```go
	r.Route("/api/admin", func(r chi.Router) {
		r.Use(authn, auth.RequireRole(auth.RoleSuperAdmin, auth.RoleGeneralAdmin))
		d.adminRequestRoutes(r)
		// Admin route groups added by later tasks go below this line.
	})
```

- [ ] **Step 3: Run to verify failure**

Run: `go test -p 1 ./internal/handlers/`
Expected: FAIL, `d.adminRequestRoutes undefined`

- [ ] **Step 4: Implement**

`backend-go/internal/handlers/admin_requests.go`:
```go
package handlers

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/generator"
	"certiflow/backend/internal/httpapi"
	"certiflow/backend/internal/store"
)

func (d *Deps) adminRequestRoutes(r chi.Router) {
	r.Get("/requests", d.listAllRequests)
	r.Post("/requests/{id}/trigger", d.triggerRequest)
	r.Post("/requests/{id}/issue", d.issueRequest)
	r.Post("/requests/{id}/pickup", d.pickupRequest)
	r.Delete("/requests/{id}", d.deleteRequest)
}

func (d *Deps) listAllRequests(w http.ResponseWriter, r *http.Request) {
	list, err := d.Store.ListRequestsWithEmployee(r.Context())
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

// loadRequest fetches {id} or writes the 404/500 itself.
func (d *Deps) loadRequest(w http.ResponseWriter, r *http.Request) (*store.DocumentRequest, bool) {
	req, err := d.Store.GetRequest(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusNotFound, "Request not found")
		return nil, false
	}
	if err != nil {
		d.dbError(w, r, err)
		return nil, false
	}
	return req, true
}

// triggerRequest (re)generates synchronously, e.g. to retry a failed generation or reprint.
func (d *Deps) triggerRequest(w http.ResponseWriter, r *http.Request) {
	req, ok := d.loadRequest(w, r)
	if !ok {
		return
	}
	if err := d.Generator.Generate(r.Context(), req.ID); err != nil {
		d.internal(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"message": "Document triggered successfully"})
}

func (d *Deps) issueRequest(w http.ResponseWriter, r *http.Request) {
	d.transition(w, r, store.StatusPending, store.StatusWaitingForPickup,
		"Cannot issue a request in %s status", "Document marked as issued — waiting for pickup", "REQUEST_ISSUED")
}

func (d *Deps) pickupRequest(w http.ResponseWriter, r *http.Request) {
	d.transition(w, r, store.StatusWaitingForPickup, store.StatusDone,
		"Cannot confirm pickup for a request in %s status", "Pickup confirmed", "REQUEST_PICKED_UP")
}

func (d *Deps) transition(w http.ResponseWriter, r *http.Request, from, to, badStatusFmt, okMsg, action string) {
	req, ok := d.loadRequest(w, r)
	if !ok {
		return
	}
	if req.Status != from {
		httpapi.Error(w, http.StatusBadRequest, fmt.Sprintf(badStatusFmt, req.Status))
		return
	}
	ctx := r.Context()
	updated, err := d.Store.TransitionRequestStatus(ctx, req.ID, from, to)
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusConflict, "Request status changed; reload and try again")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	c := auth.UserFrom(ctx)
	d.Audit.Log(ctx, c.UserID, c.Role, action, req.ID, map[string]string{"requestId": req.RequestID})
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"message": okMsg, "request": updated})
}

func (d *Deps) deleteRequest(w http.ResponseWriter, r *http.Request) {
	req, ok := d.loadRequest(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if req.FileURL != nil {
		if err := d.Objects.Remove(ctx, generator.Bucket, req.ID+".pdf"); err != nil {
			d.Log.Warn("remove stored document failed", "request", req.ID, "err", err)
		}
	}
	if err := d.Store.DeleteRequest(ctx, req.ID); err != nil {
		d.dbError(w, r, err)
		return
	}
	c := auth.UserFrom(ctx)
	d.Audit.Log(ctx, c.UserID, c.Role, "REQUEST_DELETED", req.ID, nil)
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"message": "Request deleted"})
}
```

- [ ] **Step 5: Run tests**

Run: `go test -p 1 ./internal/handlers/ -v`
Expected: PASS

- [ ] **Step 6: Commit**

```powershell
git add backend-go/internal/handlers
git commit -m "feat(backend-go): add admin request endpoints with issue/pickup flow" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 13: Admin user endpoints

**Files:**
- Create: `backend-go/internal/handlers/admin_users.go`, `backend-go/internal/handlers/admin_users_test.go`
- Modify: `backend-go/internal/handlers/router.go`

**Interfaces:**
- Consumes: Task 10 helpers; store users/employees
- Produces: `(d *Deps) adminUserRoutes(r chi.Router)`

- [ ] **Step 1: Write failing tests**

`backend-go/internal/handlers/admin_users_test.go`:
```go
package handlers

import (
	"context"
	"strings"
	"testing"

	"certiflow/backend/internal/store"
)

var bg = context.Background()

func TestCreateUser(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	rec := e.do("POST", "/api/admin/users", s.adminTok, map[string]any{
		"email": "new@test.com", "role": "EMPLOYEE", "emp_id": "EMP-9", "prefix": "mrs", "first_name": "Ann",
		"last_name": "Lee", "gender": "f", "thai_id": "9999988887777", "salary": "42000", "employment_date": "2024-02-01",
	})
	expect(t, rec, 201, `"defaultPassword":"887777"`)
	out := decode[map[string]string](t, rec)
	e.login("new@test.com", "887777")
	emp, err := e.st.GetEmployeeByUserID(bg, out["userId"])
	if err != nil || *emp.Prefix != "Mrs." || *emp.Gender != "Female" || *emp.Salary != 42000 || emp.EmployeeID != "EMP-9" {
		t.Errorf("employee = %+v, %v", emp, err)
	}
	if auditCount(t, e.st, "USER_CREATED") != 1 {
		t.Error("no audit row")
	}

	expect(t, e.do("POST", "/api/admin/users", s.adminTok, map[string]any{"email": "x@test.com", "role": "GENERAL_ADMIN"}), 403, "Forbidden: General Admins can only create Employees")
	expect(t, e.do("POST", "/api/admin/users", s.superTok, map[string]any{"email": "x@test.com", "role": "SUPER_ADMIN"}), 403, "Forbidden: Super Admins must be created via direct database access")
	expect(t, e.do("POST", "/api/admin/users", s.superTok, map[string]any{"email": "new@test.com", "role": "EMPLOYEE"}), 400, "User with this email already exists")
	expect(t, e.do("POST", "/api/admin/users", s.superTok, map[string]any{"email": "bad", "role": "EMPLOYEE"}), 400, "Invalid payload")
	expect(t, e.do("POST", "/api/admin/users", s.superTok, map[string]any{"email": "ga@test.com", "role": "GENERAL_ADMIN"}), 201, `"defaultPassword":"admin123"`)
	expect(t, e.do("POST", "/api/admin/users", s.superTok, map[string]any{"email": "dup@test.com", "role": "EMPLOYEE", "emp_id": "EMP-9"}), 409, "already exists")
}

func TestListUsers(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	rec := e.do("GET", "/api/admin/users", s.adminTok, nil)
	expect(t, rec, 200, `"Employee":null`)
	if strings.Contains(rec.Body.String(), "password") {
		t.Fatal("password leaked in user list")
	}
	list := decode[[]store.UserWithEmployee](t, rec)
	if len(list) != 3 {
		t.Errorf("len = %d", len(list))
	}
	admins := decode[[]store.UserWithEmployee](t, e.do("GET", "/api/admin/users?role=GENERAL_ADMIN", s.adminTok, nil))
	if len(admins) != 1 || admins[0].Email != "admin@test.com" {
		t.Errorf("filtered = %+v", admins)
	}
}

func TestUpdateUser(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	expect(t, e.do("PATCH", "/api/admin/users/"+s.superID, s.adminTok, map[string]any{"email": "z@test.com"}), 403, "Forbidden: General Admins can only edit Employee records")
	expect(t, e.do("PATCH", "/api/admin/users/nope", s.adminTok, map[string]any{}), 404, "User not found")

	// GA role change is ignored; employee fields apply.
	rec := e.do("PATCH", "/api/admin/users/"+s.empUserID, s.adminTok, map[string]any{"role": "GENERAL_ADMIN", "first_name": "Sam", "salary": ""})
	expect(t, rec, 200, `"role":"EMPLOYEE"`)
	emp, _ := e.st.GetEmployeeByUserID(bg, s.empUserID)
	if emp.FirstName != "Sam" || emp.Salary != nil {
		t.Errorf("employee = %+v", emp)
	}
	expect(t, e.do("PATCH", "/api/admin/users/"+s.empUserID, s.superTok, map[string]any{"role": "GENERAL_ADMIN"}), 200, `"role":"GENERAL_ADMIN"`)
	expect(t, e.do("PATCH", "/api/admin/users/"+s.empUserID, s.superTok, map[string]any{"role": "SUPER_ADMIN"}), 400, "Invalid payload")
}

func TestResetPassword(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	expect(t, e.do("POST", "/api/admin/users/"+s.superID+"/reset-password", s.adminTok, nil), 403, "Forbidden: General Admins can only reset Employee passwords")
	expect(t, e.do("POST", "/api/admin/users/"+s.empUserID+"/reset-password", s.adminTok, nil), 200, `"defaultPassword":"890123"`)
	e.login("emp@test.com", "890123")
	u, _ := e.st.GetUserByID(bg, s.empUserID)
	if !u.MustChangePassword {
		t.Error("must_change_password not set")
	}
	expect(t, e.do("POST", "/api/admin/users/"+s.adminID+"/reset-password", s.superTok, nil), 200, `"defaultPassword":"admin123"`)
}

func TestDeleteUser(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	expect(t, e.do("DELETE", "/api/admin/users/"+s.superID, s.superTok, nil), 403, "Forbidden: Super Admins can only be deleted via direct database access")
	expect(t, e.do("DELETE", "/api/admin/users/"+s.adminID, s.adminTok, nil), 403, "Forbidden: General Admins can only delete Employee accounts")

	newRequest(t, e, s.empTok, "emp_cert")
	expect(t, e.do("DELETE", "/api/admin/users/"+s.empUserID, s.adminTok, nil), 409, "remove those first")

	e.seedOtherEmployee()
	other, _ := e.st.GetUserByEmail(bg, "other@test.com")
	expect(t, e.do("DELETE", "/api/admin/users/"+other.ID, s.adminTok, nil), 200, "User deleted successfully from database")
	if _, err := e.st.GetEmployeeByUserID(bg, other.ID); err != store.ErrNotFound {
		t.Errorf("employee still present: %v", err)
	}
}

func TestBulkImport(t *testing.T) {
	e := newEnv(t)
	s := e.seed()
	expect(t, e.do("POST", "/api/admin/employees/bulk", s.adminTok, []any{}), 400, "No employee data provided")
	rec := e.do("POST", "/api/admin/employees/bulk", s.adminTok, []map[string]any{
		{"email": " b1@test.com ", "thai_id": "1111112222333", "first_name": " Bee ", "salary": 12000, "employment_date": "5/13/2024"},
		{"email": ""},
		{"email": "emp@test.com"},
	})
	expect(t, rec, 200, "Import complete: 1 created, 2 skipped, 0 failed")
	b1, err := e.st.GetUserByEmail(bg, "b1@test.com")
	if err != nil {
		t.Fatal(err)
	}
	emp, _ := e.st.GetEmployeeByUserID(bg, b1.ID)
	if emp.FirstName != "Bee" || emp.LastName != "Employee" || *emp.Salary != 12000 || emp.EmploymentDate == nil {
		t.Errorf("employee = %+v", emp)
	}
	e.login("b1@test.com", "222333")
	if auditCount(t, e.st, "BULK_IMPORT") != 1 {
		t.Error("no audit row")
	}
}
```

- [ ] **Step 2: Register routes**

In `backend-go/internal/handlers/router.go` replace:
```go
		// Admin route groups added by later tasks go below this line.
```
with:
```go
		d.adminUserRoutes(r)
		// Admin route groups added by later tasks go below this line.
```

- [ ] **Step 3: Run to verify failure**

Run: `go test -p 1 ./internal/handlers/`
Expected: FAIL, `d.adminUserRoutes undefined`

- [ ] **Step 4: Implement**

`backend-go/internal/handlers/admin_users.go`:
```go
package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/format"
	"certiflow/backend/internal/httpapi"
	"certiflow/backend/internal/store"
)

func (d *Deps) adminUserRoutes(r chi.Router) {
	r.Get("/users", d.listUsers)
	r.Post("/users", d.createUser)
	r.Patch("/users/{id}", d.updateUser)
	r.Delete("/users/{id}", d.deleteUser)
	r.Post("/users/{id}/reset-password", d.resetPassword)
	r.Post("/employees/bulk", d.bulkImport)
}

// employeeFields are the optional employee columns accepted by create and update.
type employeeFields struct {
	EmpID           *string         `json:"emp_id,omitempty"`
	Prefix          *string         `json:"prefix,omitempty"`
	FirstName       *string         `json:"first_name,omitempty"`
	LastName        *string         `json:"last_name,omitempty"`
	Gender          *string         `json:"gender,omitempty"`
	ThaiID          *string         `json:"thai_id,omitempty"`
	PassportNo      *string         `json:"passport_no,omitempty"`
	Department      *string         `json:"department,omitempty"`
	Position        *string         `json:"position,omitempty"`
	Salary          json.RawMessage `json:"salary,omitempty"`
	EmploymentDate  *string         `json:"employment_date,omitempty"`
	ResignationDate *string         `json:"resignation_date,omitempty"`
}

// employeeInput is the normalized form used to insert an Employee.
type employeeInput struct {
	EmpID, Prefix, FirstName, LastName, Gender, ThaiID, PassportNo, Department, Position string
	EmploymentDate, ResignationDate                                                     string
	Salary                                                                              *float64
}

func (f employeeFields) input() employeeInput {
	return employeeInput{
		EmpID: deref(f.EmpID), Prefix: deref(f.Prefix), FirstName: deref(f.FirstName), LastName: deref(f.LastName),
		Gender: deref(f.Gender), ThaiID: deref(f.ThaiID), PassportNo: deref(f.PassportNo),
		Department: deref(f.Department), Position: deref(f.Position),
		EmploymentDate: deref(f.EmploymentDate), ResignationDate: deref(f.ResignationDate),
		Salary: parseSalary(f.Salary),
	}
}

func (in employeeInput) toNew(userID string) store.NewEmployee {
	return store.NewEmployee{
		EmployeeID: orDefault(in.EmpID, randomEmployeeID()),
		Prefix:     normalizePrefix(in.Prefix),
		FirstName:  orDefault(in.FirstName, "New"),
		LastName:   orDefault(in.LastName, "Employee"),
		Gender:     normalizeGender(in.Gender),
		ThaiID:     nilIfEmpty(in.ThaiID), PassportNo: nilIfEmpty(in.PassportNo),
		Department: nilIfEmpty(in.Department), Position: nilIfEmpty(in.Position),
		Salary:          in.Salary,
		EmploymentDate:  format.ParseDate(in.EmploymentDate),
		ResignationDate: format.ParseDate(in.ResignationDate),
		UserID:          userID,
	}
}

// updateSet maps present fields to columns (TS: `if (x !== undefined) update.x = ...`).
func (f employeeFields) updateSet() map[string]any {
	set := map[string]any{}
	if f.Prefix != nil {
		set["prefix"] = normalizePrefix(*f.Prefix)
	}
	if f.Gender != nil {
		set["gender"] = normalizeGender(*f.Gender)
	}
	for col, v := range map[string]*string{
		"first_name": f.FirstName, "last_name": f.LastName, "employee_id": f.EmpID, "thai_id": f.ThaiID,
		"passport_no": f.PassportNo, "department": f.Department, "position": f.Position,
	} {
		if v != nil {
			set[col] = *v
		}
	}
	if f.Salary != nil {
		set["salary"] = parseSalary(f.Salary)
	}
	if f.EmploymentDate != nil {
		set["employment_date"] = format.ParseDate(*f.EmploymentDate)
	}
	if f.ResignationDate != nil {
		set["resignation_date"] = format.ParseDate(*f.ResignationDate)
	}
	return set
}

// createUserWithEmployee inserts the user and, when withEmployee, its profile in one transaction.
func (d *Deps) createUserWithEmployee(r *http.Request, email, hash, role string, in employeeInput, withEmployee bool) (string, error) {
	var userID string
	err := d.Store.WithTx(r.Context(), func(tx *store.Store) error {
		id, err := tx.CreateUser(r.Context(), store.NewUser{Email: email, PasswordHash: hash, Role: role})
		if err != nil {
			return err
		}
		userID = id
		if withEmployee {
			_, err = tx.CreateEmployee(r.Context(), in.toNew(id))
		}
		return err
	})
	return userID, err
}

func (d *Deps) listUsers(w http.ResponseWriter, r *http.Request) {
	list, err := d.Store.ListUsersWithEmployee(r.Context(), r.URL.Query().Get("role"))
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

func (d *Deps) loadUser(w http.ResponseWriter, r *http.Request) (*store.User, bool) {
	u, err := d.Store.GetUserByID(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusNotFound, "User not found")
		return nil, false
	}
	if err != nil {
		d.dbError(w, r, err)
		return nil, false
	}
	return u, true
}

type createUserBody struct {
	Email string `json:"email"`
	Role  string `json:"role"`
	employeeFields
}

func (d *Deps) createUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	var b createUserBody
	if err := httpapi.DecodeJSON(r, &b); err != nil {
		invalid(w, "Invalid payload", map[string]string{"body": err.Error()})
		return
	}
	errs := map[string]string{}
	if !validEmail(b.Email) {
		errs["email"] = "Invalid email"
	}
	if !slices.Contains([]string{auth.RoleEmployee, auth.RoleGeneralAdmin, auth.RoleSuperAdmin}, b.Role) {
		errs["role"] = "Invalid enum value"
	}
	if len(errs) > 0 {
		invalid(w, "Invalid payload", errs)
		return
	}
	if b.Role == auth.RoleSuperAdmin {
		httpapi.Error(w, http.StatusForbidden, "Forbidden: Super Admins must be created via direct database access")
		return
	}
	if c.Role == auth.RoleGeneralAdmin && b.Role != auth.RoleEmployee {
		httpapi.Error(w, http.StatusForbidden, "Forbidden: General Admins can only create Employees")
		return
	}
	exists, err := d.Store.EmailExists(ctx, b.Email)
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	if exists {
		httpapi.Error(w, http.StatusBadRequest, "User with this email already exists")
		return
	}

	in := b.employeeFields.input()
	pw := defaultPassword(firstNonEmpty(in.ThaiID, in.PassportNo))
	hash, err := auth.HashPassword(pw)
	if err != nil {
		d.internal(w, err)
		return
	}
	userID, err := d.createUserWithEmployee(r, b.Email, hash, b.Role, in, b.Role == auth.RoleEmployee || in.EmpID != "")
	if store.IsUniqueViolation(err) {
		httpapi.Error(w, http.StatusConflict, "A user or employee with these details already exists")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "USER_CREATED", userID, map[string]string{"role": b.Role})
	httpapi.WriteJSON(w, http.StatusCreated, map[string]string{
		"message": "User created successfully", "userId": userID, "defaultPassword": pw,
	})
}

type updateUserBody struct {
	Email *string `json:"email,omitempty"`
	Role  *string `json:"role,omitempty"`
	employeeFields
}

func (d *Deps) updateUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	target, ok := d.loadUser(w, r)
	if !ok {
		return
	}
	if c.Role == auth.RoleGeneralAdmin && target.Role != auth.RoleEmployee {
		httpapi.Error(w, http.StatusForbidden, "Forbidden: General Admins can only edit Employee records")
		return
	}
	var b updateUserBody
	if err := httpapi.DecodeJSON(r, &b); err != nil {
		invalid(w, "Invalid payload", map[string]string{"body": err.Error()})
		return
	}
	errs := map[string]string{}
	if b.Email != nil && !validEmail(*b.Email) {
		errs["email"] = "Invalid email"
	}
	if b.Role != nil && *b.Role != auth.RoleEmployee && *b.Role != auth.RoleGeneralAdmin {
		errs["role"] = "Invalid enum value"
	}
	if len(errs) > 0 {
		invalid(w, "Invalid payload", errs)
		return
	}
	var email, role *string
	if deref(b.Email) != "" {
		email = b.Email
	}
	if b.Role != nil && c.Role == auth.RoleSuperAdmin { // only Super Admins can change roles
		role = b.Role
	}
	var updated *store.User
	err := d.Store.WithTx(ctx, func(tx *store.Store) error {
		u, err := tx.UpdateUser(ctx, target.ID, email, role)
		if err != nil {
			return err
		}
		updated = u
		return tx.UpdateEmployeeByUserID(ctx, target.ID, b.employeeFields.updateSet())
	})
	if store.IsUniqueViolation(err) {
		httpapi.Error(w, http.StatusConflict, "A user or employee with these details already exists")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "USER_UPDATED", target.ID, b)
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"message": "User updated successfully", "role": updated.Role})
}

func (d *Deps) deleteUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	target, ok := d.loadUser(w, r)
	if !ok {
		return
	}
	if target.Role == auth.RoleSuperAdmin {
		httpapi.Error(w, http.StatusForbidden, "Forbidden: Super Admins can only be deleted via direct database access")
		return
	}
	if c.Role == auth.RoleGeneralAdmin && target.Role != auth.RoleEmployee {
		httpapi.Error(w, http.StatusForbidden, "Forbidden: General Admins can only delete Employee accounts")
		return
	}
	if target.ID == c.UserID {
		httpapi.Error(w, http.StatusBadRequest, "Self-deletion is not permitted")
		return
	}
	err := d.Store.WithTx(ctx, func(tx *store.Store) error {
		if err := tx.DeleteEmployeeByUserID(ctx, target.ID); err != nil {
			return err
		}
		return tx.DeleteUser(ctx, target.ID)
	})
	if store.IsForeignKeyViolation(err) {
		httpapi.Error(w, http.StatusConflict, "User has document requests or service charges; remove those first")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "USER_DELETED", target.ID, nil)
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"message": "User deleted successfully from database"})
}

func (d *Deps) resetPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	target, ok := d.loadUser(w, r)
	if !ok {
		return
	}
	if c.Role == auth.RoleGeneralAdmin && target.Role != auth.RoleEmployee {
		httpapi.Error(w, http.StatusForbidden, "Forbidden: General Admins can only reset Employee passwords")
		return
	}
	emp, err := d.Store.GetEmployeeByUserID(ctx, target.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		d.dbError(w, r, err)
		return
	}
	src := ""
	if emp != nil {
		src = firstNonEmpty(deref(emp.ThaiID), deref(emp.PassportNo))
	}
	pw := defaultPassword(src)
	hash, err := auth.HashPassword(pw)
	if err != nil {
		d.internal(w, err)
		return
	}
	if err := d.Store.ResetPassword(ctx, target.ID, hash); err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "PASSWORD_RESET", target.ID, map[string]string{"targetRole": target.Role})
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"message": "Password reset successfully", "defaultPassword": pw})
}

type importResult struct {
	Email  string `json:"email"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

func (d *Deps) bulkImport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	var rows []map[string]json.RawMessage
	if err := httpapi.DecodeJSON(r, &rows); err != nil || len(rows) == 0 {
		httpapi.Error(w, http.StatusBadRequest, "No employee data provided")
		return
	}
	results := make([]importResult, 0, len(rows))
	var created, skipped, failed int
	for _, row := range rows {
		email := strings.TrimSpace(rowStr(row, "email"))
		if email == "" {
			results = append(results, importResult{Email: "(missing)", Status: "skipped", Error: "No email"})
			skipped++
			continue
		}
		exists, err := d.Store.EmailExists(ctx, email)
		if err != nil {
			d.Log.Error("bulk import: email check", "err", err)
			results = append(results, importResult{Email: email, Status: "error", Error: "Database error"})
			failed++
			continue
		}
		if exists {
			results = append(results, importResult{Email: email, Status: "skipped", Error: "Email already exists"})
			skipped++
			continue
		}
		trim := func(k string) string { return strings.TrimSpace(rowStr(row, k)) }
		in := employeeInput{
			EmpID: trim("emp_id"), Prefix: rowStr(row, "prefix"), FirstName: trim("first_name"), LastName: trim("last_name"),
			Gender: rowStr(row, "gender"), ThaiID: trim("thai_id"), PassportNo: trim("passport_no"),
			Department: trim("department"), Position: trim("position"),
			EmploymentDate: rowStr(row, "employment_date"), ResignationDate: rowStr(row, "resignation_date"),
			Salary: parseSalaryString(rowStr(row, "salary")),
		}
		pw := defaultPassword(firstNonEmpty(rowStr(row, "thai_id"), rowStr(row, "passport_no")))
		hash, err := auth.HashPassword(pw)
		if err == nil {
			_, err = d.createUserWithEmployee(r, email, hash, auth.RoleEmployee, in, true)
		}
		switch {
		case err == nil:
			results = append(results, importResult{Email: email, Status: "created"})
			created++
		case store.IsUniqueViolation(err):
			results = append(results, importResult{Email: email, Status: "error", Error: "Duplicate email or employee ID"})
			failed++
		default:
			d.Log.Error("bulk import: create", "email", email, "err", err)
			results = append(results, importResult{Email: email, Status: "error", Error: "Database error"})
			failed++
		}
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "BULK_IMPORT", "", map[string]int{"created": created, "failed": failed, "skipped": skipped})
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"message": fmt.Sprintf("Import complete: %d created, %d skipped, %d failed", created, skipped, failed),
		"results": results,
	})
}
```

- [ ] **Step 5: Run tests**

Run: `go test -p 1 ./internal/handlers/ -v`
Expected: PASS

- [ ] **Step 6: Commit**

```powershell
git add backend-go/internal/handlers
git commit -m "feat(backend-go): add admin user management endpoints" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 14: Admin service charge endpoints

**Files:**
- Create: `backend-go/internal/handlers/admin_service_charges.go`, `backend-go/internal/handlers/admin_service_charges_test.go`
- Modify: `backend-go/internal/handlers/router.go`

**Interfaces:**
- Consumes: store service charges, `format.Number`, `jsonNumber`
- Produces: `(d *Deps) adminServiceChargeRoutes(r chi.Router)`

- [ ] **Step 1: Write failing tests**

`backend-go/internal/handlers/admin_service_charges_test.go`:
```go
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
```

- [ ] **Step 2: Register routes**

In `backend-go/internal/handlers/router.go` replace:
```go
		// Admin route groups added by later tasks go below this line.
```
with:
```go
		d.adminServiceChargeRoutes(r)
```

- [ ] **Step 3: Run to verify failure**

Run: `go test -p 1 ./internal/handlers/`
Expected: FAIL, `d.adminServiceChargeRoutes undefined`

- [ ] **Step 4: Implement**

`backend-go/internal/handlers/admin_service_charges.go`:
```go
package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/format"
	"certiflow/backend/internal/httpapi"
	"certiflow/backend/internal/store"
)

func (d *Deps) adminServiceChargeRoutes(r chi.Router) {
	r.Get("/service-charges", d.listServiceCharges)
	r.Post("/service-charges", d.createServiceCharge)
	r.Post("/service-charges/distribute", d.distributeServiceCharges)
	r.Patch("/service-charges/{id}", d.updateServiceCharge)
	r.Delete("/service-charges/{id}", d.deleteServiceCharge)
}

func (d *Deps) listServiceCharges(w http.ResponseWriter, r *http.Request) {
	list, err := d.Store.ListServiceChargesWithEmployee(r.Context())
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

func (d *Deps) createServiceCharge(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	var b struct {
		EmployeeID string          `json:"employee_id"`
		Month      *int            `json:"month"`
		Year       *int            `json:"year"`
		Amount     json.RawMessage `json:"amount"`
	}
	if err := httpapi.DecodeJSON(r, &b); err != nil {
		invalid(w, "Invalid payload", map[string]string{"body": err.Error()})
		return
	}
	errs := map[string]string{}
	if _, err := uuid.Parse(b.EmployeeID); err != nil {
		errs["employee_id"] = "Invalid uuid"
	}
	if b.Month == nil || *b.Month < 1 || *b.Month > 12 {
		errs["month"] = "Expected integer 1-12"
	}
	if b.Year == nil || *b.Year < 2000 || *b.Year > 2100 {
		errs["year"] = "Expected integer 2000-2100"
	}
	amount, ok := jsonNumber(b.Amount)
	if !ok {
		errs["amount"] = "Expected string or number"
	}
	if len(errs) > 0 {
		invalid(w, "Invalid payload", errs)
		return
	}
	exists, err := d.Store.ServiceChargeExists(ctx, b.EmployeeID, *b.Month, *b.Year)
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	if exists {
		httpapi.Error(w, http.StatusBadRequest, "A service charge for this employee/month/year already exists")
		return
	}
	id, err := d.Store.CreateServiceCharge(ctx, b.EmployeeID, *b.Month, *b.Year, amount)
	if store.IsForeignKeyViolation(err) {
		httpapi.Error(w, http.StatusBadRequest, "Employee not found")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	sc, err := d.Store.GetServiceChargeWithEmployee(ctx, id)
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "SERVICE_CHARGE_CREATED", id, map[string]any{
		"employee_id": b.EmployeeID, "month": *b.Month, "year": *b.Year, "amount": amount,
	})
	httpapi.WriteJSON(w, http.StatusCreated, sc)
}

func (d *Deps) updateServiceCharge(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	var b struct {
		Amount json.RawMessage `json:"amount"`
	}
	_ = httpapi.DecodeJSON(r, &b)
	amount, ok := jsonNumber(b.Amount)
	if !ok || amount < 0 {
		httpapi.Error(w, http.StatusBadRequest, "Invalid amount")
		return
	}
	id := chi.URLParam(r, "id")
	err := d.Store.UpdateServiceChargeAmount(ctx, id, amount)
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusNotFound, "Service charge not found")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	sc, err := d.Store.GetServiceChargeWithEmployee(ctx, id)
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "SERVICE_CHARGE_UPDATED", id, map[string]float64{"amount": amount})
	httpapi.WriteJSON(w, http.StatusOK, sc)
}

// distributeServiceCharges gives every active employee total_pool for month/year.
// total_pool is the per-employee amount (TS comment), replacing existing rows for that period.
func (d *Deps) distributeServiceCharges(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	var b map[string]json.RawMessage
	_ = httpapi.DecodeJSON(r, &b)
	month, okM := jsonNumber(b["month"])
	year, okY := jsonNumber(b["year"])
	pool, okP := jsonNumber(b["total_pool"])
	if !okM || !okY || !okP || month != math.Trunc(month) || year != math.Trunc(year) ||
		month < 1 || month > 12 || year < 2000 || year > 2100 || pool <= 0 {
		httpapi.Error(w, http.StatusBadRequest, "Invalid payload: month, year, total_pool required")
		return
	}
	ids, err := d.Store.ListActiveEmployeeIDs(ctx)
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	if len(ids) == 0 {
		httpapi.Error(w, http.StatusBadRequest, "No active employees found")
		return
	}
	per := math.Round(pool*100) / 100
	if err := d.Store.ReplaceServiceChargesForPeriod(ctx, int(month), int(year), ids, per); err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "SERVICE_CHARGE_DISTRIBUTED", "", map[string]any{
		"month": int(month), "year": int(year), "total_pool": pool, "per_employee": per, "employee_count": len(ids),
	})
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"message":        fmt.Sprintf("Distributed THB %s across %d employees", format.Number(pool), len(ids)),
		"per_employee":   per,
		"employee_count": len(ids),
		"month":          int(month),
		"year":           int(year),
	})
}

func (d *Deps) deleteServiceCharge(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	id := chi.URLParam(r, "id")
	if err := d.Store.DeleteServiceCharge(ctx, id); err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "SERVICE_CHARGE_DELETED", id, nil)
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"message": "Service charge deleted"})
}
```

- [ ] **Step 5: Run the whole suite**

Run: `go vet ./... ; go test -p 1 ./...`
Expected: `go vet` clean; all packages PASS

- [ ] **Step 6: Commit**

```powershell
git add backend-go/internal/handlers
git commit -m "feat(backend-go): add admin service charge endpoints" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 15: Server entrypoint and seed command

**Files:**
- Create: `backend-go/cmd/server/main.go`, `backend-go/cmd/seed/main.go`

**Interfaces:**
- Consumes: everything above
- Produces: binaries `server` (flag `-healthcheck`) and `seed`

- [ ] **Step 1: Write the server**

`backend-go/cmd/server/main.go`:
```go
// Command server runs the CertiFlow API.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"certiflow/backend/internal/audit"
	"certiflow/backend/internal/config"
	"certiflow/backend/internal/generator"
	"certiflow/backend/internal/handlers"
	"certiflow/backend/internal/jobs"
	"certiflow/backend/internal/storage"
	"certiflow/backend/internal/store"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "probe /health on $PORT and exit 0/1 (Docker HEALTHCHECK)")
	flag.Parse()
	if *healthcheck {
		os.Exit(probe())
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func probe() int {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3001"
	}
	c := http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + port + "/health")
	if err != nil {
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func run(log *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	objects := storage.New(cfg.SupabaseURL, cfg.SupabaseServiceRoleKey, &http.Client{Timeout: 30 * time.Second})
	runner := jobs.NewRunner(cfg.DocgenConcurrency, 100, 60*time.Second, log)
	h := handlers.NewRouter(&handlers.Deps{
		Config:    cfg,
		Store:     st,
		Audit:     audit.New(st, log),
		Generator: generator.New(st, objects, log),
		Jobs:      runner,
		Objects:   objects,
		Log:       log,
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      90 * time.Second, // bulk import of a few hundred rows
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "port", cfg.Port, "env", cfg.Env)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("http shutdown", "err", err)
	}
	if err := runner.Shutdown(shutdownCtx); err != nil {
		log.Error("background jobs did not finish", "err", err)
	}
	return nil
}
```

- [ ] **Step 2: Write the seed command**

`backend-go/cmd/seed/main.go`:
```go
// Command seed upserts the three demo users (password admin123), like prisma/seed.ts.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/google/uuid"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "seed failed:", err)
		os.Exit(1)
	}
}

func run() error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, url)
	if err != nil {
		return err
	}
	defer st.Close()

	hash, err := auth.HashPassword("admin123")
	if err != nil {
		return err
	}
	users := []struct{ email, role string }{
		{"super@certiflow.com", "SUPER_ADMIN"},
		{"admin@certiflow.com", "GENERAL_ADMIN"},
		{"somchai@certiflow.com", "EMPLOYEE"},
	}
	ids := map[string]string{}
	for _, u := range users {
		var id string
		err := st.Pool().QueryRow(ctx, `INSERT INTO "User" (id, email, password, role, must_change_password, updated_at)
			VALUES ($1, $2, $3, $4::"Role", false, (now() AT TIME ZONE 'UTC'))
			ON CONFLICT (email) DO UPDATE SET password = EXCLUDED.password, updated_at = EXCLUDED.updated_at
			RETURNING id`, uuid.NewString(), u.email, hash, u.role).Scan(&id)
		if err != nil {
			return fmt.Errorf("upsert %s: %w", u.email, err)
		}
		ids[u.email] = id
		fmt.Printf("user %-24s %-14s %s\n", u.email, u.role, id)
	}
	_, err = st.Pool().Exec(ctx, `INSERT INTO "Employee" (id, employee_id, first_name, last_name, department, position, user_id, updated_at)
		VALUES ($1, 'EMP-10293', 'Somchai', 'Jaidee', 'Engineering', 'Software Developer', $2, (now() AT TIME ZONE 'UTC'))
		ON CONFLICT (user_id) DO NOTHING`, uuid.NewString(), ids["somchai@certiflow.com"])
	if err != nil {
		return fmt.Errorf("seed employee: %w", err)
	}
	fmt.Println("seeding finished")
	return nil
}
```

- [ ] **Step 3: Build both binaries**

Run: `go build ./... ; go vet ./...`
Expected: no output (success)

- [ ] **Step 4: Smoke test against the test database**

The `SUPABASE_*` values below are dummies. Storage calls will fail and get logged, which is fine for this smoke test.
```powershell
$env:DATABASE_URL = $env:TEST_DATABASE_URL
go test -p 1 ./internal/store/ -run TestUsersCRUD   # ensures the schema exists
go run ./cmd/seed
go run ./cmd/seed   # second run must also succeed (idempotent)
$env:SUPABASE_URL = "http://127.0.0.1:9"; $env:SUPABASE_SERVICE_ROLE_KEY = "dummy"; $env:JWT_SECRET = "dev-secret"; $env:PORT = "3001"
$server = Start-Process go -ArgumentList "run","./cmd/server" -PassThru -NoNewWindow
Start-Sleep 5
Invoke-RestMethod http://localhost:3001/health
Invoke-RestMethod -Method Post -Uri http://localhost:3001/api/auth/login -ContentType "application/json" -Body '{"email":"somchai@certiflow.com","password":"admin123"}'
go run ./cmd/server -healthcheck; "healthcheck exit=$LASTEXITCODE"
Stop-Process -Id $server.Id; Get-Process server -ErrorAction SilentlyContinue | Stop-Process
```
Expected: health JSON with `"status":"ok"`. Login returns `success: True` with `user.name = Somchai Jaidee`. `healthcheck exit=0`.

- [ ] **Step 5: Commit**

```powershell
git add backend-go/cmd
git commit -m "feat(backend-go): add server entrypoint with graceful shutdown and seed command" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

---

### Task 16: Docker image, compose and deployment docs

**Files:**
- Create: `backend-go/Dockerfile`, `backend-go/.dockerignore`, `backend-go/README.md`
- Modify: `docker-compose.yml`, `backend/.env.docker.example`, `DEPLOYMENT.md`

**Interfaces:**
- Consumes: `cmd/server`, `cmd/seed`
- Produces: image with `/server` (entrypoint) and `/seed`, listening on 3001

- [ ] **Step 1: Dockerfile and ignore file**

`backend-go/Dockerfile`:
```dockerfile
# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/server ./cmd/server \
 && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/seed ./cmd/seed

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /server
COPY --from=build /out/seed /seed
ENV PORT=3001
EXPOSE 3001
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 CMD ["/server", "-healthcheck"]
ENTRYPOINT ["/server"]
```

`backend-go/.dockerignore`:
```
.git
*.md
docker-compose.test.yml
scripts/
**/*_test.go
```

- [ ] **Step 2: Build the image**

Run: `docker build -t certiflow-backend-go .`
Then: `docker images certiflow-backend-go --format "{{.Size}}"`
Expected: build succeeds; size under 40MB.

- [ ] **Step 3: Update compose**

In `docker-compose.yml` (repo root) replace the whole `backend:` service block with:
```yaml
  migrate:
    image: node:20-alpine
    working_dir: /app
    env_file:
      - ./backend/.env.docker
    volumes:
      - ./backend:/app
      - migrate_node_modules:/app/node_modules
    command: sh -c "apk add --no-cache openssl >/dev/null && npm ci --no-audit --no-fund && npx prisma migrate deploy"
    depends_on:
      db:
        condition: service_healthy

  backend:
    build:
      context: ./backend-go
      dockerfile: Dockerfile
    container_name: certiflow_backend
    restart: always
    env_file:
      - ./backend/.env.docker
    ports:
      - "3001:3001"
    depends_on:
      migrate:
        condition: service_completed_successfully
```
and replace the `volumes:` block at the bottom with:
```yaml
volumes:
  postgres_data:
  migrate_node_modules:
```

- [ ] **Step 4: Update the env example**

In `backend/.env.docker.example` replace:
```
DATABASE_URL="postgresql://postgres:CHANGE_ME_TO_STRONG_PASSWORD@db:5432/certiflow"
```
with:
```
DATABASE_URL="postgresql://postgres:CHANGE_ME_TO_STRONG_PASSWORD@db:5432/certiflow"
# Prisma migrations use DIRECT_URL; locally it is the same database.
DIRECT_URL="postgresql://postgres:CHANGE_ME_TO_STRONG_PASSWORD@db:5432/certiflow"

# Supabase Storage (generated PDFs). Dashboard -> Project Settings -> API.
SUPABASE_URL="https://your-project-ref.supabase.co"
SUPABASE_SERVICE_ROLE_KEY="CHANGE_ME"
```

- [ ] **Step 5: Verify compose end to end**

```powershell
Set-Location ..
Copy-Item backend\.env.docker.example backend\.env.docker   # only if backend\.env.docker does not exist yet; then edit secrets
docker compose up -d --build db migrate backend
docker compose logs migrate --tail 20
docker compose run --rm --entrypoint /seed backend
Invoke-RestMethod http://localhost:3001/health
docker compose ps backend
Set-Location backend-go
```
Expected: `migrate` logs `All migrations have been successfully applied` (or "No pending migrations"), seed prints 3 users, health returns ok, and `docker compose ps` shows backend `healthy` after about 30s. If `backend/.env.docker` already existed, do not overwrite it. Add the three new keys by hand instead.

- [ ] **Step 6: Write `backend-go/README.md`**

```markdown
# CertiFlow backend (Go)

Go replacement for `../backend` (TypeScript/Hono). Same HTTP API; see
`../docs/superpowers/specs/2026-11-30-go-backend-design.md`.

## Run locally

    $env:DATABASE_URL = "postgres://..."      # Supabase pooler URL is fine (?pgbouncer=true is stripped)
    $env:SUPABASE_URL = "https://<ref>.supabase.co"
    $env:SUPABASE_SERVICE_ROLE_KEY = "..."
    $env:JWT_SECRET = "..."                   # same secret as the TS backend
    go run ./cmd/server

Optional: `FRONTEND_URL` (comma-separated CORS origins), `PORT` (3001), `NODE_ENV`
(`production` = Secure/SameSite=None cookie), `DOCGEN_CONCURRENCY` (4).

## Schema

Migrations stay in `../backend/prisma/migrations`. Apply them with `npx prisma migrate deploy` from `../backend`.
Seed demo users: `go run ./cmd/seed` (or `/seed` in the image).

## Tests

    docker compose -f docker-compose.test.yml up -d
    docker compose -f docker-compose.test.yml exec testdb createdb -U postgres certiflow_shadow
    $env:TEST_DATABASE_URL = "postgres://postgres:postgres@localhost:55432/certiflow_test?sslmode=disable"
    go test -p 1 ./...

Without `TEST_DATABASE_URL`, the database tests are skipped.
```

- [ ] **Step 7: Add the deployment section**

In `DEPLOYMENT.md`, insert directly after the first `---` line (below the "Architecture" line):
```markdown
## Go backend (Docker / Dokploy) — current

The Go backend in `backend-go/` replaces the TypeScript Worker. It is one container on port 3001.

1. **Check the migration history first.** In the Supabase SQL editor run
   `select migration_name from _prisma_migrations order by 1;`.
   - If the table does not exist (the DB was built from `supabase-setup.sql`), baseline the six
     existing migrations once, from `backend/` with `DIRECT_URL` set:
     `npx prisma migrate resolve --applied 20260512150314_init` (repeat for each of the six folder
     names up to `20260727155200_request_status_pickup_flow`).
2. Apply new migrations: from `backend/`, `npx prisma migrate deploy`. This adds
   `20261130000000_visa_dates_nullable` and `20261130000100_request_id_sequence`. Both are additive and safe
   while the TS backend is still running.
3. Build `backend-go/Dockerfile` (Dokploy: build path `backend-go`, Dockerfile `Dockerfile`).
4. Environment:

   | Variable | Value |
   |---|---|
   | `DATABASE_URL` | Supabase pooler URL (port 6543). `?pgbouncer=true` is accepted. |
   | `SUPABASE_URL` | `https://<ref>.supabase.co` |
   | `SUPABASE_SERVICE_ROLE_KEY` | service role key (secret) |
   | `JWT_SECRET` | **same value as the TS backend**, so sessions survive the switch |
   | `FRONTEND_URL` | frontend origin(s), comma-separated |
   | `NODE_ENV` | `production` |

5. Point the frontend's `VITE_API_URL` at the new URL and redeploy the frontend.

> [!WARNING]
> After a user logs in through the Go backend, their password hash is upgraded to bcrypt,
> and the TS backend can no longer verify it. Rolling back to TS means admins must reset those users' passwords.

The sections below describe the previous TypeScript/Cloudflare Workers setup (legacy).

---
```

- [ ] **Step 8: Commit**

```powershell
Set-Location ..
git add backend-go/Dockerfile backend-go/.dockerignore backend-go/README.md docker-compose.yml backend/.env.docker.example DEPLOYMENT.md
git commit -m "build: run Go backend in Docker with Prisma migrate step" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
Set-Location backend-go
```

---

### Task 17: Parity tool and side-by-side verification

**Files:**
- Create: `backend-go/scripts/parity/main.go`, `backend-go/scripts/parity/normalize_test.go`

**Interfaces:**
- Produces: `go run ./scripts/parity -base <url> -out <file>` records a scenario; `go run ./scripts/parity -compare a.json b.json` diffs two recordings (exit 1 on any difference)

- [ ] **Step 1: Write the failing normalize test**

`backend-go/scripts/parity/normalize_test.go`:
```go
package main

import (
	"reflect"
	"testing"
)

func TestNormalize(t *testing.T) {
	in := map[string]any{
		"id":         "3f1c2b8e-1d2a-4c3b-9e8f-0a1b2c3d4e5f",
		"created_at": "2026-11-30T09:00:00.123",
		"updated_at": "2026-11-30T09:00:00.123Z",
		"token":      "eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOiJ4In0.sig-_x",
		"file_url":   "https://x.supabase.co/storage/v1/object/sign/documents/a.pdf?token=abc",
		"request_id": "REQ-001",
		"list":       []any{"2026-01-01T00:00:00Z", 5.0},
	}
	want := map[string]any{
		"id": "<uuid>", "created_at": "<timestamp>", "updated_at": "<timestamp>", "token": "<jwt>",
		"file_url": "<signed-url>", "request_id": "REQ-001", "list": []any{"<timestamp>", 5.0},
	}
	if got := normalize(in); !reflect.DeepEqual(got, want) {
		t.Errorf("normalize = %#v", got)
	}
}
```

- [ ] **Step 2: Run to verify failure**

Run: `go test ./scripts/parity/`
Expected: FAIL, `undefined: normalize`

- [ ] **Step 3: Implement the tool**

`backend-go/scripts/parity/main.go`:
```go
// Command parity runs a fixed API scenario against a CertiFlow backend and records normalized
// responses, or compares two recordings. Run it against a freshly seeded database (prisma/seed.ts users).
//
//	go run ./scripts/parity -base http://localhost:8787 -out parity-ts.json
//	go run ./scripts/parity -base http://localhost:3001 -out parity-go.json
//	go run ./scripts/parity -compare parity-ts.json parity-go.json
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"strings"
	"time"
)

type Step struct {
	Name   string `json:"name"`
	Status int    `json:"status"`
	Body   any    `json:"body"`
}

func main() {
	base := flag.String("base", "", "backend base URL")
	out := flag.String("out", "", "file to write the recording to")
	compare := flag.Bool("compare", false, "compare two recordings given as arguments")
	flag.Parse()
	if *compare {
		if flag.NArg() != 2 {
			log.Fatal("usage: parity -compare a.json b.json")
		}
		os.Exit(compareFiles(flag.Arg(0), flag.Arg(1)))
	}
	if *base == "" || *out == "" {
		log.Fatal("usage: parity -base URL -out FILE")
	}
	steps := runScenario(strings.TrimRight(*base, "/"))
	b, _ := json.MarshalIndent(steps, "", "  ")
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("recorded %d steps to %s\n", len(steps), *out)
}

type client struct {
	base  string
	hc    *http.Client
	steps []Step
}

// call records the normalized response and returns the raw decoded body for id capture.
func (c *client) call(name, method, path, token string, body any) any {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rdr)
	if err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var v any
	if json.Unmarshal(raw, &v) != nil {
		v = string(raw)
	}
	c.steps = append(c.steps, Step{Name: name, Status: resp.StatusCode, Body: normalize(v)})
	return v
}

func str(v any, key string) string {
	m, _ := v.(map[string]any)
	s, _ := m[key].(string)
	return s
}

// employeeIDFor finds the Employee.id of email in a GET /api/admin/users response.
func employeeIDFor(users any, email string) string {
	list, _ := users.([]any)
	for _, u := range list {
		m, _ := u.(map[string]any)
		if m["email"] != email {
			continue
		}
		emp := m["Employee"]
		if arr, ok := emp.([]any); ok && len(arr) > 0 {
			emp = arr[0]
		}
		return str(emp, "id")
	}
	log.Fatalf("no employee for %s", email)
	return ""
}

func runScenario(base string) []Step {
	c := &client{base: base, hc: &http.Client{Timeout: 60 * time.Second}}
	login := func(name, email string) string {
		return str(c.call(name, "POST", "/api/auth/login", "", map[string]string{"email": email, "password": "admin123"}), "token")
	}

	c.call("login_bad_password", "POST", "/api/auth/login", "", map[string]string{"email": "super@certiflow.com", "password": "nope"})
	sup := login("login_super", "super@certiflow.com")
	adm := login("login_admin", "admin@certiflow.com")
	emp := login("login_employee", "somchai@certiflow.com")

	c.call("emp_list_empty", "GET", "/api/employee/requests", emp, nil)
	reqID := str(c.call("emp_create_salary", "POST", "/api/employee/requests", emp,
		map[string]any{"doc_type": "salary_cert", "doc_lang": "EN", "reason": "financial"}), "id")
	c.call("emp_create_salary_cooldown", "POST", "/api/employee/requests", emp,
		map[string]any{"doc_type": "salary_cert", "doc_lang": "EN", "reason": "financial"})
	c.call("emp_create_visa_missing", "POST", "/api/employee/requests", emp,
		map[string]any{"doc_type": "visa_letter", "doc_lang": "EN", "reason": "visa", "country_prefer_travel": "Japan"})
	c.call("emp_create_bad_type", "POST", "/api/employee/requests", emp,
		map[string]any{"doc_type": "nope", "doc_lang": "EN", "reason": "other"})
	time.Sleep(5 * time.Second) // let background generation finish

	c.call("admin_list_requests", "GET", "/api/admin/requests", adm, nil)
	c.call("admin_issue", "POST", "/api/admin/requests/"+reqID+"/issue", adm, nil)
	c.call("admin_issue_again", "POST", "/api/admin/requests/"+reqID+"/issue", adm, nil)
	c.call("admin_pickup", "POST", "/api/admin/requests/"+reqID+"/pickup", adm, nil)
	c.call("emp_download", "GET", "/api/employee/downloads/"+reqID, emp, nil)
	c.call("emp_on_admin_route", "GET", "/api/admin/users", emp, nil)

	newUser := str(c.call("admin_create_employee", "POST", "/api/admin/users", adm, map[string]any{
		"email": "parity.emp@certiflow.com", "role": "EMPLOYEE", "emp_id": "EMP-PARITY", "first_name": "Pari",
		"last_name": "Ty", "thai_id": "1234500000999", "salary": "30000",
	}), "userId")
	c.call("admin_create_duplicate", "POST", "/api/admin/users", adm, map[string]any{"email": "parity.emp@certiflow.com", "role": "EMPLOYEE"})
	c.call("ga_create_admin_forbidden", "POST", "/api/admin/users", adm, map[string]any{"email": "x@certiflow.com", "role": "GENERAL_ADMIN"})
	c.call("super_create_super_forbidden", "POST", "/api/admin/users", sup, map[string]any{"email": "y@certiflow.com", "role": "SUPER_ADMIN"})
	c.call("admin_patch_user", "PATCH", "/api/admin/users/"+newUser, adm, map[string]any{"first_name": "Parity"})
	c.call("admin_reset_password", "POST", "/api/admin/users/"+newUser+"/reset-password", adm, nil)
	users := c.call("admin_list_employees", "GET", "/api/admin/users?role=EMPLOYEE", adm, nil)
	somchai := employeeIDFor(users, "somchai@certiflow.com")

	scID := str(c.call("sc_create", "POST", "/api/admin/service-charges", adm,
		map[string]any{"employee_id": somchai, "month": 10, "year": 2026, "amount": "1500.50"}), "id")
	c.call("sc_create_duplicate", "POST", "/api/admin/service-charges", adm,
		map[string]any{"employee_id": somchai, "month": 10, "year": 2026, "amount": 1})
	c.call("sc_patch", "PATCH", "/api/admin/service-charges/"+scID, adm, map[string]any{"amount": 2000})
	c.call("sc_list", "GET", "/api/admin/service-charges", adm, nil)
	c.call("sc_distribute", "POST", "/api/admin/service-charges/distribute", adm, map[string]any{"month": 11, "year": 2026, "total_pool": 1000})
	c.call("sc_delete", "DELETE", "/api/admin/service-charges/"+scID, adm, nil)

	c.call("bulk_import", "POST", "/api/admin/employees/bulk", adm, []map[string]any{
		{"email": "parity.bulk@certiflow.com", "thai_id": "5555566666777", "first_name": "Bulk"},
		{"email": ""},
	})
	c.call("admin_delete_request", "DELETE", "/api/admin/requests/"+reqID, adm, nil)
	c.call("admin_delete_user", "DELETE", "/api/admin/users/"+newUser, adm, nil)
	c.call("change_password_short", "POST", "/api/auth/change-password", emp, map[string]string{"currentPassword": "admin123", "newPassword": "123"})
	c.call("logout", "POST", "/api/auth/logout", "", nil)
	return c.steps
}

var (
	uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	tsRe   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:?\d{2})?$`)
	jwtRe  = regexp.MustCompile(`^eyJ[\w-]*\.[\w-]*\.[\w-]*$`)
)

// normalize masks values that legitimately differ between runs.
func normalize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalize(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = normalize(x[i])
		}
		return out
	case string:
		switch {
		case uuidRe.MatchString(x):
			return "<uuid>"
		case tsRe.MatchString(x):
			return "<timestamp>"
		case jwtRe.MatchString(x):
			return "<jwt>"
		case strings.Contains(x, "token="):
			return "<signed-url>"
		}
	}
	return v
}

func load(path string) []Step {
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	var s []Step
	if err := json.Unmarshal(b, &s); err != nil {
		log.Fatalf("%s: %v", path, err)
	}
	return s
}

func compareFiles(a, b string) int {
	sa, sb := load(a), load(b)
	n := max(len(sa), len(sb))
	diffs := 0
	for i := 0; i < n; i++ {
		if i >= len(sa) || i >= len(sb) {
			fmt.Printf("step %d present in only one recording\n", i)
			diffs++
			continue
		}
		x, y := sa[i], sb[i]
		if x.Name == y.Name && x.Status == y.Status && reflect.DeepEqual(x.Body, y.Body) {
			continue
		}
		diffs++
		bx, _ := json.Marshal(x.Body)
		by, _ := json.Marshal(y.Body)
		fmt.Printf("--- %s\n  A %d %s\n  B %d %s\n", x.Name, x.Status, bx, y.Status, by)
	}
	fmt.Printf("%d of %d steps differ\n", diffs, n)
	if diffs > 0 {
		return 1
	}
	return 0
}
```

- [ ] **Step 4: Run the unit test**

Run: `go test ./scripts/parity/`
Expected: PASS

- [ ] **Step 5: Commit**

```powershell
git add backend-go/scripts
git commit -m "test(backend-go): add API parity recorder and comparer" -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```

- [ ] **Step 6: Side-by-side run (needs the user's staging Supabase project)**

**Stop and ask the user** for a staging Supabase project: URL, service role key, and both connection strings. **Never run this against the live demo database:** the scenario creates and deletes rows. Then:

1. Apply all migrations to staging (from `backend/`, with staging `DATABASE_URL`/`DIRECT_URL`): `npx prisma migrate deploy`.
2. Reset and seed with the TS seed, so both backends start from identical SHA-256 users:
   ```sql
   TRUNCATE "SystemAuditLog", "DocumentRequest", "ServiceCharge", "Employee", "User" CASCADE;
   SELECT setval('"DocumentRequest_request_no_seq"', 1, false);
   ```
   then `npx prisma db seed` from `backend/`.
3. Start TS: in `backend/` create `.dev.vars` with `SUPABASE_URL`, `SUPABASE_SERVICE_ROLE_KEY`, `JWT_SECRET`, then `npx wrangler dev` (port 8787).
   Record: `go run ./scripts/parity -base http://localhost:8787 -out $env:TEMP\parity-ts.json`. Stop wrangler.
4. Repeat step 2 (reset + TS seed).
5. Start Go with the staging env (`go run ./cmd/server`). Record: `go run ./scripts/parity -base http://localhost:3001 -out $env:TEMP\parity-go.json`.
6. Compare: `go run ./scripts/parity -compare $env:TEMP\parity-ts.json $env:TEMP\parity-go.json`

**Expected differences (all approved in the spec). Anything else is a bug to fix before rollout:**

| Step | TS | Go | Why |
|---|---|---|---|
| `admin_list_requests` | `status: WAITING_FOR_PICKUP` | `status: PENDING` | behavior change 2 |
| `admin_issue` | 400 "Cannot issue … WAITING_FOR_PICKUP" | 200 issued | behavior change 2 |
| `admin_reset_password` | `defaultPassword: admin123` | `defaultPassword: 000999` | behavior change 6 |
| `emp_create_bad_type` | zod-formatted `details` | `{"doc_type": "Invalid enum value"}` | validation detail shape (frontend ignores it) |

7. Visual PDF check: from the staging frontend (or the `file_url` values), download one salary certificate, one employment certificate and one visa letter from each backend. Compare them side by side. Text must match. Line breaks may move slightly.
8. Report the compare output and the PDF check to the user. The production rollout (DEPLOYMENT.md "Go backend" section) is the user's decision and action.

---

## Self-Review Notes

- Spec coverage: architecture (Tasks 1–15), config (1), API contract (10–14), data access + transactions (4, 5, 13, 14), document generation + storage + background jobs (6–9, 11), behavior changes 1–6 (3/10, 9/12, 4/5, 4, 5, 13), deploy (16), rollout and parity (16, 17), testing (every task + 17).
- Deliberate deviations from the spec's library table: no validator or decimal library (spec updated to match).
