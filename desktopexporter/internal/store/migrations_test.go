package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/queries"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/schema"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/sqlfunctions"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/stats"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.uber.org/zap"
)

// These synthetic steps exercise the runner beyond the shipped schema version.
// The second synthetic step depends on the first, and replaying either fails.
func fixtureMigrations(t *testing.T) ([]schema.Migration, int) {
	t.Helper()
	shipped, err := schema.Migrations()
	require.NoError(t, err)
	v1 := schema.Version + 1
	v2 := schema.Version + 2
	chain := append([]schema.Migration{}, shipped...)
	chain = append(chain,
		schema.Migration{Version: v1, Name: "031_copy.sql", SQL: `create table migration_samples as
			select span_id, name, attributes from spans`},
		schema.Migration{Version: v2, Name: "032_label.sql", SQL: `alter table migration_samples rename name to label;
			update migration_samples set label = upper(label);
			create index migration_samples_label on migration_samples(label)`},
	)
	return chain, v2
}

func populatedMigrationDatabase(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "populated.db")
	s := newFileStore(t, path)
	seedSpans(t, s, 3)
	seedLogs(t, s, 3)
	seedDatapoints(t, s, "11111111-1111-1111-1111-111111111111", 3, 0)
	// Include exact integers, bytes and null in native payloads.
	_, err := s.db.Exec(`update spans set attributes = {
		'large': 18446744073709551615::ubigint, 'bytes': '\x00\xFF'::blob,
		'nested': [1, null, 3]}::variant`)
	require.NoError(t, err)
	require.NoError(t, s.Close())
	return path
}

func openMigrationDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("duckdb", path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

func telemetrySnapshot(t *testing.T, db *sql.DB) []string {
	t.Helper()
	var snapshots []string
	for _, table := range []string{"spans", "logs", "metric_records", "metric_points", "exemplars"} {
		var snapshot string
		require.NoError(t, db.QueryRow(`select coalesce(to_json(list(row_json order by row_json))::varchar, '[]') from
			(select to_json(t)::varchar row_json from `+table+` t)`).Scan(&snapshot))
		snapshots = append(snapshots, snapshot)
	}
	return snapshots
}

func rewindCatalogueAndTokenIndexToV29(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`
		drop table if exists search_token_postings;
		drop table if exists search_tokens;
		drop sequence if exists search_token_ids;
	`)
	require.NoError(t, err)
}

func rewindEvalStepsToV29(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`
		drop view if exists eval_steps;
		drop view if exists eval_grades;
		drop view if exists eval_results;
		drop view if exists eval_cases;
		drop view if exists eval_experiments;
		drop table if exists eval_notes;
		drop table if exists eval_tags;
		drop table if exists eval_step_payloads;
		drop table if exists eval_step_rows;

		alter table eval_records add column steps struct(
			id uuid,
			result_id uuid,
			case_id uuid,
			source_step_id varchar,
			ordinal ubigint,
			kind varchar,
			name varchar,
			status varchar,
			error_message varchar,
			input variant,
			output variant,
			observed_timestamp ubigint,
			start_time ubigint,
			end_time ubigint,
			duration ubigint,
			input_tokens ubigint,
			output_tokens ubigint,
			total_tokens ubigint,
			cost double,
			cost_currency varchar,
			trace_id uuid,
			span_id ubigint,
			extras variant
		)[] not null default [];
	`)
	require.NoError(t, err)
}
func rewindMetricsToV28(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`
		drop view if exists metric_datapoints;
		drop macro if exists metric_points_for;
		drop view if exists metric_series;
		drop view if exists metrics;

		alter table metric_records add column datapoints struct(
			id uuid, timestamp ubigint, start_time ubigint, flags uinteger,
			double_value double, int_value bigint, value_type varchar, count ubigint,
			sum double, min double, max double, bucket_counts ubigint[], explicit_bounds double[],
			scale integer, zero_count ubigint, zero_threshold double,
			positive_bucket_offset integer, positive_bucket_counts ubigint[],
			negative_bucket_offset integer, negative_bucket_counts ubigint[],
			attributes variant, attribute_key varchar,
			exemplars struct(id uuid, timestamp ubigint, double_value double, int_value bigint,
				trace_id uuid, span_id ubigint, attributes variant)[]
		)[];
		alter table metric_records add column point_time_min ubigint;
		alter table metric_records add column point_time_max ubigint;

		update metric_records r set
			datapoints = coalesce((
				select list(struct_pack(
					id := p.id, timestamp := p.timestamp, start_time := p.start_time, flags := p.flags,
					double_value := p.double_value, int_value := p.int_value, value_type := p.value_type,
					count := p.count, sum := p.sum, min := p.min, max := p.max,
					bucket_counts := p.bucket_counts, explicit_bounds := p.explicit_bounds,
					scale := p.scale, zero_count := p.zero_count, zero_threshold := p.zero_threshold,
					positive_bucket_offset := p.positive_bucket_offset, positive_bucket_counts := p.positive_bucket_counts,
					negative_bucket_offset := p.negative_bucket_offset, negative_bucket_counts := p.negative_bucket_counts,
					attributes := p.attributes, attribute_key := p.attribute_key,
					exemplars := coalesce((
						select list(struct_pack(
							id := e.id, timestamp := e.timestamp, double_value := e.double_value,
							int_value := e.int_value, trace_id := e.trace_id, span_id := e.span_id,
							attributes := e.attributes
						) order by e.exemplar_ordinal)
						from exemplars e where e.metric_datapoint_id = p.id
					), [])
				) order by p.point_ordinal)
				from metric_points p where p.record_id = r.record_id
			), []),
			point_time_min = (select min(p.timestamp) from metric_points p where p.record_id = r.record_id),
			point_time_max = (select max(p.timestamp) from metric_points p where p.record_id = r.record_id);

		drop table exemplars;
		drop table metric_points;

		create or replace view metrics as
		select * exclude(record_id, received_order, datapoints, point_time_min, point_time_max)
		from metric_records
		qualify row_number() over(partition by id order by received_order desc)=1;

		create or replace view metric_series as
		select md5(r.id::varchar||':'||d.attribute_key)::uuid as id, r.id as metric_id, d.attribute_key,
		       first(d.attributes order by r.received_order, d.id) as attributes
		from (select id, received_order, unnest(datapoints) as d from metric_records) r
		group by r.id, d.attribute_key;

		create or replace view metric_datapoints as
		select d.id, r.id as metric_id, md5(r.id::varchar||':'||d.attribute_key)::uuid as series_id,
		       d.timestamp, d.start_time, d.flags, d.double_value, d.int_value, d.value_type,
		       d.count, d.sum, d.min, d.max, d.bucket_counts, d.explicit_bounds,
		       d.scale, d.zero_count, d.zero_threshold, d.positive_bucket_offset, d.positive_bucket_counts,
		       d.negative_bucket_offset, d.negative_bucket_counts, d.attributes, r.resource, r.scope
		from (select id, resource, scope, unnest(datapoints) as d from metric_records) r;

		create or replace view exemplars as
		select e.id, point_id as metric_datapoint_id, e.timestamp, e.double_value, e.int_value,
		       e.trace_id, e.span_id, e.attributes
		from (
		    select d.id as point_id, unnest(d.exemplars) as e
		    from (select unnest(datapoints) as d from metric_records) points
		) examples;
	`)
	require.NoError(t, err)
}

func TestMigration028UpgradesBaselineStore(t *testing.T) {
	path := populatedMigrationDatabase(t)
	db := openMigrationDB(t, path)

	// Seed a real user OTLP log row with owned resource/scope search catalogue and service entries.
	_, err := db.Exec(`
		insert into logs (id, timestamp, observed_timestamp, body, resource, scope, attributes, service_name)
		values (
			'77777777-7777-7777-7777-777777777777'::uuid,
			1000, 1000, 'user otlp log'::variant,
			{'id': '66666666-6666-6666-6666-666666666666'::uuid, 'payload_id': '66666666-6666-6666-6666-666666666667'::uuid,
			 'schema_url': '', 'attributes': {'service.name': 'checkout-api'}::variant, 'dropped_attributes_count': 0}::otel_resource,
			{'id': '55555555-5555-5555-5555-555555555555'::uuid, 'name': 'app.logger', 'version': 'v1', 'schema_url': '',
			 'attributes': '{}'::json::variant, 'dropped_attributes_count': 0}::otel_scope,
			'{}'::json::variant,
			'checkout-api'
		);
		insert into search_owners (ref, signal, owner, root_key, record_key, resource_ref, scope_ref, fingerprint) values
			('resource:66666666-6666-6666-6666-666666666666', '', 'resource', '', '66666666-6666-6666-6666-666666666666', null, null, 'fp-user-res'),
			('scope:55555555-5555-5555-5555-555555555555', '', 'scope', '', '55555555-5555-5555-5555-555555555555', null, null, 'fp-user-scope'),
			('log:log:77777777-7777-7777-7777-777777777777', 'log', 'log', '77777777-7777-7777-7777-777777777777', '77777777-7777-7777-7777-777777777777',
			 'resource:66666666-6666-6666-6666-666666666666', 'scope:55555555-5555-5555-5555-555555555555', 'fp-user-log');
		insert into search_services values ('svc-user-otlp', 'checkout-api', '', 'string', 'string', 'checkout-api', '');
		insert into search_service_resources values ('66666666-6666-6666-6666-666666666666'::uuid, 'svc-user-otlp');
		insert into search_paths (identity, owner, path, kind, key, key_text, attribute_scope, is_attribute) values
			('user-log-path', 'log', '["body"]'::json, 'string', 'body', '', 'log', false),
			('user-log-attr-path', 'log', '["attributes","env"]'::json, 'string', 'env', 'env', 'log', true);
		insert into search_values (identity, kind, value) values
			('user-log-val', 'string', 'user-otlp-token'),
			('user-log-attr-val', 'string', 'prod-env-token');
		insert into search_postings (owner_id, path_id, value_id)
			select o.id, p.id, v.id
			from search_owners o, search_paths p, search_values v
			where o.ref = 'log:log:77777777-7777-7777-7777-777777777777'
			  and ((p.identity = 'user-log-path' and v.identity = 'user-log-val')
			    or (p.identity = 'user-log-attr-path' and v.identity = 'user-log-attr-val'));
	`)
	require.NoError(t, err)
	before := telemetrySnapshot(t, db)

	// Rewind the populated database to the schema 27 baseline shape, including
	// all ten legacy Evals cache tables, both legacy indexes, nested metric_records, a synthetic
	// viewer.eval.import.v1 wrapper log referenced by eval_evidence, and experiment search postings.
	rewindMetricsToV28(t, db)
	rewindCatalogueAndTokenIndexToV29(t, db)
	_, err = db.Exec(`
		drop view if exists eval_steps;
		drop view if exists eval_grades;
		drop view if exists eval_results;
		drop view if exists eval_cases;
		drop view if exists eval_experiments;
		drop table if exists eval_notes;
		drop table if exists eval_tags;
		drop table if exists eval_step_payloads;
		drop table if exists eval_step_rows;
		drop table if exists eval_records;
		drop sequence if exists eval_record_order;

		create table eval_imports (id varchar primary key, complete boolean not null default false);
		create table eval_datasets (
			id varchar primary key, import_id varchar not null, envelope integer not null,
			source varchar not null, format varchar not null, name varchar not null,
			imported_at timestamp not null default current_timestamp, byte_size bigint not null,
			row_count bigint not null, deleted boolean not null default false, context variant not null
		);
		create table eval_records (
			import_id varchar not null, envelope integer not null, ordinal bigint not null,
			byte_size bigint not null, payload variant not null, primary key (import_id, envelope, ordinal)
		);
		create table eval_evidence (log_id uuid primary key, import_id varchar not null);
		create table eval_transfers (id varchar primary key, dirty boolean not null default true, reason varchar not null default '');
		create table eval_parts (
			import_id varchar not null, envelope integer not null, ordinal bigint not null,
			digest varchar not null, primary key (import_id, envelope, ordinal)
		);
		create table eval_experiment_indexes (
			dataset_id varchar primary key, source_kind varchar not null,
			status varchar not null, reason varchar not null default '', context variant not null default '{}'::json::variant
		);
		create table eval_experiments (
			id varchar primary key, dataset_id varchar not null, adapter_id varchar not null,
			name varchar not null, name_key varchar not null, evaluation varchar not null,
			source varchar not null, format varchar not null, started_at varchar,
			started_sort timestamp, first_ordinal bigint not null, pass_count bigint not null,
			partial_count bigint not null, fail_count bigint not null, fault_count bigint not null,
			unscored_count bigint not null
		);
		create table eval_experiment_rows (
			dataset_id varchar not null, ordinal bigint not null, experiment_id varchar not null,
			primary key (dataset_id, ordinal)
		);
		create table eval_experiment_search (
			dataset_id varchar not null, ordinal bigint not null, experiment_id varchar not null,
			text varchar not null, primary key (dataset_id, ordinal)
		);
		create index idx_eval_experiments_dataset on eval_experiments(dataset_id);
		create index idx_eval_experiment_search_experiment on eval_experiment_search(experiment_id);

		insert into logs (id, timestamp, observed_timestamp, body, resource, scope, attributes, service_name)
		values (
			'99999999-9999-9999-9999-999999999999'::uuid,
			2000, 2000, '{"legacy_wrapper":true}'::json::variant,
			{'id': '88888888-8888-8888-8888-888888888888'::uuid, 'payload_id': '88888888-8888-8888-8888-888888888887'::uuid,
			 'schema_url': '', 'attributes': {'service.name': 'viewer.eval.import.v1'}::variant, 'dropped_attributes_count': 0}::otel_resource,
			{'id': '88888888-8888-8888-8888-888888888889'::uuid, 'name': 'viewer.eval.import.v1', 'version': 'v1', 'schema_url': '',
			 'attributes': '{}'::json::variant, 'dropped_attributes_count': 0}::otel_scope,
			'{}'::json::variant,
			'viewer.eval.import.v1'
		);
		insert into eval_imports values ('imp-1', true);
		insert into eval_datasets values ('ds-1', 'imp-1', 0, 'promptfoo', 'json', 'Legacy run', current_timestamp, 128, 1, false, '{}'::json::variant);
		insert into eval_records values ('imp-1', 0, 0, 64, '{"legacy":true}'::json::variant);
		insert into eval_evidence values ('99999999-9999-9999-9999-999999999999'::uuid, 'imp-1');
		insert into eval_transfers values ('imp-1', false, '');
		insert into eval_parts values ('imp-1', 0, 0, 'abc');
		insert into eval_experiment_indexes values ('ds-1', 'promptfoo', 'ready', '', '{}'::json::variant);
		insert into eval_experiments values ('exp-legacy', 'ds-1', 'promptfoo', 'Legacy', 'legacy', 'Eval', 'promptfoo', 'json', null, null, 0, 1, 0, 0, 0, 0);
		insert into eval_experiment_rows values ('ds-1', 0, 'exp-legacy');
		insert into eval_experiment_search values ('ds-1', 0, 'exp-legacy', 'legacy searchable text');

		insert into search_owners (ref, signal, owner, root_key, record_key, resource_ref, scope_ref, fingerprint) values
			('resource:88888888-8888-8888-8888-888888888888', '', 'resource', '', '88888888-8888-8888-8888-888888888888', null, null, 'fp-wrap-res'),
			('scope:88888888-8888-8888-8888-888888888889', '', 'scope', '', '88888888-8888-8888-8888-888888888889', null, null, 'fp-wrap-scope'),
			('log:log:99999999-9999-9999-9999-999999999999', 'log', 'log', '99999999-9999-9999-9999-999999999999', '99999999-9999-9999-9999-999999999999',
			 'resource:88888888-8888-8888-8888-888888888888', 'scope:88888888-8888-8888-8888-888888888889', 'fp-wrap-log'),
			('experiment:experiment:exp-legacy', 'experiment', 'experiment', 'exp-legacy', 'exp-legacy', null, null, 'fp-legacy');
		insert into search_services values ('svc-eval-wrapper', 'viewer.eval.import.v1', '', 'string', 'string', 'viewer.eval.import.v1', '');
		insert into search_service_resources values ('88888888-8888-8888-8888-888888888888'::uuid, 'svc-eval-wrapper');
		insert into search_paths (identity, owner, path, kind, key, key_text, attribute_scope, is_attribute) values
			('legacy-path-id', 'experiment', '["name"]'::json, 'string', 'name', '', 'experiment', false),
			('wrapper-log-path', 'log', '["body","legacy_wrapper"]'::json, 'bool', 'legacy_wrapper', '', 'log', true);
		insert into search_values (identity, kind, value) values
			('legacy-val-id', 'string', 'legacy-only-token'),
			('wrapper-log-val', 'bool', 'true');
		insert into search_postings (owner_id, path_id, value_id)
			select o.id, p.id, v.id
			from search_owners o, search_paths p, search_values v
			where (o.ref = 'experiment:experiment:exp-legacy' and p.identity = 'legacy-path-id' and v.identity = 'legacy-val-id')
			   or (o.ref = 'log:log:99999999-9999-9999-9999-999999999999' and p.identity = 'wrapper-log-path' and v.identity = 'wrapper-log-val');

		update schema_meta set version = 27;
	`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	upgraded := newFileStore(t, path)
	require.Equal(t, SchemaOK, upgraded.SchemaCompatibility())
	require.NoError(t, upgraded.Close())

	reopened := openMigrationDB(t, path)
	require.Equal(t, before, telemetrySnapshot(t, reopened))

	var version, retiredTables, legacyIndexes, legacyOwners, legacyValues int
	var wrapperLogs, wrapperOwners, wrapperServices, wrapperValues int
	var userLogs, userOwners, userServices, userValues, userAttrValues, userTokens, userTokenPostings int
	require.NoError(t, reopened.QueryRow(schema.ReadVersionQuery).Scan(&version))
	require.Equal(t, schema.Version, version)
	require.NoError(t, reopened.QueryRow(`select count(*) from duckdb_tables()
		where schema_name = 'main' and table_name in (
			'eval_imports', 'eval_datasets', 'eval_evidence', 'eval_transfers', 'eval_parts',
			'eval_experiment_indexes', 'eval_experiments', 'eval_experiment_rows', 'eval_experiment_search'
		)`).Scan(&retiredTables))
	require.Zero(t, retiredTables)
	require.NoError(t, reopened.QueryRow(`select count(*) from duckdb_indexes()
		where schema_name = 'main' and index_name in ('idx_eval_experiments_dataset', 'idx_eval_experiment_search_experiment')`).Scan(&legacyIndexes))
	require.Zero(t, legacyIndexes)
	require.NoError(t, reopened.QueryRow(`select count(*) from search_owners where signal = 'experiment'`).Scan(&legacyOwners))
	require.Zero(t, legacyOwners)
	require.NoError(t, reopened.QueryRow(`select count(*) from search_values where identity = 'legacy-val-id'`).Scan(&legacyValues))
	require.Zero(t, legacyValues)

	require.NoError(t, reopened.QueryRow(`select count(*) from logs where id = '99999999-9999-9999-9999-999999999999'::uuid`).Scan(&wrapperLogs))
	require.Zero(t, wrapperLogs)
	require.NoError(t, reopened.QueryRow(`select count(*) from search_owners where root_key = '99999999-9999-9999-9999-999999999999' or record_key like '88888888-8888-8888-8888-%'`).Scan(&wrapperOwners))
	require.Zero(t, wrapperOwners)
	require.NoError(t, reopened.QueryRow(`select count(*) from search_services where ref = 'svc-eval-wrapper'`).Scan(&wrapperServices))
	require.Zero(t, wrapperServices)
	require.NoError(t, reopened.QueryRow(`select count(*) from search_values where identity = 'wrapper-log-val'`).Scan(&wrapperValues))
	require.Zero(t, wrapperValues)

	require.NoError(t, reopened.QueryRow(`select count(*) from logs where id = '77777777-7777-7777-7777-777777777777'::uuid`).Scan(&userLogs))
	require.Equal(t, 1, userLogs)
	require.NoError(t, reopened.QueryRow(`select count(*) from search_owners where root_key = '77777777-7777-7777-7777-777777777777'`).Scan(&userOwners))
	require.Equal(t, 1, userOwners)
	require.NoError(t, reopened.QueryRow(`select count(*) from search_services where ref = 'svc-user-otlp'`).Scan(&userServices))
	require.Equal(t, 1, userServices)
	require.NoError(t, reopened.QueryRow(`select count(*) from search_values where identity = 'user-log-val'`).Scan(&userValues))
	require.Zero(t, userValues, "non-attribute log prose must be reclaimed from search_values")
	require.NoError(t, reopened.QueryRow(`select count(*) from search_values where identity = 'user-log-attr-val'`).Scan(&userAttrValues))
	require.Equal(t, 1, userAttrValues, "structured attributes remain in search_values")
	require.NoError(t, reopened.QueryRow(`select count(*) from search_tokens where token in ('user-otlp-token', 'prod-env-token')`).Scan(&userTokens))
	require.Equal(t, 2, userTokens)
	require.NoError(t, reopened.QueryRow(`select count(*) from search_token_postings tp
		where tp.root_id = '77777777-7777-7777-7777-777777777777'::uuid
		  and tp.signal = 3::utinyint`).Scan(&userTokenPostings))
	require.GreaterOrEqual(t, userTokenPostings, 2)

	// Reopening an already-upgraded store must not replay migrations or fail.
	require.NoError(t, reopened.Close())
	secondOpen := newFileStore(t, path)
	require.NoError(t, secondOpen.Close())

	freshPath := filepath.Join(t.TempDir(), "fresh.db")
	fresh := newFileStore(t, freshPath)
	require.NoError(t, fresh.Close())
	freshOpen := openMigrationDB(t, freshPath)
	afterOpen := openMigrationDB(t, path)
	for _, query := range []string{
		`select to_json(list(struct_pack(t:=table_name, c:=column_name, ty:=data_type, n:=is_nullable, d:=column_default)
			order by table_name, column_index))::varchar from duckdb_columns() where schema_name = 'main'`,
		`select to_json(list(struct_pack(t:=table_name, ty:=constraint_type, text:=constraint_text)
			order by table_name, constraint_index))::varchar from duckdb_constraints() where schema_name = 'main'`,
		`select to_json(list(struct_pack(v:=view_name, s:=sql) order by view_name))::varchar
			from duckdb_views() where schema_name = 'main' and not internal and view_name not like 'eval_%'`,
		`select to_json(list(sql order by index_name))::varchar from duckdb_indexes() where schema_name = 'main'`,
		`select to_json(list(struct_pack(n:=type_name, l:=logical_type) order by type_name))::varchar
			from duckdb_types() where schema_name = 'main' and not internal`,
	} {
		var expected, actual string
		require.NoError(t, freshOpen.QueryRow(query).Scan(&expected))
		require.NoError(t, afterOpen.QueryRow(query).Scan(&actual))
		require.JSONEq(t, expected, actual)
	}
}

func TestMigrationsPreserveTelemetryAndDoNotReplay(t *testing.T) {
	chain, target := fixtureMigrations(t)
	path := populatedMigrationDatabase(t)
	db := openMigrationDB(t, path)
	before := telemetrySnapshot(t, db)
	compat, err := initializeSchema(context.Background(), db, path, zap.NewNop(), target, chain)
	require.NoError(t, err)
	require.Equal(t, SchemaOK, compat)
	require.Equal(t, before, telemetrySnapshot(t, db))
	var copied int
	require.NoError(t, db.QueryRow(`select count(*) from migration_samples m join spans s using(span_id)
		where m.label = upper(s.name) and to_json(m.attributes) = to_json(s.attributes)`).Scan(&copied))
	require.Equal(t, 3, copied)
	var version int
	require.NoError(t, db.QueryRow(schema.ReadVersionQuery).Scan(&version))
	require.Equal(t, target, version)
	require.NoError(t, db.Close())

	reopened := openMigrationDB(t, path)
	_, err = initializeSchema(context.Background(), reopened, path, zap.NewNop(), target, chain)
	require.NoError(t, err, "migration SQL is deliberately not idempotent")
	require.Equal(t, before, telemetrySnapshot(t, reopened))

	// Compare the migrated tables, types and indexes to fresh target DDL.
	fresh := newFileStore(t, filepath.Join(t.TempDir(), "fresh.db"))
	t.Cleanup(func() { require.NoError(t, fresh.Close()) })
	_, err = fresh.db.Exec(`create table migration_samples(span_id ubigint, label varchar, attributes variant);
		create index migration_samples_label on migration_samples(label)`)
	require.NoError(t, err)
	for _, query := range []string{
		`select to_json(list(struct_pack(t:=table_name, c:=column_name, ty:=data_type, n:=is_nullable, d:=column_default)
			order by table_name, column_index))::varchar from duckdb_columns() where schema_name = 'main'`,
		`select to_json(list(sql order by index_name))::varchar from duckdb_indexes() where schema_name = 'main'`,
		`select to_json(list(struct_pack(n:=type_name, l:=logical_type) order by type_name))::varchar
			from duckdb_types() where schema_name = 'main' and not internal`,
	} {
		var expected, actual string
		require.NoError(t, fresh.db.QueryRow(query).Scan(&expected))
		require.NoError(t, reopened.QueryRow(query).Scan(&actual))
		require.JSONEq(t, expected, actual)
	}
}

func TestMigrationFailuresRollBackWholeChain(t *testing.T) {
	for _, failure := range []string{"migration", "current DDL", "version stamp"} {
		t.Run(failure, func(t *testing.T) {
			db := openMigrationDB(t, populatedMigrationDatabase(t))
			before := telemetrySnapshot(t, db)
			chain, target := fixtureMigrations(t)
			var err error
			if failure == "migration" {
				chain[len(chain)-1].SQL = `update spans set name = 'lost'; create table partial_result(id int);
					select * from missing_migration_input`
				_, err = initializeSchema(context.Background(), db, "fixture.db", zap.NewNop(), target, chain)
				require.ErrorContains(t, err, "032_label.sql")
				require.ErrorIs(t, err, ErrStoreInitFailed)
			} else if failure == "current DDL" {
				pending, planErr := schema.Plan(schema.Version, target, chain)
				require.NoError(t, planErr)
				err = applySchema(context.Background(), db, schema.Version, target, pending,
					[]queries.Statement{{Name: "broken.sql", SQL: "select * from missing_ddl_input"}})
				require.ErrorContains(t, err, "broken.sql")
			} else {
				_, err = db.Exec(fmt.Sprintf(`drop table schema_meta;
					create table schema_meta(version integer check(version = %d));
					insert into schema_meta values (%d)`, schema.Version, schema.Version))
				require.NoError(t, err)
				_, err = initializeSchema(context.Background(), db, "fixture.db", zap.NewNop(), target, chain)
				require.ErrorContains(t, err, "update schema version")
			}
			require.Equal(t, before, telemetrySnapshot(t, db))
			var version, partialTables int
			require.NoError(t, db.QueryRow(schema.ReadVersionQuery).Scan(&version))
			require.Equal(t, schema.Version, version)
			require.NoError(t, db.QueryRow(`select count(*) from duckdb_tables()
				where table_name in ('migration_samples', 'partial_result')`).Scan(&partialTables))
			require.Zero(t, partialTables)
			if failure == "version stamp" {
				_, err = db.Exec(fmt.Sprintf(`drop table schema_meta; create table schema_meta(version integer);
					insert into schema_meta values (%d)`, schema.Version))
				require.NoError(t, err)
			}
			cleanChain, _ := fixtureMigrations(t)
			_, err = initializeSchema(context.Background(), db, "fixture.db", zap.NewNop(), target, cleanChain)
			require.NoError(t, err, "a corrected upgrade can be retried")
		})
	}
}

func TestAmbiguousSchemaMetadataCannotBeMigrated(t *testing.T) {
	chain, target := fixtureMigrations(t)
	for _, values := range []string{"(27), (27)", "(27), (28)", "(null)"} {
		t.Run(values, func(t *testing.T) {
			db := openMigrationDB(t, populatedMigrationDatabase(t))
			_, err := db.Exec("delete from schema_meta; insert into schema_meta values " + values)
			require.NoError(t, err)
			_, err = initializeSchema(context.Background(), db, "fixture.db", zap.NewNop(), target, chain)
			require.ErrorIs(t, err, ErrSchemaIncompatible)
			var tables int
			require.NoError(t, db.QueryRow(`select count(*) from duckdb_tables() where table_name = 'migration_samples'`).Scan(&tables))
			require.Zero(t, tables)
		})
	}
}

func TestFreshSchemaCreationRollsBackDDLAndStamp(t *testing.T) {
	migrations, err := schema.Migrations()
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "fresh.db")
	db := openMigrationDB(t, path)
	ddl := append(queries.Types(), queries.Tables()...)
	ddl = append(ddl, queries.Statement{Name: "broken.sql", SQL: "select * from missing_ddl_input"})
	err = applySchema(context.Background(), db, 0, schema.Version, nil, ddl)
	require.ErrorContains(t, err, "broken.sql")
	var tables, types int
	require.NoError(t, db.QueryRow(`select count(*) from duckdb_tables() where not internal`).Scan(&tables))
	require.Zero(t, tables, "includes schema_meta")
	require.NoError(t, db.QueryRow(`select count(*) from duckdb_types() where not internal`).Scan(&types))
	require.Zero(t, types)
	_, err = initializeSchema(context.Background(), db, path, zap.NewNop(), schema.Version, migrations)
	require.NoError(t, err)
}

func TestMissingMigrationRejectsBeforeMutation(t *testing.T) {
	chain, target := fixtureMigrations(t)
	path := populatedMigrationDatabase(t)
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	db := openMigrationDB(t, path)
	_, err = initializeSchema(context.Background(), db, path, zap.NewNop(), target, chain[:len(chain)-1])
	require.ErrorContains(t, err, "incomplete migration chain")
	require.NoError(t, db.Close())
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestMigration029FlattensMetricPointsAndPreservesOTLP(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v28.db")
	s := newFileStore(t, path)

	// Ingest Gauge (with signed zero, MinInt64, Empty, exemplars), Sum,
	// Histogram, ExponentialHistogram, an empty-datapoint Metric, and a
	// second arrival for the same logical Gauge identity.
	batch := pmetric.NewMetrics()
	for arrival := range 2 {
		rm := batch.ResourceMetrics().AppendEmpty()
		rm.SetSchemaUrl("https://example.test/res")
		rm.Resource().Attributes().PutStr("service.name", "migration-svc")
		sm := rm.ScopeMetrics().AppendEmpty()
		sm.SetSchemaUrl("https://example.test/scope")
		sm.Scope().SetName("migration-scope")

		g := sm.Metrics().AppendEmpty()
		g.SetName("mig.gauge")
		g.SetDescription(fmt.Sprintf("arrival-%d", arrival))
		g.Metadata().PutDouble("zero", math.Copysign(0, -1))
		gdps := g.SetEmptyGauge().DataPoints()
		dp0 := gdps.AppendEmpty()
		dp0.SetTimestamp(1000 + pcommon.Timestamp(arrival))
		dp0.SetDoubleValue(math.Copysign(0, -1))
		dp0.Attributes().PutStr("series", "a")
		ex := dp0.Exemplars().AppendEmpty()
		ex.SetTimestamp(1000)
		ex.SetIntValue(42)
		ex.FilteredAttributes().PutStr("ex", "yes")
		if arrival == 0 {
			dp1 := gdps.AppendEmpty()
			dp1.SetTimestamp(1002)
			dp1.SetIntValue(math.MinInt64)
			dp1.Attributes().PutStr("series", "b")
			dp2 := gdps.AppendEmpty()
			dp2.SetTimestamp(1003)
			dp2.Attributes().PutStr("series", "a")
		}
	}
	sm := batch.ResourceMetrics().At(0).ScopeMetrics().At(0)

	sumM := sm.Metrics().AppendEmpty()
	sumM.SetName("mig.sum")
	sum := sumM.SetEmptySum()
	sum.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
	sum.SetIsMonotonic(true)
	sp := sum.DataPoints().AppendEmpty()
	sp.SetTimestamp(2000)
	sp.SetDoubleValue(99.5)

	histM := sm.Metrics().AppendEmpty()
	histM.SetName("mig.hist")
	hist := histM.SetEmptyHistogram()
	hist.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
	hp := hist.DataPoints().AppendEmpty()
	hp.SetTimestamp(3000)
	hp.SetCount(3)
	hp.SetSum(6.0)
	hp.SetMin(1.0)
	hp.SetMax(3.0)
	hp.BucketCounts().FromRaw([]uint64{1, 2})
	hp.ExplicitBounds().FromRaw([]float64{2.0})

	expM := sm.Metrics().AppendEmpty()
	expM.SetName("mig.exp")
	exp := expM.SetEmptyExponentialHistogram()
	exp.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
	ep := exp.DataPoints().AppendEmpty()
	ep.SetTimestamp(4000)
	ep.SetCount(5)
	ep.SetZeroCount(1)
	ep.SetZeroThreshold(math.Copysign(0, -1))
	ep.SetScale(1)
	ep.Positive().SetOffset(0)
	ep.Positive().BucketCounts().FromRaw([]uint64{2, 2})

	emptyM := sm.Metrics().AppendEmpty()
	emptyM.SetName("mig.empty")
	emptyM.SetEmptyGauge()

	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := metrics.IngestReport(context.Background(), conn, redactiontest.SealMetrics(t, batch))
		return ingestErr
	}))

	var metricIDs []string
	beforeOTLP := map[string]string{}
	var beforeStats, beforeSummaries json.RawMessage
	require.NoError(t, s.WithDBRead(func(db *sql.DB) error {
		rows, err := db.Query(`select id::varchar from metrics order by name`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			metricIDs = append(metricIDs, id)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range metricIDs {
			raw, err := metrics.GetMetricOTLP(context.Background(), db, id)
			if err != nil {
				return err
			}
			beforeOTLP[id] = string(raw)
		}
		beforeStats, err = stats.GetStats(context.Background(), db, 0, 0)
		if err != nil {
			return err
		}
		beforeSummaries, err = metrics.SearchSummaries(context.Background(), db, timerange.TimeRange{}, nil)
		return err
	}))
	require.Len(t, metricIDs, 5)
	require.NoError(t, s.Close())

	// Rewind to schema 28 (nested metric_records.datapoints, nested eval_records.steps, no search_tokens).
	db := openMigrationDB(t, path)
	beforeSnapshot := telemetrySnapshot(t, db)
	rewindMetricsToV28(t, db)
	rewindEvalStepsToV29(t, db)
	rewindCatalogueAndTokenIndexToV29(t, db)
	_, err := db.Exec(`update schema_meta set version = 28`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	// Open with v29 store to trigger automatic 029_flat_metric_points.sql migration.
	upgraded := newFileStore(t, path)
	require.Equal(t, SchemaOK, upgraded.SchemaCompatibility())

	require.NoError(t, upgraded.WithDBRead(func(db *sql.DB) error {
		var version int
		require.NoError(t, db.QueryRow(schema.ReadVersionQuery).Scan(&version))
		require.Equal(t, schema.Version, version)
		require.Equal(t, beforeSnapshot, telemetrySnapshot(t, db))

		for _, id := range metricIDs {
			raw, err := metrics.GetMetricOTLP(context.Background(), db, id)
			require.NoError(t, err)
			require.Equal(t, beforeOTLP[id], string(raw), "OTLP export for %s must remain byte-for-byte identical", id)
			view, err := metrics.GetMetricView(context.Background(), db, id, timerange.TimeRange{}, 0, nil, nil, 0, 0, 0, nil, "", nil, 0)
			require.NoError(t, err)
			require.NotEmpty(t, view)
		}
		afterStats, err := stats.GetStats(context.Background(), db, 0, 0)
		require.NoError(t, err)
		require.JSONEq(t, string(beforeStats), string(afterStats))
		afterSummaries, err := metrics.SearchSummaries(context.Background(), db, timerange.TimeRange{}, nil)
		require.NoError(t, err)
		require.JSONEq(t, string(beforeSummaries), string(afterSummaries))
		return nil
	}))
	require.NoError(t, upgraded.Close())

	// Fresh schema equivalence check.
	freshPath := filepath.Join(t.TempDir(), "fresh.db")
	fresh := newFileStore(t, freshPath)
	require.NoError(t, fresh.Close())
	freshOpen := openMigrationDB(t, freshPath)
	afterOpen := openMigrationDB(t, path)
	for _, query := range []string{
		`select to_json(list(struct_pack(t:=table_name, c:=column_name, ty:=data_type, n:=is_nullable, d:=column_default)
			order by table_name, column_index))::varchar from duckdb_columns() where schema_name = 'main'`,
		`select to_json(list(struct_pack(t:=table_name, ty:=constraint_type, text:=constraint_text)
			order by table_name, constraint_index))::varchar from duckdb_constraints() where schema_name = 'main'`,
		`select to_json(list(struct_pack(v:=view_name, s:=sql) order by view_name))::varchar
			from duckdb_views() where schema_name = 'main' and not internal and view_name not like 'eval_%'`,
		`select to_json(list(sql order by index_name))::varchar from duckdb_indexes() where schema_name = 'main'`,
		`select to_json(list(struct_pack(n:=type_name, l:=logical_type) order by type_name))::varchar
			from duckdb_types() where schema_name = 'main' and not internal`,
	} {
		var expected, actual string
		require.NoError(t, freshOpen.QueryRow(query).Scan(&expected))
		require.NoError(t, afterOpen.QueryRow(query).Scan(&actual))
		require.JSONEq(t, expected, actual)
	}
}

func TestMigration030SplitsEvalStepsAndBuildsTokenSearch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v29.db")
	s := newFileStore(t, path)

	// Seed real OTLP traces, logs, and metrics (including non-attribute text,
	// structured attributes, short 2-byte tokens, UTF-8, and >256-byte tokens).
	td := ptrace.NewTraces()
	rs := td.ResourceSpans().AppendEmpty()
	rs.Resource().Attributes().PutStr("service.name", "orders-api")
	sp := rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp.SetTraceID(pcommon.TraceID{15: 9})
	sp.SetSpanID(pcommon.SpanID{7: 9})
	sp.SetName("checkout /api/v1/payment-retry?id=42 café 雪")
	sp.Attributes().PutStr("http.route", "/api/v1/payment-retry")
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := spans.IngestReport(t.Context(), conn, redactiontest.SealTraces(t, td))
		return ingestErr
	}))

	longCJK := strings.Repeat("雪", 100)
	longASCII := strings.Repeat("a", 300)
	ld := plog.NewLogs()
	lr := ld.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty()
	lr.Body().SetStr("db ok " + longCJK + " " + longASCII)
	lr.Attributes().PutStr("db.system", "postgres")
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := logs.IngestReport(t.Context(), conn, redactiontest.SealLogs(t, ld))
		return ingestErr
	}))

	md := pmetric.NewMetrics()
	mm := md.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty().Metrics().AppendEmpty()
	mm.SetName("rpc.duration")
	mm.SetDescription("metricprose")
	dp := mm.SetEmptyGauge().DataPoints().AppendEmpty()
	dp.SetTimestamp(1000)
	dp.SetIntValue(1)
	dp.Attributes().PutStr("endpoint", "/charge")
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := metrics.IngestReport(t.Context(), conn, redactiontest.SealMetrics(t, md))
		return ingestErr
	}))
	require.NoError(t, s.Close())

	// Rewind to authentic v29 state: legacy nested eval_records.steps with a superseded
	// revision, null-payload step, and pre-extracted step extras, plus v29 search_paths/values/postings
	// containing both is_attribute=true and is_attribute=false entries (and no search_tokens).
	db := openMigrationDB(t, path)
	rewindEvalStepsToV29(t, db)
	rewindCatalogueAndTokenIndexToV29(t, db)

	const (
		expID      = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		recOldID   = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbb1"
		recNewID   = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbb2"
		caseID     = "cccccccc-cccc-cccc-cccc-cccccccccccc"
		resOldID   = "dddddddd-dddd-dddd-dddd-ddddddddddd1"
		resKeepID  = "dddddddd-dddd-dddd-dddd-ddddddddddd2"
		stepKeep1  = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeee1"
		stepKeep2  = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeee2"
		stepStale  = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeee3"
		stepWinNew = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeee4"
	)

	_, err := db.Exec(fmt.Sprintf(`
		insert into eval_records (
			id, record_id, evaluation, name, source, observed_timestamp, cases, results, steps
		) values (
			'%s'::uuid, '%s'::uuid, 'mig-bench', 'run-1', 'harbor', 100,
			[{'id': '%s'::uuid, 'source_case_id': 'c-1', 'ordinal': 0, 'name': 'Case 1', 'input': 'in'::variant, 'target': null::variant, 'metadata': '{}'::json::variant}],
			[
				{'id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_result_id': 'r-1', 'repeat_index': 0, 'ordinal': 0, 'status': 'fail', 'error_message': null, 'output': null::variant, 'observed_timestamp': 100, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': null::variant},
				{'id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_result_id': 'r-2', 'repeat_index': 1, 'ordinal': 1, 'status': 'pass', 'error_message': null, 'output': 'ok'::variant, 'observed_timestamp': 100, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': null::variant}
			],
			[
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_step_id': 's-old', 'ordinal': 0, 'kind': 'llm', 'name': 'stale', 'status': 'ok', 'error_message': null, 'input': 'stale'::variant, 'output': null::variant, 'observed_timestamp': 100, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': 1, 'output_tokens': 2, 'total_tokens': 3, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': null::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_step_id': 's-1', 'ordinal': 0, 'kind': 'llm', 'name': 'turn-1', 'status': 'ok', 'error_message': null, 'input': '{"msg":"hi"}'::json::variant, 'output': 'reply'::variant, 'observed_timestamp': 100, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': 10, 'output_tokens': 5, 'total_tokens': 15, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': '{"parent_step_id":"root-0","cached_tokens":7,"reasoning_tokens":3}'::json::variant},
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_step_id': 's-2', 'ordinal': 1, 'kind': 'tool', 'name': 'empty-payload', 'status': 'ok', 'error_message': null, 'input': null::variant, 'output': null::variant, 'observed_timestamp': 101, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': null::variant}
			]
		), (
			'%s'::uuid, '%s'::uuid, 'mig-bench', 'run-1', 'harbor', 200,
			[],
			[
				{'id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_result_id': 'r-1', 'repeat_index': 0, 'ordinal': 0, 'status': 'pass', 'error_message': null, 'output': 'fixed'::variant, 'observed_timestamp': 200, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': null::variant}
			],
			[
				{'id': '%s'::uuid, 'result_id': '%s'::uuid, 'case_id': '%s'::uuid, 'source_step_id': 's-win', 'ordinal': 0, 'kind': 'tool', 'name': 'winner', 'status': 'ok', 'error_message': null, 'input': null::variant, 'output': 'done'::variant, 'observed_timestamp': 200, 'start_time': null, 'end_time': null, 'duration': null, 'input_tokens': null, 'output_tokens': null, 'total_tokens': null, 'cost': null, 'cost_currency': null, 'trace_id': null, 'span_id': null, 'extras': null::variant}
			]
		);

		insert into search_owners (ref, signal, owner, root_key, record_key, fingerprint) values
			('experiment:experiment:%s', 'experiment', 'experiment', '%s', '%s', 'fp-exp'),
			('experiment:step:%s', 'experiment', 'step', '%s', '%s', 'fp-step');
		insert into search_paths (identity, owner, path, kind, key, key_text, attribute_scope, is_attribute) values
			('v29-span-name', 'span', '["name"]'::json, 'string', 'name', '', 'span', false),
			('v29-log-body', 'log', '["body"]'::json, 'string', 'body', '', 'log', false),
			('v29-metric-desc', 'metric', '["description"]'::json, 'string', 'description', '', 'metric', false),
			('v29-step-out', 'step', '["output"]'::json, 'string', 'output', '', 'step', false);
	`,
		expID, recOldID, caseID,
		resOldID, caseID, resKeepID, caseID,
		stepStale, resOldID, caseID,
		stepKeep1, resKeepID, caseID,
		stepKeep2, resKeepID, caseID,
		expID, recNewID,
		resOldID, caseID,
		stepWinNew, resOldID, caseID,
		expID, expID, expID,
		stepWinNew, expID, stepWinNew,
	))
	require.NoError(t, err)
	_, err = db.Exec(`insert into search_values (identity, kind, value) values
		('v29-span-val', 'string', 'checkout /api/v1/payment-retry?id=42 café 雪'),
		('v29-log-val', 'string', ?),
		('v29-metric-val', 'string', 'metricprose'),
		('v29-step-val', 'string', 'stepwinprose')`, "db ok "+longCJK+" "+longASCII)
	require.NoError(t, err)
	_, err = db.Exec(fmt.Sprintf(`insert into search_postings
		select o.id, p.id, v.id from search_owners o, search_paths p, search_values v
		where o.signal = 'span' and o.owner = 'span' and p.identity = 'v29-span-name' and v.identity = 'v29-span-val'
		union all
		select o.id, p.id, v.id from search_owners o, search_paths p, search_values v
		where o.signal = 'log' and p.identity = 'v29-log-body' and v.identity = 'v29-log-val'
		union all
		select o.id, p.id, v.id from search_owners o, search_paths p, search_values v
		where o.signal = 'metric' and o.owner = 'metric' and p.identity = 'v29-metric-desc' and v.identity = 'v29-metric-val'
		union all
		select o.id, p.id, v.id from search_owners o, search_paths p, search_values v
		where o.ref = 'experiment:step:%s' and p.identity = 'v29-step-out' and v.identity = 'v29-step-val';
		update schema_meta set version = 29;`, stepWinNew))
	require.NoError(t, err)
	require.NoError(t, db.Close())

	// Upgrade v29 -> v30.
	var preAnnotationTables int
	preCheckDB := openMigrationDB(t, path)
	require.NoError(t, preCheckDB.QueryRow(`select count(*) from duckdb_tables()
		where schema_name = 'main' and table_name in ('eval_tags', 'eval_notes')`).Scan(&preAnnotationTables))
	require.Zero(t, preAnnotationTables)
	require.NoError(t, preCheckDB.Close())

	upgraded := newFileStore(t, path)
	require.Equal(t, SchemaOK, upgraded.SchemaCompatibility())

	require.NoError(t, upgraded.WithDBRead(func(db *sql.DB) error {
		var version int
		require.NoError(t, db.QueryRow(schema.ReadVersionQuery).Scan(&version))
		require.Equal(t, 30, version)

		var annotationTables int
		require.NoError(t, db.QueryRow(`select count(*) from duckdb_tables()
			where schema_name = 'main' and table_name in ('eval_tags', 'eval_notes')`).Scan(&annotationTables))
		require.Equal(t, 2, annotationTables)

		// Verify split eval_step_rows + eval_step_payloads preserved only winning result steps.
		var rowCount, payloadCount int
		require.NoError(t, db.QueryRow(`select count(*) from eval_step_rows`).Scan(&rowCount))
		require.Equal(t, 3, rowCount, "superseded r-1 step s-old must be omitted")
		require.NoError(t, db.QueryRow(`select count(*) from eval_step_payloads`).Scan(&payloadCount))
		require.Equal(t, 2, payloadCount, "all-null payload step s-2 must not emit a payload row")

		var parentID, turnID sql.NullString
		var cacheTok, reasonTok sql.NullInt64
		require.NoError(t, db.QueryRow(`select parent_step_id, turn_step_id, cache_tokens, reasoning_tokens from eval_step_rows where id = ?::uuid`, stepKeep1).Scan(&parentID, &turnID, &cacheTok, &reasonTok))
		require.Equal(t, "root-0", parentID.String)
		require.False(t, turnID.Valid)
		require.Equal(t, int64(7), cacheTok.Int64)
		require.Equal(t, int64(3), reasonTok.Int64)

		var viewParentID, viewTurnID sql.NullString
		var viewOut string
		require.NoError(t, db.QueryRow(`select parent_step_id, turn_step_id, output::varchar from eval_steps where id = ?::uuid`, stepWinNew).Scan(&viewParentID, &viewTurnID, &viewOut))
		require.False(t, viewParentID.Valid)
		require.False(t, viewTurnID.Valid)
		require.Equal(t, "done", viewOut)

		// Verify non-attribute prose was reclaimed while attributes survived.
		var nonAttrPaths, nonAttrVals, remainingAttrVals int
		require.NoError(t, db.QueryRow(`select count(*) from search_paths where not is_attribute`).Scan(&nonAttrPaths))
		require.Zero(t, nonAttrPaths)
		require.NoError(t, db.QueryRow(`select count(*) from search_values where identity in ('v29-span-val','v29-log-val','v29-metric-val','v29-step-val')`).Scan(&nonAttrVals))
		require.Zero(t, nonAttrVals)
		require.NoError(t, db.QueryRow(`select count(*) from search_values where value = '/api/v1/payment-retry'`).Scan(&remainingAttrVals))
		require.Equal(t, 1, remainingAttrVals)

		// Verify token metadata parity with Go ComputeTokenMeta and valid UTF-8 <= 256 bytes.
		rows, qErr := db.Query(`select token, token_hash, token_len, sig0, sig1, sig2, sig3 from search_tokens`)
		require.NoError(t, qErr)
		defer rows.Close()
		var maxTokenID int64
		require.NoError(t, db.QueryRow(`select max(id) from search_tokens`).Scan(&maxTokenID))
		require.Positive(t, maxTokenID)
		for rows.Next() {
			var got searchindex.TokenMeta
			require.NoError(t, rows.Scan(&got.Token, &got.Hash, &got.Len, &got.Sig0, &got.Sig1, &got.Sig2, &got.Sig3))
			require.LessOrEqual(t, int(got.Len), searchindex.MaxTokenBytes)
			require.True(t, utf8.ValidString(got.Token))
			require.Equal(t, searchindex.ComputeTokenMeta(got.Token), got, "migrated token %q mismatch", got.Token)
		}
		require.NoError(t, rows.Err())

		// Verify zero duplicate postings in search_token_postings.
		var dupTokenPostings int
		require.NoError(t, db.QueryRow(`select count(*) from (select signal, root_id, token_id from search_token_postings group by all having count(*) > 1)`).Scan(&dupTokenPostings))
		require.Zero(t, dupTokenPostings)

		// Verify untargeted trigram, short exact, and UTF-8 search on all migrated signals.
		checkSearch := func(sig, term string, want int) {
			node := &search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: term}}
			var raw json.RawMessage
			var sErr error
			switch sig {
			case "span":
				raw, sErr = spans.SearchTraceSummaries(t.Context(), db, timerange.TimeRange{}, node)
			case "log":
				raw, sErr = logs.Search(t.Context(), db, timerange.TimeRange{}, node)
			case "metric":
				raw, sErr = metrics.SearchSummaries(t.Context(), db, timerange.TimeRange{}, node)
			}
			require.NoError(t, sErr)
			var out []json.RawMessage
			require.NoError(t, json.Unmarshal(raw, &out))
			require.Len(t, out, want, "signal=%s term=%q", sig, term)
		}
		checkSearch("span", "payment", 1)
		checkSearch("span", "paym", 1)
		checkSearch("span", "café", 1)
		checkSearch("span", "雪", 1)
		checkSearch("log", "db", 1)
		checkSearch("log", "d", 0)
		checkSearch("metric", "metricprose", 1)
		checkSearch("metric", "charge", 1)

		var stepHit int
		cte, where, sArgs, bErr := searchindex.BuildSearchSQL(
			&search.QueryNode{Type: "text", Query: &search.Query{FieldOperator: "CONTAINS", Value: "stepwin"}},
			nil, "true", nil, "experiment", "search_record.root_key = e.id::varchar",
		)
		require.NoError(t, bErr)
		require.NoError(t, db.QueryRow(cte+` select count(*) from eval_experiments e where `+where, sArgs...).Scan(&stepHit))
		require.Equal(t, 1, stepHit)
		return nil
	}))

	// New ingestion after migration must continue issuing strictly higher token IDs without collision.
	var prevMaxTokID int64
	require.NoError(t, upgraded.WithDBRead(func(db *sql.DB) error {
		return db.QueryRow(`select max(id) from search_tokens`).Scan(&prevMaxTokID)
	}))
	newLog := plog.NewLogs()
	newLog.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().Body().SetStr("postmigrationword")
	require.NoError(t, upgraded.WithConn(func(conn driver.Conn) error {
		_, ingestErr := logs.IngestReport(t.Context(), conn, redactiontest.SealLogs(t, newLog))
		return ingestErr
	}))
	require.NoError(t, upgraded.WithDBRead(func(db *sql.DB) error {
		var newID int64
		require.NoError(t, db.QueryRow(`select id from search_tokens where token = 'postmigrationword'`).Scan(&newID))
		require.Greater(t, newID, prevMaxTokID)
		return nil
	}))
	require.NoError(t, upgraded.Close())

	// Reopening upgraded DB must succeed without replaying migrations.
	reopened := newFileStore(t, path)
	require.NoError(t, reopened.Close())

	// Schema equivalence check vs fresh v30.
	freshPath := filepath.Join(t.TempDir(), "fresh30.db")
	fresh := newFileStore(t, freshPath)
	require.NoError(t, fresh.Close())
	freshOpen := openMigrationDB(t, freshPath)
	afterOpen := openMigrationDB(t, path)
	for _, query := range []string{
		`select to_json(list(struct_pack(t:=table_name, c:=column_name, ty:=data_type, n:=is_nullable, d:=column_default)
			order by table_name, column_index))::varchar from duckdb_columns() where schema_name = 'main'`,
		`select to_json(list(struct_pack(t:=table_name, ty:=constraint_type, text:=constraint_text)
			order by table_name, constraint_index))::varchar from duckdb_constraints() where schema_name = 'main'`,
		`select to_json(list(struct_pack(v:=view_name, s:=sql) order by view_name))::varchar
			from duckdb_views() where schema_name = 'main' and not internal and view_name not like 'eval_%'`,
		`select to_json(list(sql order by index_name))::varchar from duckdb_indexes() where schema_name = 'main'`,
		`select to_json(list(struct_pack(n:=type_name, l:=logical_type) order by type_name))::varchar
			from duckdb_types() where schema_name = 'main' and not internal`,
	} {
		var expected, actual string
		require.NoError(t, freshOpen.QueryRow(query).Scan(&expected))
		require.NoError(t, afterOpen.QueryRow(query).Scan(&actual))
		require.JSONEq(t, expected, actual)
	}
}

func TestMigration030IntermediateTargetDefersFinalDDLAndRecoversMidReclaim(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v29_multi_hop.db")
	s := newFileStore(t, path)
	td := ptrace.NewTraces()
	sp := td.ResourceSpans().AppendEmpty().ScopeSpans().AppendEmpty().Spans().AppendEmpty()
	sp.SetTraceID(pcommon.TraceID{15: 1})
	sp.SetSpanID(pcommon.SpanID{7: 1})
	sp.SetName("intermediate-span-hit")
	require.NoError(t, s.WithConn(func(conn driver.Conn) error {
		_, ingestErr := spans.IngestReport(t.Context(), conn, redactiontest.SealTraces(t, td))
		return ingestErr
	}))
	require.NoError(t, s.Close())

	// 1. Rewind to v29 and apply a multi-hop chain (v29 -> v30 -> synthetic v31) whose final DDL
	// depends on a table created by v31. Migration 030 must not apply final DDL prematurely.
	db := openMigrationDB(t, path)
	rewindEvalStepsToV29(t, db)
	rewindCatalogueAndTokenIndexToV29(t, db)
	_, err := db.Exec(`
		insert into search_paths (identity, owner, path, kind, key, key_text, attribute_scope, is_attribute)
		values ('v29-span-name', 'span', '["name"]'::json, 'string', 'name', '', 'span', false);
		insert into search_values (identity, kind, value)
		values ('v29-span-val', 'string', 'intermediate-span-hit');
		insert into search_postings
		select o.id, p.id, v.id from search_owners o, search_paths p, search_values v
		where o.signal = 'span' and o.owner = 'span' and p.identity = 'v29-span-name' and v.identity = 'v29-span-val';
		update schema_meta set version = 29;
	`)
	require.NoError(t, err)

	shipped, err := schema.Migrations()
	require.NoError(t, err)
	vNext := schema.Version + 1
	multiChain := append([]schema.Migration{}, shipped...)
	multiChain = append(multiChain, schema.Migration{
		Version: vNext,
		Name:    "031_create_prereq.sql",
		SQL:     `create table mig31_prereq (id integer);`,
	})
	pending, err := schema.Plan(29, vNext, multiChain)
	require.NoError(t, err)
	ddl := append(queries.Types(), queries.Tables()...)
	ddl = append(ddl, queries.Indexes()...)
	ddl = append(ddl, queries.Macros()...)
	ddl = append(ddl, queries.Statement{
		Name: "tables/post_031_view.sql",
		SQL:  `create or replace view post_031_view as select id from mig31_prereq;`,
	})
	require.NoError(t, sqlfunctions.Register(t.Context(), db))
	require.NoError(t, applySchema(t.Context(), db, 29, vNext, pending, ddl))

	var stamped int
	require.NoError(t, db.QueryRow(schema.ReadVersionQuery).Scan(&stamped))
	require.Equal(t, vNext, stamped)

	// 2. Simulate a crash right before the values reclaim stage on a v29->v30 resume.
	// search_tokens / search_token_postings are populated, non-attr search_paths & postings were dropped,
	// orphaned search_values still remain, eval_records.steps still exists, and _mig30_reclaim_started = 'values'.
	_, err = db.Exec(`
		drop view if exists post_031_view;
		drop table if exists mig31_prereq;
		alter table eval_records add column steps struct(id uuid)[];
		insert into search_values (identity, kind, value) values ('v30-orphan-val', 'string', 'should-be-reclaimed');
		create table _mig30_reclaim_started (stage varchar not null);
		insert into _mig30_reclaim_started values ('values');
		update schema_meta set version = 29;
	`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	resumed := newFileStore(t, path)
	require.Equal(t, SchemaOK, resumed.SchemaCompatibility())
	require.NoError(t, resumed.WithDBRead(func(rdb *sql.DB) error {
		var ver, orphans, hasMarker, stepsCol int
		require.NoError(t, rdb.QueryRow(schema.ReadVersionQuery).Scan(&ver))
		require.Equal(t, 30, ver)
		require.NoError(t, rdb.QueryRow(`select count(*) from search_values where identity = 'v30-orphan-val'`).Scan(&orphans))
		require.Zero(t, orphans)
		require.NoError(t, rdb.QueryRow(`select count(*) from duckdb_tables() where table_name = '_mig30_reclaim_started'`).Scan(&hasMarker))
		require.Zero(t, hasMarker)
		require.NoError(t, rdb.QueryRow(`select count(*) from duckdb_columns() where table_name = 'eval_records' and column_name = 'steps'`).Scan(&stepsCol))
		require.Zero(t, stepsCol)

		// Resumed migration must preserve already-populated token postings from Stage 1-4.
		raw, sErr := spans.SearchTraceSummaries(t.Context(), rdb, timerange.TimeRange{}, &search.QueryNode{
			Type:  "text",
			Query: &search.Query{FieldOperator: "CONTAINS", Value: "intermediate-span-hit"},
		})
		require.NoError(t, sErr)
		var hits []json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &hits))
		require.Len(t, hits, 1)
		return nil
	}))
	require.NoError(t, resumed.Close())
}

func TestMigration030PreserveInsertionOrderAndByteBoundedTextBatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v29_order_and_bytes.db")
	s := newFileStore(t, path)
	require.NoError(t, s.Close())

	db := openMigrationDB(t, path)
	defer db.Close()
	rewindEvalStepsToV29(t, db)
	rewindCatalogueAndTokenIndexToV29(t, db)
	_, err := db.Exec(`
		insert into search_values (identity, kind, value) values
			('b-1', 'string', 'alpha_first_value'),
			('b-2', 'string', 'beta_second_value_padding_beyond_thirty_two_bytes'),
			('b-3', 'string', 'gamma_third'),
			('b-4', 'string', 'delta_fourth_value');
		update schema_meta set version = 29;
	`)
	require.NoError(t, err)

	conn, err := db.Conn(t.Context())
	require.NoError(t, err)
	defer conn.Close()

	// Exercise backfillSearchValueTokens030 directly with a tight byte cap (32 B) to verify cursor resumption.
	var seenBatches [][]string
	require.NoError(t, conn.Raw(func(dc any) error {
		return backfillSearchValueTokens030(t.Context(), dc.(driver.Conn), 32, func(batch []string) error {
			cp := append([]string(nil), batch...)
			seenBatches = append(seenBatches, cp)
			return nil
		})
	}))
	var seenFlat []string
	for _, b := range seenBatches {
		seenFlat = append(seenFlat, b...)
	}
	require.Greater(t, len(seenBatches), 1, "byte cap must split values across multiple sub-batches")
	require.Equal(t, []string{
		"alpha_first_value",
		"beta_second_value_padding_beyond_thirty_two_bytes",
		"gamma_third",
		"delta_fourth_value",
	}, seenFlat)

	// Verify preserve_insertion_order stays false through Migration 030 reclamation into vNext and resets afterward.
	shipped, err := schema.Migrations()
	require.NoError(t, err)
	vNext := schema.Version + 1
	multiChain := append([]schema.Migration{}, shipped...)
	multiChain = append(multiChain, schema.Migration{
		Version: vNext,
		Name:    "031_record_insertion_order.sql",
		SQL:     `create table mig31_order as select current_setting('preserve_insertion_order') as val;`,
	})
	pending, err := schema.Plan(29, vNext, multiChain)
	require.NoError(t, err)
	ddl := append(queries.Types(), queries.Tables()...)
	ddl = append(ddl, queries.Indexes()...)
	ddl = append(ddl, queries.Macros()...)
	require.NoError(t, sqlfunctions.Register(t.Context(), db))
	require.NoError(t, applySchema(t.Context(), db, 29, vNext, pending, ddl))

	var duringMig31 bool
	require.NoError(t, db.QueryRow(`select val from mig31_order`).Scan(&duringMig31))
	require.False(t, duringMig31, "preserve_insertion_order must stay false after backfillTokenPostings030 until applySchema finishes")

	var afterApply bool
	require.NoError(t, db.QueryRow(`select current_setting('preserve_insertion_order')`).Scan(&afterApply))
	require.True(t, afterApply, "applySchema must reset preserve_insertion_order after migrations complete")
}

func TestPreTurnStepIDSchema030UpgradesCleanlyThroughNewStore(t *testing.T) {
	ctx := t.Context()

	t.Run("early schema 30 without turn_step_id on eval_step_rows and eval_steps", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "early-v30.db")
		s := newFileStore(t, path)
		require.NoError(t, s.Close())

		const (
			expID    = "11111111-1111-1111-1111-111111111111"
			resID    = "22222222-2222-2222-2222-222222222222"
			caseID   = "33333333-3333-3333-3333-333333333333"
			modelID  = "44444444-4444-4444-4444-444444444401"
			toolID   = "44444444-4444-4444-4444-444444444402"
			subID    = "44444444-4444-4444-4444-444444444403"
			explicit = "44444444-4444-4444-4444-444444444404"
		)

		db := openMigrationDB(t, path)
		_, err := db.Exec(fmt.Sprintf(`
			drop view if exists eval_steps;
			drop table if exists eval_step_rows;

			create table eval_step_rows (
				id uuid not null,
				experiment_id uuid not null,
				result_id uuid not null,
				case_id uuid not null,
				source_step_id varchar,
				parent_step_id varchar,
				ordinal ubigint,
				step_order uinteger not null,
				kind varchar,
				name varchar,
				status varchar,
				error_message varchar,
				observed_timestamp ubigint,
				start_time ubigint,
				end_time ubigint,
				duration ubigint,
				input_tokens ubigint,
				output_tokens ubigint,
				cache_tokens ubigint,
				reasoning_tokens ubigint,
				total_tokens ubigint,
				cost double,
				cost_currency varchar,
				trace_id uuid,
				span_id ubigint
			);

			create or replace view eval_steps as
			select s.experiment_id, s.result_id, s.case_id, s.id,
			       s.source_step_id, s.parent_step_id, s.ordinal, s.step_order,
			       s.kind, s.name, s.status, s.error_message,
			       p.input, p.output,
			       s.observed_timestamp, s.start_time, s.end_time, s.duration,
			       s.input_tokens, s.output_tokens, s.cache_tokens, s.reasoning_tokens,
			       s.total_tokens, s.cost, s.cost_currency, s.trace_id, s.span_id,
			       p.extras
			from eval_step_rows s
			left join eval_step_payloads p
			  on p.experiment_id = s.experiment_id and p.step_id = s.id;

			insert into eval_step_rows (
				id, experiment_id, result_id, case_id, source_step_id, parent_step_id,
				ordinal, step_order, kind, name, status
			) values
				('%s'::uuid, '%s'::uuid, '%s'::uuid, '%s'::uuid, 'm-1', null, 0, 0, 'model', 'gpt-5', 'ok'),
				('%s'::uuid, '%s'::uuid, '%s'::uuid, '%s'::uuid, 't-1', '%s', 1, 1, 'tool', 'bash', 'ok'),
				('%s'::uuid, '%s'::uuid, '%s'::uuid, '%s'::uuid, 't-sub', null, 2, 2, 'tool', 'delegate', 'ok'),
				('%s'::uuid, '%s'::uuid, '%s'::uuid, '%s'::uuid, 't-exp', '%s', 3, 3, 'tool', 'read', 'ok');

			insert into eval_step_payloads (experiment_id, step_id, input, output, extras) values
				('%s'::uuid, '%s'::uuid, '{}'::json::variant, 'ok'::variant, '{"turn_step_id":"%s"}'::json::variant);
		`,
			modelID, expID, resID, caseID,
			toolID, expID, resID, caseID, modelID,
			subID, expID, resID, caseID,
			explicit, expID, resID, caseID, subID,
			expID, explicit, modelID,
		))
		require.NoError(t, err)
		require.NoError(t, db.Close())

		upgraded, err := NewStore(ctx, path, zap.NewNop())
		require.NoError(t, err)
		require.Equal(t, SchemaOK, upgraded.SchemaCompatibility())

		require.NoError(t, upgraded.WithDBRead(func(rdb *sql.DB) error {
			var version int
			require.NoError(t, rdb.QueryRow(schema.ReadVersionQuery).Scan(&version))
			require.Equal(t, schema.Version, version)

			var viewCols int
			require.NoError(t, rdb.QueryRow(`select count(*) from duckdb_columns()
				where schema_name = 'main' and table_name = 'eval_steps' and column_name = 'turn_step_id'`).Scan(&viewCols))
			require.Equal(t, 1, viewCols)

			var toolParent, toolTurn sql.NullString
			require.NoError(t, rdb.QueryRow(`select parent_step_id, turn_step_id from eval_steps where id = ?::uuid`, toolID).Scan(&toolParent, &toolTurn))
			require.False(t, toolParent.Valid, "legacy model parent_step_id should lift to null")
			require.Equal(t, modelID, toolTurn.String)

			var expParent, expTurn sql.NullString
			require.NoError(t, rdb.QueryRow(`select parent_step_id, turn_step_id from eval_steps where id = ?::uuid`, explicit).Scan(&expParent, &expTurn))
			require.Equal(t, subID, expParent.String)
			require.Equal(t, modelID, expTurn.String)
			return nil
		}))
		require.NoError(t, upgraded.Close())

		// Reopening must succeed without errors and match fresh schema column order.
		reopened, err := NewStore(ctx, path, zap.NewNop())
		require.NoError(t, err)
		require.NoError(t, reopened.Close())

		freshPath := filepath.Join(t.TempDir(), "fresh-v30.db")
		fresh, err := NewStore(ctx, freshPath, zap.NewNop())
		require.NoError(t, err)
		require.NoError(t, fresh.Close())

		freshOpen := openMigrationDB(t, freshPath)
		afterOpen := openMigrationDB(t, path)
		const colQuery = `select to_json(list(struct_pack(t:=table_name, c:=column_name, ty:=data_type, n:=is_nullable, d:=column_default)
			order by table_name, column_index))::varchar from duckdb_columns() where schema_name = 'main'`
		var expected, actual string
		require.NoError(t, freshOpen.QueryRow(colQuery).Scan(&expected))
		require.NoError(t, afterOpen.QueryRow(colQuery).Scan(&actual))
		require.JSONEq(t, expected, actual)
	})

	t.Run("mid-reclaim v29 to v30 resume without turn_step_id", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "mid-reclaim-pre-turn.db")
		s := newFileStore(t, path)
		require.NoError(t, s.Close())

		db := openMigrationDB(t, path)
		_, err := db.Exec(`
			drop view if exists eval_steps;
			drop table if exists eval_step_rows;
			create table eval_step_rows (
				id uuid not null,
				experiment_id uuid not null,
				result_id uuid not null,
				case_id uuid not null,
				source_step_id varchar,
				parent_step_id varchar,
				ordinal ubigint,
				step_order uinteger not null,
				kind varchar,
				name varchar,
				status varchar,
				error_message varchar,
				observed_timestamp ubigint,
				start_time ubigint,
				end_time ubigint,
				duration ubigint,
				input_tokens ubigint,
				output_tokens ubigint,
				cache_tokens ubigint,
				reasoning_tokens ubigint,
				total_tokens ubigint,
				cost double,
				cost_currency varchar,
				trace_id uuid,
				span_id ubigint
			);
			create table _mig30_reclaim_started (stage varchar not null);
			insert into _mig30_reclaim_started values ('postings');
			update schema_meta set version = 29;
		`)
		require.NoError(t, err)
		require.NoError(t, db.Close())

		resumed, err := NewStore(ctx, path, zap.NewNop())
		require.NoError(t, err)
		require.Equal(t, SchemaOK, resumed.SchemaCompatibility())
		require.NoError(t, resumed.WithDBRead(func(rdb *sql.DB) error {
			var version, cols int
			require.NoError(t, rdb.QueryRow(schema.ReadVersionQuery).Scan(&version))
			require.Equal(t, schema.Version, version)
			require.NoError(t, rdb.QueryRow(`select count(*) from duckdb_columns()
				where schema_name = 'main' and table_name = 'eval_steps' and column_name = 'turn_step_id'`).Scan(&cols))
			require.Equal(t, 1, cols)
			return nil
		}))
		require.NoError(t, resumed.Close())
	})
}
