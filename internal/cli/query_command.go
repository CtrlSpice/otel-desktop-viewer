package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/rivo/uniseg"
	"github.com/spf13/cobra"
)

const queryDefaultLimit uint64 = 25

type queryColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type queryResult struct {
	Columns   []queryColumn `json:"columns"`
	Rows      [][]any       `json:"rows"`
	Truncated bool          `json:"truncated"`
}

type queryRPCRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      int            `json:"id"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

type queryRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *queryRPCError  `json:"error"`
}

type queryRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func decodeQueryResult(raw json.RawMessage) (queryResult, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return queryResult{}, err
	}
	if fields == nil {
		return queryResult{}, errors.New("result must be an object")
	}

	columnsRaw, ok := fields["columns"]
	if !ok {
		return queryResult{}, errors.New("missing columns")
	}
	var columnValues []json.RawMessage
	if isJSONNull(columnsRaw) {
		return queryResult{}, errors.New("columns must be an array")
	}
	if err := json.Unmarshal(columnsRaw, &columnValues); err != nil {
		return queryResult{}, fmt.Errorf("decode columns: %w", err)
	}
	columns := make([]queryColumn, len(columnValues))
	for i, rawColumn := range columnValues {
		var columnFields map[string]json.RawMessage
		if err := json.Unmarshal(rawColumn, &columnFields); err != nil || columnFields == nil {
			return queryResult{}, fmt.Errorf("decode columns[%d]: must be an object", i)
		}
		name, nameOK := columnFields["name"]
		columnType, typeOK := columnFields["type"]
		if !nameOK || !typeOK {
			return queryResult{}, fmt.Errorf("decode columns[%d]: missing name or type", i)
		}
		if isJSONNull(name) || isJSONNull(columnType) {
			return queryResult{}, fmt.Errorf("decode columns[%d]: name and type must be strings", i)
		}
		if err := json.Unmarshal(name, &columns[i].Name); err != nil {
			return queryResult{}, fmt.Errorf("decode columns[%d].name: %w", i, err)
		}
		if err := json.Unmarshal(columnType, &columns[i].Type); err != nil {
			return queryResult{}, fmt.Errorf("decode columns[%d].type: %w", i, err)
		}
	}

	rowsRaw, ok := fields["rows"]
	if !ok {
		return queryResult{}, errors.New("missing rows")
	}
	var rowValues []json.RawMessage
	if isJSONNull(rowsRaw) {
		return queryResult{}, errors.New("rows must be an array")
	}
	if err := json.Unmarshal(rowsRaw, &rowValues); err != nil {
		return queryResult{}, fmt.Errorf("decode rows: %w", err)
	}
	rows := make([][]any, len(rowValues))
	for i, rawRow := range rowValues {
		if isJSONNull(rawRow) {
			return queryResult{}, fmt.Errorf("decode rows[%d]: must be an array", i)
		}
		decoder := json.NewDecoder(bytes.NewReader(rawRow))
		decoder.UseNumber()
		if err := decoder.Decode(&rows[i]); err != nil {
			return queryResult{}, fmt.Errorf("decode rows[%d]: %w", i, err)
		}
		if len(rows[i]) != len(columns) {
			return queryResult{}, fmt.Errorf("decode rows[%d]: got %d values for %d columns", i, len(rows[i]), len(columns))
		}
	}

	truncatedRaw, ok := fields["truncated"]
	if !ok {
		return queryResult{}, errors.New("missing truncated")
	}
	var truncated bool
	if isJSONNull(truncatedRaw) {
		return queryResult{}, errors.New("truncated must be a boolean")
	}
	if err := json.Unmarshal(truncatedRaw, &truncated); err != nil {
		return queryResult{}, fmt.Errorf("decode truncated: %w", err)
	}

	return queryResult{Columns: columns, Rows: rows, Truncated: truncated}, nil
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func newQueryCommand(client *http.Client) *cobra.Command {
	var endpoint string
	var limit uint64
	var jsonOutput bool

	cmd := &cobra.Command{
		Use:   "query <sql>",
		Short: "🦆 Run SQL against a running viewer",
		Long: "🦆 Run one read-only DuckDB query against the existing viewer process. " +
			"Timestamps are ubigint nanoseconds (use epoch_ns(timestamptz '...')::ubigint), and VARIANT columns like attributes or log bodies decode with otel_value_text(col). " +
			"Results use aligned columns by default, or pass --json for JSON. " +
			"Evals views: eval_experiments, eval_cases, eval_results, eval_grades, eval_steps (inspect with query 'describe eval_cases').",
		Example: "  otel-desktop-viewer query 'show tables'\n" +
			"  otel-desktop-viewer query 'describe spans'\n" +
			"  otel-desktop-viewer query \"select service_name, count(*) from spans where start_time >= epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint group by service_name\" --limit 50\n" +
			"  otel-desktop-viewer query \"select otel_value_text(body) from logs where otel_value_text(attributes['http.method']) = 'GET'\" --json\n" +
			"  otel-desktop-viewer query 'describe eval_cases'\n" +
			"  otel-desktop-viewer query \"select evaluation, model, count(*) from eval_experiments group by evaluation, model\"",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			raw, result, err := requestQuery(cmd.Context(), client, resolveCommandEndpoint(cmd, endpoint), args[0], limit)
			if err != nil {
				if hint := queryErrorHint(args[0], err); hint != "" {
					return fmt.Errorf("%w\n%s", err, hint)
				}
				return err
			}
			if jsonOutput {
				if _, err := cmd.OutOrStdout().Write(raw); err != nil {
					return err
				}
				if _, err = io.WriteString(cmd.OutOrStdout(), "\n"); err != nil {
					return err
				}
				maybeWriteTruncationNote(cmd, len(result.Rows), result.Truncated)
				return nil
			}
			if _, err = io.WriteString(cmd.OutOrStdout(), formatQueryColumns(result)); err != nil {
				return err
			}
			maybeWriteTruncationNote(cmd, len(result.Rows), result.Truncated)
			return nil
		},
	}
	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Running viewer HTTP endpoint")
	cmd.Flags().Uint64Var(&limit, "limit", queryDefaultLimit, "Maximum rows to return")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit the JSON result instead of columns")
	return cmd
}

func requestQuery(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	statement string,
	limit uint64,
) (json.RawMessage, queryResult, error) {
	raw, err := requestViewerRPC(ctx, client, endpoint, "query", map[string]any{"sql": statement, "limit": limit})
	if err != nil {
		return nil, queryResult{}, err
	}
	result, err := decodeQueryResult(raw)
	if err != nil {
		return nil, queryResult{}, fmt.Errorf("decode query result: %w", err)
	}
	return raw, result, nil
}

func formatQueryColumns(result queryResult) string {
	if len(result.Columns) == 0 {
		return ""
	}

	widths := make([]int, len(result.Columns))
	headers := make([]string, len(result.Columns))
	for i, column := range result.Columns {
		headers[i] = escapeQueryDisplay(column.Name)
		widths[i] = queryDisplayWidth(headers[i])
	}

	rows := make([][]string, len(result.Rows))
	for rowIndex, row := range result.Rows {
		rows[rowIndex] = make([]string, len(result.Columns))
		for columnIndex := range result.Columns {
			value := "NULL"
			if columnIndex < len(row) && row[columnIndex] != nil {
				value = formatQueryValue(row[columnIndex])
			}
			value = escapeQueryDisplay(value)
			rows[rowIndex][columnIndex] = value
			widths[columnIndex] = max(widths[columnIndex], queryDisplayWidth(value))
		}
	}

	var output strings.Builder
	writeLine := func(values []string) {
		for i, value := range values {
			if i > 0 {
				output.WriteString("  ")
			}
			output.WriteString(value)
			output.WriteString(strings.Repeat(" ", widths[i]-queryDisplayWidth(value)))
		}
		output.WriteByte('\n')
	}
	writeLine(headers)
	underlines := make([]string, len(widths))
	for i, width := range widths {
		underlines[i] = strings.Repeat("-", width)
	}
	writeLine(underlines)
	for _, row := range rows {
		writeLine(row)
	}
	if result.Truncated {
		fmt.Fprintf(&output, "[%d rows shown; more rows available; use --limit to return more]\n", len(result.Rows))
	}
	return output.String()
}

func formatQueryValue(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case bool:
		return strconv.FormatBool(value)
	case json.Number:
		return value.String()
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return fmt.Sprint(value)
		}
		return string(encoded)
	}
}

func escapeQueryDisplay(value string) string {
	var escaped strings.Builder
	for _, r := range value {
		switch r {
		case '\n':
			escaped.WriteString(`\n`)
		case '\r':
			escaped.WriteString(`\r`)
		case '\t':
			escaped.WriteString(`\t`)
		case '\x1b':
			escaped.WriteString(`\u001b`)
		default:
			if unicode.IsControl(r) {
				fmt.Fprintf(&escaped, `\u%04x`, r)
			} else {
				escaped.WriteRune(r)
			}
		}
	}
	return escaped.String()
}

func queryDisplayWidth(value string) int {
	return uniseg.StringWidth(value)
}

func queryErrorHint(statement string, err error) string {
	if err == nil {
		return ""
	}
	msg := duckDBDiagnosticHeader(err.Error())

	if strings.Contains(msg, "multiple statements") ||
		(strings.Contains(msg, "Expected a single SELECT statement") && hasMultipleSQLStatements(statement)) {
		return "Hint: query runs one SELECT, SHOW, or DESCRIBE per call. Run each statement separately."
	}
	if strings.Contains(strings.ToLower(statement), "within group") || strings.Contains(msg, "WITHIN GROUP") {
		return "Hint: DuckDB uses quantile_cont(expr, 0.95) instead of WITHIN GROUP (do not use approx_quantile for exact quantiles)."
	}
	if strings.Contains(msg, "Catalog Error:") && strings.Contains(msg, "Table") {
		return "Hint: tables are spans, logs, metrics, metric_series, metric_datapoints, exemplars, events, links, eval_experiments, eval_cases, eval_results, eval_grades, eval_steps, eval_tags, eval_notes."
	}
	if strings.Contains(msg, "Catalog Error:") && strings.Contains(msg, "Scalar Function") {
		if strings.Contains(msg, "parent_span_id_wire") {
			return "Hint: use span_id_wire(parent_span_id) for 16-hex span IDs."
		}
		if strings.Contains(msg, "date_bin") {
			return "Hint: DuckDB uses time_bucket(interval '5 minutes', ts) instead of date_bin."
		}
		if strings.Contains(msg, "otel_value_int") {
			return "Hint: use try_cast(otel_value_text(col) as bigint) instead of otel_value_int."
		}
	}
	if isVariantJSONOrMapError(msg) {
		return "Hint: attributes and logs.body are DuckDB VARIANT values, not JSON or MAP. Use otel_value_text(col['key']) or 'otel-desktop-viewer attributes keys'."
	}
	if strings.Contains(msg, "VARIANT") {
		return "Hint: read VARIANT attributes or log bodies with otel_value_text(attributes['key']) or otel_value_text(body) before casting or comparing."
	}
	if isTimestampMismatchError(statement, msg) {
		return "Hint: timestamps are ubigint nanoseconds. Use epoch_ns(timestamptz '2026-10-02T08:00:00Z')::ubigint."
	}
	if strings.Contains(msg, "Conversion Error:") && strings.Contains(msg, "Could not convert string") &&
		(!strings.Contains(msg, "to UINT64") || strings.Contains(strings.ToLower(statement), "otel_value_text")) {
		return "Hint: use try_cast(otel_value_text(col) as double) or bigint so empty or non-numeric values return null instead of failing."
	}
	if strings.Contains(msg, "Binder Error:") && strings.Contains(msg, "service_name") && strings.Contains(strings.ToLower(statement), "metric_series") {
		return "Hint: metric_series has no service_name column. Join metrics m on m.id = metric_series.metric_id."
	}
	if strings.Contains(msg, "Binder Error:") &&
		(strings.Contains(msg, "not found") || strings.Contains(msg, "does not have a column")) {
		return `Hint: run 'otel-desktop-viewer query "describe <table>"' for exact columns (spans use end_time - start_time).`
	}
	return ""
}

func isVariantJSONOrMapError(msg string) bool {
	if strings.Contains(msg, "Malformed JSON") {
		return true
	}
	if (strings.Contains(msg, "Function") || strings.Contains(msg, "Scalar Function") || strings.Contains(msg, "No function matches")) &&
		(strings.Contains(msg, "json_keys") || strings.Contains(msg, "json_extract") || strings.Contains(msg, "map_keys")) {
		return true
	}
	return strings.Contains(msg, "VARIANT") && (strings.Contains(msg, "UNNEST") || strings.Contains(msg, "unnest"))
}

func duckDBDiagnosticHeader(errMsg string) string {
	header, _, _ := strings.Cut(errMsg, "\nLINE ")
	return header
}

func hasMultipleSQLStatements(statement string) bool {
	sawSemicolon := false
	blockCommentDepth := 0
	for i := 0; i < len(statement); i++ {
		ch := statement[i]
		if blockCommentDepth > 0 {
			if ch == '/' && i+1 < len(statement) && statement[i+1] == '*' {
				blockCommentDepth++
				i++
			} else if ch == '*' && i+1 < len(statement) && statement[i+1] == '/' {
				blockCommentDepth--
				i++
			}
			continue
		}
		if ch == '-' && i+1 < len(statement) && statement[i+1] == '-' {
			for i+1 < len(statement) && statement[i+1] != '\n' {
				i++
			}
			continue
		}
		if ch == '/' && i+1 < len(statement) && statement[i+1] == '*' {
			blockCommentDepth++
			i++
			continue
		}
		if ch == '\'' || ch == '"' {
			quote := ch
			for i++; i < len(statement); i++ {
				if statement[i] == quote {
					if i+1 < len(statement) && statement[i+1] == quote {
						i++
						continue
					}
					break
				}
			}
			if sawSemicolon {
				return true
			}
			continue
		}
		if ch == ';' {
			sawSemicolon = true
			continue
		}
		if sawSemicolon && !unicode.IsSpace(rune(ch)) {
			return true
		}
	}
	return false
}

func isTimestampMismatchError(statement, msg string) bool {
	if strings.Contains(msg, "epoch_ns(") {
		return true
	}
	if strings.Contains(msg, "Epoch seconds out of range for TIMESTAMP") {
		return true
	}
	if strings.Contains(msg, "UBIGINT") &&
		(strings.Contains(msg, "TIMESTAMP") || strings.Contains(msg, "DATE") || strings.Contains(msg, "INTERVAL")) {
		return true
	}
	if strings.Contains(msg, "Conversion Error:") && strings.Contains(msg, "to UINT64") {
		return mentionsTimestampColumn(statement) || containsTimestampLiteral(msg)
	}
	return false
}

func mentionsTimestampColumn(statement string) bool {
	lower := strings.ToLower(statement)
	for _, col := range []string{"start_time", "end_time", "timestamp", "observed_timestamp"} {
		if strings.Contains(lower, col) {
			return true
		}
	}
	return false
}

func containsTimestampLiteral(msg string) bool {
	const prefix = "Could not convert string '"
	_, rest, ok := strings.Cut(msg, prefix)
	if !ok {
		return false
	}
	literal, _, ok := strings.Cut(rest, "'")
	if !ok || len(literal) < 10 {
		return false
	}
	return literal[4] == '-' && literal[7] == '-' &&
		literal[0] >= '0' && literal[0] <= '9' &&
		literal[1] >= '0' && literal[1] <= '9' &&
		literal[2] >= '0' && literal[2] <= '9' &&
		literal[3] >= '0' && literal[3] <= '9'
}
