package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

type statsPayload struct {
	Storage    *statsStorage    `json:"storage"`
	Traces     *statsTraces     `json:"traces"`
	Logs       *statsLogs       `json:"logs"`
	Metrics    *statsMetrics    `json:"metrics"`
	Evals      *statsEvals      `json:"evals"`
	Rejections []statsRejection `json:"rejections"`
}

type statsStorage struct {
	SizeBytes    uint64 `json:"sizeBytes"`
	MaxSizeBytes uint64 `json:"maxSizeBytes"`
}

type statsTraces struct {
	TraceCount   uint64  `json:"traceCount"`
	SpanCount    uint64  `json:"spanCount"`
	ServiceCount uint64  `json:"serviceCount"`
	ErrorCount   uint64  `json:"errorCount"`
	LastReceived *string `json:"lastReceived"`
}

type statsLogs struct {
	LogCount     uint64  `json:"logCount"`
	ErrorCount   uint64  `json:"errorCount"`
	LastReceived *string `json:"lastReceived"`
}

type statsMetrics struct {
	MetricCount    uint64  `json:"metricCount"`
	DataPointCount uint64  `json:"dataPointCount"`
	LastReceived   *string `json:"lastReceived"`
}

type statsEvals struct {
	RunCount     *uint64 `json:"runCount"`
	CaseCount    *uint64 `json:"caseCount"`
	ResultCount  *uint64 `json:"resultCount"`
	ErrorCount   *uint64 `json:"errorCount"`
	LastReceived *string `json:"lastReceived"`
}

type statsRejection struct {
	Signal      string            `json:"signal"`
	Kind        string            `json:"kind"`
	Occurrences uint64            `json:"occurrences"`
	Samples     []json.RawMessage `json:"samples"`
	FirstSeen   *string           `json:"firstSeen"`
	LastSeen    *string           `json:"lastSeen"`
}

func newStatsCommand(client *http.Client) *cobra.Command {
	var endpoint string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "stats",
		Short: "📊 Inspect stored record counts and latest timestamps",
		Long: "📊 Inspect stored record counts, storage usage, latest timestamps, and ingestion rejections in a running viewer. " +
			"Use lastReceivedUTC with --start or --end, or pass --anchor latest to search commands.",
		Example: "  otel-desktop-viewer stats\n" +
			"  otel-desktop-viewer stats --endpoint http://localhost:8000 --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			raw, err := requestViewerRPCWithParams(cmd.Context(), client, resolveCommandEndpoint(cmd, endpoint), "getStats", []any{})
			if err != nil {
				return err
			}
			if jsonOutput {
				trimmed := bytes.TrimSpace(raw)
				if _, err := cmd.OutOrStdout().Write(trimmed); err != nil {
					return err
				}
				_, err = io.WriteString(cmd.OutOrStdout(), "\n")
				return err
			}
			payload, err := decodeStatsPayload(raw)
			if err != nil {
				return fmt.Errorf("decode viewer getStats result: %w", err)
			}
			formatted, err := formatStatsOutput(payload)
			if err != nil {
				return fmt.Errorf("decode viewer getStats result: %w", err)
			}
			_, err = io.WriteString(cmd.OutOrStdout(), formatted)
			return err
		},
	}
	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Running viewer HTTP endpoint")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "Emit the stats response as JSON instead of columns")
	return cmd
}

func fetchStatsPayload(ctx context.Context, client *http.Client, endpoint string) (statsPayload, error) {
	raw, err := requestViewerRPCWithParams(ctx, client, endpoint, "getStats", []any{})
	if err != nil {
		return statsPayload{}, err
	}
	payload, err := decodeStatsPayload(raw)
	if err != nil {
		return statsPayload{}, fmt.Errorf("decode viewer getStats result: %w", err)
	}
	return payload, nil
}

func decodeStatsPayload(raw json.RawMessage) (statsPayload, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return statsPayload{}, fmt.Errorf("expected stats JSON object")
	}
	var payload statsPayload
	if err := decodeExactJSON(trimmed, &payload); err != nil {
		return statsPayload{}, err
	}
	if payload.Storage == nil || payload.Traces == nil || payload.Logs == nil || payload.Metrics == nil {
		return statsPayload{}, fmt.Errorf("missing required storage or signal stats")
	}
	return payload, nil
}

func parseOptionalUint64String(value *string, label string) (*uint64, error) {
	if value == nil {
		return nil, nil
	}
	parsed, err := strconv.ParseUint(*value, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid %s timestamp %q: %w", label, *value, err)
	}
	return &parsed, nil
}

type telemetryLatestScope uint8

const (
	latestScopeAllTelemetry telemetryLatestScope = iota
	latestScopeTraces
	latestScopeLogs
	latestScopeMetrics
	latestScopeEvals
)

func hintSignalLabel(scope telemetryLatestScope) string {
	switch scope {
	case latestScopeTraces:
		return "trace telemetry"
	case latestScopeLogs:
		return "log telemetry"
	case latestScopeMetrics:
		return "metric telemetry"
	case latestScopeEvals:
		return "evaluation runs"
	default:
		return "telemetry"
	}
}

func latestScopeForAttributeSignal(signal string) telemetryLatestScope {
	switch signal {
	case "traces":
		return latestScopeTraces
	case "logs":
		return latestScopeLogs
	case "metrics":
		return latestScopeMetrics
	default:
		return latestScopeAllTelemetry
	}
}

func latestStoredTimestampNs(payload statsPayload, scope telemetryLatestScope) (*uint64, error) {
	type namedTimestamp struct {
		label string
		value *string
	}
	var candidates []namedTimestamp
	switch scope {
	case latestScopeTraces:
		if payload.Traces != nil {
			candidates = append(candidates, namedTimestamp{label: "traces.lastReceived", value: payload.Traces.LastReceived})
		}
	case latestScopeLogs:
		if payload.Logs != nil {
			candidates = append(candidates, namedTimestamp{label: "logs.lastReceived", value: payload.Logs.LastReceived})
		}
	case latestScopeMetrics:
		if payload.Metrics != nil {
			candidates = append(candidates, namedTimestamp{label: "metrics.lastReceived", value: payload.Metrics.LastReceived})
		}
	case latestScopeEvals:
		if payload.Evals != nil {
			candidates = append(candidates, namedTimestamp{label: "evals.lastReceived", value: payload.Evals.LastReceived})
		}
	default:
		if payload.Traces != nil {
			candidates = append(candidates, namedTimestamp{label: "traces.lastReceived", value: payload.Traces.LastReceived})
		}
		if payload.Logs != nil {
			candidates = append(candidates, namedTimestamp{label: "logs.lastReceived", value: payload.Logs.LastReceived})
		}
		if payload.Metrics != nil {
			candidates = append(candidates, namedTimestamp{label: "metrics.lastReceived", value: payload.Metrics.LastReceived})
		}
	}

	var latest *uint64
	for _, candidate := range candidates {
		parsed, err := parseOptionalUint64String(candidate.value, candidate.label)
		if err != nil {
			return nil, err
		}
		if parsed != nil && (latest == nil || *parsed > *latest) {
			v := *parsed
			latest = &v
		}
	}
	return latest, nil
}

func formatUnixNanoUTC(ns uint64) string {
	return time.Unix(int64(ns/uint64(time.Second)), int64(ns%uint64(time.Second))).UTC().Format(time.RFC3339Nano)
}

func formatStatsTimestampPair(value *string, label string) (any, any, error) {
	parsed, err := parseOptionalUint64String(value, label)
	if err != nil {
		return nil, nil, err
	}
	if parsed == nil {
		return nil, nil, nil
	}
	return *value, formatUnixNanoUTC(*parsed), nil
}

func formatStatsOutput(payload statsPayload) (string, error) {
	traceLast, traceUTC, err := formatStatsTimestampPair(payload.Traces.LastReceived, "traces.lastReceived")
	if err != nil {
		return "", err
	}
	logLast, logUTC, err := formatStatsTimestampPair(payload.Logs.LastReceived, "logs.lastReceived")
	if err != nil {
		return "", err
	}
	metricLast, metricUTC, err := formatStatsTimestampPair(payload.Metrics.LastReceived, "metrics.lastReceived")
	if err != nil {
		return "", err
	}

	rows := [][]any{
		{
			"traces",
			payload.Traces.TraceCount,
			fmt.Sprintf("%d spans, %d services", payload.Traces.SpanCount, payload.Traces.ServiceCount),
			payload.Traces.ErrorCount,
			traceLast,
			traceUTC,
		},
		{
			"logs",
			payload.Logs.LogCount,
			"-",
			payload.Logs.ErrorCount,
			logLast,
			logUTC,
		},
		{
			"metrics",
			payload.Metrics.MetricCount,
			fmt.Sprintf("%d datapoints", payload.Metrics.DataPointCount),
			"-",
			metricLast,
			metricUTC,
		},
	}

	if payload.Evals != nil {
		evalLast, evalUTC, evalErr := formatStatsTimestampPair(payload.Evals.LastReceived, "evals.lastReceived")
		if evalErr != nil {
			return "", evalErr
		}
		var records any = "-"
		if payload.Evals.RunCount != nil {
			records = *payload.Evals.RunCount
		}
		var detailParts []string
		if payload.Evals.CaseCount != nil {
			detailParts = append(detailParts, fmt.Sprintf("%d cases", *payload.Evals.CaseCount))
		}
		if payload.Evals.ResultCount != nil {
			detailParts = append(detailParts, fmt.Sprintf("%d results", *payload.Evals.ResultCount))
		}
		detail := "-"
		if len(detailParts) > 0 {
			detail = strings.Join(detailParts, ", ")
		}
		var errCount any = "-"
		if payload.Evals.ErrorCount != nil {
			errCount = *payload.Evals.ErrorCount
		}
		rows = append(rows, []any{"evals", records, detail, errCount, evalLast, evalUTC})
	}

	var out strings.Builder
	out.WriteString(formatQueryColumns(queryResult{
		Columns: traceColumns("signal", "records", "detail", "errorCount", "lastReceived", "lastReceivedUTC"),
		Rows:    rows,
	}))
	out.WriteByte('\n')

	if payload.Storage.MaxSizeBytes == 0 {
		fmt.Fprintf(&out, "storage: %d bytes (retention disabled)\n", payload.Storage.SizeBytes)
	} else {
		fmt.Fprintf(&out, "storage: %d bytes (max %d bytes)\n", payload.Storage.SizeBytes, payload.Storage.MaxSizeBytes)
	}

	if len(payload.Rejections) == 0 {
		out.WriteString("rejections: none\n")
		return out.String(), nil
	}

	fmt.Fprintf(&out, "rejections: %d\n", len(payload.Rejections))
	rejectionRows := make([][]any, 0, len(payload.Rejections))
	for _, r := range payload.Rejections {
		firstSeen, _, firstErr := formatStatsTimestampPair(r.FirstSeen, "rejections.firstSeen")
		if firstErr != nil {
			return "", firstErr
		}
		lastSeen, lastUTC, lastErr := formatStatsTimestampPair(r.LastSeen, "rejections.lastSeen")
		if lastErr != nil {
			return "", lastErr
		}
		rejectionRows = append(rejectionRows, []any{r.Signal, r.Kind, r.Occurrences, firstSeen, lastSeen, lastUTC})
	}
	out.WriteString(formatQueryColumns(queryResult{
		Columns: traceColumns("signal", "kind", "occurrences", "firstSeen", "lastSeen", "lastSeenUTC"),
		Rows:    rejectionRows,
	}))
	return out.String(), nil
}
