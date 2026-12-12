package nested

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
)

// QueryExecutor is implemented by *sql.DB and *sql.Tx for transactional deletion and token refresh.
type QueryExecutor interface {
	searchindex.Executor
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Mutate performs owned-row deletion and catalogue cleanup atomically. Children
// and their catalogue identities disappear in the same commit.
func Mutate(ctx context.Context, db *sql.DB, query string, args ...any) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	if strings.Contains(query, "metric_records") {
		if _, err = tx.ExecContext(ctx, `delete from exemplars where metric_datapoint_id in (
			select p.id from metric_points p where not exists (
				select 1 from metric_records r where r.record_id = p.record_id
			))`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `delete from metric_points where not exists (
			select 1 from metric_records r where r.record_id = metric_points.record_id)`); err != nil {
			return err
		}
	}
	if err = CollectMissing(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearMetrics deletes every metric record, point, exemplar, and catalogue entry atomically.
func ClearMetrics(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range []string{
		`delete from exemplars`,
		`delete from metric_points`,
		`delete from metric_records`,
		`delete from search_owners where signal='metric'`,
	} {
		if _, err = tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	if err = searchindex.DeleteSignalTokenPostings(ctx, tx, searchindex.SignalCodeMetric); err != nil {
		return err
	}
	if err = searchindex.CollectAttributeAndContextGarbage(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteMetric removes one metric, its points, exemplars, and catalogue entries atomically.
func DeleteMetric(ctx context.Context, db *sql.DB, metricID string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range []string{
		`delete from exemplars where metric_id = ?::uuid`,
		`delete from metric_points where metric_id = ?::uuid`,
		`delete from metric_records where id = ?::uuid`,
		`delete from search_owners where signal = 'metric' and try_cast(root_key as uuid) = ?::uuid`,
	} {
		if _, err = tx.ExecContext(ctx, stmt, metricID); err != nil {
			return err
		}
	}
	if err = searchindex.DeleteRootTokenPostings(ctx, tx, searchindex.SignalCodeMetric, []string{metricID}); err != nil {
		return err
	}
	if err = searchindex.CollectAttributeAndContextGarbage(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func scanStringList(ctx context.Context, exec QueryExecutor, query string) ([]string, error) {
	rows, err := exec.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s sql.NullString
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		if s.Valid && s.String != "" {
			out = append(out, s.String)
		}
	}
	return out, rows.Err()
}

func CollectMissing(ctx context.Context, exec QueryExecutor) error {
	const missingMetricCond = `signal='metric' and (
 (owner='metric' and record_key not in(select record_id::varchar from metric_records)) or
 (owner='datapoint' and record_key not in(select id::varchar from metric_points)) or
 (owner='exemplar' and record_key not in(select id::varchar from exemplars)))`

	const missingSpanCond = `signal='span' and (
 (owner='span' and root_key not in(select replace(trace_id::varchar,'-','')||':'||span_id_wire(span_id) from spans)) or
 (owner='event' and record_key not in(select id::varchar from events)) or
 (owner='link' and record_key not in(select id::varchar from links)))`

	deadMetrics, err := scanStringList(ctx, exec, `select distinct try_cast(root_key as uuid)::varchar from search_owners where `+missingMetricCond+` and try_cast(root_key as uuid) not in (select distinct id from metric_records)`)
	if err != nil {
		return err
	}
	survivingMetrics, err := scanStringList(ctx, exec, `select distinct try_cast(root_key as uuid)::varchar from search_owners where `+missingMetricCond+` and try_cast(root_key as uuid) in (select distinct id from metric_records)`)
	if err != nil {
		return err
	}

	deadSpans, err := scanStringList(ctx, exec, `select distinct try_cast(split_part(root_key,':',1) as uuid)::varchar from search_owners where `+missingSpanCond+` and try_cast(split_part(root_key,':',1) as uuid) not in (select distinct trace_id from spans)`)
	if err != nil {
		return err
	}
	survivingSpans, err := scanStringList(ctx, exec, `select distinct try_cast(split_part(root_key,':',1) as uuid)::varchar from search_owners where `+missingSpanCond+` and try_cast(split_part(root_key,':',1) as uuid) in (select distinct trace_id from spans)`)
	if err != nil {
		return err
	}

	for _, q := range []string{
		`delete from search_owners where ` + missingMetricCond,
		`delete from search_owners where ` + missingSpanCond,
	} {
		if _, err := exec.ExecContext(ctx, q); err != nil {
			return err
		}
	}

	if len(deadMetrics) > 0 {
		if err := searchindex.DeleteRootTokenPostings(ctx, exec, searchindex.SignalCodeMetric, deadMetrics); err != nil {
			return err
		}
	}
	if len(survivingMetrics) > 0 {
		if err := refreshMetricRootTokens(ctx, exec, survivingMetrics); err != nil {
			return err
		}
	}
	if len(deadSpans) > 0 {
		if err := searchindex.DeleteRootTokenPostings(ctx, exec, searchindex.SignalCodeSpan, deadSpans); err != nil {
			return err
		}
	}
	if len(survivingSpans) > 0 {
		if err := refreshSpanRootTokens(ctx, exec, survivingSpans); err != nil {
			return err
		}
	}
	return searchindex.CollectAttributeAndContextGarbage(ctx, exec)
}

func refreshMetricRootTokens(ctx context.Context, exec QueryExecutor, metricIDs []string) error {
	w := searchindex.NewRootTokenWriter()
	addVariants := func(q string, args ...any) error {
		rows, err := exec.QueryContext(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var rootID string
			var meta, val []byte
			if err := rows.Scan(&rootID, &meta, &val); err != nil {
				return err
			}
			if err := w.AddVariant(searchindex.SignalCodeMetric, rootID, meta, val, false); err != nil {
				return err
			}
		}
		return rows.Err()
	}

	rows, err := exec.QueryContext(ctx, `select id::varchar, name, description, unit,
		(case when metadata is null or (variant_type(metadata) = 'OBJECT' and len(variant_keys(metadata)) = 0)
			then null else (variant_to_parquet_variant(variant_normalize(metadata))::struct(metadata blob, value blob)).metadata end),
		(case when metadata is null or (variant_type(metadata) = 'OBJECT' and len(variant_keys(metadata)) = 0)
			then null else (variant_to_parquet_variant(variant_normalize(metadata))::struct(metadata blob, value blob)).value end)
		from metric_records
		where id in (select id from uuid_list(?))`, metricIDs)
	if err != nil {
		return err
	}
	for rows.Next() {
		var rootID, name, desc, unit string
		var meta, val []byte
		if scanErr := rows.Scan(&rootID, &name, &desc, &unit, &meta, &val); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		w.AddText(searchindex.SignalCodeMetric, rootID, name)
		w.AddText(searchindex.SignalCodeMetric, rootID, desc)
		w.AddText(searchindex.SignalCodeMetric, rootID, unit)
		if err := w.AddVariant(searchindex.SignalCodeMetric, rootID, meta, val, false); err != nil {
			_ = rows.Close()
			return err
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	if err := addVariants(`with target_series as (
		select distinct on (metric_id, series_id) metric_id, attributes
		from metric_points
		where metric_id in (select id from uuid_list(?))
		  and attributes is not null
		  and not (variant_type(attributes) = 'OBJECT' and len(variant_keys(attributes)) = 0)
	),
	parts as (
		select metric_id::varchar as root_id,
			variant_to_parquet_variant(variant_normalize(attributes))::struct(metadata blob, value blob) as p
		from target_series
	)
	select root_id, p.metadata, p.value from parts`, metricIDs); err != nil {
		return err
	}

	if err := addVariants(`with parts as (
		select metric_id::varchar as root_id,
			variant_to_parquet_variant(variant_normalize(attributes))::struct(metadata blob, value blob) as p
		from exemplars
		where metric_id in (select id from uuid_list(?))
		  and attributes is not null
		  and not (variant_type(attributes) = 'OBJECT' and len(variant_keys(attributes)) = 0)
	)
	select root_id, p.metadata, p.value from parts`, metricIDs); err != nil {
		return err
	}

	return w.ReplaceRoots(ctx, exec, searchindex.SignalCodeMetric, metricIDs)
}

func spanKindLabel(kind int32) string {
	switch kind {
	case 0:
		return "Unspecified"
	case 1:
		return "Internal"
	case 2:
		return "Server"
	case 3:
		return "Client"
	case 4:
		return "Producer"
	case 5:
		return "Consumer"
	default:
		return fmt.Sprintf("Unknown (%d)", kind)
	}
}

func statusCodeLabel(code int32) string {
	switch code {
	case 0:
		return "Unset"
	case 1:
		return "Ok"
	case 2:
		return "Error"
	default:
		return fmt.Sprintf("Unknown (%d)", code)
	}
}

func refreshSpanRootTokens(ctx context.Context, exec QueryExecutor, traceIDs []string) error {
	w := searchindex.NewRootTokenWriter()
	rows, err := exec.QueryContext(ctx, `select s.trace_id::varchar,
		trace_id_wire(s.trace_id), span_id_wire(s.span_id),
		case when s.parent_span_id is not null then span_id_wire(s.parent_span_id) end,
		s.name, s.status_message, s.trace_state, s.kind, s.status_code,
		(case when s.attributes is null or (variant_type(s.attributes) = 'OBJECT' and len(variant_keys(s.attributes)) = 0)
			then null else (variant_to_parquet_variant(variant_normalize(s.attributes))::struct(metadata blob, value blob)).metadata end),
		(case when s.attributes is null or (variant_type(s.attributes) = 'OBJECT' and len(variant_keys(s.attributes)) = 0)
			then null else (variant_to_parquet_variant(variant_normalize(s.attributes))::struct(metadata blob, value blob)).value end)
		from spans s
		where s.trace_id in (select id from uuid_list(?))`, traceIDs)
	if err != nil {
		return err
	}
	for rows.Next() {
		var rootID, traceWire, spanWire string
		var parentWire, name, statusMsg, traceState sql.NullString
		var kind, statusCode sql.NullInt32
		var meta, val []byte
		if scanErr := rows.Scan(&rootID, &traceWire, &spanWire, &parentWire, &name, &statusMsg, &traceState, &kind, &statusCode, &meta, &val); scanErr != nil {
			_ = rows.Close()
			return scanErr
		}
		w.AddText(searchindex.SignalCodeSpan, rootID, traceWire)
		w.AddText(searchindex.SignalCodeSpan, rootID, spanWire)
		if parentWire.Valid {
			w.AddText(searchindex.SignalCodeSpan, rootID, parentWire.String)
		}
		if name.Valid {
			w.AddText(searchindex.SignalCodeSpan, rootID, name.String)
		}
		if statusMsg.Valid {
			w.AddText(searchindex.SignalCodeSpan, rootID, statusMsg.String)
		}
		if traceState.Valid {
			w.AddText(searchindex.SignalCodeSpan, rootID, traceState.String)
		}
		if kind.Valid {
			w.AddText(searchindex.SignalCodeSpan, rootID, spanKindLabel(kind.Int32))
		}
		if statusCode.Valid {
			w.AddText(searchindex.SignalCodeSpan, rootID, statusCodeLabel(statusCode.Int32))
		}
		if err := w.AddVariant(searchindex.SignalCodeSpan, rootID, meta, val, false); err != nil {
			_ = rows.Close()
			return err
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	evRows, err := exec.QueryContext(ctx, `select trace_id::varchar, e.name,
		(case when e.attributes is null or (variant_type(e.attributes) = 'OBJECT' and len(variant_keys(e.attributes)) = 0)
			then null else (variant_to_parquet_variant(variant_normalize(e.attributes))::struct(metadata blob, value blob)).metadata end),
		(case when e.attributes is null or (variant_type(e.attributes) = 'OBJECT' and len(variant_keys(e.attributes)) = 0)
			then null else (variant_to_parquet_variant(variant_normalize(e.attributes))::struct(metadata blob, value blob)).value end)
		from (select trace_id, unnest(events) as e from spans where trace_id in (select id from uuid_list(?)))`, traceIDs)
	if err != nil {
		return err
	}
	for evRows.Next() {
		var rootID string
		var evName sql.NullString
		var meta, val []byte
		if scanErr := evRows.Scan(&rootID, &evName, &meta, &val); scanErr != nil {
			_ = evRows.Close()
			return scanErr
		}
		if evName.Valid {
			w.AddText(searchindex.SignalCodeSpan, rootID, evName.String)
		}
		if err := w.AddVariant(searchindex.SignalCodeSpan, rootID, meta, val, false); err != nil {
			_ = evRows.Close()
			return err
		}
	}
	if err := evRows.Err(); err != nil {
		_ = evRows.Close()
		return err
	}
	if err := evRows.Close(); err != nil {
		return err
	}

	lkRows, err := exec.QueryContext(ctx, `select trace_id::varchar,
		case when l.linked_trace_id is not null then trace_id_wire(l.linked_trace_id) end,
		case when l.linked_span_id is not null then span_id_wire(l.linked_span_id) end,
		l.trace_state,
		(case when l.attributes is null or (variant_type(l.attributes) = 'OBJECT' and len(variant_keys(l.attributes)) = 0)
			then null else (variant_to_parquet_variant(variant_normalize(l.attributes))::struct(metadata blob, value blob)).metadata end),
		(case when l.attributes is null or (variant_type(l.attributes) = 'OBJECT' and len(variant_keys(l.attributes)) = 0)
			then null else (variant_to_parquet_variant(variant_normalize(l.attributes))::struct(metadata blob, value blob)).value end)
		from (select trace_id, unnest(links) as l from spans where trace_id in (select id from uuid_list(?)))`, traceIDs)
	if err != nil {
		return err
	}
	for lkRows.Next() {
		var rootID string
		var lTrace, lSpan, lState sql.NullString
		var meta, val []byte
		if scanErr := lkRows.Scan(&rootID, &lTrace, &lSpan, &lState, &meta, &val); scanErr != nil {
			_ = lkRows.Close()
			return scanErr
		}
		if lTrace.Valid {
			w.AddText(searchindex.SignalCodeSpan, rootID, lTrace.String)
		}
		if lSpan.Valid {
			w.AddText(searchindex.SignalCodeSpan, rootID, lSpan.String)
		}
		if lState.Valid {
			w.AddText(searchindex.SignalCodeSpan, rootID, lState.String)
		}
		if err := w.AddVariant(searchindex.SignalCodeSpan, rootID, meta, val, false); err != nil {
			_ = lkRows.Close()
			return err
		}
	}
	if err := lkRows.Err(); err != nil {
		_ = lkRows.Close()
		return err
	}
	if err := lkRows.Close(); err != nil {
		return err
	}

	return w.ReplaceRoots(ctx, exec, searchindex.SignalCodeSpan, traceIDs)
}

func PrunePoints(ctx context.Context, db *sql.DB, cutoff uint64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cutoffArg := strconv.FormatUint(cutoff, 10)
	if _, err = tx.ExecContext(ctx, `create or replace temp table pruned_metric_records as
		select distinct record_id
		from metric_points
		where timestamp <= $1::ubigint`, cutoffArg); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `delete from exemplars
		where metric_datapoint_id in (select id from metric_points where timestamp <= $1::ubigint)`, cutoffArg); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `delete from metric_points
		where timestamp <= $1::ubigint`, cutoffArg); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `delete from metric_records
		where record_id in (
			select p.record_id from pruned_metric_records p
			where not exists (select 1 from metric_points mp where mp.record_id = p.record_id)
		)`); err != nil {
		return err
	}
	if err = CollectMissing(ctx, tx); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `drop table pruned_metric_records`); err != nil {
		return err
	}
	return tx.Commit()
}
