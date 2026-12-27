#define DUCKDB_STATIC_BUILD
#include "duckdb_blood_shim.h"

#include "duckdb.h"

#include <inttypes.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

extern int32_t duckdb_register_static_extensions(void);

static pthread_once_t g_ext_once = PTHREAD_ONCE_INIT;
static int32_t g_ext_rc = 0;

static void init_static_extensions(void) {
    g_ext_rc = duckdb_register_static_extensions();
}

static _Thread_local char g_last_err[4096];
static _Thread_local size_t g_last_err_len = 0;

static void clear_err(void) {
    g_last_err[0] = '\0';
    g_last_err_len = 0;
}

static void set_err(const char *msg) {
    if (msg == NULL) {
        msg = "unknown DuckDB error";
    }
    size_t n = strlen(msg);
    if (n >= sizeof(g_last_err)) {
        n = sizeof(g_last_err) - 1;
    }
    memcpy(g_last_err, msg, n);
    g_last_err[n] = '\0';
    g_last_err_len = n;
}

static void set_appender_err(duckdb_appender app, const char *fallback) {
    duckdb_error_data ed = duckdb_appender_error_data(app);
    if (ed != NULL && duckdb_error_data_has_error(ed)) {
        const char *msg = duckdb_error_data_message(ed);
        set_err(msg != NULL ? msg : fallback);
    } else {
        set_err(fallback);
    }
    if (ed != NULL) {
        duckdb_destroy_error_data(&ed);
    }
}

uint64_t duckdb_shim_last_error(uint8_t *out, size_t cap) {
    size_t n = g_last_err_len;
    if (out != NULL && cap > 0 && n > 0) {
        size_t copy = n < cap ? n : cap;
        memcpy(out, g_last_err, copy);
    }
    return (uint64_t)n;
}

// ============================================================================
// Database & connection lifecycle
// ============================================================================

uint64_t duckdb_shim_open(const char *path) {
    clear_err();
    pthread_once(&g_ext_once, init_static_extensions);
    if (g_ext_rc != 0) {
        set_err("failed to register static DuckDB extensions");
        return 0;
    }

    const char *open_path = NULL;
    if (path != NULL && path[0] != '\0' && strcmp(path, ":memory:") != 0) {
        open_path = path;
    }

    duckdb_database *db = (duckdb_database *)malloc(sizeof(duckdb_database));
    if (db == NULL) {
        set_err("out of memory allocating duckdb_database");
        return 0;
    }
    *db = NULL;

    duckdb_config cfg = NULL;
    char *err = NULL;
    if (duckdb_open_ext(open_path, db, cfg, &err) == DuckDBError) {
        if (err != NULL) {
            set_err(err);
            duckdb_free(err);
        } else {
            set_err("duckdb_open_ext failed");
        }
        if (*db != NULL) {
            duckdb_close(db);
        }
        free(db);
        return 0;
    }
    if (err != NULL) {
        duckdb_free(err);
    }
    return (uint64_t)(uintptr_t)db;
}

void duckdb_shim_close(uint64_t db_handle) {
    if (db_handle == 0) {
        return;
    }
    duckdb_database *db = (duckdb_database *)(uintptr_t)db_handle;
    if (*db != NULL) {
        duckdb_close(db);
    }
    free(db);
}

uint64_t duckdb_shim_connect(uint64_t db_handle) {
    clear_err();
    if (db_handle == 0) {
        set_err("invalid database handle");
        return 0;
    }
    duckdb_database *db = (duckdb_database *)(uintptr_t)db_handle;
    duckdb_connection *conn = (duckdb_connection *)malloc(sizeof(duckdb_connection));
    if (conn == NULL) {
        set_err("out of memory allocating duckdb_connection");
        return 0;
    }
    *conn = NULL;
    if (duckdb_connect(*db, conn) == DuckDBError) {
        set_err("duckdb_connect failed");
        if (*conn != NULL) {
            duckdb_disconnect(conn);
        }
        free(conn);
        return 0;
    }
    return (uint64_t)(uintptr_t)conn;
}

void duckdb_shim_disconnect(uint64_t conn_handle) {
    if (conn_handle == 0) {
        return;
    }
    duckdb_connection *conn = (duckdb_connection *)(uintptr_t)conn_handle;
    if (*conn != NULL) {
        duckdb_disconnect(conn);
    }
    free(conn);
}

// ============================================================================
// Materialized chunk-backed result
// ============================================================================

typedef struct {
    duckdb_data_chunk *chunks;
    uint64_t *chunk_row_starts;
    size_t chunk_count;
    size_t chunk_cap;
    uint64_t row_count;
    uint64_t col_count;
    duckdb_type *col_types;
    uint8_t *col_dec_scale;
    duckdb_type *col_dec_internal;
} ShimResult;

static void shim_res_free(ShimResult *r) {
    if (r == NULL) {
        return;
    }
    if (r->chunks != NULL) {
        for (size_t i = 0; i < r->chunk_count; i++) {
            if (r->chunks[i] != NULL) {
                duckdb_destroy_data_chunk(&r->chunks[i]);
            }
        }
        free(r->chunks);
    }
    free(r->chunk_row_starts);
    free(r->col_types);
    free(r->col_dec_scale);
    free(r->col_dec_internal);
    free(r);
}

static uint64_t wrap_result(duckdb_result *raw, bool discard_rows) {
    if (raw == NULL) {
        set_err("null duckdb_result");
        return 0;
    }
    const char *err = duckdb_result_error(raw);
    if (err != NULL) {
        set_err(err);
        duckdb_destroy_result(raw);
        return 0;
    }

    if (discard_rows) {
        // Drain streaming chunks so DuckDB completes the statement before destroy.
        for (;;) {
            duckdb_data_chunk chunk = duckdb_fetch_chunk(*raw);
            if (chunk == NULL) {
                break;
            }
            duckdb_destroy_data_chunk(&chunk);
        }
        err = duckdb_result_error(raw);
        if (err != NULL) {
            set_err(err);
            duckdb_destroy_result(raw);
            return 0;
        }
        duckdb_destroy_result(raw);
        return 1;
    }

    ShimResult *r = (ShimResult *)calloc(1, sizeof(ShimResult));
    if (r == NULL) {
        set_err("out of memory allocating ShimResult");
        duckdb_destroy_result(raw);
        return 0;
    }

    r->col_count = (uint64_t)duckdb_column_count(raw);
    if (r->col_count > 0) {
        r->col_types = (duckdb_type *)calloc((size_t)r->col_count, sizeof(duckdb_type));
        r->col_dec_scale = (uint8_t *)calloc((size_t)r->col_count, sizeof(uint8_t));
        r->col_dec_internal = (duckdb_type *)calloc((size_t)r->col_count, sizeof(duckdb_type));
        if (r->col_types == NULL || r->col_dec_scale == NULL || r->col_dec_internal == NULL) {
            set_err("out of memory allocating column metadata");
            shim_res_free(r);
            duckdb_destroy_result(raw);
            return 0;
        }
        for (uint64_t c = 0; c < r->col_count; c++) {
            r->col_types[c] = duckdb_column_type(raw, (idx_t)c);
            if (r->col_types[c] == DUCKDB_TYPE_DECIMAL) {
                duckdb_logical_type lt = duckdb_column_logical_type(raw, (idx_t)c);
                if (lt != NULL) {
                    r->col_dec_scale[c] = duckdb_decimal_scale(lt);
                    r->col_dec_internal[c] = duckdb_decimal_internal_type(lt);
                    duckdb_destroy_logical_type(&lt);
                }
            }
        }
    }

    for (;;) {
        duckdb_data_chunk chunk = duckdb_fetch_chunk(*raw);
        if (chunk == NULL) {
            break;
        }
        uint64_t sz = (uint64_t)duckdb_data_chunk_get_size(chunk);
        if (sz == 0) {
            duckdb_destroy_data_chunk(&chunk);
            continue;
        }
        if (r->chunk_count == r->chunk_cap) {
            size_t new_cap = r->chunk_cap == 0 ? 4 : r->chunk_cap * 2;
            duckdb_data_chunk *nc =
                (duckdb_data_chunk *)realloc(r->chunks, new_cap * sizeof(duckdb_data_chunk));
            uint64_t *ns = (uint64_t *)realloc(r->chunk_row_starts, new_cap * sizeof(uint64_t));
            if (nc == NULL || ns == NULL) {
                if (nc != NULL) {
                    r->chunks = nc;
                }
                if (ns != NULL) {
                    r->chunk_row_starts = ns;
                }
                duckdb_destroy_data_chunk(&chunk);
                set_err("out of memory growing result chunk buffer");
                shim_res_free(r);
                duckdb_destroy_result(raw);
                return 0;
            }
            r->chunks = nc;
            r->chunk_row_starts = ns;
            r->chunk_cap = new_cap;
        }
        r->chunks[r->chunk_count] = chunk;
        r->chunk_row_starts[r->chunk_count] = r->row_count;
        r->chunk_count++;
        r->row_count += sz;
    }

    err = duckdb_result_error(raw);
    if (err != NULL) {
        set_err(err);
        shim_res_free(r);
        duckdb_destroy_result(raw);
        return 0;
    }
    duckdb_destroy_result(raw);
    return (uint64_t)(uintptr_t)r;
}

static bool locate_cell(const ShimResult *r, uint64_t col, uint64_t row,
                        duckdb_vector *out_vec, idx_t *out_row) {
    if (r == NULL || col >= r->col_count || row >= r->row_count || r->chunk_count == 0) {
        return false;
    }
    size_t lo = 0;
    size_t hi = r->chunk_count;
    while (lo + 1 < hi) {
        size_t mid = lo + (hi - lo) / 2;
        if (r->chunk_row_starts[mid] <= row) {
            lo = mid;
        } else {
            hi = mid;
        }
    }
    *out_vec = duckdb_data_chunk_get_vector(r->chunks[lo], (idx_t)col);
    *out_row = (idx_t)(row - r->chunk_row_starts[lo]);
    return *out_vec != NULL;
}

static bool vector_cell_is_valid(duckdb_vector vec, idx_t row) {
    uint64_t *validity = duckdb_vector_get_validity(vec);
    if (validity == NULL) {
        return true;
    }
    return duckdb_validity_row_is_valid(validity, row);
}

// ============================================================================
// Direct SQL execution & query
// ============================================================================

int32_t duckdb_shim_exec(uint64_t conn_handle, const char *sql) {
    clear_err();
    if (conn_handle == 0 || sql == NULL) {
        set_err("invalid handle or null SQL");
        return -1;
    }
    duckdb_connection *conn = (duckdb_connection *)(uintptr_t)conn_handle;
    duckdb_result res;
    memset(&res, 0, sizeof(res));
    duckdb_state st = duckdb_query(*conn, sql, &res);
    if (st == DuckDBError) {
        const char *msg = duckdb_result_error(&res);
        set_err(msg != NULL ? msg : "duckdb_query failed");
        duckdb_destroy_result(&res);
        return -1;
    }
    return wrap_result(&res, true) == 0 ? -1 : 0;
}

uint64_t duckdb_shim_query(uint64_t conn_handle, const char *sql) {
    clear_err();
    if (conn_handle == 0 || sql == NULL) {
        set_err("invalid handle or null SQL");
        return 0;
    }
    duckdb_connection *conn = (duckdb_connection *)(uintptr_t)conn_handle;
    duckdb_result res;
    memset(&res, 0, sizeof(res));
    duckdb_state st = duckdb_query(*conn, sql, &res);
    if (st == DuckDBError) {
        const char *msg = duckdb_result_error(&res);
        set_err(msg != NULL ? msg : "duckdb_query failed");
        duckdb_destroy_result(&res);
        return 0;
    }
    return wrap_result(&res, false);
}

// ============================================================================
// Result readers & formatting helpers
// ============================================================================

void duckdb_shim_res_destroy(uint64_t res_handle) {
    if (res_handle == 0) {
        return;
    }
    shim_res_free((ShimResult *)(uintptr_t)res_handle);
}

uint64_t duckdb_shim_res_row_count(uint64_t res_handle) {
    if (res_handle == 0) {
        return 0;
    }
    return ((const ShimResult *)(uintptr_t)res_handle)->row_count;
}

uint64_t duckdb_shim_res_col_count(uint64_t res_handle) {
    if (res_handle == 0) {
        return 0;
    }
    return ((const ShimResult *)(uintptr_t)res_handle)->col_count;
}

int32_t duckdb_shim_res_is_null(uint64_t res_handle, uint64_t col, uint64_t row) {
    const ShimResult *r = (const ShimResult *)(uintptr_t)res_handle;
    duckdb_vector vec = NULL;
    idx_t idx = 0;
    if (!locate_cell(r, col, row, &vec, &idx)) {
        return 1;
    }
    return vector_cell_is_valid(vec, idx) ? 0 : 1;
}

typedef struct {
    uint8_t *out;
    size_t cap;
    size_t len;
} OutBuf;

static void out_append(OutBuf *b, const char *data, size_t n) {
    if (b->out != NULL && b->len < b->cap && n > 0) {
        size_t avail = b->cap - b->len;
        size_t copy = n < avail ? n : avail;
        memcpy(b->out + b->len, data, copy);
    }
    b->len += n;
}

static void out_append_cstr(OutBuf *b, const char *s) {
    out_append(b, s, strlen(s));
}

static void format_u128(OutBuf *b, unsigned __int128 v) {
    char tmp[48];
    size_t pos = sizeof(tmp);
    if (v == 0) {
        out_append(b, "0", 1);
        return;
    }
    while (v > 0) {
        tmp[--pos] = (char)('0' + (int)(v % 10));
        v /= 10;
    }
    out_append(b, tmp + pos, sizeof(tmp) - pos);
}

static void format_i128(OutBuf *b, __int128 v) {
    if (v < 0) {
        out_append(b, "-", 1);
        unsigned __int128 uv = (unsigned __int128)(-(v + 1)) + 1;
        format_u128(b, uv);
    } else {
        format_u128(b, (unsigned __int128)v);
    }
}

static void format_decimal(OutBuf *b, __int128 v, uint8_t scale) {
    if (scale == 0) {
        format_i128(b, v);
        return;
    }
    unsigned __int128 uv;
    if (v < 0) {
        out_append(b, "-", 1);
        uv = (unsigned __int128)(-(v + 1)) + 1;
    } else {
        uv = (unsigned __int128)v;
    }
    char digits[48];
    size_t len = 0;
    if (uv == 0) {
        digits[len++] = '0';
    } else {
        while (uv > 0) {
            digits[len++] = (char)('0' + (int)(uv % 10));
            uv /= 10;
        }
    }
    if (len <= scale) {
        out_append(b, "0.", 2);
        for (size_t i = 0; i < (size_t)scale - len; i++) {
            out_append(b, "0", 1);
        }
        for (size_t i = len; i > 0; i--) {
            out_append(b, &digits[i - 1], 1);
        }
    } else {
        size_t int_len = len - scale;
        for (size_t i = 0; i < int_len; i++) {
            out_append(b, &digits[len - 1 - i], 1);
        }
        out_append(b, ".", 1);
        for (size_t i = 0; i < scale; i++) {
            out_append(b, &digits[scale - 1 - i], 1);
        }
    }
}

static void format_date(OutBuf *b, int32_t days) {
    // Howard Hinnant's civil_from_days.
    int64_t z = (int64_t)days + 719468;
    int64_t era = (z >= 0 ? z : z - 146096) / 146097;
    uint64_t doe = (uint64_t)(z - era * 146097);
    uint64_t yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
    int64_t y = (int64_t)yoe + era * 400;
    uint64_t doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    uint64_t mp = (5 * doy + 2) / 153;
    uint64_t d = doy - (153 * mp + 2) / 5 + 1;
    uint64_t m = mp < 10 ? mp + 3 : mp - 9;
    if (m <= 2) {
        y += 1;
    }
    char tmp[32];
    int n = snprintf(tmp, sizeof(tmp), "%04lld-%02llu-%02llu",
                     (long long)y, (unsigned long long)m, (unsigned long long)d);
    if (n > 0) {
        out_append(b, tmp, (size_t)n);
    }
}

static void format_time_micros(OutBuf *b, int64_t micros) {
    int64_t secs = micros / 1000000;
    int64_t frac = micros % 1000000;
    if (frac < 0) {
        frac += 1000000;
        secs -= 1;
    }
    int64_t h = secs / 3600;
    int64_t m = (secs % 3600) / 60;
    int64_t s = secs % 60;
    char tmp[32];
    int n;
    if (frac == 0) {
        n = snprintf(tmp, sizeof(tmp), "%02lld:%02lld:%02lld",
                     (long long)h, (long long)m, (long long)s);
    } else {
        n = snprintf(tmp, sizeof(tmp), "%02lld:%02lld:%02lld.%06lld",
                     (long long)h, (long long)m, (long long)s, (long long)frac);
        while (n > 0 && tmp[n - 1] == '0') {
            n--;
        }
    }
    if (n > 0) {
        out_append(b, tmp, (size_t)n);
    }
}

static void format_timestamp_micros(OutBuf *b, int64_t micros) {
    int64_t days = micros / 86400000000LL;
    int64_t rem = micros % 86400000000LL;
    if (rem < 0) {
        rem += 86400000000LL;
        days -= 1;
    }
    format_date(b, (int32_t)days);
    out_append(b, " ", 1);
    format_time_micros(b, rem);
}

static void format_vector_value(OutBuf *b, duckdb_vector vec, duckdb_type ty,
                                uint8_t dec_scale, duckdb_type dec_internal, idx_t idx) {
    if (!vector_cell_is_valid(vec, idx)) {
        return;
    }
    void *data = duckdb_vector_get_data(vec);
    if (data == NULL) {
        return;
    }
    char tmp[128];
    int n;
    switch (ty) {
        case DUCKDB_TYPE_BOOLEAN: {
            bool v = ((const bool *)data)[idx];
            out_append_cstr(b, v ? "true" : "false");
            return;
        }
        case DUCKDB_TYPE_TINYINT: {
            n = snprintf(tmp, sizeof(tmp), "%" PRId8, ((const int8_t *)data)[idx]);
            if (n > 0) out_append(b, tmp, (size_t)n);
            return;
        }
        case DUCKDB_TYPE_SMALLINT: {
            n = snprintf(tmp, sizeof(tmp), "%" PRId16, ((const int16_t *)data)[idx]);
            if (n > 0) out_append(b, tmp, (size_t)n);
            return;
        }
        case DUCKDB_TYPE_INTEGER: {
            n = snprintf(tmp, sizeof(tmp), "%" PRId32, ((const int32_t *)data)[idx]);
            if (n > 0) out_append(b, tmp, (size_t)n);
            return;
        }
        case DUCKDB_TYPE_BIGINT: {
            n = snprintf(tmp, sizeof(tmp), "%" PRId64, ((const int64_t *)data)[idx]);
            if (n > 0) out_append(b, tmp, (size_t)n);
            return;
        }
        case DUCKDB_TYPE_UTINYINT: {
            n = snprintf(tmp, sizeof(tmp), "%" PRIu8, ((const uint8_t *)data)[idx]);
            if (n > 0) out_append(b, tmp, (size_t)n);
            return;
        }
        case DUCKDB_TYPE_USMALLINT: {
            n = snprintf(tmp, sizeof(tmp), "%" PRIu16, ((const uint16_t *)data)[idx]);
            if (n > 0) out_append(b, tmp, (size_t)n);
            return;
        }
        case DUCKDB_TYPE_UINTEGER: {
            n = snprintf(tmp, sizeof(tmp), "%" PRIu32, ((const uint32_t *)data)[idx]);
            if (n > 0) out_append(b, tmp, (size_t)n);
            return;
        }
        case DUCKDB_TYPE_UBIGINT: {
            n = snprintf(tmp, sizeof(tmp), "%" PRIu64, ((const uint64_t *)data)[idx]);
            if (n > 0) out_append(b, tmp, (size_t)n);
            return;
        }
        case DUCKDB_TYPE_FLOAT: {
            n = snprintf(tmp, sizeof(tmp), "%.9g", (double)((const float *)data)[idx]);
            if (n > 0) out_append(b, tmp, (size_t)n);
            return;
        }
        case DUCKDB_TYPE_DOUBLE: {
            n = snprintf(tmp, sizeof(tmp), "%.17g", ((const double *)data)[idx]);
            if (n > 0) out_append(b, tmp, (size_t)n);
            return;
        }
        case DUCKDB_TYPE_HUGEINT: {
            duckdb_hugeint h = ((const duckdb_hugeint *)data)[idx];
            __int128 v = (__int128)(((unsigned __int128)(uint64_t)h.upper << 64) | (unsigned __int128)h.lower);
            format_i128(b, v);
            return;
        }
        case DUCKDB_TYPE_UHUGEINT: {
            duckdb_uhugeint h = ((const duckdb_uhugeint *)data)[idx];
            unsigned __int128 v = ((unsigned __int128)h.upper << 64) | (unsigned __int128)h.lower;
            format_u128(b, v);
            return;
        }
        case DUCKDB_TYPE_VARCHAR:
        case DUCKDB_TYPE_BLOB: {
            duckdb_string_t *strs = (duckdb_string_t *)data;
            uint32_t slen = duckdb_string_t_length(strs[idx]);
            const char *sptr = duckdb_string_t_data(&strs[idx]);
            if (sptr != NULL && slen > 0) {
                out_append(b, sptr, (size_t)slen);
            }
            return;
        }
        case DUCKDB_TYPE_UUID: {
            // DuckDB flips the sign bit of the upper 64 bits for sort ordering.
            duckdb_hugeint h = ((const duckdb_hugeint *)data)[idx];
            uint64_t hi = (uint64_t)h.upper ^ UINT64_C(0x8000000000000000);
            uint64_t lo = h.lower;
            n = snprintf(
                tmp, sizeof(tmp),
                "%08" PRIx32 "-%04" PRIx16 "-%04" PRIx16 "-%04" PRIx16 "-%012" PRIx64,
                (uint32_t)(hi >> 32),
                (uint16_t)((hi >> 16) & 0xffff),
                (uint16_t)(hi & 0xffff),
                (uint16_t)(lo >> 48),
                lo & UINT64_C(0xffffffffffff));
            if (n > 0) out_append(b, tmp, (size_t)n);
            return;
        }
        case DUCKDB_TYPE_DECIMAL: {
            __int128 v = 0;
            switch (dec_internal) {
                case DUCKDB_TYPE_SMALLINT:
                    v = ((const int16_t *)data)[idx];
                    break;
                case DUCKDB_TYPE_INTEGER:
                    v = ((const int32_t *)data)[idx];
                    break;
                case DUCKDB_TYPE_BIGINT:
                    v = ((const int64_t *)data)[idx];
                    break;
                default: {
                    duckdb_hugeint h = ((const duckdb_hugeint *)data)[idx];
                    v = (__int128)(((unsigned __int128)(uint64_t)h.upper << 64) | (unsigned __int128)h.lower);
                    break;
                }
            }
            format_decimal(b, v, dec_scale);
            return;
        }
        case DUCKDB_TYPE_DATE: {
            format_date(b, ((const int32_t *)data)[idx]);
            return;
        }
        case DUCKDB_TYPE_TIME: {
            format_time_micros(b, ((const int64_t *)data)[idx]);
            return;
        }
        case DUCKDB_TYPE_TIMESTAMP:
        case DUCKDB_TYPE_TIMESTAMP_TZ: {
            format_timestamp_micros(b, ((const int64_t *)data)[idx]);
            return;
        }
        case DUCKDB_TYPE_TIMESTAMP_S: {
            format_timestamp_micros(b, ((const int64_t *)data)[idx] * 1000000LL);
            return;
        }
        case DUCKDB_TYPE_TIMESTAMP_MS: {
            format_timestamp_micros(b, ((const int64_t *)data)[idx] * 1000LL);
            return;
        }
        case DUCKDB_TYPE_TIMESTAMP_NS:
        case DUCKDB_TYPE_TIMESTAMP_TZ_NS: {
            format_timestamp_micros(b, ((const int64_t *)data)[idx] / 1000LL);
            return;
        }
        case DUCKDB_TYPE_LIST: {
            const duckdb_list_entry *entries = (const duckdb_list_entry *)data;
            duckdb_list_entry e = entries[idx];
            duckdb_vector child = duckdb_list_vector_get_child(vec);
            if (child == NULL) {
                return;
            }
            duckdb_logical_type clt = duckdb_vector_get_column_type(child);
            duckdb_type cty = clt != NULL ? duckdb_get_type_id(clt) : DUCKDB_TYPE_INVALID;
            uint8_t cscale = 0;
            duckdb_type cinternal = DUCKDB_TYPE_INVALID;
            if (clt != NULL && cty == DUCKDB_TYPE_DECIMAL) {
                cscale = duckdb_decimal_scale(clt);
                cinternal = duckdb_decimal_internal_type(clt);
            }
            if (clt != NULL) {
                duckdb_destroy_logical_type(&clt);
            }
            out_append(b, "[", 1);
            for (uint64_t i = 0; i < e.length; i++) {
                if (i > 0) {
                    out_append(b, ", ", 2);
                }
                if (!vector_cell_is_valid(child, (idx_t)(e.offset + i))) {
                    out_append_cstr(b, "NULL");
                } else {
                    format_vector_value(b, child, cty, cscale, cinternal, (idx_t)(e.offset + i));
                }
            }
            out_append(b, "]", 1);
            return;
        }
        default:
            return;
    }
}

uint64_t duckdb_shim_res_get_varchar(uint64_t res_handle, uint64_t col, uint64_t row,
                                     uint8_t *out, size_t cap) {
    const ShimResult *r = (const ShimResult *)(uintptr_t)res_handle;
    duckdb_vector vec = NULL;
    idx_t idx = 0;
    if (!locate_cell(r, col, row, &vec, &idx)) {
        return 0;
    }
    if (!vector_cell_is_valid(vec, idx)) {
        return 0;
    }
    OutBuf b = {out, cap, 0};
    format_vector_value(&b, vec, r->col_types[col], r->col_dec_scale[col],
                        r->col_dec_internal[col], idx);
    return (uint64_t)b.len;
}

int64_t duckdb_shim_res_get_i64(uint64_t res_handle, uint64_t col, uint64_t row) {
    const ShimResult *r = (const ShimResult *)(uintptr_t)res_handle;
    duckdb_vector vec = NULL;
    idx_t idx = 0;
    if (!locate_cell(r, col, row, &vec, &idx) || !vector_cell_is_valid(vec, idx)) {
        return 0;
    }
    void *data = duckdb_vector_get_data(vec);
    if (data == NULL) {
        return 0;
    }
    switch (r->col_types[col]) {
        case DUCKDB_TYPE_BOOLEAN:
            return ((const bool *)data)[idx] ? 1 : 0;
        case DUCKDB_TYPE_TINYINT:
            return (int64_t)((const int8_t *)data)[idx];
        case DUCKDB_TYPE_SMALLINT:
            return (int64_t)((const int16_t *)data)[idx];
        case DUCKDB_TYPE_INTEGER:
            return (int64_t)((const int32_t *)data)[idx];
        case DUCKDB_TYPE_BIGINT:
            return ((const int64_t *)data)[idx];
        case DUCKDB_TYPE_UTINYINT:
            return (int64_t)((const uint8_t *)data)[idx];
        case DUCKDB_TYPE_USMALLINT:
            return (int64_t)((const uint16_t *)data)[idx];
        case DUCKDB_TYPE_UINTEGER:
            return (int64_t)((const uint32_t *)data)[idx];
        case DUCKDB_TYPE_UBIGINT:
            return (int64_t)((const uint64_t *)data)[idx];
        case DUCKDB_TYPE_HUGEINT:
            return (int64_t)((const duckdb_hugeint *)data)[idx].lower;
        case DUCKDB_TYPE_FLOAT:
            return (int64_t)((const float *)data)[idx];
        case DUCKDB_TYPE_DOUBLE:
            return (int64_t)((const double *)data)[idx];
        default:
            return 0;
    }
}

uint64_t duckdb_shim_res_get_u64(uint64_t res_handle, uint64_t col, uint64_t row) {
    const ShimResult *r = (const ShimResult *)(uintptr_t)res_handle;
    duckdb_vector vec = NULL;
    idx_t idx = 0;
    if (!locate_cell(r, col, row, &vec, &idx) || !vector_cell_is_valid(vec, idx)) {
        return 0;
    }
    void *data = duckdb_vector_get_data(vec);
    if (data == NULL) {
        return 0;
    }
    switch (r->col_types[col]) {
        case DUCKDB_TYPE_BOOLEAN:
            return ((const bool *)data)[idx] ? 1 : 0;
        case DUCKDB_TYPE_TINYINT:
            return (uint64_t)((const int8_t *)data)[idx];
        case DUCKDB_TYPE_SMALLINT:
            return (uint64_t)((const int16_t *)data)[idx];
        case DUCKDB_TYPE_INTEGER:
            return (uint64_t)((const int32_t *)data)[idx];
        case DUCKDB_TYPE_BIGINT:
            return (uint64_t)((const int64_t *)data)[idx];
        case DUCKDB_TYPE_UTINYINT:
            return (uint64_t)((const uint8_t *)data)[idx];
        case DUCKDB_TYPE_USMALLINT:
            return (uint64_t)((const uint16_t *)data)[idx];
        case DUCKDB_TYPE_UINTEGER:
            return (uint64_t)((const uint32_t *)data)[idx];
        case DUCKDB_TYPE_UBIGINT:
            return ((const uint64_t *)data)[idx];
        case DUCKDB_TYPE_UHUGEINT:
            return ((const duckdb_uhugeint *)data)[idx].lower;
        case DUCKDB_TYPE_HUGEINT:
            return ((const duckdb_hugeint *)data)[idx].lower;
        case DUCKDB_TYPE_FLOAT:
            return (uint64_t)((const float *)data)[idx];
        case DUCKDB_TYPE_DOUBLE:
            return (uint64_t)((const double *)data)[idx];
        default:
            return 0;
    }
}

double duckdb_shim_res_get_f64(uint64_t res_handle, uint64_t col, uint64_t row) {
    const ShimResult *r = (const ShimResult *)(uintptr_t)res_handle;
    duckdb_vector vec = NULL;
    idx_t idx = 0;
    if (!locate_cell(r, col, row, &vec, &idx) || !vector_cell_is_valid(vec, idx)) {
        return 0.0;
    }
    void *data = duckdb_vector_get_data(vec);
    if (data == NULL) {
        return 0.0;
    }
    switch (r->col_types[col]) {
        case DUCKDB_TYPE_FLOAT:
            return (double)((const float *)data)[idx];
        case DUCKDB_TYPE_DOUBLE:
            return ((const double *)data)[idx];
        case DUCKDB_TYPE_TINYINT:
            return (double)((const int8_t *)data)[idx];
        case DUCKDB_TYPE_SMALLINT:
            return (double)((const int16_t *)data)[idx];
        case DUCKDB_TYPE_INTEGER:
            return (double)((const int32_t *)data)[idx];
        case DUCKDB_TYPE_BIGINT:
            return (double)((const int64_t *)data)[idx];
        case DUCKDB_TYPE_UTINYINT:
            return (double)((const uint8_t *)data)[idx];
        case DUCKDB_TYPE_USMALLINT:
            return (double)((const uint16_t *)data)[idx];
        case DUCKDB_TYPE_UINTEGER:
            return (double)((const uint32_t *)data)[idx];
        case DUCKDB_TYPE_UBIGINT:
            return (double)((const uint64_t *)data)[idx];
        case DUCKDB_TYPE_HUGEINT:
            return duckdb_hugeint_to_double(((const duckdb_hugeint *)data)[idx]);
        case DUCKDB_TYPE_UHUGEINT:
            return duckdb_uhugeint_to_double(((const duckdb_uhugeint *)data)[idx]);
        case DUCKDB_TYPE_DECIMAL: {
            duckdb_decimal d;
            d.width = 0;
            d.scale = r->col_dec_scale[col];
            d.value.upper = 0;
            d.value.lower = 0;
            switch (r->col_dec_internal[col]) {
                case DUCKDB_TYPE_SMALLINT: {
                    int64_t x = ((const int16_t *)data)[idx];
                    d.value.lower = (uint64_t)x;
                    d.value.upper = x < 0 ? -1 : 0;
                    break;
                }
                case DUCKDB_TYPE_INTEGER: {
                    int64_t x = ((const int32_t *)data)[idx];
                    d.value.lower = (uint64_t)x;
                    d.value.upper = x < 0 ? -1 : 0;
                    break;
                }
                case DUCKDB_TYPE_BIGINT: {
                    int64_t x = ((const int64_t *)data)[idx];
                    d.value.lower = (uint64_t)x;
                    d.value.upper = x < 0 ? -1 : 0;
                    break;
                }
                default:
                    d.value = ((const duckdb_hugeint *)data)[idx];
                    break;
            }
            return duckdb_decimal_to_double(d);
        }
        default:
            return 0.0;
    }
}

int32_t duckdb_shim_res_get_bool(uint64_t res_handle, uint64_t col, uint64_t row) {
    const ShimResult *r = (const ShimResult *)(uintptr_t)res_handle;
    duckdb_vector vec = NULL;
    idx_t idx = 0;
    if (!locate_cell(r, col, row, &vec, &idx) || !vector_cell_is_valid(vec, idx)) {
        return 0;
    }
    void *data = duckdb_vector_get_data(vec);
    if (data == NULL) {
        return 0;
    }
    if (r->col_types[col] == DUCKDB_TYPE_BOOLEAN) {
        return ((const bool *)data)[idx] ? 1 : 0;
    }
    return duckdb_shim_res_get_i64(res_handle, col, row) != 0 ? 1 : 0;
}

// ============================================================================
// Prepared statements
// ============================================================================

uint64_t duckdb_shim_prepare(uint64_t conn_handle, const char *sql) {
    clear_err();
    if (conn_handle == 0 || sql == NULL) {
        set_err("invalid handle or null SQL");
        return 0;
    }
    duckdb_connection *conn = (duckdb_connection *)(uintptr_t)conn_handle;
    duckdb_prepared_statement *stmt =
        (duckdb_prepared_statement *)malloc(sizeof(duckdb_prepared_statement));
    if (stmt == NULL) {
        set_err("out of memory allocating duckdb_prepared_statement");
        return 0;
    }
    *stmt = NULL;
    if (duckdb_prepare(*conn, sql, stmt) == DuckDBError) {
        const char *msg = (*stmt != NULL) ? duckdb_prepare_error(*stmt) : NULL;
        set_err(msg != NULL ? msg : "duckdb_prepare failed");
        if (*stmt != NULL) {
            duckdb_destroy_prepare(stmt);
        }
        free(stmt);
        return 0;
    }
    return (uint64_t)(uintptr_t)stmt;
}

void duckdb_shim_stmt_destroy(uint64_t stmt_handle) {
    if (stmt_handle == 0) {
        return;
    }
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    if (*stmt != NULL) {
        duckdb_destroy_prepare(stmt);
    }
    free(stmt);
}

static int32_t check_stmt_state(duckdb_prepared_statement *stmt, duckdb_state st,
                                const char *fallback) {
    if (st == DuckDBError) {
        const char *msg = duckdb_prepare_error(*stmt);
        set_err(msg != NULL ? msg : fallback);
        return -1;
    }
    return 0;
}

int32_t duckdb_shim_stmt_clear_bindings(uint64_t stmt_handle) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return -1;
    }
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    return check_stmt_state(stmt, duckdb_clear_bindings(*stmt), "duckdb_clear_bindings failed");
}

int32_t duckdb_shim_bind_null(uint64_t stmt_handle, uint64_t idx) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return -1;
    }
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    return check_stmt_state(stmt, duckdb_bind_null(*stmt, (idx_t)idx), "duckdb_bind_null failed");
}

int32_t duckdb_shim_bind_bool(uint64_t stmt_handle, uint64_t idx, int32_t val) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return -1;
    }
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    return check_stmt_state(stmt, duckdb_bind_boolean(*stmt, (idx_t)idx, val != 0),
                            "duckdb_bind_boolean failed");
}

int32_t duckdb_shim_bind_u8(uint64_t stmt_handle, uint64_t idx, uint8_t val) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return -1;
    }
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    return check_stmt_state(stmt, duckdb_bind_uint8(*stmt, (idx_t)idx, val),
                            "duckdb_bind_uint8 failed");
}

int32_t duckdb_shim_bind_i32(uint64_t stmt_handle, uint64_t idx, int32_t val) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return -1;
    }
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    return check_stmt_state(stmt, duckdb_bind_int32(*stmt, (idx_t)idx, val),
                            "duckdb_bind_int32 failed");
}

int32_t duckdb_shim_bind_u32(uint64_t stmt_handle, uint64_t idx, uint32_t val) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return -1;
    }
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    return check_stmt_state(stmt, duckdb_bind_uint32(*stmt, (idx_t)idx, val),
                            "duckdb_bind_uint32 failed");
}

int32_t duckdb_shim_bind_i64(uint64_t stmt_handle, uint64_t idx, int64_t val) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return -1;
    }
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    return check_stmt_state(stmt, duckdb_bind_int64(*stmt, (idx_t)idx, val),
                            "duckdb_bind_int64 failed");
}

int32_t duckdb_shim_bind_u64(uint64_t stmt_handle, uint64_t idx, uint64_t val) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return -1;
    }
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    return check_stmt_state(stmt, duckdb_bind_uint64(*stmt, (idx_t)idx, val),
                            "duckdb_bind_uint64 failed");
}

int32_t duckdb_shim_bind_f64(uint64_t stmt_handle, uint64_t idx, double val) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return -1;
    }
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    return check_stmt_state(stmt, duckdb_bind_double(*stmt, (idx_t)idx, val),
                            "duckdb_bind_double failed");
}

int32_t duckdb_shim_bind_varchar(uint64_t stmt_handle, uint64_t idx,
                                 const uint8_t *ptr, size_t len) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return -1;
    }
    if (ptr == NULL && len > 0) {
        set_err("null pointer with non-zero length in duckdb_shim_bind_varchar");
        return -1;
    }
    const char *s = (ptr != NULL) ? (const char *)ptr : "";
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    return check_stmt_state(stmt, duckdb_bind_varchar_length(*stmt, (idx_t)idx, s, (idx_t)len),
                            "duckdb_bind_varchar_length failed");
}

int32_t duckdb_shim_bind_blob(uint64_t stmt_handle, uint64_t idx,
                              const uint8_t *ptr, size_t len) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return -1;
    }
    if (ptr == NULL && len > 0) {
        set_err("null pointer with non-zero length in duckdb_shim_bind_blob");
        return -1;
    }
    static const uint8_t empty = 0;
    const void *p = (ptr != NULL) ? (const void *)ptr : (const void *)&empty;
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    return check_stmt_state(stmt, duckdb_bind_blob(*stmt, (idx_t)idx, p, (idx_t)len),
                            "duckdb_bind_blob failed");
}

int32_t duckdb_shim_stmt_exec(uint64_t stmt_handle) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return -1;
    }
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    duckdb_result res;
    memset(&res, 0, sizeof(res));
    duckdb_state st = duckdb_execute_prepared(*stmt, &res);
    if (st == DuckDBError) {
        const char *msg = duckdb_result_error(&res);
        set_err(msg != NULL ? msg : "duckdb_execute_prepared failed");
        duckdb_destroy_result(&res);
        return -1;
    }
    return wrap_result(&res, true) == 0 ? -1 : 0;
}

uint64_t duckdb_shim_stmt_query(uint64_t stmt_handle) {
    clear_err();
    if (stmt_handle == 0) {
        set_err("invalid statement handle");
        return 0;
    }
    duckdb_prepared_statement *stmt = (duckdb_prepared_statement *)(uintptr_t)stmt_handle;
    duckdb_result res;
    memset(&res, 0, sizeof(res));
    duckdb_state st = duckdb_execute_prepared(*stmt, &res);
    if (st == DuckDBError) {
        const char *msg = duckdb_result_error(&res);
        set_err(msg != NULL ? msg : "duckdb_execute_prepared failed");
        duckdb_destroy_result(&res);
        return 0;
    }
    return wrap_result(&res, false);
}

// ============================================================================
// Appenders
// ============================================================================

static duckdb_logical_type make_logical_type(uint8_t code) {
    switch (code) {
        case DUCKDB_SHIM_COL_BOOL:
            return duckdb_create_logical_type(DUCKDB_TYPE_BOOLEAN);
        case DUCKDB_SHIM_COL_UTINYINT:
            return duckdb_create_logical_type(DUCKDB_TYPE_UTINYINT);
        case DUCKDB_SHIM_COL_INT32:
            return duckdb_create_logical_type(DUCKDB_TYPE_INTEGER);
        case DUCKDB_SHIM_COL_UINT32:
            return duckdb_create_logical_type(DUCKDB_TYPE_UINTEGER);
        case DUCKDB_SHIM_COL_INT64:
            return duckdb_create_logical_type(DUCKDB_TYPE_BIGINT);
        case DUCKDB_SHIM_COL_UINT64:
            return duckdb_create_logical_type(DUCKDB_TYPE_UBIGINT);
        case DUCKDB_SHIM_COL_DOUBLE:
            return duckdb_create_logical_type(DUCKDB_TYPE_DOUBLE);
        case DUCKDB_SHIM_COL_VARCHAR:
            return duckdb_create_logical_type(DUCKDB_TYPE_VARCHAR);
        case DUCKDB_SHIM_COL_BLOB:
            return duckdb_create_logical_type(DUCKDB_TYPE_BLOB);
        case DUCKDB_SHIM_COL_LIST_UBIGINT: {
            duckdb_logical_type elem = duckdb_create_logical_type(DUCKDB_TYPE_UBIGINT);
            if (elem == NULL) return NULL;
            duckdb_logical_type list = duckdb_create_list_type(elem);
            duckdb_destroy_logical_type(&elem);
            return list;
        }
        case DUCKDB_SHIM_COL_LIST_DOUBLE: {
            duckdb_logical_type elem = duckdb_create_logical_type(DUCKDB_TYPE_DOUBLE);
            if (elem == NULL) return NULL;
            duckdb_logical_type list = duckdb_create_list_type(elem);
            duckdb_destroy_logical_type(&elem);
            return list;
        }
        default:
            return NULL;
    }
}

uint64_t duckdb_shim_appender_create_query(uint64_t conn_handle, const char *query,
                                           const uint8_t *col_types, size_t col_count,
                                           const char *table_name, const char *col_names_csv) {
    clear_err();
    if (conn_handle == 0 || query == NULL || (col_count > 0 && col_types == NULL)) {
        set_err("invalid arguments to duckdb_shim_appender_create_query");
        return 0;
    }

    duckdb_logical_type *types = NULL;
    if (col_count > 0) {
        types = (duckdb_logical_type *)calloc(col_count, sizeof(duckdb_logical_type));
        if (types == NULL) {
            set_err("out of memory allocating logical types");
            return 0;
        }
        for (size_t i = 0; i < col_count; i++) {
            types[i] = make_logical_type(col_types[i]);
            if (types[i] == NULL) {
                for (size_t j = 0; j < i; j++) {
                    duckdb_destroy_logical_type(&types[j]);
                }
                free(types);
                set_err("unknown appender column type code");
                return 0;
            }
        }
    }

    char *csv_copy = NULL;
    const char **col_names = NULL;
    if (col_names_csv != NULL && col_names_csv[0] != '\0') {
        if (col_count == 0) {
            set_err("col_names_csv provided with col_count == 0");
            return 0;
        }
        size_t csv_len = strlen(col_names_csv);
        csv_copy = (char *)malloc(csv_len + 1);
        col_names = (const char **)calloc(col_count, sizeof(const char *));
        if (csv_copy == NULL || col_names == NULL) {
            free(csv_copy);
            free(col_names);
            for (size_t i = 0; i < col_count; i++) {
                duckdb_destroy_logical_type(&types[i]);
            }
            free(types);
            set_err("out of memory splitting column names");
            return 0;
        }
        memcpy(csv_copy, col_names_csv, csv_len + 1);
        size_t idx = 0;
        char *p = csv_copy;
        col_names[idx++] = p;
        bool too_many = false;
        while (*p != '\0') {
            if (*p == ',') {
                if (idx >= col_count) {
                    too_many = true;
                    break;
                }
                *p = '\0';
                col_names[idx++] = p + 1;
            }
            p++;
        }
        if (too_many || idx != col_count) {
            free(csv_copy);
            free(col_names);
            for (size_t i = 0; i < col_count; i++) {
                duckdb_destroy_logical_type(&types[i]);
            }
            free(types);
            set_err("col_names_csv count does not match col_count");
            return 0;
        }
    }

    const char *tbl = (table_name != NULL && table_name[0] != '\0') ? table_name : NULL;
    duckdb_connection *conn = (duckdb_connection *)(uintptr_t)conn_handle;
    duckdb_appender *app = (duckdb_appender *)malloc(sizeof(duckdb_appender));
    if (app == NULL) {
        free(csv_copy);
        free(col_names);
        for (size_t i = 0; i < col_count; i++) {
            duckdb_destroy_logical_type(&types[i]);
        }
        free(types);
        set_err("out of memory allocating duckdb_appender");
        return 0;
    }
    *app = NULL;

    duckdb_state st = duckdb_appender_create_query(*conn, query, (idx_t)col_count, types,
                                                   tbl, col_names, app);

    free(csv_copy);
    free(col_names);
    if (types != NULL) {
        for (size_t i = 0; i < col_count; i++) {
            duckdb_destroy_logical_type(&types[i]);
        }
        free(types);
    }

    if (st == DuckDBError) {
        if (*app != NULL) {
            set_appender_err(*app, "duckdb_appender_create_query failed");
            duckdb_appender_destroy(app);
        } else {
            set_err("duckdb_appender_create_query failed");
        }
        free(app);
        return 0;
    }
    return (uint64_t)(uintptr_t)app;
}

uint64_t duckdb_shim_appender_create(uint64_t conn_handle, const char *schema, const char *table) {
    clear_err();
    if (conn_handle == 0 || table == NULL || table[0] == '\0') {
        set_err("invalid arguments to duckdb_shim_appender_create");
        return 0;
    }
    const char *sch = (schema != NULL && schema[0] != '\0') ? schema : NULL;
    duckdb_connection *conn = (duckdb_connection *)(uintptr_t)conn_handle;
    duckdb_appender *app = (duckdb_appender *)malloc(sizeof(duckdb_appender));
    if (app == NULL) {
        set_err("out of memory allocating duckdb_appender");
        return 0;
    }
    *app = NULL;
    duckdb_state st;
    if (sch != NULL && strcmp(sch, "temp") == 0) {
        st = duckdb_appender_create_ext(*conn, "temp", "main", table, app);
    } else {
        st = duckdb_appender_create(*conn, sch, table, app);
    }
    if (st == DuckDBError) {
        if (*app != NULL) {
            set_appender_err(*app, "duckdb_appender_create failed");
            duckdb_appender_destroy(app);
        } else {
            set_err("duckdb_appender_create failed");
        }
        free(app);
        return 0;
    }
    return (uint64_t)(uintptr_t)app;
}

static int32_t check_app_state(duckdb_appender *app, duckdb_state st, const char *fallback) {
    if (st == DuckDBError) {
        set_appender_err(*app, fallback);
        return -1;
    }
    return 0;
}

int32_t duckdb_shim_append_begin_row(uint64_t app_handle) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_appender_begin_row(*app), "duckdb_appender_begin_row failed");
}

int32_t duckdb_shim_append_end_row(uint64_t app_handle) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_appender_end_row(*app), "duckdb_appender_end_row failed");
}

int32_t duckdb_shim_append_null(uint64_t app_handle) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_append_null(*app), "duckdb_append_null failed");
}

int32_t duckdb_shim_append_bool(uint64_t app_handle, int32_t val) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_append_bool(*app, val != 0), "duckdb_append_bool failed");
}

int32_t duckdb_shim_append_u8(uint64_t app_handle, uint8_t val) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_append_uint8(*app, val), "duckdb_append_uint8 failed");
}

int32_t duckdb_shim_append_i32(uint64_t app_handle, int32_t val) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_append_int32(*app, val), "duckdb_append_int32 failed");
}

int32_t duckdb_shim_append_u32(uint64_t app_handle, uint32_t val) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_append_uint32(*app, val), "duckdb_append_uint32 failed");
}

int32_t duckdb_shim_append_i64(uint64_t app_handle, int64_t val) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_append_int64(*app, val), "duckdb_append_int64 failed");
}

int32_t duckdb_shim_append_u64(uint64_t app_handle, uint64_t val) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_append_uint64(*app, val), "duckdb_append_uint64 failed");
}

int32_t duckdb_shim_append_f64(uint64_t app_handle, double val) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_append_double(*app, val), "duckdb_append_double failed");
}

int32_t duckdb_shim_append_varchar(uint64_t app_handle, const uint8_t *ptr, size_t len) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    if (ptr == NULL && len > 0) {
        set_err("null pointer with non-zero length in duckdb_shim_append_varchar");
        return -1;
    }
    const char *s = (ptr != NULL) ? (const char *)ptr : "";
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_append_varchar_length(*app, s, (idx_t)len),
                            "duckdb_append_varchar_length failed");
}

int32_t duckdb_shim_append_blob(uint64_t app_handle, const uint8_t *ptr, size_t len) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    if (ptr == NULL && len > 0) {
        set_err("null pointer with non-zero length in duckdb_shim_append_blob");
        return -1;
    }
    static const uint8_t empty = 0;
    const void *p = (ptr != NULL) ? (const void *)ptr : (const void *)&empty;
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_append_blob(*app, p, (idx_t)len),
                            "duckdb_append_blob failed");
}

#define DUCKDB_SHIM_MAX_LIST_ELEMS ((size_t)16384)

int32_t duckdb_shim_append_u64_list(uint64_t app_handle, const uint64_t *vals, size_t count) {
    clear_err();
    if (app_handle == 0 || (count > 0 && vals == NULL)) {
        set_err("invalid arguments to duckdb_shim_append_u64_list");
        return -1;
    }
    if (count > DUCKDB_SHIM_MAX_LIST_ELEMS) {
        set_err("u64 list element count exceeds maximum allowed buckets");
        return -1;
    }
    duckdb_logical_type elem_type = duckdb_create_logical_type(DUCKDB_TYPE_UBIGINT);
    if (elem_type == NULL) {
        set_err("out of memory allocating UBIGINT logical type");
        return -1;
    }
    duckdb_value dummy = NULL;
    duckdb_value *items = &dummy;
    if (count > 0) {
        items = (duckdb_value *)calloc(count, sizeof(duckdb_value));
        if (items == NULL) {
            duckdb_destroy_logical_type(&elem_type);
            set_err("out of memory allocating u64 list items");
            return -1;
        }
        for (size_t i = 0; i < count; i++) {
            items[i] = duckdb_create_uint64(vals[i]);
            if (items[i] == NULL) {
                for (size_t j = 0; j < i; j++) {
                    duckdb_destroy_value(&items[j]);
                }
                free(items);
                duckdb_destroy_logical_type(&elem_type);
                set_err("duckdb_create_uint64 returned NULL");
                return -1;
            }
        }
    }
    duckdb_value list = duckdb_create_list_value(elem_type, items, (idx_t)count);
    duckdb_destroy_logical_type(&elem_type);
    if (count > 0) {
        for (size_t i = 0; i < count; i++) {
            duckdb_destroy_value(&items[i]);
        }
        free(items);
    }
    if (list == NULL) {
        set_err("duckdb_create_list_value failed for UBIGINT list");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    duckdb_state st = duckdb_append_value(*app, list);
    duckdb_destroy_value(&list);
    return check_app_state(app, st, "duckdb_append_value failed for UBIGINT list");
}

int32_t duckdb_shim_append_f64_list(uint64_t app_handle, const double *vals, size_t count) {
    clear_err();
    if (app_handle == 0 || (count > 0 && vals == NULL)) {
        set_err("invalid arguments to duckdb_shim_append_f64_list");
        return -1;
    }
    if (count > DUCKDB_SHIM_MAX_LIST_ELEMS) {
        set_err("f64 list element count exceeds maximum allowed buckets");
        return -1;
    }
    duckdb_logical_type elem_type = duckdb_create_logical_type(DUCKDB_TYPE_DOUBLE);
    if (elem_type == NULL) {
        set_err("out of memory allocating DOUBLE logical type");
        return -1;
    }
    duckdb_value dummy = NULL;
    duckdb_value *items = &dummy;
    if (count > 0) {
        items = (duckdb_value *)calloc(count, sizeof(duckdb_value));
        if (items == NULL) {
            duckdb_destroy_logical_type(&elem_type);
            set_err("out of memory allocating f64 list items");
            return -1;
        }
        for (size_t i = 0; i < count; i++) {
            items[i] = duckdb_create_double(vals[i]);
            if (items[i] == NULL) {
                for (size_t j = 0; j < i; j++) {
                    duckdb_destroy_value(&items[j]);
                }
                free(items);
                duckdb_destroy_logical_type(&elem_type);
                set_err("duckdb_create_double returned NULL");
                return -1;
            }
        }
    }
    duckdb_value list = duckdb_create_list_value(elem_type, items, (idx_t)count);
    duckdb_destroy_logical_type(&elem_type);
    if (count > 0) {
        for (size_t i = 0; i < count; i++) {
            duckdb_destroy_value(&items[i]);
        }
        free(items);
    }
    if (list == NULL) {
        set_err("duckdb_create_list_value failed for DOUBLE list");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    duckdb_state st = duckdb_append_value(*app, list);
    duckdb_destroy_value(&list);
    return check_app_state(app, st, "duckdb_append_value failed for DOUBLE list");
}

int32_t duckdb_shim_appender_flush(uint64_t app_handle) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    return check_app_state(app, duckdb_appender_flush(*app), "duckdb_appender_flush failed");
}

int32_t duckdb_shim_appender_close(uint64_t app_handle) {
    clear_err();
    if (app_handle == 0) {
        set_err("invalid appender handle");
        return -1;
    }
    duckdb_appender *app = (duckdb_appender *)(uintptr_t)app_handle;
    int32_t rc = 0;
    if (*app != NULL) {
        if (duckdb_appender_close(*app) == DuckDBError) {
            set_appender_err(*app, "duckdb_appender_close failed");
            rc = -1;
        }
        duckdb_appender_destroy(app);
    }
    free(app);
    return rc;
}

// ============================================================================
// Bind-only OTel scalar UDF stubs (required for verbatim DDL macro binding)
// ============================================================================

static void otel_udf_stub_error(duckdb_function_info info, duckdb_data_chunk input,
                                duckdb_vector output) {
    (void)input;
    (void)output;
    duckdb_scalar_function_set_error(info, "otel scalar UDF requires host registration");
}

static int32_t register_stub_udf(duckdb_connection conn, const char *name,
                                 const duckdb_type *arg_types, size_t arg_count,
                                 duckdb_type ret_type) {
    duckdb_scalar_function fn = duckdb_create_scalar_function();
    if (fn == NULL) {
        set_err("out of memory allocating duckdb_scalar_function");
        return -1;
    }
    duckdb_scalar_function_set_name(fn, name);
    for (size_t i = 0; i < arg_count; i++) {
        duckdb_logical_type lt = duckdb_create_logical_type(arg_types[i]);
        if (lt == NULL) {
            duckdb_destroy_scalar_function(&fn);
            set_err("out of memory allocating scalar UDF parameter logical type");
            return -1;
        }
        duckdb_scalar_function_add_parameter(fn, lt);
        duckdb_destroy_logical_type(&lt);
    }
    duckdb_logical_type rt = duckdb_create_logical_type(ret_type);
    if (rt == NULL) {
        duckdb_destroy_scalar_function(&fn);
        set_err("out of memory allocating scalar UDF return logical type");
        return -1;
    }
    duckdb_scalar_function_set_return_type(fn, rt);
    duckdb_destroy_logical_type(&rt);
    duckdb_scalar_function_set_function(fn, otel_udf_stub_error);
    duckdb_state st = duckdb_register_scalar_function(conn, fn);
    duckdb_destroy_scalar_function(&fn);
    if (st == DuckDBError) {
        char buf[256];
        snprintf(buf, sizeof(buf), "failed to register scalar UDF stub: %s", name);
        set_err(buf);
        return -1;
    }
    return 0;
}

int32_t duckdb_shim_register_otel_udf_stubs(uint64_t conn_handle) {
    clear_err();
    if (conn_handle == 0) {
        set_err("invalid connection handle");
        return -1;
    }
    duckdb_connection *conn = (duckdb_connection *)(uintptr_t)conn_handle;
    const duckdb_type blob2[2] = {DUCKDB_TYPE_BLOB, DUCKDB_TYPE_BLOB};
    const duckdb_type blob2_text[3] = {DUCKDB_TYPE_BLOB, DUCKDB_TYPE_BLOB, DUCKDB_TYPE_VARCHAR};
    if (register_stub_udf(*conn, "otel_wire_json", blob2, 2, DUCKDB_TYPE_VARCHAR) != 0) {
        return -1;
    }
    if (register_stub_udf(*conn, "otel_otlp_json", blob2, 2, DUCKDB_TYPE_VARCHAR) != 0) {
        return -1;
    }
    if (register_stub_udf(*conn, "otel_native_text", blob2, 2, DUCKDB_TYPE_VARCHAR) != 0) {
        return -1;
    }
    if (register_stub_udf(*conn, "otel_native_object_field", blob2_text, 3, DUCKDB_TYPE_BLOB) != 0) {
        return -1;
    }
    if (register_stub_udf(*conn, "otel_native_preview", blob2, 2, DUCKDB_TYPE_VARCHAR) != 0) {
        return -1;
    }
    if (register_stub_udf(*conn, "otel_native_column_preview", blob2, 2, DUCKDB_TYPE_VARCHAR) != 0) {
        return -1;
    }
    return 0;
}
