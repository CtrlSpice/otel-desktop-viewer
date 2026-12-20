.DEFAULT_GOAL := help

FRONTEND := desktopexporter/internal/frontend
DESKTOP := desktop
FRONTEND_DIST := $(FRONTEND)/dist
FRONTEND_MCP_DIST := $(FRONTEND)/dist-mcp
STATIC := desktopexporter/internal/server/static
MCP_ASSETS := internal/mcpserver/assets

OTLP_DATASET ?= $(CURDIR)/testdata/otlp/small
OTLP_ENDPOINT ?= http://localhost:4318

.PHONY: install-clean build build-ts build-ts-check generate-skills package-desktop test-desktop run-go dev-ts
install-clean:
	cd $(FRONTEND) && npm ci
	cd $(FRONTEND) && npx playwright install chromium
	cd $(DESKTOP) && npm ci

build: build-ts
	go build -o otel-desktop-viewer

build-ts:
	cd $(FRONTEND) && node scripts/check-lockfile.ts && npm run build && npm run build:mcp
	rm -rf $(STATIC)/*
	mkdir -p $(STATIC)
	cp -R $(FRONTEND_DIST)/. $(STATIC)/
	mkdir -p $(MCP_ASSETS)
	cp $(FRONTEND_MCP_DIST)/mcp-app.html $(MCP_ASSETS)/mcp-app.html

# Used by CI and `make test`.
build-ts-check:
	cd $(FRONTEND) && node scripts/check-lockfile.ts && npm run build && npm run build:mcp
	@diff -r --exclude=.gitkeep \
		$(FRONTEND_DIST) \
		$(STATIC) \
		|| (echo ""; \
		    echo "$(STATIC) is stale. Run 'make build-ts' and commit the result."; \
		    exit 1)
	@diff -u $(FRONTEND_MCP_DIST)/mcp-app.html $(MCP_ASSETS)/mcp-app.html \
		|| (echo ""; \
		    echo "$(MCP_ASSETS)/mcp-app.html is stale. Run 'make build-ts' and commit the result."; \
		    exit 1)

generate-skills:
	go run ./skills/cmd/generate-skills

run-go:
	go run . --browser-port 8000

dev-ts:
	@echo "Starting Vite dev server at http://localhost:3001"
	cd $(FRONTEND) && npm run dev

.PHONY: populate populate-traces populate-logs populate-metrics
populate: populate-traces populate-logs populate-metrics

populate-traces populate-logs populate-metrics:
	@set -eu; \
	endpoint="$(OTLP_ENDPOINT)"; endpoint="$${endpoint:-http://localhost:4318}"; \
	signal="$(@:populate-%=%)"; \
	for file in "$(OTLP_DATASET)/$$signal"*.json; do \
		test -f "$$file" || { printf 'No %s requests in %s\n' "$$signal" "$(OTLP_DATASET)" >&2; exit 1; }; \
		curl --fail-with-body --silent --show-error -H 'Content-Type: application/json' \
			--data-binary "@$$file" "$${endpoint%/}/v1/$$signal"; \
		printf '\nLoaded %s\n' "$$file"; \
	done

.PHONY: format format-go-check lint test-go test-ts test-a11y test refresh-macros help
format:
	gofmt -w .
	cd $(FRONTEND) && npm run format
	cd $(FRONTEND) && ./node_modules/.bin/prettier --config .prettierrc --write ../../../desktop/src ../../../desktop/scripts ../../../desktop/test

# Used by CI and `make lint`.
format-go-check:
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "These files need gofmt:"; echo "$$unformatted"; exit 1; \
	fi

lint: format-go-check
	cd $(FRONTEND) && npm run format:check
	cd $(FRONTEND) && npm run lint
	cd $(FRONTEND) && npm run check
	cd $(FRONTEND) && npx tsc --project config/tsconfig.playwright.json
	cd $(FRONTEND) && ./node_modules/.bin/prettier --config .prettierrc --check ../../../desktop/src ../../../desktop/scripts ../../../desktop/test
	./$(FRONTEND)/node_modules/.bin/oxlint --deny-warnings $(DESKTOP)/src $(DESKTOP)/scripts $(DESKTOP)/test
	./$(FRONTEND)/node_modules/.bin/oxlint --config $(FRONTEND)/oxlint.anti-slop.config.ts $(DESKTOP)/src $(DESKTOP)/scripts
	cd $(DESKTOP) && npm run check

test-go:
	go test ./...

test-ts:
	cd $(FRONTEND) && npm test
	cd $(FRONTEND) && npm run test:variant
	cd $(DESKTOP) && npm test

package-desktop: build-ts
	cd $(FRONTEND) && node scripts/check-lockfile.ts --require-desktop
	cd $(DESKTOP) && npm run package

test-desktop: build-ts
	cd $(FRONTEND) && node scripts/check-lockfile.ts --require-desktop
	cd $(DESKTOP) && npm test && npm run package:dir && npm run test:packaged

test-a11y:
	cd $(FRONTEND) && npm run test:a11y

test: lint build-ts-check test-go test-ts test-a11y

# Reapply macro DDL in dependency order to a DuckDB catalog.
#   make refresh-macros DB=path/to.duckdb
refresh-macros:
	@test -n "$(DB)" || { echo "usage: make refresh-macros DB=path/to.duckdb"; exit 1; }
	@dir=desktopexporter/internal/store/queries/ddl/macros; \
	grep -v '^\#' $$dir/_order | grep -v '^$$' | while read -r f; do cat "$$dir/$$f"; echo ";"; done | duckdb "$(DB)"
	@echo "macros reapplied to $(DB)"

help:
	@echo "Available targets:"
	@echo ""
	@echo "Develop:"
	@echo "  install-clean  - Install locked frontend/desktop dependencies and Playwright Chromium"
	@echo "  build          - Build embedded frontend and Go binary"
	@echo "  build-ts       - Check lockfile sync, build frontend, and copy embedded assets"
	@echo "  generate-skills - Regenerate CLI and MCP skills from shared fragments"
	@echo "  package-desktop - Package the Electron desktop installer for the host OS"
	@echo "  run-go         - Run server with managed sessions (port 8000)"
	@echo "  dev-ts         - Start Vite frontend dev server (port 3001)"
	@echo "  populate       - POST sample traces, logs, and metrics to OTLP HTTP"
	@echo ""
	@echo "Check & tools:"
	@echo "  format         - Format Go and frontend code (gofmt + Prettier)"
	@echo "  lint           - Run Go/TS format checks, Oxlint, svelte-check, and Playwright/desktop tsc"
	@echo "  test-go        - Run Go tests"
	@echo "  test-ts        - Run frontend/desktop unit tests and Arrow variant checks"
	@echo "  test-a11y      - Run Playwright browser and accessibility tests"
	@echo "  test-desktop   - Package unpacked Electron app and run packaged desktop tests"
	@echo "  test           - Run full local check, build, and test gate"
	@echo "  refresh-macros - Reapply macro DDL to a DuckDB file (DB=path)"
