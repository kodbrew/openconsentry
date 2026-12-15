# Development tasks. The server needs Go 1.26 and the panel needs Node 24 (the SDKs run on Node 20+).
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
TEST_DB ?= postgres://openconsentry:openconsentry@127.0.0.1:5453/openconsentry?sslmode=disable

.PHONY: help db web build run test test-go test-js check image clean

help:
	@echo "make db      start the local PostgreSQL (docker compose)"
	@echo "make build   build the panel and the server into bin/openconsentry"
	@echo "make run     build and run the server against the local database"
	@echo "make test    run Go and JS tests (needs make db)"
	@echo "make check   go vet, gofmt and TypeScript checks"
	@echo "make image   build the Docker image openconsentry:\$$VERSION"

db:
	docker compose up -d --wait

node_modules: package-lock.json
	npm ci
	@touch node_modules

web: node_modules
	npm run build --workspace web

build: web
	CGO_ENABLED=0 go build -trimpath -tags ui -ldflags "-s -w -X main.version=$(VERSION)" -o bin/openconsentry ./cmd/openconsentry

run: build
	OC_DATABASE_URL='$(TEST_DB)' OC_AUTO_MIGRATE=true OC_SHUTDOWN_DELAY=0s OC_TOMBSTONE_KEY=local-development-tombstone-key-not-secret ./bin/openconsentry serve

test: test-go test-js

test-go:
	OC_TEST_DATABASE_URL='$(TEST_DB)' go test -race -count=1 ./...
	cd sdk/go && go test -race -count=1 ./...

test-js: node_modules
	npm test --workspace @openconsentry/node
	npm run build --workspace @openconsentry/react
	npm run build --workspace @openconsentry/react-native

check: node_modules
	go vet ./... && (cd sdk/go && go vet ./...)
	@test -z "$$(gofmt -l cmd internal sdk/go)" || (gofmt -l cmd internal sdk/go; exit 1)
	npx tsc -b web
	npm run build --workspace @openconsentry/node --workspace @openconsentry/react --workspace @openconsentry/react-native

image:
	docker build --build-arg VERSION=$(VERSION) -t openconsentry:$(VERSION) .

clean:
	rm -f bin/openconsentry
