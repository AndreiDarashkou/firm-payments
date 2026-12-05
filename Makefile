BIN := bin/server
COMPOSE := docker compose -f deploy/docker-compose.yml

.PHONY: build run test lint fmt clean up down logs

build:
	go build -o $(BIN) ./cmd/server

run:
	go run ./cmd/server

test:
	go test -race ./...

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

logs:
	$(COMPOSE) logs -f
