package mcpserver

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type whereSpec struct {
	Scope string
	Key   string
	Value string
}

var knownAttributeScopes = []string{"span", "event", "link", "log", "datapoint", "exemplar", "metadata", "resource", "scope"}

func parseWhereSpecs(rawValues []string, signalLabel string, allowedScopes []string) ([]whereSpec, error) {
	specs := make([]whereSpec, 0, len(rawValues))
	for _, raw := range rawValues {
		rawKey, value, ok := strings.Cut(raw, "=")
		key := strings.TrimSpace(rawKey)
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid where %q: use key=value, for example http.request.method=GET", raw)
		}
		spec, err := parseWhereKey(raw, key, value, signalLabel, allowedScopes)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func parseWhereKey(raw, key, value, signalLabel string, allowedScopes []string) (whereSpec, error) {
	for _, scope := range knownAttributeScopes {
		explicitPrefix := scope + ".attributes."
		if strings.HasPrefix(key, explicitPrefix) {
			if !slices.Contains(allowedScopes, scope) {
				return whereSpec{}, fmt.Errorf("invalid where %q: scope %q is not valid for %s (valid: %s)", raw, scope, signalLabel, strings.Join(allowedScopes, ", "))
			}
			attrKey := strings.TrimPrefix(key, explicitPrefix)
			if strings.TrimSpace(attrKey) == "" {
				return whereSpec{}, fmt.Errorf("invalid where %q: attribute key cannot be empty", raw)
			}
			return whereSpec{Scope: scope, Key: attrKey, Value: value}, nil
		}
	}
	for _, scope := range knownAttributeScopes {
		shortPrefix := scope + "."
		if strings.HasPrefix(key, shortPrefix) {
			if !slices.Contains(allowedScopes, scope) {
				return whereSpec{}, fmt.Errorf("invalid where %q: scope %q is not valid for %s (valid: %s)", raw, scope, signalLabel, strings.Join(allowedScopes, ", "))
			}
			attrKey := strings.TrimPrefix(key, shortPrefix)
			if strings.TrimSpace(attrKey) == "" {
				return whereSpec{}, fmt.Errorf("invalid where %q: attribute key cannot be empty", raw)
			}
			return whereSpec{Scope: scope, Key: attrKey, Value: value}, nil
		}
	}
	return whereSpec{Key: key, Value: value}, nil
}

func buildServiceCondition(method, service string) map[string]any {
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
		"id":   "mcp-service",
		"type": "condition",
		"query": map[string]any{
			"field":         field,
			"fieldOperator": "=",
			"value":         service,
		},
	}
}

func buildFieldCondition(id, fieldName, operator string, value any) map[string]any {
	fieldType := "string"
	switch value.(type) {
	case int, int64, uint64, float64:
		fieldType = "number"
	}
	return map[string]any{
		"id":   id,
		"type": "condition",
		"query": map[string]any{
			"field": map[string]any{
				"name":        fieldName,
				"searchScope": "field",
				"type":        fieldType,
			},
			"fieldOperator": operator,
			"value":         value,
		},
	}
}

func buildAttributeCondition(id, scope, key, value string) map[string]any {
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

func buildWhereConditions(primaryScope string, specs []whereSpec) []map[string]any {
	out := make([]map[string]any, 0, len(specs))
	for i, spec := range specs {
		id := fmt.Sprintf("mcp-where-%d", i)
		if spec.Scope != "" {
			out = append(out, buildAttributeCondition(id, spec.Scope, spec.Key, spec.Value))
			continue
		}
		out = append(out, map[string]any{
			"id":   id,
			"type": "group",
			"group": map[string]any{
				"logicalOperator": "OR",
				"children": []map[string]any{
					buildAttributeCondition(id+"-primary", primaryScope, spec.Key, spec.Value),
					buildAttributeCondition(id+"-resource", "resource", spec.Key, spec.Value),
				},
			},
		})
	}
	return out
}

func combineConditions(conditions ...map[string]any) any {
	var children []map[string]any
	for _, c := range conditions {
		if c != nil {
			children = append(children, c)
		}
	}
	switch len(children) {
	case 0:
		return nil
	case 1:
		return children[0]
	default:
		return map[string]any{
			"id":   "mcp-filter-group",
			"type": "group",
			"group": map[string]any{
				"logicalOperator": "AND",
				"children":        children,
			},
		}
	}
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
