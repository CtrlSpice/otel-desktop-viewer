BLOOD ?= /Users/moya/.blood/bin/blood
export BLOOD_JOBS ?= 2
GOMODCACHE ?= $(shell go env GOMODCACHE 2>/dev/null || echo /Users/moya/go/pkg/mod)
DUCKDB_LIB_SRC := $(GOMODCACHE)/go.duckdb.org/libduckdb/darwin-arm64@v0.20001.0
DUCKDB_INC_SRC := $(GOMODCACHE)/github.com/duckdb/duckdb-go-bindings@v0.20001.0/include
DUCKDB_VENDOR := pkg/duckdb_sys/vendor/duckdb
DUCKDB_STAMP := $(DUCKDB_VENDOR)/.stamp

.PHONY: vendor-duckdb check test lint bench build verify test-compile-fail test-oracle clean

vendor-duckdb: $(DUCKDB_STAMP)

$(DUCKDB_STAMP):
	@mkdir -p $(DUCKDB_VENDOR)
	@cp -f $(DUCKDB_LIB_SRC)/*.a $(DUCKDB_VENDOR)/
	@cp -f $(DUCKDB_LIB_SRC)/static_extension_loader.c $(DUCKDB_VENDOR)/
	@cp -f $(DUCKDB_LIB_SRC)/duckdb_static_extension.h $(DUCKDB_VENDOR)/
	@cp -f $(DUCKDB_INC_SRC)/duckdb.h $(DUCKDB_VENDOR)/
	@chmod -R u+w $(DUCKDB_VENDOR)
	@touch $(DUCKDB_STAMP)
	@echo "Vendored DuckDB v2.0.1 static libraries into $(DUCKDB_VENDOR)"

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
	$(BLOOD) test --fuzz 50 pkg/ids pkg/variant pkg/redaction pkg/receiver_otlp_http
	$(BLOOD) test --guard pkg/duckdb_sys

build: $(DUCKDB_STAMP)
	mkdir -p bin && $(BLOOD) build app/otel_blood_ingest -o bin/otel-blood-ingest

test-compile-fail: $(DUCKDB_STAMP)
	@./scripts/run_compile_fail_tests.sh

test-oracle: build
	cd .. && go test -v -count=1 -timeout=10m ./blood/oracle/...

clean:
	rm -rf .blood bin oracle/out $(DUCKDB_VENDOR)
