package searchindex

import (
	"fmt"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
)

// StepVerifyMode controls which eval step tables are inspected during
// experiment verification.
type StepVerifyMode uint8

const (
	// StepVerifyFull checks both scalar step columns and variant payload columns.
	StepVerifyFull StepVerifyMode = iota
	// StepVerifyScalarOnly checks eval_step_rows without joining eval_step_payloads.
	StepVerifyScalarOnly
	// StepVerifyPayloadOnly checks only eval_step_payloads without joining eval_step_rows.
	StepVerifyPayloadOnly
)

// SearchOptions configures optional search compilation behaviour.
type SearchOptions struct {
	// SkipAttributeCatalogue keeps attribute lookups purely native when the
	// caller already scopes to a single root record (such as GetTraceView).
	SkipAttributeCatalogue bool
	// TraceLevelEligibility allows single positive untargeted words on spans to
	// match directly against root-grain token postings for trace eligibility.
	TraceLevelEligibility bool
	// RootPrefilterOnly emits conservative root-grain prefilters without native
	// verification for sorted top-K candidate collection.
	RootPrefilterOnly bool
	// TargetExperimentExpr scopes correlated experiment verification subqueries
	// to a single bound experiment UUID expression (for example "try_cast($1 as uuid)").
	TargetExperimentExpr string
	// TargetExperimentListExpr scopes experiment verification subqueries to a
	// batch of candidate experiment UUIDs via an SQL subquery expression (for
	// example "(select id from uuid_list($1))"). Ignored when TargetExperimentExpr is set.
	TargetExperimentListExpr string
	// StepVerifyMode narrows step verification to eval_step_rows only,
	// eval_step_payloads only, or both joined.
	StepVerifyMode StepVerifyMode
	// EvalCaseScope compiles single-run per-case match predicates against the
	// run-view CTE aliases without re-unnesting other experiments.
	EvalCaseScope bool
}

func BuildSearchSQLWithOptions(node *search.QueryNode, mapper search.FieldMapper, timeCondition string, timeParams []search.NamedParam, signal, scope string, shared *SharedScope, opts SearchOptions) (string, string, []any, error) {
	return buildSearchSQLInternal(node, mapper, timeCondition, timeParams, signal, scope, shared, opts)
}

func isCatalogueAttributeSignal(signal string) bool {
	return signal == "span" || signal == "log" || signal == "metric"
}

func isAttributeRoot(signal, owner string, root any) bool {
	rootStr, ok := root.(string)
	if !ok {
		return false
	}
	switch signal {
	case "span":
		return (owner == "span" || owner == "resource" || owner == "scope" || owner == "event" || owner == "link") && rootStr == "attributes"
	case "log":
		if owner == "log" {
			return rootStr == "attributes" || rootStr == "body"
		}
		return (owner == "resource" || owner == "scope") && rootStr == "attributes"
	case "metric":
		if owner == "metric" {
			return false
		}
		return (owner == "datapoint" || owner == "exemplar" || owner == "resource" || owner == "scope") && rootStr == "attributes"
	default:
		return false
	}
}

func hasCatalogueAttribute(signal string, node *search.QueryNode) bool {
	if !isCatalogueAttributeSignal(signal) || node == nil {
		return false
	}
	singleSpanChild := signal == "span" && !search.HasUntargetedText(node) && !search.HasUnscopedField(node) && search.ChildFieldCount(node) == 1
	var walk func(*search.QueryNode) bool
	walk = func(n *search.QueryNode) bool {
		if n == nil {
			return false
		}
		if n.Type == "group" {
			if n.Group == nil {
				return false
			}
			for i := range n.Group.Children {
				if walk(&n.Group.Children[i]) {
					return true
				}
			}
			return false
		}
		if n.Type != "condition" || n.Query == nil || n.Query.Field == nil {
			return false
		}
		f := n.Query.Field
		if f.Owner == "" && f.SearchScope == "global" {
			return false
		}
		if len(f.UnscopedPath()) > 0 {
			path := f.UnscopedPath()
			if len(path) >= 2 && path[0] == "attributes" {
				return true
			}
			return false
		}
		ref, err := f.Reference(signal)
		if err != nil || len(ref.Path) <= 1 {
			return false
		}
		if singleSpanChild && (ref.Owner == "event" || ref.Owner == "link") {
			return false
		}
		return isAttributeRoot(signal, ref.Owner, ref.Path[0])
	}
	return walk(node)
}

func positiveCounterpart(op string) (string, bool) {
	switch op {
	case "!=":
		return "=", true
	case "NOT CONTAINS":
		return "CONTAINS", true
	case "NOT LIKE":
		return "LIKE", true
	case "NOT REGEXP":
		return "REGEXP", true
	case "NOT IN":
		return "IN", true
	default:
		return op, false
	}
}

func isNumericDoubleOp(op string) bool {
	switch op {
	case "=", "!=", "<", "<=", ">", ">=", "IN", "NOT IN":
		return true
	default:
		return false
	}
}

func addParam(params *[]search.NamedParam, name string, value any) string {
	*params = append(*params, search.NamedParam{Name: fmt.Sprintf("%s_%d", name, len(*params)), Value: value})
	return fmt.Sprintf("$%d", len(*params))
}

func tryCompileCatalogueAttr(signal string, field *search.FieldDefinition, q *search.Query, mapper search.FieldMapper, hits *[]rawHit, params *[]search.NamedParam) (planNode, bool, error) {
	if !isCatalogueAttributeSignal(signal) || field == nil {
		return planNode{}, false, nil
	}
	if q.FieldOperator == "" {
		return planNode{}, false, fmt.Errorf("invalid condition: missing field or operator: %w", search.ErrInvalidQuery)
	}
	if unscoped := field.UnscopedPath(); len(unscoped) > 0 {
		root, ok := unscoped[0].(string)
		if !ok || len(unscoped) < 2 || root != "attributes" {
			return planNode{}, false, nil
		}
		n, err := compileUnscopedCatalogueAttr(signal, unscoped, field, q, mapper, hits, params)
		return n, true, err
	}
	ref, err := field.Reference(signal)
	if err != nil || len(ref.Path) <= 1 || !isAttributeRoot(signal, ref.Owner, ref.Path[0]) {
		return planNode{}, false, nil
	}
	if ref.Owner == "resource" || ref.Owner == "scope" {
		n, err := compileContextCatalogueAttr(signal, ref.Owner, ref.Path, ref.Type, field, q, mapper, params, hits)
		return n, true, err
	}
	n, err := compileOwnedCatalogueAttr(signal, ref.Owner, ref.Path, ref.Type, field, q, mapper, hits, params)
	return n, true, err
}

func compileUnscopedCatalogueAttr(signal string, path []any, field *search.FieldDefinition, q *search.Query, mapper search.FieldMapper, hits *[]rawHit, params *[]search.NamedParam) (planNode, error) {
	var branches []planNode

	// Context owners (resource / scope) live in small signal='' rows and resolve
	// cleanly to root UUIDs without touching millions of signal owners.
	ctxNode, err := compileContextCatalogueAttrSet(signal, []string{"resource", "scope"}, path, field.Type, field, q, mapper, params, hits)
	if err != nil {
		return planNode{}, err
	}
	branches = append(branches, ctxNode)

	switch signal {
	case "log":
		directNode, err := compileOwnedCatalogueAttr(signal, "log", path, field.Type, field, q, mapper, hits, params)
		if err != nil {
			return planNode{}, err
		}
		branches = append(branches, directNode)
	case "span":
		directNode, err := compileMultiOwnedCatalogueAttr(signal, []string{"span", "event", "link"}, "span_any", path, field.Type, field, q, mapper, hits, params)
		if err != nil {
			return planNode{}, err
		}
		branches = append(branches, directNode)
	case "metric":
		directNode, err := compileMultiOwnedCatalogueAttr(signal, []string{"datapoint", "exemplar"}, "metric_any", path, field.Type, field, q, mapper, hits, params)
		if err != nil {
			return planNode{}, err
		}
		branches = append(branches, directNode)
	}
	return makePlanOr(branches), nil
}

func validateOperatorAndValue(kind string, mode search.OperandMode, q *search.Query, params *[]search.NamedParam) error {
	valExpr := search.ResolvedExpression{
		SQL:           search.AttributeValueExpression(kind, "v"),
		ValueSQL:      "v",
		PresentSQL:    "true",
		AttributeKind: kind,
		OperandMode:   mode,
	}
	tmp := append([]search.NamedParam(nil), *params...)
	_, err := search.BuildOperatorCondition(valExpr, q, &tmp)
	return err
}

func appendPathsFilter(ownerClause, pathJSON, kind string, params *[]search.NamedParam) string {
	pathParam := addParam(params, "attr_path", pathJSON)
	sql := ownerClause + " and is_attribute and path = " + pathParam + "::json"
	if kind != "" {
		kindParam := addParam(params, "attr_kind", kind)
		sql += " and kind = " + kindParam
	}
	return sql
}

func scalarValueExpr(kind string) (search.ResolvedExpression, bool) {
	switch kind {
	case "string", "empty":
		return search.ResolvedExpression{SQL: "v.value", OperandMode: search.TextOperand}, true
	case "bool":
		return search.ResolvedExpression{SQL: "v.value", OperandMode: search.BooleanOperand}, true
	case "int64":
		return search.ResolvedExpression{SQL: "try_cast(v.value as bigint)", OperandMode: search.AttributeSignedIntegerOperand}, true
	case "double":
		return search.ResolvedExpression{SQL: "try_cast(v.value as double)", OperandMode: search.AttributeDoubleOperand}, true
	default:
		return search.ResolvedExpression{}, false
	}
}

func contextIDColumn(signal, owner string) string {
	if signal == "metric" {
		if owner == "resource" {
			return "s.resource_id"
		}
		return "s.scope_id"
	}
	prefix := "s."
	if signal == "log" {
		prefix = "l."
	}
	return prefix + owner + ".id"
}

func compileContextCatalogueAttr(signal, owner string, path []any, requestedType string, field *search.FieldDefinition, q *search.Query, mapper search.FieldMapper, params *[]search.NamedParam, hits *[]rawHit) (planNode, error) {
	return compileContextCatalogueAttrSet(signal, []string{owner}, path, requestedType, field, q, mapper, params, hits)
}

func compileContextCatalogueAttrSet(signal string, owners []string, path []any, requestedType string, field *search.FieldDefinition, q *search.Query, mapper search.FieldMapper, params *[]search.NamedParam, hits *[]rawHit) (planNode, error) {
	kind, mode, err := search.AttributeKind(requestedType)
	if err != nil {
		return planNode{}, err
	}
	pathJSON := jsonText(path)
	op := q.FieldOperator
	if err := validateOperatorAndValue(kind, mode, q, params); err != nil {
		return planNode{}, err
	}

	var ownerClause string
	if len(owners) == 1 {
		ownerParam := addParam(params, "attr_owner", owners[0])
		ownerClause = "owner = " + ownerParam
	} else {
		p0 := addParam(params, "attr_owner", owners[0])
		p1 := addParam(params, "attr_owner", owners[1])
		ownerClause = "owner in (" + p0 + "," + p1 + ")"
	}
	pathPred := appendPathsFilter(ownerClause, pathJSON, kind, params)

	if op == "IS NULL" {
		if len(owners) > 1 {
			return makePlanConst(false), nil
		}
		// resource/scope MissingIsNull: any context lacking a present posting matches IS NULL.
		col := contextIDColumn(signal, owners[0])
		sub := "select try_cast(o.record_key as uuid) from search_owners o join search_postings sp on sp.owner_id=o.id where o.signal='' and o.owner='" + owners[0] + "' and sp.path_id in (select id from search_paths where " + pathPred + ") and try_cast(o.record_key as uuid) is not null"
		return makePlanRoot("(" + col + " is null or " + col + " not in (" + sub + "))"), nil
	}

	if op == "IS NOT NULL" {
		return emitContextMatches(signal, owners, "sp.path_id in (select id from search_paths where "+pathPred+")", ""), nil
	}

	posOp, isNeg := positiveCounterpart(op)
	exactScalar := (kind == "string" || kind == "bool" || kind == "int64" || kind == "empty") || (kind == "double" && isNumericDoubleOp(op))
	if exactScalar {
		valExpr, _ := scalarValueExpr(kind)
		qPos := *q
		qPos.FieldOperator = posOp
		valCond, err := search.BuildOperatorCondition(valExpr, &qPos, params)
		if err != nil {
			return planNode{}, err
		}
		kindParam := addParam(params, "attr_vkind", kind)
		valSub := "select v.id from search_values v where v.kind=" + kindParam + " and (" + valCond + ")"
		postingFilter := "sp.path_id in (select id from search_paths where " + pathPred + ") and sp.value_id "
		if isNeg {
			postingFilter += "not in (" + valSub + ")"
		} else {
			postingFilter += "in (" + valSub + ")"
		}
		return emitContextMatches(signal, owners, postingFilter, ""), nil
	}

	// Untyped or non-scalar (double pattern, array, map, bytes) on context owners:
	// prefilter the 198 shared context rows first, then run native verify on matches.
	var postingFilter string
	if kind == "" {
		qPos := *q
		qPos.FieldOperator = posOp
		valCond, err := search.BuildOperatorCondition(search.Text("v.value"), &qPos, params)
		if err != nil {
			return planNode{}, err
		}
		valSub := "select v.id from search_values v where v.kind in ('string','int64','bool','empty') and (" + valCond + ")"
		valOp := "in"
		if isNeg {
			valOp = "not in"
		}
		postingFilter = "sp.path_id in (select id from search_paths where " + pathPred + ") and (" +
			"(sp.path_id in (select id from search_paths where " + pathPred + " and kind in ('string','int64','bool','empty')) and sp.value_id " + valOp + " (" + valSub + "))" +
			" or sp.path_id in (select id from search_paths where " + pathPred + " and kind in ('double','bytes','array','map')))"
	} else {
		postingFilter = "sp.path_id in (select id from search_paths where " + pathPred + ")"
	}

	nativeCond, err := nativeCondForOwners(signal, owners, field, q, mapper, params)
	if err != nil {
		return planNode{}, err
	}
	return emitContextMatches(signal, owners, postingFilter, nativeCond), nil
}

func emitContextMatches(signal string, owners []string, postingFilter, nativeVerify string) planNode {
	var parts []string
	for _, owner := range owners {
		col := contextIDColumn(signal, owner)
		sub := "select try_cast(o.record_key as uuid) from search_owners o join search_postings sp on sp.owner_id=o.id where o.signal='' and o.owner='" + owner + "' and (" + postingFilter + ")"
		parts = append(parts, col+" in ("+sub+")")
	}
	pred := "(" + strings.Join(parts, " or ") + ")"
	if len(parts) == 1 {
		pred = parts[0]
	}
	if nativeVerify != "" {
		pred = "(" + pred + " and " + nativeVerify + ")"
	}
	return makePlanRoot(pred)
}

func nativeCondForOwners(signal string, owners []string, field *search.FieldDefinition, q *search.Query, mapper search.FieldMapper, params *[]search.NamedParam) (string, error) {
	if len(owners) == 1 {
		fCopy := *field
		if len(fCopy.UnscopedPath()) > 0 {
			fCopy = search.FieldDefinition{Owner: owners[0], Path: fCopy.UnscopedPath(), Type: fCopy.Type}
		}
		exprs, err := mapper(&fCopy, q, params)
		if err != nil {
			return "", err
		}
		conds := make([]string, len(exprs))
		for i, e := range exprs {
			c, err := search.BuildOperatorCondition(e, q, params)
			if err != nil {
				return "", err
			}
			conds[i] = c
		}
		return "(" + strings.Join(conds, " and ") + ")", nil
	}
	var conds []string
	for _, owner := range owners {
		fCopy := search.FieldDefinition{Owner: owner, Path: field.UnscopedPath(), Type: field.Type}
		exprs, err := mapper(&fCopy, q, params)
		if err != nil {
			return "", err
		}
		for _, e := range exprs {
			c, err := search.BuildOperatorCondition(e, q, params)
			if err != nil {
				return "", err
			}
			conds = append(conds, c)
		}
	}
	return "(" + strings.Join(conds, " or ") + ")", nil
}

func compileOwnedCatalogueAttr(signal, owner string, path []any, requestedType string, field *search.FieldDefinition, q *search.Query, mapper search.FieldMapper, hits *[]rawHit, params *[]search.NamedParam) (planNode, error) {
	return compileMultiOwnedCatalogueAttr(signal, []string{owner}, owner, path, requestedType, field, q, mapper, hits, params)
}

func compileMultiOwnedCatalogueAttr(signal string, owners []string, rawOwnerLabel string, path []any, requestedType string, field *search.FieldDefinition, q *search.Query, mapper search.FieldMapper, hits *[]rawHit, params *[]search.NamedParam) (planNode, error) {
	kind, mode, err := search.AttributeKind(requestedType)
	if err != nil {
		return planNode{}, err
	}
	pathJSON := jsonText(path)
	op := q.FieldOperator
	if err := validateOperatorAndValue(kind, mode, q, params); err != nil {
		return planNode{}, err
	}
	if op == "IS NULL" && (len(owners) > 1 || len(field.UnscopedPath()) > 0) {
		return makePlanConst(false), nil
	}

	idx := len(*hits)
	pathsCTE := fmt.Sprintf("search_attr_paths_%d", idx)
	valsCTE := fmt.Sprintf("search_attr_vals_%d", idx)
	rawName := fmt.Sprintf("search_raw_%d", idx)
	hitName := fmt.Sprintf("search_hits_%d", idx)

	var ownerClause string
	if len(owners) == 1 {
		ownerParam := addParam(params, "attr_owner", owners[0])
		ownerClause = "owner = " + ownerParam
	} else {
		pList := make([]string, len(owners))
		for i, o := range owners {
			pList[i] = addParam(params, "attr_owner", o)
		}
		ownerClause = "owner in (" + strings.Join(pList, ",") + ")"
	}
	pathPred := appendPathsFilter(ownerClause, pathJSON, kind, params)
	extraCTEs := []string{
		pathsCTE + " as materialized (select id, owner, kind from search_paths where " + pathPred + ")",
	}

	kindExpr := ""
	pathFilter := "sp.path_id in(select id from " + pathsCTE + ")"
	fromClause := "from search_postings sp"
	if rawOwnerLabel == "span_any" {
		fromClause += " join " + pathsCTE + " p on p.id = sp.path_id"
		pathFilter = "true"
		kindExpr = ", (case p.owner when 'span' then 2::utinyint else 3::utinyint end) as kind"
	} else if rawOwnerLabel == "metric_any" {
		fromClause += " join " + pathsCTE + " p on p.id = sp.path_id"
		pathFilter = "true"
		kindExpr = ", (case p.owner when 'datapoint' then 6::utinyint else 7::utinyint end) as kind"
	}

	var hitSQL string
	posOp, isNeg := positiveCounterpart(op)
	exactScalar := op == "IS NOT NULL" ||
		(kind == "string" || kind == "bool" || kind == "int64" || kind == "empty") ||
		(kind == "double" && isNumericDoubleOp(op))

	switch {
	case op == "IS NULL":
		signalParam := addParam(params, "attr_signal", signal)
		ownerParam := addParam(params, "attr_owner", owners[0])
		hitSQL = "select o.id from search_owners o where o.signal = " + signalParam + " and o.owner = " + ownerParam +
			" and not exists (select 1 from search_postings sp where sp.owner_id = o.id and sp.path_id in (select id from " + pathsCTE + "))"

	case op == "IS NOT NULL":
		whereClause := ""
		if pathFilter != "true" {
			whereClause = " where " + pathFilter
		}
		hitSQL = "select sp.owner_id as id" + kindExpr + " " + fromClause + whereClause

	case exactScalar:
		valExpr, _ := scalarValueExpr(kind)
		qPos := *q
		qPos.FieldOperator = posOp
		valCond, err := search.BuildOperatorCondition(valExpr, &qPos, params)
		if err != nil {
			return planNode{}, err
		}
		kindParam := addParam(params, "attr_vkind", kind)
		extraCTEs = append(extraCTEs, valsCTE+" as materialized (select v.id from search_values v where v.kind = "+kindParam+" and ("+valCond+"))")
		valOp := "in"
		if isNeg {
			valOp = "not in"
		}
		pred := "sp.value_id " + valOp + "(select id from " + valsCTE + ")"
		if pathFilter != "true" {
			pred = pathFilter + " and " + pred
		}
		hitSQL = "select sp.owner_id as id" + kindExpr + " " + fromClause + " where " + pred

	case kind == "":
		qPos := *q
		qPos.FieldOperator = posOp
		valCond, err := search.BuildOperatorCondition(search.Text("v.value"), &qPos, params)
		if err != nil {
			return planNode{}, err
		}
		extraCTEs = append(extraCTEs, valsCTE+" as materialized (select v.id from search_values v where v.kind in ('string','int64','bool','empty') and ("+valCond+"))")
		valOp := "in"
		if isNeg {
			valOp = "not in"
		}
		scalarPred := "sp.path_id in(select id from " + pathsCTE + " where kind in ('string','int64','bool','empty')) and sp.value_id " + valOp + "(select id from " + valsCTE + ")"
		if rawOwnerLabel == "span_any" || rawOwnerLabel == "metric_any" {
			scalarPred = "p.kind in ('string','int64','bool','empty') and sp.value_id " + valOp + "(select id from " + valsCTE + ")"
		}
		scalarBranch := "select sp.owner_id as id" + kindExpr + " " + fromClause + " where " + scalarPred
		var verifyBranches []string
		includeKindCol := rawOwnerLabel == "span_any" || rawOwnerLabel == "metric_any"
		for _, o := range owners {
			nativeSQL, err := buildOwnerNativeVerifySQL(o, path, requestedType, field, q, mapper, params, pathsCTE, true, includeKindCol)
			if err != nil {
				return planNode{}, err
			}
			verifyBranches = append(verifyBranches, nativeSQL)
		}
		hitSQL = scalarBranch + " union all " + strings.Join(verifyBranches, " union all ")

	default:
		var verifyBranches []string
		includeKindCol := rawOwnerLabel == "span_any" || rawOwnerLabel == "metric_any"
		for _, o := range owners {
			nativeSQL, err := buildOwnerNativeVerifySQL(o, path, requestedType, field, q, mapper, params, pathsCTE, false, includeKindCol)
			if err != nil {
				return planNode{}, err
			}
			verifyBranches = append(verifyBranches, nativeSQL)
		}
		hitSQL = strings.Join(verifyBranches, " union all ")
	}

	*hits = append(*hits, rawHit{
		rawName:   rawName,
		hitName:   hitName,
		owner:     rawOwnerLabel,
		extraCTEs: extraCTEs,
		sql:       hitSQL,
	})
	return makePlanCand(hitName), nil
}

func buildOwnerNativeVerifySQL(owner string, path []any, requestedType string, field *search.FieldDefinition, q *search.Query, mapper search.FieldMapper, params *[]search.NamedParam, pathsCTE string, nonScalarOnly, includeKindCol bool) (string, error) {
	fCopy := *field
	if len(fCopy.UnscopedPath()) > 0 {
		fCopy = search.FieldDefinition{Owner: owner, Path: path, Type: requestedType}
	}
	exprs, err := mapper(&fCopy, q, params)
	if err != nil {
		return "", err
	}
	var conds []string
	for _, e := range exprs {
		e.Correlation = ""
		c, err := search.BuildOperatorCondition(e, q, params)
		if err != nil {
			return "", err
		}
		conds = append(conds, c)
	}
	nativePred := "(" + strings.Join(conds, " and ") + ")"

	kindFilter := ""
	if nonScalarOnly {
		kindFilter = " and p.kind in ('double','bytes','array','map')"
	}
	ownerFilter := "select sp.owner_id from search_postings sp join " + pathsCTE + " p on p.id = sp.path_id where p.owner = '" + owner + "'" + kindFilter

	kindCol := ""
	if includeKindCol {
		switch owner {
		case "span":
			kindCol = ", 2::utinyint as kind"
		case "event", "link":
			kindCol = ", 3::utinyint as kind"
		case "datapoint":
			kindCol = ", 6::utinyint as kind"
		case "exemplar":
			kindCol = ", 7::utinyint as kind"
		}
	}
	switch owner {
	case "span":
		return "select matched.id" + kindCol + " from search_owners matched join spans s on s.trace_id = try_cast(split_part(matched.root_key,':',1) as uuid) and s.span_id = try_cast('0x'||split_part(matched.root_key,':',2) as ubigint) where matched.signal='span' and matched.owner='span' and matched.id in(" + ownerFilter + ") and (" + nativePred + ")", nil
	case "event":
		return "select matched.id" + kindCol + " from search_owners matched join spans s on s.trace_id = try_cast(split_part(matched.root_key,':',1) as uuid) and s.span_id = try_cast('0x'||split_part(matched.root_key,':',2) as ubigint) cross join unnest(s.events) as u(e) where matched.signal='span' and matched.owner='event' and matched.id in(" + ownerFilter + ") and e.id = try_cast(matched.record_key as uuid) and (" + nativePred + ")", nil
	case "link":
		return "select matched.id" + kindCol + " from search_owners matched join spans s on s.trace_id = try_cast(split_part(matched.root_key,':',1) as uuid) and s.span_id = try_cast('0x'||split_part(matched.root_key,':',2) as ubigint) cross join unnest(s.links) as u(l) where matched.signal='span' and matched.owner='link' and matched.id in(" + ownerFilter + ") and l.id = try_cast(matched.record_key as uuid) and (" + nativePred + ")", nil
	case "log":
		return "select matched.id from search_owners matched join logs l on l.id = try_cast(matched.record_key as uuid) where matched.signal='log' and matched.owner='log' and matched.id in(" + ownerFilter + ") and (" + nativePred + ")", nil
	case "datapoint":
		return "select matched.id" + kindCol + " from search_owners matched join metric_points d on d.id = try_cast(matched.record_key as uuid) and d.metric_id = try_cast(matched.root_key as uuid) where matched.signal='metric' and matched.owner='datapoint' and matched.id in(" + ownerFilter + ") and (" + nativePred + ")", nil
	case "exemplar":
		return "select matched.id" + kindCol + " from search_owners matched join exemplars e on e.id = try_cast(matched.record_key as uuid) where matched.signal='metric' and matched.owner='exemplar' and matched.id in(" + ownerFilter + ") and (" + nativePred + ")", nil
	default:
		return "", fmt.Errorf("unsupported catalogue verify owner %q: %w", owner, search.ErrInvalidQuery)
	}
}
