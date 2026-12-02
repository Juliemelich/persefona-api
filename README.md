# Persefona API

Go REST API for Persefona. Stage A provides:

- `GET /health` (no authentication)
- staff authentication (login, refresh, logout, userinfo) using cookies
- the articles API: public list/detail and staff-authenticated admin CRUD
- an audit log written in the same transaction as every article mutation
- migrations for `staff`, `audit_logs`, `articles` and `article_translations`,
  plus the internal `articles.cover_image_key` column

Image uploads are not implemented yet, so no article has a cover image and
both cover fields are `null`. The schema, response URLs and publish-time alt
validation for cover images are in place (see [Articles](#articles)).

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
make seed-articles             # imports the public placeholder articles (local DB only)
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
| `make seed-articles` | Insert the exact public placeholder articles into the local database; requires an existing staff account and refuses conflicting rows |
| `make generate-docs` | Regenerate OpenAPI 3.1 `docs/swagger.json` and `docs/swagger.yaml` (requires [swag](https://github.com/swaggo/swag) v2) |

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

## Articles

Public routes (no authentication, Czech translation only):

| Route | Description |
|---|---|
| `GET /v1/articles?limit=&offset=` | Published, non-deleted articles, newest first (`published_at DESC, id DESC`). `limit` 1–100 (default 100), `offset` ≥ 0. Empty result is `{"data":[]}` |
| `GET /v1/articles/{slug}` | Published, non-deleted article; `404` otherwise |

List items: `id` (decimal string), `slug`, `title`, `perex`, `published_at`
(RFC 3339 UTC), `reading_minutes`, `cover_image_url`, `cover_image_alt`. The
detail adds `content_html` and `updated_at`.

Admin routes under `/v1/admin/articles` require the staff session cookie;
mutations also require `X-Requested-With`:

| Route | Description |
|---|---|
| `GET /?status=draft\|published&limit=&offset=` | Non-deleted articles, drafts first; `limit` 1–100 (default 25) |
| `POST /` | Create a draft (`201`) |
| `GET /{id}` | Get a draft or published article |
| `PUT /{id}` | Replace the Czech translation (draft or published) |
| `POST /{id}/publish` | Requires title, perex and content, and a non-blank Czech `cover_image_alt` when the article has a cover image; sets `published_at` to now |
| `POST /{id}/unpublish` | Sets `published_at` to `null` |
| `DELETE /{id}` | Soft delete (`204`) |

Request body: `{"title","perex","content_html","reading_minutes"?,"cover_image_alt"?}`.

- `cover_image_alt` is trimmed; omitted, `null` or blank stores `null` (`PUT`
  replaces the whole translation, so omitting it clears it). It is required
  for publishing only when the article has a cover image.
- The cover image is referenced by the internal `articles.cover_image_key`.
  Clients can never set it (unknown request fields are ignored) and it is
  never returned. Each image is stored as JPEG variants at
  `<cover_image_key>/card.jpg` (small) and `<cover_image_key>/detail.jpg`
  (large), derived only in `internal/images`.
- `cover_image_url` is absolute: `PUBLIC_IMAGES_BASE_URL` + `/` + variant key.
  Public and admin lists use the card variant; the public detail and every
  admin single-article response (get, create, update, publish, unpublish) use
  the detail variant. Without a cover image both cover fields are `null`.
- `PUBLIC_IMAGES_BASE_URL` is optional so the API starts without images. When
  set it must be HTTPS, or HTTP only for loopback hosts (`localhost`,
  `127.0.0.0/8`, `::1`). A configured but invalid `PUBLIC_IMAGES_BASE_URL`
  (including userinfo, a query, a fragment, a wildcard, or a `.`/`..` path
  segment) prevents startup. If the variable is absent and an article has a
  non-null cover image key, the request fails closed with `500` rather than
  returning a relative URL or hiding the image.

- `content_html` is sanitized on every write: the only elements are `p`, `br`,
  `strong`, `em`, `h2`, `h3`, `ul`, `ol`, `li`, and `blockquote`; only `a[href]`
  is allowed, with `http`, `https`, and `mailto` protocols. No other elements or
  attributes are permitted (including `img`, `style`, `id`, and `class`).
- `reading_minutes` defaults to `ceil(words / 200)` (minimum 1) of the text
  with tags removed, only when omitted or `null`; explicit values must be > 0.
- Slugs are generated from the title, are unique across all translations and
  languages (`-2`, `-3`, … on collision), follow the title until the article is
  first published and are then preserved. Concurrent collisions are retried.
- Errors are `{"message"}`; validation errors are `400` with
  `{"message","errors":[{"field","message"}]}`. Publishing an already published
  article or unpublishing a draft returns `409`.
- Every mutation writes an audit event (`article_created`, `article_updated`,
  `article_published`, `article_unpublished`, `article_deleted`) in the same
  transaction. Audit metadata never contains article content.
