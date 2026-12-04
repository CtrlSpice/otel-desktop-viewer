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
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/queries"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/schema"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/stats"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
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
		schema.Migration{Version: v1, Name: "030_copy.sql", SQL: `create table migration_samples as
			select span_id, name, attributes from spans`},
		schema.Migration{Version: v2, Name: "031_label.sql", SQL: `alter table migration_samples rename name to label;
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
		insert into search_paths (identity, owner, path, kind, key, key_text, attribute_scope, is_attribute)
			values ('user-log-path', 'log', '["body"]'::json, 'string', 'body', '', 'log', false);
		insert into search_values (identity, kind, value)
			values ('user-log-val', 'string', 'user-otlp-token');
		insert into search_postings (owner_id, path_id, value_id)
			select o.id, p.id, v.id
			from search_owners o, search_paths p, search_values v
			where o.ref = 'log:log:77777777-7777-7777-7777-777777777777'
			  and p.identity = 'user-log-path'
			  and v.identity = 'user-log-val';
	`)
	require.NoError(t, err)
	before := telemetrySnapshot(t, db)

	// Rewind the populated database to the schema 27 baseline shape, including
	// all ten legacy Evals cache tables, both legacy indexes, nested metric_records, a synthetic
	// viewer.eval.import.v1 wrapper log referenced by eval_evidence, and experiment search postings.
	rewindMetricsToV28(t, db)
	_, err = db.Exec(`
		drop view if exists eval_steps;
		drop view if exists eval_grades;
		drop view if exists eval_results;
		drop view if exists eval_cases;
		drop view if exists eval_experiments;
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
	var userLogs, userOwners, userServices, userValues int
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
	require.Equal(t, 1, userValues)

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
				require.ErrorContains(t, err, "031_label.sql")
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
		return metrics.Ingest(context.Background(), conn, batch)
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

	// Rewind to schema 28 (nested metric_records.datapoints, exemplars view, no metric_points).
	db := openMigrationDB(t, path)
	beforeSnapshot := telemetrySnapshot(t, db)
	rewindMetricsToV28(t, db)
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
