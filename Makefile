BIN := bin/server
COMPOSE := docker compose -f deploy/docker-compose.yml

.PHONY: build run test test-unit fuzz cover lint fmt clean up down reset logs db-up seed psql

build:
	go build -o $(BIN) ./cmd/server

run:
	go run ./cmd/server

test:
	go test -race ./...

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
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

fmt:
	gofmt -w .

clean:
	rm -rf bin

up:
	$(COMPOSE) up --build -d

down:
	$(COMPOSE) down

# Stop everything and drop the database volume.
reset:
	$(COMPOSE) down -v

# Only Postgres, for `make run` against a local database.
db-up:
	$(COMPOSE) up -d --wait db

seed:
	$(COMPOSE) exec -T db psql -v ON_ERROR_STOP=1 -U payments -d payments < deploy/seed.sql

psql:
	$(COMPOSE) exec db psql -U payments -d payments

logs:
	$(COMPOSE) logs -f
