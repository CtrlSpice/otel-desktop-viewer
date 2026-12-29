# Database upgrades

Current schema is version 30. Schema 27 (shipped in 0.7.0) is the oldest
schema supported by automatic upgrades, starting with `028_evals_store_reset.sql`.

## Open a database

Before accepting telemetry, the store checks `schema_meta`:

- New databases are created at the current version.
- Current-version databases open normally.
- Supported older databases run each missing migration in order.
- Pre-27, newer, malformed or unversioned telemetry databases are rejected before
  application schema changes.

Standard migrations, current schema definitions and the version stamp commit in
one DuckDB transaction, whereas schema 30 runs in bounded, checkpointed,
resumable stages without resetting or losing existing data. Failure stops
startup with the database path and failing step, rolling back any active
transaction and resuming schema 30 from the last completed checkpoint when
restarted. Fresh-database creation is transactional too. The viewer never resets
a database automatically.

For a newer database, upgrade the viewer. For a pre-0.7.0 database, use its
original viewer or choose a new `--db` path and reload source data. Malformed
metadata requires a known-good backup or a new database. Downgrades are unsupported.

The application schema version is separate from the DuckDB engine version,
currently 2.0.1. SQL migrations require DuckDB to open the file, so they cannot
convert an unreadable engine file format. All viewer builds share the schema
and migration chain.

## Release-synced migrations

Migrations follow releases rather than intermediate pull requests:

1. Migrations that shipped in a release tag are immutable (`028` and `029`
   shipped in `v0.9.1`; `030`, `030_token_search_and_flat_eval_steps.sql`,
   shipped in `v0.10.0`).
2. There is currently no open release migration. The next schema change must
   bump `schema.Version` to `31`, update
   [`queries/ddl`](../desktopexporter/internal/store/queries/ddl/) including
   `_order` manifests, and add `031_*.sql` under
   [`schema/migrations`](../desktopexporter/internal/store/schema/migrations/).
3. Subsequent unreleased schema changes targeting that release fold into that
   single open release migration (`031_*.sql`) and the current definitions in
   [`queries/ddl`](../desktopexporter/internal/store/queries/ddl/) until that
   release is tagged.
4. Test populated upgrades, data preservation, equivalence with a fresh schema,
   reopening without replay, and rollback.

Each step must preserve existing data and rebuild affected derived data.
Use self-contained SQL that does not depend on current macro definitions.
The runner owns the transaction and version stamp, so migration SQL must not
contain transaction commands or write `schema_meta`.

The runner checks for a complete, ordered, nonempty chain before changing any
database. Its tests use synthetic steps to cover multiple upgrades and failures
during migration, current schema creation and version stamping.
