# Schema migrations

Schema 27 (release 0.7.0) is the baseline. Schema 28 (`028_evals_store_reset.sql`) is the first migration step.

Migrations are release-synced rather than bumped per pull request. Migrations
that shipped in a release tag are immutable (`028` and `029` shipped in
`v0.9.1`; `030`, `030_token_search_and_flat_eval_steps.sql`, shipped in
`v0.10.0`). There is currently no open release migration. The next schema change
must bump `schema.Version` to `31`, update the current DDL, and add `031_*.sql`
here. Subsequent unreleased schema changes targeting that release fold into that
single open release migration until tagged. Keep the sequence contiguous.

Standard migrations run before current DDL, in one DuckDB transaction covering all
pending steps, DDL, and the version stamp. Schema 30 runs in bounded,
checkpointed, resumable stage transactions without resetting or losing existing
data. Use SQL supported inside a DuckDB transaction. Do not include transaction
commands or change `schema_meta`. The runner owns both. Preserve existing
telemetry and rebuild any affected derived data. SQL must be self-contained and
must not rely on current macro definitions to transform older data.

Add populated predecessor fixtures and tests for data preservation, equivalence
to fresh DDL, reopening without replay, and rollback on failure. Fresh databases
use current DDL directly, so keep it consistent with the migration result.
