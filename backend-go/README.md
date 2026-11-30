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

Migrations stay in `../backend/prisma/migrations`. Apply them with `npx --yes prisma@5.22.0 migrate deploy` from `../backend`.
Seed demo users: `go run ./cmd/seed` (in the image: `docker compose run --rm --entrypoint /seed backend`, prefixed with `MSYS_NO_PATHCONV=1` on Git Bash; plain `docker compose run backend /seed` would start a second server because the ENTRYPOINT is `/server`).

## Tests

    docker compose -f docker-compose.test.yml up -d
    docker compose -f docker-compose.test.yml exec testdb createdb -U postgres certiflow_shadow
    $env:TEST_DATABASE_URL = "postgres://postgres:postgres@localhost:55432/certiflow_test?sslmode=disable"
    go test -p 1 ./...

Without `TEST_DATABASE_URL`, the database tests are skipped.
