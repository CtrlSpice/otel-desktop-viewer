package searchindex

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
)

// These boundaries preserve the previous complete-token plus punctuation-
// component contract. No token table or inverted text index is persisted.
var splitText = regexp.MustCompile(`[^\p{L}\p{N}_.:/?=&%#@+~-]+`)
var plainWord = regexp.MustCompile(`^[\p{L}\p{N}]+$`)

func BuildSearchSQL(node *search.QueryNode, mapper search.FieldMapper, timeCondition string, timeParams []search.NamedParam, signal, scope string) (string, string, []any, error) {
	if !search.HasUntargetedText(node) && (canUseNativeSearch(signal, node) ||
		(signal != "metric" && !search.HasUnscopedField(node) && !search.HasChildField(node))) {
		return search.BuildSearchSQL(node, mapper, timeCondition, timeParams)
	}
	switch signal {
	case "span", "log", "metric", "experiment":
	default:
		return "", "", nil, fmt.Errorf("invalid search signal: %w", search.ErrInvalidQuery)
	}
	if cte, where, args, ok := singleTokenSearchSQL(node, timeCondition, timeParams, signal, scope); ok {
		return cte, where, args, nil
	}
	var hits []rawHit
	allLeavesIndexed := true
	textMapper := func(q *search.Query, params *[]search.NamedParam) (string, error) {
		if q.FieldOperator != "CONTAINS" && q.FieldOperator != "NOT CONTAINS" {
			return "", fmt.Errorf("untargeted text supports CONTAINS and NOT CONTAINS: %w", search.ErrInvalidQuery)
		}
		var conditions []string
		for _, word := range splitWords(q.Value) {
			*params = append(*params, search.NamedParam{Name: fmt.Sprintf("text_%d", len(*params)), Value: word})
			pattern := tokenPattern(word, fmt.Sprintf("$%d", len(*params)))
			idx := len(hits)
			rawName := fmt.Sprintf("search_raw_%d", idx)
			hitName := fmt.Sprintf("search_hits_%d", idx)
			hits = append(hits, rawHit{
				rawName: rawName,
				hitName: hitName,
				sql: `select distinct p.owner_id as id from search_postings p
			 where p.value_id in(select id from search_values where regexp_matches(lower(value),` + pattern + `))
			 or p.path_id in(select id from search_paths where is_attribute and regexp_matches(lower(key_text),` + pattern + `))`,
			})
			conditions = append(conditions, "search_record.id in(select candidate_id from "+hitName+")")
		}
		positivePredicate := "false"
		if len(conditions) > 0 {
			positivePredicate = "(" + strings.Join(conditions, " and ") + ")"
		}
		if q.FieldOperator == "NOT CONTAINS" {
			allLeavesIndexed = false
			negScope := strings.ReplaceAll(scope, "search_record.", "search_neg.")
			negPredicate := strings.ReplaceAll(positivePredicate, "search_record.", "search_neg.")
			return "not exists(select 1 from search_candidates search_neg where (" + negScope + ") and (" + negPredicate + "))", nil
		}
		return positivePredicate, nil
	}
	// A selected native child must belong to this candidate's context chain.
	// Otherwise a text hit in one event/datapoint could combine with a typed
	// predicate satisfied only by a different sibling.
	nativeMapper := func(field *search.FieldDefinition, q *search.Query, params *[]search.NamedParam) ([]search.ResolvedExpression, error) {
		expressions, err := mapper(field, q, params)
		if err != nil {
			return nil, err
		}
		resolved, err := nativeOwnerHits(signal, expressions, q, params, &hits)
		if err != nil {
			return nil, err
		}
		for _, e := range resolved {
			if !strings.HasPrefix(e.ConditionSQL, "search_record.id in(") {
				allLeavesIndexed = false
			}
		}
		return resolved, nil
	}
	_, innerWhere, args, err := search.BuildSearchSQLWithText(node, nativeMapper, textMapper, "", timeParams)
	if err != nil {
		return "", "", nil, err
	}
	cte := "with " + buildCandidateCTEs(signal, hits, allLeavesIndexed)
	candidateWhere := "exists(select 1 from search_candidates search_record where (" + scope + ") and (" + innerWhere + "))"
	if timeCondition != "" {
		return cte, "(" + candidateWhere + ") and " + timeCondition, args, nil
	}
	return cte, candidateWhere, args, nil
}

// canUseNativeSearch reports whether signal can evaluate a query directly
// against flat native tables without sibling pooling or nested view expansion.
// Metric identity fixes id, name, unit, metric_type, resource attributes, and
// scope across all received records of a logical metric, so any combination of
// identity fields with at most one per-record or child condition cannot pool
// hits across different sibling records, datapoints, or exemplars. Spans store
// span, resource, and scope on each row, so any combination with at most one
// event or link child condition cannot pool hits across different child rows.
func canUseNativeSearch(signal string, node *search.QueryNode) bool {
	switch signal {
	case "metric":
		if search.ConditionCount(node) <= 1 {
			return true
		}
		return !search.HasUnscopedField(node) && mutableMetricConditionCount(node) <= 1
	case "span":
		return !search.HasUnscopedField(node) && search.ChildFieldCount(node) <= 1
	default:
		return false
	}
}

func mutableMetricConditionCount(node *search.QueryNode) int {
	if node == nil {
		return 0
	}
	if node.Type == "group" {
		if node.Group == nil {
			return 0
		}
		total := 0
		for i := range node.Group.Children {
			total += mutableMetricConditionCount(&node.Group.Children[i])
		}
		return total
	}
	if node.Query == nil || node.Query.Field == nil {
		return 1
	}
	if isMetricIdentityField(node.Query.Field) {
		return 0
	}
	return 1
}

func isMetricIdentityField(field *search.FieldDefinition) bool {
	ref, err := field.Reference("metric")
	if err != nil || len(ref.Path) == 0 {
		return false
	}
	root, ok := ref.Path[0].(string)
	if !ok {
		return false
	}
	switch ref.Owner {
	case "resource":
		if len(ref.Path) > 1 {
			return root == "attributes"
		}
		return root == "serviceIdentity" || root == "droppedAttributesCount"
	case "scope":
		if len(ref.Path) > 1 {
			return root == "attributes"
		}
		return root == "name" || root == "version" || root == "droppedAttributesCount"
	case "metric":
		if len(ref.Path) != 1 {
			return false
		}
		switch root {
		case "id", "name", "unit", "type", "metric_type", "serviceIdentity":
			return true
		}
	}
	return false
}

func splitWords(value string) []string {
	parts := splitText.Split(value, -1)
	words := parts[:0]
	for _, word := range parts {
		if word != "" {
			words = append(words, word)
		}
	}
	return words
}

func tokenPattern(word, parameter string) string {
	boundary := `[^\p{L}\p{N}_.:/?=&%#@+~-]`
	if plainWord.MatchString(word) {
		boundary = `[^\p{L}\p{N}]`
	}
	return `'(^|` + boundary + `)'||regexp_escape(lower(` + parameter + `))||'(` + boundary + `|$)'`
}

func singleTextQuery(node *search.QueryNode) *search.Query {
	for node != nil && node.Type == "group" {
		if node.Group == nil || len(node.Group.Children) != 1 {
			return nil
		}
		op := strings.ToUpper(node.Group.LogicalOperator)
		if op != "AND" && op != "OR" {
			return nil
		}
		node = &node.Group.Children[0]
	}
	if node == nil || node.Query == nil {
		return nil
	}
	if node.Type == "text" && node.Query.Field == nil {
		return node.Query
	}
	if node.Type == "condition" && node.Query.Field != nil && node.Query.Field.Owner == "" && node.Query.Field.SearchScope == "global" {
		return node.Query
	}
	return nil
}

// singleTokenSearchSQL resolves a single untargeted text token directly to
// distinct matching root keys without materializing per-child candidate IDs.
func singleTokenSearchSQL(node *search.QueryNode, timeCondition string, timeParams []search.NamedParam, signal, scope string) (string, string, []any, bool) {
	q := singleTextQuery(node)
	if q == nil || (q.FieldOperator != "CONTAINS" && q.FieldOperator != "NOT CONTAINS") {
		return "", "", nil, false
	}
	words := splitWords(q.Value)
	if len(words) != 1 {
		return "", "", nil, false
	}
	params := append([]search.NamedParam(nil), timeParams...)
	params = append(params, search.NamedParam{Name: fmt.Sprintf("text_%d", len(params)), Value: words[0]})
	pattern := tokenPattern(words[0], fmt.Sprintf("$%d", len(params)))
	cte := `with search_matched_vals as materialized (
	 select id from search_values where regexp_matches(lower(value),` + pattern + `)
	), search_matched_paths as materialized (
	 select id from search_paths where is_attribute and regexp_matches(lower(key_text),` + pattern + `)
	), search_matched_ctx as materialized (
	 select o.ref from search_owners o
	 where o.signal='' and o.id in(
	  select p.owner_id from search_postings p
	  where p.value_id in(select id from search_matched_vals)
	  or p.path_id in(select id from search_matched_paths))
	), search_matched_roots as materialized (
	 select distinct o.root_key from search_owners o
	 where o.signal='` + signal + `' and (
	  o.id in(
	   select p.owner_id from search_postings p
	   where p.value_id in(select id from search_matched_vals)
	   or p.path_id in(select id from search_matched_paths))
	  or (o.parent_ref is null and (
	   o.resource_ref in(select ref from search_matched_ctx)
	   or o.scope_ref in(select ref from search_matched_ctx))))
	)`
	predicate := "exists(select 1 from search_matched_roots search_record where " + scope + ")"
	if q.FieldOperator == "NOT CONTAINS" {
		negScope := strings.ReplaceAll(scope, "search_record.", "search_neg.")
		predicate = "exists(select 1 from search_owners search_record where search_record.signal='" + signal + "' and search_record.parent_ref is null and (" + scope + ")) and not exists(select 1 from search_matched_roots search_neg where " + negScope + ")"
	}
	if timeCondition != "" {
		predicate = "(" + predicate + ") and " + timeCondition
	}
	return cte, predicate, search.Arguments(params), true
}

func buildCandidateCTEs(signal string, hits []rawHit, allLeavesIndexed bool) string {
	if len(hits) == 0 {
		return "search_candidates as (select id, root_key from search_owners where signal='" + signal + "' and parent_ref is null)"
	}
	switch signal {
	case "experiment":
		return buildExperimentCTEs(hits)
	case "log":
		return buildLogCTEs(hits)
	case "span":
		return buildSpanCTEs(hits)
	default:
		return buildMetricCTEs(hits, allLeavesIndexed)
	}
}

func buildExperimentCTEs(hits []rawHit) string {
	ctes := make([]string, 0, len(hits)*2+3)
	for _, h := range hits {
		ctes = append(ctes, h.rawName+" as materialized ("+h.sql+")")
	}
	ctes = append(ctes, `search_scope_refs as materialized (
	 select c.id candidate_id,unnest([c.ref,c.parent_ref,p.parent_ref,g.parent_ref]) ref
	 from search_owners c
	 left join search_owners p on p.signal='experiment' and p.ref=c.parent_ref
	 left join search_owners g on g.signal='experiment' and g.ref=p.parent_ref
	 where c.signal='experiment'
	 union all
	 select c.id candidate_id,rg.ref
	 from search_owners c
	 left join search_owners p on p.signal='experiment' and p.ref=c.parent_ref
	 left join search_owners g on g.signal='experiment' and g.ref=p.parent_ref
	 join search_owners rg on rg.signal='experiment' and rg.owner='grade' and rg.parent_ref in (c.ref,c.parent_ref,p.parent_ref,g.parent_ref)
	 where c.signal='experiment'
	)`, `search_scope as materialized (
	 select distinct r.candidate_id,o.id owner_id from search_scope_refs r join search_owners o on o.signal='experiment' and o.ref=r.ref
	)`)
	for _, h := range hits {
		ctes = append(ctes, h.hitName+" as materialized (select distinct s.candidate_id from search_scope s join "+h.rawName+" m on m.id=s.owner_id)")
	}
	ctes = append(ctes, "search_candidates as (select id, root_key from search_owners where signal='experiment')")
	return strings.Join(ctes, ", ")
}

func buildLogCTEs(hits []rawHit) string {
	ctes := make([]string, 0, len(hits)*3+1)
	for i, h := range hits {
		ctes = append(ctes, h.rawName+" as materialized ("+h.sql+")")
		if h.owner == "" {
			ctxName := fmt.Sprintf("search_ctx_%d", i)
			ctes = append(ctes,
				ctxName+" as materialized (select ref from search_owners where signal='' and id in(select id from "+h.rawName+"))",
				h.hitName+" as materialized (select o.id as candidate_id from search_owners o where o.signal='log' and (o.id in(select id from "+h.rawName+") or o.resource_ref in(select ref from "+ctxName+") or o.scope_ref in(select ref from "+ctxName+")))",
			)
		} else {
			ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
		}
	}
	ctes = append(ctes, "search_candidates as (select id, root_key from search_owners where signal='log')")
	return strings.Join(ctes, ", ")
}

func buildSpanCTEs(hits []rawHit) string {
	var ctes, childUnions []string
	for _, h := range hits {
		ctes = append(ctes, h.rawName+" as materialized ("+h.sql+")")
		if h.owner == "" || h.owner == "event" || h.owner == "link" {
			childUnions = append(childUnions, "select id from "+h.rawName)
		}
	}
	needChildren := len(childUnions) > 0
	if needChildren {
		ctes = append(ctes, "search_direct_children as materialized ("+strings.Join(childUnions, " union ")+")")
	}
	for i, h := range hits {
		if h.owner != "" {
			ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
			continue
		}
		ctxName := fmt.Sprintf("search_ctx_%d", i)
		rootName := fmt.Sprintf("search_roots_%d", i)
		ctes = append(ctes,
			ctxName+" as materialized (select ref from search_owners where signal='' and id in(select id from "+h.rawName+"))",
			rootName+" as materialized (select o.id, o.ref from search_owners o where o.signal='span' and o.parent_ref is null and (o.id in(select id from "+h.rawName+") or o.resource_ref in(select ref from "+ctxName+") or o.scope_ref in(select ref from "+ctxName+")))",
			h.hitName+" as materialized (select id as candidate_id from "+rootName+" union select c.id as candidate_id from search_owners c where c.signal='span' and c.parent_ref is not null and c.id in(select id from search_direct_children) and (c.id in(select id from "+h.rawName+") or c.parent_ref in(select ref from "+rootName+")))",
		)
	}
	candidates := "select id, root_key from search_owners where signal='span' and parent_ref is null"
	if needChildren {
		candidates += " union all select id, root_key from search_owners where signal='span' and parent_ref is not null and id in(select id from search_direct_children)"
	}
	ctes = append(ctes, "search_candidates as ("+candidates+")")
	return strings.Join(ctes, ", ")
}

func buildMetricCTEs(hits []rawHit, allLeavesIndexed bool) string {
	var ctes, dpUnions, exUnions []string
	for _, h := range hits {
		ctes = append(ctes, h.rawName+" as materialized ("+h.sql+")")
		if h.owner == "" || h.owner == "datapoint" {
			dpUnions = append(dpUnions, "select id from "+h.rawName)
		}
		if h.owner == "" || h.owner == "exemplar" {
			exUnions = append(exUnions, "select id from "+h.rawName)
		}
	}
	needDatapoints := len(dpUnions) > 0
	needExemplars := len(exUnions) > 0
	if needDatapoints {
		ctes = append(ctes, "search_direct_datapoints as materialized ("+strings.Join(dpUnions, " union ")+")")
	}
	if needExemplars {
		ctes = append(ctes,
			"search_active_exemplars as materialized (select e.id, e.root_key, e.parent_ref from search_owners e where e.signal='metric' and e.owner='exemplar' and e.id in("+strings.Join(exUnions, " union ")+"))",
			"search_exemplar_chains as materialized (select ae.id, ae.root_key, d.id as dp_id, d.parent_ref as rec_ref from search_active_exemplars ae join search_owners d on d.signal='metric' and d.owner='datapoint' and d.ref=ae.parent_ref)",
		)
	}
	hitUnions := make([]string, 0, len(hits))
	for i, h := range hits {
		hitUnions = append(hitUnions, "select candidate_id from "+h.hitName)
		switch h.owner {
		case "exemplar":
			ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
		case "datapoint":
			if !needExemplars {
				ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
			} else {
				ctes = append(ctes, h.hitName+" as materialized (select id as candidate_id from "+h.rawName+" union select ec.id as candidate_id from search_exemplar_chains ec where ec.dp_id in(select id from "+h.rawName+"))")
			}
		case "metric":
			if !needDatapoints && !needExemplars {
				ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
				continue
			}
			rootName := fmt.Sprintf("search_roots_%d", i)
			ctes = append(ctes, rootName+" as materialized (select o.id, o.ref from search_owners o where o.signal='metric' and o.parent_ref is null and o.id in(select id from "+h.rawName+"))")
			parts := []string{"select id as candidate_id from " + rootName}
			if needDatapoints {
				parts = append(parts, "select d.id as candidate_id from search_owners d where d.signal='metric' and d.owner='datapoint' and d.id in(select id from search_direct_datapoints) and d.parent_ref in(select ref from "+rootName+")")
			}
			if needExemplars {
				parts = append(parts, "select ec.id as candidate_id from search_exemplar_chains ec where ec.rec_ref in(select ref from "+rootName+")")
			}
			ctes = append(ctes, h.hitName+" as materialized ("+strings.Join(parts, " union ")+")")
		default:
			ctxName := fmt.Sprintf("search_ctx_%d", i)
			rootName := fmt.Sprintf("search_roots_%d", i)
			ctes = append(ctes,
				ctxName+" as materialized (select ref from search_owners where signal='' and id in(select id from "+h.rawName+"))",
				rootName+" as materialized (select o.id, o.ref from search_owners o where o.signal='metric' and o.owner='metric' and o.parent_ref is null and (o.id in(select id from "+h.rawName+") or o.resource_ref in(select ref from "+ctxName+") or o.scope_ref in(select ref from "+ctxName+")))",
				h.hitName+" as materialized ("+
					"select id as candidate_id from "+rootName+
					" union select d.id as candidate_id from search_owners d where d.signal='metric' and d.owner='datapoint' and d.id in(select id from search_direct_datapoints) and (d.id in(select id from "+h.rawName+") or d.parent_ref in(select ref from "+rootName+"))"+
					" union select ec.id as candidate_id from search_exemplar_chains ec where ec.id in(select id from "+h.rawName+") or ec.dp_id in(select id from "+h.rawName+") or ec.rec_ref in(select ref from "+rootName+"))",
			)
		}
	}
	if allLeavesIndexed {
		ctes = append(ctes, "search_candidates as (select id, root_key from search_owners where signal='metric' and id in("+strings.Join(hitUnions, " union ")+"))")
		return strings.Join(ctes, ", ")
	}
	candidates := []string{"select id, root_key from search_owners where signal='metric' and owner='metric' and parent_ref is null"}
	if needDatapoints {
		candidates = append(candidates, "select id, root_key from search_owners where signal='metric' and owner='datapoint' and id in(select id from search_direct_datapoints)")
	}
	if needExemplars {
		candidates = append(candidates, "select id, root_key from search_exemplar_chains")
	}
	ctes = append(ctes, "search_candidates as ("+strings.Join(candidates, " union all ")+")")
	return strings.Join(ctes, ", ")
}
