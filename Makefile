# Development tasks. The server needs Go 1.26 and the panel needs Node 24 (the SDKs run on Node 20+).
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
TEST_DB ?= postgres://openconsentry:openconsentry@127.0.0.1:5453/openconsentry?sslmode=disable
# Go tools are pinned here and installed into ./bin, never globally. The same versions as OpenOutbox.
GOVULNCHECK_VERSION := v1.10.0
STATICCHECK_VERSION := v0.8.2
BIN := $(CURDIR)/bin

.PHONY: help db web build run test test-go test-js check lint vulncheck image clean

help:
	@echo "make db      start the local PostgreSQL (docker compose)"
	@echo "make build   build the panel and the server into bin/openconsentry"
	@echo "make run     build and run the server against the local database"
	@echo "make test    run Go and JS tests (needs make db)"
	@echo "make check   go vet, gofmt, TypeScript checks and the JS SDK lint"
	@echo "make lint    staticcheck on the server and the Go SDK"
	@echo "make vulncheck  govulncheck on the server and the Go SDK"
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
	npm test --workspace openconsentry-panel
	npm test --workspace @openconsentry/node
	npm test --workspace @openconsentry/react
	npm test --workspace @openconsentry/react-native

check: node_modules
	go vet ./... && (cd sdk/go && go vet ./...)
	@test -z "$$(gofmt -l api cmd internal sdk/go)" || (gofmt -l api cmd internal sdk/go; exit 1)
	npx tsc -b web
	npm run build --workspace @openconsentry/node --workspace @openconsentry/react --workspace @openconsentry/react-native
	npm run lint --workspace @openconsentry/node --workspace @openconsentry/react --workspace @openconsentry/react-native

lint:
	GOBIN=$(BIN) go install honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION)
	$(BIN)/staticcheck ./...
	cd sdk/go && $(BIN)/staticcheck ./...

# govulncheck fails only on a vulnerability the code calls (its default); a module-level entry the code does not
# reach is reported but does not fail.
vulncheck:
	GOBIN=$(BIN) go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	$(BIN)/govulncheck ./...
	cd sdk/go && $(BIN)/govulncheck ./...

image:
	docker build --build-arg VERSION=$(VERSION) -t openconsentry:$(VERSION) .

clean:
	rm -f bin/openconsentry bin/staticcheck bin/govulncheck
