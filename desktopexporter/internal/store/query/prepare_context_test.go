package query

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type stubPreparedReadOnlyStatement struct {
	statementType      duckdb.StmtType
	columnNames        []string
	statementTypeCalls int
	columnNameCalls    int
	onColumnName       func(index int)
}

func (s *stubPreparedReadOnlyStatement) StatementType() (duckdb.StmtType, error) {
	s.statementTypeCalls++
	return s.statementType, nil
}

func (s *stubPreparedReadOnlyStatement) ColumnCount() (int, error) {
	return len(s.columnNames), nil
}

func (s *stubPreparedReadOnlyStatement) ColumnName(index int) (string, error) {
	s.columnNameCalls++
	if s.onColumnName != nil {
		s.onColumnName(index)
	}
	return s.columnNames[index], nil
}

func TestReadOnlyColumnNamesChecksContextCancellation(t *testing.T) {
	t.Run("canceled at entry", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		stmt := &stubPreparedReadOnlyStatement{
			statementType: duckdb.STATEMENT_TYPE_SELECT,
			columnNames:   []string{"one"},
		}

		names, err := readOnlyColumnNames(ctx, stmt)

		require.ErrorIs(t, err, context.Canceled)
		assert.Nil(t, names)
		assert.Zero(t, stmt.statementTypeCalls)
	})

	t.Run("canceled mid column loop", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		stmt := &stubPreparedReadOnlyStatement{
			statementType: duckdb.STATEMENT_TYPE_SELECT,
			columnNames:   []string{"one", "two", "three"},
			onColumnName: func(index int) {
				if index == 0 {
					cancel()
				}
			},
		}

		names, err := readOnlyColumnNames(ctx, stmt)

		require.ErrorIs(t, err, context.Canceled)
		assert.Nil(t, names)
		assert.Equal(t, 1, stmt.columnNameCalls)
	})
}

func TestRequireReadOnlyCancellationLeavesConnectionReusable(t *testing.T) {
	viewerStore, err := store.NewStore(context.Background(), "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, viewerStore.Close()) })

	require.NoError(t, viewerStore.WithDBRead(func(db *sql.DB) error {
		conn, err := db.Conn(context.Background())
		require.NoError(t, err)
		defer func() { require.NoError(t, conn.Close()) }()

		statement := "select " + strings.Repeat("1,", 100_000) + "1"
		ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
		defer cancel()
		_, err = requireReadOnly(ctx, conn, statement)
		require.Error(t, err)
		assert.True(t, errors.Is(err, context.DeadlineExceeded), "%v", err)
		assert.NotErrorIs(t, err, ErrReadOnly)

		var value int
		require.NoError(t, conn.QueryRowContext(context.Background(), "select 1").Scan(&value))
		assert.Equal(t, 1, value)
		return nil
	}))
}
