#ifndef DUCKDB_BLOOD_SHIM_H
#define DUCKDB_BLOOD_SHIM_H

#include "duckdb.h"

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

// Register DuckDB statically-linked extensions once per process (thread-safe).
// Returns 0 on success, non-zero on failure.
int32_t duckdb_shim_init_extensions(void);

// Pointer-taking C ABI wrapper for duckdb_fetch_chunk (which takes duckdb_result by value).
duckdb_data_chunk duckdb_shim_fetch_chunk(duckdb_result *res);

// Copy NUL-terminated DuckDB error string (e.g. from duckdb_open_ext) into out,
// free it via duckdb_free, and return full byte length (excluding NUL).
uint64_t duckdb_shim_copy_and_free_str(char *str, uint8_t *out, size_t cap);

// Typed cell readers for materialized DataChunk vectors (keeps DuckDb.Live free of std.Unsafe).
int64_t duckdb_shim_vec_read_i64(duckdb_vector vec, uint32_t ty, idx_t row);
uint64_t duckdb_shim_vec_read_u64(duckdb_vector vec, uint32_t ty, idx_t row);
double duckdb_shim_vec_read_f64(duckdb_vector vec, uint32_t ty, uint8_t dec_scale,
                                uint32_t dec_internal, idx_t row);
void duckdb_shim_vec_read_hugeint(duckdb_vector vec, uint32_t ty, uint32_t dec_internal,
                                  idx_t row, duckdb_hugeint *out);
void duckdb_shim_vec_read_list_entry(duckdb_vector vec, idx_t row, duckdb_list_entry *out);
uint64_t duckdb_shim_vec_copy_string(duckdb_vector vec, idx_t row, uint8_t *out, size_t cap);

// Register streaming C aggregate function set `sum_bucket_vectors` on conn.
// Accepts HUGEINT[], UBIGINT[], BIGINT[], or INTEGER[] and returns HUGEINT[]
// with an explicit 16,384-bucket safety cap and overflow detection.
// Returns 0 on success, non-zero on failure.
int32_t duckdb_shim_register_sum_bucket_vectors(duckdb_connection conn);

#ifdef __cplusplus
}
#endif

#endif
