package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/rivo/uniseg"
	"github.com/spf13/cobra"
)

const queryDefaultLimit uint64 = 25

type queryColumn = viewerquery.QueryColumn
type queryResult = viewerquery.QueryResult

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
	return viewerquery.DecodeQueryResult(raw)
}

func isJSONNull(raw json.RawMessage) bool {
	return viewerquery.IsJSONNull(raw)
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
	return viewerquery.FormatTable(result, viewerquery.TableOptions{
		TruncatedFooter: func(shown int) string {
			return fmt.Sprintf("[%d rows shown; more rows available; use --limit to return more]\n", shown)
		},
	})
}

func formatQueryValue(value any) string {
	return viewerquery.FormatQueryValue(value)
}

func escapeQueryDisplay(value string) string {
	return viewerquery.EscapeQueryDisplay(value)
}

func queryDisplayWidth(value string) int {
	return uniseg.StringWidth(value)
}

func hasMultipleSQLStatements(statement string) bool {
	return viewerquery.HasMultipleSQLStatements(statement)
}

func queryErrorHint(statement string, err error) string {
	if err == nil {
		return ""
	}
	msg := viewerquery.DuckDBDiagnosticHeader(err.Error())

	if strings.Contains(msg, "multiple statements") ||
		(strings.Contains(msg, "Expected a single SELECT statement") && viewerquery.HasMultipleSQLStatements(statement)) {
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
	if viewerquery.IsVariantJSONOrMapError(msg) {
		return "Hint: attributes and logs.body are DuckDB VARIANT values, not JSON or MAP. Use otel_value_text(col['key']) or 'otel-desktop-viewer attributes keys'."
	}
	if strings.Contains(msg, "VARIANT") {
		return "Hint: read VARIANT attributes or log bodies with otel_value_text(attributes['key']) or otel_value_text(body) before casting or comparing."
	}
	if viewerquery.IsTimestampMismatchError(statement, msg) {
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
