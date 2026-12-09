package searchindex

import (
	"fmt"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/texttokens"
)

const (
	ownerKindSpan      = 2
	ownerKindSpanChild = 3
	ownerKindDatapoint = 6
	ownerKindExemplar  = 7

	stdSpanScope   = "try_cast(split_part(search_record.root_key,':',1) as uuid)=s.trace_id and try_cast('0x'||split_part(search_record.root_key,':',2) as ubigint)=s.span_id"
	stdLogScope    = "try_cast(search_record.root_key as uuid)=l.id"
	stdMetricScope = "try_cast(search_record.root_key as uuid)=s.id"
)

// SharedSignalQuery pairs a signal name with its parsed search query tree so
// cross-signal callers (such as Home discovery) can share token and
// postings lookups across signals in a single SQL statement.
type SharedSignalQuery struct {
	Signal string
	Node   *search.QueryNode
}

// SharedScope holds pre-hoisted token lookup and root-grain postings CTEs
// shared across multiple signals in one outer WITH statement.
type SharedScope struct {
	ctes      []string
	args      []any
	wordIdx   map[string]int
	phraseIdx map[string]int
}

// NewSharedScope builds hoisted search_tokens and root-grain search_token_postings
// CTEs when at least two signals evaluate untargeted text.
func NewSharedScope(queries []SharedSignalQuery) *SharedScope {
	var activeSignals []string
	seenSignal := map[string]bool{}
	var words []string
	tokIdx := map[string]int{}
	var singleWords []string
	wordIdx := map[string]int{}
	var phrases [][]string
	phraseIdx := map[string]int{}

	addWord := func(w string) {
		if _, exists := tokIdx[w]; !exists {
			tokIdx[w] = len(words)
			words = append(words, w)
		}
	}
	collectUntargetedTerms(queries, &activeSignals, seenSignal, addWord, &singleWords, wordIdx, &phrases, phraseIdx)
	if len(activeSignals) < 2 || len(words) == 0 {
		return nil
	}

	sigFilter := SignalFilterSQL(activeSignals)
	ctes := make([]string, 0, len(words)+len(singleWords)+len(phrases))
	args := make([]any, len(words))
	for i, word := range words {
		args[i] = strings.ToLower(word)
		param := fmt.Sprintf("$%d", i+1)
		toksName := fmt.Sprintf("search_shared_toks_%d", i)
		ctes = append(ctes, toksName+` as materialized (select id from search_tokens where `+TokenPredicateSQL(word, param)+`)`)
	}
	for _, word := range singleWords {
		i := wordIdx[word]
		toksName := fmt.Sprintf("search_shared_toks_%d", tokIdx[word])
		rawName := fmt.Sprintf("search_shared_raw_%d", i)
		ctes = append(ctes, rawName+` as materialized (`+intersectedTokenPostingsSQL([]string{toksName}, sigFilter)+`)`)
	}
	for i, phrase := range phrases {
		tokNames := make([]string, len(phrase))
		for j, w := range phrase {
			tokNames[j] = fmt.Sprintf("search_shared_toks_%d", tokIdx[w])
		}
		rawName := fmt.Sprintf("search_shared_praw_%d", i)
		ctes = append(ctes, rawName+` as materialized (`+intersectedTokenPostingsSQL(tokNames, sigFilter)+`)`)
	}
	return &SharedScope{
		ctes:      ctes,
		args:      args,
		wordIdx:   wordIdx,
		phraseIdx: phraseIdx,
	}
}

func collectUntargetedTerms(
	queries []SharedSignalQuery,
	activeSignals *[]string,
	seenSignal map[string]bool,
	addWord func(string),
	singleWords *[]string,
	wordIdx map[string]int,
	phrases *[][]string,
	phraseIdx map[string]int,
) {
	var walk func(*search.QueryNode)
	walk = func(node *search.QueryNode) {
		if node == nil {
			return
		}
		if node.Type == "group" {
			if node.Group != nil {
				for i := range node.Group.Children {
					walk(&node.Group.Children[i])
				}
			}
			return
		}
		if node.Query == nil {
			return
		}
		isUntargeted := (node.Type == "text" && node.Query.Field == nil) ||
			(node.Type == "condition" && node.Query.Field != nil && node.Query.Field.Owner == "" && node.Query.Field.SearchScope == "global")
		if !isUntargeted {
			return
		}
		words := splitWords(node.Query.Value)
		if len(words) == 0 {
			return
		}
		for _, w := range words {
			addWord(w)
		}
		if IsQuotedTextQuery(node.Query.Value) && len(words) > 1 {
			key := strings.Join(words, "\x00")
			if _, ok := phraseIdx[key]; !ok {
				phraseIdx[key] = len(*phrases)
				*phrases = append(*phrases, append([]string(nil), words...))
			}
			return
		}
		for _, w := range words {
			if _, ok := wordIdx[w]; !ok {
				wordIdx[w] = len(*singleWords)
				*singleWords = append(*singleWords, w)
			}
		}
	}
	for _, q := range queries {
		if q.Node == nil || !search.HasUntargetedText(q.Node) {
			continue
		}
		if !seenSignal[q.Signal] {
			seenSignal[q.Signal] = true
			*activeSignals = append(*activeSignals, q.Signal)
		}
		walk(q.Node)
	}
}

// CTEs returns the comma-joined CTE definitions without a leading WITH keyword.
func (s *SharedScope) CTEs() string {
	if s == nil {
		return ""
	}
	return strings.Join(s.ctes, ", ")
}

// Args returns the bound parameter values for the hoisted shared CTEs.
func (s *SharedScope) Args() []any {
	if s == nil {
		return nil
	}
	return append([]any(nil), s.args...)
}

func BuildSearchSQL(node *search.QueryNode, mapper search.FieldMapper, timeCondition string, timeParams []search.NamedParam, signal, scope string) (string, string, []any, error) {
	return BuildSearchSQLWithScope(node, mapper, timeCondition, timeParams, signal, scope, nil)
}

func BuildSearchSQLWithScope(node *search.QueryNode, mapper search.FieldMapper, timeCondition string, timeParams []search.NamedParam, signal, scope string, shared *SharedScope) (string, string, []any, error) {
	return BuildSearchSQLWithOptions(node, mapper, timeCondition, timeParams, signal, scope, shared, SearchOptions{})
}

func buildSearchSQLInternal(node *search.QueryNode, mapper search.FieldMapper, timeCondition string, timeParams []search.NamedParam, signal, scope string, shared *SharedScope, opts SearchOptions) (string, string, []any, error) {
	if err := search.ValidateQueryTree(node); err != nil {
		return "", "", nil, err
	}
	hasText := search.HasUntargetedText(node)
	useNative := !hasText &&
		(opts.SkipAttributeCatalogue || !hasCatalogueAttribute(signal, node)) &&
		(canUseNativeSearch(signal, node) ||
			(signal != "metric" && !search.HasUnscopedField(node) && !search.HasChildField(node)))
	if useNative {
		return search.BuildSearchSQL(node, mapper, timeCondition, timeParams)
	}
	switch signal {
	case "span", "log", "metric", "experiment":
	default:
		return "", "", nil, fmt.Errorf("invalid search signal: %w", search.ErrInvalidQuery)
	}

	if hasText {
		if cte, where, args, ok := singleTextSearchSQL(node, timeCondition, timeParams, signal, shared, opts); ok {
			return cte, where, args, nil
		}
		return compileTextAndVerifySearch(node, mapper, timeCondition, timeParams, signal, shared, opts)
	}

	fastScope := rewriteCandidateScope(signal, scope)
	params := append([]search.NamedParam(nil), timeParams...)
	var hits []rawHit

	plan, ok, err := compileSearchPlan(node, mapper, signal, &hits, &params, opts)
	if err != nil {
		return "", "", nil, err
	}
	if !ok {
		cteBody := ""
		where := "true"
		if timeCondition != "" {
			where = timeCondition
		}
		return cteBody, where, search.Arguments(params), nil
	}

	cteBody, candidateWhere := materializeSearchPlan(signal, scope, fastScope, hits, plan)
	cte := ""
	if cteBody != "" {
		cte = "with " + cteBody
	}
	if timeCondition != "" {
		if cte == "" {
			return "", "(" + candidateWhere + ") and " + timeCondition, search.Arguments(params), nil
		}
		return cte, "(" + candidateWhere + ") and " + timeCondition, search.Arguments(params), nil
	}
	return cte, candidateWhere, search.Arguments(params), nil
}

// canUseNativeSearch reports whether signal can evaluate a query directly
// against flat native tables without sibling pooling or nested view expansion.
func canUseNativeSearch(signal string, node *search.QueryNode) bool {
	switch signal {
	case "log":
		return true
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
	return texttokens.SplitWords(value)
}

func intersectedTokenPostingsSQL(tokNames []string, sigFilterSQL string) string {
	if len(tokNames) == 1 {
		return `select distinct tp.signal, tp.root_id from search_token_postings tp` +
			` where tp.signal in (` + sigFilterSQL + `) and tp.token_id in (select id from ` + tokNames[0] + `)`
	}
	var b strings.Builder
	b.WriteString(`select distinct tp0.signal, tp0.root_id from search_token_postings tp0`)
	b.WriteString(` where tp0.signal in (` + sigFilterSQL + `) and tp0.token_id in (select id from ` + tokNames[0] + `)`)
	for i := 1; i < len(tokNames); i++ {
		alias := fmt.Sprintf("tp%d", i)
		fmt.Fprintf(&b, ` and exists(select 1 from search_token_postings %s where %s.signal = tp0.signal and %s.root_id = tp0.root_id and %s.token_id in (select id from %s))`,
			alias, alias, alias, alias, tokNames[i])
	}
	return b.String()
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

func rewriteCandidateScope(signal, scope string) string {
	switch {
	case signal == "span" && scope == stdSpanScope:
		return "search_record.root_trace_id=s.trace_id and search_record.root_span_id=s.span_id"
	case signal == "log" && scope == stdLogScope:
		return "search_record.root_uuid=l.id"
	case signal == "metric" && scope == stdMetricScope:
		return "search_record.root_uuid=s.id"
	default:
		return scope
	}
}

func candidateExtraCols(signal, scope string) string {
	switch {
	case signal == "span" && scope == stdSpanScope:
		return ", try_cast(split_part(root_key,':',1) as uuid) as root_trace_id, try_cast('0x'||split_part(root_key,':',2) as ubigint) as root_span_id"
	case (signal == "log" && scope == stdLogScope) || (signal == "metric" && scope == stdMetricScope):
		return ", try_cast(root_key as uuid) as root_uuid"
	default:
		return ""
	}
}

func rootSetMembershipSQL(signal, scope, cteName string) (string, string) {
	switch {
	case signal == "span" && scope == stdSpanScope:
		proj := "try_cast(split_part(root_key,':',1) as uuid) as root_trace_id, try_cast('0x'||split_part(root_key,':',2) as ubigint) as root_span_id"
		return proj, "(s.trace_id, s.span_id) in(select root_trace_id, root_span_id from " + cteName + ")"
	case signal == "log" && scope == stdLogScope:
		proj := "try_cast(root_key as uuid) as root_uuid"
		return proj, "l.id in(select root_uuid from " + cteName + ")"
	case signal == "metric" && scope == stdMetricScope:
		proj := "try_cast(root_key as uuid) as root_uuid"
		return proj, "s.id in(select root_uuid from " + cteName + ")"
	default:
		return "root_key", "exists(select 1 from " + cteName + " search_record where " + scope + ")"
	}
}

// singleTextSearchSQL resolves a single untargeted text word (or quoted
// same-owner phrase on owner-exact signals) directly against root-grain
// search_token_postings without UDF calls or search_owners scans.
func singleTextSearchSQL(node *search.QueryNode, timeCondition string, timeParams []search.NamedParam, signal string, shared *SharedScope, opts SearchOptions) (string, string, []any, bool) {
	if opts.SkipAttributeCatalogue {
		return "", "", nil, false
	}
	q := singleTextQuery(node)
	if q == nil || (q.FieldOperator != "CONTAINS" && q.FieldOperator != "NOT CONTAINS") {
		return "", "", nil, false
	}
	words := splitWords(q.Value)
	isQuoted := IsQuotedTextQuery(q.Value)
	if len(words) == 0 || (len(words) > 1 && !isQuoted) {
		return "", "", nil, false
	}

	switch signal {
	case "log":
		// Logs have no child owners, so single words and same-owner quoted phrases
		// are 100% exact at root+context grain.
	case "metric", "experiment":
		// Metrics and experiments are root-exact for single words (CONTAINS / NOT CONTAINS).
		// Multi-word quoted phrases fall through to filter-then-verify.
		if len(words) > 1 {
			return "", "", nil, false
		}
	case "span":
		// Trace-level eligibility is 100% exact at root+context grain for single
		// positive words. All other span queries fall through to filter-then-verify.
		if !(opts.TraceLevelEligibility || opts.RootPrefilterOnly) || q.FieldOperator != "CONTAINS" || len(words) > 1 {
			return "", "", nil, false
		}
	default:
		return "", "", nil, false
	}

	params := append([]search.NamedParam(nil), timeParams...)
	rawName := "search_postings_hits"
	var prefixCTEs []string

	if shared != nil {
		if len(words) == 1 {
			if sharedIdx, ok := shared.wordIdx[words[0]]; ok {
				rawName = fmt.Sprintf("search_shared_raw_%d", sharedIdx)
			} else {
				shared = nil
			}
		} else if sharedIdx, ok := shared.phraseIdx[strings.Join(words, "\x00")]; ok {
			rawName = fmt.Sprintf("search_shared_praw_%d", sharedIdx)
		} else {
			shared = nil
		}
	}
	if shared == nil {
		sigFilter := SignalFilterSQL([]string{signal})
		tokNames := make([]string, len(words))
		for i, w := range words {
			params = append(params, search.NamedParam{Name: fmt.Sprintf("text_%d", len(params)), Value: strings.ToLower(w)})
			param := fmt.Sprintf("$%d", len(params))
			tokName := fmt.Sprintf("search_matched_toks_%d", i)
			tokNames[i] = tokName
			prefixCTEs = append(prefixCTEs, tokName+` as materialized (select id from search_tokens where `+TokenPredicateSQL(w, param)+`)`)
		}
		prefixCTEs = append(prefixCTEs, `search_postings_hits as materialized (`+intersectedTokenPostingsSQL(tokNames, sigFilter)+`)`)
	}

	predicate := rootContextMatchSQL(signal, rawName)
	if q.FieldOperator == "NOT CONTAINS" {
		predicate = "not " + predicate
	}

	cte := ""
	if len(prefixCTEs) > 0 {
		cte = "with " + strings.Join(prefixCTEs, ", ")
	}
	if timeCondition != "" {
		predicate = "(" + predicate + ") and " + timeCondition
	}
	return cte, predicate, search.Arguments(params), true
}

func appendAttributeCTEs(ctes *[]string, hits []rawHit) {
	for _, h := range hits {
		*ctes = append(*ctes, h.extraCTEs...)
		*ctes = append(*ctes, h.rawName+" as materialized ("+h.sql+")")
	}
}

type planKind uint8

const (
	planConstFalse planKind = iota
	planConstTrue
	planRoot
	planCand
	planAnd
	planOr
)

type planNode struct {
	kind     planKind
	sql      string
	hitName  string
	children []planNode
	hasRoot  bool
	hasCand  bool
}

func makePlanConst(v bool) planNode {
	if v {
		return planNode{kind: planConstTrue}
	}
	return planNode{kind: planConstFalse}
}

func makePlanRoot(sql string) planNode {
	return planNode{kind: planRoot, sql: sql, hasRoot: true}
}

func makePlanCand(hitName string) planNode {
	return planNode{
		kind:    planCand,
		hitName: hitName,
		sql:     "search_record.id in(select candidate_id from " + hitName + ")",
		hasCand: true,
	}
}

func makePlanAnd(children []planNode) planNode {
	var flat []planNode
	var hasRoot, hasCand bool
	for _, c := range children {
		switch c.kind {
		case planConstFalse:
			return makePlanConst(false)
		case planConstTrue:
			continue
		case planAnd:
			flat = append(flat, c.children...)
		default:
			flat = append(flat, c)
		}
		hasRoot = hasRoot || c.hasRoot
		hasCand = hasCand || c.hasCand
	}
	if len(flat) == 0 {
		return makePlanConst(true)
	}
	if len(flat) == 1 {
		return flat[0]
	}
	return planNode{kind: planAnd, children: flat, hasRoot: hasRoot, hasCand: hasCand}
}

func makePlanOr(children []planNode) planNode {
	var flat []planNode
	var hasRoot, hasCand bool
	for _, c := range children {
		switch c.kind {
		case planConstTrue:
			return makePlanConst(true)
		case planConstFalse:
			continue
		case planOr:
			flat = append(flat, c.children...)
		default:
			flat = append(flat, c)
		}
		hasRoot = hasRoot || c.hasRoot
		hasCand = hasCand || c.hasCand
	}
	if len(flat) == 0 {
		return makePlanConst(false)
	}
	if len(flat) == 1 {
		return flat[0]
	}
	return planNode{kind: planOr, children: flat, hasRoot: hasRoot, hasCand: hasCand}
}

func compileSearchPlan(node *search.QueryNode, mapper search.FieldMapper, signal string, hits *[]rawHit, params *[]search.NamedParam, opts SearchOptions) (planNode, bool, error) {
	if node == nil {
		return planNode{}, false, nil
	}
	switch node.Type {
	case "condition":
		if node.Query == nil || node.Query.Field == nil {
			return planNode{}, false, fmt.Errorf("invalid condition: missing field: %w", search.ErrInvalidQuery)
		}
		if node.Query.FieldOperator == "" {
			return planNode{}, false, fmt.Errorf("invalid condition: missing field or operator: %w", search.ErrInvalidQuery)
		}
		if !opts.SkipAttributeCatalogue {
			catPlan, handled, err := tryCompileCatalogueAttr(signal, node.Query.Field, node.Query, mapper, hits, params)
			if err != nil {
				return planNode{}, false, fmt.Errorf("resolve search value: %w", err)
			}
			if handled {
				return catPlan, true, nil
			}
		}
		expressions, err := mapper(node.Query.Field, node.Query, params)
		if err != nil {
			return planNode{}, false, fmt.Errorf("resolve search value: %w", err)
		}
		resolved, err := nativeOwnerHits(signal, expressions, node.Query, params, hits)
		if err != nil {
			return planNode{}, false, fmt.Errorf("resolve search value: %w", err)
		}
		var rootParts, candParts []planNode
		for _, e := range resolved {
			cond, err := search.BuildOperatorCondition(e, node.Query, params)
			if err != nil {
				return planNode{}, false, fmt.Errorf("build operator condition: %w", err)
			}
			if strings.HasPrefix(e.ConditionSQL, "search_record.id in(") {
				hitIdx := len(*hits) - 1
				if start := strings.Index(e.ConditionSQL, "from "); start >= 0 {
					hitName := strings.TrimSuffix(e.ConditionSQL[start+5:], ")")
					candParts = append(candParts, makePlanCand(hitName))
				} else {
					candParts = append(candParts, makePlanCand((*hits)[hitIdx].hitName))
				}
			} else {
				rootParts = append(rootParts, makePlanRoot(cond))
			}
		}
		if len(node.Query.Field.UnscopedPath()) > 0 {
			var all []planNode
			if len(rootParts) > 0 {
				all = append(all, makePlanOr(rootParts))
			}
			if len(candParts) > 0 {
				all = append(all, makePlanOr(candParts))
			}
			return makePlanOr(all), true, nil
		}
		return makePlanAnd(append(rootParts, candParts...)), true, nil
	case "group":
		if node.Group == nil {
			return planNode{}, false, fmt.Errorf("BuildConditions: invalid group: missing group data: %w", search.ErrInvalidQuery)
		}
		op := strings.ToUpper(node.Group.LogicalOperator)
		if op != "AND" && op != "OR" {
			return planNode{}, false, fmt.Errorf("invalid logical operator %s: %w", node.Group.LogicalOperator, search.ErrInvalidQuery)
		}
		node = flattenSameOpGroup(node)
		if signal == "experiment" && op == "AND" {
			node = distributeExperimentGradeAND(node)
			op = strings.ToUpper(node.Group.LogicalOperator)
		}
		var children []planNode
		var pureGrades []*search.QueryNode
		for i := range node.Group.Children {
			ch := &node.Group.Children[i]
			if op == "AND" && isPureGradeNode(signal, ch) {
				pureGrades = append(pureGrades, ch)
				continue
			}
			child, ok, err := compileSearchPlan(ch, mapper, signal, hits, params, opts)
			if err != nil {
				return planNode{}, false, fmt.Errorf("BuildConditions: %w", err)
			}
			if ok {
				children = append(children, child)
			}
		}
		if len(pureGrades) > 0 {
			gradeHit, err := compilePureGradeGroupHit(pureGrades, mapper, params, hits)
			if err != nil {
				return planNode{}, false, fmt.Errorf("BuildConditions: %w", err)
			}
			children = append(children, gradeHit)
		}
		if len(children) == 0 {
			return planNode{}, false, nil
		}
		if op == "AND" {
			return makePlanAnd(children), true, nil
		}
		return makePlanOr(children), true, nil
	default:
		return planNode{}, false, fmt.Errorf("unknown node type %s: %w", node.Type, search.ErrInvalidQuery)
	}
}

func distributeMixedPlan(p planNode) planNode {
	if !p.hasRoot || !p.hasCand {
		return p
	}
	switch p.kind {
	case planOr:
		children := make([]planNode, len(p.children))
		for i, c := range p.children {
			children[i] = distributeMixedPlan(c)
		}
		return makePlanOr(children)
	case planAnd:
		var roots, cands, mixed []planNode
		for _, c := range p.children {
			dc := distributeMixedPlan(c)
			switch {
			case !dc.hasCand:
				roots = append(roots, dc)
			case !dc.hasRoot:
				cands = append(cands, dc)
			default:
				mixed = append(mixed, dc)
			}
		}
		if len(mixed) == 0 {
			return makePlanAnd(append(roots, cands...))
		}
		combos := 1
		for _, m := range mixed {
			if m.kind != planOr || combos > 8 {
				combos = 9
				break
			}
			combos *= len(m.children)
		}
		if combos > 8 {
			return makePlanAnd(append(append(roots, cands...), mixed...))
		}
		base := makePlanAnd(cands)
		expanded := []planNode{base}
		for _, m := range mixed {
			next := make([]planNode, 0, len(expanded)*len(m.children))
			for _, branch := range expanded {
				for _, opt := range m.children {
					next = append(next, makePlanAnd([]planNode{branch, opt}))
				}
			}
			expanded = next
		}
		distributed := makePlanOr(expanded)
		if len(roots) == 0 {
			return distributed
		}
		return makePlanAnd(append(roots, distributed))
	default:
		return p
	}
}

func planNeedsChildScoping(p planNode) bool {
	var walk func(planNode) bool
	walk = func(n planNode) bool {
		switch {
		case !n.hasCand:
			return false
		case !n.hasRoot:
			return countPlanCandLeaves(n) > 1
		case n.kind == planOr:
			for _, c := range n.children {
				if walk(c) {
					return true
				}
			}
			return false
		case n.kind == planAnd:
			candLeaves := 0
			for _, c := range n.children {
				if c.hasRoot && c.hasCand {
					return true
				}
				if !c.hasRoot && c.hasCand {
					candLeaves += countPlanCandLeaves(c)
				}
			}
			return candLeaves > 1
		default:
			return true
		}
	}
	return walk(p)
}

func countPlanCandLeaves(n planNode) int {
	if n.kind == planCand {
		return 1
	}
	total := 0
	for _, c := range n.children {
		total += countPlanCandLeaves(c)
	}
	return total
}

func collectPlanHitNames(n planNode, dst *[]string, seen map[string]bool) {
	if n.kind == planCand && n.hitName != "" {
		if !seen[n.hitName] {
			seen[n.hitName] = true
			*dst = append(*dst, n.hitName)
		}
		return
	}
	for _, c := range n.children {
		collectPlanHitNames(c, dst, seen)
	}
}

func candExprSQL(n planNode) string {
	switch n.kind {
	case planConstFalse:
		return "false"
	case planConstTrue:
		return "true"
	case planRoot, planCand:
		return n.sql
	case planAnd, planOr:
		joiner := " and "
		if n.kind == planOr {
			joiner = " or "
		}
		parts := make([]string, len(n.children))
		for i, c := range n.children {
			parts[i] = candExprSQL(c)
		}
		return "(" + strings.Join(parts, joiner) + ")"
	default:
		return "false"
	}
}

func evalPlanWithCandsFalse(n planNode) planNode {
	switch n.kind {
	case planConstFalse, planConstTrue, planRoot:
		return n
	case planCand:
		return makePlanConst(false)
	case planAnd:
		children := make([]planNode, len(n.children))
		for i, c := range n.children {
			children[i] = evalPlanWithCandsFalse(c)
		}
		return makePlanAnd(children)
	case planOr:
		children := make([]planNode, len(n.children))
		for i, c := range n.children {
			children[i] = evalPlanWithCandsFalse(c)
		}
		return makePlanOr(children)
	default:
		return makePlanConst(false)
	}
}

func materializeSearchPlan(signal, scope, fastScope string, hits []rawHit, rawPlan planNode) (string, string) {
	plan := distributeMixedPlan(rawPlan)
	if len(hits) == 0 {
		return "", renderRootOnly(plan)
	}

	needChildScoping := planNeedsChildScoping(plan)
	var ctes []string
	switch signal {
	case "experiment":
		ctes = buildExperimentCTEs(hits)
	case "log":
		ctes = buildLogCTEs(hits)
	case "span":
		ctes = buildSpanCTEs(hits, needChildScoping)
	default:
		ctes = buildMetricCTEs(hits)
	}

	candSeq := 0
	emitPureCand := func(cn planNode) string {
		matchedName, candName := "search_matched_ids", "search_candidates"
		if candSeq > 0 {
			matchedName = fmt.Sprintf("search_matched_ids_%d", candSeq)
			candName = fmt.Sprintf("search_candidates_%d", candSeq)
		}
		candSeq++

		var hitNames []string
		collectPlanHitNames(cn, &hitNames, map[string]bool{})
		innerWhere := candExprSQL(cn)
		var matchedIDsSQL string
		switch {
		case len(hitNames) == 0 || innerWhere == "false":
			matchedIDsSQL = "select 0::bigint as id where false"
		case !strings.Contains(innerWhere, " or ") && !strings.Contains(innerWhere, "false"):
			matchedIDsSQL = "select candidate_id as id from " + hitNames[0]
			if len(hitNames) > 1 {
				filters := make([]string, 0, len(hitNames)-1)
				for _, h := range hitNames[1:] {
					filters = append(filters, "candidate_id in(select candidate_id from "+h+")")
				}
				matchedIDsSQL += " where " + strings.Join(filters, " and ")
			}
		default:
			hitUnions := make([]string, len(hitNames))
			for i, h := range hitNames {
				hitUnions[i] = "select candidate_id as id from " + h
			}
			matchedIDsSQL = "select search_record.id from (" + strings.Join(hitUnions, " union ") + ") search_record(id) where " + innerWhere
		}
		ctes = append(ctes, matchedName+" as materialized ("+matchedIDsSQL+")")
		rootProj, predicate := rootSetMembershipSQL(signal, scope, candName)
		ctes = append(ctes, candName+" as materialized (select distinct "+rootProj+" from search_owners o where o.signal='"+signal+"' and o.id in(select id from "+matchedName+"))")
		return predicate
	}

	activeSeq := 0
	var emitNode func(planNode) string
	emitNode = func(n planNode) string {
		switch {
		case n.kind == planConstFalse:
			return "false"
		case n.kind == planConstTrue:
			return "true"
		case !n.hasCand:
			return renderRootOnly(n)
		case !n.hasRoot:
			return emitPureCand(n)
		case n.kind == planOr:
			var pureCands []planNode
			var parts []string
			for _, c := range n.children {
				if !c.hasRoot && c.hasCand {
					pureCands = append(pureCands, c)
					continue
				}
				parts = append(parts, emitNode(c))
			}
			if len(pureCands) > 0 {
				parts = append(parts, emitPureCand(makePlanOr(pureCands)))
			}
			return "(" + strings.Join(parts, " or ") + ")"
		case n.kind == planAnd:
			var roots, cands, mixed []planNode
			for _, c := range n.children {
				switch {
				case !c.hasCand:
					roots = append(roots, c)
				case !c.hasRoot:
					cands = append(cands, c)
				default:
					mixed = append(mixed, c)
				}
			}
			var parts []string
			for _, r := range roots {
				parts = append(parts, emitNode(r))
			}
			if len(mixed) == 0 {
				if len(cands) > 0 {
					parts = append(parts, emitPureCand(makePlanAnd(cands)))
				}
				return "(" + strings.Join(parts, " and ") + ")"
			}
			rest := makePlanAnd(append(cands, mixed...))
			var hitNames []string
			collectPlanHitNames(rest, &hitNames, map[string]bool{})
			hitUnions := make([]string, len(hitNames))
			for i, h := range hitNames {
				hitUnions[i] = "select candidate_id from " + h
			}
			activeName := fmt.Sprintf("search_active_cands_%d", activeSeq)
			activeSeq++
			extraCols := candidateExtraCols(signal, scope)
			ctes = append(ctes, activeName+" as materialized (select id, root_key"+extraCols+" from search_owners where signal='"+signal+"' and id in("+strings.Join(hitUnions, " union ")+"))")
			mixedExpr := candExprSQL(rest)
			activePred := "exists(select 1 from " + activeName + " search_record where (" + fastScope + ") and (" + mixedExpr + "))"
			zeroRoot := evalPlanWithCandsFalse(rest)
			if zeroRoot.kind != planConstFalse {
				activePred = "(" + renderRootOnly(zeroRoot) + " or " + activePred + ")"
			}
			parts = append(parts, activePred)
			return "(" + strings.Join(parts, " and ") + ")"
		default:
			return "false"
		}
	}

	predicate := emitNode(plan)
	return strings.Join(ctes, ", "), predicate
}

func renderRootOnly(n planNode) string {
	switch n.kind {
	case planConstFalse:
		return "false"
	case planConstTrue:
		return "true"
	case planRoot:
		return n.sql
	case planAnd, planOr:
		joiner := " and "
		if n.kind == planOr {
			joiner = " or "
		}
		parts := make([]string, len(n.children))
		for i, c := range n.children {
			parts[i] = renderRootOnly(c)
		}
		return "(" + strings.Join(parts, joiner) + ")"
	default:
		return "false"
	}
}

func buildExperimentCTEs(hits []rawHit) []string {
	var ctes []string
	appendAttributeCTEs(&ctes, hits)

	rawUnions := make([]string, len(hits))
	for i, h := range hits {
		rawUnions[i] = "select id from " + h.rawName
	}

	ctes = append(ctes,
		`search_active_owners as materialized (
		 select o.id, o.ref, o.owner, o.parent_ref, o.root_key
		 from search_owners o
		 where o.signal='experiment' and o.id in (`+strings.Join(rawUnions, " union ")+`)
		)`,
		`search_scope_chains as materialized (
		 select c.id as candidate_id, c.owner, c.ref, c.parent_ref, p.parent_ref as grandparent_ref, g.parent_ref as great_grandparent_ref
		 from search_active_owners c
		 left join search_owners p on p.signal='experiment' and p.ref=c.parent_ref
		 left join search_owners g on g.signal='experiment' and g.ref=p.parent_ref
		)`,
		`search_scope_refs as materialized (
		 select candidate_id, unnest([ref, parent_ref, grandparent_ref, great_grandparent_ref]) as ref
		 from search_scope_chains
		 union all
		 select sc.candidate_id, rg.ref
		 from search_scope_chains sc
		 join search_active_owners rg on rg.owner='grade' and sc.owner <> 'grade' and rg.parent_ref in (sc.ref, sc.parent_ref, sc.grandparent_ref, sc.great_grandparent_ref)
		)`,
		`search_scope as materialized (
		 select distinct r.candidate_id, o.id as owner_id
		 from search_scope_refs r
		 join search_active_owners o on o.ref=r.ref
		)`,
	)
	for _, h := range hits {
		ctes = append(ctes, h.hitName+" as (select distinct s.candidate_id from search_scope s join "+h.rawName+" m on m.id=s.owner_id)")
	}
	return ctes
}

func buildLogCTEs(hits []rawHit) []string {
	var ctes []string
	appendAttributeCTEs(&ctes, hits)
	for _, h := range hits {
		ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
	}
	return ctes
}

func buildSpanCTEs(hits []rawHit, needChildScoping bool) []string {
	var ctes, childUnions []string
	appendAttributeCTEs(&ctes, hits)
	if needChildScoping {
		for _, h := range hits {
			switch h.owner {
			case "span_any":
				childUnions = append(childUnions, fmt.Sprintf("select id from %s where kind=%d", h.rawName, ownerKindSpanChild))
			case "event", "link":
				childUnions = append(childUnions, "select id from "+h.rawName)
			}
		}
	}
	needChildren := needChildScoping && len(childUnions) > 0
	if needChildren {
		ctes = append(ctes,
			"search_active_children as materialized (select c.id, c.root_key, c.parent_ref from search_owners c where c.signal='span' and c.parent_ref is not null and c.id in("+strings.Join(childUnions, " union ")+"))",
			"search_child_chains as materialized (select ac.id, ac.root_key, p.id as span_owner_id from search_active_children ac join search_owners p on p.signal='span' and p.parent_ref is null and p.ref=ac.parent_ref)",
		)
	}
	for i, h := range hits {
		if h.owner == "span_any" {
			if !needChildScoping {
				ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
				continue
			}
			if !needChildren {
				ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+fmt.Sprintf(" where kind=%d", ownerKindSpan)+")")
				continue
			}
			rootName := fmt.Sprintf("search_roots_%d", i)
			ctes = append(ctes, rootName+" as materialized ("+fmt.Sprintf("select id from %s where kind=%d", h.rawName, ownerKindSpan)+")")
			ctes = append(ctes,
				h.hitName+" as ("+
					"select id as candidate_id from "+rootName+
					" union all select candidate_id from ("+
					fmt.Sprintf("select cc.id as candidate_id from search_child_chains cc where cc.id in(select id from %s where kind=%d)", h.rawName, ownerKindSpanChild)+
					" union select cc.id as candidate_id from search_child_chains cc where cc.span_owner_id in(select id from "+rootName+")))",
			)
			continue
		}
		if h.owner == "span" && needChildren {
			rootName := fmt.Sprintf("search_roots_%d", i)
			ctes = append(ctes, rootName+" as materialized (select id from "+h.rawName+")")
			ctes = append(ctes,
				h.hitName+" as ("+
					"select id as candidate_id from "+rootName+
					" union select cc.id as candidate_id from search_child_chains cc where cc.span_owner_id in(select id from "+rootName+"))",
			)
			continue
		}
		ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
	}
	return ctes
}

func buildMetricCTEs(hits []rawHit) []string {
	var ctes []string
	appendAttributeCTEs(&ctes, hits)

	dpSourceAt := make([]string, len(hits))
	var allExUnions []string
	for i, h := range hits {
		switch h.owner {
		case "metric_any":
			dpSourceAt[i] = fmt.Sprintf("select id from %s where kind=%d", h.rawName, ownerKindDatapoint)
			allExUnions = append(allExUnions, fmt.Sprintf("select id from %s where kind=%d", h.rawName, ownerKindExemplar))
		case "datapoint":
			dpSourceAt[i] = "select id from " + h.rawName
		case "exemplar":
			allExUnions = append(allExUnions, "select id from "+h.rawName)
		}
	}
	needDatapoints := false
	for _, src := range dpSourceAt {
		if src != "" {
			needDatapoints = true
			break
		}
	}
	needExemplars := len(allExUnions) > 0
	if needExemplars {
		ctes = append(ctes,
			"search_active_exemplars as materialized (select e.id, e.root_key, e.parent_ref from search_owners e where e.signal='metric' and e.owner='exemplar' and e.id in("+strings.Join(allExUnions, " union ")+"))",
			"search_exemplar_chains as materialized (select ae.id, ae.root_key, d.id as dp_id, d.parent_ref as rec_ref from search_active_exemplars ae join search_owners d on d.signal='metric' and d.owner='datapoint' and d.ref=ae.parent_ref)",
		)
	}

	otherDPUnion := func(excludeIdx int) string {
		var parts []string
		for j, src := range dpSourceAt {
			if j != excludeIdx && src != "" {
				parts = append(parts, src)
			}
		}
		return strings.Join(parts, " union ")
	}

	for i, h := range hits {
		switch h.owner {
		case "exemplar":
			ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
		case "metric_any":
			if !needExemplars {
				ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
			} else {
				ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+" union all select ec.id as candidate_id from search_exemplar_chains ec where ec.dp_id in("+dpSourceAt[i]+"))")
			}
		case "datapoint":
			if !needExemplars {
				ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
			} else {
				ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+" union all select ec.id as candidate_id from search_exemplar_chains ec where ec.dp_id in(select id from "+h.rawName+"))")
			}
		case "metric":
			if !needDatapoints && !needExemplars {
				ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
				continue
			}
			rootName := fmt.Sprintf("search_roots_%d", i)
			ctes = append(ctes, rootName+" as materialized (select o.id, o.ref from search_owners o where o.signal='metric' and o.owner='metric' and o.parent_ref is null and o.id in(select id from "+h.rawName+"))")
			parts := []string{"select id as candidate_id from " + rootName}
			if otherDPs := otherDPUnion(i); otherDPs != "" {
				parts = append(parts, "select d.id as candidate_id from search_owners d where d.signal='metric' and d.owner='datapoint' and d.id in("+otherDPs+") and d.parent_ref in(select ref from "+rootName+")")
			}
			if needExemplars {
				parts = append(parts, "select ec.id as candidate_id from search_exemplar_chains ec where ec.rec_ref in(select ref from "+rootName+")")
			}
			ctes = append(ctes, h.hitName+" as ("+strings.Join(parts, " union all ")+")")
		default:
			ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
		}
	}
	return ctes
}

func isPureGradeNode(signal string, node *search.QueryNode) bool {
	if signal != "experiment" || node == nil {
		return false
	}
	switch node.Type {
	case "condition":
		if node.Query == nil || node.Query.Field == nil || len(node.Query.Field.UnscopedPath()) > 0 {
			return false
		}
		if f := node.Query.Field; f.Owner == "" && f.SearchScope == "global" {
			return false
		}
		ref, err := node.Query.Field.Reference(signal)
		return err == nil && ref.Owner == "grade"
	case "group":
		if node.Group == nil || len(node.Group.Children) == 0 {
			return false
		}
		op := strings.ToUpper(node.Group.LogicalOperator)
		if op != "AND" && op != "OR" {
			return false
		}
		for i := range node.Group.Children {
			if !isPureGradeNode(signal, &node.Group.Children[i]) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func hasGradeCondition(signal string, node *search.QueryNode) bool {
	if signal != "experiment" || node == nil {
		return false
	}
	if node.Type == "condition" {
		return isPureGradeNode(signal, node)
	}
	if node.Type == "group" && node.Group != nil {
		for i := range node.Group.Children {
			if hasGradeCondition(signal, &node.Group.Children[i]) {
				return true
			}
		}
	}
	return false
}

func flattenGroupChildren(children []search.QueryNode, op string) []search.QueryNode {
	var flat []search.QueryNode
	for i := range children {
		ch := children[i]
		if ch.Type == "group" && ch.Group != nil && strings.EqualFold(ch.Group.LogicalOperator, op) {
			flat = append(flat, flattenGroupChildren(ch.Group.Children, op)...)
			continue
		}
		if ch.Type == "group" && ch.Group != nil && (strings.EqualFold(ch.Group.LogicalOperator, "AND") || strings.EqualFold(ch.Group.LogicalOperator, "OR")) {
			chOp := strings.ToUpper(ch.Group.LogicalOperator)
			ch = search.QueryNode{
				ID:   ch.ID,
				Type: ch.Type,
				Group: &search.QueryGroup{
					LogicalOperator: ch.Group.LogicalOperator,
					Children:        flattenGroupChildren(ch.Group.Children, chOp),
				},
			}
		}
		flat = append(flat, ch)
	}
	return flat
}

func flattenSameOpGroup(node *search.QueryNode) *search.QueryNode {
	if node == nil || node.Type != "group" || node.Group == nil {
		return node
	}
	op := strings.ToUpper(node.Group.LogicalOperator)
	if op != "AND" && op != "OR" {
		return node
	}
	return &search.QueryNode{
		ID:   node.ID,
		Type: node.Type,
		Group: &search.QueryGroup{
			LogicalOperator: node.Group.LogicalOperator,
			Children:        flattenGroupChildren(node.Group.Children, op),
		},
	}
}

// distributeExperimentGradeAND expands small mixed OR children carrying grade predicates
// inside an experiment AND group so sibling grade predicates correlate on one eval_grades row.
func distributeExperimentGradeAND(node *search.QueryNode) *search.QueryNode {
	if node == nil || node.Type != "group" || node.Group == nil || !strings.EqualFold(node.Group.LogicalOperator, "AND") {
		return node
	}
	var fixed []search.QueryNode
	var mixedORs [][]search.QueryNode
	hasOtherGrade := false
	combos := 1
	for i := range node.Group.Children {
		ch := &node.Group.Children[i]
		if ch.Type == "group" && ch.Group != nil && strings.EqualFold(ch.Group.LogicalOperator, "OR") &&
			len(ch.Group.Children) > 0 && hasGradeCondition("experiment", ch) && !isPureGradeNode("experiment", ch) {
			if combos*len(ch.Group.Children) > 8 {
				return node
			}
			combos *= len(ch.Group.Children)
			mixedORs = append(mixedORs, ch.Group.Children)
			continue
		}
		if hasGradeCondition("experiment", ch) {
			hasOtherGrade = true
		}
		fixed = append(fixed, *ch)
	}
	if len(mixedORs) == 0 || (!hasOtherGrade && len(mixedORs) < 2) {
		return node
	}
	branches := [][]search.QueryNode{fixed}
	for _, opts := range mixedORs {
		next := make([][]search.QueryNode, 0, len(branches)*len(opts))
		for _, br := range branches {
			for _, opt := range opts {
				dup := make([]search.QueryNode, 0, len(br)+1)
				dup = append(dup, br...)
				dup = append(dup, opt)
				next = append(next, dup)
			}
		}
		branches = next
	}
	orChildren := make([]search.QueryNode, len(branches))
	for i, br := range branches {
		orChildren[i] = search.QueryNode{
			Type:  "group",
			Group: &search.QueryGroup{LogicalOperator: "AND", Children: br},
		}
	}
	return &search.QueryNode{
		Type:  "group",
		Group: &search.QueryGroup{LogicalOperator: "OR", Children: orChildren},
	}
}

func compilePureGradeNodeSQL(node *search.QueryNode, mapper search.FieldMapper, params *[]search.NamedParam) (string, error) {
	switch node.Type {
	case "condition":
		expressions, err := mapper(node.Query.Field, node.Query, params)
		if err != nil {
			return "", fmt.Errorf("resolve search value: %w", err)
		}
		parts := make([]string, 0, len(expressions))
		for _, e := range expressions {
			e.Correlation = ""
			cond, err := search.BuildOperatorCondition(e, node.Query, params)
			if err != nil {
				return "", fmt.Errorf("build operator condition: %w", err)
			}
			parts = append(parts, cond)
		}
		if len(parts) == 0 {
			return "false", nil
		}
		if len(parts) == 1 {
			return parts[0], nil
		}
		return "(" + strings.Join(parts, " and ") + ")", nil
	case "group":
		op := strings.ToUpper(node.Group.LogicalOperator)
		joiner := " and "
		if op == "OR" {
			joiner = " or "
		}
		parts := make([]string, len(node.Group.Children))
		for i := range node.Group.Children {
			p, err := compilePureGradeNodeSQL(&node.Group.Children[i], mapper, params)
			if err != nil {
				return "", err
			}
			parts[i] = p
		}
		if len(parts) == 1 {
			return parts[0], nil
		}
		return "(" + strings.Join(parts, joiner) + ")", nil
	default:
		return "false", nil
	}
}

func compilePureGradeGroupHit(nodes []*search.QueryNode, mapper search.FieldMapper, params *[]search.NamedParam, hits *[]rawHit) (planNode, error) {
	parts := make([]string, len(nodes))
	for i, n := range nodes {
		p, err := compilePureGradeNodeSQL(n, mapper, params)
		if err != nil {
			return planNode{}, err
		}
		parts[i] = p
	}
	predicate := parts[0]
	if len(parts) > 1 {
		predicate = "(" + strings.Join(parts, " and ") + ")"
	}
	idx := len(*hits)
	rawName := fmt.Sprintf("search_raw_%d", idx)
	hitName := fmt.Sprintf("search_native_hits_%d", idx)
	*hits = append(*hits, rawHit{
		rawName: rawName,
		hitName: hitName,
		owner:   "grade",
		sql: `select matched.id from search_owners matched join eval_grades g on matched.ref='experiment:grade:'||g.id::varchar` +
			` where matched.signal='experiment' and matched.owner='grade' and (` + predicate + `)`,
	})
	return makePlanCand(hitName), nil
}
