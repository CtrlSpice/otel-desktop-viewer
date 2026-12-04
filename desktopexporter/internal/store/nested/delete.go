package nested

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
)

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
	} {
		if _, err = tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	if err = CollectMissing(ctx, tx); err != nil {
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
	} {
		if _, err = tx.ExecContext(ctx, stmt, metricID); err != nil {
			return err
		}
	}
	if err = CollectMissing(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func CollectMissing(ctx context.Context, exec searchindex.Executor) error {
	for _, q := range []string{
		`delete from search_owners where signal='metric' and (
 (owner='metric' and record_key not in(select record_id::varchar from metric_records)) or
 (owner='datapoint' and record_key not in(select id::varchar from metric_points)) or
 (owner='exemplar' and record_key not in(select id::varchar from exemplars)))`,
		`delete from search_owners where signal='span' and (
 (owner='span' and root_key not in(select replace(trace_id::varchar,'-','')||':'||span_id_wire(span_id) from spans)) or
 (owner='event' and record_key not in(select id::varchar from events)) or
 (owner='link' and record_key not in(select id::varchar from links)))`,
	} {
		if _, err := exec.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return searchindex.CollectGarbage(ctx, exec)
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
