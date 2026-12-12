// Package query executes read-only SQL against the viewer store.
package query

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/duckdb/duckdb-go/v2"
)

const DefaultLimit uint64 = 25

var ErrReadOnly = errors.New("query must be one read-only SELECT or supported introspection statement")

type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Execute runs one read-only statement and returns the DuckDB-built JSON
// response. The caller owns conn and the enclosing Store.WithDBRead boundary.
func Execute(ctx context.Context, conn *sql.Conn, statement string, limit uint64) (result json.RawMessage, err error) {
	defer func() {
		// DuckDB may return an interrupt without the request's cancellation error.
		if ctxErr := ctx.Err(); err != nil && ctxErr != nil {
			err = errors.Join(ctxErr, err)
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(statement) == "" {
		return nil, fmt.Errorf("empty SQL: %w", ErrReadOnly)
	}
	if _, err := conn.ExecContext(ctx, "begin transaction read only"); err != nil {
		return nil, fmt.Errorf("begin read-only transaction: %w", err)
	}
	transactionOpen := true
	defer func() {
		if transactionOpen {
			if rbErr := rollback(conn, ctx); rbErr != nil {
				err = errors.Join(err, rbErr, discard(conn))
			}
		}
	}()

	// query() uses DuckDB's parser to reject multiple statements without running
	// them. Do this before PrepareContext, which executes every leading statement
	// in a multi-statement string, including transaction control.
	sourceNames, databaseTypes, err := describeQuery(ctx, conn, statement)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, errors.Join(ctxErr, err)
		}
		return nil, fmt.Errorf("%w: %w", err, ErrReadOnly)
	}
	originalNames, err := requireReadOnly(ctx, conn, statement)
	if err != nil {
		return nil, err
	}
	if len(originalNames) != len(databaseTypes) {
		return nil, fmt.Errorf("query metadata changed from %d to %d columns", len(originalNames), len(databaseTypes))
	}
	columns := make([]Column, len(databaseTypes))
	for i := range databaseTypes {
		columns[i] = Column{Name: originalNames[i], Type: databaseTypes[i]}
	}
	columnsJSON, err := json.Marshal(columns)
	if err != nil {
		return nil, fmt.Errorf("encode query columns: %w", err)
	}

	querySQL, args := responseQuery(sourceNames, originalNames, databaseTypes, statement, columnsJSON, limit)
	var raw string
	if err := conn.QueryRowContext(ctx, querySQL, args...).Scan(&raw); err != nil {
		return nil, fmt.Errorf("execute read-only query: %w", err)
	}
	if !json.Valid([]byte(raw)) {
		raw = quoteNonFiniteJSON(raw)
		if !json.Valid([]byte(raw)) {
			return nil, errors.New("DuckDB returned invalid query response JSON")
		}
	}
	result = json.RawMessage(raw)

	if err := rollback(conn, ctx); err != nil {
		transactionOpen = false
		return nil, errors.Join(err, discard(conn))
	}
	transactionOpen = false
	return result, nil
}

func describeQuery(ctx context.Context, conn *sql.Conn, statement string) (names, types []string, err error) {
	literal := "'" + strings.ReplaceAll(statement, "'", "''") + "'"
	rows, err := conn.QueryContext(ctx,
		"select column_name, column_type from (describe select * from query("+literal+"))")
	if err != nil {
		return nil, nil, fmt.Errorf("inspect query result: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var name, databaseType string
		if err := rows.Scan(&name, &databaseType); err != nil {
			return nil, nil, fmt.Errorf("scan query metadata: %w", err)
		}
		names = append(names, name)
		types = append(types, databaseType)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("read query metadata: %w", err)
	}
	return names, types, nil
}

// DuckDB to_json emits bare non-finite numbers inside nested values. Quote only
// those tokens, leaving strings and exact integer/decimal spellings untouched.
func quoteNonFiniteJSON(raw string) string {
	var out strings.Builder
	out.Grow(len(raw))
	for i := 0; i < len(raw); {
		start := i
		if raw[i] == '"' {
			i++
			for i < len(raw) {
				c := raw[i]
				i++
				if c == '\\' && i < len(raw) {
					i++
				} else if c == '"' {
					break
				}
			}
		} else if strings.ContainsRune("{}[]:, \t\r\n", rune(raw[i])) {
			i++
		} else {
			for i < len(raw) && !strings.ContainsRune("{}[]:, \t\r\n\"", rune(raw[i])) {
				i++
			}
			token := raw[start:i]
			if token == "NaN" || token == "Infinity" || token == "-Infinity" {
				out.WriteByte('"')
				out.WriteString(token)
				out.WriteByte('"')
				continue
			}
		}
		out.WriteString(raw[start:i])
	}
	return out.String()
}

func isTraceIDColumn(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "trace_id", "linked_trace_id", "traceid", "linkedtraceid":
		return true
	default:
		return false
	}
}

func responseQuery(sourceNames, originalNames, databaseTypes []string, statement string, columnsJSON []byte, limit uint64) (string, []any) {
	values := make([]string, len(sourceNames))
	for i, name := range sourceNames {
		quoted := `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
		values[i] = "to_json(" + quoted + ")"
		if databaseTypes[i] == "FLOAT" || databaseTypes[i] == "DOUBLE" {
			values[i] = "otlp_double_json(" + quoted + ")"
		} else if databaseTypes[i] == "UUID" && (isTraceIDColumn(originalNames[i]) || isTraceIDColumn(name)) {
			// Render OTel trace ID UUID columns as 32-char wire hex instead of hyphenated UUIDs.
			values[i] = "to_json(trace_id_wire(" + quoted + "))"
		}
	}
	rowJSON := "json_array(" + strings.Join(values, ", ") + ")"
	limited := "select " + rowJSON + " as row_json, row_number() over () as row_number from query(?)"
	rowsJSON := "coalesce(to_json(list(row_json order by row_number)), json('[]'))"
	truncated := "false"
	args := []any{string(columnsJSON)}
	if limit < math.MaxUint64 {
		limited += " limit ?"
		rowsJSON = "coalesce(to_json(list(row_json order by row_number) filter (where row_number <= ?)), json('[]'))"
		truncated = "count(*) > ?"
		args = append(args, limit, limit, statement, limit+1)
	} else {
		args = append(args, statement)
	}
	querySQL := "select cast(json_object(" +
		"'columns', ?::json, " +
		"'rows', " + rowsJSON + ", " +
		"'truncated', " + truncated +
		") as varchar) from (" + limited + ") as limited"
	return querySQL, args
}

func requireReadOnly(ctx context.Context, conn *sql.Conn, statement string) ([]string, error) {
	var names []string
	err := conn.Raw(func(raw any) (returnErr error) {
		duckConn, ok := raw.(*duckdb.Conn)
		if !ok {
			return fmt.Errorf("unexpected database driver %T", raw)
		}
		prepared, err := duckConn.PrepareContext(ctx, statement)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return errors.Join(ctxErr, err)
			}
			return fmt.Errorf("parse one SQL statement: %w: %w", err, ErrReadOnly)
		}
		duckStatement, ok := prepared.(*duckdb.Stmt)
		if !ok {
			_ = prepared.Close()
			return fmt.Errorf("unexpected prepared statement %T", prepared)
		}
		defer func() { returnErr = errors.Join(returnErr, duckStatement.Close()) }()
		extractedNames, err := readOnlyColumnNames(ctx, duckStatement)
		if err != nil {
			return err
		}
		names = extractedNames
		return nil
	})
	return names, err
}

type preparedReadOnlyStatement interface {
	StatementType() (duckdb.StmtType, error)
	ColumnCount() (int, error)
	ColumnName(int) (string, error)
}

func readOnlyColumnNames(ctx context.Context, stmt preparedReadOnlyStatement) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	statementType, err := stmt.StatementType()
	if err != nil {
		return nil, err
	}
	if statementType != duckdb.STATEMENT_TYPE_SELECT {
		return nil, fmt.Errorf("DuckDB statement type %d is not read-only: %w", statementType, ErrReadOnly)
	}
	columnCount, err := stmt.ColumnCount()
	if err != nil {
		return nil, err
	}
	names := make([]string, columnCount)
	for i := range columnCount {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		names[i], err = stmt.ColumnName(i)
		if err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return names, nil
}

func rollback(conn *sql.Conn, requestCtx context.Context) error {
	_, err := conn.ExecContext(context.WithoutCancel(requestCtx), "rollback")
	if err != nil {
		return fmt.Errorf("rollback read-only transaction: %w", err)
	}
	return nil
}

func discard(conn *sql.Conn) error {
	return conn.Raw(func(any) error { return driver.ErrBadConn })
}
