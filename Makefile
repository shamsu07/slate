VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")

.PHONY: build test test-integration lint clean

build:
	CGO_ENABLED=1 go build -ldflags "-X github.com/shxms/slate/pkg/config.Version=$(VERSION)" -o bin/slate ./cmd/slate

test:
	CGO_ENABLED=1 go test ./... -count=1 -race

test-integration:
	CGO_ENABLED=1 go test ./... -count=1 -race -tags integration

lint:
	golangci-lint run ./...

clean:
	rm -rf bin/
