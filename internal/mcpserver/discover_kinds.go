package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type discoverServiceRecord struct {
	ServiceIdentity  string `json:"serviceIdentity"`
	ServiceName      string `json:"serviceName"`
	ServiceNamespace string `json:"serviceNamespace"`
	TraceCount       uint64 `json:"traceCount"`
	SpanCount        uint64 `json:"spanCount"`
	ErrorSpanCount   uint64 `json:"errorSpanCount"`
	LogCount         uint64 `json:"logCount"`
	ErrorLogCount    uint64 `json:"errorLogCount"`
	MetricCount      uint64 `json:"metricCount"`
	DataPointCount   uint64 `json:"dataPointCount"`
	ExemplarCount    uint64 `json:"exemplarCount"`
}

func fetchDiscoverServiceRecords(ctx context.Context, ds DataSource, startStr, endStr, serviceName string, limit int) ([]discoverServiceRecord, error) {
	var q discovery.Query
	if startStr != "" {
		q.StartTime = &startStr
	}
	if endStr != "" {
		q.EndTime = &endStr
	}
	if serviceName != "" {
		q.Service = serviceName
	}
	var builder discovery.Builder
	sqlText := builder.Inline(builder.Services(q))
	raw, err := ds.CallRPC(ctx, "query", map[string]any{
		"sql":   sqlText,
		"limit": uint64(max(limit, 50)),
	})
	if err != nil {
		return nil, err
	}
	res, err := decodeQueryResult(raw)
	if err != nil {
		return nil, err
	}
	services := make([]discoverServiceRecord, 0, len(res.Rows))
	for _, row := range res.Rows {
		if len(row) != 1 || row[0] == nil {
			continue
		}
		entryRaw, err := json.Marshal(row[0])
		if err != nil {
			continue
		}
		var svc discoverServiceRecord
		if json.Unmarshal(entryRaw, &svc) != nil {
			continue
		}
		services = append(services, svc)
	}
	sort.Slice(services, func(i, j int) bool {
		errI := services[i].ErrorSpanCount + services[i].ErrorLogCount
		errJ := services[j].ErrorSpanCount + services[j].ErrorLogCount
		if errI != errJ {
			return errI > errJ
		}
		totI := services[i].SpanCount + services[i].LogCount + services[i].DataPointCount
		totJ := services[j].SpanCount + services[j].LogCount + services[j].DataPointCount
		if totI != totJ {
			return totI > totJ
		}
		return services[i].ServiceName < services[j].ServiceName
	})
	return services, nil
}

func formatDiscoverTruncatedFooter(shown, limit int, noun, filterHint string) string {
	if limit >= maxDiscoverLimit {
		return fmt.Sprintf("[%d %s shown (max limit %d). Narrow with %s to see more.]", shown, noun, maxDiscoverLimit, filterHint)
	}
	return fmt.Sprintf("[%d %s shown. Pass a higher limit (up to %d) or narrow with %s to see more.]", shown, noun, maxDiscoverLimit, filterHint)
}

func handleDiscoverServices(ctx context.Context, ds DataSource, win resolvedWindow, serviceName string, signals map[string]bool, signalsFiltered bool, limit int) *mcp.CallToolResult {
	fetchLimit := max(limit+1, 50)
	if signalsFiltered {
		fetchLimit = int(maxQueryLimit)
	}
	services, err := fetchDiscoverServiceRecords(ctx, ds, win.StartStr, win.EndStr, serviceName, fetchLimit)
	if err != nil {
		return toolError(fmt.Sprintf("discover_telemetry services failed: %v", err))
	}
	if signalsFiltered {
		filtered := make([]discoverServiceRecord, 0, len(services))
		for _, s := range services {
			keep := (signals["traces"] && (s.TraceCount > 0 || s.SpanCount > 0)) ||
				(signals["logs"] && s.LogCount > 0) ||
				(signals["metrics"] && (s.MetricCount > 0 || s.DataPointCount > 0))
			if keep {
				filtered = append(filtered, s)
			}
		}
		services = filtered
	}
	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	if len(services) == 0 {
		b.WriteString("Services: (none)")
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
	}
	truncated := len(services) > limit
	if truncated {
		services = services[:limit]
	}
	b.WriteString("Services:\n")
	for _, s := range services {
		label := strings.TrimSpace(s.ServiceName)
		if label == "" {
			label = "(unnamed)"
		}
		if ns := strings.TrimSpace(s.ServiceNamespace); ns != "" {
			label = ns + "/" + label
		}
		fmt.Fprintf(&b, "- %s | %d traces, %d spans (%d errors), %d logs (%d errors), %d metrics (%d datapoints)",
			escapeQueryDisplay(label), s.TraceCount, s.SpanCount, s.ErrorSpanCount, s.LogCount, s.ErrorLogCount, s.MetricCount, s.DataPointCount)
		if s.ServiceIdentity != "" {
			fmt.Fprintf(&b, " | id=%s", s.ServiceIdentity)
		}
		b.WriteByte('\n')
	}
	if truncated {
		b.WriteString(formatDiscoverTruncatedFooter(len(services), limit, "services", "serviceName, signals, or time bounds"))
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(b.String(), "\n")}}}
}

func handleDiscoverConnections(ctx context.Context, ds DataSource, win resolvedWindow, serviceName string, limit int) *mcp.CallToolResult {
	var refs []string
	if serviceName != "" {
		if norm, err := discovery.NormalizeServiceRef(serviceName); err == nil {
			refs = []string{norm}
		} else {
			svcs, svcErr := fetchDiscoverServiceRecords(ctx, ds, win.StartStr, win.EndStr, serviceName, 50)
			if svcErr != nil {
				return toolError(fmt.Sprintf("discover_telemetry connections failed resolving service %q: %v", serviceName, svcErr))
			}
			for _, s := range svcs {
				if s.ServiceIdentity != "" && (strings.EqualFold(s.ServiceName, serviceName) || strings.EqualFold(s.ServiceNamespace+"/"+s.ServiceName, serviceName)) {
					refs = append(refs, s.ServiceIdentity)
				}
			}
		}
	} else {
		svcs, svcErr := fetchDiscoverServiceRecords(ctx, ds, win.StartStr, win.EndStr, "", 16)
		if svcErr != nil {
			return toolError(fmt.Sprintf("discover_telemetry connections failed: %v", svcErr))
		}
		for i, s := range svcs {
			if i >= 16 {
				break
			}
			if s.ServiceIdentity != "" {
				refs = append(refs, s.ServiceIdentity)
			}
		}
	}

	type connEdge struct {
		SourceName     string
		TargetName     string
		SpanCount      uint64
		TraceCount     uint64
		ErrorSpanCount uint64
	}
	seen := make(map[string]bool)
	var edges []connEdge
	for _, ref := range refs {
		opts := map[string]any{
			"kind":            "connections",
			"serviceIdentity": ref,
			"limit":           min(limit, maxDiscoverLimit) + 1,
			"offset":          uint64(0),
		}
		if win.StartStr != "" {
			opts["startTime"] = win.StartStr
		}
		if win.EndStr != "" {
			opts["endTime"] = win.EndStr
		}
		raw, err := ds.CallRPC(ctx, "discoverTelemetry", map[string]any{"options": opts})
		if err != nil {
			return toolError(fmt.Sprintf("discover_telemetry connections failed: %v", err))
		}
		var page struct {
			Rows [][]json.RawMessage `json:"rows"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return toolError(fmt.Sprintf("decode connections: %v", err))
		}
		for _, row := range page.Rows {
			if len(row) != 1 {
				continue
			}
			var edge struct {
				Source struct {
					ServiceIdentity string `json:"serviceIdentity"`
					ServiceName     string `json:"serviceName"`
				} `json:"source"`
				Target struct {
					ServiceIdentity string `json:"serviceIdentity"`
					ServiceName     string `json:"serviceName"`
				} `json:"target"`
				SpanCount      uint64 `json:"spanCount"`
				TraceCount     uint64 `json:"traceCount"`
				ErrorSpanCount uint64 `json:"errorSpanCount"`
			}
			if json.Unmarshal(row[0], &edge) != nil {
				continue
			}
			key := edge.Source.ServiceIdentity + "->" + edge.Target.ServiceIdentity
			if seen[key] {
				continue
			}
			seen[key] = true
			edges = append(edges, connEdge{
				SourceName:     edge.Source.ServiceName,
				TargetName:     edge.Target.ServiceName,
				SpanCount:      edge.SpanCount,
				TraceCount:     edge.TraceCount,
				ErrorSpanCount: edge.ErrorSpanCount,
			})
		}
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].ErrorSpanCount != edges[j].ErrorSpanCount {
			return edges[i].ErrorSpanCount > edges[j].ErrorSpanCount
		}
		return edges[i].SpanCount > edges[j].SpanCount
	})
	truncated := len(edges) > limit
	if truncated {
		edges = edges[:limit]
	}

	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	if len(edges) == 0 {
		b.WriteString("Connections: (none)")
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
	}
	b.WriteString("Connections:\n")
	for _, e := range edges {
		fmt.Fprintf(&b, "- %s -> %s | %d spans, %d traces, %d errors\n",
			escapeQueryDisplay(e.SourceName), escapeQueryDisplay(e.TargetName), e.SpanCount, e.TraceCount, e.ErrorSpanCount)
	}
	if truncated {
		b.WriteString(formatDiscoverTruncatedFooter(len(edges), limit, "connections", "serviceName or time bounds"))
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(b.String(), "\n")}}}
}

func resolveDiscoverAttrSignal(signals []string) (string, error) {
	if len(signals) == 0 {
		return "", nil
	}
	if len(signals) > 1 {
		return "", fmt.Errorf("pass at most one signal for attribute discovery")
	}
	s := strings.ToLower(strings.TrimSpace(signals[0]))
	switch s {
	case "traces", "logs", "metrics":
		return s, nil
	default:
		return "", fmt.Errorf("invalid attribute signal %q: expected traces, logs, or metrics", signals[0])
	}
}

func handleDiscoverAttributeKeys(ctx context.Context, ds DataSource, win resolvedWindow, serviceName, signal, ownerType string, limit int) *mcp.CallToolResult {
	q := discovery.Query{StartTime: stringPtrIfNonEmpty(win.StartStr), EndTime: stringPtrIfNonEmpty(win.EndStr), Service: serviceName}
	var builder discovery.Builder
	records, err := builder.AttributeKeyRecords(q, signal, strings.TrimSpace(ownerType))
	if err != nil {
		return toolError(err.Error())
	}
	sqlText := builder.Inline(builder.AttributeKeys(q, records))
	raw, err := ds.CallRPC(ctx, "query", map[string]any{"sql": sqlText, "limit": uint64(limit + 1)})
	if err != nil {
		return toolError(fmt.Sprintf("discover_telemetry attributeKeys failed: %v", err))
	}
	res, err := decodeQueryResult(raw)
	if err != nil {
		return toolError(fmt.Sprintf("decode attributeKeys: %v", err))
	}
	truncated := res.Truncated || len(res.Rows) > limit
	if len(res.Rows) > limit {
		res.Rows = res.Rows[:limit]
	}
	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	if len(res.Rows) == 0 {
		b.WriteString("Attribute keys: (none)")
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
	}
	b.WriteString("Attribute keys:\n")
	shown := 0
	for _, row := range res.Rows {
		if len(row) != 1 || row[0] == nil {
			continue
		}
		entryRaw, _ := json.Marshal(row[0])
		var entry struct {
			Key     string `json:"key"`
			Kind    string `json:"kind"`
			FoundOn []struct {
				Signal    string `json:"signal"`
				OwnerType string `json:"ownerType"`
			} `json:"foundOn"`
		}
		if json.Unmarshal(entryRaw, &entry) != nil {
			continue
		}
		locs := make([]string, 0, len(entry.FoundOn))
		for _, loc := range entry.FoundOn {
			locs = append(locs, loc.Signal+"/"+loc.OwnerType)
		}
		fmt.Fprintf(&b, "- %s (%s) | %s\n", escapeQueryDisplay(entry.Key), escapeQueryDisplay(entry.Kind), strings.Join(locs, ", "))
		shown++
	}
	if truncated {
		b.WriteString(formatDiscoverTruncatedFooter(shown, limit, "attribute keys", "serviceName, signals, ownerType, or time bounds"))
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(b.String(), "\n")}}}
}

func handleDiscoverAttributeValues(ctx context.Context, ds DataSource, win resolvedWindow, serviceName, signal, ownerType, attrKey string, limit int) *mcp.CallToolResult {
	q := discovery.Query{StartTime: stringPtrIfNonEmpty(win.StartStr), EndTime: stringPtrIfNonEmpty(win.EndStr), Service: serviceName}
	var builder discovery.Builder
	records, err := builder.AttributeRecords(q, signal, strings.TrimSpace(ownerType))
	if err != nil {
		return toolError(err.Error())
	}
	sqlText := builder.Inline(builder.AttributeValues(q, records, attrKey))
	raw, err := ds.CallRPC(ctx, "query", map[string]any{"sql": sqlText, "limit": uint64(limit + 1)})
	if err != nil {
		return toolError(fmt.Sprintf("discover_telemetry attributeValues failed: %v", err))
	}
	res, err := decodeQueryResult(raw)
	if err != nil {
		return toolError(fmt.Sprintf("decode attributeValues: %v", err))
	}
	truncated := res.Truncated || len(res.Rows) > limit
	if len(res.Rows) > limit {
		res.Rows = res.Rows[:limit]
	}
	var b strings.Builder
	if winLine := formatWindowLine(win); winLine != "" {
		b.WriteString(winLine)
		b.WriteByte('\n')
	}
	if len(res.Rows) == 0 {
		fmt.Fprintf(&b, "Attribute values for %s: (none)", escapeQueryDisplay(attrKey))
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}
	}
	fmt.Fprintf(&b, "Attribute values for %s:\n", escapeQueryDisplay(attrKey))
	shown := 0
	for _, row := range res.Rows {
		if len(row) != 1 || row[0] == nil {
			continue
		}
		entryRaw, _ := json.Marshal(row[0])
		var entry struct {
			Value             json.RawMessage `json:"value"`
			Count             uint64          `json:"count"`
			RelativeFrequency float64         `json:"relativeFrequency"`
		}
		if json.Unmarshal(entryRaw, &entry) != nil {
			continue
		}
		fmt.Fprintf(&b, "- %s | %d (%.1f%%)\n", escapeQueryDisplay(string(entry.Value)), entry.Count, entry.RelativeFrequency*100)
		shown++
	}
	if truncated {
		b.WriteString(formatDiscoverTruncatedFooter(shown, limit, "attribute values", "serviceName, signals, ownerType, or time bounds"))
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(b.String(), "\n")}}}
}

func stringPtrIfNonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func fetchDiscoverServices(ctx context.Context, ds DataSource, startStr, endStr, serviceName string, cap int) []string {
	services, err := fetchDiscoverServiceRecords(ctx, ds, startStr, endStr, serviceName, cap)
	if err != nil || len(services) == 0 {
		return nil
	}
	lines := make([]string, 0, len(services))
	for _, s := range services {
		label := strings.TrimSpace(s.ServiceName)
		if label == "" {
			label = "(unnamed)"
		}
		if ns := strings.TrimSpace(s.ServiceNamespace); ns != "" {
			label = ns + "/" + label
		}
		lines = append(lines, fmt.Sprintf("- %s | %d spans (%d errors), %d logs (%d errors), %d metrics",
			escapeQueryDisplay(label), s.SpanCount, s.ErrorSpanCount, s.LogCount, s.ErrorLogCount, s.MetricCount))
	}
	return lines
}
