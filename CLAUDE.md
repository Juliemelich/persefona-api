# persefona-api

Go REST API for Persefona, initially only health check, single-admin authentication, audit foundation, and a staff-account migration. Do not implement article/content/image endpoints or article migrations in this phase.

## Commands

- `make dev` — run local server on port 3001 with Air.
- `make lint` — golangci-lint.
- `make test` — `go test ./...`.
- `make format` — format with the repository's configured Go formatters.
- `make seed-admin` — securely create the initial staff account; never accept or log a password as a command argument.
- `docker compose up -d` — local PostgreSQL, Valkey, Garage S3-compatible service.
- `migrate -path migrations -database "$DB_CONNECTION_STRING" up` — local migration only.

## Local ports

Use API 3001, admin 5174, PostgreSQL 5434, Valkey 6380, and Garage 9001.
The API uses 3001 instead of the M2safe reference port 3000 because the existing M2safe API occupies host port 3000 on this workstation.
Locally set `CORS_ALLOWED_ORIGINS=http://localhost:5174` and admin `PUBLIC_API_BASE_URL=http://localhost:3001`.

## Architecture and dependencies

Follow the domain-oriented structure and Go conventions in `M2safe/m2safe-api`, which is the reference even though its module path is still `github.com/lemonitech/real-invest-point-api`. Module path here is `github.com/Juliemelich/persefona-api`. Follow its Go 1.26.x toolchain and dependency versions. Keep PostgreSQL, Valkey, and Garage in local Compose. No email or Sentry in this phase. Do not add dependencies without approval.

## Security requirements

- Admin session uses Secure, HttpOnly, SameSite=Lax cookies; no localStorage tokens.
- CORS uses an explicit origin allowlist and credentials; never wildcard with credentials.
- Require `X-Requested-With` on every mutating request, including auth mutations; no form CSRF tokens.
- Login rate limit: five failed attempts per normalized account + client IP within 15 minutes, then apply a temporary delay/block using Valkey. Do not expose whether an account exists; login errors are uniform.
- Follow the reference auth mechanisms: 15-minute HS256 access token, 7-day refresh token, rotating token family, HMAC-SHA256 refresh-token hashes, bcrypt cost 12.
- The sole initial account is provisioned by CLI/Make target. The schema must support additional accounts later, but do not implement invitations, roles, public registration, email flows, or password reset.
- Keep an audit package foundation, but no audit events or audit-table migration in this phase. Never include secrets in logs.

## Database and scope

Only create the staff/user table migration. No articles, translations, images, or other domain tables. All migration commands target only the local development database. `/health` must be usable without authentication.

## Git and external systems

Work on local `main`. Do not create branches, configure remotes, access GitHub/Railway, or push. Stage reviewed changes and show the staged diff; commit only after explicit user approval. Keep generated secrets and `.env` out of Git.
