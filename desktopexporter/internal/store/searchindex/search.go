package searchindex

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
)

// splitText preserves the token boundary contract used across token ingestion
// and free-text search parsing.
var splitText = regexp.MustCompile(`[^\p{L}\p{N}_.:/?=&%#@+~-]+`)

const (
	ownerKindResource   = 0
	ownerKindScope      = 1
	ownerKindSpan       = 2
	ownerKindSpanChild  = 3
	ownerKindLog        = 4
	ownerKindMetric     = 5
	ownerKindDatapoint  = 6
	ownerKindExemplar   = 7
	ownerKindExperiment = 8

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

// SharedScope holds pre-hoisted token lookup CTEs shared across multiple
// signals in one outer WITH statement.
type SharedScope struct {
	ctes      []string
	args      []any
	wordIdx   map[string]int
	phraseIdx map[string]int
}

// NewSharedScope builds hoisted search_tokens, search_token_postings,
// and context-owner CTEs when at least two signals evaluate untargeted text.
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
	needCtx := signalNeedsContext(activeSignals)
	ctes := make([]string, 0, len(words)+len(singleWords)*2+len(phrases)*2)
	args := make([]any, len(words))
	for i, word := range words {
		args[i] = word
		param := fmt.Sprintf("$%d", i+1)
		toksName := fmt.Sprintf("search_shared_toks_%d", i)
		ctes = append(ctes, toksName+` as materialized (select id from search_tokens where `+TokenPredicateSQL(word, param)+`)`)
	}
	for _, word := range singleWords {
		i := wordIdx[word]
		toksName := fmt.Sprintf("search_shared_toks_%d", tokIdx[word])
		rawName := fmt.Sprintf("search_shared_raw_%d", i)
		ctes = append(ctes, rawName+` as materialized (`+intersectedTokenPostingsSQL([]string{toksName}, sigFilter)+`)`)
		if needCtx {
			ctxName := fmt.Sprintf("search_shared_ctx_%d", i)
			ctes = append(ctes, ctxName+` as materialized (select o.owner, o.ref from search_owners o where o.signal='' and o.id in(select id from `+rawName+` where kind in(0,1)))`)
		}
	}
	for i, phrase := range phrases {
		tokNames := make([]string, len(phrase))
		for j, w := range phrase {
			tokNames[j] = fmt.Sprintf("search_shared_toks_%d", tokIdx[w])
		}
		rawName := fmt.Sprintf("search_shared_praw_%d", i)
		ctes = append(ctes, rawName+` as materialized (`+intersectedTokenPostingsSQL(tokNames, sigFilter)+`)`)
		if needCtx {
			ctxName := fmt.Sprintf("search_shared_pctx_%d", i)
			ctes = append(ctes, ctxName+` as materialized (select o.owner, o.ref from search_owners o where o.signal='' and o.id in(select id from `+rawName+` where kind in(0,1)))`)
		}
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

func signalNeedsContext(signals []string) bool {
	for _, sig := range signals {
		if sig == "span" || sig == "log" || sig == "metric" {
			return true
		}
	}
	return false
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
	if !search.HasUntargetedText(node) && (canUseNativeSearch(signal, node) ||
		(signal != "metric" && !search.HasUnscopedField(node) && !search.HasChildField(node))) {
		return search.BuildSearchSQL(node, mapper, timeCondition, timeParams)
	}
	switch signal {
	case "span", "log", "metric", "experiment":
	default:
		return "", "", nil, fmt.Errorf("invalid search signal: %w", search.ErrInvalidQuery)
	}
	if cte, where, args, ok := singleTextSearchSQL(node, timeCondition, timeParams, signal, scope, shared); ok {
		return cte, where, args, nil
	}

	fastScope := rewriteCandidateScope(signal, scope)
	var hits []rawHit
	allLeavesIndexed := true
	hasNegatedText := false

	textMapper := func(q *search.Query, params *[]search.NamedParam) (string, error) {
		if q.FieldOperator != "CONTAINS" && q.FieldOperator != "NOT CONTAINS" {
			return "", fmt.Errorf("untargeted text supports CONTAINS and NOT CONTAINS: %w", search.ErrInvalidQuery)
		}
		words := splitWords(q.Value)
		var conditions []string
		addHit := func(hitWords []string) {
			idx := len(hits)
			hitName := fmt.Sprintf("search_hits_%d", idx)
			if shared != nil {
				if len(hitWords) == 1 {
					if sharedIdx, ok := shared.wordIdx[hitWords[0]]; ok {
						hits = append(hits, rawHit{
							rawName: fmt.Sprintf("search_shared_raw_%d", sharedIdx),
							ctxName: fmt.Sprintf("search_shared_ctx_%d", sharedIdx),
							hitName: hitName,
							words:   hitWords,
							shared:  true,
						})
						conditions = append(conditions, "search_record.id in(select candidate_id from "+hitName+")")
						return
					}
				} else if sharedIdx, ok := shared.phraseIdx[strings.Join(hitWords, "\x00")]; ok {
					hits = append(hits, rawHit{
						rawName: fmt.Sprintf("search_shared_praw_%d", sharedIdx),
						ctxName: fmt.Sprintf("search_shared_pctx_%d", sharedIdx),
						hitName: hitName,
						words:   hitWords,
						shared:  true,
					})
					conditions = append(conditions, "search_record.id in(select candidate_id from "+hitName+")")
					return
				}
			}
			wordParams := make([]string, len(hitWords))
			for i, w := range hitWords {
				*params = append(*params, search.NamedParam{Name: fmt.Sprintf("text_%d", len(*params)), Value: w})
				wordParams[i] = fmt.Sprintf("$%d", len(*params))
			}
			hits = append(hits, rawHit{
				rawName:    fmt.Sprintf("search_raw_%d", idx),
				ctxName:    fmt.Sprintf("search_ctx_%d", idx),
				hitName:    hitName,
				words:      hitWords,
				parameters: wordParams,
			})
			conditions = append(conditions, "search_record.id in(select candidate_id from "+hitName+")")
		}
		if len(words) > 1 && IsQuotedTextQuery(q.Value) {
			addHit(words)
		} else {
			for _, word := range words {
				addHit([]string{word})
			}
		}
		positivePredicate := "false"
		if len(conditions) > 0 {
			positivePredicate = "(" + strings.Join(conditions, " and ") + ")"
		}
		if q.FieldOperator == "NOT CONTAINS" {
			allLeavesIndexed = false
			hasNegatedText = true
			negScope := strings.ReplaceAll(fastScope, "search_record.", "search_neg.")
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
	cteBody, candidateWhere := buildCandidatePlan(signal, scope, fastScope, hits, allLeavesIndexed, hasNegatedText, innerWhere)
	cte := "with " + cteBody
	if timeCondition != "" {
		return cte, "(" + candidateWhere + ") and " + timeCondition, args, nil
	}
	return cte, candidateWhere, args, nil
}

// canUseNativeSearch reports whether signal can evaluate a query directly
// against flat native tables without sibling pooling or nested view expansion.
// Logs have no child owners. Metric identity fixes id, name, unit, metric_type,
// resource attributes, and scope across all received records of a logical
// metric, so any combination of identity fields with at most one per-record or
// child condition cannot pool hits across different sibling records,
// datapoints, or exemplars. Spans store span, resource, and scope on each row,
// so any combination with at most one event or link child condition cannot pool
// hits across different child rows.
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
	parts := splitText.Split(value, -1)
	words := parts[:0]
	for _, word := range parts {
		if word != "" {
			words = append(words, word)
		}
	}
	return words
}

func intersectedTokenPostingsSQL(tokNames []string, sigFilterSQL string) string {
	if len(tokNames) == 1 {
		return `select distinct tp.owner_id as id, tp.owner_kind as kind from search_token_postings tp` +
			` where tp.signal in (` + sigFilterSQL + `) and tp.token_id in (select id from ` + tokNames[0] + `)`
	}
	var b strings.Builder
	b.WriteString(`select distinct tp0.owner_id as id, tp0.owner_kind as kind from search_token_postings tp0`)
	b.WriteString(` where tp0.signal in (` + sigFilterSQL + `) and tp0.token_id in (select id from ` + tokNames[0] + `)`)
	for i := 1; i < len(tokNames); i++ {
		alias := fmt.Sprintf("tp%d", i)
		fmt.Fprintf(&b, ` and tp0.owner_id in (select %s.owner_id from search_token_postings %s where %s.signal in (%s) and %s.token_id in (select id from %s))`,
			alias, alias, alias, sigFilterSQL, alias, tokNames[i])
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

func rootSetMembershipSQL(signal, scope, cteName string, negated bool) (string, string) {
	switch {
	case signal == "span" && scope == stdSpanScope:
		proj := "try_cast(split_part(root_key,':',1) as uuid) as root_trace_id, try_cast('0x'||split_part(root_key,':',2) as ubigint) as root_span_id"
		if negated {
			return proj, "exists(select 1 from search_owners search_record where search_record.signal='span' and search_record.parent_ref is null and (" + scope + ")) and not exists(select 1 from " + cteName + " search_neg where search_neg.root_trace_id=s.trace_id and search_neg.root_span_id=s.span_id)"
		}
		return proj, "(s.trace_id, s.span_id) in(select root_trace_id, root_span_id from " + cteName + ")"
	case signal == "log" && scope == stdLogScope:
		proj := "try_cast(root_key as uuid) as root_uuid"
		if negated {
			return proj, "exists(select 1 from search_owners search_record where search_record.signal='log' and search_record.parent_ref is null and (" + scope + ")) and not exists(select 1 from " + cteName + " search_neg where search_neg.root_uuid=l.id)"
		}
		return proj, "l.id in(select root_uuid from " + cteName + ")"
	case signal == "metric" && scope == stdMetricScope:
		proj := "try_cast(root_key as uuid) as root_uuid"
		if negated {
			return proj, "exists(select 1 from search_owners search_record where search_record.signal='metric' and search_record.parent_ref is null and (" + scope + ")) and not exists(select 1 from " + cteName + " search_neg where search_neg.root_uuid=s.id)"
		}
		return proj, "s.id in(select root_uuid from " + cteName + ")"
	default:
		if negated {
			negScope := strings.ReplaceAll(scope, "search_record.", "search_neg.")
			return "root_key", "exists(select 1 from search_owners search_record where search_record.signal='" + signal + "' and search_record.parent_ref is null and (" + scope + ")) and not exists(select 1 from " + cteName + " search_neg where " + negScope + ")"
		}
		return "root_key", "exists(select 1 from " + cteName + " search_record where " + scope + ")"
	}
}

func signalDirectKindFilter(signal string) string {
	switch signal {
	case "span":
		return "kind in(2,3)"
	case "log":
		return "kind=4"
	case "metric":
		return "kind in(5,6,7)"
	default:
		return "kind=8"
	}
}

func signalRootOwnerFilter(signal string) string {
	switch signal {
	case "log":
		return "o.signal='log'"
	case "span":
		return "o.signal='span' and o.parent_ref is null"
	case "metric":
		return "o.signal='metric' and o.owner='metric' and o.parent_ref is null"
	default:
		return "o.signal='" + signal + "' and o.parent_ref is null"
	}
}

// singleTextSearchSQL resolves a single untargeted text word or quoted
// same-owner phrase directly to distinct matching root keys without
// materializing per-child candidate IDs.
func singleTextSearchSQL(node *search.QueryNode, timeCondition string, timeParams []search.NamedParam, signal, scope string, shared *SharedScope) (string, string, []any, bool) {
	q := singleTextQuery(node)
	if q == nil || (q.FieldOperator != "CONTAINS" && q.FieldOperator != "NOT CONTAINS") {
		return "", "", nil, false
	}
	words := splitWords(q.Value)
	isQuoted := IsQuotedTextQuery(q.Value)
	if len(words) == 0 || (len(words) > 1 && !isQuoted) {
		return "", "", nil, false
	}
	params := append([]search.NamedParam(nil), timeParams...)

	rawName := "search_postings_hits"
	ctxName := "search_matched_ctx"
	var prefixCTEs []string

	if shared != nil {
		if len(words) == 1 {
			if sharedIdx, ok := shared.wordIdx[words[0]]; ok {
				rawName = fmt.Sprintf("search_shared_raw_%d", sharedIdx)
				ctxName = fmt.Sprintf("search_shared_ctx_%d", sharedIdx)
			} else {
				shared = nil
			}
		} else if sharedIdx, ok := shared.phraseIdx[strings.Join(words, "\x00")]; ok {
			rawName = fmt.Sprintf("search_shared_praw_%d", sharedIdx)
			ctxName = fmt.Sprintf("search_shared_pctx_%d", sharedIdx)
		} else {
			shared = nil
		}
	}
	if shared == nil {
		sigFilter := SignalFilterSQL([]string{signal})
		needCtx := signalNeedsContext([]string{signal})
		tokNames := make([]string, len(words))
		for i, w := range words {
			params = append(params, search.NamedParam{Name: fmt.Sprintf("text_%d", len(params)), Value: w})
			param := fmt.Sprintf("$%d", len(params))
			tokName := fmt.Sprintf("search_matched_toks_%d", i)
			tokNames[i] = tokName
			prefixCTEs = append(prefixCTEs, tokName+` as materialized (select id from search_tokens where `+TokenPredicateSQL(w, param)+`)`)
		}
		prefixCTEs = append(prefixCTEs, `search_postings_hits as materialized (`+intersectedTokenPostingsSQL(tokNames, sigFilter)+`)`)
		if needCtx {
			prefixCTEs = append(prefixCTEs,
				`search_matched_ctx as materialized (select o.owner, o.ref from search_owners o where o.signal='' and o.id in(select id from search_postings_hits where kind in(0,1)))`,
			)
		}
	}

	rootProj, predicate := rootSetMembershipSQL(signal, scope, "search_matched_roots", q.FieldOperator == "NOT CONTAINS")
	directFilter := signalDirectKindFilter(signal)
	var rootsUnion string
	if signal == "experiment" {
		rootsUnion = `select distinct o.root_key from search_owners o where o.signal='experiment' and o.id in(select id from ` + rawName + ` where ` + directFilter + `)`
	} else {
		rootFilter := signalRootOwnerFilter(signal)
		rootsUnion = `select o.root_key from search_owners o where o.signal='` + signal + `' and o.id in(select id from ` + rawName + ` where ` + directFilter + `)` +
			` union select o.root_key from search_owners o where ` + rootFilter + ` and o.resource_ref in(select ref from ` + ctxName + ` where owner='resource')` +
			` union select o.root_key from search_owners o where ` + rootFilter + ` and o.scope_ref in(select ref from ` + ctxName + ` where owner='scope')`
	}
	prefixCTEs = append(prefixCTEs, `search_matched_roots as materialized (select `+rootProj+` from (`+rootsUnion+`) search_root_keys(root_key))`)

	cte := "with " + strings.Join(prefixCTEs, ", ")
	if timeCondition != "" {
		predicate = "(" + predicate + ") and " + timeCondition
	}
	return cte, predicate, search.Arguments(params), true
}

func appendLocalTokenCTEs(ctes *[]string, signal string, hits []rawHit) {
	sigFilter := SignalFilterSQL([]string{signal})
	needCtx := signalNeedsContext([]string{signal})
	for i, h := range hits {
		if h.owner != "" {
			*ctes = append(*ctes, h.rawName+" as materialized ("+h.sql+")")
			continue
		}
		if h.shared {
			continue
		}
		tokNames := make([]string, len(h.words))
		for j, w := range h.words {
			tokName := fmt.Sprintf("search_toks_%d_%d", i, j)
			tokNames[j] = tokName
			*ctes = append(*ctes, tokName+` as materialized (select id from search_tokens where `+TokenPredicateSQL(w, h.parameters[j])+`)`)
		}
		*ctes = append(*ctes,
			h.rawName+` as materialized (`+intersectedTokenPostingsSQL(tokNames, sigFilter)+`)`,
		)
		if needCtx {
			*ctes = append(*ctes,
				h.ctxName+` as materialized (select o.owner, o.ref from search_owners o where o.signal='' and o.id in(select id from `+h.rawName+` where kind in(0,1)))`,
			)
		}
	}
}

func buildCandidatePlan(signal, scope, fastScope string, hits []rawHit, allLeavesIndexed, hasNegatedText bool, innerWhere string) (string, string) {
	extraCols := candidateExtraCols(signal, scope)
	if len(hits) == 0 {
		cte := "search_candidates as (select id, root_key" + extraCols + " from search_owners where signal='" + signal + "' and parent_ref is null)"
		return cte, "exists(select 1 from search_candidates search_record where (" + fastScope + ") and (" + innerWhere + "))"
	}

	var ctes []string
	var fallbackCandidates string
	switch signal {
	case "experiment":
		ctes, fallbackCandidates = buildExperimentCTEs(hits, extraCols)
	case "log":
		ctes, fallbackCandidates = buildLogCTEs(hits, extraCols)
	case "span":
		ctes, fallbackCandidates = buildSpanCTEs(hits, extraCols)
	default:
		ctes, fallbackCandidates = buildMetricCTEs(hits, extraCols)
	}

	if allLeavesIndexed {
		var matchedIDsSQL string
		switch {
		case innerWhere == "false":
			matchedIDsSQL = "select 0::bigint as id where false"
		case !strings.Contains(innerWhere, " or ") && !strings.Contains(innerWhere, "false"):
			matchedIDsSQL = "select candidate_id as id from " + hits[0].hitName
			if len(hits) > 1 {
				filters := make([]string, 0, len(hits)-1)
				for _, h := range hits[1:] {
					filters = append(filters, "candidate_id in(select candidate_id from "+h.hitName+")")
				}
				matchedIDsSQL += " where " + strings.Join(filters, " and ")
			}
		default:
			hitUnions := make([]string, len(hits))
			for i, h := range hits {
				hitUnions[i] = "select candidate_id as id from " + h.hitName
			}
			matchedIDsSQL = "select search_record.id from (" + strings.Join(hitUnions, " union ") + ") search_record(id) where " + innerWhere
		}
		ctes = append(ctes, "search_matched_ids as materialized ("+matchedIDsSQL+")")
		rootProj, predicate := rootSetMembershipSQL(signal, scope, "search_candidates", false)
		ctes = append(ctes, "search_candidates as materialized (select distinct "+rootProj+" from search_owners o where o.signal='"+signal+"' and o.id in(select id from search_matched_ids))")
		return strings.Join(ctes, ", "), predicate
	}

	_ = hasNegatedText
	ctes = append(ctes, "search_candidates as ("+fallbackCandidates+")")
	return strings.Join(ctes, ", "), "exists(select 1 from search_candidates search_record where (" + fastScope + ") and (" + innerWhere + "))"
}

func buildExperimentCTEs(hits []rawHit, extraCols string) ([]string, string) {
	var ctes []string
	appendLocalTokenCTEs(&ctes, "experiment", hits)

	rawUnions := make([]string, len(hits))
	for i, h := range hits {
		if h.owner == "" {
			rawUnions[i] = fmt.Sprintf("select id from %s where kind=%d", h.rawName, ownerKindExperiment)
		} else {
			rawUnions[i] = "select id from " + h.rawName
		}
	}

	ctes = append(ctes,
		`search_active_owners as materialized (
		 select o.id, o.ref, o.owner, o.parent_ref, o.root_key
		 from search_owners o
		 where o.signal='experiment' and o.id in (`+strings.Join(rawUnions, " union ")+`)
		)`,
		`search_scope_chains as materialized (
		 select c.id as candidate_id, c.ref, c.parent_ref, p.parent_ref as grandparent_ref, g.parent_ref as great_grandparent_ref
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
		 join search_active_owners rg on rg.owner='grade' and rg.parent_ref in (sc.ref, sc.parent_ref, sc.grandparent_ref, sc.great_grandparent_ref)
		)`,
		`search_scope as materialized (
		 select distinct r.candidate_id, o.id as owner_id
		 from search_scope_refs r
		 join search_active_owners o on o.ref=r.ref
		)`,
	)
	for _, h := range hits {
		rawSelect := h.rawName
		if h.owner == "" {
			rawSelect = fmt.Sprintf("(select id from %s where kind=%d)", h.rawName, ownerKindExperiment)
		}
		ctes = append(ctes, h.hitName+" as (select distinct s.candidate_id from search_scope s join "+rawSelect+" m on m.id=s.owner_id)")
	}
	fallback := "select id, root_key" + extraCols + " from search_active_owners" +
		" union select id, root_key" + extraCols + " from search_owners where signal='experiment' and parent_ref is null"
	return ctes, fallback
}

func buildLogCTEs(hits []rawHit, extraCols string) ([]string, string) {
	var ctes []string
	appendLocalTokenCTEs(&ctes, "log", hits)
	for _, h := range hits {
		if h.owner == "" {
			ctes = append(ctes,
				h.hitName+" as ("+
					"select id as candidate_id from "+h.rawName+" where kind=4"+
					" union select o.id as candidate_id from search_owners o where o.signal='log' and o.resource_ref in(select ref from "+h.ctxName+" where owner='resource')"+
					" union select o.id as candidate_id from search_owners o where o.signal='log' and o.scope_ref in(select ref from "+h.ctxName+" where owner='scope'))",
			)
		} else {
			ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
		}
	}
	return ctes, "select id, root_key" + extraCols + " from search_owners where signal='log'"
}

func buildSpanCTEs(hits []rawHit, extraCols string) ([]string, string) {
	var ctes, childUnions []string
	appendLocalTokenCTEs(&ctes, "span", hits)
	for _, h := range hits {
		switch h.owner {
		case "":
			childUnions = append(childUnions, fmt.Sprintf("select id from %s where kind=%d", h.rawName, ownerKindSpanChild))
		case "event", "link":
			childUnions = append(childUnions, "select id from "+h.rawName)
		}
	}
	needChildren := len(childUnions) > 0
	if needChildren {
		ctes = append(ctes,
			"search_active_children as materialized (select c.id, c.root_key, c.parent_ref from search_owners c where c.signal='span' and c.parent_ref is not null and c.id in("+strings.Join(childUnions, " union ")+"))",
			"search_child_chains as materialized (select ac.id, ac.root_key, p.id as span_owner_id from search_active_children ac join search_owners p on p.signal='span' and p.parent_ref is null and p.ref=ac.parent_ref)",
		)
	}
	for i, h := range hits {
		if h.owner != "" {
			ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+h.rawName+")")
			continue
		}
		rootName := fmt.Sprintf("search_roots_%d", i)
		ctes = append(ctes,
			rootName+" as materialized ("+
				fmt.Sprintf("select id from %s where kind=%d", h.rawName, ownerKindSpan)+
				" union select o.id from search_owners o where o.signal='span' and o.parent_ref is null and o.resource_ref in(select ref from "+h.ctxName+" where owner='resource')"+
				" union select o.id from search_owners o where o.signal='span' and o.parent_ref is null and o.scope_ref in(select ref from "+h.ctxName+" where owner='scope'))",
		)
		if !needChildren {
			ctes = append(ctes, h.hitName+" as (select id as candidate_id from "+rootName+")")
			continue
		}
		ctes = append(ctes,
			h.hitName+" as ("+
				"select id as candidate_id from "+rootName+
				" union all select candidate_id from ("+
				fmt.Sprintf("select cc.id as candidate_id from search_child_chains cc where cc.id in(select id from %s where kind=%d)", h.rawName, ownerKindSpanChild)+
				" union select cc.id as candidate_id from search_child_chains cc where cc.span_owner_id in(select id from "+rootName+")))",
		)
	}
	candidates := "select id, root_key" + extraCols + " from search_owners where signal='span' and parent_ref is null"
	if needChildren {
		candidates += " union all select id, root_key" + extraCols + " from search_active_children"
	}
	return ctes, candidates
}

func buildMetricCTEs(hits []rawHit, extraCols string) ([]string, string) {
	var ctes []string
	appendLocalTokenCTEs(&ctes, "metric", hits)

	dpSourceAt := make([]string, len(hits))
	exSourceAt := make([]string, len(hits))
	var allDPUnions, allExUnions []string
	for i, h := range hits {
		switch h.owner {
		case "":
			dpSourceAt[i] = fmt.Sprintf("select id from %s where kind=%d", h.rawName, ownerKindDatapoint)
			exSourceAt[i] = fmt.Sprintf("select id from %s where kind=%d", h.rawName, ownerKindExemplar)
			allDPUnions = append(allDPUnions, dpSourceAt[i])
			allExUnions = append(allExUnions, exSourceAt[i])
		case "datapoint":
			dpSourceAt[i] = "select id from " + h.rawName
			allDPUnions = append(allDPUnions, dpSourceAt[i])
		case "exemplar":
			exSourceAt[i] = "select id from " + h.rawName
			allExUnions = append(allExUnions, exSourceAt[i])
		}
	}
	needDatapoints := len(allDPUnions) > 0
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
			rootName := fmt.Sprintf("search_roots_%d", i)
			ctes = append(ctes,
				rootName+" as materialized ("+
					fmt.Sprintf("select o.id, o.ref from search_owners o where o.signal='metric' and o.owner='metric' and o.parent_ref is null and o.id in(select id from %s where kind=%d)", h.rawName, ownerKindMetric)+
					" union select o.id, o.ref from search_owners o where o.signal='metric' and o.owner='metric' and o.parent_ref is null and o.resource_ref in(select ref from "+h.ctxName+" where owner='resource')"+
					" union select o.id, o.ref from search_owners o where o.signal='metric' and o.owner='metric' and o.parent_ref is null and o.scope_ref in(select ref from "+h.ctxName+" where owner='scope'))",
			)
			parts := []string{"select id as candidate_id from " + rootName}
			otherDPs := otherDPUnion(i)
			if otherDPs == "" {
				parts = append(parts, "select id as candidate_id from ("+dpSourceAt[i]+")")
			} else {
				parts = append(parts, "select candidate_id from ("+dpSourceAt[i]+" union select d.id from search_owners d where d.signal='metric' and d.owner='datapoint' and d.id in("+otherDPs+") and d.parent_ref in(select ref from "+rootName+")) search_dp(candidate_id)")
			}
			if needExemplars {
				parts = append(parts, "select candidate_id from ("+
					"select ec.id as candidate_id from search_exemplar_chains ec where ec.id in("+exSourceAt[i]+")"+
					" union select ec.id as candidate_id from search_exemplar_chains ec where ec.dp_id in("+dpSourceAt[i]+")"+
					" union select ec.id as candidate_id from search_exemplar_chains ec where ec.rec_ref in(select ref from "+rootName+"))")
			}
			ctes = append(ctes, h.hitName+" as ("+strings.Join(parts, " union all ")+")")
		}
	}

	candidates := []string{"select id, root_key" + extraCols + " from search_owners where signal='metric' and owner='metric' and parent_ref is null"}
	if needDatapoints {
		candidates = append(candidates, "select id, root_key"+extraCols+" from search_owners where signal='metric' and owner='datapoint' and id in("+strings.Join(allDPUnions, " union ")+")")
	}
	if needExemplars {
		candidates = append(candidates, "select id, root_key"+extraCols+" from search_exemplar_chains")
	}
	return ctes, strings.Join(candidates, " union all ")
}
