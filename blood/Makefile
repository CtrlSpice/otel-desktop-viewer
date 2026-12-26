BLOOD ?= /Users/moya/.blood/bin/blood
GOMODCACHE ?= $(shell go env GOMODCACHE 2>/dev/null || echo /Users/moya/go/pkg/mod)
DUCKDB_LIB_SRC := $(GOMODCACHE)/go.duckdb.org/libduckdb/darwin-arm64@v0.20001.0
DUCKDB_INC_SRC := $(GOMODCACHE)/github.com/duckdb/duckdb-go-bindings@v0.20001.0/include
DUCKDB_VENDOR := pkg/duckdb_sys/vendor/duckdb

.PHONY: vendor-duckdb check test lint bench build test-compile-fail test-oracle clean

vendor-duckdb:
	@mkdir -p $(DUCKDB_VENDOR)
	@cp -f $(DUCKDB_LIB_SRC)/*.a $(DUCKDB_VENDOR)/
	@cp -f $(DUCKDB_LIB_SRC)/static_extension_loader.c $(DUCKDB_VENDOR)/
	@cp -f $(DUCKDB_LIB_SRC)/duckdb_static_extension.h $(DUCKDB_VENDOR)/
	@cp -f $(DUCKDB_INC_SRC)/duckdb.h $(DUCKDB_VENDOR)/
	@chmod -R u+w $(DUCKDB_VENDOR)
	@echo "Vendored DuckDB v2.0.1 static libraries into $(DUCKDB_VENDOR)"

check: vendor-duckdb
	$(BLOOD) check

test: vendor-duckdb
	$(BLOOD) test

lint: vendor-duckdb
	$(BLOOD) lint

bench: vendor-duckdb
	$(BLOOD) bench

build: vendor-duckdb
	mkdir -p bin && $(BLOOD) build app/otel_blood_ingest -o bin/otel-blood-ingest

test-compile-fail: vendor-duckdb
	@./scripts/run_compile_fail_tests.sh

test-oracle: build
	cd .. && go test -v -count=1 -timeout=10m ./blood/oracle/...

clean:
	rm -rf .blood bin oracle/out $(DUCKDB_VENDOR)
