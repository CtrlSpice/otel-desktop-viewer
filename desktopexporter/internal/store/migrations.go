package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"path"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/queries"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/schema"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/sqlfunctions"
	"go.uber.org/zap"
)

// initializeSchema runs under schemaInitializationMu before the store is exposed
// to readers or ingestion. Unsupported files are rejected before any DDL.
func initializeSchema(ctx context.Context, db *sql.DB, dbPath string, logger *zap.Logger, target int, migrations []schema.Migration) (SchemaCompatibility, error) {
	// Validate the shipped chain even when creating a fresh database.
	if _, err := schema.Plan(0, target, migrations); err != nil {
		return SchemaOK, fmt.Errorf("%w: %w", ErrStoreInitFailed, err)
	}
	compat, current, err := inspectSchemaVersion(ctx, db, dbPath, logger, target)
	if err != nil {
		return compat, err
	}
	pending, err := schema.Plan(current, target, migrations)
	if err != nil {
		return compat, fmt.Errorf("%w: %w", ErrStoreInitFailed, err)
	}
	// Native functions are connection registrations, not persisted schema objects.
	if err := sqlfunctions.Register(ctx, db); err != nil {
		return compat, fmt.Errorf("%w while registering value functions: %w", ErrStoreInitFailed, err)
	}
	ddl := append(queries.Types(), queries.Tables()...)
	ddl = append(ddl, queries.Indexes()...)
	ddl = append(ddl, queries.Macros()...)
	if err := applySchema(ctx, db, current, target, pending, ddl); err != nil {
		return compat, fmt.Errorf("%w for %s: %w", ErrStoreInitFailed, describePath(dbPath), err)
	}
	if len(pending) != 0 {
		logger.Info("database schema upgraded", zap.String("database", describePath(dbPath)),
			zap.Int("from_version", current), zap.Int("to_version", target))
	}
	return compat, nil
}

// applySchema commits all upgrades, current DDL, and the final stamp together.
// Fresh stores follow the same transaction boundary without replaying history.
func applySchema(ctx context.Context, db *sql.DB, current, target int, pending []schema.Migration, ddl []queries.Statement) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire schema connection: %w", err)
	}
	defer conn.Close()

	if len(pending) > 0 {
		// Bound worker parallelism and insertion-order buffering during
		// schema upgrades so wide streaming unnest migrations fit within
		// low memory caps.
		if _, err := conn.ExecContext(ctx, `set threads = 1`); err != nil {
			return fmt.Errorf("bound migration threads: %w", err)
		}
		defer func() {
			_, _ = conn.ExecContext(context.Background(), `reset threads`)
		}()
		if _, err := conn.ExecContext(ctx, `set preserve_insertion_order = false`); err != nil {
			return fmt.Errorf("disable migration insertion order: %w", err)
		}
		defer func() {
			_, _ = conn.ExecContext(context.Background(), `reset preserve_insertion_order`)
		}()
	}

	return conn.Raw(func(dc any) error {
		rawConn, ok := dc.(driver.Conn)
		if !ok {
			return fmt.Errorf("schema connection does not implement driver.Conn")
		}
		if hasMigration030(pending) {
			if err := ensureArrowExtensionLoaded(ctx, rawConn); err != nil {
				return fmt.Errorf("load arrow bridge for migration 030: %w", err)
			}
			return applyChainWithMigration030(ctx, rawConn, current, target, pending, ddl)
		}
		return ingest.InTransaction(ctx, rawConn, func() error {
			if current > 0 {
				if err := ensureEvalStepTurnColumn030(ctx, rawConn); err != nil {
					return err
				}
			}
			for _, migration := range pending {
				if err := rawExec(ctx, rawConn, migration.SQL); err != nil {
					return fmt.Errorf("migration %s (schema %d to %d): %w", migration.Name, migration.Version-1, migration.Version, err)
				}
			}
			return applyDDLAndStamp(ctx, rawConn, current, target, ddl)
		})
	})
}

func applyDDLAndStamp(ctx context.Context, rawConn driver.Conn, current, target int, ddl []queries.Statement) error {
	for _, stmt := range ddl {
		// Type files are named after their types. Probe instead of swallowing a
		// duplicate CREATE TYPE error, which would abort the transaction.
		if strings.HasPrefix(stmt.Name, "types/") {
			name := strings.TrimSuffix(path.Base(stmt.Name), ".sql")
			exists, err := rawQueryBool(ctx, rawConn, `select exists(select 1 from duckdb_types()
				where database_name = current_database() and schema_name = current_schema() and type_name = ?)`, name)
			if err != nil {
				return fmt.Errorf("inspect type %s: %w", stmt.Name, err)
			}
			if exists {
				continue
			}
		}
		if err := rawExec(ctx, rawConn, stmt.SQL); err != nil {
			return fmt.Errorf("apply DDL %s: %w", stmt.Name, err)
		}
	}
	if current == 0 {
		if err := rawExec(ctx, rawConn, schema.VersionTableQuery); err != nil {
			return fmt.Errorf("create schema metadata: %w", err)
		}
		if err := rawExec(ctx, rawConn, schema.StampVersionQuery, target); err != nil {
			return fmt.Errorf("stamp schema version: %w", err)
		}
	} else if current != target {
		if err := rawExec(ctx, rawConn, `update schema_meta set version = ?`, target); err != nil {
			return fmt.Errorf("update schema version: %w", err)
		}
	}
	return ctx.Err()
}
