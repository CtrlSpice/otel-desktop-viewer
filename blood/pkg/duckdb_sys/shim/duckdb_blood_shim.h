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

// Return byte length of a NUL-terminated C string (0 if NULL) without freeing it.
uint64_t duckdb_shim_cstr_len(const char *str);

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

// Zero-copy duckdb_string_t helpers & row dispatchers for vectorized Blood @c_fn UDFs.
typedef struct {
    uint64_t matched;
    uint64_t rem;
} duckdb_shim_token_match_io;

typedef int32_t (*duckdb_shim_row_str2_cb)(
    duckdb_function_info info, duckdb_vector output, uint64_t row,
    const uint8_t *s0, size_t n0, const uint8_t *s1, size_t n1);

typedef int32_t (*duckdb_shim_row_str3_cb)(
    duckdb_function_info info, duckdb_vector output, uint64_t row,
    const uint8_t *s0, size_t n0, const uint8_t *s1, size_t n1,
    const uint8_t *s2, size_t n2);

typedef int32_t (*duckdb_shim_sort_info_row_cb)(
    duckdb_function_info info, duckdb_vector output,
    duckdb_vector label_vec, duckdb_vector sig_vec,
    duckdb_vector kind_vec, duckdb_vector num_vec,
    uint64_t row, const uint8_t *meta, size_t meta_len,
    const uint8_t *val, size_t val_len);

typedef void (*duckdb_shim_token_text_cb)(
    const uint8_t *word_bytes, size_t word_bytes_len,
    const uint64_t *word_ends, size_t word_ends_len,
    uint64_t all_word_mask, uint8_t wide,
    duckdb_shim_token_match_io *io,
    uint8_t *wide_hits, size_t wide_hits_len,
    const uint8_t *data, size_t data_len);

typedef int32_t (*duckdb_shim_token_variant_cb)(
    duckdb_function_info info,
    const uint8_t *word_bytes, size_t word_bytes_len,
    const uint64_t *word_ends, size_t word_ends_len,
    uint64_t all_word_mask, uint8_t wide,
    duckdb_shim_token_match_io *io,
    uint8_t *wide_hits, size_t wide_hits_len,
    const uint8_t *meta, size_t meta_len,
    const uint8_t *val, size_t val_len);

uint64_t duckdb_shim_string_len(const void *vec_data, uint64_t row);
bool duckdb_shim_string_eq_bytes(const void *vec_data, uint64_t row,
                                 const uint8_t *other, size_t other_len);
uint64_t duckdb_shim_string_copy(const void *vec_data, uint64_t row,
                                 uint8_t *out, size_t cap);

int32_t duckdb_shim_udf_row_str2(
    duckdb_function_info info, duckdb_vector output,
    const void *v0_data, const void *v1_data, uint64_t row,
    duckdb_shim_row_str2_cb cb);

int32_t duckdb_shim_udf_row_str3(
    duckdb_function_info info, duckdb_vector output,
    const void *v0_data, const void *v1_data, const void *v2_data,
    uint64_t row, duckdb_shim_row_str3_cb cb);

int32_t duckdb_shim_udf_sort_info_row(
    duckdb_function_info info, duckdb_vector output,
    duckdb_vector label_vec, duckdb_vector sig_vec,
    duckdb_vector kind_vec, duckdb_vector num_vec,
    const void *meta_data, const void *val_data, uint64_t row,
    duckdb_shim_sort_info_row_cb cb);

void duckdb_shim_udf_token_match_text(
    const uint8_t *word_bytes, size_t word_bytes_len,
    const uint64_t *word_ends, size_t word_ends_len,
    uint64_t all_word_mask, uint8_t wide,
    duckdb_shim_token_match_io *io,
    uint8_t *wide_hits, size_t wide_hits_len,
    const void *fields_data, uint64_t row,
    duckdb_shim_token_text_cb cb);

int32_t duckdb_shim_udf_token_match_variant(
    duckdb_function_info info,
    const uint8_t *word_bytes, size_t word_bytes_len,
    const uint64_t *word_ends, size_t word_ends_len,
    uint64_t all_word_mask, uint8_t wide,
    duckdb_shim_token_match_io *io,
    uint8_t *wide_hits, size_t wide_hits_len,
    const void *meta_data, const void *val_data, uint64_t row,
    duckdb_shim_token_variant_cb cb);

// Register streaming C aggregate function set `sum_bucket_vectors` on conn.
// Accepts HUGEINT[], UBIGINT[], BIGINT[], or INTEGER[] and returns HUGEINT[]
// with an explicit 16,384-bucket safety cap and overflow detection.
// Returns 0 on success, non-zero on failure.
int32_t duckdb_shim_register_sum_bucket_vectors(duckdb_connection conn);

#ifdef __cplusplus
}
#endif

#endif
