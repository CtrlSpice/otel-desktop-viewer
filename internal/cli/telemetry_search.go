package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/spf13/cobra"
)

const (
	telemetryDefaultLimit  int64  = 25
	telemetryDefaultSince         = time.Hour
	telemetryDefaultAnchor string = "now"
)

type telemetrySearchOptions struct {
	Endpoint string
	Service  string
	Since    time.Duration
	Start    string
	End      string
	AllTime  bool
	Anchor   string
	Limit    int64
}

type telemetryWindowFlags struct {
	SinceChanged          bool
	AnchorChanged         bool
	StartChanged          bool
	EndChanged            bool
	RequireSinceForAnchor bool
}

type resolvedTelemetryWindow struct {
	Query        telemetrySearchQuery
	Anchor       string
	UsedNowSince bool
	StartNs      uint64
	EndNs        uint64
}

type telemetrySearchQuery struct {
	Service         string
	ExtraConditions []map[string]any
	StartTime       *string
	EndTime         *string
	Limit           int64
}

type telemetrySearchResult struct {
	Summaries []json.RawMessage
	Rows      [][]any
	Truncated bool
}

func addTelemetrySearchFlags(cmd *cobra.Command, options *telemetrySearchOptions, jsonOutput *bool) {
	cmd.Flags().StringVar(&options.Service, "service", "", "Only summaries for this service")
	addTelemetryWindowFlags(cmd, options, jsonOutput)
}

func addTelemetryWindowFlags(cmd *cobra.Command, options *telemetrySearchOptions, jsonOutput *bool) {
	cmd.Flags().StringVar(&options.Endpoint, "endpoint", defaultViewerEndpoint, "Viewer HTTP URL")
	cmd.Flags().DurationVar(&options.Since, "since", telemetryDefaultSince, "Lookback window (e.g. 30m, 6h)")
	cmd.Flags().StringVar(&options.Start, "start", "", "Inclusive RFC3339 start time")
	cmd.Flags().StringVar(&options.End, "end", "", "Inclusive RFC3339 end time")
	cmd.Flags().BoolVar(&options.AllTime, "all-time", false, "Search all stored time")
	cmd.Flags().StringVar(&options.Anchor, "anchor", telemetryDefaultAnchor, "Anchor for --since: now or latest")
	cmd.Flags().Int64Var(&options.Limit, "limit", telemetryDefaultLimit, "Maximum rows to return")
	cmd.Flags().BoolVar(jsonOutput, "json", false, "Emit JSON")
}

func telemetryWindowFlagsFromCommand(cmd *cobra.Command, requireSinceForAnchor bool) telemetryWindowFlags {
	flags := cmd.Flags()
	return telemetryWindowFlags{
		SinceChanged:          flags.Changed("since"),
		AnchorChanged:         flags.Changed("anchor"),
		StartChanged:          flags.Changed("start"),
		EndChanged:            flags.Changed("end"),
		RequireSinceForAnchor: requireSinceForAnchor,
	}
}

func validateTelemetryWindowOptions(options telemetrySearchOptions, flags telemetryWindowFlags) (string, error) {
	if options.Limit < 1 {
		return "", fmt.Errorf("--limit must be greater than zero")
	}
	if options.Limit == math.MaxInt64 {
		return "", fmt.Errorf("--limit is too large")
	}
	anchor := options.Anchor
	if !flags.AnchorChanged && anchor == "" {
		anchor = telemetryDefaultAnchor
	}
	if anchor != "now" && anchor != "latest" {
		return "", fmt.Errorf("invalid --anchor %q: use now or latest", options.Anchor)
	}

	hasStart := flags.StartChanged || options.Start != ""
	hasEnd := flags.EndChanged || options.End != ""
	if options.AllTime && (flags.SinceChanged || flags.AnchorChanged || hasStart || hasEnd) {
		return "", fmt.Errorf("--all-time cannot be combined with --since, --anchor, --start, or --end")
	}
	if flags.SinceChanged && (hasStart || hasEnd) {
		return "", fmt.Errorf("--since cannot be combined with --start or --end")
	}
	if flags.AnchorChanged && (hasStart || hasEnd) {
		return "", fmt.Errorf("--anchor cannot be combined with --start or --end")
	}
	if flags.RequireSinceForAnchor && flags.AnchorChanged && !flags.SinceChanged {
		return "", fmt.Errorf("--anchor requires --since")
	}
	if !options.AllTime && !hasStart && !hasEnd {
		if (!flags.RequireSinceForAnchor || flags.SinceChanged) && options.Since <= 0 {
			return "", fmt.Errorf("--since must be greater than zero")
		}
	} else if flags.SinceChanged && options.Since <= 0 {
		return "", fmt.Errorf("--since must be greater than zero")
	}
	return anchor, nil
}

func windowUsesLatestAnchor(options telemetrySearchOptions, flags telemetryWindowFlags, anchor string) bool {
	if anchor != "latest" || options.AllTime {
		return false
	}
	if flags.StartChanged || options.Start != "" || flags.EndChanged || options.End != "" {
		return false
	}
	if flags.RequireSinceForAnchor && !flags.SinceChanged {
		return false
	}
	return true
}

func saturatingSubUint64(value, delta uint64) uint64 {
	if delta >= value {
		return 0
	}
	return value - delta
}

func resolveTelemetryWindow(
	options telemetrySearchOptions,
	flags telemetryWindowFlags,
	now time.Time,
	latestStoredNs *uint64,
) (resolvedTelemetryWindow, error) {
	anchor, err := validateTelemetryWindowOptions(options, flags)
	if err != nil {
		return resolvedTelemetryWindow{}, err
	}

	query := telemetrySearchQuery{Service: options.Service, Limit: options.Limit}
	hasStart := flags.StartChanged || options.Start != ""
	hasEnd := flags.EndChanged || options.End != ""

	if options.AllTime {
		return resolvedTelemetryWindow{Query: query, Anchor: anchor}, nil
	}

	if hasStart || hasEnd {
		var start, end *uint64
		if hasStart {
			start, err = parseTelemetryTime(options.Start, "--start")
			if err != nil {
				return resolvedTelemetryWindow{}, err
			}
			query.StartTime = telemetryDecimalString(*start)
		}
		if hasEnd {
			end, err = parseTelemetryTime(options.End, "--end")
			if err != nil {
				return resolvedTelemetryWindow{}, err
			}
			query.EndTime = telemetryDecimalString(*end)
		}
		if start != nil && end != nil && *start > *end {
			return resolvedTelemetryWindow{}, fmt.Errorf("--start must not be after --end")
		}
		return resolvedTelemetryWindow{Query: query, Anchor: anchor}, nil
	}

	if flags.RequireSinceForAnchor && !flags.SinceChanged {
		return resolvedTelemetryWindow{Query: query, Anchor: anchor}, nil
	}

	if anchor == "latest" && latestStoredNs != nil {
		end := *latestStoredNs
		start := saturatingSubUint64(end, uint64(options.Since))
		query.StartTime = telemetryDecimalString(start)
		query.EndTime = telemetryDecimalString(end)
		return resolvedTelemetryWindow{
			Query:   query,
			Anchor:  anchor,
			StartNs: start,
			EndNs:   end,
		}, nil
	}

	end, err := exactTelemetryUnixNano(now, "current time")
	if err != nil {
		return resolvedTelemetryWindow{}, err
	}
	start := saturatingSubUint64(end, uint64(options.Since))
	query.StartTime = telemetryDecimalString(start)
	query.EndTime = telemetryDecimalString(end)
	return resolvedTelemetryWindow{
		Query:        query,
		Anchor:       anchor,
		UsedNowSince: anchor == "now",
		StartNs:      start,
		EndNs:        end,
	}, nil
}

func resolveTelemetryWindowForCommand(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	options telemetrySearchOptions,
	flags telemetryWindowFlags,
	now time.Time,
	scope telemetryLatestScope,
) (resolvedTelemetryWindow, error) {
	anchor, err := validateTelemetryWindowOptions(options, flags)
	if err != nil {
		return resolvedTelemetryWindow{}, err
	}
	var latestStoredNs *uint64
	if windowUsesLatestAnchor(options, flags, anchor) {
		payload, err := fetchStatsPayload(ctx, client, endpoint)
		if err != nil {
			return resolvedTelemetryWindow{}, err
		}
		latestStoredNs, err = latestStoredTimestampNs(payload, scope)
		if err != nil {
			return resolvedTelemetryWindow{}, err
		}
	}
	return resolveTelemetryWindow(options, flags, now, latestStoredNs)
}

func emptyWindowHintMessage(since time.Duration, scope telemetryLatestScope, latestNs uint64, hasFilter bool) string {
	noun := "records"
	if hasFilter {
		noun = "matching records"
	}
	return fmt.Sprintf(
		"Note: no %s in the last %s from now. Latest stored %s is %s. Try --anchor latest or --all-time.\n",
		noun,
		since,
		hintSignalLabel(scope),
		formatUnixNanoUTC(latestNs),
	)
}

func maybeWriteEmptyWindowHint(
	cmd *cobra.Command,
	client *http.Client,
	endpoint string,
	options telemetrySearchOptions,
	window resolvedTelemetryWindow,
	rowCount int,
	scope telemetryLatestScope,
	hasFilter bool,
) {
	if rowCount > 0 || !window.UsedNowSince {
		return
	}
	payload, err := fetchStatsPayload(cmd.Context(), client, endpoint)
	if err != nil {
		return
	}
	latestStoredNs, err := latestStoredTimestampNs(payload, scope)
	if err != nil || latestStoredNs == nil || *latestStoredNs >= window.StartNs {
		return
	}
	_, _ = io.WriteString(cmd.ErrOrStderr(), emptyWindowHintMessage(options.Since, scope, *latestStoredNs, hasFilter))
}

func resolveTelemetrySearch(options telemetrySearchOptions, sinceChanged bool, now time.Time) (telemetrySearchQuery, error) {
	resolved, err := resolveTelemetryWindow(options, telemetryWindowFlags{SinceChanged: sinceChanged}, now, nil)
	if err != nil {
		return telemetrySearchQuery{}, err
	}
	return resolved.Query, nil
}

func parseTelemetryTime(value, flag string) (*uint64, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil, fmt.Errorf("invalid %s %q: use RFC3339, for example 2026-10-02T09:30:00.123456789Z", flag, value)
	}
	nano, err := exactTelemetryUnixNano(parsed, flag)
	if err != nil {
		return nil, err
	}
	return &nano, nil
}

func exactTelemetryUnixNano(value time.Time, source string) (uint64, error) {
	seconds := value.Unix()
	if seconds < 0 || uint64(seconds) > (math.MaxUint64-uint64(value.Nanosecond()))/uint64(time.Second) {
		return 0, fmt.Errorf("%s is outside the supported nanosecond timestamp range", source)
	}
	return uint64(seconds)*uint64(time.Second) + uint64(value.Nanosecond()), nil
}

func telemetryDecimalString(value uint64) *string {
	formatted := strconv.FormatUint(value, 10)
	return &formatted
}

func telemetryServiceQuery(method, service string) any {
	if service == "" {
		return nil
	}
	field := map[string]any{
		"name":        "serviceName",
		"searchScope": "field",
		"type":        "string",
	}
	if method == "searchMetricSummaries" {
		field = map[string]any{
			"name":           "service.name",
			"searchScope":    "attribute",
			"attributeScope": "resource",
			"type":           "string",
		}
	}
	return map[string]any{
		"id":   "cli-service",
		"type": "condition",
		"query": map[string]any{
			"field":         field,
			"fieldOperator": "=",
			"value":         service,
		},
	}
}

func telemetryFieldCondition(id, fieldName, operator string, value any) map[string]any {
	return map[string]any{
		"id":   id,
		"type": "condition",
		"query": map[string]any{
			"field": map[string]any{
				"name":        fieldName,
				"searchScope": "field",
				"type":        "string",
			},
			"fieldOperator": operator,
			"value":         value,
		},
	}
}

func telemetrySearchCriteria(method string, query telemetrySearchQuery) any {
	var children []any
	if serviceCond := telemetryServiceQuery(method, query.Service); serviceCond != nil {
		children = append(children, serviceCond)
	}
	for _, cond := range query.ExtraConditions {
		if cond != nil {
			children = append(children, cond)
		}
	}
	switch len(children) {
	case 0:
		return nil
	case 1:
		return children[0]
	default:
		return map[string]any{
			"id":   "cli-filter-group",
			"type": "group",
			"group": map[string]any{
				"logicalOperator": "AND",
				"children":        children,
			},
		}
	}
}

func requestTelemetrySearch(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	method string,
	query telemetrySearchQuery,
	fields []string,
) (telemetrySearchResult, error) {
	raw, err := requestViewerRPC(ctx, client, endpoint, method, map[string]any{
		"startTime": query.StartTime,
		"endTime":   query.EndTime,
		"query":     telemetrySearchCriteria(method, query),
		"limit":     query.Limit + 1,
	})
	if err != nil {
		return telemetrySearchResult{}, err
	}

	var summaries []json.RawMessage
	if err := json.Unmarshal(raw, &summaries); err != nil {
		return telemetrySearchResult{}, fmt.Errorf("decode viewer %s result: %w", method, err)
	}
	truncated := int64(len(summaries)) > query.Limit
	if truncated {
		summaries = summaries[:query.Limit]
	}
	if summaries == nil {
		summaries = []json.RawMessage{}
	}
	rows, err := decodeTelemetryRows(summaries, fields)
	if err != nil {
		return telemetrySearchResult{}, fmt.Errorf("decode viewer %s result: %w", method, err)
	}
	return telemetrySearchResult{Summaries: summaries, Rows: rows, Truncated: truncated}, nil
}

func decodeTelemetryRows(summaries []json.RawMessage, fields []string) ([][]any, error) {
	rows := make([][]any, len(summaries))
	for rowIndex, raw := range summaries {
		var summary map[string]any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&summary); err != nil {
			return nil, err
		}
		row := make([]any, len(fields))
		for columnIndex, field := range fields {
			value, ok := summary[field]
			if !ok {
				return nil, fmt.Errorf("summary %d is missing field %q", rowIndex, field)
			}
			row[columnIndex] = value
		}
		rows[rowIndex] = row
	}
	return rows, nil
}

func writeProjectedSearchResult(writer io.Writer, result telemetrySearchResult, fields []string, jsonOutput bool) error {
	if jsonOutput {
		summaries, err := projectSummaryFields(result.Summaries, fields)
		if err != nil {
			return fmt.Errorf("prepare summary JSON output: %w", err)
		}
		result.Summaries = summaries
	}
	return writeTelemetrySearchResult(writer, result, fields, jsonOutput)
}

func projectSummaryFields(summaries []json.RawMessage, fields []string) ([]json.RawMessage, error) {
	projected := make([]json.RawMessage, len(summaries))
	for index, summary := range summaries {
		values := make(map[string]json.RawMessage, len(fields))
		if err := json.Unmarshal(summary, &values); err != nil {
			return nil, fmt.Errorf("decode summary %d: %w", index, err)
		}
		var output bytes.Buffer
		output.WriteByte('{')
		for fieldIndex, field := range fields {
			value, ok := values[field]
			if !ok {
				return nil, fmt.Errorf("summary %d is missing field %q", index, field)
			}
			if fieldIndex > 0 {
				output.WriteByte(',')
			}
			encodedField, err := json.Marshal(field)
			if err != nil {
				return nil, err
			}
			output.Write(encodedField)
			output.WriteByte(':')
			output.Write(value)
		}
		output.WriteByte('}')
		projected[index] = output.Bytes()
	}
	return projected, nil
}

func writeTelemetrySearchResult(writer io.Writer, result telemetrySearchResult, fields []string, jsonOutput bool) error {
	if jsonOutput {
		if _, err := io.WriteString(writer, "["); err != nil {
			return err
		}
		for i, summary := range result.Summaries {
			if i > 0 {
				if _, err := io.WriteString(writer, ","); err != nil {
					return err
				}
			}
			if _, err := writer.Write(summary); err != nil {
				return err
			}
		}
		_, err := io.WriteString(writer, "]\n")
		return err
	}
	columns := make([]queryColumn, len(fields))
	for i, field := range fields {
		columns[i] = queryColumn{Name: field}
	}
	_, err := io.WriteString(writer, formatQueryColumns(queryResult{
		Columns: columns, Rows: result.Rows, Truncated: result.Truncated,
	}))
	return err
}
