# Persefona API

Go REST API for Persefona. It provides:

- `GET /health` liveness and `GET /ready` readiness (no authentication, see
  [Health and readiness](#health-and-readiness))
- staff authentication (login, refresh, logout, userinfo) using cookies
- the articles API: public list/detail and staff-authenticated admin CRUD
- the courses API: public list/detail and staff-authenticated admin CRUD
  with publish/unpublish, soft delete and ordering (see [Courses](#courses))
- the "Kdo jsme" page: one always-public row with text, figures and a photo
  (see [About page](#about-page-kdo-jsme))
- the editable parts of the contacts page: office hours, a note, directions
  and outreach services (see [Contacts page](#contacts-page-kontakty))
- the services of "Jak pomáháme" in two groups with their order and
  translations (see [Services](#services-jak-pomáháme))
- text pages (`/informace/<slug>`), a shared library of PDF documents and
  the places of the website that link to them (see
  [Pages, documents and placements](#pages-documents-and-placements))
- article cover image upload/removal and the public `GET /images/*` route
  (see [Cover images](#cover-images))
- an audit log written in the same transaction as every article, course,
  about page and contacts page mutation
- own-profile email and password changes for the signed-in staff member
  (see [Own profile](#own-profile))
- migrations for `staff`, `audit_logs`, `articles`, `article_translations`,
  `courses` and `about_page`, plus the internal `articles.cover_image_key` and
  `staff.session_version` columns

## Project documentation

- [Shared workflow for the Persefona repos](docs/_navrh/00-pracovni-postup.md)
- [Railway deployment runbook](deploy/railway/README.md)
- [Articles API design](docs/_navrh/01-api-kontrakt-aktuality.md)
- [Repository plan](docs/_navrh/02-plan-repozitaru.md)
- [Open questions](docs/_navrh/03-otevrene-otazky.md)
- [Project status](docs/_navrh/04-stav-projektu.md)

## Prerequisites

- Go 1.26.x (the Makefile pins `GOTOOLCHAIN` to the `toolchain` line in
  `go.mod`, so `make` targets use that version even with a newer system Go)
- Docker (local infrastructure)
- [golangci-lint](https://golangci-lint.run/) v2, [Air](https://github.com/air-verse/air), [golang-migrate](https://github.com/golang-migrate/migrate) (`brew install golang-migrate`)

## Local setup

```bash
cp .env.example .env          # then fill in the secrets (see comments in the file)
docker compose up -d          # PostgreSQL, Valkey, Garage (S3-compatible) on 127.0.0.1
make migrate                  # or: migrate -path migrations -database "$DB_CONNECTION_STRING" up
make seed-admin               # prompts for email, full name and password (hidden)
make seed-articles             # imports the public placeholder articles (local DB only)
make seed-courses             # inserts the six sample courses as drafts (local DB only)
make seed-services            # inserts the six services as drafts (local DB only)
make seed-education           # fills the draft of the education page (local DB only)
make dev                      # Air hot reload, http://localhost:3001
```

Local ports are fixed to avoid colliding with M2safe: API 3001, admin 5174,
PostgreSQL 5434, Valkey 6380, and Garage 9001. Keep `DB_CONNECTION_STRING` on
port 5434, `VALKEY_ADDRESS` on port 6380, and `CORS_ALLOWED_ORIGINS` set to
`http://localhost:5174` for local development.

`make migrate` and `make seed-admin` refuse to run unless `DB_CONNECTION_STRING`
points at `localhost`/`127.0.0.1`. These Make targets are for the local
development database only.

`make seed-admin` never takes the password as an argument. It reads it from the
terminal with echo disabled (or from piped stdin) and refuses to run once any
staff account exists. The schema supports additional accounts later, but no
invitation, registration, role or password-reset flows exist.

## Commands

| Command | Description |
|---|---|
| `make dev` | Run the API on port 3001 with Air |
| `make lint` | `golangci-lint run`, including the integration tests |
| `make format` | `golangci-lint fmt` (gofmt + goimports) |
| `make test` | `go test ./...` (unit tests, no infrastructure needed) |
| `make test-integration` | Unit and integration tests (`-tags integration`) against the separate test database, see [Integration tests](#integration-tests) |
| `make test-db` | Create the test database `persefona_test` when it is missing; `make test-integration` runs it first |
| `make test-db-reset` | Delete the test database and create it empty again; run by hand only |
| `make migrate` | Apply migrations to the local database |
| `make seed-admin` | Create the initial staff account interactively |
| `make seed-articles` | Insert the exact public placeholder articles into the local database; requires an existing staff account and refuses conflicting rows |
| `make seed-courses` | Insert the six sample courses of the website into the local database as drafts at the end of the order; sample content for development only, never for production. Requires an existing staff account, skips identical courses and refuses conflicting rows; audit as `system` |
| `make seed-annual-reports` | Insert annual report drafts for 2022–2024 with small generated test PDFs (each page says it is a test file) into the local database and the local Garage; test data for development only. Refuses a non-local database or S3 endpoint, skips years that already have a report; audit as `system` |
| `make seed-pages` | Insert drafts of the pages the organisation has to write (privacy policy, terms, standards, contract, complaints, house rules) into the local database: an outline of headings with the `[PRACOVNÍ TEXT]` marker and no legal text. Also fills the system page „Jak poznám násilí“ with the working text that waits for approval of the organisation (`cmd/seed-pages/recognise-violence.html`), with the same marker. Skips existing pages; audit as `system` |
| `make seed-services` | Insert the six services the website used to carry in its code into the local database as drafts, with a working translation to English: `[PRACOVNÍ TEXT]` and `[WORKING DRAFT]` in the descriptions, no details. For development only; the texts wait for approval of the organisation. Skips a title the group already has, also a deleted one; audit as `system` |
| `make seed-education` | Fill the empty draft of the education page in the local database with the four former website texts of "Jak kurzy probíhají", each with the `[PRACOVNÍ TEXT]` marker. Changes nothing once the page has content or was edited; audit as `system`. There is no seed of course feedbacks on purpose: no quote may be invented |
| `make seed-media` | Insert three links to other media into the local database as drafts: test data only, with made-up test outlets, addresses on `example.com` and the `[PRACOVNÍ TEXT]` marker, so they cannot be published. Requires an existing staff account and skips an address the table already has, also of a deleted item; audit as `system` |
| `make generate-docs` | Regenerate OpenAPI 3.1 `docs/swagger.json` and `docs/swagger.yaml` (requires [swag](https://github.com/swaggo/swag) v2) |

The seeds marked as local only also run in a test deployment with `STAGING=true`, see
[Deployment](#deployment).

Create a new migration with `migrate create -ext sql -dir migrations -seq "name"`.

### Integration tests

`docker compose up -d`, then `make test-integration`. No test reads or writes
development data:

- **PostgreSQL:** the tests use the database `persefona_test` in the same local
  container and apply the migrations to it themselves. `internal/testenv`
  refuses any database whose name does not end with `_test`, before connecting
  and again by asking the server, and any host that is not local.
- **Valkey:** logical database `1`; the API uses `0`. The keys expire on their
  own.
- **Object storage:** the tests keep objects in memory and never use Garage.

The Makefile removes the development targets (`DB_CONNECTION_STRING`,
`VALKEY_*`, `S3_*`) from the environment of the tests and passes
`TEST_DB_CONNECTION_STRING` and `TEST_VALKEY_ADDRESS` instead; nothing has to be
added to `.env`. Without them an integration test fails, it is not skipped.
Tests that use the database wait for one another.

An interrupted run can leave rows behind and make later runs fail. Then run
`make test-db-reset`.

## Health and readiness

- `GET /health` is liveness: a constant `200 OK` that checks no dependency.
  The Docker `HEALTHCHECK` uses it.
- `GET /ready` returns `200` only when every required check succeeds, otherwise
  `503`. Both responses have an empty body. The server logs the failed check
  and a safe reason code, never the raw error or connection details. Both
  routes are unauthenticated and need no `X-Requested-With`; `/ready` is
  `Cache-Control: no-store` and checks dependencies on every request.

Readiness runs the checks in parallel using the existing clients. Each probe
receives a deadline within the overall 2-second request budget. A hung probe
makes the request answer `503` by the deadline; at most 4 probes per check
may still be running, after which that check fails immediately.

| Check | Probe |
|---|---|
| PostgreSQL | `PingContext` on the API's connection pool |
| Valkey | `PING` with the API's client |
| Object storage | S3 `HeadBucket` (minio-go `BucketExists`): the bucket must exist and the key must be allowed to access it |

Object storage is required unless the `ENV` environment variable is exactly
`development` and no `S3_*` variable is set. With S3 not configured and `ENV`
unset, empty or any other value (e.g. `production`), `/ready` stays `503`;
the config default of `development` for an unset `ENV` does not apply here.

Limitations: readiness writes nothing and reads no data. It does not check the
database schema or migration version (that is the pre-deploy `migrate`
command's job), Valkey writes, or S3 write/read/delete permissions. The S3
key therefore needs `HeadBucket` access in addition to the object permissions
the API uses (on AWS-style policies that is `s3:ListBucket` on the bucket;
on Garage, a key with read access to the bucket). minio-go may also look up the
bucket region (`GetBucketLocation`) before the first request.

**Railway**: set the API service's Healthcheck Path to `/ready` (the port is the
service's `PORT`). Keep the Docker `HEALTHCHECK` on `/health`, so a temporary
dependency outage does not mark the container itself unhealthy. Railway repeats
its check after the deployment and restarts a service that keeps failing it, so
consider `/health` for production.

## Deployment

The Railway steps for the test and the production deployment are in
[deploy/railway/README.md](deploy/railway/README.md). What they rely on:

- **The admin reaches the API under its own address.** nginx in the admin image
  forwards `/v1/*` to the private address of the API and keeps the path and
  the cookies, so the session cookies are same-site on any domain. Images and
  PDFs are loaded from the public address of the API.
- **`TRUST_PROXY=true`** makes the login throttle use `X-Real-IP`. Set it only
  where every request passes a proxy that overwrites this header. A missing,
  repeated or malformed header falls back to the direct peer, and
  `X-Forwarded-For` is never read. Unset: the direct peer.
- **`STAGING=true`** marks a test deployment: every response carries
  `X-Robots-Tag: noindex, nofollow` and the seed commands may write to its
  database. Never set it in production. Both switches accept only `true`,
  `false` or nothing; anything else stops the start.
- **Seed commands** are in the image as `/bin/seed-articles`, `-courses`,
  `-support`, `-annual-reports`, `-pages`, `-services`, `-education` and
  `-media`. Without `STAGING=true` they refuse every database that is not
  local. In staging they insert drafts only: articles, published by the local
  seed, stay unpublished, and articles, courses, projects and support years get the
  `[PRACOVNÍ TEXT]` marker too. The API refuses to publish the marker in every
  section. Without it, sample texts could be published: remove a marker only
  together with the sample text.
- **Request log:** one line per request on stdout with the request ID, method,
  path, status, size and duration. No IP address, query string, referrer, user
  agent or cookie. Railway keeps its own HTTP logs with the client IP.

## Production migrations

Set the API service's Railway Pre-deploy Command to `/bin/api migrate`. The
command reads the PostgreSQL URL from `DB_CONNECTION_STRING` in the process
environment. It does not read `.env`, start the HTTP server, or load its other
settings. It applies only the pending up migrations embedded in that release's
binary and keeps the existing `schema_migrations` history. Run
`/bin/api migrate status` with the same database URL to read the default
migration table without modifying the database. When everything is applied it
prints `version=<newest> dirty=false`, where `<newest>` is the number of the
last file in `migrations/` of that release. An uninitialized database reports
`version=none dirty=false`; a dirty version is printed and exits nonzero.
Keep migrations compatible with the API version still serving requests during
pre-deploy.

`000005` only adds `staff.session_version BIGINT NOT NULL DEFAULT 0`, so the
previous binary keeps working during pre-deploy. **Rollback caveat:** a
binary older than the session-version release ignores versions, so rolling
back after any password change would make the ended sessions valid again
(access tokens until expiry, refresh tokens for up to 7 days). Do not roll
back past it once a password has been changed in production. If you must,
rotate both `JWT_SECRET` and `HMAC_SECRET_KEY` with the rollback, which
signs everyone out.

The PostgreSQL driver obtains a session advisory lock before applying changes
and holds it throughout the run. Use the same database, schema, and migration
table for every runner, and connect directly rather than through a
transaction-mode pooler. Set a pre-deploy time limit: the driver's initial
metadata-table lock can wait before the migration engine's lock timeout starts.

Look for `applied migration` with a `version` for every migration actually
recorded as clean, then `migrations completed`. `no migrations to apply` is
also success. A failure exits nonzero and stops the rollout; no database URL,
password, or raw SQL is emitted by the command.

## Production initial staff account

`/bin/api bootstrap-admin` creates the first staff account in the database
named by `DB_CONNECTION_STRING` in the process environment. Like `migrate`, it
does not read `.env` or load the server configuration. It refuses to run once
any staff account exists and then changes nothing. The account and a system
`staff_bootstrapped` audit event (numeric staff ID only) are written in one
transaction. It accepts only `--email` and `--full-name`; the password is never
an argument or environment variable. The password must have at least 12
Unicode characters and must not exceed the bcrypt limit of 72 bytes.

- On a terminal it prompts for any value not given as a flag and reads the
  password twice with echo disabled. It refuses to read a password if it
  cannot control the terminal.
- With redirected stdin, both flags are required and stdin must contain
  exactly one password line.

Never pass the password with `echo` or a here-string, not even through a
pipe. Use a password-manager command or redirect stdin from a temporary file
readable only by you, and delete it afterwards:

```sh
umask 077
secret_file="$(mktemp)"
trap 'rm -f "$secret_file"' EXIT
# Write the password into "$secret_file" with your password manager or editor.
/bin/api bootstrap-admin --email admin@example.com --full-name "Admin Name" < "$secret_file"
```

On success stdout shows the account ID and normalized email. Diagnostics on
stderr never include the password, its hash, the database URL or raw SQL.

### Dirty database recovery

1. Stop further rollouts and automatic retries. Take a backup or snapshot
   before touching the database. Keep the failed deployment log and identify
   the dirty version from it or from `SELECT version, dirty FROM schema_migrations;`.
2. Compare that release's exact up migration with the actual schema and data.
   Do not assume a rollback or assume that the full migration ran: the SQL
   can have failed partway through, or it can have run before recording the
   clean version failed. Rehearse the repair or restore on an isolated copy.
3. Restore a verified backup, or use a reviewed repair to bring the database
   to an actual known state: either the preceding clean version or the failed
   version with all changes verified as applied. Only if the metadata still
   disagrees with that verified state, have an operator use the standard
   golang-migrate CLI's `migrate` executable with `force <verified-version>`
   and the same database, schema, migration table and release SQL. Supply credentials securely, not in
   shell history or logs. **`force` changes only the recorded version and dirty
   flag. It runs no migration SQL and does not repair the schema.** Never use
   it just to make a deployment green or guess the version.
4. Verify the migration history is clean at the expected version; then retry
   pre-deploy and check the migration logs, actual schema and application
   behavior. If you cannot prove the database matches a version, stop and
   escalate instead of retrying or forcing it.

## Authentication

All routes are under `/v1/auth/staff`:

| Route | Description |
|---|---|
| `POST /login` | `{"email","password"}`; sets session cookies, returns staff info and lifetimes |
| `POST /refresh` | Rotates the refresh cookie and issues a new access cookie |
| `POST /logout` | Revokes the refresh-token family and clears cookies (`204`) |
| `GET /userinfo` | Returns the authenticated staff member |
| `PATCH /profile/email` | `{"email","current_password"}`; changes the caller's own email, returns the `userinfo` body |
| `PATCH /profile/password` | `{"current_password","new_password"}`; changes the caller's own password, ends every other session and rotates both cookies, returns the login body |

### Own profile

- The account is taken only from the session; no account ID is accepted.
  Both routes need the session cookie and `X-Requested-With` and are `no-store`.
- The current password is required for both, also for an unchanged email
  (then nothing is written). A wrong one answers `403` (not `401`, so clients
  do not start a refresh) and counts towards the **login throttle**: same
  key (the account's current normalized email + client IP), same counter,
  5 failures / 15 minutes, 15-minute block, `429` with `Retry-After`. If the
  throttle cannot be read or updated the request fails with `500`.
- Email: trimmed and lowercased, `409` if another account uses it. No
  verification email; sessions stay valid.
- New password: at least 12 Unicode code points, at most 72 bytes, never
  trimmed, must differ from the current one.
- Each change and its audit event (`staff_email_changed` /
  `staff_password_changed`, numeric staff IDs only) is one transaction. The
  update applies only while the account still matches the verified password
  hash, session version (and, for email, the current email); otherwise `409`.
- **Session version**: `staff.session_version` increments on every password
  change. Access tokens (`sv` claim) and refresh records store the version
  they were issued for; authentication and refresh reject any other version,
  so all other sessions end immediately, and rotation never upgrades a
  record. Tokens issued before this release carry no version and count as
  `0`, valid only while the account is still at `0`; a malformed version is
  rejected. The caller's new refresh family is stored at the new version
  before the database write (its token is returned only after the commit);
  if that fails nothing changes, and if the write fails only that new family
  is revoked.

- **Tokens**: 15-minute HS256 access token; 7-day refresh token of 32 random
  bytes. Only HMAC-SHA256 hashes of refresh tokens are stored.
- **Cookies**: `__Host-persefona_access` (`Path=/`) and
  `__Secure-persefona_refresh` (`Path=/v1/auth`), both `Secure`, `HttpOnly`,
  `SameSite=Lax`. Tokens never appear in response bodies; no bearer headers.
- **Local development cookies** (direct loopback only): Safari does not send
  `Secure` cookies over plain `http://localhost`. When, and only when, the
  `ENV` variable is explicitly set to exactly `development` (an unset `ENV`
  does not count, although the config defaults to `development`) **and** the
  request is plain HTTP with `Host` exactly `localhost` or `127.0.0.1`
  (optional numeric port), arrives from a loopback peer on a loopback local
  socket, and carries no proxy header (`Forwarded`, `X-Forwarded-*`,
  `X-Real-IP`, `Via`, …), the API uses the unprefixed, non-`Secure` cookies
  `persefona_local_access` / `persefona_local_refresh` instead (still
  `HttpOnly`, `SameSite=Lax`, host-only, same paths). Eligibility comes from
  the connection, never from headers or `Origin`. The same per-request choice
  is used to set, read and clear cookies, with no fallback between the two
  name sets. Any other request, every TLS request, every proxied request
  (production behind Railway) and every other `ENV` value use the production
  cookies. This does not support cross-host local setups (e.g. a LAN IP or a
  custom hostname); use the admin and API on the same loopback host.
- **401 diagnostics**: rejected access tokens and refreshes log one `INFO`
  record with `service=auth`, a fixed `reason` (`access_cookie_missing`,
  `access_token_bad_signature`, `access_token_expired`,
  `access_token_malformed`, `access_token_invalid`,
  `session_version_mismatch`, `subject_not_found`, `refresh_cookie_missing`,
  `refresh_token_not_found`, `refresh_token_expired`, `refresh_token_revoked`)
  and the `request_id`. Refresh-token reuse keeps its single existing warning.
  No token, cookie, hash, account data or raw error text is logged; the 401
  status and body are unchanged.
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

- Without `TRUST_PROXY=true` the client IP is the direct TCP peer, so behind a
  reverse proxy every client shares the proxy IP (see
  [Deployment](#deployment)).
- An access token stays valid until it expires (≤15 minutes) after logout.
- `Secure` cookies over plain `http://localhost` work in Chrome and Firefox
  but not in Safari; set `ENV=development` explicitly to get the local
  development cookies described above.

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
| `POST /{id}/publish` | Requires title, perex and content, and a non-blank Czech `cover_image_alt` when the article has a cover image, and no working text marker; sets `published_at` to now |
| `POST /{id}/unpublish` | Sets `published_at` to `null` |
| `DELETE /{id}` | Soft delete (`204`) |
| `PUT /{id}/cover` | Upload/replace the cover image (multipart field `file`), see [Cover images](#cover-images) |
| `DELETE /{id}/cover` | Remove the cover image |

Request body: `{"title","perex","content_html","reading_minutes"?,"cover_image_alt"?}`.

- `cover_image_alt` is trimmed; omitted, `null` or blank stores `null` (`PUT`
  replaces the whole translation, so omitting it clears it). It is required
  for publishing only when the article has a cover image, and it cannot be
  cleared while a published article has a cover image (`400`).
- Publishing, and saving a published article, refuse `[PRACOVNÍ TEXT]` and
  `[WORKING DRAFT]` in `title`, `perex`, `content_html` and `cover_image_alt`
  (`Remove the working text marker before publishing.`).
- The cover image is referenced by the internal `articles.cover_image_key`.
  Clients can never set it (unknown request fields are ignored) and it is
  never returned. Each image is stored as JPEG variants at
  `<cover_image_key>/card.jpg` (small) and `<cover_image_key>/detail.jpg`
  (large), derived only in `internal/images`.
- `cover_image_url` is absolute: `PUBLIC_IMAGES_BASE_URL` + `/` + variant key.
  Public and admin lists use the card variant; the public detail and every
  admin single-article response (get, create, update, publish, unpublish,
  cover upload/removal) use the detail variant. Without a cover image both
  cover fields are `null`.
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
  `article_published`, `article_unpublished`, `article_deleted`,
  `article_cover_uploaded`, `article_cover_removed`) in the same transaction.
  Audit metadata never contains article content or storage keys.

## Courses

Public read-only routes (no authentication):

| Route | Description |
|---|---|
| `GET /v1/courses?limit=&offset=` | Published, non-deleted courses in admin-controlled order (`position ASC, id ASC`). Paging as for articles: `limit` 1–100 (default 100), `offset` ≥ 0, invalid values are `400`. Empty result is `{"data":[]}` |
| `GET /v1/courses/{slug}` | Published, non-deleted course by exact slug; missing, draft and deleted courses all return the same `404` |

List items: `slug`, `field`, `title`, `lead`, `hours`. The detail adds `meta`,
`detail_lead`, `for_whom`, `outcome`, `program` (`[{"no","title","text"}]`)
and `lektor`. All values are strings returned unchanged (`hours` and
`program[].no`, e.g. `"01"`, are display strings); array fields are always
arrays in stored order, `[]` when empty. Internal IDs, position, author and
publication state are not exposed.

Admin routes under `/v1/admin/courses` require the staff session cookie;
mutations also require `X-Requested-With`. Responses are `no-store`.

| Route | Description |
|---|---|
| `GET /?status=draft\|published&limit=&offset=` | Non-deleted courses in public order (`position ASC, id ASC`); `limit` 1–100 (default 25) |
| `POST /` | Create a draft at the end of the order (`201`) |
| `PUT /order` | Set the order of all non-deleted courses (see below) |
| `GET /{id}` | Get a draft or published course |
| `PUT /{id}` | Replace the content (draft or published); the position is kept |
| `POST /{id}/publish` | Requires non-blank `title`, `field`, `lead`, `hours`, `detail_lead`, `lektor` and at least one `program` block, and no working text marker in any text; sets `published_at` to now and, the first time only, `first_published_at` |
| `POST /{id}/unpublish` | Sets `published_at` to `null`; `first_published_at` is kept |
| `DELETE /{id}` | Soft delete (`204`) |

Admin items: `id` (decimal string), `author_id`, `status` (`draft` or
`published`), `position`, `slug`, every public field, `published_at`,
`first_published_at`, `created_at`, `updated_at` (RFC 3339 UTC or `null`).

Request body: `{"field","title","lead","hours","meta","detail_lead","for_whom","outcome","program","lektor"}`.

- Values are plain text (no HTML, attachments or feedback). Strings and array
  items are trimmed; arrays keep their order; omitted or `null` arrays are
  stored as `[]`. `hours` and `program[].no` stay display strings (`"01"`); a
  numeric `no` is an invalid body.
- `title` is required. Limits (characters) follow the website layout:
  `title` 120, `field` and `hours` 60, `lead` 300, `lektor` 2000,
  `detail_lead` 10000; `meta` at most 6 non-blank items of 60; `for_whom` and
  `outcome` at most 50 non-blank items of 1000; `program` at most 50 blocks
  with required `no` (4) and `title` (300) and optional `text` (5000).
  Errors name the field, e.g. `meta[1]` or `program[0].no`. Bodies over
  1 MiB, malformed JSON or trailing data are `400 Invalid request body.`.
- `hours` is the whole scope shown on the card and as the first tag of the
  detail (`Jednodenní · 8 vyučovacích hodin`); `meta` holds only the other
  tags, and an item equal to `hours` is `Must not repeat hours.`.
- `field` is written in normal case; the website capitalises it. A value with
  at least 4 letters, all uppercase, is rejected (abbreviations such as `PR`
  pass).
- Items of `meta`, `for_whom`, `outcome` and the `program[].no` values must be
  unique, ignoring letter case and runs of whitespace: the second occurrence
  is `Duplicate item.`.
- A published course must keep everything publishing requires; an update
  that would remove it is rejected with the publishing errors.
- `position` is not part of the request (an unknown field is ignored).
- Slugs use the article slug rules (fallback `kurz`), are unique among all
  courses including soft-deleted ones (`-2`, `-3`, … on collision), follow the
  title until the first publication and are then preserved, also after
  unpublishing. Concurrent conflicts on `uq_courses_slug` are retried; after
  five attempts the API answers `409`. Updates and state changes lock the row.
- The slug `feedbacks` stays reserved (the website once asked for course
  feedbacks there; they are at `/v1/course-feedbacks`); a
  course titled so gets `feedbacks-2`.
- Publishing a published course or unpublishing a draft is `409`; missing or
  deleted courses are `404`.
- Every mutation writes an audit event (`course_created`, `course_updated`,
  `course_published`, `course_unpublished`, `course_deleted`; entity and
  subject `course`) in the same transaction; an audit failure rolls the change
  back. Metadata holds only field names and flags, never course text.

`PUT /v1/admin/courses/order` takes `{"ids":["7","3","12"]}`: every
non-deleted course (drafts and published) exactly once, as decimal strings in
the new order. It locks the courses, sets `position` to the list index in one
transaction (without touching `updated_at`) and returns all non-deleted
courses in the new order, like the list.

- `400` on `ids` (`Must list every course exactly once.`): `ids` missing, an
  ID that is not a canonical decimal string, an ID listed twice, or an ID of a
  course that never existed.
- `409` (`Course list changed; reload and try again.`): the list is well
  formed but misses a non-deleted course or names a deleted one, i.e. courses
  were added or deleted in the meantime.
- One `courses_reordered` event (subject and entity `course` without IDs,
  metadata `{count, ids}` with the numeric IDs in the new order).
- `make test-integration` runs the end-to-end course lifecycle test of
  `internal/server` against the test database. It creates and then deletes its
  own synthetic staff, courses and course audit rows, and restores the
  positions of other courses after reordering.

## About page (Kdo jsme)

The page is a single row (`about_page`, `id = 1`) inserted by migration
`000007` with the text moved from the website and the 2020 figures. It is
always public; there is no draft.

| Route | Description |
|---|---|
| `GET /v1/about-page` | Public: `text_html`, `stats_year`, `stats: [{value, label}]`, `photo_url` (md), `photo_url_large` (lg), `photo_alt`, `updated_at`. Without figures `stats` is `[]` and `stats_year` `null`; without a photo the three `photo_*` fields are `null`. `?lang=en`: see [Translations](#translations) |
| `GET /v1/admin/about-page` | Staff: the same plus `created_at`; `stats_year` and `photo_alt` are the stored values (also without figures or photo); `translations.en` |
| `PATCH /v1/admin/about-page` | Change the sent fields (see below) |
| `PUT /v1/admin/about-page/image` | Upload the photo: `multipart/form-data` with `file` and optionally `alt` |
| `DELETE /v1/admin/about-page/image` | Remove the photo; the stored `photo_alt` is kept. No photo is a no-op |
| `PUT /v1/admin/about-page/translations/en` | Save the whole English translation; creates a draft when there is none |
| `POST /v1/admin/about-page/translations/en/publish`, `/unpublish` | Publish or unpublish the translation |
| `DELETE /v1/admin/about-page/translations/en` | Delete the translation for good |

Admin routes require the staff session, mutations `X-Requested-With`; all
return the admin shape (`200`).

**Fields of `PATCH`:**

- A field missing from the body is not changed. A body that changes nothing
  returns the page and writes no audit event.
- `null` clears a value only where the model allows it: `stats_year: null`
  clears the year, which is accepted only when the figures (stored, or sent in
  the same request) are empty; otherwise `400` on `stats_year`
  (`Year is required when there are figures.`).
- `null` in `text_html`, `stats` or `photo_alt` is `400` on that field
  (`Must not be null.`).
- `text_html`: sanitized with the "Kdo jsme" profile (`p`, `br`, `strong`,
  `em`, `a[href]` with `http`, `https`, `mailto`); required, at most 20 000
  characters of HTML and 6 000 of visible text.
- `stats_year`: 1990 to next year; required when there is at least one figure.
  A year without figures is stored but not shown publicly.
- `stats`: sent whole, replaces the list; at most 8 items. `value` is required,
  at most 12 characters, only digits, spaces (also U+00A0) and `, . % + –`,
  with at least one digit; a space between two digits is stored as a
  non-breaking space. `label` is required, at most 120 characters and unique
  (case and whitespace ignored).
- `photo_alt`: at most 300 characters; required while there is a photo.
- No text may contain `[PRACOVNÍ TEXT]` or `[WORKING DRAFT]` (`Remove the working text marker
  before publishing.`), also `alt` of the photo upload: the page has no
  draft, so the text would be public at once.
- All field errors come at once:
  `400 {message, errors: [{field, message}]}` with fields such as
  `stats[2].value`.

**Photo** (`page_photo` profile): JPEG, PNG or WebP detected from the bytes, at
most 10 MiB and 8000×8000 px. The photo needs a non-blank alt text, sent in
`alt` or stored before (`400` on `photo_alt` otherwise, checked before the
image is processed). Output: `md.jpg` up to 960 px and `lg.jpg` up to 1920 px
wide, aspect ratio kept, no crop, never enlarged, JPEG quality 82, no source
metadata, EXIF orientation applied. Uploading clears the translated alt texts
in the same transaction. Keys `pages/about/{uuid}/md.jpg` and
`lg.jpg`, a new UUID per upload. Object consistency, timeouts and errors as for
[cover images](#cover-images).

**Audit** (subject `about_page`, subject ID 1, same transaction):
`about_page_updated` (entity `about_page` ID 1, metadata `changed_fields`),
`about_page_photo_uploaded` (entity `image` without ID, metadata
`{replaced, alt_changed}`) and `about_page_photo_removed` (entity `image`
without ID). Metadata never holds text, file names or storage keys.

`make test-integration` checks the migrated row,
the table constraints and the audit events against the test database;
it restores the row and its translations and deletes its own staff and audit
rows.

### Translations

Czech stays in the main table; a translation is one row of
`about_page_translations` (migration `000010`). Shared code (languages, state,
source hash, marker, number format) is in `internal/translation`; queries and
validation belong to the domain package.

- **Public:** no `lang` or `lang=cs` is Czech, any other value than `en` is
  `400` (`Unsupported language.`). A missing or unpublished translation is
  `404` (`Translation not available.`); Czech is never returned in its place.
  Figures come in English number format (`2,859`, `4.5`, `95%`). A figure
  without a translated label is left out, and so is the photo without a
  translated alt text.
- **State:** `translations.en` always has the same shape. `status` is
  `missing`, `draft` or `published`; `is_outdated` is `true` when the Czech
  text, a figure label or the alt text has changed since the translation was
  last saved (`source_hash`). Order, values and year of the figures and the
  photo itself do not count. An outdated translation stays public.
- **`PUT`** `{text_html, stats_labels: [{source_label, label}], photo_alt}`:
  all three are required (`Field is required.`), a draft may leave them empty.
  `source_label` is the Czech label of a current figure
  (`Unknown figure label.`), a blank `label` means not translated. HTML profile
  and limits as for Czech. Saving confirms the translation against the current
  Czech texts.
- **Publishing** needs a text, and no field may contain `[WORKING DRAFT]`
  or `[PRACOVNÍ TEXT]`
  (`Remove the working text marker before publishing.`; letter case, spaces and
  formatting inside the marker are ignored). The same applies to saving a
  published translation.
- `404` `Translation not found.`, `409` `Translation is already published.` and
  `Translation is not published.`
- **Audit** (subject = the translated record, entity `translation` without ID,
  metadata `{language}`): `translation_updated` (also `changed_fields`),
  `translation_published`, `translation_unpublished`, `translation_deleted`.

## Contacts page (Kontakty)

A single always-public row (`contacts_page`, `id = 1`) inserted empty by
migration `000011`. Phone numbers, e-mails, the address, the helpline hours
and the donation account are not here on purpose: they live in the website
code.

| Endpoint | Purpose |
| --- | --- |
| `GET /v1/contacts-page` | Public: `office_hours`, `office_note`, `office_note_language`, `directions_html`, `outreach_html`, `updated_at`. An empty part is `[]` or `""`. `?lang=en`: see below |
| `GET /v1/admin/contacts-page` | Staff: the stored values, `created_at` and `translations.en` |
| `PATCH /v1/admin/contacts-page` | Change the sent fields; an empty value clears the part, `null` is `400` (`Must not be null.`) |
| `PUT`, `DELETE /v1/admin/contacts-page/translations/en` | Save the whole translation (all three texts required), or delete it |
| `POST /v1/admin/contacts-page/translations/en/publish`, `/unpublish` | Publish or unpublish the translation |

- **`office_hours`**: hours for visits in person, at most 14 intervals
  `{day, opens_at, closes_at}`; day 1 is Monday and 7 Sunday, times are
  `HH:MM`. The end must be after the start, intervals of one day must not
  overlap but may touch. Sent whole, stored ordered by day and time.
- **`office_note`**: plain text, at most 300 characters.
- **`directions_html`, `outreach_html`**: the "text with lists" profile
  (`richtext.SanitizeListHTML`: `p br strong em ul ol li a[href]`), at most
  5 000 characters of text and 20 000 of HTML.
- No Czech text may contain either marker, as for the "Kdo jsme" page.
- **`?lang=en` always answers `200`**: the hours are the same in every
  language. `directions_html` and `outreach_html` are the published
  translation, also an outdated one, or `""`. `office_note` is English only
  while the published translation is up to date, otherwise the Czech note is
  returned; `office_note_language` says which (`null` without a note). It is
  the only place where the API returns Czech in an English response. A part
  that is empty in Czech is empty in English too.
- **Publishing** needs at least one text (`Translation has no text.`) and no
  working text marker, in either language.
- **Audit** (subject `contacts_page`, ID 1): `contacts_page_updated`
  (`changed_fields`) and the `translation_*` events above.

## Services (Jak pomáháme)

Package `internal/services`, migration `000013`. The cards of "Jak pomáháme"
in two groups, one for each tab: `violence` and `anger`. A service has no slug
on purpose: the address of the website must never say which one somebody was
reading. The documents of a tab are not here, they are the placements
`help_violence` and `help_anger`.

| Endpoint | Purpose |
| --- | --- |
| `GET /v1/services` | Public: published services with their details, `violence` first, each group in its order; no paging. `?lang=en` returns only services with a published translation, never Czech |
| `GET`, `POST /v1/admin/services` | List drafts and published services of both groups; create a draft at the end of its group |
| `GET`, `PUT`, `DELETE /v1/admin/services/{id}` | Detail with `translations.en`; replace the texts and the group; soft delete (`204`) |
| `POST /v1/admin/services/{id}/publish`, `/unpublish` | Publish or unpublish in every language (`409` when already in that state) |
| `PUT /v1/admin/services/order` | `{group, ids}`: every non-deleted service of the group exactly once. Malformed or unknown IDs are `400` on `ids`, a list that no longer matches the group is `409` |
| `PUT`, `DELETE /v1/admin/services/{id}/translations/en` | Save the whole translation (every field required), or delete it |
| `POST /v1/admin/services/{id}/translations/en/publish`, `/unpublish` | Publish or unpublish the translation |

- **Texts**: `title` (required, 80 characters, unique within the group, letter
  case aside), `eyebrow` (30, not in capitals), `description` (400), `tags`
  (at most 5 of 40 characters, no duplicates) and `detail_html` (the "text
  with lists" profile, 10 000 characters of HTML). An empty `detail_html`
  means that the card has nothing to open. Other languages have the same
  limits.
- **Publishing** needs a title and a description and no working text marker
  in any field; a published service or translation must stay that way.
- **Group**: a service moved to the other group goes to its end.
- **Translation**: a changed order, group or order of tags does not make it
  outdated. A part that is empty in Czech is empty in English too.
- **Audit** (subject = entity = `service`, metadata `{group}`):
  `service_created`, `service_updated` (`changed_fields`),
  `service_published`, `service_unpublished`, `service_deleted`
  (`was_published`), `services_reordered` (`{group, count, ids}`, without a
  subject ID) and the `translation_*` events above.

## Education page (Vzdělávání)

Package `internal/educationpage`, migration `000014`. A single row
(`education_page`, `id = 1`) with the items of "Jak kurzy probíhají" and one
photo from a course. Unlike "Kdo jsme" it has a draft: the migration inserts it
empty and the staff publish it. The other texts of the page stay in the website
code; courses and documents (placement `education`) have their own endpoints.
Czech only.

| Endpoint | Purpose |
| --- | --- |
| `GET /v1/education-page` | Public, always `200`: `steps: [{title, text}]`, `photo_url` (md), `photo_url_large` (lg), `photo_alt`. A draft answers with `steps: []` and `null` photo fields |
| `GET`, `PATCH /v1/admin/education-page` | Detail with `status`; change `steps` (sent whole) and `photo_alt`; a missing field is not changed, a body that changes nothing writes no audit event |
| `POST /v1/admin/education-page/publish`, `/unpublish` | `409` when already in that state |
| `PUT`, `DELETE /v1/admin/education-page/image` | Upload the photo (`multipart/form-data` with `file` and `alt`) or remove it |

- **Items**: at most 8, `title` (60 characters, unique) and `text` (400), plain
  text. **Publishing** needs an item or a photo and no working text marker; a
  published page must stay that way.
- **Photo**: the `page_photo` profile and limits of
  [Kdo jsme](#about-page-kdo-jsme) (JPEG, PNG or WebP, 10 MiB, 8000×8000 px).
  The alt text is sent with every upload, because it describes that photo, and
  it is cleared when the photo is removed. The photo is always encoded again,
  so EXIF with the position, XMP, IPTC and comments never reach the storage
  (`internal/images/metadata_test.go`). Keys `pages/education/{uuid}/md.jpg`
  and `lg.jpg`. As with article covers, the photo of a draft can be opened by
  whoever knows its random address, and browsers may keep a removed photo.
- **Audit** (subject `education_page`, ID 1): `education_page_updated`
  (`changed_fields`), `education_page_published`, `education_page_unpublished`,
  `education_page_photo_uploaded` (entity `image`, `{replaced, alt_changed}`)
  and `education_page_photo_removed` (entity `image`).

## Course feedbacks (zpětné vazby ke kurzům)

Package `internal/coursefeedbacks`, migration `000014`. Real quotes of course
participants, published only with their written consent. The consent itself stays
with the organisation; here is only its date, its form and the confirmation that
it covers exactly this text. A quote is signed by a profession or a general
description, never by a name.

| Endpoint | Purpose |
| --- | --- |
| `GET /v1/course-feedbacks` | Public: `{id, quote, signature, course}` of the first 6 published feedbacks, `Cache-Control: no-store` so that a withdrawn quote does not stay in a cache |
| `GET`, `POST /v1/admin/course-feedbacks` | List in the order of the website (`is_on_website` marks those among the first 6); create a draft at the end |
| `GET`, `PUT`, `DELETE /v1/admin/course-feedbacks/{id}` | Detail; replace all fields; **delete the row for good** (`204`) |
| `POST /v1/admin/course-feedbacks/{id}/publish`, `/unpublish` | `409` when already in that state |
| `PUT /v1/admin/course-feedbacks/order` | `{ids}`: every feedback exactly once; `409` when the list changed meanwhile |

- **Fields**: `quote` (required, 400 characters), `signature` (80), `course`
  (120, a text and not a reference), `consent_given_on` (`YYYY-MM-DD`, 2005 to
  today), `consent_form` (`paper`, `email` or `online_form`) and
  `consent_confirmed` (read only; a request confirms with `confirm_consent`).
- **Publishing** needs all of them and no working text marker; the database
  checks the consent too.
- **A new wording needs a new consent.** `PUT` compares the quote, signature and
  course with the stored ones. When one changed, only `confirm_consent: true` in
  the same request confirms the consent: without it a draft loses its
  confirmation and a published feedback is refused with an error on
  `consent_confirmed`. When none changed, an omitted `confirm_consent` keeps the
  confirmation and `false` takes it back. The names differ on purpose:
  `consent_confirmed` sent back from a response confirms nothing.
- **Withdrawn consent** is `DELETE`, a hard delete, not the soft delete of
  articles, courses or services. Nothing of the text stays in the tables. It stays in database backups
  until they expire, see `docs/_navrh/03-otevrene-otazky.md`, question 2.
- **Audit** (subject = entity = `course_feedback`): `course_feedback_created`,
  `course_feedback_updated` (`changed_fields`, names only),
  `course_feedback_published`, `course_feedback_unpublished`,
  `course_feedback_deleted` (`{was_published}`) and `course_feedbacks_reordered`
  (`{count, ids}`, without IDs of subject and entity). The quote, the signature,
  the course and the consent never appear in the audit or in logs.

## Media items (mediální výstupy)

Package `internal/mediaitems`, migration `000015`. Links to articles, interviews
and reports about Persefona in other media, shown on "Aktuality". Only links: no
text, picture, logo or preview of the medium is ever stored. There is no English
version, because "Aktuality" is not translated.

| Endpoint | Purpose |
| --- | --- |
| `GET /v1/media` | Public: `{id, outlet, title, date, kind, url}` of every published item, newest first |
| `GET`, `POST /v1/admin/media` | List of drafts and published items in the same order; create a draft |
| `GET`, `PUT`, `DELETE /v1/admin/media/{id}` | Detail; replace all fields; soft delete (`204`) |
| `POST /v1/admin/media/{id}/publish`, `/unpublish` | `409` when already in that state |

- **Order**: `date` descending, then `id` descending; there is no manual order.
- **Fields**, all required in a draft too: `outlet` (60 characters, written as
  the medium writes itself, e.g. MF DNES or iROZHLAS; its letter case is not
  checked), `title` (200, word for word as the medium published it), `date` (the
  day the medium published it, `YYYY-MM-DD`, 2005 to today), `kind` (30, free
  text) and `url` (2000).
- **Address**: only `https` with a domain name. A user name in front of the
  host, a port, an IP address, a local name, spaces and backslashes are refused.
  The scheme and the host are stored in lower case. The API checks only the form
  and never opens the address. An address can be listed once; a deleted item
  frees it.
- **Publishing**, and saving a published item, refuse a working
  text marker in `outlet`, `title` and `kind`.
- **Audit** (subject = entity = `media_item`): `media_item_created`,
  `media_item_updated` (`changed_fields`, names only), `media_item_published`,
  `media_item_unpublished` and `media_item_deleted` (`{was_published}`).

## Annual reports (výroční zprávy)

One report per year from 1990 to the current year (`annual_reports`,
migration `000008`, unique among non-deleted rows; a report on a future year
cannot exist yet), a draft until published. The title is not stored: the API
builds it as `Výroční zpráva {year}`. Publishing requires a PDF; the file of a
published report may be replaced and the change is public at once.

| Route | Description |
|---|---|
| `GET /v1/annual-reports` | Public: published reports, newest year first, no paging: `id`, `year`, `title`, `file_url`, `file_size_bytes`, `published_at`. `?lang=en` only changes the title to `Annual report {year}` |
| `GET /v1/admin/annual-reports` | Staff: every non-deleted report, newest first: also `status`, `created_at`, `updated_at`; without a file `file_url` and `file_size_bytes` are `null` |
| `POST /v1/admin/annual-reports` | `{year}` → draft without a file (`201`) |
| `GET /v1/admin/annual-reports/{id}` | Detail |
| `GET /v1/admin/annual-reports/{id}/file` | Staff preview of the PDF, also of a draft (session cookie; same headers as `/files/*` but `Cache-Control: no-store`); `404` without a file. The admin opens it in a new tab: a top-level GET carries the `SameSite=Lax` cookie |
| `PATCH /v1/admin/annual-reports/{id}` | `{year}`: change the year; the current year again changes nothing |
| `PUT /v1/admin/annual-reports/{id}/file` | Upload or replace the PDF: `multipart/form-data` with `file` |
| `POST …/{id}/publish`, `POST …/{id}/unpublish` | Publish (needs a file) / unpublish (`409` when already in that state) |
| `DELETE /v1/admin/annual-reports/{id}` | Soft delete (`204`); the year becomes free and the stored PDF is deleted after commit |

Validation errors (`400 {message, errors: [{field, message}]}`):
`year`: `Year is required.`, `Year must be between 1990 and the current year.`,
`An annual report for this year already exists.`; `file` on publish:
`Upload the PDF before publishing.`; `file` on upload:
`A PDF file is required in the "file" field.`,
`The PDF must not exceed 30 MB.`, `The file is not a valid PDF.`,
`Encrypted or password-protected PDFs are not accepted.`,
`The upload was interrupted. Try again.` The admin translates each message.

**PDF upload** (no new dependency, `internal/files`):

- At most 30 MiB. The body is capped with `http.MaxBytesReader` and read with
  `MultipartReader`; the `file` part is copied in 32 KiB chunks into a
  temporary file (`os.CreateTemp`, mode `0600`, in `UPLOAD_TEMP_DIR` or the
  system temporary directory) while its SHA-256 and size are computed. The
  copy stops one byte past the limit; the rest of the body is not read.
- The first 8 bytes must be `%PDF-1.x` or `%PDF-2.x` and are checked before
  anything is written. The last 1024 bytes must contain `%%EOF` and a valid
  `startxref`; the trailer (classic table) or cross-reference stream
  dictionary it points to (at most 64 KiB) must not have `/Encrypt`.
- A valid file is streamed to storage with its known size
  (`S3Store.PutStream`; minio-go uploads parts of 16 MiB and aborts a failed
  multipart upload) under a new key `annual-reports/{id}/{uuid}.pdf`. The
  temporary file is removed after every request, also after errors, an
  interrupted upload or a panic.
- At most two uploads run at a time (own gate, separate from image
  processing); waiting ends when the request does. The route has a 300 s
  timeout.
- Consistency as for images: the new object is written first and deleted
  again if the transaction fails; the previous object is deleted only after a
  confirmed commit. The original file name is never stored. PDF metadata
  (author, title) is not removed; the admin shows a checklist instead.
- Deeper checks for active content (JavaScript, `/Launch`, embedded files) are
  out of scope (see `docs/_navrh/03-otevrene-otazky.md`).

**Audit** (subject = entity = `annual_report`, same transaction):
`annual_report_created` (`{year}`), `annual_report_updated`
(`changed_fields`), `annual_report_file_uploaded` (`{replaced, size_bytes}`),
`annual_report_published`, `annual_report_unpublished`,
`annual_report_deleted` (`{was_published}`).

`GET /files/{key}` is public. It serves only keys matching
`annual-reports/{id}/{uuid}.pdf` or `documents/{id}/{uuid}.pdf` that are the
current file of a published, non-deleted record; a draft, an unpublished, replaced or deleted file and any
other key are `404`. Staff open drafts through
`GET /v1/admin/annual-reports/{id}/file`. Admin responses keep `file_url`, the
public address, which works only while the report is published. Headers: `Content-Type:
application/pdf`, `Content-Disposition: inline; filename="vyrocni-zprava-{year}.pdf"`
(opens in the browser instead of leaving a file in Downloads; Chrome on
Android downloads it anyway), `X-Content-Type-Options: nosniff`,
`Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`,
`Cross-Origin-Resource-Policy: same-site`, `Cache-Control: public,
max-age=31536000, immutable` and `ETag` = SHA-256 of the file; a matching
`If-None-Match` returns `304` without reading storage.

`PUBLIC_FILES_BASE_URL` must point at this route: `http://localhost:3001/files`
locally, `https://api.persefona.cz/files` in production.
`make test-integration` checks the lifecycle, object cleanup,
concurrent uploads and constraints against the test database (years
1991–1999, cleaned up afterwards).

## Pages, documents and placements

Package `internal/pages`, migration `000012`. **Pages** are Czech text pages
at `/informace/<slug>`, **documents** a shared library of PDFs, and
**placements** the places of the website with editable links: `legal` (the list
at `/informace`), `help_violence` and `help_anger` (the two tabs of "Jak
pomáháme") and `education` ("Vzdělávání").
Pages and documents have their own draft and published state. A draft may be
attached and placed; the website gets it only once it is published.

| Route | Description |
|---|---|
| `GET /v1/pages` | Public: `slug`, `title`, `updated_at` of every published page, for the sitemap |
| `GET /v1/pages/{slug}` | Public: also `lead`, `content_html`, `effective_on` and the published `documents`; a draft is `404` |
| `GET /v1/placements/{placement}` | Public: published items in order, `kind` `page` (with `slug`) or `document` (with `file_url`, `file_size_bytes`), `title`, `language` |
| `GET`, `POST /v1/admin/pages`; `GET`, `PUT`, `DELETE …/{id}` | Staff: list (without texts), draft, detail, replace texts, soft delete |
| `PUT /v1/admin/pages/{id}/documents` | `{document_ids}`: the whole list of attachments in order, at most 20 |
| `GET`, `POST /v1/admin/documents`; `GET`, `PUT`, `DELETE …/{id}` | Staff: `title`, `language` (`cs`, `en`, of the PDF itself), `used_in` (`pages`, `placements`) |
| `PUT`, `GET /v1/admin/documents/{id}/file` | Upload or replace the PDF; staff preview, also of a draft. Same rules as annual reports |
| `POST …/{id}/publish`, `…/{id}/unpublish` | Pages and documents (`409` when already in that state) |
| `PUT /v1/admin/pages/{id}/placements`, `PUT /v1/admin/documents/{id}/placements` | `{placements: ["legal", …]}`: every place of one record at once. A new link goes to the end of its list, the order of the others stays; a full list is an error at `placements[i]` |
| `GET`, `PUT /v1/admin/placements/{placement}` | `{items: [{kind, id}]}`: the whole content in order, at most 50 |

- **Limits**: page and document title 120 characters, lead 300,
  `content_html` 100 000 characters of HTML (article profile), `effective_on`
  `YYYY-MM-DD` from 1990 to 2100.
- **Publishing a page** needs a lead (also the meta description) and a text;
  **a document** needs its PDF. `[PRACOVNÍ TEXT]` and `[WORKING DRAFT]` in the
  title, lead or text block publishing and saving a published record. **What a
  PDF says is not checked.**
- **Slug**: made from the title by the article rules, follows it until the
  first publication and is fixed afterwards. It stays reserved after a delete.
- **System pages** (`system_key` `privacy`, `recognise_violence`) are created
  empty by the migration, keep their slug and cannot be deleted.
- **In use** (`409`): a document on a page or in a placement (`Document is in
  use.`), a page in a placement (`Page is in use.`). Deleting a page releases
  its documents.
- **Files**: keys `documents/{id}/{uuid}.pdf`, served by `GET /files/*` only
  for a published document, with a file name made from the title.
- **Audit** (same transaction; subject = entity): `page_created`,
  `page_updated` (`{changed_fields, slug_changed}`), `page_published`,
  `page_unpublished`, `page_deleted` (`{was_published, removed_documents}`),
  `page_documents_changed` (`{added, removed, reordered, ids}`),
  `document_created` (`{language}`), `document_updated` (`{changed_fields}`),
  `document_file_uploaded` (`{replaced, size_bytes}`), `document_published`,
  `document_unpublished`, `document_deleted` (`{was_published}`) and
  `placement_changed` (no ID, `{placement, added, removed, reordered, ids}`
  with items as `page:3` and `document:7`; one event per changed place). A save that changes nothing logs
  nothing.

## Stored HTML

Every formatted text goes through its profile in `internal/richtext`, which
applies the allowlist and then repairs the markup with the parser browsers use
(`golang.org/x/net/html`): unclosed tags are closed, wrongly nested ones
reordered. This repeats until nothing changes, at most 5 times, so saving a
stored text again never changes it. Markup that cannot be repaired is refused:
`400` on the field, `The formatting is broken and could not be repaired.
Remove the formatting and try again.`

## Cover images

`PUT /v1/admin/articles/{id}/cover` takes `multipart/form-data` with exactly
the field `file`; `DELETE` on the same path removes the cover. Both require the
staff session and `X-Requested-With`, and return the updated article (`200`).

- **Input**: JPEG, PNG or WebP, detected by decoding the bytes; the file name
  and declared MIME type are ignored. At most 10 MiB and 8000×8000 pixels. The
  body is read with a hard cap, and dimensions are checked from the header
  before the image is decoded. Invalid, unsupported, empty or oversized files
  are `400` validation errors on the field `file`.
- **Output**: two freshly encoded JPEGs (quality 82), center-cropped to 16:10:
  `card.jpg` 800×500 and `detail.jpg` 1600×1000 (smaller sources are scaled
  up). Transparency is flattened onto white. No source metadata (EXIF, GPS,
  ICC, comments) survives. For JPEG sources the EXIF orientation is applied
  before cropping and scaling, so the variants match what the camera showed.
- **Keys**: every upload gets a new base key `articles/{id}/{uuid}`, so URLs
  change on replacement and can be cached as immutable.
- **Publishing rule**: a published article must already have a non-blank
  Czech `cover_image_alt` before a cover can be uploaded.
- **Consistency**: the new objects are uploaded first; the key update and its
  audit event (`article_cover_uploaded` / `article_cover_removed`) are one
  transaction, and an audit failure rolls the change back. If the transaction
  fails, only the new objects are deleted (best effort). Previous objects are
  deleted only after a confirmed commit; failures are logged and never undo the
  committed change. If the commit outcome is unknown, nothing is deleted.
  Soft-deleted articles cannot be changed, so their objects are never deleted.
- **Errors**: `404` unknown/deleted article, `503` when object storage is not
  configured or fails. Responses never contain storage details.

`GET /images/{key}` is public (no session, no `X-Requested-With`). It serves
only generated variant keys: article covers (`articles/{id}/{uuid}/card.jpg`
or `detail.jpg`) and the photos of "Kdo jsme" and "Vzdělávání" (`pages/about/{uuid}/md.jpg` or
`lg.jpg`, `pages/education/…`); everything else is `404`. Responses are `image/jpeg` with
`Content-Length`, `ETag`, `X-Content-Type-Options: nosniff` and
`Cache-Control: public, max-age=31536000, immutable`; a matching
`If-None-Match` returns `304`. Missing objects are `404`, storage problems
`503`.

`PUBLIC_IMAGES_BASE_URL` must point at this route: `http://localhost:3001/images`
locally, `https://api.persefona.cz/images` in production. No Garage website
endpoint is used.

### Object storage configuration

| Variable | Description |
|---|---|
| `S3_ENDPOINT` | `http(s)://host[:port]` of the S3 API, e.g. `http://localhost:9001` for local Garage |
| `S3_ACCESS_KEY_ID` / `S3_SECRET_ACCESS_KEY` | Key with read/write access to the bucket (locally the `GARAGE_*` key pair) |
| `S3_BUCKET` | Bucket name, `persefona` locally |
| `S3_ADDRESSING_STYLE` | Optional: `path` (default, local Garage) or `virtual-hosted` (bucket in the hostname) |
| `S3_REGION` | Optional signing region; leave blank to let the SDK discover it |

With no S3 variables set the API starts without image storage; otherwise all
four base variables are required. For a virtual-hosted Railway Bucket, set
`S3_ADDRESSING_STYLE=virtual-hosted`, use the base endpoint without the bucket
prefix and set `S3_REGION` to the region listed in the bucket credentials.
`/ready` checks access to the bucket; separately upload, view and delete a
test image before switching the public web to the new API. Credentials, the
endpoint and raw S3 errors are never logged or returned.
