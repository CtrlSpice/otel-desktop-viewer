package mcpserver

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/CtrlSpice/otel-desktop-viewer/skills"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	AppResourceURI     = "ui://otel-desktop-viewer/canvas.html"
	GuideResourceURI   = "otel://guide"
	IRGuideResourceURI = "otel://ir-guide"

	ToolDiscover        = "discover_telemetry"
	ToolSearchTraces    = "search_traces"
	ToolGetTrace        = "get_trace"
	ToolSearchLogs      = "search_logs"
	ToolGetLog          = "get_log"
	ToolSearchMetrics   = "search_metrics"
	ToolGetMetric       = "get_metric"
	ToolSearchEvals     = "search_evals"
	ToolGetEval         = "get_eval"
	ToolQuery           = "query_telemetry"
	ToolDraw            = "draw_telemetry"
	ToolInspectSpan     = "inspect_span"
	ToolInspectEvalCase = "inspect_eval_case"
	ToolInspectEvalStep = "inspect_eval_step"
	ToolFetchArrowFrame = "fetch_arrow_frame"

	mcpAppsExtensionKey = "io.modelcontextprotocol/ui"
	mcpAppsMIMEType     = "text/html;profile=mcp-app"
)

func isUIOnlyTool(name string) bool {
	switch name {
	case ToolDraw, ToolInspectSpan, ToolInspectEvalCase, ToolInspectEvalStep, ToolFetchArrowFrame:
		return true
	default:
		return false
	}
}

func isUIOnlyResource(uri string) bool {
	return uri == AppResourceURI || uri == IRGuideResourceURI
}

func clientSupportsMCPApps(params *mcp.InitializeParams) bool {
	if params == nil || params.Capabilities == nil {
		return false
	}
	var raw any
	var found bool
	if params.Capabilities.Extensions != nil {
		raw, found = params.Capabilities.Extensions[mcpAppsExtensionKey]
	}
	if !found && params.Capabilities.Experimental != nil {
		raw, found = params.Capabilities.Experimental[mcpAppsExtensionKey]
	}
	if !found {
		return false
	}
	ext, ok := raw.(map[string]any)
	if !ok || ext == nil {
		return false
	}
	mimeRaw, hasMIME := ext["mimeTypes"]
	if !hasMIME {
		return true
	}
	switch mimes := mimeRaw.(type) {
	case []string:
		for _, m := range mimes {
			if m == mcpAppsMIMEType {
				return true
			}
		}
		return false
	case []any:
		for _, item := range mimes {
			if m, ok := item.(string); ok && m == mcpAppsMIMEType {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func sessionSupportsUI(req mcp.Request) bool {
	if initParams, ok := req.GetParams().(*mcp.InitializeParams); ok && initParams != nil {
		return clientSupportsMCPApps(initParams)
	}
	if ss, ok := req.GetSession().(*mcp.ServerSession); ok && ss != nil {
		return clientSupportsMCPApps(ss.InitializeParams())
	}
	return false
}

type Option func(*config)

type config struct {
	version        string
	maxInlineBytes int
	queryTimeout   time.Duration
	maxQueryBytes  int
	useLocalTZ     bool
}

// WithQueryTimeout overrides the default execution timeout for query_telemetry.
func WithQueryTimeout(d time.Duration) Option {
	return func(c *config) {
		if d > 0 {
			c.queryTimeout = d
		}
	}
}

// WithMaxQueryBytes overrides the default formatted response cap for query_telemetry.
func WithMaxQueryBytes(limit int) Option {
	return func(c *config) {
		if limit > 0 {
			c.maxQueryBytes = limit
		}
	}
}

// WithLocalTimezone aligns store-side metric buckets to the viewer host's local timezone.
func WithLocalTimezone() Option {
	return func(c *config) {
		c.useLocalTZ = true
	}
}

// WithVersion sets the MCP implementation version reported during initialize.
func WithVersion(version string) Option {
	return func(c *config) {
		if strings.TrimSpace(version) != "" {
			c.version = version
		}
	}
}

// WithMaxInlineBytes overrides the inline base64 spill threshold (used in tests).
func WithMaxInlineBytes(limit int) Option {
	return func(c *config) {
		if limit > 0 {
			c.maxInlineBytes = limit
		}
	}
}

// NewServer constructs an MCP server wired to the given DataSource.
// The same server works over both Streamable HTTP (/mcp) and stdio.
func NewServer(ds DataSource, opts ...Option) *mcp.Server {
	cfg := config{
		version:        "dev",
		maxInlineBytes: defaultMaxInlineBytes,
		queryTimeout:   defaultQueryTimeout,
		maxQueryBytes:  defaultMaxQueryBytes,
	}
	for _, opt := range opts {
		opt(&cfg)
	}

	cache := newArrowCache(defaultMaxCacheItems, defaultMaxCacheBytes)
	resolver := NewResolver(ds, cache, cfg.maxInlineBytes)
	if cfg.useLocalTZ {
		resolver.SetLocalTimezone(true)
	}

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "otel-desktop-viewer",
		Version: cfg.version,
	}, &mcp.ServerOptions{
		Instructions: skills.MCPInstructions(),
	})

	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/call" {
				if params, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && params != nil {
					if isUIOnlyTool(params.Name) && !sessionSupportsUI(req) {
						return toolError(fmt.Sprintf("%s requires a client that advertises MCP Apps UI support (%s)", params.Name, mcpAppsExtensionKey)), nil
					}
				}
			}
			if method == "resources/read" {
				if params, ok := req.GetParams().(*mcp.ReadResourceParams); ok && params != nil {
					if isUIOnlyResource(params.URI) && !sessionSupportsUI(req) {
						return nil, fmt.Errorf("%s requires a client that advertises MCP Apps UI support (%s)", params.URI, mcpAppsExtensionKey)
					}
				}
			}
			res, err := next(ctx, method, req)
			if err != nil {
				return res, err
			}
			if sessionSupportsUI(req) {
				return res, nil
			}
			switch r := res.(type) {
			case *mcp.InitializeResult:
				copied := *r
				copied.Instructions = skills.MCPInstructionsNoUI()
				return &copied, nil
			case *mcp.DiscoverResult:
				copied := *r
				copied.Instructions = skills.MCPInstructionsNoUI()
				return &copied, nil
			case *mcp.ListToolsResult:
				copied := *r
				filtered := make([]*mcp.Tool, 0, len(r.Tools))
				for _, t := range r.Tools {
					if t != nil && !isUIOnlyTool(t.Name) {
						filtered = append(filtered, t)
					}
				}
				copied.Tools = filtered
				return &copied, nil
			case *mcp.ListResourcesResult:
				copied := *r
				filtered := make([]*mcp.Resource, 0, len(r.Resources))
				for _, resource := range r.Resources {
					if resource != nil && !isUIOnlyResource(resource.URI) {
						filtered = append(filtered, resource)
					}
				}
				copied.Resources = filtered
				return &copied, nil
			}
			return res, nil
		}
	})

	registerResources(server)
	registerTools(server, ds, resolver, cache, cfg)
	return server
}

func registerResources(server *mcp.Server) {
	server.AddResource(&mcp.Resource{
		URI:         AppResourceURI,
		Name:        "otel-desktop-viewer-canvas",
		Title:       "OTel Desktop Viewer Canvas",
		Description: "Interactive Svelte MCP App rendering deterministic telemetry visuals.",
		MIMEType:    "text/html;profile=mcp-app",
		Meta: mcp.Meta{
			"ui": map[string]any{
				"prefersBorder": false,
			},
		},
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{
					URI:      req.Params.URI,
					MIMEType: "text/html;profile=mcp-app",
					Text:     AppHTML(),
				},
			},
		}, nil
	})

	server.AddResource(&mcp.Resource{
		URI:         GuideResourceURI,
		Name:        "otel-desktop-viewer-guide",
		Title:       "OTel Desktop Viewer MCP SQL Guide",
		Description: "Compact DuckDB schema, VARIANT helpers, cumulative counter lag() SQL, and evaluation tables for query_telemetry.",
		MIMEType:    "text/markdown",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{
					URI:      req.Params.URI,
					MIMEType: "text/markdown",
					Text:     skills.MCPGuide(),
				},
			},
		}, nil
	})

	server.AddResource(&mcp.Resource{
		URI:         IRGuideResourceURI,
		Name:        "otel-desktop-viewer-ir-guide",
		Title:       "OTel Desktop Viewer Draw Spec Guide",
		Description: "Reference examples for authoring draw_telemetry specs.",
		MIMEType:    "text/markdown",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{
					URI:      req.Params.URI,
					MIMEType: "text/markdown",
					Text:     IRGuide(),
				},
			},
		}, nil
	})
}

func readOnlyToolAnnotations() *mcp.ToolAnnotations {
	destructive := false
	openWorld := false
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: &destructive,
		IdempotentHint:  true,
		OpenWorldHint:   &openWorld,
	}
}

func registerTools(server *mcp.Server, ds DataSource, resolver *Resolver, cache *arrowCache, cfg config) {
	server.AddTool(&mcp.Tool{
		Name:        ToolDiscover,
		Title:       "Discover Telemetry",
		Description: "Orient on stored telemetry (default 1h at latest, evals all time). Kinds: overview (default), services, connections, attributeKeys, attributeValues (needs attributeKey). Time: startTime/endTime (RFC3339 or Unix ns), since, anchor (latest, now, latest-1h), allTime.",
		InputSchema: discoverTelemetryInputSchema,
		Annotations: readOnlyToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return handleDiscoverTelemetry(ctx, ds, req.Params.Arguments, sessionSupportsUI(req)), nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolSearchTraces,
		Title:       "Search Traces",
		Description: "Filter trace summaries (default 1h at latest). Supports serviceName, name, status, minDuration, where, and time bounds. Shows rootService and errorServices.",
		InputSchema: searchTracesInputSchema,
		Annotations: readOnlyToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return handleSearchTraces(ctx, ds, req.Params.Arguments, cfg.maxQueryBytes), nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolGetTrace,
		Title:       "Get Trace",
		Description: "Get one trace (spans with selfDuration and linked logs) by traceId, or one span with attributes, events, links, and logs by spanId (optional traceId).",
		InputSchema: getTraceInputSchema,
		Annotations: readOnlyToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return handleGetTrace(ctx, ds, req.Params.Arguments, cfg.maxQueryBytes), nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolSearchLogs,
		Title:       "Search Logs",
		Description: "Search logs or aggregate counts (default 1h at latest, all stored when traceId or spanId is set). Use countOnly, groupBy, or step for server-side counts.",
		InputSchema: searchLogsInputSchema,
		Annotations: readOnlyToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return handleSearchLogs(ctx, ds, req.Params.Arguments, cfg.maxQueryBytes), nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolGetLog,
		Title:       "Get Log",
		Description: "Get one complete log with full body, attributes, resource, and scope by logRef.",
		InputSchema: getLogInputSchema,
		Annotations: readOnlyToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return handleGetLog(ctx, ds, req.Params.Arguments), nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolSearchMetrics,
		Title:       "Search Metrics",
		Description: "Find metrics and metadata (default 1h at latest). Supports serviceName, name, where, and time bounds.",
		InputSchema: searchMetricsInputSchema,
		Annotations: readOnlyToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return handleSearchMetrics(ctx, ds, req.Params.Arguments, cfg.maxQueryBytes), nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolGetMetric,
		Title:       "Get Metric",
		Description: "Requires name, metricRef, or seriesRef. Compute reset-safe counter rates, increases, histogram quantiles, peaks, grouping, and cross-service rollups (default mode: summary, all stored time). Pass name (not metricRef) for cross-service rollups. Modes: summary, metadata (list series), datapoints.",
		InputSchema: getMetricInputSchema,
		Annotations: readOnlyToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return handleGetMetric(ctx, ds, req.Params.Arguments, cfg.maxQueryBytes), nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolSearchEvals,
		Title:       "Search Evals",
		Description: "Search imported evaluation runs, dataset overviews, step error facets, or local tags (default all stored time, kind: runs). Kinds: runs, overview (optional caseKey), errors (runIds or filters), tags.",
		InputSchema: searchEvalsInputSchema,
		Annotations: readOnlyToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return handleSearchEvals(ctx, ds, req.Params.Arguments, cfg.maxQueryBytes), nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolGetEval,
		Title:       "Get Eval",
		Description: "Inspect one evaluation run, compare 2+ runs side by side, inspect one case across runs (caseId), or inspect one step (stepId).",
		InputSchema: getEvalInputSchema,
		Annotations: readOnlyToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return handleGetEval(ctx, ds, req.Params.Arguments, cfg.maxQueryBytes), nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolQuery,
		Title:       "Query Telemetry",
		Description: "Last-mile read-only DuckDB SQL (SELECT, WITH...SELECT, SHOW, DESCRIBE, limit 25..500, 10s, 64 KiB) for custom joins or analysis beyond search_*/get_*. Tables: spans(trace_id, span_id, parent_span_id, service_name, name, start_time, end_time, status_code 0/1/2, attributes), logs(id, timestamp, trace_id, span_id, service_name, severity_text, body, attributes), metrics(id, name, unit, metric_type, aggregation_temporality, service_name), metric_series(id, metric_id, attributes, join metrics), metric_datapoints(metric_id, series_id, timestamp, double_value, int_value, count, sum, bucket_counts, explicit_bounds), events, links, exemplars, eval_* (DESCRIBE <table>). Helpers: trace_id_wire(trace_id), span_id_wire(span_id), otel_value_text(attributes['key']), otel_value_text(body), epoch_ns('YYYY-MM-DDTHH:MM:SSZ'), to_timestamp(ts/1e9), histogram_quantile(q, explicit_bounds, bucket_counts), lag() for cumulative counters. See otel://guide.",
		InputSchema: queryTelemetryInputSchema,
		Annotations: readOnlyToolAnnotations(),
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return handleQueryTelemetry(ctx, ds, req.Params.Arguments, cfg.queryTimeout, cfg.maxQueryBytes), nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolDraw,
		Title:       "Draw Telemetry",
		Description: "Render DuckDB-backed visuals from stored IDs and filters, never inline datapoints. Kinds and required ref: overview_bubble(signal: home|traces|logs|metrics), service_map(ref: {}), trace_waterfall(traceId), metric_chart(metricRef), eval_pareto(ref: {}), eval_run_tree(baseRunId), eval_step_chart(runIds, caseId). See otel://ir-guide for optional filters, overlays, and examples.",
		InputSchema: illustrateInputSchema,
		Annotations: readOnlyToolAnnotations(),
		Meta: mcp.Meta{
			"ui": map[string]any{
				"resourceUri": AppResourceURI,
			},
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		spec, err := DecodeAndValidateSpec(req.Params.Arguments)
		if err != nil {
			return toolError(err.Error()), nil
		}
		resolved := resolver.Resolve(ctx, spec)
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: FormatFallbackText(resolved)},
			},
			StructuredContent: resolved,
		}, nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolInspectSpan,
		Title:       "Inspect Span",
		Description: "App-only helper to load full span details on click inside the waterfall.",
		InputSchema: inspectSpanInputSchema,
		Annotations: readOnlyToolAnnotations(),
		Meta: mcp.Meta{
			"ui": map[string]any{
				"visibility": []string{"app"},
			},
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			TraceID string `json:"traceId"`
			SpanID  string `json:"spanId"`
		}
		if err := decodeStrictJSON(req.Params.Arguments, &args); err != nil {
			return toolError(fmt.Sprintf("invalid inspect_span arguments: %v", err)), nil
		}
		traceID, err := normalizeHexID(args.TraceID, 32)
		if err != nil {
			return toolError(fmt.Sprintf("traceId: %v", err)), nil
		}
		spanID, err := normalizeHexID(args.SpanID, 16)
		if err != nil {
			return toolError(fmt.Sprintf("spanId: %v", err)), nil
		}
		arrowBytes, _, err := ds.ReadArrow(ctx, "getSpan", map[string]any{
			"traceId": traceID,
			"spanId":  spanID,
		})
		if err != nil {
			return toolError(fmt.Sprintf("inspect_span failed: %v", err)), nil
		}
		sc := map[string]any{
			"traceId": traceID,
			"spanId":  spanID,
		}
		if base64.StdEncoding.EncodedLen(len(arrowBytes)) > resolver.maxInlineBytes {
			handleID, err := cache.Put(arrowBytes)
			if err != nil {
				return toolError(fmt.Sprintf("inspect_span failed: %v", err)), nil
			}
			sc["encoding"] = string(EncodingArrowHandle)
			sc["spanHandleId"] = handleID
		} else {
			sc["encoding"] = string(EncodingArrowBase64)
			sc["spanFrame"] = base64.StdEncoding.EncodeToString(arrowBytes)
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: fmt.Sprintf("Loaded span %s in trace %s", shortID(spanID), shortID(traceID))},
			},
			StructuredContent: sc,
		}, nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolInspectEvalCase,
		Title:       "Inspect Eval Case",
		Description: "App-only helper to load full evaluation case details and steps on click inside the eval run tree.",
		InputSchema: inspectEvalCaseInputSchema,
		Annotations: readOnlyToolAnnotations(),
		Meta: mcp.Meta{
			"ui": map[string]any{
				"visibility": []string{"app"},
			},
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			RunIDs []string `json:"runIds"`
			CaseID string   `json:"caseId"`
		}
		if err := decodeStrictJSON(req.Params.Arguments, &args); err != nil {
			return toolError(fmt.Sprintf("invalid inspect_eval_case arguments: %v", err)), nil
		}
		if len(args.RunIDs) == 0 {
			return toolError("runIds: at least 1 runId is required"), nil
		}
		runIDs, err := normalizeUUIDList(args.RunIDs, "runIds", MaxEvalStepChartRunIDs, evalRunIDHint)
		if err != nil {
			return toolError(err.Error()), nil
		}
		caseID := strings.TrimSpace(args.CaseID)
		if caseID == "" || len(caseID) > MaxEvalCaseIDLength {
			return toolError(fmt.Sprintf("caseId: must be 1 to %d characters", MaxEvalCaseIDLength)), nil
		}
		arrowBytes, _, err := ds.ReadArrow(ctx, "getEvalCase", []any{runIDs, caseID})
		if err != nil {
			return toolError(fmt.Sprintf("inspect_eval_case failed: %v", err)), nil
		}
		sc := map[string]any{
			"runIds": runIDs,
			"caseId": caseID,
		}
		if base64.StdEncoding.EncodedLen(len(arrowBytes)) > resolver.maxInlineBytes {
			handleID, err := cache.Put(arrowBytes)
			if err != nil {
				return toolError(fmt.Sprintf("inspect_eval_case failed: %v", err)), nil
			}
			sc["encoding"] = string(EncodingArrowHandle)
			sc["caseHandleId"] = handleID
		} else {
			sc["encoding"] = string(EncodingArrowBase64)
			sc["caseFrame"] = base64.StdEncoding.EncodeToString(arrowBytes)
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: fmt.Sprintf("Loaded eval case %s across %d run(s)", caseID, len(runIDs))},
			},
			StructuredContent: sc,
		}, nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolInspectEvalStep,
		Title:       "Inspect Eval Step",
		Description: "App-only helper to load full evaluation step input, output, and extras payloads on click.",
		InputSchema: inspectEvalStepInputSchema,
		Annotations: readOnlyToolAnnotations(),
		Meta: mcp.Meta{
			"ui": map[string]any{
				"visibility": []string{"app"},
			},
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			RunID  string `json:"runId"`
			StepID string `json:"stepId"`
		}
		if err := decodeStrictJSON(req.Params.Arguments, &args); err != nil {
			return toolError(fmt.Sprintf("invalid inspect_eval_step arguments: %v", err)), nil
		}
		stepID := strings.TrimSpace(args.StepID)
		if stepID == "" || len(stepID) > MaxEvalCaseIDLength {
			return toolError(fmt.Sprintf("stepId: must be 1 to %d characters", MaxEvalCaseIDLength)), nil
		}
		var runID string
		var runIDParam any
		if trimmedRunID := strings.TrimSpace(args.RunID); trimmedRunID != "" {
			normalized, err := normalizeUUIDID(trimmedRunID)
			if err != nil {
				return toolError(fmt.Sprintf("runId: %v (%s)", err, evalRunIDHint)), nil
			}
			runID = normalized
			runIDParam = normalized
		}
		arrowBytes, _, err := ds.ReadArrow(ctx, "getEvalStep", []any{stepID, runIDParam})
		if err != nil {
			return toolError(fmt.Sprintf("inspect_eval_step failed: %v", err)), nil
		}
		sc := map[string]any{
			"stepId": stepID,
		}
		if runID != "" {
			sc["runId"] = runID
		}
		if base64.StdEncoding.EncodedLen(len(arrowBytes)) > resolver.maxInlineBytes {
			handleID, err := cache.Put(arrowBytes)
			if err != nil {
				return toolError(fmt.Sprintf("inspect_eval_step failed: %v", err)), nil
			}
			sc["encoding"] = string(EncodingArrowHandle)
			sc["stepHandleId"] = handleID
		} else {
			sc["encoding"] = string(EncodingArrowBase64)
			sc["stepFrame"] = base64.StdEncoding.EncodeToString(arrowBytes)
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: fmt.Sprintf("Loaded eval step %s", stepID)},
			},
			StructuredContent: sc,
		}, nil
	})

	server.AddTool(&mcp.Tool{
		Name:        ToolFetchArrowFrame,
		Title:       "Fetch Arrow Frame",
		Description: "App-only helper to fetch spilled Arrow IPC frames by handleId.",
		InputSchema: fetchArrowFrameInputSchema,
		Annotations: readOnlyToolAnnotations(),
		Meta: mcp.Meta{
			"ui": map[string]any{
				"visibility": []string{"app"},
			},
		},
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			HandleID string `json:"handleId"`
		}
		if err := decodeStrictJSON(req.Params.Arguments, &args); err != nil {
			return toolError(fmt.Sprintf("invalid fetch_arrow_frame arguments: %v", err)), nil
		}
		data, ok := cache.Get(strings.TrimSpace(args.HandleID))
		if !ok {
			return toolError(fmt.Sprintf("arrow handle %q not found or evicted", args.HandleID)), nil
		}
		encoded := base64.StdEncoding.EncodeToString(data)
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: fmt.Sprintf("Fetched Arrow frame %s (%d bytes)", args.HandleID, len(data))},
			},
			StructuredContent: map[string]any{
				"handleId": args.HandleID,
				"frame":    encoded,
			},
		}, nil
	})
}

func toolError(message string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{
			&mcp.TextContent{Text: message},
		},
	}
}
