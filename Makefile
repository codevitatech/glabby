BINARY := $(shell sed -n 's/.*Name = "\(.*\)"/\1/p' internal/app/name.go)
PKG := gitlab.com/codevita-solutions/glabby
VERSION ?= dev
LDFLAGS := -X $(PKG)/internal/app.Version=$(VERSION)

.PHONY: build check check-secrets test lint run tidy

build:
	go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/$(BINARY)

# The gate: git add new files, then run it before every commit; it stops at the
# first failure.
check: check-secrets lint test

check-secrets:
	sh scripts/check-secrets.sh

test:
	go test -race ./...

lint:
	golangci-lint run

run:
	go run ./cmd/$(BINARY) $(ARGS)

tidy:
	go mod tidy
