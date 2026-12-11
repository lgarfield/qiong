COMPOSE ?= docker-compose
GO ?= go
GOOSE := .local/bin/goose
GOOSE_VERSION := v3.30.2

.PHONY: deps-up deps-down build-go check-go dev dev-auth-config dev-mailpit-address dev-mailpit-ui-address install-goose migrate-up check-auth-storage check-auth-delivery

deps-up:
	$(COMPOSE) --env-file .env.local up -d --wait --wait-timeout 45

deps-down:
	$(COMPOSE) --env-file .env.local down

build-go:
	mkdir -p .local/bin
	$(GO) build -o .local/bin/qiong-api ./cmd/api
	$(GO) build -o .local/bin/qiong-worker ./cmd/worker

check-go:
	$(GO) test ./...

install-goose:
	GOBIN="$(CURDIR)/.local/bin" $(GO) install -tags='no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb' github.com/pressly/goose/v3/cmd/goose@$(GOOSE_VERSION)

migrate-up:
	@test -n "$$QIONG_MIGRATION_DATABASE_URL" || { echo 'Set QIONG_MIGRATION_DATABASE_URL'; exit 1; }
	@GOOSE_DRIVER=postgres GOOSE_DBSTRING="$$QIONG_MIGRATION_DATABASE_URL" $(GOOSE) -env=none -dir db/migrations -table goose_db_version up

check-auth-storage:
	@test -x "$(GOOSE)" || { echo 'Run make install-goose first'; exit 1; }
	GOCACHE="$${GOCACHE:-$(CURDIR)/.local/go-build}" \
	QIONG_AUTH_TEST_COMPOSE="$(COMPOSE)" QIONG_GOOSE_BIN="$(CURDIR)/$(GOOSE)" \
	$(GO) test -count=1 -v ./internal/auth/authstore

check-auth-delivery:
	bash scripts/check-auth-delivery.sh

dev:
	bash scripts/dev.sh

dev-auth-config:
	@GOCACHE="$${GOCACHE:-$(CURDIR)/.local/go-build}" QIONG_DEV_COMPOSE="$(COMPOSE)" $(GO) run ./scripts/devauth

dev-mailpit-address:
	@$(COMPOSE) --env-file .env.local port mailpit 1025

dev-mailpit-ui-address:
	@$(COMPOSE) --env-file .env.local port mailpit 8025
