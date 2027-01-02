#define DUCKDB_STATIC_BUILD
#include "duckdb_blood_shim.h"

#include <math.h>
#include <pthread.h>
#include <stdbool.h>
#include <stdlib.h>
#include <string.h>

_Static_assert(sizeof(duckdb_result) == 48, "duckdb_result ABI size mismatch");
_Static_assert(sizeof(duckdb_string_t) == 16, "duckdb_string_t ABI size mismatch");
_Static_assert(sizeof(duckdb_hugeint) == 16, "duckdb_hugeint ABI size mismatch");
_Static_assert(sizeof(duckdb_list_entry) == 16, "duckdb_list_entry ABI size mismatch");

extern int32_t duckdb_register_static_extensions(void);

static pthread_once_t g_ext_once = PTHREAD_ONCE_INIT;
static int32_t g_ext_rc = 0;

static void init_static_extensions(void) {
    g_ext_rc = duckdb_register_static_extensions();
}

int32_t duckdb_shim_init_extensions(void) {
    pthread_once(&g_ext_once, init_static_extensions);
    return g_ext_rc;
}

duckdb_data_chunk duckdb_shim_fetch_chunk(duckdb_result *res) {
    if (res == NULL) {
        return NULL;
    }
    return duckdb_fetch_chunk(*res);
}

uint64_t duckdb_shim_cstr_len(const char *str) {
    if (str == NULL) {
        return 0;
    }
    return (uint64_t)strlen(str);
}

uint64_t duckdb_shim_copy_and_free_str(char *str, uint8_t *out, size_t cap) {
    if (str == NULL) {
        return 0;
    }
    size_t n = strlen(str);
    if (out != NULL && cap > 0 && n > 0) {
        size_t copy = n < cap ? n : cap;
        memcpy(out, str, copy);
    }
    duckdb_free(str);
    return (uint64_t)n;
}

static inline int64_t finite_double_to_i64(double v) {
    if (!isfinite(v) || v < -9223372036854775808.0 || v >= 9223372036854775808.0) {
        return 0;
    }
    return (int64_t)v;
}

static inline uint64_t finite_double_to_u64(double v) {
    if (!isfinite(v) || v < 0.0 || v >= 18446744073709551616.0) {
        return 0;
    }
    return (uint64_t)v;
}

int64_t duckdb_shim_vec_read_i64(duckdb_vector vec, uint32_t ty, idx_t row) {
    const void *data = vec != NULL ? duckdb_vector_get_data(vec) : NULL;
    if (data == NULL) {
        return 0;
    }
    switch ((duckdb_type)ty) {
        case DUCKDB_TYPE_BOOLEAN: return ((const bool *)data)[row] ? 1 : 0;
        case DUCKDB_TYPE_TINYINT: return (int64_t)((const int8_t *)data)[row];
        case DUCKDB_TYPE_SMALLINT: return (int64_t)((const int16_t *)data)[row];
        case DUCKDB_TYPE_INTEGER: return (int64_t)((const int32_t *)data)[row];
        case DUCKDB_TYPE_BIGINT: return ((const int64_t *)data)[row];
        case DUCKDB_TYPE_UTINYINT: return (int64_t)((const uint8_t *)data)[row];
        case DUCKDB_TYPE_USMALLINT: return (int64_t)((const uint16_t *)data)[row];
        case DUCKDB_TYPE_UINTEGER: return (int64_t)((const uint32_t *)data)[row];
        case DUCKDB_TYPE_UBIGINT: return (int64_t)((const uint64_t *)data)[row];
        case DUCKDB_TYPE_HUGEINT: return (int64_t)((const duckdb_hugeint *)data)[row].lower;
        case DUCKDB_TYPE_FLOAT: return finite_double_to_i64((double)((const float *)data)[row]);
        case DUCKDB_TYPE_DOUBLE: return finite_double_to_i64(((const double *)data)[row]);
        case DUCKDB_TYPE_DATE: return (int64_t)((const int32_t *)data)[row];
        case DUCKDB_TYPE_TIME:
        case DUCKDB_TYPE_TIMESTAMP:
        case DUCKDB_TYPE_TIMESTAMP_TZ:
        case DUCKDB_TYPE_TIMESTAMP_S:
        case DUCKDB_TYPE_TIMESTAMP_MS:
        case DUCKDB_TYPE_TIMESTAMP_NS:
        case DUCKDB_TYPE_TIMESTAMP_TZ_NS:
            return ((const int64_t *)data)[row];
        default: return 0;
    }
}

uint64_t duckdb_shim_vec_read_u64(duckdb_vector vec, uint32_t ty, idx_t row) {
    const void *data = vec != NULL ? duckdb_vector_get_data(vec) : NULL;
    if (data == NULL) {
        return 0;
    }
    switch ((duckdb_type)ty) {
        case DUCKDB_TYPE_BOOLEAN: return ((const bool *)data)[row] ? 1 : 0;
        case DUCKDB_TYPE_TINYINT: return (uint64_t)((const int8_t *)data)[row];
        case DUCKDB_TYPE_SMALLINT: return (uint64_t)((const int16_t *)data)[row];
        case DUCKDB_TYPE_INTEGER: return (uint64_t)((const int32_t *)data)[row];
        case DUCKDB_TYPE_BIGINT: return (uint64_t)((const int64_t *)data)[row];
        case DUCKDB_TYPE_UTINYINT: return (uint64_t)((const uint8_t *)data)[row];
        case DUCKDB_TYPE_USMALLINT: return (uint64_t)((const uint16_t *)data)[row];
        case DUCKDB_TYPE_UINTEGER: return (uint64_t)((const uint32_t *)data)[row];
        case DUCKDB_TYPE_UBIGINT: return ((const uint64_t *)data)[row];
        case DUCKDB_TYPE_UHUGEINT: return ((const duckdb_uhugeint *)data)[row].lower;
        case DUCKDB_TYPE_HUGEINT: return ((const duckdb_hugeint *)data)[row].lower;
        case DUCKDB_TYPE_FLOAT: return finite_double_to_u64((double)((const float *)data)[row]);
        case DUCKDB_TYPE_DOUBLE: return finite_double_to_u64(((const double *)data)[row]);
        default: return 0;
    }
}

double duckdb_shim_vec_read_f64(duckdb_vector vec, uint32_t ty, uint8_t dec_scale,
                                uint32_t dec_internal, idx_t row) {
    const void *data = vec != NULL ? duckdb_vector_get_data(vec) : NULL;
    if (data == NULL) {
        return 0.0;
    }
    switch ((duckdb_type)ty) {
        case DUCKDB_TYPE_FLOAT: return (double)((const float *)data)[row];
        case DUCKDB_TYPE_DOUBLE: return ((const double *)data)[row];
        case DUCKDB_TYPE_TINYINT: return (double)((const int8_t *)data)[row];
        case DUCKDB_TYPE_SMALLINT: return (double)((const int16_t *)data)[row];
        case DUCKDB_TYPE_INTEGER: return (double)((const int32_t *)data)[row];
        case DUCKDB_TYPE_BIGINT: return (double)((const int64_t *)data)[row];
        case DUCKDB_TYPE_UTINYINT: return (double)((const uint8_t *)data)[row];
        case DUCKDB_TYPE_USMALLINT: return (double)((const uint16_t *)data)[row];
        case DUCKDB_TYPE_UINTEGER: return (double)((const uint32_t *)data)[row];
        case DUCKDB_TYPE_UBIGINT: return (double)((const uint64_t *)data)[row];
        case DUCKDB_TYPE_HUGEINT: return duckdb_hugeint_to_double(((const duckdb_hugeint *)data)[row]);
        case DUCKDB_TYPE_UHUGEINT: return duckdb_uhugeint_to_double(((const duckdb_uhugeint *)data)[row]);
        case DUCKDB_TYPE_DECIMAL: {
            duckdb_decimal d;
            d.width = 0;
            d.scale = dec_scale;
            duckdb_shim_vec_read_hugeint(vec, ty, dec_internal, row, &d.value);
            return duckdb_decimal_to_double(d);
        }
        default: return 0.0;
    }
}

void duckdb_shim_vec_read_hugeint(duckdb_vector vec, uint32_t ty, uint32_t dec_internal,
                                  idx_t row, duckdb_hugeint *out) {
    if (out == NULL) {
        return;
    }
    out->lower = 0;
    out->upper = 0;
    const void *data = vec != NULL ? duckdb_vector_get_data(vec) : NULL;
    if (data == NULL) {
        return;
    }
    if ((duckdb_type)ty == DUCKDB_TYPE_DECIMAL) {
        int64_t x = 0;
        switch ((duckdb_type)dec_internal) {
            case DUCKDB_TYPE_SMALLINT: x = ((const int16_t *)data)[row]; break;
            case DUCKDB_TYPE_INTEGER: x = ((const int32_t *)data)[row]; break;
            case DUCKDB_TYPE_BIGINT: x = ((const int64_t *)data)[row]; break;
            default: *out = ((const duckdb_hugeint *)data)[row]; return;
        }
        out->lower = (uint64_t)x;
        out->upper = x < 0 ? -1 : 0;
        return;
    }
    if ((duckdb_type)ty == DUCKDB_TYPE_UHUGEINT) {
        duckdb_uhugeint u = ((const duckdb_uhugeint *)data)[row];
        out->lower = u.lower;
        out->upper = (int64_t)u.upper;
        return;
    }
    *out = ((const duckdb_hugeint *)data)[row];
}

void duckdb_shim_vec_read_list_entry(duckdb_vector vec, idx_t row, duckdb_list_entry *out) {
    if (out == NULL) {
        return;
    }
    out->offset = 0;
    out->length = 0;
    const void *data = vec != NULL ? duckdb_vector_get_data(vec) : NULL;
    if (data == NULL) {
        return;
    }
    *out = ((const duckdb_list_entry *)data)[row];
}

uint64_t duckdb_shim_vec_copy_string(duckdb_vector vec, idx_t row, uint8_t *out, size_t cap) {
    void *data = vec != NULL ? duckdb_vector_get_data(vec) : NULL;
    if (data == NULL) {
        return 0;
    }
    duckdb_string_t *strs = (duckdb_string_t *)data;
    uint32_t slen = duckdb_string_t_length(strs[row]);
    const char *sptr = duckdb_string_t_data(&strs[row]);
    if (out != NULL && cap > 0 && sptr != NULL && slen > 0) {
        size_t copy = (size_t)slen < cap ? (size_t)slen : cap;
        memcpy(out, sptr, copy);
    }
    return (uint64_t)slen;
}

// ============================================================================
// Zero-copy duckdb_string_t byte views for vectorized Blood @c_fn UDFs
// ============================================================================

static inline const uint8_t *shim_string_view(const void *vec_data, uint64_t row, size_t *out_len) {
    if (vec_data == NULL) {
        *out_len = 0;
        return NULL;
    }
    const duckdb_string_t *strs = (const duckdb_string_t *)vec_data;
    uint32_t slen = duckdb_string_t_length(strs[row]);
    if (slen == 0) {
        *out_len = 0;
        return NULL;
    }
    const char *sptr = duckdb_string_t_data((duckdb_string_t *)&strs[row]);
    if (sptr == NULL) {
        *out_len = 0;
        return NULL;
    }
    *out_len = (size_t)slen;
    return (const uint8_t *)sptr;
}

uint64_t duckdb_shim_string_len(const void *vec_data, uint64_t row) {
    size_t len = 0;
    (void)shim_string_view(vec_data, row, &len);
    return (uint64_t)len;
}

bool duckdb_shim_string_eq_bytes(const void *vec_data, uint64_t row,
                                 const uint8_t *other, size_t other_len) {
    size_t len = 0;
    const uint8_t *ptr = shim_string_view(vec_data, row, &len);
    if (len != other_len) {
        return false;
    }
    if (len == 0) {
        return true;
    }
    return other != NULL && memcmp(ptr, other, len) == 0;
}

uint64_t duckdb_shim_string_copy(const void *vec_data, uint64_t row,
                                 uint8_t *out, size_t cap) {
    size_t len = 0;
    const uint8_t *ptr = shim_string_view(vec_data, row, &len);
    if (out != NULL && cap > 0 && ptr != NULL && len > 0) {
        size_t copy = len < cap ? len : cap;
        memcpy(out, ptr, copy);
    }
    return (uint64_t)len;
}

int32_t duckdb_shim_udf_row_str2(
    duckdb_function_info info, duckdb_vector output,
    const void *v0_data, const void *v1_data, uint64_t row,
    duckdb_shim_row_str2_cb cb) {
    size_t n0 = 0;
    size_t n1 = 0;
    const uint8_t *s0 = shim_string_view(v0_data, row, &n0);
    const uint8_t *s1 = shim_string_view(v1_data, row, &n1);
    return cb(info, output, row, s0, n0, s1, n1);
}

int32_t duckdb_shim_udf_row_str3(
    duckdb_function_info info, duckdb_vector output,
    const void *v0_data, const void *v1_data, const void *v2_data,
    uint64_t row, duckdb_shim_row_str3_cb cb) {
    size_t n0 = 0;
    size_t n1 = 0;
    size_t n2 = 0;
    const uint8_t *s0 = shim_string_view(v0_data, row, &n0);
    const uint8_t *s1 = shim_string_view(v1_data, row, &n1);
    const uint8_t *s2 = shim_string_view(v2_data, row, &n2);
    return cb(info, output, row, s0, n0, s1, n1, s2, n2);
}

int32_t duckdb_shim_udf_sort_info_row(
    duckdb_function_info info, duckdb_vector output,
    duckdb_vector label_vec, duckdb_vector sig_vec,
    duckdb_vector kind_vec, duckdb_vector num_vec,
    const void *meta_data, const void *val_data, uint64_t row,
    duckdb_shim_sort_info_row_cb cb) {
    size_t mn = 0;
    size_t vn = 0;
    const uint8_t *mp = shim_string_view(meta_data, row, &mn);
    const uint8_t *vp = shim_string_view(val_data, row, &vn);
    return cb(info, output, label_vec, sig_vec, kind_vec, num_vec, row, mp, mn, vp, vn);
}

void duckdb_shim_udf_token_match_text(
    const uint8_t *word_bytes, size_t word_bytes_len,
    const uint64_t *word_ends, size_t word_ends_len,
    uint64_t all_word_mask, uint8_t wide,
    duckdb_shim_token_match_io *io,
    uint8_t *wide_hits, size_t wide_hits_len,
    const void *fields_data, uint64_t row,
    duckdb_shim_token_text_cb cb) {
    size_t fn = 0;
    const uint8_t *fp = shim_string_view(fields_data, row, &fn);
    if (fn == 0) {
        return;
    }
    cb(word_bytes_len == 0 ? NULL : word_bytes, word_bytes_len,
       word_ends_len == 0 ? NULL : word_ends, word_ends_len,
       all_word_mask, wide, io,
       wide_hits_len == 0 ? NULL : wide_hits, wide_hits_len,
       fp, fn);
}

int32_t duckdb_shim_udf_token_match_variant(
    duckdb_function_info info,
    const uint8_t *word_bytes, size_t word_bytes_len,
    const uint64_t *word_ends, size_t word_ends_len,
    uint64_t all_word_mask, uint8_t wide,
    duckdb_shim_token_match_io *io,
    uint8_t *wide_hits, size_t wide_hits_len,
    const void *meta_data, const void *val_data, uint64_t row,
    duckdb_shim_token_variant_cb cb) {
    size_t mn = 0;
    size_t vn = 0;
    const uint8_t *mp = shim_string_view(meta_data, row, &mn);
    const uint8_t *vp = shim_string_view(val_data, row, &vn);
    if (mn == 0 && vn == 0) {
        return 0;
    }
    return cb(info,
              word_bytes_len == 0 ? NULL : word_bytes, word_bytes_len,
              word_ends_len == 0 ? NULL : word_ends, word_ends_len,
              all_word_mask, wide, io,
              wide_hits_len == 0 ? NULL : wide_hits, wide_hits_len,
              mp, mn, vp, vn);
}

// ============================================================================
// Streaming C aggregate: sum_bucket_vectors
// ============================================================================

#define DUCKDB_SHIM_MAX_BUCKETS ((idx_t)16384)

typedef struct {
    __int128 *sums;
    uint32_t len;
    uint32_t cap;
    bool has_value;
    bool failed;
} BucketSumState;

static inline __int128 hugeint_to_i128(duckdb_hugeint h) {
    return (__int128)(((unsigned __int128)(uint64_t)h.upper << 64) | (unsigned __int128)h.lower);
}

static inline duckdb_hugeint i128_to_hugeint(__int128 v) {
    duckdb_hugeint h;
    unsigned __int128 uv = (unsigned __int128)v;
    h.lower = (uint64_t)uv;
    h.upper = (int64_t)(uv >> 64);
    return h;
}

static bool state_ensure_len(BucketSumState *st, uint32_t needed) {
    if (needed <= st->len) {
        return true;
    }
    if (needed > st->cap) {
        uint32_t new_cap = st->cap == 0 ? 16 : st->cap;
        while (new_cap < needed) {
            if (new_cap >= (uint32_t)DUCKDB_SHIM_MAX_BUCKETS) {
                new_cap = (uint32_t)DUCKDB_SHIM_MAX_BUCKETS;
                break;
            }
            new_cap = new_cap * 2;
        }
        if (new_cap < needed) {
            return false;
        }
        __int128 *next = (__int128 *)realloc(st->sums, (size_t)new_cap * sizeof(__int128));
        if (next == NULL) {
            return false;
        }
        st->sums = next;
        st->cap = new_cap;
    }
    memset(st->sums + st->len, 0, (size_t)(needed - st->len) * sizeof(__int128));
    st->len = needed;
    return true;
}

static idx_t sbv_state_size(duckdb_function_info info) {
    (void)info;
    return (idx_t)sizeof(BucketSumState);
}

static void sbv_state_init(duckdb_function_info info, duckdb_aggregate_state state) {
    (void)info;
    BucketSumState *st = (BucketSumState *)state;
    memset(st, 0, sizeof(BucketSumState));
}

static void sbv_state_destroy(duckdb_aggregate_state *states, idx_t count) {
    for (idx_t i = 0; i < count; i++) {
        BucketSumState *st = (BucketSumState *)states[i];
        if (st != NULL) {
            free(st->sums);
            st->sums = NULL;
            st->len = 0;
            st->cap = 0;
        }
    }
}

static void sbv_update_impl(duckdb_function_info info, duckdb_data_chunk input,
                            duckdb_aggregate_state *states, duckdb_type elem_type) {
    idx_t row_count = duckdb_data_chunk_get_size(input);
    if (row_count == 0) {
        return;
    }
    duckdb_vector list_vec = duckdb_data_chunk_get_vector(input, 0);
    if (list_vec == NULL) {
        return;
    }
    uint64_t *list_validity = duckdb_vector_get_validity(list_vec);
    const duckdb_list_entry *entries = (const duckdb_list_entry *)duckdb_vector_get_data(list_vec);
    duckdb_vector child_vec = duckdb_list_vector_get_child(list_vec);
    idx_t child_size = duckdb_list_vector_get_size(list_vec);
    uint64_t *child_validity = child_vec != NULL ? duckdb_vector_get_validity(child_vec) : NULL;
    const void *child_data = child_vec != NULL ? duckdb_vector_get_data(child_vec) : NULL;

    for (idx_t r = 0; r < row_count; r++) {
        BucketSumState *st = (BucketSumState *)states[r];
        if (st == NULL || st->failed) {
            continue;
        }
        if (list_validity != NULL && !duckdb_validity_row_is_valid(list_validity, r)) {
            continue;
        }
        if (entries == NULL) {
            continue;
        }
        duckdb_list_entry entry = entries[r];
        if (entry.length > DUCKDB_SHIM_MAX_BUCKETS) {
            st->failed = true;
            duckdb_aggregate_function_set_error(
                info, "sum_bucket_vectors: bucket count exceeds maximum 16384");
            return;
        }
        st->has_value = true;
        if (entry.length == 0) {
            continue;
        }
        if (entry.offset > child_size || entry.length > child_size - entry.offset ||
            child_data == NULL) {
            st->failed = true;
            duckdb_aggregate_function_set_error(
                info, "sum_bucket_vectors: list slice out of bounds");
            return;
        }
        if (!state_ensure_len(st, (uint32_t)entry.length)) {
            st->failed = true;
            duckdb_aggregate_function_set_error(
                info, "sum_bucket_vectors: out of memory allocating bucket accumulator");
            return;
        }
        for (idx_t j = 0; j < entry.length; j++) {
            idx_t cidx = entry.offset + j;
            if (child_validity != NULL && !duckdb_validity_row_is_valid(child_validity, cidx)) {
                continue;
            }
            __int128 delta = 0;
            switch (elem_type) {
                case DUCKDB_TYPE_HUGEINT:
                    delta = hugeint_to_i128(((const duckdb_hugeint *)child_data)[cidx]);
                    break;
                case DUCKDB_TYPE_UBIGINT:
                    delta = (__int128)((const uint64_t *)child_data)[cidx];
                    break;
                case DUCKDB_TYPE_BIGINT:
                    delta = (__int128)((const int64_t *)child_data)[cidx];
                    break;
                case DUCKDB_TYPE_INTEGER:
                    delta = (__int128)((const int32_t *)child_data)[cidx];
                    break;
                default:
                    st->failed = true;
                    duckdb_aggregate_function_set_error(
                        info, "sum_bucket_vectors: unsupported element type");
                    return;
            }
            __int128 next_val = 0;
            if (__builtin_add_overflow(st->sums[j], delta, &next_val)) {
                st->failed = true;
                duckdb_aggregate_function_set_error(
                    info, "sum_bucket_vectors: HUGEINT overflow");
                return;
            }
            st->sums[j] = next_val;
        }
    }
}

static void sbv_update_hugeint(duckdb_function_info info, duckdb_data_chunk input,
                               duckdb_aggregate_state *states) {
    sbv_update_impl(info, input, states, DUCKDB_TYPE_HUGEINT);
}

static void sbv_update_ubigint(duckdb_function_info info, duckdb_data_chunk input,
                               duckdb_aggregate_state *states) {
    sbv_update_impl(info, input, states, DUCKDB_TYPE_UBIGINT);
}

static void sbv_update_bigint(duckdb_function_info info, duckdb_data_chunk input,
                              duckdb_aggregate_state *states) {
    sbv_update_impl(info, input, states, DUCKDB_TYPE_BIGINT);
}

static void sbv_update_integer(duckdb_function_info info, duckdb_data_chunk input,
                               duckdb_aggregate_state *states) {
    sbv_update_impl(info, input, states, DUCKDB_TYPE_INTEGER);
}

static void sbv_combine(duckdb_function_info info, duckdb_aggregate_state *source,
                        duckdb_aggregate_state *target, idx_t count) {
    for (idx_t i = 0; i < count; i++) {
        const BucketSumState *src = (const BucketSumState *)source[i];
        BucketSumState *dst = (BucketSumState *)target[i];
        if (src == NULL || dst == NULL) {
            continue;
        }
        if (src->failed) {
            dst->failed = true;
            continue;
        }
        if (dst->failed || !src->has_value) {
            continue;
        }
        if (src->len > (uint32_t)DUCKDB_SHIM_MAX_BUCKETS) {
            dst->failed = true;
            duckdb_aggregate_function_set_error(
                info, "sum_bucket_vectors: bucket count exceeds maximum 16384");
            return;
        }
        dst->has_value = true;
        if (src->len == 0) {
            continue;
        }
        if (!state_ensure_len(dst, src->len)) {
            dst->failed = true;
            duckdb_aggregate_function_set_error(
                info, "sum_bucket_vectors: out of memory combining bucket states");
            return;
        }
        for (uint32_t j = 0; j < src->len; j++) {
            __int128 next_val = 0;
            if (__builtin_add_overflow(dst->sums[j], src->sums[j], &next_val)) {
                dst->failed = true;
                duckdb_aggregate_function_set_error(
                    info, "sum_bucket_vectors: HUGEINT overflow");
                return;
            }
            dst->sums[j] = next_val;
        }
    }
}

static void sbv_finalize(duckdb_function_info info, duckdb_aggregate_state *source,
                         duckdb_vector result, idx_t count, idx_t offset) {
    if (count == 0) {
        return;
    }
    idx_t base_child = duckdb_list_vector_get_size(result);
    idx_t total_add = 0;
    bool any_null = false;
    for (idx_t i = 0; i < count; i++) {
        const BucketSumState *st = (const BucketSumState *)source[i];
        if (st == NULL || !st->has_value || st->failed) {
            any_null = true;
        } else {
            total_add += (idx_t)st->len;
        }
    }
    if (total_add > 0) {
        if (duckdb_list_vector_reserve(result, base_child + total_add) == DuckDBError ||
            duckdb_list_vector_set_size(result, base_child + total_add) == DuckDBError) {
            duckdb_aggregate_function_set_error(
                info, "sum_bucket_vectors: out of memory reserving output list");
            return;
        }
    }
    if (any_null) {
        duckdb_vector_ensure_validity_writable(result);
    }
    uint64_t *res_validity = duckdb_vector_get_validity(result);
    duckdb_list_entry *out_entries = (duckdb_list_entry *)duckdb_vector_get_data(result);
    duckdb_vector child_vec = duckdb_list_vector_get_child(result);
    uint64_t *child_validity =
        (total_add > 0 && child_vec != NULL) ? duckdb_vector_get_validity(child_vec) : NULL;
    duckdb_hugeint *child_out =
        (total_add > 0 && child_vec != NULL) ? (duckdb_hugeint *)duckdb_vector_get_data(child_vec)
                                             : NULL;

    idx_t cursor = base_child;
    for (idx_t i = 0; i < count; i++) {
        const BucketSumState *st = (const BucketSumState *)source[i];
        idx_t row = offset + i;
        if (st == NULL || !st->has_value || st->failed) {
            if (res_validity != NULL) {
                duckdb_validity_set_row_invalid(res_validity, row);
            }
            if (out_entries != NULL) {
                out_entries[row].offset = cursor;
                out_entries[row].length = 0;
            }
            continue;
        }
        if (res_validity != NULL) {
            duckdb_validity_set_row_valid(res_validity, row);
        }
        if (out_entries != NULL) {
            out_entries[row].offset = cursor;
            out_entries[row].length = (idx_t)st->len;
        }
        if (st->len > 0 && child_out != NULL) {
            for (uint32_t j = 0; j < st->len; j++) {
                if (child_validity != NULL) {
                    duckdb_validity_set_row_valid(child_validity, cursor + j);
                }
                child_out[cursor + j] = i128_to_hugeint(st->sums[j]);
            }
            cursor += (idx_t)st->len;
        }
    }
}

static duckdb_state add_sbv_overload(duckdb_aggregate_function_set set, duckdb_type input_elem,
                                     duckdb_logical_type ret_type,
                                     duckdb_aggregate_update_t update_fn) {
    duckdb_logical_type elem = duckdb_create_logical_type(input_elem);
    if (elem == NULL) {
        return DuckDBError;
    }
    duckdb_logical_type param_type = duckdb_create_list_type(elem);
    duckdb_destroy_logical_type(&elem);
    if (param_type == NULL) {
        return DuckDBError;
    }
    duckdb_aggregate_function fn = duckdb_create_aggregate_function();
    if (fn == NULL) {
        duckdb_destroy_logical_type(&param_type);
        return DuckDBError;
    }
    duckdb_aggregate_function_set_name(fn, "sum_bucket_vectors");
    duckdb_aggregate_function_add_parameter(fn, param_type);
    duckdb_aggregate_function_set_return_type(fn, ret_type);
    duckdb_aggregate_function_set_special_handling(fn);
    duckdb_aggregate_function_set_functions(fn, sbv_state_size, sbv_state_init, update_fn,
                                            sbv_combine, sbv_finalize);
    duckdb_aggregate_function_set_destructor(fn, sbv_state_destroy);
    duckdb_state st = duckdb_add_aggregate_function_to_set(set, fn);
    duckdb_destroy_aggregate_function(&fn);
    duckdb_destroy_logical_type(&param_type);
    return st;
}

int32_t duckdb_shim_register_sum_bucket_vectors(duckdb_connection conn) {
    if (conn == NULL) {
        return -1;
    }
    duckdb_logical_type huge_elem = duckdb_create_logical_type(DUCKDB_TYPE_HUGEINT);
    if (huge_elem == NULL) {
        return -1;
    }
    duckdb_logical_type ret_type = duckdb_create_list_type(huge_elem);
    duckdb_destroy_logical_type(&huge_elem);
    if (ret_type == NULL) {
        return -1;
    }
    duckdb_aggregate_function_set set = duckdb_create_aggregate_function_set("sum_bucket_vectors");
    if (set == NULL) {
        duckdb_destroy_logical_type(&ret_type);
        return -1;
    }
    duckdb_state st = DuckDBSuccess;
    if (st == DuckDBSuccess) {
        st = add_sbv_overload(set, DUCKDB_TYPE_HUGEINT, ret_type, sbv_update_hugeint);
    }
    if (st == DuckDBSuccess) {
        st = add_sbv_overload(set, DUCKDB_TYPE_UBIGINT, ret_type, sbv_update_ubigint);
    }
    if (st == DuckDBSuccess) {
        st = add_sbv_overload(set, DUCKDB_TYPE_BIGINT, ret_type, sbv_update_bigint);
    }
    if (st == DuckDBSuccess) {
        st = add_sbv_overload(set, DUCKDB_TYPE_INTEGER, ret_type, sbv_update_integer);
    }
    if (st == DuckDBSuccess) {
        st = duckdb_register_aggregate_function_set(conn, set);
    }
    duckdb_destroy_aggregate_function_set(&set);
    duckdb_destroy_logical_type(&ret_type);
    return st == DuckDBSuccess ? 0 : -1;
}
