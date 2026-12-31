package apidoc

import (
	"net/http"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/rpc"
)

// OpenAPI describes HTTP transport. OpenRPC remains the method/schema authority
// for JSON-RPC; Arrow record schemas belong to their datasets, not JSON schemas.
func OpenAPIDocument() map[string]any {
	text := map[string]any{"type": "string"}
	object := map[string]any{"type": "object"}
	parameter := func(name, location, description string, schema map[string]any) map[string]any {
		return map[string]any{"name": name, "in": location, "required": location == "path", "description": description, "schema": schema}
	}
	paths := map[string]any{}
	for _, doc := range []struct{ path, id, summary, media string }{
		{"/openapi.json", "httpDescription", "HTTP route reference", "application/json"},
		{"/openapi/{operationId}.json", "httpOperation", "One HTTP operation with its parameters and responses", "application/json"},
		{"/openrpc.json", "rpcDescription", "Full JSON-RPC method reference", "application/json"},
		{"/openrpc/index.json", "rpcMethodIndex", "List JSON-RPC method names and summaries", "application/json"},
		{"/openrpc/{method}.json", "rpcMethodDescription", "Single method reference with schemas", "application/json"},
		{"/llms.txt", "agentGuide", "CLI guide and SQL example", "text/plain"},
	} {
		schema := map[string]any{}
		if doc.id == "rpcMethodIndex" {
			schema = rpcObject(map[string]any{"methods": rpcArray(rpcObject(map[string]any{"name": text, "summary": text}, "name", "summary"))}, "methods")
		}
		paths[doc.path] = map[string]any{
			"get": map[string]any{"operationId": doc.id, "summary": doc.summary, "tags": []string{"Discovery"}, "responses": map[string]any{
				"200": apiResponse(doc.summary, doc.media, schema),
				"304": map[string]any{"description": "ETag matches If-None-Match."},
				"403": apiResponse("Disallowed Host header.", "text/plain", text),
			}},
			"head": map[string]any{"operationId": doc.id + "Headers", "summary": doc.summary + " headers", "tags": []string{"Discovery"}, "responses": map[string]any{
				"200": map[string]any{"description": "Content-Type, Content-Length and ETag."},
				"304": map[string]any{"description": "ETag matches If-None-Match."},
				"403": map[string]any{"description": "Disallowed Host header."},
			}},
		}
	}
	for _, ref := range []struct{ path, param, description string }{
		{"/openrpc/{method}.json", "method", "Exact JSON-RPC method name, for example getLog."},
		{"/openapi/{operationId}.json", "operationId", "Exact HTTP operation ID, for example jsonRPC."},
	} {
		item := paths[ref.path].(map[string]any)
		item["parameters"] = []any{parameter(ref.param, "path", ref.description, text)}
		for _, verb := range []string{"get", "head"} {
			item[verb].(map[string]any)["responses"].(map[string]any)["404"] = map[string]any{"description": "Unknown operation or method."}
		}
	}
	paths["/rpc"] = map[string]any{"post": map[string]any{
		"operationId": "jsonRPC", "summary": "Call a JSON-RPC method", "tags": []string{"JSON-RPC"},
		"description":  "Send one JSON-RPC 2.0 request with an id (1 MiB maximum). Batches are unsupported. See /openrpc/{method}.json for the method’s parameters, result and errors.",
		"externalDocs": map[string]any{"url": "/openrpc.json", "description": "Full method reference"},
		"requestBody": map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{
			"schema": map[string]any{"type": "object", "required": []string{"jsonrpc", "method", "id"}, "properties": map[string]any{
				"jsonrpc": map[string]any{"const": "2.0"}, "method": text,
				"id":     map[string]any{"type": []string{"string", "integer"}},
				"params": map[string]any{"type": []string{"object", "array", "null"}},
			}},
			"example": map[string]any{"jsonrpc": "2.0", "id": 1, "method": "searchMetricSummaries", "params": map[string]any{"startTime": nil, "endTime": nil, "limit": 25}},
		}}},
		"responses": map[string]any{
			"200": apiResponse("JSON-RPC result or method error. Preserve numeric precision when parsing.", "application/json", object),
			"403": apiResponse("Cross-origin or disallowed Host header request blocked.", "text/plain", text),
			"500": apiResponse("Response encoding failed.", "text/plain", text),
		},
	}}
	boolean := map[string]any{"type": "boolean"}
	integer := map[string]any{"type": "integer"}
	databaseEntry := map[string]any{
		"type": "object", "required": []string{"name", "sizeBytes", "modifiedAt", "active"},
		"properties": map[string]any{"name": text, "sizeBytes": integer, "modifiedAt": text, "active": boolean},
	}
	databaseList := map[string]any{
		"type": "object", "required": []string{"managed", "active", "databases"},
		"properties": map[string]any{"managed": boolean, "active": text, "storageId": text, "databases": map[string]any{"type": "array", "items": databaseEntry}},
	}
	databaseNameBody := map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{
		"schema": map[string]any{"type": "object", "required": []string{"name"}, "additionalProperties": false,
			"properties": map[string]any{"name": map[string]any{"type": "string", "minLength": 1}}},
	}}}
	paths["/api/import-config"] = map[string]any{"get": map[string]any{
		"operationId": "importConfig", "summary": "Find OTLP receiver ports used for import", "tags": []string{"Viewer UI"},
		"responses": map[string]any{
			"200": apiResponse("Configured OTLP receiver ports; Cache-Control: no-store.", "application/json", map[string]any{
				"type": "object", "required": []string{"otlpHttpPort"},
				"properties": map[string]any{"otlpHttpPort": integer, "otlpGrpcPort": integer},
			}),
			"403": apiResponse("Disallowed Host header.", "text/plain", text),
			"503": apiResponse("OTLP HTTP import is not configured.", "text/plain", text),
		},
	}}
	paths["/api/databases"] = map[string]any{
		"get": map[string]any{
			"operationId": "listDatabases", "summary": "List managed session databases and report the active capture", "tags": []string{"Viewer UI"},
			"description": "In external --db mode, managed is false and databases is empty.",
			"responses": map[string]any{
				"200": apiResponse("Managed session status and file list; Cache-Control: no-store.", "application/json", databaseList),
				"403": apiResponse("Disallowed Host header.", "text/plain", text),
				"408": apiResponse("Request canceled.", "text/plain", text),
				"500": apiResponse("Listing managed databases failed.", "text/plain", text),
			},
		},
		"post": map[string]any{
			"operationId": "newDatabase", "summary": "Create a new managed session database and switch collection to it", "tags": []string{"Viewer UI"},
			"description": "Appends .duckdb when omitted and refuses to overwrite an existing file.",
			"requestBody": databaseNameBody,
			"responses": map[string]any{
				"201": apiResponse("Updated session list after creating and activating the database; Cache-Control: no-store.", "application/json", databaseList),
				"400": apiResponse("Invalid session name or JSON request.", "text/plain", text),
				"403": apiResponse("Cross-origin or disallowed Host header request blocked.", "text/plain", text),
				"408": apiResponse("Request canceled.", "text/plain", text),
				"409": apiResponse("Database already exists, or session switching is unsupported.", "text/plain", text),
				"413": apiResponse("Request body exceeds 1 MiB.", "text/plain", text),
				"500": apiResponse("Database creation failed.", "text/plain", text),
			},
		},
	}
	paths["/api/databases/active"] = map[string]any{"put": map[string]any{
		"operationId": "openDatabase", "summary": "Switch the viewer to an existing managed session database", "tags": []string{"Viewer UI"},
		"description": "Checkpoints and closes the active capture before opening the selected .duckdb file.",
		"requestBody": databaseNameBody,
		"responses": map[string]any{
			"200": apiResponse("Updated session list after switching active database; Cache-Control: no-store.", "application/json", databaseList),
			"400": apiResponse("Invalid session name or JSON request.", "text/plain", text),
			"403": apiResponse("Cross-origin or disallowed Host header request blocked.", "text/plain", text),
			"404": apiResponse("Database not found.", "text/plain", text),
			"408": apiResponse("Request canceled.", "text/plain", text),
			"409": apiResponse("Database switching is only available in managed session mode.", "text/plain", text),
			"413": apiResponse("Request body exceeds 1 MiB.", "text/plain", text),
			"422": apiResponse("Database schema is incompatible with this viewer.", "text/plain", text),
			"500": apiResponse("Database switch failed.", "text/plain", text),
		},
	}}
	settingFields := []string{"host", "httpPort", "grpcPort", "browserPort", "openBrowser", "dbMaxSize", "dbMaxMemory", "selfTelemetryEndpoint", "blockedKeyPatterns", "blockedValues"}
	portSchema := map[string]any{"type": "integer", "minimum": 1, "maximum": 65535}
	nullablePortSchema := map[string]any{"type": []string{"integer", "null"}, "minimum": 1, "maximum": 65535}
	patternArraySchema := map[string]any{"type": "array", "maxItems": 64, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 256}}
	nullablePatternArraySchema := map[string]any{"type": []string{"array", "null"}, "maxItems": 64, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 256}}
	settingsValuesSchema := map[string]any{
		"type":                 "object",
		"required":             settingFields,
		"additionalProperties": false,
		"properties": map[string]any{
			"host":                  text,
			"httpPort":              portSchema,
			"grpcPort":              portSchema,
			"browserPort":           portSchema,
			"openBrowser":           boolean,
			"dbMaxSize":             text,
			"dbMaxMemory":           text,
			"selfTelemetryEndpoint": text,
			"blockedKeyPatterns":    patternArraySchema,
			"blockedValues":         patternArraySchema,
		},
	}
	savedSettingsSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"host":                  map[string]any{"type": []string{"string", "null"}, "minLength": 1},
			"httpPort":              nullablePortSchema,
			"grpcPort":              nullablePortSchema,
			"browserPort":           nullablePortSchema,
			"openBrowser":           map[string]any{"type": []string{"boolean", "null"}},
			"dbMaxSize":             map[string]any{"type": []string{"string", "null"}, "minLength": 1},
			"dbMaxMemory":           map[string]any{"type": []string{"string", "null"}, "minLength": 1},
			"selfTelemetryEndpoint": map[string]any{"type": []string{"string", "null"}},
			"blockedKeyPatterns":    nullablePatternArraySchema,
			"blockedValues":         nullablePatternArraySchema,
		},
	}
	sourceSchema := map[string]any{"type": "string", "enum": []string{"default", "file", "flag"}}
	settingSourcesSchema := map[string]any{
		"type":                 "object",
		"required":             settingFields,
		"additionalProperties": false,
		"properties": map[string]any{
			"host":                  sourceSchema,
			"httpPort":              sourceSchema,
			"grpcPort":              sourceSchema,
			"browserPort":           sourceSchema,
			"openBrowser":           sourceSchema,
			"dbMaxSize":             sourceSchema,
			"dbMaxMemory":           sourceSchema,
			"selfTelemetryEndpoint": sourceSchema,
			"blockedKeyPatterns":    sourceSchema,
			"blockedValues":         sourceSchema,
		},
	}
	settingsSnapshotSchema := map[string]any{
		"type":                 "object",
		"required":             []string{"effective", "saved", "defaults", "sources", "restartRequired", "restartRequiredFields"},
		"additionalProperties": false,
		"properties": map[string]any{
			"effective":             settingsValuesSchema,
			"saved":                 savedSettingsSchema,
			"defaults":              settingsValuesSchema,
			"sources":               settingSourcesSchema,
			"restartRequired":       boolean,
			"restartRequiredFields": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": settingFields}},
		},
	}
	paths["/api/settings"] = map[string]any{
		"get": map[string]any{
			"operationId": "getSettings", "summary": "Read running, saved, and default viewer settings", "tags": []string{"Viewer UI"},
			"description": "Reports effective startup and redaction settings, saved overrides in settings.json, defaults, per-field sources, and whether saved startup changes require a viewer restart.",
			"responses": map[string]any{
				"200": apiResponse("Current settings snapshot, with Cache-Control: no-store.", "application/json", settingsSnapshotSchema),
				"403": apiResponse("Disallowed Host header.", "text/plain", text),
				"408": apiResponse("Request canceled.", "text/plain", text),
				"500": apiResponse("Reading settings failed.", "text/plain", text),
				"503": apiResponse("Settings management is unavailable.", "text/plain", text),
			},
		},
		"put": map[string]any{
			"operationId": "updateSettings", "summary": "Save persistent viewer startup and redaction settings", "tags": []string{"Viewer UI"},
			"description": "Replaces the saved overrides in settings.json. Omit a field or set it to null to reset it to its built-in default. Custom redaction rules apply immediately to newly received telemetry unless overridden by a CLI flag, while startup settings take effect after restarting the viewer.",
			"requestBody": map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": savedSettingsSchema}}},
			"responses": map[string]any{
				"200": apiResponse("Updated settings snapshot, with Cache-Control: no-store.", "application/json", settingsSnapshotSchema),
				"400": apiResponse("Invalid settings value or JSON payload.", "text/plain", text),
				"403": apiResponse("Cross-origin or disallowed Host header request blocked.", "text/plain", text),
				"408": apiResponse("Request canceled.", "text/plain", text),
				"413": apiResponse("Request body exceeds 1 MiB.", "text/plain", text),
				"500": apiResponse("Saving settings failed.", "text/plain", text),
				"503": apiResponse("Settings management is unavailable.", "text/plain", text),
			},
		},
	}
	paths["/api/changes"] = map[string]any{"get": map[string]any{
		"operationId": "committedChanges", "summary": "Watch for database changes that require a refresh", "tags": []string{"Viewer UI"},
		"description": "Each connection starts with the current process-local revision (decimal). Rerun queries after reconnecting. One event can cover several writes; it cannot identify an import or confirm completion.",
		"responses": map[string]any{
			"200": apiResponse("SSE snapshots and keepalive comments until disconnect or server shutdown.", "text/event-stream", text),
			"403": apiResponse("Disallowed Host header.", "text/plain", text),
		},
	}}
	paths["/api/import-target/{signal}"] = map[string]any{"post": map[string]any{
		"operationId": "findImportTarget", "summary": "Find a stored record to open after import", "tags": []string{"Viewer UI"},
		"description": "Look up one span, log or metric with its resource and scope (20 MiB maximum). Lookup applies ingestion redaction to logs and metrics. An identical older log can match. On null, retry after a change event. A match does not confirm the whole import.",
		"parameters":  []any{parameter("signal", "path", "Signal to look up.", map[string]any{"type": "string", "enum": []string{"traces", "logs", "metrics"}})},
		"requestBody": map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": object}}},
		"responses": map[string]any{
			"200": apiResponse("Stored record ID, or null if no match exists.", "application/json", map[string]any{"type": []string{"object", "null"}, "required": []string{"id"}, "properties": map[string]any{"id": text, "spanId": text}}),
			"400": apiResponse("Invalid target or unsupported signal.", "text/plain", text),
			"403": apiResponse("Cross-origin or disallowed Host header request blocked.", "text/plain", text),
			"413": apiResponse("Target exceeds 20 MiB.", "text/plain", text),
			"500": apiResponse("Lookup failed.", "text/plain", text),
		},
	}}
	evalImportResultSchema := map[string]any{
		"type":                 "object",
		"required":             []string{"format", "experiments", "writtenRecords", "writtenResults", "skippedUnchanged", "rejectedResults"},
		"additionalProperties": false,
		"properties": map[string]any{
			"format":           text,
			"experiments":      integer,
			"writtenRecords":   integer,
			"writtenResults":   integer,
			"skippedUnchanged": integer,
			"rejectedResults":  integer,
			"issues":           map[string]any{"type": "array", "items": text},
		},
	}
	evalImportErrSchema := map[string]any{
		"type":       "object",
		"required":   []string{"message"},
		"properties": map[string]any{"message": text},
	}
	paths["/api/evals/import"] = map[string]any{"post": map[string]any{
		"operationId": "importEvals",
		"summary":     "Import an evaluation file or Harbor folder bundle",
		"tags":        []string{"Viewer UI"},
		"description": "Accepts a single evaluation file (Promptfoo SQLite/JSON/JSONL, Inspect AI .eval/SQLite/JSON, Harbor JSON, or Parquet/JSON/JSONL) or a multipart Harbor directory upload up to 512 MiB.",
		"parameters": []any{
			parameter("name", "query", "Optional original filename for raw single-file uploads.", text),
		},
		"requestBody": map[string]any{
			"required": true,
			"content": map[string]any{
				"multipart/form-data": map[string]any{
					"schema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"mode": map[string]any{"type": "string", "enum": []string{"file", "directory"}},
							"name": text,
							"path": map[string]any{"type": "array", "items": text},
							"file": map[string]any{"type": "array", "items": map[string]any{"type": "string", "format": "binary"}},
						},
					},
				},
				"application/octet-stream": map[string]any{
					"schema": map[string]any{"type": "string", "format": "binary"},
				},
				"application/json": map[string]any{
					"schema": map[string]any{},
				},
			},
		},
		"responses": map[string]any{
			"200": apiResponse("Imported evaluation counts and optional partial row rejection notes, with Cache-Control: no-store.", "application/json", evalImportResultSchema),
			"400": apiResponse("Malformed or unsupported evaluation container.", "application/json", evalImportErrSchema),
			"403": apiResponse("Cross-origin or disallowed Host header request blocked.", "application/json", evalImportErrSchema),
			"408": apiResponse("Request canceled.", "application/json", evalImportErrSchema),
			"413": apiResponse("Upload exceeds 512 MiB.", "application/json", evalImportErrSchema),
			"500": apiResponse("Evaluation import failed.", "application/json", evalImportErrSchema),
			"503": apiResponse("Evaluation store is unavailable.", "application/json", evalImportErrSchema),
		},
	}}
	arrowMethods := rpc.DefaultRegistry().ArrowMethods()
	arrowSuccess := apiResponse("Arrow IPC stream; Cache-Control: no-store. Discard interrupted streams.", rpc.ArrowStreamContentType, map[string]any{"type": "string", "format": "binary"})
	arrowSuccess["headers"] = map[string]any{"X-Arrow-Rows": map[string]any{"description": "Expected total row count; validate the complete stream.", "schema": map[string]any{"type": "integer", "minimum": 0}}}
	paths["/api/data/{method}"] = map[string]any{"post": map[string]any{
		"operationId": "browserDataset", "summary": "Fetch an Arrow dataset for a table or chart", "tags": []string{"Viewer UI"},
		"description":  "Send parameters directly (1 MiB maximum). Shared methods use OpenRPC parameter names and validation. getSpan and getSpanLogs require both IDs in getSpan order. getEvalStep accepts stepID and optional runID without limit and returns one EvalStep row or 404 or 400 when missing or ambiguous. getTraceColumnPreviews takes traceId and columns. getTraceView returns waterfall data by default; pass a bounded spanIds list for full details of selected spans. Use /rpc for SQL.",
		"externalDocs": map[string]any{"url": "/llms.txt", "description": "Use JSON-RPC or the CLI for agent inspection"},
		"parameters":   []any{parameter("method", "path", "Supported native dataset read.", map[string]any{"type": "string", "enum": arrowMethods})},
		"requestBody":  map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"type": []string{"object", "array", "null"}}}}},
		"responses": map[string]any{
			"200": arrowSuccess,
			"400": apiResponse("Invalid JSON, parameters, query or cancelled request.", "application/json", apiErrorSchema()),
			"403": apiResponse("Cross-origin or disallowed Host header request blocked.", "text/plain", text),
			"404": apiResponse("Unsupported method, missing entity or expired exact-value reference.", "application/json", apiErrorSchema()),
			"413": apiResponse("Parameter body exceeds 1 MiB.", "text/plain", text),
			"500": apiResponse("Internal error before streaming begins.", "application/json", apiErrorSchema()),
		},
	}}
	exportResponses := map[string]any{
		"200": apiResponse("OTLP JSON attachment; Cache-Control: no-store. Preserve the bytes to retain exact numeric values.", "application/json", object),
		"206": apiResponse("Requested byte range of the OTLP JSON document; not necessarily a standalone JSON value.", "application/json", map[string]any{"type": "string", "format": "binary"}),
		"400": apiResponse("Invalid identifier, selection, duplicate parameter or unsupported format.", "text/plain", text),
		"403": apiResponse("Disallowed Host header.", "text/plain", text),
		"404": apiResponse("Signal or selected record not found.", "text/plain", text),
		"416": apiResponse("Requested byte range cannot be satisfied.", "text/plain", text),
		"422": apiResponse("Unsupported stored metric type.", "text/plain", text),
		"500": apiResponse("Export reconstruction failed.", "text/plain", text),
	}
	exportHeaders := map[string]any{
		"200": map[string]any{"description": "Content-Length gives the export size in bytes."},
		"206": map[string]any{"description": "Headers for the requested byte range."},
	}
	for code, response := range exportResponses {
		if _, ok := exportHeaders[code]; !ok {
			exportHeaders[code] = map[string]any{"description": response.(map[string]any)["description"]}
		}
	}
	paths["/export/{signal}/{id}"] = map[string]any{
		"parameters": []any{
			parameter("signal", "path", "Signal to export.", map[string]any{"type": "string", "enum": []string{"traces", "logs", "metrics"}}),
			parameter("id", "path", "Received trace ID, or viewer-local log/metric reference; hexadecimal UUID with or without dashes.", text),
			parameter("format", "query", "Optional; json is the only supported format.", map[string]any{"type": "string", "enum": []string{"json"}}),
			parameter("spanId", "query", "Traces only: restrict to this 16-hex-digit span ID within the trace.", map[string]any{"type": "string", "pattern": "^[0-9a-fA-F]{16}$"}),
			parameter("seriesRef", "query", "Metrics only: select one viewer-local series UUID.", text),
			parameter("datapointRef", "query", "Metrics only: select one viewer-local datapoint UUID.", text),
			parameter("includeDatapoints", "query", "Metrics only: defaults to true; false exports descriptors without datapoints.", map[string]any{"type": "boolean", "default": true}),
			parameter("Range", "header", "Optional HTTP byte range for a bounded preview; omit for complete export.", text),
		},
		"get":  map[string]any{"operationId": "exportOTLP", "summary": "Download retained telemetry as OTLP JSON", "tags": []string{"Export"}, "description": "Rebuilds the payload from stored telemetry and its context. Search and time filters do not apply. Export trace-linked logs separately. Unknown or inapplicable parameters return 400.", "responses": exportResponses},
		"head": map[string]any{"operationId": "exportOTLPHeaders", "summary": "Check the export size without downloading the payload", "tags": []string{"Export"}, "responses": exportHeaders},
	}
	mcpHeader := func(name, description string, required bool) map[string]any {
		return map[string]any{"name": name, "in": "header", "required": required, "description": description, "schema": text}
	}
	mcpSessionHeader := mcpHeader("Mcp-Session-Id", "MCP session identifier returned by initialize.", false)
	mcpSessionHeaderRequired := mcpHeader("Mcp-Session-Id", "MCP session identifier returned by initialize.", true)
	mcpProtocolHeader := mcpHeader("MCP-Protocol-Version", "Optional MCP protocol version negotiated by the client.", false)
	mcpPostOK := map[string]any{
		"description": "MCP JSON-RPC or SSE response.",
		"headers": map[string]any{
			"Mcp-Session-Id": map[string]any{"description": "Session identifier assigned on initialize requests.", "schema": text},
		},
	}
	paths["/mcp"] = map[string]any{
		"post": map[string]any{
			"operationId": "mcpPost",
			"summary":     "Send a Model Context Protocol request over Streamable HTTP",
			"tags":        []string{"MCP"},
			"description": "Stateful Streamable HTTP MCP endpoint. Clients can also run `otel-desktop-viewer mcp` over stdio.",
			"parameters":  []any{mcpSessionHeader, mcpProtocolHeader},
			"responses": map[string]any{
				"200": mcpPostOK,
				"202": map[string]any{"description": "MCP notification or response accepted with no response body."},
				"400": map[string]any{"description": "Invalid MCP request, unsupported MCP-Protocol-Version, Accept header, or session."},
				"403": apiResponse("Cross-origin, disallowed Host header, or mismatched session request blocked.", "text/plain", text),
				"404": map[string]any{"description": "Unknown or closing MCP session."},
				"405": map[string]any{"description": "HTTP method not allowed."},
				"413": map[string]any{"description": "Request body exceeds the server limit."},
				"415": map[string]any{"description": "Content-Type must be application/json."},
			},
		},
		"get": map[string]any{
			"operationId": "mcpStream",
			"summary":     "Open a Streamable HTTP MCP event stream",
			"tags":        []string{"MCP"},
			"description": "Opens a server-to-client SSE stream for an existing MCP session.",
			"parameters":  []any{mcpSessionHeaderRequired, mcpProtocolHeader},
			"responses": map[string]any{
				"200": map[string]any{"description": "Server-sent event stream."},
				"400": map[string]any{"description": "Missing or invalid MCP session, MCP-Protocol-Version, or Accept header."},
				"403": apiResponse("Cross-origin, disallowed Host header, or mismatched session request blocked.", "text/plain", text),
				"404": map[string]any{"description": "Unknown MCP session."},
				"405": map[string]any{"description": "HTTP method not allowed."},
			},
		},
		"delete": map[string]any{
			"operationId": "mcpCloseSession",
			"summary":     "Close a Streamable HTTP MCP session",
			"tags":        []string{"MCP"},
			"description": "Terminates an existing MCP session.",
			"parameters":  []any{mcpSessionHeaderRequired, mcpProtocolHeader},
			"responses": map[string]any{
				"204": map[string]any{"description": "Session closed."},
				"400": map[string]any{"description": "Missing or invalid MCP session or MCP-Protocol-Version."},
				"403": apiResponse("Cross-origin, disallowed Host header, or mismatched session request blocked.", "text/plain", text),
				"404": map[string]any{"description": "Unknown MCP session."},
				"405": map[string]any{"description": "HTTP method not allowed."},
			},
		},
	}
	tags := []map[string]string{
		{"name": "Discovery"},
		{"name": "JSON-RPC"},
		{"name": "MCP"},
		{"name": "Export"},
		{"name": "Viewer UI", "description": "These routes serve viewer screens. Use /rpc to inspect records."},
	}
	return map[string]any{
		"openapi":      "3.1.0",
		"info":         map[string]any{"title": "OTel Desktop Viewer HTTP API", "version": "1.0.0", "description": "HTTP routes for querying and exporting stored telemetry and loading data for viewer screens."},
		"servers":      []any{map[string]any{"url": "/"}},
		"externalDocs": map[string]any{"url": "/llms.txt", "description": "Agent inspection guide"},
		"tags":         tags,
		"paths":        paths,
	}
}

func apiResponse(description, media string, schema map[string]any) map[string]any {
	return map[string]any{"description": description, "content": map[string]any{media: map[string]any{"schema": schema}}}
}

func apiErrorSchema() map[string]any {
	return map[string]any{"type": "object", "required": []string{"code", "message"}, "properties": map[string]any{"code": map[string]any{"type": "integer"}, "message": map[string]any{"type": "string"}}}
}

func RegisterOpenAPI(mux *http.ServeMux) error {
	doc := OpenAPIDocument()
	full, err := apiDocumentHandler("openapi.json", doc)
	if err != nil {
		return err
	}
	mux.Handle("GET /openapi.json", full)
	for path, value := range doc["paths"].(map[string]any) {
		item := value.(map[string]any)
		for verb, value := range item {
			if verb == "parameters" {
				continue
			}
			op := value.(map[string]any)
			single := map[string]any{verb: op}
			if params, ok := item["parameters"]; ok {
				single["parameters"] = params
			}
			id := op["operationId"].(string)
			url := "/openapi/" + id + ".json"
			handler, err := apiDocumentHandler(id+".json", map[string]any{
				"openapi": doc["openapi"], "info": doc["info"], "servers": doc["servers"],
				"paths": map[string]any{path: single},
			})
			if err != nil {
				return err
			}
			mux.Handle("GET "+url, handler)
		}
	}
	return nil
}
