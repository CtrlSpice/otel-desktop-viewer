#ifndef DUCKDB_BLOOD_SHIM_H
#define DUCKDB_BLOOD_SHIM_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

// Column type codes for duckdb_shim_appender_create_query.
enum {
    DUCKDB_SHIM_COL_BOOL = 1,
    DUCKDB_SHIM_COL_UTINYINT = 2,
    DUCKDB_SHIM_COL_INT32 = 3,
    DUCKDB_SHIM_COL_UINT32 = 4,
    DUCKDB_SHIM_COL_INT64 = 5,
    DUCKDB_SHIM_COL_UINT64 = 6,
    DUCKDB_SHIM_COL_DOUBLE = 7,
    DUCKDB_SHIM_COL_VARCHAR = 8,
    DUCKDB_SHIM_COL_BLOB = 9,
    DUCKDB_SHIM_COL_LIST_UBIGINT = 10,
    DUCKDB_SHIM_COL_LIST_DOUBLE = 11,
};

// Error reporting (thread-local). Returns full required byte length (excluding NUL).
uint64_t duckdb_shim_last_error(uint8_t *out, size_t cap);

// Database & connection lifecycle. Returns 0 on failure.
uint64_t duckdb_shim_open(const char *path);
void duckdb_shim_close(uint64_t db);
uint64_t duckdb_shim_connect(uint64_t db);
void duckdb_shim_disconnect(uint64_t conn);

// Direct SQL execution & query.
int32_t duckdb_shim_exec(uint64_t conn, const char *sql);
uint64_t duckdb_shim_query(uint64_t conn, const char *sql);

// Materialized chunk-backed result readers.
void duckdb_shim_res_destroy(uint64_t res);
uint64_t duckdb_shim_res_row_count(uint64_t res);
uint64_t duckdb_shim_res_col_count(uint64_t res);
int32_t duckdb_shim_res_is_null(uint64_t res, uint64_t col, uint64_t row);
// Writes up to cap bytes of UTF-8 text into out and returns full byte length.
uint64_t duckdb_shim_res_get_varchar(uint64_t res, uint64_t col, uint64_t row, uint8_t *out, size_t cap);
int64_t duckdb_shim_res_get_i64(uint64_t res, uint64_t col, uint64_t row);
uint64_t duckdb_shim_res_get_u64(uint64_t res, uint64_t col, uint64_t row);
double duckdb_shim_res_get_f64(uint64_t res, uint64_t col, uint64_t row);
int32_t duckdb_shim_res_get_bool(uint64_t res, uint64_t col, uint64_t row);

// Prepared statements (1-based parameter indices).
uint64_t duckdb_shim_prepare(uint64_t conn, const char *sql);
void duckdb_shim_stmt_destroy(uint64_t stmt);
int32_t duckdb_shim_stmt_clear_bindings(uint64_t stmt);
int32_t duckdb_shim_bind_null(uint64_t stmt, uint64_t idx);
int32_t duckdb_shim_bind_bool(uint64_t stmt, uint64_t idx, int32_t val);
int32_t duckdb_shim_bind_u8(uint64_t stmt, uint64_t idx, uint8_t val);
int32_t duckdb_shim_bind_i32(uint64_t stmt, uint64_t idx, int32_t val);
int32_t duckdb_shim_bind_u32(uint64_t stmt, uint64_t idx, uint32_t val);
int32_t duckdb_shim_bind_i64(uint64_t stmt, uint64_t idx, int64_t val);
int32_t duckdb_shim_bind_u64(uint64_t stmt, uint64_t idx, uint64_t val);
int32_t duckdb_shim_bind_f64(uint64_t stmt, uint64_t idx, double val);
int32_t duckdb_shim_bind_varchar(uint64_t stmt, uint64_t idx, const uint8_t *ptr, size_t len);
int32_t duckdb_shim_bind_blob(uint64_t stmt, uint64_t idx, const uint8_t *ptr, size_t len);
int32_t duckdb_shim_stmt_exec(uint64_t stmt);
uint64_t duckdb_shim_stmt_query(uint64_t stmt);

// Appenders (table appender and query appender).
uint64_t duckdb_shim_appender_create_query(uint64_t conn, const char *query,
                                           const uint8_t *col_types, size_t col_count,
                                           const char *table_name, const char *col_names_csv);
uint64_t duckdb_shim_appender_create(uint64_t conn, const char *schema, const char *table);
int32_t duckdb_shim_append_begin_row(uint64_t app);
int32_t duckdb_shim_append_end_row(uint64_t app);
int32_t duckdb_shim_append_null(uint64_t app);
int32_t duckdb_shim_append_bool(uint64_t app, int32_t val);
int32_t duckdb_shim_append_u8(uint64_t app, uint8_t val);
int32_t duckdb_shim_append_i32(uint64_t app, int32_t val);
int32_t duckdb_shim_append_u32(uint64_t app, uint32_t val);
int32_t duckdb_shim_append_i64(uint64_t app, int64_t val);
int32_t duckdb_shim_append_u64(uint64_t app, uint64_t val);
int32_t duckdb_shim_append_f64(uint64_t app, double val);
int32_t duckdb_shim_append_varchar(uint64_t app, const uint8_t *ptr, size_t len);
int32_t duckdb_shim_append_blob(uint64_t app, const uint8_t *ptr, size_t len);
int32_t duckdb_shim_append_u64_list(uint64_t app, const uint64_t *vals, size_t count);
int32_t duckdb_shim_append_f64_list(uint64_t app, const double *vals, size_t count);
int32_t duckdb_shim_appender_flush(uint64_t app);
int32_t duckdb_shim_appender_close(uint64_t app);

// Register bind-only scalar UDF stubs so verbatim schema macros bind into the catalog.
int32_t duckdb_shim_register_otel_udf_stubs(uint64_t conn);

#ifdef __cplusplus
}
#endif

#endif
