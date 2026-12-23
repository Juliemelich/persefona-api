# persefona-api

Go REST API for Persefona. Scope on `main`: health/readiness, staff authentication including own-profile changes, the audit log, the articles API (public list/detail, staff-authenticated admin CRUD with publish/unpublish/soft delete, cover images served via `/images/*`), the courses API (public catalogue; staff-authenticated admin CRUD with publish/unpublish/soft delete and the public order via `PUT /v1/admin/courses/order`), the "Kdo jsme" page (single always-public row: `GET /v1/about-page`, admin `GET`/`PATCH /v1/admin/about-page`, photo `PUT`/`DELETE /v1/admin/about-page/image`), and annual reports (public `GET /v1/annual-reports`; staff-authenticated admin CRUD of the year, streamed PDF upload `PUT /v1/admin/annual-reports/{id}/file`, publish/unpublish/soft delete; PDFs served via `/files/*` only for published reports and via `GET /v1/admin/annual-reports/{id}/file` for staff). Current state: `docs/_navrh/04-stav-projektu.md`.

Shared workflow for all three Persefona repos (git, Docker, reference repos, final report): `docs/_navrh/00-pracovni-postup.md`.

## Commands

- `make dev` — run local server on port 3001 with Air.
- `make lint` — golangci-lint.
- `make test` — `go test ./...`.
- `make test-integration` — also runs Valkey store/throttle tests (needs `VALKEY_ADDRESS`).
- `make format` — format with the repository's configured Go formatters.
- `make generate-docs` — regenerate OpenAPI 3.1 JSON/YAML in `docs/` with swag (no Go file, no runtime dependency).
- `make seed-admin` — securely create the initial staff account; never accept or log a password as a command argument.
- `make seed-articles` — insert the 9 public placeholder articles into the local database; requires an existing staff account and refuses conflicting rows.
- `make seed-annual-reports` — insert three local drafts (2022–2024) with small generated test PDFs; repeatable, refuses a non-local S3 endpoint. The PDFs are not real reports.
- `make seed-courses` — insert the six sample courses of the website into the local database as drafts at the end of the order; repeatable, refuses a different course on a seed slug. Local only: most of their texts are sample content that must not reach production.
- `docker compose up -d` — local PostgreSQL, Valkey, Garage S3-compatible service.
- `make migrate` (or `migrate -path migrations -database "$DB_CONNECTION_STRING" up`) — local migration only.

The Makefile pins `GOTOOLCHAIN` to the `toolchain` line in `go.mod`, so run Go commands through `make`. Call `go` directly only with `GOTOOLCHAIN=go1.26.11`.

## Local ports

Use API 3001, admin 5174, PostgreSQL 5434, Valkey 6380, and Garage 9001.
The API uses 3001 instead of the M2safe reference port 3000 because the existing M2safe API occupies host port 3000 on this workstation.
Locally set `CORS_ALLOWED_ORIGINS=http://localhost:5174` and admin `PUBLIC_API_BASE_URL=http://localhost:3001`.

## Architecture and dependencies

Reference repos and their roles are listed in `docs/_navrh/00-pracovni-postup.md`. Primary: `M2safe/m2safe-api` (domain packages, `database.InTx` and `Querier`, audit subject/entity, swag; `internal/aboutpage` is the single-page pattern), even though its module path is still `github.com/lemonitech/real-invest-point-api`. Supplementary: `Resot/resot-api`. Module path here is `github.com/Juliemelich/persefona-api`. The Go toolchain comes from `go.mod` (pinned via the Makefile). Keep PostgreSQL, Valkey, and Garage in local Compose. No email or Sentry in this phase. Do not add dependencies without approval. Approved additions: `github.com/microcosm-cc/bluemonday` (HTML sanitization in `internal/richtext`).

## Security requirements

- Admin session uses Secure, HttpOnly, SameSite=Lax cookies; no localStorage tokens.
- CORS uses an explicit origin allowlist and credentials; never wildcard with credentials.
- Require `X-Requested-With` on every mutating request, including auth mutations; no form CSRF tokens.
- Login rate limit: five failed attempts per normalized account + client IP within 15 minutes, then apply a temporary delay/block using Valkey. Do not expose whether an account exists; login errors are uniform.
- Follow the reference auth mechanisms: 15-minute HS256 access token, 7-day refresh token, rotating token family, HMAC-SHA256 refresh-token hashes, bcrypt cost 12.
- The sole initial account is provisioned by CLI/Make target. The schema must support additional accounts later, but do not implement invitations, roles, public registration, email flows, or password reset.
- Every state mutation writes its audit event with `audit.Service.LogEvent(ctx, tx, ...)` in the same transaction; an audit failure rolls the change back. Article events: `article_created`, `article_updated`, `article_published`, `article_unpublished`, `article_deleted`, `article_cover_uploaded`, `article_cover_removed` (actor = staff, subject/entity = article). Course events: `course_created`, `course_updated` (metadata `changed_fields`, names only), `course_published`, `course_unpublished`, `course_deleted` (subject/entity = course), and `courses_reordered` (one event per order change, subject `course` and entity `course` without IDs, metadata `{count, ids}` with the numeric course IDs in the new order). About page events (subject `about_page`, subject ID 1): `about_page_updated` (entity `about_page` ID 1, metadata `changed_fields`, names only; a PATCH that changes nothing logs nothing), `about_page_photo_uploaded` (entity `image` without ID, metadata `{replaced, alt_changed}`) and `about_page_photo_removed` (entity `image` without ID). Annual report events (subject = entity = `annual_report`): `annual_report_created` (`{year}`), `annual_report_updated` (`changed_fields`), `annual_report_file_uploaded` (`{replaced, size_bytes}`), `annual_report_published`, `annual_report_unpublished`, `annual_report_deleted` (`{was_published}`); the stored object is deleted only after the commit. Staff events: `staff_bootstrapped`, `staff_email_changed`, `staff_password_changed`. As in `m2safe-api`: the subject is the top-level record the change belongs to, the entity is the record touched directly (e.g. an image of a page); when they are the same record, subject == entity. Add new actions, entities and subjects as constants in `internal/audit/model.go`. Never put article content, secrets, tokens or cookies in audit metadata or logs.

## Database and scope

Migrations: `000001` staff, `000002` audit_logs, `000003` articles + article_translations, `000004` articles cover image key, `000005` staff session version, `000006` courses, `000007` about_page (single row inserted by the migration with the text moved from the website and the 2020 figures), `000008` annual_reports (one report per year among non-deleted rows; publishing requires a file). Add new tables only within an approved task. Article slugs are globally unique across all translations; they follow the title until first publication and are preserved afterwards. `content_html` is sanitized at write time with the exact, binding allowlist in `internal/richtext` (`SanitizeArticleHTML`): elements `p`, `br`, `strong`, `em`, `h2`, `h3`, `ul`, `ol`, `li`, and `blockquote`; only `a[href]` is allowed, with protocols `http`, `https`, and `mailto`. No other elements or attributes are permitted, especially no `img`, `style`, `id`, or `class`. The "Kdo jsme" `text_html` uses a second profile, `richtext.SanitizeAboutHTML`: a strict subset of the article allowlist with exactly `p`, `br`, `strong`, `em`, and `a[href]` (`http`, `https`, `mailto`); no headings, lists, quotes or relative links (the annual-reports link is a fixed sentence in the website code). Its admin editor (`persefona-admin` `src/lib/tiptap/about-editor.ts`, pinned to the subset by `about-editor.svelte.spec.ts`) offers only Bold, Italic and Link. The admin never shows the English validation messages: it translates the known ones (for the "Kdo jsme" page in `src/lib/about/about-form.ts` and `about-photo.ts`), so a new or reworded message needs its Czech translation there too. Each API allowlist and its Persefona admin TipTap extension configuration are one contract, not separate decisions. Any editor extension enabled later must match its profile exactly and both sides must be updated and reviewed together, or the API may silently strip formatting the editor allows. Images (`internal/images`) are processed per profile: `cover` (article covers, card 800 and detail 1600 px cropped to 16:10) and `page_photo` (page photos, md up to 960 and lg up to 1920 px wide, aspect ratio kept, never enlarged); `/images/*` serves only the generated variant keys of each profile prefix (`articles/…`, `pages/about/…`). Documents (`internal/files`): annual report PDFs up to 30 MiB are streamed to a `0600` temp file (`UPLOAD_TEMP_DIR`, default the OS temp dir) and checked there (signature, `%%EOF`, `startxref`, no `/Encrypt`), at most two at once, never read whole into memory; keys `annual-reports/<id>/<uuid>.pdf`. `/files/*` serves only such keys and only for a published, non-deleted report (otherwise 404), `inline` with a neutral file name, `nosniff`, `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'` and an sha256 `ETag`; the staff route adds `Cache-Control: no-store`. The report year runs from 1990 to the current year. The admin translates the English validation messages of annual reports in `src/lib/annual-reports/annual-report-form.ts`. All migration commands target only the local development database. `/health` must be usable without authentication.

## Git and external systems

Git workflow, Docker rules and the final report: see `docs/_navrh/00-pracovni-postup.md`. Do not configure remotes or access GitHub/Railway. Keep generated secrets and `.env` out of Git.
