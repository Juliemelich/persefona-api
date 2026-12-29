# Run local Go commands on the same toolchain as the Dockerfile: GOTOOLCHAIN=auto
# never downgrades a newer system Go to the go.mod toolchain line on its own.
export GOTOOLCHAIN := $(shell awk '/^toolchain/ {print $$2}' go.mod)

# Loads .env (if present) into the recipe's shell without echoing values.
LOAD_ENV = set -a; [ -f .env ] && . ./.env; set +a

# Refuses to run unless DB_CONNECTION_STRING points at a local database.
REQUIRE_LOCAL_DB = case "$$DB_CONNECTION_STRING" in \
	*@localhost:*|*@localhost/*|*@127.0.0.1:*|*@127.0.0.1/*) ;; \
	*) echo "DB_CONNECTION_STRING must target the local development database (localhost/127.0.0.1)" >&2; exit 1 ;; \
	esac

.PHONY: dev
dev:
	air

# Writes OpenAPI 3.1 JSON/YAML to docs/. No Go file is generated, so the API
# binary gains no swag runtime dependency.
.PHONY: generate-docs
generate-docs:
	swag init -g main.go -d ./cmd/api,./internal/auth,./internal/articles,./internal/courses,./internal/aboutpage,./internal/contactspage,./internal/annualreports,./internal/support,./internal/pages,./internal/services,./internal/educationpage,./internal/coursefeedbacks,./internal/mediaitems,./internal/images,./internal/files,./internal/health,./internal/translation,./internal/domain --parseInternal --v3.1 --outputTypes json,yaml --output docs

.PHONY: lint
lint:
	golangci-lint run

.PHONY: format
format:
	golangci-lint fmt

# Unit tests: no database, Valkey or object storage.
.PHONY: test
test:
	go test ./...

# The database of the integration tests, in the same local container as the
# development one. Repeatable: creates it only when it is missing and never
# touches another database. The tests apply the migrations themselves.
define CREATE_TEST_DB_SQL
SELECT 'CREATE DATABASE persefona_test'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'persefona_test')\gexec
endef
export CREATE_TEST_DB_SQL

.PHONY: test-db
test-db:
	@printf '%s\n' "$$CREATE_TEST_DB_SQL" | docker compose exec -T db psql -X -v ON_ERROR_STOP=1 -U postgres -d postgres

# Run by hand only, never from another target: deletes the test database, e.g.
# with leftovers of an interrupted run, and creates it empty again. The name is
# written out on purpose, so no variable can point the DROP elsewhere.
.PHONY: test-db-reset
test-db-reset:
	@echo "Deleting the database persefona_test in the local db container (the development database persefona stays untouched):"
	@docker compose exec -T db psql -X -v ON_ERROR_STOP=1 -U postgres -d postgres -c "SELECT datname AS deleting, pg_size_pretty(pg_database_size(datname)) AS size FROM pg_database WHERE datname = 'persefona_test'"
	docker compose exec -T db psql -X -v ON_ERROR_STOP=1 -U postgres -d postgres -c 'DROP DATABASE IF EXISTS persefona_test WITH (FORCE)'
	@$(MAKE) --no-print-directory test-db

# The tests get only the test database and the test Valkey address (they select
# logical database 1 there); the development targets are removed from their
# environment. lib/pq reads the password from PGPASSWORD.
.PHONY: test-integration
test-integration: test-db
	@$(LOAD_ENV); \
	PGPASSWORD="$$POSTGRES_PASSWORD" \
	TEST_DB_CONNECTION_STRING="postgres://postgres@localhost:$${POSTGRES_PORT:-5434}/persefona_test?sslmode=disable" \
	TEST_VALKEY_ADDRESS="localhost:$${VALKEY_PORT:-6380}" \
	env -u DB_CONNECTION_STRING -u POSTGRES_PASSWORD -u VALKEY_ADDRESS -u VALKEY_USERNAME -u VALKEY_PASSWORD \
		-u S3_ENDPOINT -u S3_ACCESS_KEY_ID -u S3_SECRET_ACCESS_KEY -u S3_BUCKET \
		go test -tags integration -count=1 ./...

.PHONY: migrate
migrate:
	@$(LOAD_ENV); $(REQUIRE_LOCAL_DB); migrate -path migrations -database "$$DB_CONNECTION_STRING" up

.PHONY: seed-admin
seed-admin:
	@$(LOAD_ENV); $(REQUIRE_LOCAL_DB); go run ./cmd/seed-admin

.PHONY: seed-articles
seed-articles:
	@$(LOAD_ENV); $(REQUIRE_LOCAL_DB); go run ./cmd/seed-articles

.PHONY: seed-courses
seed-courses:
	@$(LOAD_ENV); $(REQUIRE_LOCAL_DB); go run ./cmd/seed-courses

.PHONY: seed-support
seed-support:
	@$(LOAD_ENV); $(REQUIRE_LOCAL_DB); go run ./cmd/seed-support

.PHONY: seed-annual-reports
seed-annual-reports:
	@$(LOAD_ENV); $(REQUIRE_LOCAL_DB); go run ./cmd/seed-annual-reports

.PHONY: seed-pages
seed-pages:
	@$(LOAD_ENV); $(REQUIRE_LOCAL_DB); go run ./cmd/seed-pages

.PHONY: seed-services
seed-services:
	@$(LOAD_ENV); $(REQUIRE_LOCAL_DB); go run ./cmd/seed-services

.PHONY: seed-education
seed-education:
	@$(LOAD_ENV); $(REQUIRE_LOCAL_DB); go run ./cmd/seed-education

.PHONY: seed-media
seed-media:
	@$(LOAD_ENV); $(REQUIRE_LOCAL_DB); go run ./cmd/seed-media
