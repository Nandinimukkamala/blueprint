# All tool caches live inside this folder (nothing is written to ~/go or ~/.cache).
ROOT := $(CURDIR)
export GOPATH := $(ROOT)/.cache/go
export GOCACHE := $(ROOT)/.cache/go-build
export GOFLAGS := -mod=mod
export GOTOOLCHAIN := local
export npm_config_cache := $(ROOT)/.cache/npm
export npm_config_update_notifier := false
export npm_config_fund := false
export npm_config_audit := false

# An API_PORT given by the caller (environment or command line) beats the one in .env.
CALLER_API_PORT := $(API_PORT)
-include .env
export
ifneq ($(CALLER_API_PORT),)
API_PORT := $(CALLER_API_PORT)
endif

# Host-side URLs for the compose Postgres (published on 127.0.0.1 only).
HOST_DB := postgres://$(POSTGRES_USER):$(POSTGRES_PASSWORD)@127.0.0.1:$(POSTGRES_PORT)/$(POSTGRES_DB)?sslmode=disable
TEST_DB := postgres://$(POSTGRES_USER):$(POSTGRES_PASSWORD)@127.0.0.1:$(POSTGRES_PORT)/$(POSTGRES_DB)_test?sslmode=disable

.PHONY: e2e-perf bench perf secrets-scan clean-test-data e2e-timing eval-baseline up down db migrate test test-int lint eval eval-ablation llmcheck dev-api dev-worker dev-web web-install test-web lint-web build-web

up: ## start the whole stack
	docker compose up -d --build

down:
	docker compose down

db: ## start only Postgres and wait until healthy
	docker compose up -d --wait postgres

migrate: db ## apply migrations (idempotent)
	@cd backend && DATABASE_URL='$(HOST_DB)' go run ./cmd/migrate

test: ## unit tests, no network and no database
	cd backend && go test ./...

test-int: db ## integration tests against a throwaway database in the compose Postgres
	docker compose exec -T postgres psql -U $(POSTGRES_USER) -d postgres -tc "select 1 from pg_database where datname='$(POSTGRES_DB)_test'" | grep -q 1 || \
		docker compose exec -T postgres psql -U $(POSTGRES_USER) -d postgres -c "create database $(POSTGRES_DB)_test"
	@cd backend && TEST_DATABASE_URL='$(TEST_DB)' go test -tags integration -count=1 -p 1 -run '$(RUN)' ./...

lint:
	cd backend && go vet ./... && test -z "$$(gofmt -l .)"

# Real provider smoke test: make llmcheck PROMPT="say hi". Never part of make test.
llmcheck:
	@cd backend && go run ./cmd/llmcheck "$(or $(PROMPT),say hi)"

# Runs the REAL model through the running stack (make up, LLM_PROVIDER=gemini), 3 runs per sample with the LLM cache emptied before each, and writes eval/results.md.
# Flags go through EVAL_ARGS, e.g. make eval EVAL_ARGS=-reuse-cache
eval:
	@cd backend && go run ./cmd/eval -api http://127.0.0.1:$(API_PORT) -samples ../sample -out ../eval/results.md -db '$(HOST_DB)' $(EVAL_ARGS)

# Runs the eval with skills on and off (restarts api and worker twice) and writes both tables to eval/results.md.
eval-baseline:
	@cd backend && go run ./cmd/eval -api http://127.0.0.1:$(API_PORT) -samples ../sample -out ../eval/results.md -db '$(HOST_DB)' -update-baseline

eval-ablation:
	@cd backend && go run ./cmd/eval -api http://127.0.0.1:$(API_PORT) -samples ../sample -out ../eval/.on.md -baseline '' -runs 1 -db '$(HOST_DB)'
	@SKILLS=off docker compose up -d --force-recreate api worker && sleep 8
	@cd backend && go run ./cmd/eval -api http://127.0.0.1:$(API_PORT) -samples ../sample -out ../eval/.off.md -baseline '' -runs 1 -db '$(HOST_DB)'; docker compose up -d --force-recreate api worker
	@{ cat eval/.on.md; printf '\n## Skill ablation: skills OFF (`SKILLS=off`)\n\nThe table above is the run with skills on. Compare the Total rows.\n\n'; tail -n +3 eval/.off.md; } > eval/results.md && rm eval/.on.md eval/.off.md

dev-api: migrate
	@cd backend && DATABASE_URL='$(HOST_DB)' HTTP_ADDR=127.0.0.1:$(API_PORT) go run ./cmd/api

dev-worker: migrate
	@cd backend && DATABASE_URL='$(HOST_DB)' go run ./cmd/worker

web-install:
	cd frontend && npm ci

dev-web: ## Vite dev server on :5173, proxying /api to the API on API_PORT
	cd frontend && API_PORT='$(API_PORT)' npm run dev -- --host 127.0.0.1

test-web: ## frontend unit tests (no network)
	cd frontend && npm test

e2e-web: ## browser happy-path test against the running stack (make up first); Chromium lives in .cache/ms-playwright
	cd frontend && PLAYWRIGHT_BROWSERS_PATH='$(ROOT)/.cache/ms-playwright' npx playwright install chromium && PLAYWRIGHT_BROWSERS_PATH='$(ROOT)/.cache/ms-playwright' npm run e2e

secrets-scan: ## fail if a key-shaped string or a value from .env is anywhere in the tree
	@./scripts/secrets-scan.sh

# Removes only the accounts the browser tests (e2e-*@example.com) and make eval (eval-*@example.test) create, with their projects.
clean-test-data: db ## delete the e2e and eval accounts (and their projects, documents, runs) from the dev database
	@docker compose exec -T postgres psql -U $(POSTGRES_USER) -d $(POSTGRES_DB) -c "select count(*) as test_accounts from users where email like 'e2e-%@example.com' or email like 'eval-%@example.test'" \
		-c "delete from users where email like 'e2e-%@example.com' or email like 'eval-%@example.test'"

e2e-timing: ## times register -> sample -> finished model with the REAL model (needs LLM_PROVIDER=gemini in .env)
	cd frontend && TIMING=1 PLAYWRIGHT_BROWSERS_PATH='$(ROOT)/.cache/ms-playwright' npx playwright test timing

e2e-perf: ## page-load LCP, long tasks and load time in Chromium (no model call)
	cd frontend && PERF=1 PLAYWRIGHT_BROWSERS_PATH='$(ROOT)/.cache/ms-playwright' npx playwright test perf

lint-web: ## typecheck + eslint, import layering, generated API types in sync with openapi.yaml
	cd frontend && npm run lint && npm run deps:check && npm run types:check

build-web: ## build, then fail if the entry chunk grew more than 10% over scripts/bundle-baseline.txt
	cd frontend && npm run build && npm run bundle:check

bench: ## Go benchmarks (chunker, quote verification, full pipeline with the fake provider)
	cd backend && go test -run '^$$' -bench . -benchmem ./internal/analyst ./internal/parse ./internal/model

perf: ## measure the running stack (real LLM if LLM_PROVIDER=gemini): analysis time, API p50/p95. Costs tokens.
	cd backend && go run ./cmd/perf
