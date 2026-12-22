package viewerquery

import (
	"fmt"
	"slices"
	"strings"
)

// WhereSpec represents one parsed key=value attribute filter.
type WhereSpec struct {
	Scope string
	Key   string
	Value string
}

// KnownAttributeScopes lists every supported OTel attribute scope prefix.
var KnownAttributeScopes = []string{"span", "event", "link", "log", "datapoint", "exemplar", "metadata", "resource", "scope"}

// WhereParseOptions preserves caller-specific error message formatting.
type WhereParseOptions struct {
	FlagLabel  string
	ScopeWord  string
	ValidLabel string
	Example    string
}

// ParseWhereSpecs parses repeatable key=value attribute filters against allowedScopes.
func ParseWhereSpecs(rawValues []string, signalLabel string, allowedScopes []string, opts WhereParseOptions) ([]WhereSpec, error) {
	flagLabel := opts.FlagLabel
	if flagLabel == "" {
		flagLabel = "where"
	}
	scopeWord := opts.ScopeWord
	if scopeWord == "" {
		scopeWord = "scope"
	}
	validLabel := opts.ValidLabel
	if validLabel == "" {
		validLabel = "valid"
	}
	example := opts.Example
	if example == "" {
		example = "http.request.method=GET"
	}

	specs := make([]WhereSpec, 0, len(rawValues))
	for _, raw := range rawValues {
		rawKey, value, ok := strings.Cut(raw, "=")
		key := strings.TrimSpace(rawKey)
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid %s %q: use key=value, for example %s", flagLabel, raw, example)
		}
		spec, err := parseWhereKey(raw, key, value, signalLabel, allowedScopes, flagLabel, scopeWord, validLabel)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func parseWhereKey(raw, key, value, signalLabel string, allowedScopes []string, flagLabel, scopeWord, validLabel string) (WhereSpec, error) {
	for _, scope := range KnownAttributeScopes {
		explicitPrefix := scope + ".attributes."
		if strings.HasPrefix(key, explicitPrefix) {
			if !slices.Contains(allowedScopes, scope) {
				return WhereSpec{}, fmt.Errorf("invalid %s %q: %s %q is not valid for %s (%s: %s)", flagLabel, raw, scopeWord, scope, signalLabel, validLabel, strings.Join(allowedScopes, ", "))
			}
			attrKey := strings.TrimPrefix(key, explicitPrefix)
			if strings.TrimSpace(attrKey) == "" {
				return WhereSpec{}, fmt.Errorf("invalid %s %q: attribute key cannot be empty", flagLabel, raw)
			}
			return WhereSpec{Scope: scope, Key: attrKey, Value: value}, nil
		}
	}
	for _, scope := range KnownAttributeScopes {
		shortPrefix := scope + "."
		if strings.HasPrefix(key, shortPrefix) {
			if !slices.Contains(allowedScopes, scope) {
				return WhereSpec{}, fmt.Errorf("invalid %s %q: %s %q is not valid for %s (%s: %s)", flagLabel, raw, scopeWord, scope, signalLabel, validLabel, strings.Join(allowedScopes, ", "))
			}
			attrKey := strings.TrimPrefix(key, shortPrefix)
			if strings.TrimSpace(attrKey) == "" {
				return WhereSpec{}, fmt.Errorf("invalid %s %q: attribute key cannot be empty", flagLabel, raw)
			}
			return WhereSpec{Scope: scope, Key: attrKey, Value: value}, nil
		}
	}
	return WhereSpec{Key: key, Value: value}, nil
}

// BuildServiceCondition constructs a SearchQuery condition matching service name.
func BuildServiceCondition(id, method, service string) map[string]any {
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
		"id":   id,
		"type": "condition",
		"query": map[string]any{
			"field":         field,
			"fieldOperator": "=",
			"value":         service,
		},
	}
}

// BuildFieldCondition constructs a SearchQuery condition on a top-level signal field.
func BuildFieldCondition(id, fieldName, operator string, value any) map[string]any {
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

// BuildAttributeCondition constructs a SearchQuery equality condition on an attribute scope.
func BuildAttributeCondition(id, scope, key, value string) map[string]any {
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

// BuildWhereCondition constructs a SearchQuery node for one parsed WhereSpec.
func BuildWhereCondition(id, primaryScope string, spec WhereSpec) map[string]any {
	if spec.Scope != "" {
		return BuildAttributeCondition(id, spec.Scope, spec.Key, spec.Value)
	}
	return map[string]any{
		"id":   id,
		"type": "group",
		"group": map[string]any{
			"logicalOperator": "OR",
			"children": []map[string]any{
				BuildAttributeCondition(id+"-primary", primaryScope, spec.Key, spec.Value),
				BuildAttributeCondition(id+"-resource", "resource", spec.Key, spec.Value),
			},
		},
	}
}

// BuildWhereConditions builds SearchQuery nodes for all specs using idPrefix.
func BuildWhereConditions(idPrefix, primaryScope string, specs []WhereSpec) []map[string]any {
	out := make([]map[string]any, 0, len(specs))
	for i, spec := range specs {
		out = append(out, BuildWhereCondition(fmt.Sprintf("%s-where-%d", idPrefix, i), primaryScope, spec))
	}
	return out
}

// CombineConditions combines non-nil condition nodes with logical AND.
func CombineConditions(groupID string, conditions ...map[string]any) any {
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
			"id":   groupID,
			"type": "group",
			"group": map[string]any{
				"logicalOperator": "AND",
				"children":        children,
			},
		}
	}
}
