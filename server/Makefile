SHELL := /bin/bash

TEST_DATABASE_URL ?= postgres://together:together@localhost:5432/together_test?sslmode=disable

.PHONY: help tools generate migrate-up migrate-down migrate-status migration build test test-integration lint run-api run-worker up down logs backup

help: ## Show targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-18s %s\n", $$1, $$2}'

tools: ## Install goose and sqlc
	go install github.com/pressly/goose/v3/cmd/goose@v3.24.3
	go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1

generate: ## Regenerate sqlc code from sql/queries + sql/schema
	sqlc generate

migrate-up: ## Apply migrations to DATABASE_URL
	go run ./cmd/migrate up

migrate-down: ## Roll back one migration
	go run ./cmd/migrate down

migrate-status: ## Show migration status
	go run ./cmd/migrate status

migration: ## Create a new migration: make migration name=add_scores
	goose -dir sql/schema create $(name) sql

build: ## Build all binaries into ./bin
	CGO_ENABLED=0 go build -o bin/ ./cmd/...

test: ## Unit tests
	go test ./...

test-integration: ## Unit + end-to-end tests (needs a throwaway Postgres DB)
	TEST_DATABASE_URL=$(TEST_DATABASE_URL) go test -race -count=1 ./...

lint: ## go vet + check sqlc output is up to date
	go vet ./...
	sqlc diff

run-api: ## Run the API locally
	go run ./cmd/api

run-worker: ## Run the worker locally
	go run ./cmd/worker run

up: ## docker compose up (without the tunnel)
	docker compose up -d --build

down: ## docker compose down
	docker compose down

logs: ## Follow api + worker logs
	docker compose logs -f api worker

backup: ## pg_dump the database into ./backups
	mkdir -p backups
	docker compose exec -T postgres pg_dump -U $${POSTGRES_USER:-together} -Fc $${POSTGRES_DB:-together} > backups/together-$$(date +%Y%m%d-%H%M).dump
