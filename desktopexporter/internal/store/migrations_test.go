package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/queries"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/schema"
	"github.com/stretchr/testify/require"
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
		schema.Migration{Version: v1, Name: "029_copy.sql", SQL: `create table migration_samples as
			select span_id, name, attributes from spans`},
		schema.Migration{Version: v2, Name: "030_label.sql", SQL: `alter table migration_samples rename name to label;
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
	for _, table := range []string{"spans", "logs", "metric_records"} {
		var snapshot string
		require.NoError(t, db.QueryRow(`select to_json(list(row_json order by row_json))::varchar from
			(select to_json(t)::varchar row_json from `+table+` t)`).Scan(&snapshot))
		snapshots = append(snapshots, snapshot)
	}
	return snapshots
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
	// all ten legacy Evals cache tables, both legacy indexes, a synthetic
	// viewer.eval.import.v1 wrapper log referenced by eval_evidence, and experiment search postings.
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
	secondOpen := newFileStore(t, path)
	require.NoError(t, secondOpen.Close())

	fresh := newFileStore(t, filepath.Join(t.TempDir(), "fresh.db"))
	t.Cleanup(func() { require.NoError(t, fresh.Close()) })
	afterOpen := openMigrationDB(t, path)
	for _, query := range []string{
		`select to_json(list(struct_pack(t:=table_name, c:=column_name, ty:=data_type, n:=is_nullable, d:=column_default)
			order by table_name, column_index))::varchar from duckdb_columns() where schema_name = 'main'`,
		`select to_json(list(struct_pack(v:=view_name, s:=sql) order by view_name))::varchar
			from duckdb_views() where schema_name = 'main' and not internal`,
		`select to_json(list(sql order by index_name))::varchar from duckdb_indexes() where schema_name = 'main'`,
		`select to_json(list(struct_pack(n:=type_name, l:=logical_type) order by type_name))::varchar
			from duckdb_types() where schema_name = 'main' and not internal`,
	} {
		var expected, actual string
		require.NoError(t, fresh.db.QueryRow(query).Scan(&expected))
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
				require.ErrorContains(t, err, "030_label.sql")
				require.ErrorIs(t, err, ErrStoreInitFailed)
			} else if failure == "current DDL" {
				pending, planErr := schema.Plan(schema.Version, target, chain)
				require.NoError(t, planErr)
				err = applySchema(context.Background(), db, schema.Version, target, pending,
					[]queries.Statement{{Name: "broken.sql", SQL: "select * from missing_ddl_input"}})
				require.ErrorContains(t, err, "broken.sql")
			} else {
				_, err = db.Exec(`drop table schema_meta;
					create table schema_meta(version integer check(version = 28));
					insert into schema_meta values (28)`)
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
				_, err = db.Exec(`drop table schema_meta; create table schema_meta(version integer);
					insert into schema_meta values (28)`)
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
