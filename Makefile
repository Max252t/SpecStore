.PHONY: up migrate test lint build

up:
	docker compose up --build --wait

migrate:
	docker compose run --build --rm app migrate

test:
	go test ./...

lint:
	go vet ./...

build:
	go build -o bin/specstore ./cmd/server
