VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
PREFIX ?= $(HOME)/.local

.PHONY: build install test test-integration lint clean

build:
	CGO_ENABLED=1 go build -ldflags "-X github.com/shxms/slate/pkg/config.Version=$(VERSION)" -o bin/slate ./cmd/slate

install: build
	mkdir -p "$(PREFIX)/bin"
	cp bin/slate "$(PREFIX)/bin/slate"
	chmod +x "$(PREFIX)/bin/slate"
	@echo "Installed $(PREFIX)/bin/slate"
	@echo "Add $(PREFIX)/bin to PATH if needed"

test:
	CGO_ENABLED=1 go test ./... -count=1 -race

test-integration:
	CGO_ENABLED=1 go test ./... -count=1 -race -tags integration

lint:
	golangci-lint run ./...

clean:
	rm -rf bin/
