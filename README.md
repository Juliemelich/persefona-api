# Persefona API

Go REST API for Persefona. This phase provides only:

- `GET /health` (no authentication)
- staff authentication (login, refresh, logout, userinfo) using cookies
- an audit package foundation (model and validation only; no events, no table)
- a single migration creating the `staff` table

## Prerequisites

- Go 1.26.x
- Docker (local infrastructure)
- [golangci-lint](https://golangci-lint.run/) v2, [Air](https://github.com/air-verse/air), [golang-migrate](https://github.com/golang-migrate/migrate) (`brew install golang-migrate`)

## Local setup

```bash
cp .env.example .env          # then fill in the secrets (see comments in the file)
docker compose up -d          # PostgreSQL, Valkey, Garage (S3-compatible) on 127.0.0.1
make migrate                  # or: migrate -path migrations -database "$DB_CONNECTION_STRING" up
make seed-admin               # prompts for email, full name and password (hidden)
make dev                      # Air hot reload, http://localhost:3001
```

Local ports are fixed to avoid colliding with M2safe: API 3001, admin 5174,
PostgreSQL 5434, Valkey 6380, and Garage 9001. Keep `DB_CONNECTION_STRING` on
port 5434, `VALKEY_ADDRESS` on port 6380, and `CORS_ALLOWED_ORIGINS` set to
`http://localhost:5174` for local development.

`make migrate` and `make seed-admin` refuse to run unless `DB_CONNECTION_STRING`
points at `localhost`/`127.0.0.1`. Migrations are for the local development
database only.

`make seed-admin` never takes the password as an argument. It reads it from the
terminal with echo disabled (or from piped stdin) and refuses to run once any
staff account exists. The schema supports additional accounts later, but no
invitation, registration, role or password-reset flows exist.

## Commands

| Command | Description |
|---|---|
| `make dev` | Run the API on port 3001 with Air |
| `make lint` | `golangci-lint run` |
| `make format` | `golangci-lint fmt` (gofmt + goimports) |
| `make test` | `go test ./...` (unit tests, no infrastructure needed) |
| `make test-integration` | Also runs Valkey store/throttle tests (`-tags integration`, needs `VALKEY_ADDRESS`) |
| `make migrate` | Apply migrations to the local database |
| `make seed-admin` | Create the initial staff account interactively |

Create a new migration with `migrate create -ext sql -dir migrations -seq "name"`.

## Authentication

All routes are under `/v1/auth/staff`:

| Route | Description |
|---|---|
| `POST /login` | `{"email","password"}`; sets session cookies, returns staff info and lifetimes |
| `POST /refresh` | Rotates the refresh cookie and issues a new access cookie |
| `POST /logout` | Revokes the refresh-token family and clears cookies (`204`) |
| `GET /userinfo` | Returns the authenticated staff member |

- **Tokens**: 15-minute HS256 access token; 7-day refresh token of 32 random
  bytes. Only HMAC-SHA256 hashes of refresh tokens are stored.
- **Cookies**: `__Host-persefona_access` (`Path=/`) and
  `__Secure-persefona_refresh` (`Path=/v1/auth`), both `Secure`, `HttpOnly`,
  `SameSite=Lax`. Tokens never appear in response bodies; no bearer headers.
- **Refresh families** live in Valkey (no auth table). Each refresh rotates the
  token within its family. Re-presenting a rotated token more than one minute
  later (the reference's grace period for concurrent refreshes) revokes the
  whole family. Logout revokes the family.
- **CSRF**: every mutating request (including login/refresh/logout) must send
  `X-Requested-With` (any non-empty value), otherwise `403`.
- **CORS**: exact origins from `CORS_ALLOWED_ORIGINS` with credentials;
  wildcards, `null`, paths and userinfo are rejected at startup.
- **Login throttle** (Valkey): 5 failures per normalized email + client IP
  within 15 minutes block that pair for 15 minutes (`429` with `Retry-After`).
  Unknown accounts and wrong passwords return the same `401` and take
  equivalent bcrypt time.
- **Passwords**: bcrypt cost 12, max 72 bytes.

Frontend requests must use `credentials: "include"` and send
`X-Requested-With: XMLHttpRequest`.

### Known limitations

- The client IP is the direct TCP peer; `X-Forwarded-For` is ignored so it
  cannot be forged to bypass the throttle. Behind a reverse proxy every client
  shares the proxy IP until trusted-proxy handling is added.
- An access token stays valid until it expires (≤15 minutes) after logout.
- `Secure` cookies over plain `http://localhost` work in Chrome and Firefox;
  other browsers may require HTTPS locally.
