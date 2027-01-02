ifeq ($(origin BLOOD), undefined)
BLOOD := $(shell command -v blood 2>/dev/null || echo $(HOME)/.blood/bin/blood)
endif
export BLOOD_JOBS ?= 2
DUCKDB_VENDOR := pkg/duckdb_sys/vendor/duckdb
DUCKDB_STAMP := $(DUCKDB_VENDOR)/.stamp

.PHONY: vendor-duckdb check test lint bench build build-oracle-harness verify test-compile-fail test-oracle clean

vendor-duckdb: $(DUCKDB_STAMP)

$(DUCKDB_STAMP): ../go.mod Makefile
	@set -eu; \
	platform="$$(go env GOOS)-$$(go env GOARCH)"; \
	lib_mod="go.duckdb.org/libduckdb/$${platform}"; \
	inc_mod="github.com/duckdb/duckdb-go-bindings"; \
	lib_ver="$$(cd .. && go list -m -f '{{.Version}}' "$$lib_mod")"; \
	inc_ver="$$(cd .. && go list -m -f '{{.Version}}' "$$inc_mod")"; \
	stamp_key="$${platform}:$${lib_ver}:$${inc_ver}:slim4"; \
	if [ -f "$(DUCKDB_STAMP)" ] && [ "$$(cat "$(DUCKDB_STAMP)")" = "$$stamp_key" ]; then \
		touch "$(DUCKDB_STAMP)"; \
		exit 0; \
	fi; \
	lib_src="$$(cd .. && go list -m -f '{{.Dir}}' "$$lib_mod")"; \
	inc_src="$$(cd .. && go list -m -f '{{.Dir}}' "$$inc_mod")"; \
	if [ -z "$$lib_src" ] || [ ! -d "$$lib_src" ] || [ -z "$$inc_src" ] || [ ! -d "$$inc_src" ]; then \
		(cd .. && go mod download "$$lib_mod" "$$inc_mod"); \
		lib_src="$$(cd .. && go list -m -f '{{.Dir}}' "$$lib_mod")"; \
		inc_src="$$(cd .. && go list -m -f '{{.Dir}}' "$$inc_mod")"; \
	fi; \
	rm -rf "$(DUCKDB_VENDOR)"; \
	mkdir -p "$(DUCKDB_VENDOR)"; \
	for lib in libduckdb_static.a libcore_functions_extension.a libicu_extension.a libjson_extension.a libparquet_extension.a; do \
		cp -f "$${lib_src}/$${lib}" "$(DUCKDB_VENDOR)/"; \
	done; \
	cp -f "$${lib_src}/duckdb_static_extension.h" "$(DUCKDB_VENDOR)/"; \
	cp -f "$${inc_src}/include/duckdb.h" "$(DUCKDB_VENDOR)/"; \
	chmod -R u+w "$(DUCKDB_VENDOR)"; \
	printf '%s\n' "$$stamp_key" > "$(DUCKDB_STAMP)"; \
	echo "Vendored DuckDB ($${stamp_key}) static libraries into $(DUCKDB_VENDOR)"

check: $(DUCKDB_STAMP)
	$(BLOOD) check

test: $(DUCKDB_STAMP)
	$(BLOOD) test

lint: $(DUCKDB_STAMP)
	$(BLOOD) lint

bench: $(DUCKDB_STAMP)
	$(BLOOD) bench

verify: $(DUCKDB_STAMP)
	$(BLOOD) test
	$(BLOOD) test --fuzz 50 pkg/ids pkg/hostguard pkg/signals pkg/self_telemetry pkg/metrics_math pkg/variant pkg/redaction pkg/settings pkg/sample_telemetry pkg/session pkg/receiver_otlp_http pkg/receiver_otlp_grpc pkg/otlp_file_io pkg/mcp_server pkg/read_state pkg/query_ast pkg/shell_state
	$(BLOOD) test --guard pkg/duckdb_sys

build: $(DUCKDB_STAMP)
	mkdir -p bin && $(BLOOD) build app/otel_blood_ingest -o bin/otel-blood-ingest

build-oracle-harness: $(DUCKDB_STAMP)
	mkdir -p bin && $(BLOOD) build app/otel_blood_oracle_harness -o bin/otel-blood-oracle-harness

test-compile-fail: $(DUCKDB_STAMP)
	@BLOOD="$(BLOOD)" ./scripts/run_compile_fail_tests.sh

test-oracle: build build-oracle-harness
	cd .. && CGO_ENABLED=1 go test -tags=blood_oracle -v -count=1 -timeout=10m ./blood/oracle/...

clean:
	rm -rf .blood bin oracle/out $(DUCKDB_VENDOR)
