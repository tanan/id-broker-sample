.PHONY: all generate generate-openapi generate-go generate-db build run test lint fmt migrate migrate-dry-run up down clean

# ── Code Generation ──────────────────────────────────────
generate: generate-openapi generate-go

generate-openapi:
	cd id-broker/spec && npm run build

generate-go:
	go generate ./id-broker/handler/generated/...

# ── Build ────────────────────────────────────────────────
build: generate
	CGO_ENABLED=0 go build -o bin/broker ./cmd/broker

run: build
	./bin/broker

# ── Docker ───────────────────────────────────────────────
up:
	docker compose up -d

down:
	docker compose down

# ── Database ─────────────────────────────────────────────
DB_USER ?= broker
DB_PASSWORD ?= broker
DB_HOST ?= localhost
DB_PORT ?= 5432
DB_NAME ?= broker_db
DB_TABLES ?= tenants,users,kratos_user_mapping,external_idp_mapping,user_roles

generate-db:
	@if [ -f .env ]; then \
		export $$(grep -v '^#' .env | xargs); \
		go tool gentool -db "postgres" \
			-dsn "host=$${DATABASE_HOST} user=$${DATABASE_USER} password=$${DATABASE_PASSWORD} dbname=$${DATABASE_SCHEMA} port=$${DATABASE_PORT} sslmode=disable" \
			-tables="$(DB_TABLES)" \
			-outPath="./id-broker/database/model" \
			-modelPkgName="model" \
			-onlyModel \
			-fieldNullable \
			-fieldWithTypeTag; \
	else \
		echo "Error: .env file not found"; \
		exit 1; \
	fi

migrate:
	psqldef -U $(DB_USER) -W $(DB_PASSWORD) -h $(DB_HOST) -p $(DB_PORT) $(DB_NAME) < db/schema.sql

migrate-dry-run:
	psqldef -U $(DB_USER) -W $(DB_PASSWORD) -h $(DB_HOST) -p $(DB_PORT) $(DB_NAME) --dry-run < db/schema.sql

# ── Quality ──────────────────────────────────────────────
test:
	go test -v -race ./id-broker/...

lint:
	golangci-lint run ./...

fmt:
	go fmt ./...

# ── Clean ────────────────────────────────────────────────
clean:
	rm -rf bin/
