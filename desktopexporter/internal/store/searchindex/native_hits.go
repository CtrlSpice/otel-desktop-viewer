package searchindex

import (
	"fmt"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
)

type rawHit struct {
	rawName    string
	hitName    string
	ctxName    string
	owner      string
	words      []string
	parameters []string
	extraCTEs  []string
	shared     bool
	sql        string
}

// Compile selected child comparisons once over their native rows. Joining the
// resulting owner IDs via the unique search_owners.ref index preserves the
// whole-expression boundary without full-table search_owners scans.
func nativeOwnerHits(signal string, expressions []search.ResolvedExpression, q *search.Query, params *[]search.NamedParam, hits *[]rawHit) ([]search.ResolvedExpression, error) {
	for i, e := range expressions {
		owner, source, refExpr := "", "", ""
		switch {
		case strings.HasPrefix(e.Correlation, "unnest(s.events)"), strings.HasPrefix(e.Correlation, "events e where "):
			owner, source, refExpr = "event", "events e", "'span:event:'||e.id::varchar"
		case strings.HasPrefix(e.Correlation, "unnest(s.links)"), strings.HasPrefix(e.Correlation, "links l where "):
			owner, source, refExpr = "link", "links l", "'span:link:'||l.id::varchar"
		case strings.HasPrefix(e.Correlation, "metric_points d where "):
			owner, source, refExpr = "datapoint", "metric_points d", "'metric:datapoint:'||d.id::varchar"
		case strings.HasPrefix(e.Correlation, "exemplars e where "):
			owner, source, refExpr = "exemplar", "exemplars e", "'metric:exemplar:'||e.id::varchar"
		case strings.HasPrefix(e.Correlation, "metric_records mr where "):
			owner, source, refExpr = "metric", "metric_records mr", "'metric:record:'||mr.record_id::varchar"
		case strings.HasPrefix(e.Correlation, "eval_cases c where "):
			owner, source, refExpr = "case", "eval_cases c", "'experiment:case:'||c.experiment_id::varchar||':'||c.id::varchar"
		case strings.HasPrefix(e.Correlation, "eval_results r where "):
			owner, source, refExpr = "result", "eval_results r", "'experiment:result:'||r.id::varchar"
		case strings.HasPrefix(e.Correlation, "eval_grades g where "):
			owner, source, refExpr = "grade", "eval_grades g", "'experiment:grade:'||g.id::varchar"
		case strings.HasPrefix(e.Correlation, "eval_steps st where "):
			source = "eval_steps st"
			if !evalStepFieldUsesPayload(q) {
				source = "eval_step_rows st"
			}
			owner, refExpr = "step", "'experiment:step:'||st.id::varchar"
		case strings.HasPrefix(e.Correlation, "eval_steps s where "):
			source = "eval_steps s"
			if !evalStepFieldUsesPayload(q) {
				source = "eval_step_rows s"
			}
			owner, refExpr = "step", "'experiment:step:'||s.id::varchar"
		default:
			continue
		}
		e.Correlation = ""
		predicate, err := search.BuildOperatorCondition(e, q, params)
		if err != nil {
			return nil, err
		}
		idx := len(*hits)
		rawName := fmt.Sprintf("search_raw_%d", idx)
		hitName := fmt.Sprintf("search_native_hits_%d", idx)
		*hits = append(*hits, rawHit{
			rawName: rawName,
			hitName: hitName,
			owner:   owner,
			sql: `select matched.id from search_owners matched join ` + source + ` on matched.ref=` + refExpr +
				` where matched.signal='` + signal + `' and matched.owner='` + owner + `' and (` + predicate + `)`,
		})
		expressions[i] = search.ResolvedExpression{ConditionSQL: "search_record.id in(select candidate_id from " + hitName + ")"}
	}
	return expressions, nil
}
