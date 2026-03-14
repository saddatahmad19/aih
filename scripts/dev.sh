#!/usr/bin/env bash
# scripts/dev.sh — developer workflow helper
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

cmd="${1:-run}"

case "$cmd" in
  run)
    echo "▶  Building and running aih…"
    go build -o dist/aih ./cmd/aih
    AIH_DEBUG=1 ./dist/aih
    ;;
  watch)
    # Requires: entr (brew install entr / apt install entr)
    echo "▶  Watching for changes (requires entr)…"
    find . -name '*.go' | entr -r bash scripts/dev.sh run
    ;;
  test)
    echo "▶  Running tests…"
    go test -v -race ./...
    ;;
  lint)
    echo "▶  Linting…"
    golangci-lint run ./...
    ;;
  tidy)
    echo "▶  Tidying modules…"
    go mod tidy
    ;;
  setup)
    echo "▶  Installing dev dependencies…"
    go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
    go install golang.org/x/tools/cmd/goimports@latest
    make install-config
    echo "✓  Setup complete."
    ;;
  *)
    echo "Usage: scripts/dev.sh [run|watch|test|lint|tidy|setup]"
    exit 1
    ;;
esac
