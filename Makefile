.PHONY: build build-web run test clean migrate-up migrate-down docker-build docker-up docker-down lint map-check

APP_NAME := madok-media
BUILD_DIR := /tmp/build

# The frontend is part of the build: the server serves web/dist from disk
# (WEB_DIR), and a Go-only rebuild silently ships a stale UI.
build: build-web ## Build the frontend bundle and the application binary
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=1 go build -o $(BUILD_DIR)/$(APP_NAME) ./cmd/server

build-web: ## Build the frontend bundle (web/dist)
	cd web && npm run build

run: build ## Run the application locally
	$(BUILD_DIR)/$(APP_NAME)

test: map-check ## Run all unit tests (+ project map validation)
	go test -race -count=1 ./...

map-check: ## Validate the project map (docs/map/*.json): schema, limits, anchors
	go run ./tools/mapcheck

test-integration: ## Run integration tests (requires a UTF-8 PostgreSQL on localhost:5432)
	# -p 1 serialises packages: they share one DB and TRUNCATE in setup.
	go test -tags=integration -p 1 -count=1 ./...

clean: ## Remove build artifacts
	rm -rf $(BUILD_DIR) $(APP_NAME) server *.exe

lint: ## Run golangci-lint
	golangci-lint run ./...

# ── Database migration helpers ────────────────────────────────────────
MIGRATIONS_PATH ?= ./migrations
DATABASE_URL    ?= postgres://appuser:apppass@localhost:5432/streaming_media?sslmode=disable

migrate-up: ## Apply pending migrations
# Note: migrate-up/down use `go run` for standalone CLI invocation.
# In production, migrations are applied automatically on app startup via db.New().
migrate-up: ## Apply pending migrations (standalone — no app needed)
	GOTOOLCHAIN=local MIGRATIONS_PATH=$(MIGRATIONS_PATH) DATABASE_URL=$(DATABASE_URL) \
		go run github.com/golang-migrate/migrate/v4/cmd/migrate@v4.18.1 -path $(MIGRATIONS_PATH) -database "$(DATABASE_URL)" up

migrate-down: ## Rollback one migration step (standalone)
	GOTOOLCHAIN=local MIGRATIONS_PATH=$(MIGRATIONS_PATH) DATABASE_URL=$(DATABASE_URL) \
		go run github.com/golang-migrate/migrate/v4/cmd/migrate@v4.18.1 -path $(MIGRATIONS_PATH) -database "$(DATABASE_URL)" down 1

migrate-force: ## Force migration version (emergency only)
	@echo "WARNING: This can corrupt your database schema!"
	@read -p "Type 'YES' to confirm: " ans && [ "$$ans" = "YES" ] || exit 1
	@[ -n "$(VERSION)" ] || { echo "Usage: make migrate-force VERSION=<n>"; exit 1; }
	MIGRATIONS_PATH=$(MIGRATIONS_PATH) DATABASE_URL=$(DATABASE_URL) \
		go run github.com/golang-migrate/migrate/v4/cmd/migrate@v4.18.1 -path $(MIGRATIONS_PATH) -database "$(DATABASE_URL)" force $(VERSION)

# ── Docker / Podman helpers ───────────────────────────────────────────
docker-build: ## Build podman image
	podman build --tag madok-media:latest -f containers/Containerfile .

docker-up: docker-build ## Start all services via compose
	podman-compose -f containers/compose.yml up -d

docker-down: ## Stop services (KEEPS volumes: DB + backups survive)
	podman-compose -f containers/compose.yml down

docker-nuke: ## Stop services AND delete all data volumes (DB + backups) — irreversible
	@echo "WARNING: This deletes the database AND its backups."
	@read -p "Type 'YES' to confirm: " ans && [ "$$ans" = "YES" ] || exit 1
	podman-compose -f containers/compose.yml down -v

