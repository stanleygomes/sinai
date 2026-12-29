VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build docs check engines sqlserver oracle attack test install

build: ## the program, in build/sinai
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o build/sinai ./cmd/sinai

docs: ## docs/CLI.md and docs/MCP.md, from the program itself
	WRITE_DOCS=1 go test ./tests/cli -run Docs -count 1

check: ## what needs no container
	test -z "$$(gofmt -l cmd internal tests)"
	go vet ./...
	golangci-lint run ./...
	go test ./internal/... ./tests/arch ./tests/cli

engines: ## the light databases: 3 at a time, in containers
	go test ./tests/engines -run 'Postgres|MySQL|MariaDB|SQLite|MongoDB|Redis|TLS|FakeDatabase' -parallel 3

sqlserver: ## 2 GB
	go test ./tests/engines -run SQLServer

oracle: ## 2 GB, and never together with SQL Server
	go test ./tests/engines -run Oracle

attack: build ## the bad agent, on a machine with root, sinai and agente
	go test ./tests/attack

test: check engines sqlserver oracle attack

install: build
	sudo sh bin/install.sh
