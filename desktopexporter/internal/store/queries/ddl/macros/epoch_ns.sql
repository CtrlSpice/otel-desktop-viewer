-- Accept plain ISO-8601 / RFC3339 strings alongside all built-in DuckDB
-- epoch_ns overloads so epoch_ns('2026-10-19T18:00:00Z') works cleanly
-- without requiring a timestamptz cast.
create or replace macro epoch_ns(x varchar) as (
	system.main.epoch_ns(cast(x as timestamptz))
), (x timestamptz) as (
	system.main.epoch_ns(x)
), (x timestamp) as (
	system.main.epoch_ns(x)
), (x timestamp_ns) as (
	system.main.epoch_ns(x)
), (x date) as (
	system.main.epoch_ns(x)
), (x interval) as (
	system.main.epoch_ns(x)
), (x time) as (
	system.main.epoch_ns(x)
), (x time_ns) as (
	system.main.epoch_ns(x)
), (x timetz) as (
	system.main.epoch_ns(x)
)
