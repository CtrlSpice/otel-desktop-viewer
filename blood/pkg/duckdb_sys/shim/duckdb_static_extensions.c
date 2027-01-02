#define DUCKDB_STATIC_BUILD
#include "duckdb_static_extension.h"

/*
 * Register only the static DuckDB extensions required by otel-desktop-viewer:
 * - core_functions: built-in SQL scalar and aggregate functions
 * - icu: AT TIME ZONE support used by tz_offset_ns_at and bucket_start_utc macros
 * - json: JSON scalar/cast functions for tests and read-only SQL queries
 * - parquet: defines variant_bytes_to_variant and variant_to_parquet_variant
 *
 * Unused extensions omitted from linking: duckdb_httplib,
 * duckdb_loadable_extensions, autocomplete, tpcds, and tpch.
 */
int32_t duckdb_extension_core_functions_describe(duckdb_extension_descriptor *descriptor);
int32_t duckdb_extension_icu_describe(duckdb_extension_descriptor *descriptor);
int32_t duckdb_extension_json_describe(duckdb_extension_descriptor *descriptor);
int32_t duckdb_extension_parquet_describe(duckdb_extension_descriptor *descriptor);

int32_t duckdb_register_static_extensions(void) {
    int32_t result = 0;
    result |= duckdb_register_static_extension(duckdb_extension_core_functions_describe) != 0;
    result |= duckdb_register_static_extension(duckdb_extension_icu_describe) != 0;
    result |= duckdb_register_static_extension(duckdb_extension_json_describe) != 0;
    result |= duckdb_register_static_extension(duckdb_extension_parquet_describe) != 0;
    return result;
}
