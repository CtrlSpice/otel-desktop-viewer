package viewerquery

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var evalTimestampRunNameRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?:__|[T ])\d{2}[-:]\d{2}[-:]\d{2}(?:\.\d+)?Z?$`)

// EvalRunDisplayName returns a readable run label, preferring model when name is a bare timestamp.
func EvalRunDisplayName(runMap map[string]any) string {
	rawName, _ := runMap["name"].(string)
	trimmedName := strings.TrimSpace(rawName)
	model, _ := runMap["model"].(string)
	trimmedModel := strings.TrimSpace(model)
	if trimmedName != "" && evalTimestampRunNameRE.MatchString(trimmedName) && trimmedModel != "" {
		return trimmedModel
	}
	return rawName
}

// EvalRunDisplayNames disambiguates duplicate display names by appending the raw run name.
func EvalRunDisplayNames(runMaps []map[string]any) []string {
	baseNames := make([]string, len(runMaps))
	counts := make(map[string]int, len(runMaps))
	for i, runMap := range runMaps {
		name := EvalRunDisplayName(runMap)
		baseNames[i] = name
		counts[name]++
	}
	out := make([]string, len(runMaps))
	for i, runMap := range runMaps {
		rawName, _ := runMap["name"].(string)
		display := baseNames[i]
		if counts[display] > 1 && display != rawName && rawName != "" {
			out[i] = display + " (" + rawName + ")"
		} else {
			out[i] = display
		}
	}
	return out
}

// EvalCompareCaseKey returns the cross-run case identifier (sourceCaseID when present, else id).
func EvalCompareCaseKey(caseMap map[string]any) string {
	if sc, ok := caseMap["sourceCaseID"].(string); ok {
		if trimmed := strings.TrimSpace(sc); trimmed != "" {
			return trimmed
		}
	}
	cid, _ := caseMap["id"].(string)
	return cid
}

// SummarizeEvalRunCase formats a single run's result status summary for one case.
func SummarizeEvalRunCase(caseMap map[string]any, results []map[string]any) string {
	if len(results) == 0 {
		return "no results"
	}
	parts := make([]string, 0, len(results))
	for _, r := range results {
		status := "ok"
		if hasErr, _ := r["hasError"].(bool); hasErr {
			status = "error"
		} else if s, ok := r["status"].(string); ok && s != "" {
			status = s
		}
		parts = append(parts, status)
	}
	if len(parts) == 1 {
		return parts[0]
	}
	if errFlag, _ := caseMap["hasError"].(bool); errFlag {
		return fmt.Sprintf("%s (%d runs, err)", parts[0], len(parts))
	}
	return fmt.Sprintf("%d results (%s)", len(parts), strings.Join(parts, ","))
}

// EvalComparisonTable holds the aligned case-by-run matrix built across 2 or more eval views.
type EvalComparisonTable struct {
	RunMaps []map[string]any
	Columns []string
	Rows    [][]any
}

// BuildEvalComparison aligns cases across 2 or more getEvalRunView payloads.
func BuildEvalComparison(views []map[string]any) EvalComparisonTable {
	runMaps := make([]map[string]any, 0, len(views))
	for _, v := range views {
		if runMap, ok := v["run"].(map[string]any); ok {
			runMaps = append(runMaps, runMap)
		} else {
			runMaps = append(runMaps, map[string]any{})
		}
	}
	displayNames := EvalRunDisplayNames(runMaps)

	type compareCase struct {
		key          string
		id           string
		sourceCaseID any
		name         any
	}
	var orderedCases []compareCase
	seenCases := make(map[string]bool)
	runCaseStatus := make([]map[string]string, len(views))

	for i, v := range views {
		runCaseStatus[i] = make(map[string]string)
		resultsByCase := make(map[string][]map[string]any)
		if resList, ok := v["results"].([]any); ok {
			for _, rawRes := range resList {
				if rm, ok := rawRes.(map[string]any); ok {
					cid, _ := rm["caseID"].(string)
					resultsByCase[cid] = append(resultsByCase[cid], rm)
				}
			}
		}
		if casesList, ok := v["cases"].([]any); ok {
			for _, rawCase := range casesList {
				cm, ok := rawCase.(map[string]any)
				if !ok {
					continue
				}
				cid, _ := cm["id"].(string)
				key := EvalCompareCaseKey(cm)
				if !seenCases[key] {
					seenCases[key] = true
					orderedCases = append(orderedCases, compareCase{
						key:          key,
						id:           cid,
						sourceCaseID: cm["sourceCaseID"],
						name:         cm["name"],
					})
				}
				runCaseStatus[i][key] = SummarizeEvalRunCase(cm, resultsByCase[cid])
			}
		}
	}

	cols := []string{"caseID", "sourceCaseID", "name"}
	for i := range views {
		colName := strings.TrimSpace(displayNames[i])
		if colName == "" {
			colName = "run[" + strconv.Itoa(i) + "]"
		}
		cols = append(cols, colName)
	}
	rows := make([][]any, 0, len(orderedCases))
	for _, cc := range orderedCases {
		row := []any{cc.id, cc.sourceCaseID, cc.name}
		for i := range views {
			if st, ok := runCaseStatus[i][cc.key]; ok {
				row = append(row, st)
			} else {
				row = append(row, "missing")
			}
		}
		rows = append(rows, row)
	}
	return EvalComparisonTable{RunMaps: runMaps, Columns: cols, Rows: rows}
}

// ParseEvalQuery parses either a JSON SearchQuery node or plain substring text.
func ParseEvalQuery(raw string) (any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var node any
		if err := DecodeExactJSON([]byte(trimmed), &node); err != nil {
			return nil, err
		}
		return node, nil
	}
	return map[string]any{
		"type": "text",
		"query": map[string]any{
			"fieldOperator": "CONTAINS",
			"value":         trimmed,
		},
	}, nil
}

// ParseEvalSort parses "field" or "field:asc|desc" (defaulting direction to desc).
func ParseEvalSort(raw string) (map[string]any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	field := trimmed
	direction := "desc"
	if idx := strings.LastIndexByte(trimmed, ':'); idx >= 0 {
		field = strings.TrimSpace(trimmed[:idx])
		direction = strings.ToLower(strings.TrimSpace(trimmed[idx+1:]))
	}
	if field == "" {
		return nil, fmt.Errorf("field name cannot be empty")
	}
	if direction != "asc" && direction != "desc" {
		return nil, fmt.Errorf("direction %q: expected asc or desc", direction)
	}
	return map[string]any{
		"field":     field,
		"direction": direction,
	}, nil
}

// CompactEvalTaggedScalar extracts a compact scalar string from a tagged VARIANT object.
func CompactEvalTaggedScalar(raw any) string {
	if raw == nil {
		return "null"
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return FormatQueryValue(raw)
	}
	kind, _ := m["kind"].(string)
	if kind == "empty" || kind == "" {
		return "null"
	}
	return FormatQueryValue(m["value"])
}
