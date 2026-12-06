BIN := bin/server
COMPOSE := docker compose -f deploy/docker-compose.yml
# Adds the dev override: Postgres published on 127.0.0.1:5432 for `make run` (db-up only).
COMPOSE_DEV := $(COMPOSE) -f deploy/docker-compose.dev.yml

.PHONY: build run test test-unit e2e fuzz cover lint fmt clean up down reset logs db-up seed psql demo

build:
	go build -o $(BIN) ./cmd/server

run:
	go run ./cmd/server

test:
	go test -race ./...

# End-to-end tests against the running cluster (`make up` first); BASE_URL overrides nginx :8080.
e2e:
	go test -race -count=1 -tags e2e ./test/e2e/

# Unit tests only: skips tests that need Docker/Postgres.
test-unit:
	go test -race -short ./...

# Run every fuzz target in internal/money for FUZZTIME each (go test runs one fuzz target at a time).
FUZZTIME ?= 60s
fuzz:
	go test ./internal/money/ -run '^$$' -fuzz '^FuzzParseAmount$$' -fuzztime $(FUZZTIME)
	go test ./internal/money/ -run '^$$' -fuzz '^FuzzFormatCents$$' -fuzztime $(FUZZTIME)

cover:
	go test -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

lint:
	go vet ./...
	go vet -tags e2e ./test/e2e/
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

fmt:
	gofmt -w .

clean:
	rm -rf bin

up:
	$(COMPOSE) up --build -d

# With the dev override, so its network is removed as well.
down:
	$(COMPOSE_DEV) down

# Stop everything and drop the database volume.
reset:
	$(COMPOSE_DEV) down -v

# Only Postgres, published on 127.0.0.1:5432, for `make run` against a local database.
db-up:
	$(COMPOSE_DEV) up -d --wait db

seed:
	$(COMPOSE) exec -T db psql -v ON_ERROR_STOP=1 -U payments -d payments < deploy/seed.sql

psql:
	$(COMPOSE) exec db psql -U payments -d payments

logs:
	$(COMPOSE) logs -f

# Concurrency demo through nginx against `make up` (scripts/demo.sh).
demo:
	./scripts/demo.sh
