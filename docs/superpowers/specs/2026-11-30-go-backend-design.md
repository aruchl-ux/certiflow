# CertiFlow Backend Rewrite in Go — Design

Date: 2026-11-30
Status: Approved in chat, pending written-spec review

## Goal

Replace the TypeScript/Hono backend (`backend/`, Cloudflare Workers) with a Go backend
(`backend-go/`) deployed as a Docker container, for lower latency, lower memory, and
cheaper hosting. The frontend must keep working unchanged.

## Non-goals

- No new features. No changes to the frontend.
- No Cloudflare Workers support for the Go backend.
- No change to the database schema except one additive migration (request-id sequence).
- Login lockout (`failed_login_attempts`, `lockout_until`) stays unenforced, as today.
  `reset-password` still clears those columns.
- Thai text shaping in PDFs is not improved. Output must match today's `pdf-lib` rendering
  (current documents are English text; Thai names render glyph-by-glyph as today).

## Current system (baseline)

- Hono app, about 1.3k lines of TypeScript, 20 endpoints under `/api/auth`, `/api/employee`, `/api/admin`, plus `/health`.
- Runtime DB access goes through `supabase-js` (PostgREST) with the service role key. Prisma is used only for migrations and the seed.
- PDFs are built with `pdf-lib` plus the embedded Sarabun TTF, uploaded to the Supabase Storage
  bucket `documents` as `<request uuid>.pdf`, with a 3-day signed URL stored in `file_url`.
- Generation runs in the background via `executionCtx.waitUntil`.
- Audit trail goes to the `SystemAuditLog` table. Audit failures are swallowed.

## Architecture

```
backend-go/
  go.mod                     module certiflow/backend
  cmd/server/main.go         load config, open pgx pool, build router, graceful shutdown
  cmd/seed/main.go           port of prisma/seed.ts (3 users, upsert by email)
  internal/config/           env parsing + validation (fail fast on missing secrets)
  internal/httpapi/          chi router, CORS, secure headers, request log, JSON helpers, panic recovery
  internal/auth/             password hashing, JWT sign/verify, Authenticate + RequireRole middleware
  internal/handlers/         auth.go, employee.go, admin_requests.go, admin_users.go, admin_service_charges.go
  internal/store/            pgx queries: users.go, employees.go, requests.go, service_charges.go
  internal/docgen/           paragraphs.go (3 doc types), render.go (PDF), format.go, fonts/Sarabun-Regular.ttf (go:embed)
  internal/storage/          Supabase Storage REST client: EnsureBucket, Upload, SignURL, Remove
  internal/audit/            Log(ctx, actor, role, action, targetID, details), never fails the request
  internal/jobs/             bounded background runner for document generation
  Dockerfile
```

Each package has one job and depends only on packages below it:
handlers → store, auth, docgen, storage, audit, jobs. docgen is pure (data in, bytes out) and has no DB or network access.

### Libraries

| Concern | Library |
|---|---|
| Router | `github.com/go-chi/chi/v5`, `github.com/go-chi/cors` |
| Postgres | `github.com/jackc/pgx/v5` (pgxpool) |
| JWT | `github.com/golang-jwt/jwt/v5` (HS256) |
| Passwords | `golang.org/x/crypto/bcrypt` |
| PDF | `github.com/go-pdf/fpdf` (UTF-8 TTF via `AddUTF8FontFromBytes`) |
| UUID | `github.com/google/uuid` |

Validation is hand-written per handler (small bodies; avoids reflection tags). `salary` and
`amount` are read as `float8` and held as `float64`. Values are `DECIMAL(10,2)`, so this is
exact for display, and it serializes as a JSON number like PostgREST does.

Shared helpers live in `internal/format` (date parsing, US long date, money/number formatting).
Generation orchestration lives in `internal/generator` (DB + storage + docgen). `internal/docgen`
stays pure.

## Configuration

| Env var | Required | Notes |
|---|---|---|
| `DATABASE_URL` | yes | Supabase pooler (6543) or direct. Pool is configured with `QueryExecModeSimpleProtocol` so it works behind PgBouncer transaction mode. |
| `SUPABASE_URL` | yes | For Storage REST only |
| `SUPABASE_SERVICE_ROLE_KEY` | yes | For Storage REST only |
| `JWT_SECRET` | yes | Same secret as the TS backend, so existing tokens stay valid during cut-over |
| `FRONTEND_URL` | no | Comma-separated CORS origins, default `http://localhost:5173` |
| `NODE_ENV` | no | `production` → cookie `Secure` + `SameSite=None`; otherwise `Lax`. Name kept for parity with existing env files. |
| `PORT` | no | Default `3001` |
| `DOCGEN_CONCURRENCY` | no | Default `4` |

## API contract (parity)

The Go server uses the same paths, methods, status codes, JSON keys, and error strings as the TS
backend. Exceptions are listed under "Behavior changes". Endpoints:

**Auth**: `POST /api/auth/login`, `POST /api/auth/change-password` (auth), `POST /api/auth/logout`

**Employee** (auth): `GET /api/employee/requests`, `POST /api/employee/requests`,
`GET /api/employee/downloads/{requestId}`

**Admin** (auth + role `SUPER_ADMIN`|`GENERAL_ADMIN`):
`GET /users?role=`, `POST /users`, `PATCH /users/{id}`, `DELETE /users/{id}`,
`POST /users/{id}/reset-password`, `POST /employees/bulk`,
`GET /requests`, `POST /requests/{id}/trigger`, `POST /requests/{id}/issue`,
`POST /requests/{id}/pickup`, `DELETE /requests/{id}`,
`GET /service-charges`, `POST /service-charges`, `PATCH /service-charges/{id}`,
`POST /service-charges/distribute`, `DELETE /service-charges/{id}`

**Health**: `GET /health` → `{status:"ok", service:"certiflow-backend-go", timestamp}`

Shape rules:
- Row JSON uses DB column names (snake_case), exactly as PostgREST returns them today.
- Embedded relations use the key `Employee`:
  - `GET /admin/users` returns an `Employee` object or `null` (one-to-one).
  - `GET /admin/requests` returns an `Employee` object.
  - Service charges return `Employee` with `{id, employee_id, first_name, last_name, department}`.
  The frontend already accepts an object or an array here.
- `GET /admin/users` selects only `id, email, role, created_at, Employee`. It must never return `password`.
- Numeric columns (`salary`, `amount`) are JSON numbers. Timestamps are RFC 3339 UTC strings
  with `Z`. PostgREST currently omits the `Z` on `timestamp(3)` columns, so browsers misread
  them as local time. With the `Z`, Thai users see correct local times. This is an expected parity diff.
- 500s caused by database errors return `{error:"Database error"}`, and the real error is logged.
  Today raw PostgREST messages leak to the client.
- Unique/foreign-key violations return 409 with a readable message instead of 500.
- Validation errors: 400 with `{error, details}` for zod-validated routes, and
  `{success:false, message:"Validation failed", errors}` for login. Same top-level keys as today.
  `details`/`errors` content may differ in shape (the frontend does not read it).
- Unhandled errors: 500 `{success:false, message:"Internal Server Error"}`. The message is the real one when `NODE_ENV=development`.
- Auth: token comes from the `token` cookie, or else `Authorization: Bearer`. 401 means missing token, 403 means invalid token.
  The JWT payload is `{userId, role, employeeId, empId, name, mustChangePassword, iat, exp}`, valid for 8h.

Middleware: request log line per request, secure headers matching `hono/secure-headers`
defaults (X-Content-Type-Options, X-Frame-Options SAMEORIGIN, Referrer-Policy no-referrer,
Strict-Transport-Security, and so on), and CORS with credentials for the configured origins.

## Data access

- All queries are hand-written SQL in `internal/store` with quoted Prisma table names
  (`"User"`, `"Employee"`, `"DocumentRequest"`, `"ServiceCharge"`, `"SystemAuditLog"`).
- Enum columns are cast to and from text (`role::text`, `$1::"Role"`).
- These multi-step writes run in one transaction. Today they are separate calls with manual rollback:
  - create user + employee (`POST /users`, each row of `/employees/bulk`)
  - delete employee + user (`DELETE /users/{id}`)
  - delete + insert for `/service-charges/distribute`
- `updated_at` is set to `now()` on every write, as Prisma's `@updatedAt` would.
- The Prisma migrations remain the schema source of truth. Migrations run with
  `npx prisma migrate deploy` as a separate deploy step, not on container start.

## Document generation

- `docgen.Build(docType, Data) []Para` ports `buildSalaryCertParagraphs`,
  `buildEmpCertParagraphs`, and `buildVisaParagraphs` text verbatim, including the hard-coded
  signatory and the visa letter's fixed "since July 1, 2022".
- Data builders port these exactly:
  - `formatDate` uses US long form ("January 05, 2026", 2-digit day).
  - `toLocaleString` money format uses thousands separators and 2 decimals.
  - Pronouns: a prefix containing "mrs" or "ms" gives she/her, otherwise he/him.
  - `resolvePrefix`: `template_fields.prefix` wins.
  - The most recent service charge is ordered by year desc, then month desc.
- `docgen.Render([]Para) []byte`:
  - A4 595.28×841.89pt, margins 72pt, body 11pt, titles 15pt, line height 1.55×size.
  - Paragraph gap 0.9×size; blank paragraph = 1.4×11pt.
  - Greedy word wrap on spaces using font string width; centered lines when `center`.
  - Sarabun is embedded via `go:embed`.
- Pipeline (`generateDocument`):
  1. Load request + employee.
  2. Unsupported doc type: leave it as is (see behavior change 2).
  3. Load the latest service charge if the doc type needs one.
  4. Build and render the PDF.
  5. Ensure the bucket exists (ignore "already exists").
  6. Upload `<id>.pdf` with upsert.
  7. Create a signed URL (259200s).
  8. Update `file_url`, `expires_at` (+3 days), `service_charge_id`, `updated_at`.
- Background: `POST /employee/requests` submits the job to `internal/jobs`, a buffered
  worker pool of `DOCGEN_CONCURRENCY` workers. Jobs get a detached context with a 60s timeout.
  On failure the job logs the error and clears nothing; the status stays `PENDING`.
  On SIGTERM the server stops accepting requests, then drains running jobs (up to 30s) before exit.
- `POST /admin/requests/{id}/trigger` runs generation synchronously, as today, and returns 500 on failure.

### Storage client (Supabase Storage REST)

Uses `Authorization: Bearer <service role key>` and `apikey` headers.
- `POST /storage/v1/bucket` `{id:"documents", name:"documents", public:false}`
- `POST /storage/v1/object/documents/<file>` with `x-upsert: true`, `Content-Type: application/pdf`
- `POST /storage/v1/object/sign/documents/<file>` `{expiresIn:259200}`. The response
  `signedURL` is relative, so the stored URL is `SUPABASE_URL + "/storage/v1" + signedURL`, matching supabase-js.
- `DELETE /storage/v1/object/documents` `{prefixes:[<file>]}`. Errors are ignored, as today.

## Behavior changes (approved)

### 1. Password hashing: SHA-256 → bcrypt with transparent upgrade

Current stored hashes are unsalted SHA-256 hex. That is a security weakness: leaked hashes are
crackable at scale.
- Verify: if the stored value starts with `$2`, use `bcrypt.CompareHashAndPassword`.
  Otherwise compare the SHA-256 hex of the input in constant time (`subtle.ConstantTimeCompare`).
- On successful login with a legacy hash, re-hash with bcrypt (cost 10) and update `password`.
  The cost is 10, not 12, so bulk import of a few hundred rows stays within proxy timeouts (about 60ms per hash).
- Passwords longer than 72 bytes (the bcrypt limit) are rejected with 400.
  If the update fails, log it and still allow the login.
- All new hashes use bcrypt: change-password, reset-password, user create, bulk import, and the seed.
- Rollback note: once a user's hash is upgraded, the TS backend can no longer verify it.
  Cut-over is one-way per user (see the Rollout section).

### 2. Status flow: generation no longer advances status

Today `generateDocument` sets `WAITING_FOR_PICKUP` right after generation. `/issue` requires
`PENDING`, so HR can never issue an auto-generated request.

New behavior:
- Generation only sets `file_url`, `expires_at`, `service_charge_id` and `updated_at`. Status stays `PENDING`.
- Unsupported doc types are left `PENDING` with no file, for HR to handle manually.
- `/issue` moves `PENDING` → `WAITING_FOR_PICKUP`. `/pickup` moves `WAITING_FOR_PICKUP` → `DONE` (unchanged).
- `GET /employee/downloads/{id}` keeps its rule: 404 "Document not ready" while `PENDING` or there is no `file_url`.
  The employee gets the link once HR has issued it.

### 3. Request IDs from a sequence

`REQ-NNN` is currently `count(*) + 1`. It races under concurrent inserts (unique violation → 500),
and numbers come back after deletes.

New additive Prisma migration `<timestamp>_request_id_sequence/migration.sql`:
```sql
CREATE SEQUENCE IF NOT EXISTS "DocumentRequest_request_no_seq";
SELECT setval('"DocumentRequest_request_no_seq"',
  GREATEST(COALESCE((SELECT MAX(NULLIF(regexp_replace(request_id, '\D', '', 'g'), '')::bigint)
                     FROM "DocumentRequest"), 0), 1),
  (SELECT COUNT(*) > 0 FROM "DocumentRequest"));
```
The Go server pads to 3 digits below 1000 and uses the plain number from 1000 up (`lpad`
alone would truncate 1000 to `100`). The format is unchanged.
Verify during implementation: `prisma migrate diff --from-migrations ... --to-schema-datamodel ...`
must be empty after the new migrations are added.

### 4. Migration drift fix (found during planning)

Migration `20260513161921` adds `arrival_date`, `departure_date`, `last_travel_date` as
`NOT NULL`, but `schema.prisma` declares them optional, and the code inserts `NULL` for
non-visa requests. A database built from migrations (for example `supabase-setup.sql`) rejects every
non-visa request. New migration `<timestamp>_visa_dates_nullable` drops the three `NOT NULL`s.

### 5. Audit log ids (found during planning)

`SystemAuditLog.id` has no DB default (Prisma's `uuid()` runs client-side), and the TS logger
never sends one. So every audit insert fails silently today. The Go audit logger sends a UUID.

### 6. Reset-password default (found during planning)

TS reads `targetUser.Employee?.[0]`, but PostgREST returns a one-to-one embed as an object, so reset
always yields `admin123`. Go uses the employee's real `thai_id`/`passport_no` (last 6), the
same rule as user creation.

## Deploy

- `backend-go/Dockerfile`: `golang:1.26-alpine` builder (matches `go.mod`) with `CGO_ENABLED=0` and
  `-trimpath -ldflags "-s -w"`, copied into `gcr.io/distroless/static-debian12:nonroot`. Exposes 3001.
  `HEALTHCHECK` runs `/server -healthcheck`, because distroless has no curl.
- Live database: before the first `prisma migrate deploy`, check that `_prisma_migrations` exists.
  If the database was built from `supabase-setup.sql` without it, baseline the 6 existing migrations with
  `prisma migrate resolve --applied <name>` first.
- `docker-compose.yml`: the `backend` service builds `./backend-go`. A one-shot `migrate` service
  runs `prisma migrate deploy` from `./backend` before the backend starts. Seed is run on demand
  with `docker compose run --rm backend /seed` (the seed binary is shipped in the image).
- `DEPLOYMENT.md`: add a Docker/Dokploy section with the env var table above. The Cloudflare Workers section is marked legacy.
- The TS `backend/` stays in the repo until the parity check passes in the demo environment.
  Removing it is a separate follow-up.

## Rollout

1. Deploy Go next to TS against the same database, at a different URL. Run the parity suite.
2. Point the frontend's `VITE_API_URL` at Go and redeploy the frontend.
3. Keep TS deployed but unused for 1 week. After a user logs in through Go their hash becomes bcrypt,
   so rolling back to TS would lock those users out. If rollback is needed, admins reset
   affected passwords (reset uses `thai_id`/`passport_no`, last 6 digits).

## Testing

- **Unit** (`go test ./...`):
  - docgen golden tests: paragraph text for each doc type from fixed data, compared with expected
    strings taken from the TS builders.
  - Wrap and date/money formatting tests.
  - Password verify (legacy SHA-256 and bcrypt) plus the upgrade path.
  - JWT round-trip and expiry.
  - Role guard matrix (GENERAL_ADMIN vs SUPER_ADMIN on user create/edit/delete/reset).
  - `normalizePrefix`, `normalizeGender`, `parseDate`.
- **Integration**: handler tests with `httptest` against Postgres from docker-compose
  (migrations applied, seed loaded). Storage is replaced with a fake via an interface.
  Covers every endpoint: happy path plus main error branches (cooldown 429, forbidden 403,
  not found 404, invalid status 400).
- **Parity**: a script (`backend-go/scripts/parity`) runs one scripted request sequence against TS and Go
  on identical freshly-seeded databases. It compares status codes and JSON with ids, timestamps
  and signed URLs masked. Approved behavior changes 1–3 are listed as expected diffs.
- **Manual**: generate one of each doc type from both backends and compare the PDFs visually.

## Risks

- **PgBouncer transaction mode**: needs the simple protocol and no prepared-statement cache. Covered by config. Verify against the Supabase pooler.
- **fpdf text width vs pdf-lib**: small kerning differences can move wrap points. Accepted if visually equivalent. Golden tests check text, not layout.
- **Enum casting and Decimal JSON**: easy to get wrong. Covered by integration and parity tests.
