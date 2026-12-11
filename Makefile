export PATH := $(HOME)/.local/go/bin:$(HOME)/go/bin:$(PATH)

SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

GO := go
GOOSE := goose
SQLC := sqlc

MIGRATION_DIR := db/migrations
MIGRATE_DB_URL ?= postgres://finos_migrator:finos_migrator_dev@localhost:5432/finos?sslmode=disable
APP_DB_URL ?= postgres://finos_app:finos_app_dev@localhost:5432/finos?sslmode=disable

.PHONY: help up down sqlc migrate-status migrate-up migrate-down test test-unit test-integration build run-api run-worker desk check-confirm-host

help:
	@echo "FinOS Makefile Targets:"
	@echo "  up                Start Postgres (pgvector) & MinIO via docker compose"
	@echo "  down              Stop docker compose services"
	@echo "  sqlc              Regenerate typed Go queries via sqlc"
	@echo "  migrate-status    Show goose migration status"
	@echo "  migrate-up        Apply migrations (enforces DB_CONFIRM_HOST guard)"
	@echo "  migrate-down      Rollback last migration (enforces DB_CONFIRM_HOST guard)"
	@echo "  test              Run all unit and integration tests"
	@echo "  test-unit         Run fast unit tests without DB"
	@echo "  test-integration  Run PostgreSQL RLS & audit integration tests"
	@echo "  build             Build cmd/api and cmd/worker binaries"
	@echo "  run-api           Run HTTP API server"
	@echo "  run-worker        Run River background worker"
	@echo "  desk              Run the FinOS desk (Next.js) on :3000"

check-confirm-host:
	@target_host=$$(python3 -c 'import sys,urllib.parse as u; print(u.urlparse(sys.argv[1]).hostname or "")' "$(MIGRATE_DB_URL)"); \
	if [[ "$$target_host" != "localhost" && "$$target_host" != "127.0.0.1" && "$$target_host" != "::1" ]]; then \
		if [[ -z "$$DB_CONFIRM_HOST" ]]; then \
			echo "ERROR: Refusing to migrate non-local host '$$target_host' without DB_CONFIRM_HOST=$$target_host"; \
			exit 1; \
		fi; \
		if [[ "$$DB_CONFIRM_HOST" != "$$target_host" ]]; then \
			echo "ERROR: DB_CONFIRM_HOST ('$$DB_CONFIRM_HOST') does not match target host ('$$target_host')"; \
			exit 1; \
		fi; \
	fi; \
	echo "DB_CONFIRM_HOST guard passed for host '$$target_host'."

up:
	docker compose up -d

down:
	docker compose down

sqlc:
	$(SQLC) generate

migrate-status:
	$(GOOSE) -dir $(MIGRATION_DIR) postgres "$(MIGRATE_DB_URL)" status

migrate-up: check-confirm-host
	$(GOOSE) -dir $(MIGRATION_DIR) postgres "$(MIGRATE_DB_URL)" up

migrate-down: check-confirm-host
	$(GOOSE) -dir $(MIGRATION_DIR) postgres "$(MIGRATE_DB_URL)" down

test-unit:
	$(GO) test -race -short ./...

test-integration:
	FINOS_TEST_DB_URL="$(APP_DB_URL)" FINOS_TEST_MIGRATE_URL="$(MIGRATE_DB_URL)" $(GO) test -race -v ./internal/ledger/... ./internal/platform/...

test:
	FINOS_TEST_DB_URL="$(APP_DB_URL)" FINOS_TEST_MIGRATE_URL="$(MIGRATE_DB_URL)" $(GO) test -race ./...

build:
	$(GO) build -o bin/finos-api ./cmd/api
	$(GO) build -o bin/finos-worker ./cmd/worker

run-api:
	$(GO) run ./cmd/api

run-worker:
	$(GO) run ./cmd/worker

desk:
	cd web && npm run dev
