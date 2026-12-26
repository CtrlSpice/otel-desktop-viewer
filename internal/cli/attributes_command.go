package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"github.com/spf13/cobra"
)

type attributeLocation struct {
	Signal    string `json:"signal"`
	OwnerType string `json:"ownerType"`
}

type attributeSearchQuery struct {
	telemetrySearchQuery
	builder discovery.Builder
	records string
}

type attributeKey struct {
	Key     string              `json:"key"`
	Kind    string              `json:"kind"`
	FoundOn []attributeLocation `json:"foundOn"`
}

type attributeFrequency struct {
	Value             json.RawMessage     `json:"value"`
	FoundOn           []attributeLocation `json:"foundOn"`
	Count             uint64              `json:"count"`
	Denominator       uint64              `json:"denominator"`
	RelativeFrequency float64             `json:"relativeFrequency"`
}

type attributeKeysResult struct {
	Keys      []attributeKey `json:"keys"`
	Truncated bool           `json:"truncated"`
}

type attributeValuesResult struct {
	Key       string               `json:"key"`
	Values    []attributeFrequency `json:"values"`
	Truncated bool                 `json:"truncated"`
}

func newAttributesCommand(client *http.Client, now func() time.Time) *cobra.Command {
	var endpoint string
	cmd := &cobra.Command{
		Use:   "attributes",
		Short: "🏷️ Discover attribute keys and values",
		Long:  "🏷️ Discover attributes in a running viewer, keeping received kinds and owner associations.",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.PersistentFlags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Viewer HTTP URL")
	cmd.AddCommand(newAttributeKeysCommand(client, now), newAttributeValuesCommand(client, now))
	return cmd
}

func newAttributeKeysCommand(client *http.Client, now func() time.Time) *cobra.Command {
	options := telemetrySearchOptions{}
	var signal, ownerType string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "keys",
		Short: "🔑 List distinct attribute keys and kinds",
		Long: "🔑 List each distinct attribute key and received kind once, with the locations where it occurs. " +
			"Searches all signals and owners in the last hour and returns up to 25 key/kind pairs. Narrow by signal, owner or both.",
		Example: "  otel-desktop-viewer attributes keys\n" +
			"  otel-desktop-viewer attributes keys --signal logs --owner-type log --service checkout --since 30m --json\n" +
			"  otel-desktop-viewer attributes keys --signal metrics --owner-type scope --json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceUsage, cmd.SilenceErrors = true, true
			endpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			query, window, err := resolveAttributeSearch(cmd, client, endpoint, options, signal, ownerType, true, now())
			if err != nil {
				return err
			}
			_, result, err := requestQuery(cmd.Context(), client, endpoint, attributeKeysSQL(query), uint64(query.Limit))
			if err != nil {
				return err
			}
			keys := make([]attributeKey, 0, len(result.Rows))
			for _, row := range result.Rows {
				var key attributeKey
				if err := decodeAttributeEntry(row, &key); err != nil {
					return err
				}
				keys = append(keys, key)
			}
			scope := latestScopeForAttributeFilter(normalizeAttributeSignal(signal), ownerType)
			if jsonOutput {
				if err := json.NewEncoder(cmd.OutOrStdout()).Encode(attributeKeysResult{Keys: keys, Truncated: result.Truncated}); err != nil {
					return err
				}
				maybeWriteTruncationNote(cmd, len(keys), result.Truncated)
				maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(keys), scope, options.Service != "" || signal != "" || ownerType != "")
				return nil
			}
			rows := make([][]any, 0, len(keys))
			for _, key := range keys {
				rows = append(rows, []any{key.Key, key.Kind, key.FoundOn})
			}
			if _, err := io.WriteString(cmd.OutOrStdout(), formatQueryColumns(queryResult{
				Columns: []queryColumn{{Name: "key"}, {Name: "kind"}, {Name: "foundOn"}},
				Rows:    rows, Truncated: result.Truncated,
			})); err != nil {
				return err
			}
			maybeWriteTruncationNote(cmd, len(keys), result.Truncated)
			maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(keys), scope, options.Service != "" || signal != "" || ownerType != "")
			return nil
		},
	}
	addAttributeFlags(cmd, &options, &signal, &ownerType, &jsonOutput)
	return cmd
}

func newAttributeValuesCommand(client *http.Client, now func() time.Time) *cobra.Command {
	options := telemetrySearchOptions{}
	var signal, ownerType string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "values <key>",
		Short: "🏷️ Count exact typed values for one attribute key",
		Long: "🏷️ Rank distinct typed values for one attribute key by matching record count across selected signals and owners. " +
			"Defaults to the last hour and up to 25 values, with --json keeping tagged values and counts.",
		Example: "  otel-desktop-viewer attributes values http.method\n" +
			"  otel-desktop-viewer attributes values http.method --service checkout --limit 10 --json\n" +
			"  otel-desktop-viewer attributes values region --signal metrics --owner-type resource --json",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cmd.SilenceUsage, cmd.SilenceErrors = true, true
			endpoint := resolveCommandEndpoint(cmd, options.Endpoint)
			query, window, err := resolveAttributeSearch(cmd, client, endpoint, options, signal, ownerType, false, now())
			if err != nil {
				return err
			}
			_, result, err := requestQuery(cmd.Context(), client, endpoint, attributeValuesSQL(query, args[0]), uint64(query.Limit))
			if err != nil {
				return err
			}
			values := make([]attributeFrequency, 0, len(result.Rows))
			for _, row := range result.Rows {
				var value attributeFrequency
				if err := decodeAttributeEntry(row, &value); err != nil {
					return err
				}
				values = append(values, value)
			}
			scope := latestScopeForAttributeFilter(normalizeAttributeSignal(signal), ownerType)
			if jsonOutput {
				if err := json.NewEncoder(cmd.OutOrStdout()).Encode(attributeValuesResult{Key: args[0], Values: values, Truncated: result.Truncated}); err != nil {
					return err
				}
				maybeWriteTruncationNote(cmd, len(values), result.Truncated)
				maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(values), scope, true)
				return nil
			}
			rows := make([][]any, 0, len(values))
			for _, value := range values {
				var tagged struct {
					Kind  string          `json:"kind"`
					Value json.RawMessage `json:"value"`
				}
				if err := decodeExactJSON(value.Value, &tagged); err != nil {
					return fmt.Errorf("decode attribute value: %w", err)
				}
				rows = append(rows, []any{tagged.Value, tagged.Kind, value.Count, strconv.FormatFloat(value.RelativeFrequency*100, 'f', 2, 64) + "%", value.FoundOn})
			}
			if _, err := io.WriteString(cmd.OutOrStdout(), formatQueryColumns(queryResult{
				Columns: []queryColumn{{Name: "value"}, {Name: "kind"}, {Name: "count"}, {Name: "percentage"}, {Name: "foundOn"}},
				Rows:    rows, Truncated: result.Truncated,
			})); err != nil {
				return err
			}
			maybeWriteTruncationNote(cmd, len(values), result.Truncated)
			maybeWriteEmptyWindowHint(cmd, client, endpoint, options, window, len(values), scope, true)
			return nil
		},
	}
	addAttributeFlags(cmd, &options, &signal, &ownerType, &jsonOutput)
	return cmd
}

func addAttributeFlags(cmd *cobra.Command, options *telemetrySearchOptions, signal, ownerType *string, jsonOutput *bool) {
	addTelemetrySearchFlagsWithoutEndpoint(cmd, options, jsonOutput)
	cmd.Flags().Lookup("service").Usage = "Only records for this service"
	cmd.Flags().Lookup("json").Usage = "Emit JSON with truncation"
	cmd.Flags().StringVar(signal, "signal", "", "Limit to one signal: traces, logs or metrics")
	cmd.Flags().StringVar(ownerType, "owner-type", "", "Limit to one owner: span/event/link (traces), log (logs), datapoint/exemplar/metadata (metrics), resource or scope")
}

func normalizeAttributeSignal(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "trace", "traces", "span", "spans":
		return "traces"
	case "log", "logs":
		return "logs"
	case "metric", "metrics":
		return "metrics"
	default:
		return raw
	}
}

func latestScopeForAttributeFilter(signal, ownerType string) telemetryLatestScope {
	if scope := latestScopeForAttributeSignal(signal); scope != latestScopeAllTelemetry {
		return scope
	}
	switch strings.ToLower(strings.TrimSpace(ownerType)) {
	case "span", "event", "link":
		return latestScopeTraces
	case "log":
		return latestScopeLogs
	case "datapoint", "exemplar", "metadata":
		return latestScopeMetrics
	default:
		return latestScopeAllTelemetry
	}
}

func resolveAttributeSearch(cmd *cobra.Command, client *http.Client, endpoint string, options telemetrySearchOptions, signal, ownerType string, keysOnly bool, now time.Time) (attributeSearchQuery, resolvedTelemetryWindow, error) {
	if signal == "" && cmd.Flags().Changed("signal") {
		return attributeSearchQuery{}, resolvedTelemetryWindow{}, fmt.Errorf("--signal cannot be empty. Try: otel-desktop-viewer attributes keys --signal traces --all-time")
	}
	signal = normalizeAttributeSignal(signal)
	if ownerType == "" && cmd.Flags().Changed("owner-type") {
		return attributeSearchQuery{}, resolvedTelemetryWindow{}, fmt.Errorf("--owner-type cannot be empty. Try: otel-desktop-viewer attributes keys --owner-type span --all-time")
	}
	flags := telemetryWindowFlagsFromCommand(cmd, false)
	if _, err := validateTelemetryWindowOptions(options, flags); err != nil {
		return attributeSearchQuery{}, resolvedTelemetryWindow{}, err
	}
	var b discovery.Builder
	// Validate --signal and --owner-type offline before fetching stats for --anchor latest.
	if keysOnly {
		if _, err := b.AttributeKeyRecords(discovery.Query{}, signal, ownerType); err != nil {
			return attributeSearchQuery{}, resolvedTelemetryWindow{}, fmt.Errorf("%w. Try: otel-desktop-viewer attributes keys --signal traces --owner-type span --all-time", err)
		}
	} else {
		if _, err := b.AttributeRecords(discovery.Query{}, signal, ownerType); err != nil {
			return attributeSearchQuery{}, resolvedTelemetryWindow{}, fmt.Errorf("%w. Try: otel-desktop-viewer attributes values http.method --signal traces --owner-type span --all-time", err)
		}
	}
	window, err := resolveTelemetryWindowForCommand(cmd.Context(), client, endpoint, options, flags, now, latestScopeForAttributeFilter(signal, ownerType))
	if err != nil {
		return attributeSearchQuery{}, resolvedTelemetryWindow{}, err
	}
	var records string
	if keysOnly {
		records, err = b.AttributeKeyRecords(discoveryQuery(window.Query), signal, ownerType)
	} else {
		records, err = b.AttributeRecords(discoveryQuery(window.Query), signal, ownerType)
	}
	return attributeSearchQuery{telemetrySearchQuery: window.Query, builder: b, records: records}, window, err
}

func decodeAttributeEntry(row []any, entry any) error {
	if len(row) != 1 || row[0] == nil {
		return fmt.Errorf("decode attribute result: expected one non-null entry per row")
	}
	raw, err := json.Marshal(row[0])
	if err != nil {
		return fmt.Errorf("decode attribute result: %w", err)
	}
	if err := decodeExactJSON(raw, entry); err != nil {
		return fmt.Errorf("decode attribute result: %w", err)
	}
	return nil
}

func discoveryQuery(query telemetrySearchQuery) discovery.Query {
	return discovery.Query{StartTime: query.StartTime, EndTime: query.EndTime, Service: query.Service}
}

func attributeKeysSQL(query attributeSearchQuery) string {
	return query.builder.Inline(query.builder.AttributeKeys(discoveryQuery(query.telemetrySearchQuery), query.records))
}

func attributeValuesSQL(query attributeSearchQuery, key string) string {
	return query.builder.Inline(query.builder.AttributeValues(discoveryQuery(query.telemetrySearchQuery), query.records, key))
}
