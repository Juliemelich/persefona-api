# persefona-api

Go REST API for Persefona. Current scope (Stage A): health check, single-admin authentication, the audit log, and the articles API (public list/detail, staff-authenticated admin CRUD with publish/unpublish/soft delete). Images and cover uploads are not implemented yet: cover fields are always `null`, and there is no images table.

## Commands

- `make dev` — run local server on port 3001 with Air.
- `make lint` — golangci-lint.
- `make test` — `go test ./...`.
- `make format` — format with the repository's configured Go formatters.
- `make generate-docs` — regenerate OpenAPI 3.1 JSON/YAML in `docs/` with swag (no Go file, no runtime dependency).
- `make seed-admin` — securely create the initial staff account; never accept or log a password as a command argument.
- `make seed-articles` — insert the 9 public placeholder articles into the local database; requires an existing staff account and refuses conflicting rows.
- `docker compose up -d` — local PostgreSQL, Valkey, Garage S3-compatible service.
- `migrate -path migrations -database "$DB_CONNECTION_STRING" up` — local migration only.

## Local ports

Use API 3001, admin 5174, PostgreSQL 5434, Valkey 6380, and Garage 9001.
The API uses 3001 instead of the M2safe reference port 3000 because the existing M2safe API occupies host port 3000 on this workstation.
Locally set `CORS_ALLOWED_ORIGINS=http://localhost:5174` and admin `PUBLIC_API_BASE_URL=http://localhost:3001`.

## Architecture and dependencies

Follow the domain-oriented structure and Go conventions in `M2safe/m2safe-api`, which is the reference even though its module path is still `github.com/lemonitech/real-invest-point-api`. Module path here is `github.com/Juliemelich/persefona-api`. Follow its Go 1.26.x toolchain and dependency versions. Keep PostgreSQL, Valkey, and Garage in local Compose. No email or Sentry in this phase. Do not add dependencies without approval. Approved additions: `github.com/microcosm-cc/bluemonday` (article HTML sanitization).

## Security requirements

- Admin session uses Secure, HttpOnly, SameSite=Lax cookies; no localStorage tokens.
- CORS uses an explicit origin allowlist and credentials; never wildcard with credentials.
- Require `X-Requested-With` on every mutating request, including auth mutations; no form CSRF tokens.
- Login rate limit: five failed attempts per normalized account + client IP within 15 minutes, then apply a temporary delay/block using Valkey. Do not expose whether an account exists; login errors are uniform.
- Follow the reference auth mechanisms: 15-minute HS256 access token, 7-day refresh token, rotating token family, HMAC-SHA256 refresh-token hashes, bcrypt cost 12.
- The sole initial account is provisioned by CLI/Make target. The schema must support additional accounts later, but do not implement invitations, roles, public registration, email flows, or password reset.
- Every state mutation writes its audit event with `audit.Service.LogEvent(ctx, tx, ...)` in the same transaction; an audit failure rolls the change back. Article events: `article_created`, `article_updated`, `article_published`, `article_unpublished`, `article_deleted` (actor = staff, subject/entity = article). Never put article content, secrets, tokens or cookies in audit metadata or logs.

## Database and scope

Migrations: `000001` staff, `000002` audit_logs, `000003` articles + article_translations. Do not add images or other domain tables without approval. Article slugs are globally unique across all translations; they follow the title until first publication and are preserved afterwards. `content_html` is sanitized at write time with the exact, binding allowlist in `internal/articles/content.go`: elements `p`, `br`, `strong`, `em`, `h2`, `h3`, `ul`, `ol`, `li`, and `blockquote`; only `a[href]` is allowed, with protocols `http`, `https`, and `mailto`. No other elements or attributes are permitted, especially no `img`, `style`, `id`, or `class`. The API allowlist and the Persefona admin TipTap extension configuration are one contract, not separate decisions. Any editor extension enabled later must match this list exactly and both sides must be updated and reviewed together, or the API may silently strip formatting the editor allows. All migration commands target only the local development database. `/health` must be usable without authentication.

## Git and external systems

Work on local `main`. Do not create branches, configure remotes, access GitHub/Railway, or push. Stage reviewed changes and show the staged diff; commit only after explicit user approval. Keep generated secrets and `.env` out of Git.
