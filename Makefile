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
	swag init -g main.go -d ./cmd/api,./internal/auth,./internal/articles,./internal/courses,./internal/aboutpage,./internal/contactspage,./internal/annualreports,./internal/support,./internal/pages,./internal/services,./internal/images,./internal/files,./internal/health,./internal/translation,./internal/domain --parseInternal --v3.1 --outputTypes json,yaml --output docs

.PHONY: lint
lint:
	golangci-lint run

.PHONY: format
format:
	golangci-lint fmt

.PHONY: test
test:
	go test ./...

.PHONY: test-integration
test-integration:
	@$(LOAD_ENV); go test -tags integration -count=1 ./...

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
