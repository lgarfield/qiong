COMPOSE ?= docker-compose
GO ?= go

.PHONY: deps-up deps-down build-go check-go dev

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

dev:
	bash scripts/dev.sh
