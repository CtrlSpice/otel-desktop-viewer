package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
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

type telemetryAnchor struct {
	Base   string
	Offset time.Duration
}

type telemetryWindowFlags struct {
	SinceChanged     bool
	AnchorChanged    bool
	StartChanged     bool
	EndChanged       bool
	DefaultUnbounded bool
}

type resolvedTelemetryWindow struct {
	Query        telemetrySearchQuery
	Anchor       string
	Since        time.Duration
	UsedNowSince bool
	HasStart     bool
	HasEnd       bool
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

func addTelemetrySearchFlagsWithoutEndpoint(cmd *cobra.Command, options *telemetrySearchOptions, jsonOutput *bool) {
	cmd.Flags().StringVar(&options.Service, "service", "", "Only summaries for this service")
	addTelemetryWindowFlagsWithoutEndpoint(cmd, options, jsonOutput)
}

func addTelemetryWindowFlags(cmd *cobra.Command, options *telemetrySearchOptions, jsonOutput *bool) {
	cmd.Flags().StringVar(&options.Endpoint, "endpoint", defaultViewerEndpoint, "Viewer HTTP URL")
	addTelemetryWindowFlagsWithoutEndpoint(cmd, options, jsonOutput)
}

func addTelemetryWindowFlagsWithoutEndpoint(cmd *cobra.Command, options *telemetrySearchOptions, jsonOutput *bool) {
	cmd.Flags().DurationVar(&options.Since, "since", telemetryDefaultSince, "Lookback window (e.g. 30m, 6h)")
	cmd.Flags().StringVar(&options.Start, "start", "", "Inclusive RFC3339 start time")
	cmd.Flags().StringVar(&options.End, "end", "", "Inclusive RFC3339 end time")
	cmd.Flags().BoolVar(&options.AllTime, "all-time", false, "Search all stored time")
	cmd.Flags().StringVar(&options.Anchor, "anchor", telemetryDefaultAnchor, "Anchor for --since: now, latest, now-<duration>, or latest-<duration>")
	cmd.Flags().Int64Var(&options.Limit, "limit", telemetryDefaultLimit, "Maximum rows to return")
	cmd.Flags().BoolVar(jsonOutput, "json", false, "Emit JSON")
}

func telemetryWindowFlagsFromCommand(cmd *cobra.Command, defaultUnbounded bool) telemetryWindowFlags {
	flags := cmd.Flags()
	return telemetryWindowFlags{
		SinceChanged:     flags.Changed("since"),
		AnchorChanged:    flags.Changed("anchor"),
		StartChanged:     flags.Changed("start"),
		EndChanged:       flags.Changed("end"),
		DefaultUnbounded: defaultUnbounded,
	}
}

func parseTelemetryAnchor(raw string) (telemetryAnchor, error) {
	switch raw {
	case "now":
		return telemetryAnchor{Base: "now"}, nil
	case "latest":
		return telemetryAnchor{Base: "latest"}, nil
	}
	for _, base := range []string{"now", "latest"} {
		prefix := base + "-"
		if !strings.HasPrefix(raw, prefix) {
			continue
		}
		offsetText := strings.TrimPrefix(raw, prefix)
		if offsetText == "" || offsetText[0] == '+' || offsetText[0] == '-' || strings.TrimSpace(offsetText) != offsetText {
			return telemetryAnchor{}, fmt.Errorf("invalid --anchor %q: offset must be a positive duration, for example %s-1h", raw, base)
		}
		offset, err := time.ParseDuration(offsetText)
		if err != nil || offset <= 0 {
			return telemetryAnchor{}, fmt.Errorf("invalid --anchor %q: offset must be a positive duration, for example %s-1h", raw, base)
		}
		return telemetryAnchor{Base: base, Offset: offset}, nil
	}
	return telemetryAnchor{}, fmt.Errorf("invalid --anchor %q: use now, latest, now-<duration>, or latest-<duration>. Try: --anchor latest --since 1h", raw)
}

func validateTelemetryWindowOptions(options telemetrySearchOptions, flags telemetryWindowFlags) (telemetryAnchor, error) {
	if options.Limit < 1 {
		return telemetryAnchor{}, fmt.Errorf("--limit must be greater than zero. Try: --limit 25")
	}
	if options.Limit == math.MaxInt64 {
		return telemetryAnchor{}, fmt.Errorf("--limit is too large. Try: --limit 100")
	}
	rawAnchor := options.Anchor
	if !flags.AnchorChanged && rawAnchor == "" {
		rawAnchor = telemetryDefaultAnchor
	}
	anchor, err := parseTelemetryAnchor(rawAnchor)
	if err != nil {
		return telemetryAnchor{}, err
	}

	hasStart := flags.StartChanged || options.Start != ""
	hasEnd := flags.EndChanged || options.End != ""
	if options.AllTime && (flags.SinceChanged || flags.AnchorChanged || hasStart || hasEnd) {
		return telemetryAnchor{}, fmt.Errorf("--all-time cannot be combined with --since, --anchor, --start, or --end. Try: --all-time")
	}
	if flags.SinceChanged && hasStart && hasEnd {
		return telemetryAnchor{}, fmt.Errorf("--since cannot be combined with both --start and --end. Try: --end 2026-10-02T09:00:00Z --since 1h")
	}
	if flags.AnchorChanged && (hasStart || hasEnd) {
		return telemetryAnchor{}, fmt.Errorf("--anchor cannot be combined with --start or --end. Try: --anchor latest --since 1h")
	}
	if flags.SinceChanged && options.Since <= 0 {
		return telemetryAnchor{}, fmt.Errorf("--since must be greater than zero. Try: --since 1h")
	}
	if !options.AllTime && !hasStart && !hasEnd && !flags.DefaultUnbounded && options.Since <= 0 {
		return telemetryAnchor{}, fmt.Errorf("--since must be greater than zero. Try: --since 1h")
	}
	return anchor, nil
}

func windowUsesLatestAnchor(options telemetrySearchOptions, flags telemetryWindowFlags, anchor telemetryAnchor) bool {
	if anchor.Base != "latest" || options.AllTime {
		return false
	}
	if flags.StartChanged || options.Start != "" || flags.EndChanged || options.End != "" {
		return false
	}
	if flags.DefaultUnbounded && !flags.AnchorChanged {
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

	rawAnchor := options.Anchor
	if !flags.AnchorChanged && rawAnchor == "" {
		rawAnchor = telemetryDefaultAnchor
	}

	query := telemetrySearchQuery{Service: options.Service, Limit: options.Limit}
	hasStart := flags.StartChanged || options.Start != ""
	hasEnd := flags.EndChanged || options.End != ""

	if options.AllTime {
		return resolvedTelemetryWindow{Query: query, Anchor: rawAnchor}, nil
	}

	if hasStart || hasEnd {
		var start, end *uint64
		if hasStart {
			start, err = parseTelemetryTime(options.Start, "--start")
			if err != nil {
				return resolvedTelemetryWindow{}, err
			}
		}
		if hasEnd {
			end, err = parseTelemetryTime(options.End, "--end")
			if err != nil {
				return resolvedTelemetryWindow{}, err
			}
		}
		if flags.SinceChanged {
			delta := uint64(options.Since)
			if end != nil {
				s := saturatingSubUint64(*end, delta)
				start = &s
			} else if start != nil {
				if *start > math.MaxUint64-delta {
					return resolvedTelemetryWindow{}, fmt.Errorf("--start plus --since exceeds the supported nanosecond timestamp range")
				}
				e := *start + delta
				end = &e
			}
		}
		if start != nil && end != nil && *start > *end {
			return resolvedTelemetryWindow{}, fmt.Errorf("--start must not be after --end. Try: --start 2026-10-02T08:00:00Z --end 2026-10-02T09:00:00Z")
		}
		var startNs, endNs uint64
		if start != nil {
			startNs = *start
			query.StartTime = telemetryDecimalString(startNs)
		}
		if end != nil {
			endNs = *end
			query.EndTime = telemetryDecimalString(endNs)
		}
		return resolvedTelemetryWindow{
			Query:    query,
			Anchor:   rawAnchor,
			HasStart: start != nil,
			HasEnd:   end != nil,
			StartNs:  startNs,
			EndNs:    endNs,
		}, nil
	}

	if flags.DefaultUnbounded && !flags.SinceChanged && !flags.AnchorChanged {
		return resolvedTelemetryWindow{Query: query, Anchor: rawAnchor}, nil
	}

	effectiveSince := options.Since
	if effectiveSince <= 0 {
		effectiveSince = telemetryDefaultSince
	}

	var anchorEndNs uint64
	usedNowSince := false
	if anchor.Base == "latest" && latestStoredNs != nil {
		anchorEndNs = *latestStoredNs
	} else {
		anchorEndNs, err = exactTelemetryUnixNano(now, "current time")
		if err != nil {
			return resolvedTelemetryWindow{}, err
		}
		if anchor.Base == "now" && anchor.Offset == 0 {
			usedNowSince = true
		}
	}

	end := saturatingSubUint64(anchorEndNs, uint64(anchor.Offset))
	start := saturatingSubUint64(end, uint64(effectiveSince))
	query.StartTime = telemetryDecimalString(start)
	query.EndTime = telemetryDecimalString(end)
	shifted := anchor.Offset > 0
	return resolvedTelemetryWindow{
		Query:        query,
		Anchor:       rawAnchor,
		Since:        effectiveSince,
		UsedNowSince: usedNowSince,
		HasStart:     shifted,
		HasEnd:       shifted,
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

func maybeWriteTruncationNote(cmd *cobra.Command, shown int, truncated bool) {
	if !truncated {
		return
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Note: truncated at --limit %d. Narrow with filters or raise --limit to see more.\n", shown)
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
) bool {
	if rowCount > 0 {
		return false
	}
	if window.UsedNowSince {
		payload, err := fetchStatsPayload(cmd.Context(), client, endpoint)
		if err == nil {
			latestStoredNs, err := latestStoredTimestampNs(payload, scope)
			if err == nil && latestStoredNs != nil && *latestStoredNs < window.StartNs {
				hintSince := window.Since
				if hintSince <= 0 {
					hintSince = options.Since
				}
				_, _ = io.WriteString(cmd.ErrOrStderr(), emptyWindowHintMessage(hintSince, scope, *latestStoredNs, hasFilter))
				return true
			}
		}
	}
	if options.Service != "" && maybeWriteMissingServiceHint(cmd, client, endpoint, options.Service, scope) {
		return true
	}
	if !window.UsedNowSince && !options.AllTime && (window.HasStart || window.HasEnd) {
		if maybeWriteOutOfRangeWindowHint(cmd, client, endpoint, window, scope) {
			return true
		}
	}
	return false
}

func attributeSignalForScope(scope telemetryLatestScope) string {
	switch scope {
	case latestScopeTraces:
		return "traces"
	case latestScopeLogs:
		return "logs"
	case latestScopeMetrics:
		return "metrics"
	default:
		return ""
	}
}

func maybeWriteEmptyWhereHint(
	cmd *cobra.Command,
	client *http.Client,
	endpoint string,
	whereSpecs []telemetryWhereSpec,
	scope telemetryLatestScope,
) {
	if len(whereSpecs) == 0 {
		return
	}
	signal := attributeSignalForScope(scope)
	var b discovery.Builder
	records, err := b.AttributeKeyRecords(discovery.Query{}, signal, "")
	if err != nil {
		return
	}
	sqlText := b.Inline(b.AttributeKeys(discovery.Query{}, records))
	_, res, err := requestQuery(cmd.Context(), client, endpoint, sqlText, 200)
	if err != nil || len(res.Rows) == 0 {
		return
	}
	storedKeys := make(map[string]bool, len(res.Rows))
	orderedKeys := make([]string, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) != 1 || row[0] == nil {
			continue
		}
		var entry struct {
			Key string `json:"key"`
		}
		raw, err := json.Marshal(row[0])
		if err != nil || json.Unmarshal(raw, &entry) != nil || entry.Key == "" {
			continue
		}
		if !storedKeys[entry.Key] {
			storedKeys[entry.Key] = true
			orderedKeys = append(orderedKeys, entry.Key)
		}
	}
	if len(orderedKeys) == 0 {
		return
	}

	var missingSpec *telemetryWhereSpec
	for i := range whereSpecs {
		if !storedKeys[whereSpecs[i].Key] {
			missingSpec = &whereSpecs[i]
			break
		}
	}
	if missingSpec != nil {
		if res.Truncated {
			return
		}
		var parts []string
		parts = append(parts, fmt.Sprintf("Hint: attribute key %q not found in stored %s.", missingSpec.Key, hintSignalLabel(scope)))
		if svcSQL := availableServicesSQL(scope); svcSQL != "" {
			if _, svcRes, svcErr := requestQuery(cmd.Context(), client, endpoint, svcSQL, 20); svcErr == nil && len(svcRes.Rows) > 0 {
				services := make([]string, 0, len(svcRes.Rows))
				for _, row := range svcRes.Rows {
					if len(row) == 1 {
						if name, ok := row[0].(string); ok && name != "" {
							services = append(services, name)
						}
					}
				}
				if len(services) > 0 {
					const maxServices = 8
					shown := services
					suffix := ""
					if len(services) > maxServices {
						shown = services[:maxServices]
						suffix = ", ..."
					}
					parts = append(parts, fmt.Sprintf("Available services: %s (filter with --service <name>).", strings.Join(shown, ", ")+suffix))
				}
			}
		}
		sample := make([]string, 0, 6)
		for _, k := range orderedKeys {
			if k == "service.name" {
				continue
			}
			sample = append(sample, k)
			if len(sample) >= 6 {
				break
			}
		}
		if len(sample) > 0 {
			parts = append(parts, fmt.Sprintf("Sample attribute keys: %s.", strings.Join(sample, ", ")))
		}
		if signal != "" {
			parts = append(parts, fmt.Sprintf("Run 'otel-desktop-viewer attributes keys --signal %s --all-time' to list keys.", signal))
		} else {
			parts = append(parts, "Run 'otel-desktop-viewer attributes keys --all-time' to list keys.")
		}
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), strings.Join(parts, " "))
		return
	}

	first := whereSpecs[0]
	_, _ = fmt.Fprintf(
		cmd.ErrOrStderr(),
		"Hint: no records matched --where %s=%s. Run 'otel-desktop-viewer attributes values %s --all-time' to inspect stored values.\n",
		first.Key,
		first.Value,
		first.Key,
	)
}

func maybeWriteMissingDatasetHint(
	cmd *cobra.Command,
	client *http.Client,
	endpoint string,
	datasets []string,
) {
	if len(datasets) == 0 {
		return
	}
	const sqlText = "select to_json(evaluation) as entry from (select distinct evaluation from eval_experiments where evaluation != '' order by evaluation)"
	_, res, err := requestQuery(cmd.Context(), client, endpoint, sqlText, 20)
	if err != nil || res.Truncated || len(res.Rows) == 0 {
		return
	}
	available := make([]string, 0, len(res.Rows))
	have := make(map[string]bool, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) != 1 {
			continue
		}
		if name, ok := row[0].(string); ok && name != "" {
			available = append(available, name)
			have[name] = true
		}
	}
	if len(available) == 0 {
		return
	}
	for _, ds := range datasets {
		if !have[ds] {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Hint: dataset %q not found. Available datasets: %s.\n", ds, strings.Join(available, ", "))
			return
		}
	}
}

func availableServicesSQL(scope telemetryLatestScope) string {
	switch scope {
	case latestScopeTraces:
		return "select to_json(service_name) as entry from (select distinct service_name from spans where service_name != '' order by service_name)"
	case latestScopeLogs:
		return "select to_json(service_name) as entry from (select distinct service_name from logs where service_name != '' order by service_name)"
	case latestScopeMetrics:
		return "select to_json(service_name) as entry from (select distinct service_name from metrics where service_name != '' order by service_name)"
	case latestScopeAllTelemetry:
		return "select to_json(service_name) as entry from (" +
			"select service_name from spans where service_name != '' " +
			"union " +
			"select service_name from logs where service_name != '' " +
			"union " +
			"select service_name from metrics where service_name != ''" +
			") order by service_name"
	default:
		return ""
	}
}

func maybeWriteMissingServiceHint(
	cmd *cobra.Command,
	client *http.Client,
	endpoint string,
	service string,
	scope telemetryLatestScope,
) bool {
	sqlText := availableServicesSQL(scope)
	if sqlText == "" {
		return false
	}
	_, res, err := requestQuery(cmd.Context(), client, endpoint, sqlText, 100)
	if err != nil || res.Truncated || len(res.Rows) == 0 {
		return false
	}
	services := make([]string, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) != 1 {
			continue
		}
		name, ok := row[0].(string)
		if !ok || name == "" {
			continue
		}
		services = append(services, name)
	}
	if len(services) == 0 || slices.Contains(services, service) {
		return false
	}
	const maxListedServices = 8
	shown := services
	suffix := ""
	if len(services) > maxListedServices {
		shown = services[:maxListedServices]
		suffix = ", ..."
	}
	_, _ = fmt.Fprintf(
		cmd.ErrOrStderr(),
		"Hint: service %q not found. Available services: %s.\n",
		service,
		strings.Join(shown, ", ")+suffix,
	)
	return true
}

func storedBoundsSQL(scope telemetryLatestScope) string {
	switch scope {
	case latestScopeTraces:
		return "select min(start_time)::varchar, max(end_time)::varchar from spans"
	case latestScopeLogs:
		return "select min(coalesce(nullif(timestamp, 0), observed_timestamp))::varchar, max(coalesce(nullif(timestamp, 0), observed_timestamp))::varchar from logs"
	case latestScopeMetrics:
		return "select min(timestamp)::varchar, max(timestamp)::varchar from metric_datapoints"
	case latestScopeAllTelemetry:
		return "select min(min_ns)::varchar, max(max_ns)::varchar from (" +
			"select start_time as min_ns, end_time as max_ns from spans " +
			"union all " +
			"select coalesce(nullif(timestamp, 0), observed_timestamp) as min_ns, coalesce(nullif(timestamp, 0), observed_timestamp) as max_ns from logs " +
			"union all " +
			"select timestamp as min_ns, timestamp as max_ns from metric_datapoints" +
			")"
	default:
		return ""
	}
}

func maybeWriteOutOfRangeWindowHint(
	cmd *cobra.Command,
	client *http.Client,
	endpoint string,
	window resolvedTelemetryWindow,
	scope telemetryLatestScope,
) bool {
	sqlText := storedBoundsSQL(scope)
	if sqlText == "" {
		return false
	}
	_, res, err := requestQuery(cmd.Context(), client, endpoint, sqlText, 1)
	if err != nil || len(res.Rows) != 1 || len(res.Rows[0]) != 2 {
		return false
	}
	minStr, minOK := res.Rows[0][0].(string)
	maxStr, maxOK := res.Rows[0][1].(string)
	if !minOK || !maxOK {
		return false
	}
	minNs, err := strconv.ParseUint(minStr, 10, 64)
	if err != nil {
		return false
	}
	maxNs, err := strconv.ParseUint(maxStr, 10, 64)
	if err != nil {
		return false
	}
	if (window.HasEnd && window.EndNs < minNs) || (window.HasStart && window.StartNs > maxNs) {
		_, _ = fmt.Fprintf(
			cmd.ErrOrStderr(),
			"Hint: no matching records in requested window. Stored %s spans %s to %s. Try --all-time or adjust --start or --end.\n",
			hintSignalLabel(scope),
			formatUnixNanoUTC(minNs),
			formatUnixNanoUTC(maxNs),
		)
		return true
	}
	return false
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

type telemetryWhereSpec struct {
	Scope string
	Key   string
	Value string
}

var knownAttributeScopes = []string{"span", "event", "link", "log", "datapoint", "exemplar", "metadata", "resource", "scope"}

func parseTelemetryWhere(rawValues []string, signalLabel string, allowedScopes []string) ([]telemetryWhereSpec, error) {
	specs := make([]telemetryWhereSpec, 0, len(rawValues))
	for _, raw := range rawValues {
		rawKey, value, ok := strings.Cut(raw, "=")
		key := strings.TrimSpace(rawKey)
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid --where %q: use key=value, for example --where http.request.method=GET", raw)
		}
		spec, err := parseTelemetryWhereKey(raw, key, value, signalLabel, allowedScopes)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func parseTelemetryWhereKey(raw, key, value, signalLabel string, allowedScopes []string) (telemetryWhereSpec, error) {
	for _, scope := range knownAttributeScopes {
		explicitPrefix := scope + ".attributes."
		if strings.HasPrefix(key, explicitPrefix) {
			if !slices.Contains(allowedScopes, scope) {
				return telemetryWhereSpec{}, fmt.Errorf("invalid --where %q: attribute scope %q is not valid for %s (valid scopes: %s)", raw, scope, signalLabel, strings.Join(allowedScopes, ", "))
			}
			attrKey := strings.TrimPrefix(key, explicitPrefix)
			if strings.TrimSpace(attrKey) == "" {
				return telemetryWhereSpec{}, fmt.Errorf("invalid --where %q: attribute key cannot be empty", raw)
			}
			return telemetryWhereSpec{Scope: scope, Key: attrKey, Value: value}, nil
		}
	}
	for _, scope := range knownAttributeScopes {
		shortPrefix := scope + "."
		if strings.HasPrefix(key, shortPrefix) {
			if !slices.Contains(allowedScopes, scope) {
				return telemetryWhereSpec{}, fmt.Errorf("invalid --where %q: attribute scope %q is not valid for %s (valid scopes: %s)", raw, scope, signalLabel, strings.Join(allowedScopes, ", "))
			}
			attrKey := strings.TrimPrefix(key, shortPrefix)
			if strings.TrimSpace(attrKey) == "" {
				return telemetryWhereSpec{}, fmt.Errorf("invalid --where %q: attribute key cannot be empty", raw)
			}
			return telemetryWhereSpec{Scope: scope, Key: attrKey, Value: value}, nil
		}
	}
	return telemetryWhereSpec{Key: key, Value: value}, nil
}

func telemetryAttributeCondition(id, scope, key, value string) map[string]any {
	return map[string]any{
		"id":   id,
		"type": "condition",
		"query": map[string]any{
			"field": map[string]any{
				"name":           key,
				"searchScope":    "attribute",
				"attributeScope": scope,
				"type":           "",
			},
			"fieldOperator": "=",
			"value":         value,
		},
	}
}

func telemetryWhereCondition(id, primaryScope string, spec telemetryWhereSpec) map[string]any {
	if spec.Scope != "" {
		return telemetryAttributeCondition(id, spec.Scope, spec.Key, spec.Value)
	}
	return map[string]any{
		"id":   id,
		"type": "group",
		"group": map[string]any{
			"logicalOperator": "OR",
			"children": []map[string]any{
				telemetryAttributeCondition(id+"-primary", primaryScope, spec.Key, spec.Value),
				telemetryAttributeCondition(id+"-resource", "resource", spec.Key, spec.Value),
			},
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
