package mcpserver

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
)

type whereSpec = viewerquery.WhereSpec

var knownAttributeScopes = viewerquery.KnownAttributeScopes

func parseWhereSpecs(rawValues []string, signalLabel string, allowedScopes []string) ([]whereSpec, error) {
	return viewerquery.ParseWhereSpecs(rawValues, signalLabel, allowedScopes, viewerquery.WhereParseOptions{
		FlagLabel:  "where",
		ScopeWord:  "scope",
		ValidLabel: "valid",
		Example:    "http.request.method=GET",
	})
}

func buildServiceCondition(method, service string) map[string]any {
	return viewerquery.BuildServiceCondition("mcp-service", method, service)
}

func buildFieldCondition(id, fieldName, operator string, value any) map[string]any {
	return viewerquery.BuildFieldCondition(id, fieldName, operator, value)
}

func buildAttributeCondition(id, scope, key, value string) map[string]any {
	return viewerquery.BuildAttributeCondition(id, scope, key, value)
}

func buildWhereConditions(primaryScope string, specs []whereSpec) []map[string]any {
	return viewerquery.BuildWhereConditions("mcp", primaryScope, specs)
}

func combineConditions(conditions ...map[string]any) any {
	return viewerquery.CombineConditions("mcp-filter-group", conditions...)
}

func parseDurationOrNs(raw string) (uint64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("duration must be non-empty")
	}
	if ns, err := strconv.ParseUint(s, 10, 64); err == nil {
		return ns, nil
	}
	d, err := parseMCPDuration(s)
	if err != nil {
		return 0, err
	}
	return uint64(d), nil
}
