# ─── aih Makefile ─────────────────────────────────────────────────────────────
BINARY      := aih
CMD         := ./cmd/aih
MODULE      := github.com/aih-project/aih
VERSION     ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS     := -X main.Version=$(VERSION) -s -w
GO          := go
GOFLAGS     ?=
BUILD_DIR   := dist

.DEFAULT_GOAL := build

# ─── Build ────────────────────────────────────────────────────────────────────

.PHONY: build
build:
	$(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(BUILD_DIR)/$(BINARY) $(CMD)
	@echo "Built $(BUILD_DIR)/$(BINARY) ($(VERSION))"

.PHONY: build-race
build-race:
	$(GO) build -race $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(BUILD_DIR)/$(BINARY)-race $(CMD)

# ─── Run ──────────────────────────────────────────────────────────────────────

.PHONY: run
run: build
	$(BUILD_DIR)/$(BINARY)

.PHONY: run-debug
run-debug: build
	AIH_DEBUG=1 $(BUILD_DIR)/$(BINARY) --debug

# ─── Test ─────────────────────────────────────────────────────────────────────

.PHONY: test
test:
	$(GO) test -v -count=1 ./...

.PHONY: test-race
test-race:
	$(GO) test -race -count=1 ./...

.PHONY: test-short
test-short:
	$(GO) test -short ./...

.PHONY: cover
cover:
	$(GO) test -coverprofile=coverage.out ./...
	$(GO) tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

# ─── Quality ──────────────────────────────────────────────────────────────────

.PHONY: lint
lint:
	@which golangci-lint > /dev/null || (echo "Install golangci-lint: https://golangci-lint.run/usage/install/" && exit 1)
	golangci-lint run ./...

.PHONY: vet
vet:
	$(GO) vet ./...

.PHONY: fmt
fmt:
	$(GO) fmt ./...
	@which goimports > /dev/null && goimports -w . || true

.PHONY: tidy
tidy:
	$(GO) mod tidy

# ─── Dependencies ─────────────────────────────────────────────────────────────

.PHONY: deps
deps:
	$(GO) mod download

.PHONY: deps-upgrade
deps-upgrade:
	$(GO) get -u ./...
	$(GO) mod tidy

# ─── Install ──────────────────────────────────────────────────────────────────

.PHONY: install
install:
	$(GO) install $(GOFLAGS) -ldflags "$(LDFLAGS)" $(CMD)

.PHONY: install-config
install-config:
	@mkdir -p $(HOME)/.config/aih
	@if [ ! -f $(HOME)/.config/aih/registry.toml ]; then \
		cp configs/registry.example.toml $(HOME)/.config/aih/registry.toml; \
		echo "Installed default registry → ~/.config/aih/registry.toml"; \
	else \
		echo "Registry already exists at ~/.config/aih/registry.toml (skipped)"; \
	fi

# ─── Release (goreleaser) ────────────────────────────────────────────────────

.PHONY: release-snapshot
release-snapshot:
	@which goreleaser > /dev/null || (echo "Install goreleaser: https://goreleaser.com/install/" && exit 1)
	goreleaser release --snapshot --clean

.PHONY: release
release:
	goreleaser release --clean

# ─── Housekeeping ────────────────────────────────────────────────────────────

.PHONY: clean
clean:
	rm -rf $(BUILD_DIR) coverage.out coverage.html dist/

.PHONY: all
all: tidy fmt vet test build

.PHONY: ci
ci: deps tidy vet test build

.PHONY: help
help:
	@echo "Targets:"
	@echo "  build            Compile the binary to dist/aih"
	@echo "  run              Build and run aih"
	@echo "  run-debug        Build and run with AIH_DEBUG=1"
	@echo "  test             Run all tests"
	@echo "  test-race        Run tests with race detector"
	@echo "  cover            Generate HTML coverage report"
	@echo "  lint             Run golangci-lint"
	@echo "  vet              Run go vet"
	@echo "  fmt              Format source code"
	@echo "  tidy             Run go mod tidy"
	@echo "  install          Install binary to GOPATH/bin"
	@echo "  install-config   Install default registry to ~/.config/aih/"
	@echo "  clean            Remove build artefacts"
	@echo "  release-snapshot goreleaser snapshot (dry run)"
	@echo "  release          goreleaser full release"
