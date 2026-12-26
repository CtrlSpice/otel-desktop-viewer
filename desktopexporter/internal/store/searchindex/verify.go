package searchindex

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
)

type tokenHitEntry struct {
	rawName    string
	words      []string
	parameters []string
	shared     bool
}

type termBitRef struct {
	chunk int
	bit   uint64
}

type textConditionKind uint8

const (
	condRootExact textConditionKind = iota
	condMetricRecord
	condMetricDatapoint
	condMetricDatapointValue
	condMetricExemplar
	condMetricUnscopedAttr
	condSpanEvent
	condSpanLink
	condSpanUnscopedAttr
	condEvalCase
	condEvalResult
	condEvalGrade
	condEvalStep
	condEvalUnscopedDoc
)

type compiledBranch struct {
	kind          textConditionKind
	node          *search.QueryNode
	query         *search.Query
	words         []string
	isPhrase      bool
	negated       bool
	rawName       string
	term          termBitRef
	prefilterSQL  string
	rootExactSQL  string
	children      []compiledBranch
	op            string // "AND" or "OR"
	hasText       bool
	hasPosText    bool
	hasVerify     bool
	hasChildAmbig bool
	isConstTrue   bool
	isConstFalse  bool
}

// EvalCaseMatchOptions configures single-run per-case match compilation for GetRunView.
type EvalCaseMatchOptions struct {
	RunIDParam     string
	Params         []search.NamedParam
	GradesTable    string
	CasesTable     string
	ResultsTable   string
	StepVerifyMode StepVerifyMode
}

type textPlanCompiler struct {
	signal              string
	mapper              search.FieldMapper
	params              *[]search.NamedParam
	shared              *SharedScope
	opts                SearchOptions
	caseScope           EvalCaseMatchOptions
	ctes                []string
	tokenHits           []tokenHitEntry
	tokenHitByKey       map[string]int
	attrHits            []rawHit
	terms               [][]string
	termByKey           map[string]termBitRef
	specParamIdxs       []int
	expMaskChunks       map[int]bool
	caseMaskChunks      map[int]bool
	resMaskChunks       map[int]bool
	expGradeMaskChunks  map[int]bool
	resGradeMaskChunks  map[int]bool
	spanCtxMaskCols     map[int]string
	spanBaseMaskCols    map[int]string
	prefilteredNegTerms map[termBitRef]bool
}

// BuildEvalCaseMatchSQL compiles node into CTE definitions (without leading
// "with ") and a boolean SQL predicate referencing outer aliases (e for experiment,
// c for case), plus combined bound arguments starting with opts.Params.
func BuildEvalCaseMatchSQL(node *search.QueryNode, mapper search.FieldMapper, opts EvalCaseMatchOptions) ([]string, string, []any, error) {
	if err := search.ValidateQueryTree(node); err != nil {
		return nil, "", nil, err
	}
	if opts.RunIDParam == "" {
		opts.RunIDParam = "$1::uuid"
	}
	if opts.GradesTable == "" {
		opts.GradesTable = "exp_all_grades"
	}
	if opts.CasesTable == "" {
		opts.CasesTable = "exp_cases"
	}
	if opts.ResultsTable == "" {
		opts.ResultsTable = "exp_match_results"
	}
	params := append([]search.NamedParam(nil), opts.Params...)
	if node == nil {
		return nil, "true", search.Arguments(params), nil
	}
	stepMode := opts.StepVerifyMode
	if stepMode == StepVerifyPayloadOnly && (queryHasNegation(node) || queryHasAND(node)) {
		stepMode = StepVerifyFull
	} else if stepMode == StepVerifyScalarOnly && queryHasNegation(node) {
		stepMode = StepVerifyFull
	}
	c := &textPlanCompiler{
		signal: "experiment",
		mapper: mapper,
		params: &params,
		opts: SearchOptions{
			SkipAttributeCatalogue: true,
			TargetExperimentExpr:   opts.RunIDParam,
			StepVerifyMode:         stepMode,
			EvalCaseScope:          true,
		},
		caseScope:          opts,
		tokenHitByKey:      map[string]int{},
		termByKey:          map[string]termBitRef{},
		expMaskChunks:      map[int]bool{},
		caseMaskChunks:     map[int]bool{},
		resMaskChunks:      map[int]bool{},
		expGradeMaskChunks: map[int]bool{},
		resGradeMaskChunks: map[int]bool{},
	}

	root, err := c.compileNode(node)
	if err != nil {
		return nil, "", nil, err
	}

	if root.isConstTrue || root.isConstFalse {
		params = append([]search.NamedParam(nil), opts.Params...)
		c.ctes = nil
		c.tokenHits = nil
		c.specParamIdxs = nil
		c.expMaskChunks = map[int]bool{}
		c.caseMaskChunks = map[int]bool{}
		c.resMaskChunks = map[int]bool{}
		c.expGradeMaskChunks = map[int]bool{}
		c.resGradeMaskChunks = map[int]bool{}
	}

	predicate := "true"
	if root.isConstTrue {
		predicate = "true"
	} else if root.isConstFalse {
		predicate = "false"
	} else {
		predicate, err = c.evalCaseCandidateExistsSQL(root)
		if err != nil {
			return nil, "", nil, err
		}
	}

	c.emitExperimentGradeCTEs()
	if err := c.finalizeSpecs(); err != nil {
		return nil, "", nil, err
	}
	parts := make([]string, len(c.ctes)+1)
	copy(parts, c.ctes)
	parts[len(c.ctes)] = predicate
	compactedParts, compactedArgs := compactSQLParams(parts, search.Arguments(params), len(opts.Params))
	var outCTEs []string
	if len(c.ctes) > 0 {
		outCTEs = compactedParts[:len(c.ctes)]
	}
	return outCTEs, compactedParts[len(c.ctes)], compactedArgs, nil
}

func compileTextAndVerifySearch(
	node *search.QueryNode,
	mapper search.FieldMapper,
	timeCondition string,
	timeParams []search.NamedParam,
	signal string,
	shared *SharedScope,
	opts SearchOptions,
) (string, string, []any, error) {
	if signal == "experiment" && !opts.EvalCaseScope {
		if opts.StepVerifyMode == StepVerifyPayloadOnly && (queryHasNegation(node) || queryHasAND(node)) {
			opts.StepVerifyMode = StepVerifyFull
		} else if opts.StepVerifyMode == StepVerifyScalarOnly && queryHasNegation(node) {
			opts.StepVerifyMode = StepVerifyFull
		}
	}
	params := append([]search.NamedParam(nil), timeParams...)
	c := &textPlanCompiler{
		signal:             signal,
		mapper:             mapper,
		params:             &params,
		shared:             shared,
		opts:               opts,
		tokenHitByKey:      map[string]int{},
		termByKey:          map[string]termBitRef{},
		expMaskChunks:      map[int]bool{},
		caseMaskChunks:     map[int]bool{},
		resMaskChunks:      map[int]bool{},
		expGradeMaskChunks: map[int]bool{},
		resGradeMaskChunks: map[int]bool{},
	}

	root, err := c.compileNode(node)
	if err != nil {
		return "", "", nil, err
	}

	if (root.isConstTrue || root.isConstFalse) && len(params) > len(timeParams) {
		params = append([]search.NamedParam(nil), timeParams...)
		c.ctes = nil
		c.tokenHits = nil
		c.specParamIdxs = nil
		c.expMaskChunks = map[int]bool{}
		c.caseMaskChunks = map[int]bool{}
		c.resMaskChunks = map[int]bool{}
		c.expGradeMaskChunks = map[int]bool{}
		c.resGradeMaskChunks = map[int]bool{}
	}

	var predicate string
	if root.isConstTrue {
		predicate = "true"
	} else if root.isConstFalse {
		predicate = "false"
	} else if !opts.RootPrefilterOnly && !root.hasVerify && signal != "log" {
		noSpecOpts := opts
		noSpecOpts.RootPrefilterOnly = true
		return compileTextAndVerifySearch(node, mapper, timeCondition, timeParams, signal, shared, noSpecOpts)
	} else if signal == "experiment" && (opts.StepVerifyMode == StepVerifyScalarOnly || opts.StepVerifyMode == StepVerifyPayloadOnly) && !opts.EvalCaseScope {
		predicate, err = c.buildExperimentVerifyExpr(root)
		if err != nil {
			return "", "", nil, err
		}
	} else if opts.RootPrefilterOnly || !root.hasVerify || signal == "log" {
		predicate = root.prefilterSQL
	} else {
		predicate, err = c.emitSignalSQL(root)
		if err != nil {
			return "", "", nil, err
		}
	}

	c.emitTokenCTEs()
	c.emitExperimentGradeCTEs()
	if err := c.finalizeSpecs(); err != nil {
		return "", "", nil, err
	}

	cte := ""
	if len(c.ctes) > 0 {
		cte = "with " + strings.Join(c.ctes, ", ")
	}
	if timeCondition != "" {
		if predicate == "true" {
			predicate = timeCondition
		} else {
			predicate = "(" + predicate + ") and " + timeCondition
		}
	}
	compactedParts, compactedArgs := compactSQLParams([]string{cte, predicate}, search.Arguments(params), len(timeParams))
	return compactedParts[0], compactedParts[1], compactedArgs, nil
}

func (c *textPlanCompiler) registerTokenHit(words []string, isPhrase bool) string {
	if c.signal == "experiment" && (c.opts.StepVerifyMode == StepVerifyScalarOnly || c.opts.StepVerifyMode == StepVerifyPayloadOnly) && !c.opts.EvalCaseScope {
		return ""
	}
	if c.opts.SkipAttributeCatalogue {
		return ""
	}
	kind := "w"
	if isPhrase {
		kind = "p"
	}
	key := kind + ":" + strings.Join(words, "\x00")
	if idx, ok := c.tokenHitByKey[key]; ok {
		return c.tokenHits[idx].rawName
	}

	idx := len(c.tokenHits)
	rawName := fmt.Sprintf("search_tok_raw_%d", idx)
	if c.shared != nil {
		if len(words) == 1 && !isPhrase {
			if sharedIdx, ok := c.shared.wordIdx[words[0]]; ok {
				c.tokenHitByKey[key] = idx
				c.tokenHits = append(c.tokenHits, tokenHitEntry{
					rawName: fmt.Sprintf("search_shared_raw_%d", sharedIdx),
					words:   words,
					shared:  true,
				})
				return c.tokenHits[idx].rawName
			}
		} else if isPhrase {
			if sharedIdx, ok := c.shared.phraseIdx[strings.Join(words, "\x00")]; ok {
				c.tokenHitByKey[key] = idx
				c.tokenHits = append(c.tokenHits, tokenHitEntry{
					rawName: fmt.Sprintf("search_shared_praw_%d", sharedIdx),
					words:   words,
					shared:  true,
				})
				return c.tokenHits[idx].rawName
			}
		}
	}

	wordParams := make([]string, len(words))
	for i, w := range words {
		*c.params = append(*c.params, search.NamedParam{Name: fmt.Sprintf("text_%d", len(*c.params)), Value: strings.ToLower(w)})
		wordParams[i] = fmt.Sprintf("$%d", len(*c.params))
	}
	c.tokenHitByKey[key] = idx
	c.tokenHits = append(c.tokenHits, tokenHitEntry{
		rawName:    rawName,
		words:      words,
		parameters: wordParams,
	})
	return rawName
}

func (c *textPlanCompiler) registerTerm(words []string) termBitRef {
	lower := make([]string, len(words))
	for i, w := range words {
		lower[i] = strings.ToLower(w)
	}
	key := strings.Join(lower, "\x00")
	if ref, ok := c.termByKey[key]; ok {
		return ref
	}
	idx := len(c.terms)
	chunk := idx / 64
	offset := uint(idx % 64)
	for len(c.specParamIdxs) <= chunk {
		c.specParamIdxs = append(c.specParamIdxs, -1)
	}
	c.terms = append(c.terms, lower)
	ref := termBitRef{chunk: chunk, bit: uint64(1) << offset}
	c.termByKey[key] = ref
	return ref
}

func (c *textPlanCompiler) specParam(chunk int) string {
	if c.specParamIdxs[chunk] < 0 {
		*c.params = append(*c.params, search.NamedParam{
			Name:  fmt.Sprintf("token_spec_%d", chunk),
			Value: "",
		})
		c.specParamIdxs[chunk] = len(*c.params) - 1
	}
	return fmt.Sprintf("$%d", c.specParamIdxs[chunk]+1)
}

func (c *textPlanCompiler) finalizeSpecs() error {
	for chunk, paramIdx := range c.specParamIdxs {
		if paramIdx < 0 {
			continue
		}
		start := chunk * 64
		end := min(start+64, len(c.terms))
		raw, err := json.Marshal(c.terms[start:end])
		if err != nil {
			return err
		}
		(*c.params)[paramIdx].Value = string(raw)
	}
	return nil
}

// nextSQLParamToken advances past one SQL lexical unit (single/double quoted
// string, line/nested block comment, dollar-quoted string, or single byte)
// starting at i. When statement[i:] begins a positional parameter $N (N >= 1),
// it returns the end index, parsed position, and ok = true.
func nextSQLParamToken(statement string, i int) (next int, pos int, ok bool) {
	switch {
	case statement[i] == '\'' || statement[i] == '"':
		quote := statement[i]
		i++
		for i < len(statement) {
			if statement[i] == quote {
				i++
				if i < len(statement) && statement[i] == quote {
					i++
					continue
				}
				break
			}
			i++
		}
		return i, 0, false
	case strings.HasPrefix(statement[i:], "--"):
		for i < len(statement) && statement[i] != '\n' {
			i++
		}
		return i, 0, false
	case strings.HasPrefix(statement[i:], "/*"):
		i += 2
		depth := 1
		for i < len(statement) && depth > 0 {
			switch {
			case strings.HasPrefix(statement[i:], "/*"):
				depth++
				i += 2
			case strings.HasPrefix(statement[i:], "*/"):
				depth--
				i += 2
			default:
				i++
			}
		}
		return i, 0, false
	case statement[i] == '$':
		start := i
		i++
		if i < len(statement) && statement[i] >= '1' && statement[i] <= '9' {
			for i < len(statement) && statement[i] >= '0' && statement[i] <= '9' {
				i++
			}
			position, err := strconv.Atoi(statement[start+1 : i])
			if err == nil {
				return i, position, true
			}
			return i, 0, false
		}
		end := i
		for end < len(statement) && (statement[end] == '_' ||
			statement[end] >= 'a' && statement[end] <= 'z' ||
			statement[end] >= 'A' && statement[end] <= 'Z' ||
			statement[end] >= '0' && statement[end] <= '9') {
			end++
		}
		if end < len(statement) && statement[end] == '$' {
			delimiter := statement[start : end+1]
			if closeIdx := strings.Index(statement[end+1:], delimiter); closeIdx >= 0 {
				return end + 1 + closeIdx + len(delimiter), 0, false
			}
		}
		return i, 0, false
	default:
		return i + 1, 0, false
	}
}

// compactSQLParams removes unreferenced positional arguments beyond the first
// preservePrefix slots and densely renumbers remaining $N placeholders in
// ascending original order so DuckDB never sees a parameter count mismatch.
func compactSQLParams(parts []string, args []any, preservePrefix int) ([]string, []any) {
	if len(args) == 0 {
		return parts, args
	}
	referenced := make([]bool, len(args)+1)
	for k := 1; k <= preservePrefix && k <= len(args); k++ {
		referenced[k] = true
	}
	for _, stmt := range parts {
		for i := 0; i < len(stmt); {
			next, pos, ok := nextSQLParamToken(stmt, i)
			if ok && pos >= 1 && pos <= len(args) {
				referenced[pos] = true
			}
			i = next
		}
	}
	count := 0
	for k := 1; k <= len(args); k++ {
		if referenced[k] {
			count++
		}
	}
	if count == len(args) {
		return parts, args
	}
	if count == 0 {
		return parts, nil
	}
	remap := make([]int, len(args)+1)
	compacted := make([]any, 0, count)
	for k := 1; k <= len(args); k++ {
		if referenced[k] {
			compacted = append(compacted, args[k-1])
			remap[k] = len(compacted)
		}
	}
	rewritten := make([]string, len(parts))
	for idx, stmt := range parts {
		var out strings.Builder
		out.Grow(len(stmt))
		for i := 0; i < len(stmt); {
			next, pos, ok := nextSQLParamToken(stmt, i)
			if ok && pos >= 1 && pos < len(remap) && remap[pos] > 0 {
				out.WriteByte('$')
				out.WriteString(strconv.Itoa(remap[pos]))
			} else {
				out.WriteString(stmt[i:next])
			}
			i = next
		}
		rewritten[idx] = out.String()
	}
	return rewritten, compacted
}

func compactSQLParamString(stmt string, args []any, preservePrefix int) (string, []any) {
	parts, compacted := compactSQLParams([]string{stmt}, args, preservePrefix)
	return parts[0], compacted
}

func (c *textPlanCompiler) emitTokenCTEs() {
	sigFilter := SignalFilterSQL([]string{c.signal})
	var tokCTEs []string
	for i, th := range c.tokenHits {
		if th.shared {
			continue
		}
		tokNames := make([]string, len(th.words))
		for j, w := range th.words {
			tokName := fmt.Sprintf("search_toks_%d_%d", i, j)
			tokNames[j] = tokName
			tokCTEs = append(tokCTEs, tokName+` as materialized (select id from search_tokens where `+TokenPredicateSQL(w, th.parameters[j])+`)`)
		}
		tokCTEs = append(tokCTEs, th.rawName+` as materialized (`+intersectedTokenPostingsSQL(tokNames, sigFilter)+`)`)
	}
	// Emit token CTEs first, followed by any attr CTEs so forward references stay valid.
	c.ctes = append(tokCTEs, c.ctes...)
}

func (c *textPlanCompiler) compileNode(node *search.QueryNode) (compiledBranch, error) {
	if node == nil {
		return compiledBranch{isConstTrue: true}, nil
	}
	switch node.Type {
	case "text":
		if node.Query == nil || node.Query.Field != nil {
			return compiledBranch{}, fmt.Errorf("invalid text query: %w", search.ErrInvalidQuery)
		}
		return c.compileTextLeaf(node, node.Query)
	case "condition":
		if node.Query == nil || node.Query.Field == nil {
			return compiledBranch{}, fmt.Errorf("invalid condition: missing field: %w", search.ErrInvalidQuery)
		}
		if f := node.Query.Field; f.Owner == "" && f.SearchScope == "global" {
			return c.compileTextLeaf(node, node.Query)
		}
		return c.compileConditionLeaf(node, node.Query)
	case "group":
		if node.Group == nil {
			return compiledBranch{}, fmt.Errorf("BuildConditions: invalid group: missing group data: %w", search.ErrInvalidQuery)
		}
		op := strings.ToUpper(node.Group.LogicalOperator)
		if op != "AND" && op != "OR" {
			return compiledBranch{}, fmt.Errorf("invalid logical operator %s: %w", node.Group.LogicalOperator, search.ErrInvalidQuery)
		}
		node = flattenSameOpGroup(node)
		if c.signal == "experiment" && op == "AND" {
			node = distributeExperimentGradeAND(node)
			op = strings.ToUpper(node.Group.LogicalOperator)
		}
		var children []compiledBranch
		for i := range node.Group.Children {
			ch, err := c.compileNode(&node.Group.Children[i])
			if err != nil {
				return compiledBranch{}, fmt.Errorf("BuildConditions: %w", err)
			}
			children = append(children, ch)
		}
		return c.combineGroup(op, children), nil
	default:
		return compiledBranch{}, fmt.Errorf("unknown node type %s: %w", node.Type, search.ErrInvalidQuery)
	}
}

func (c *textPlanCompiler) combineGroup(op string, raw []compiledBranch) compiledBranch {
	var flat []compiledBranch
	for _, ch := range raw {
		if op == "AND" {
			if ch.isConstFalse {
				return compiledBranch{isConstFalse: true}
			}
			if ch.isConstTrue {
				continue
			}
		} else {
			if ch.isConstTrue {
				return compiledBranch{isConstTrue: true}
			}
			if ch.isConstFalse {
				continue
			}
		}
		if ch.op == op && !ch.negated {
			flat = append(flat, ch.children...)
		} else {
			flat = append(flat, ch)
		}
	}
	if len(flat) == 0 {
		return compiledBranch{isConstTrue: op == "AND", isConstFalse: op == "OR"}
	}
	if len(flat) == 1 {
		return flat[0]
	}

	var pfParts []string
	hasText := false
	hasPosText := false
	hasChildAmbig := false
	nonRootCount := 0
	for _, ch := range flat {
		pfParts = append(pfParts, ch.prefilterSQL)
		hasText = hasText || ch.hasText
		hasPosText = hasPosText || ch.hasPosText
		hasChildAmbig = hasChildAmbig || ch.hasChildAmbig
		if ch.kind != condRootExact {
			nonRootCount++
		}
	}
	if op == "AND" && nonRootCount >= 2 {
		hasChildAmbig = true
	}

	hasVerify := false
	switch c.signal {
	case "log":
		hasVerify = false
	case "span":
		for _, ch := range flat {
			if ch.hasVerify {
				hasVerify = true
				break
			}
		}
	case "metric", "experiment":
		for _, ch := range flat {
			if ch.hasVerify {
				hasVerify = true
				break
			}
		}
		if op == "AND" && hasChildAmbig && hasPosText {
			hasVerify = true
		}
	}

	joiner := " and "
	if op == "OR" {
		joiner = " or "
	}
	return compiledBranch{
		op:            op,
		children:      flat,
		prefilterSQL:  "(" + strings.Join(pfParts, joiner) + ")",
		hasText:       hasText,
		hasPosText:    hasPosText || hasVerify,
		hasVerify:     hasVerify,
		hasChildAmbig: hasChildAmbig,
	}
}

func (c *textPlanCompiler) compileTextLeaf(node *search.QueryNode, q *search.Query) (compiledBranch, error) {
	if q.FieldOperator != "CONTAINS" && q.FieldOperator != "NOT CONTAINS" {
		return compiledBranch{}, fmt.Errorf("untargeted text supports CONTAINS and NOT CONTAINS: %w", search.ErrInvalidQuery)
	}
	words := splitWords(q.Value)
	isNeg := q.FieldOperator == "NOT CONTAINS"
	if len(words) == 0 {
		return compiledBranch{isConstTrue: isNeg, isConstFalse: !isNeg}, nil
	}
	isQuoted := IsQuotedTextQuery(q.Value) && len(words) > 1

	// Quoted multi-word phrase stays a single term matching one owner, whereas unquoted
	// multi-word text splits into per-word branches joined by AND.
	if isQuoted || len(words) == 1 {
		rawName := ""
		if !c.opts.SkipAttributeCatalogue {
			rawName = c.registerTokenHit(words, isQuoted)
		}
		needTermBit := !c.opts.RootPrefilterOnly && c.signal != "log" &&
			(c.signal == "span" || isQuoted || isNeg || c.opts.EvalCaseScope)
		var term termBitRef
		if needTermBit && (c.signal == "span" || isQuoted || c.opts.EvalCaseScope) {
			term = c.registerTerm(words)
		}
		pfSQL := c.singleHitPrefilterSQL(rawName, isNeg, isQuoted)
		hasVerify := false
		switch c.signal {
		case "log":
			hasVerify = false
		case "span":
			hasVerify = !(c.opts.TraceLevelEligibility && !isNeg && !isQuoted && !c.opts.SkipAttributeCatalogue)
		case "metric", "experiment":
			hasVerify = isQuoted
		}
		if !hasVerify && c.signal != "log" && !c.opts.RootPrefilterOnly {
			// Still allocate a term bit when combined later in an AND/OR group that needs verify.
			term = c.registerTerm(words)
		}
		return compiledBranch{
			node:         node,
			query:        q,
			words:        words,
			isPhrase:     isQuoted,
			negated:      isNeg,
			rawName:      rawName,
			term:         term,
			prefilterSQL: pfSQL,
			hasText:      true,
			hasPosText:   !isNeg || hasVerify,
			hasVerify:    hasVerify,
			kind:         condMetricDatapoint, // non-root when combined inside AND
		}, nil
	}

	// Unquoted multi-word text (`"alpha beta"`): AND across individual words.
	wordChildren := make([]compiledBranch, len(words))
	for i, w := range words {
		rawName := ""
		if !c.opts.SkipAttributeCatalogue {
			rawName = c.registerTokenHit([]string{w}, false)
		}
		var term termBitRef
		if !c.opts.RootPrefilterOnly && c.signal != "log" {
			term = c.registerTerm([]string{w})
		}
		pf := c.singleHitPrefilterSQL(rawName, false, false)
		wordChildren[i] = compiledBranch{
			words:        []string{w},
			rawName:      rawName,
			term:         term,
			prefilterSQL: pf,
			hasText:      true,
			hasPosText:   true,
			hasVerify:    c.signal == "span",
			kind:         condMetricDatapoint,
		}
	}
	if !isNeg {
		combined := c.combineGroup("AND", wordChildren)
		if c.signal != "log" {
			combined.hasVerify = true
			combined.hasChildAmbig = true
		}
		combined.hasPosText = true
		return combined, nil
	}

	// Unquoted multi-word NOT CONTAINS (`NOT CONTAINS "alpha beta"`): exact on logs,
	// conservative prefilter + candidate verify on span / metric / experiment.
	pfSQL := "true"
	if c.signal == "log" {
		parts := make([]string, len(wordChildren))
		for i, ch := range wordChildren {
			parts[i] = ch.prefilterSQL
		}
		pfSQL = "not (" + strings.Join(parts, " and ") + ")"
	}
	return compiledBranch{
		op:            "AND",
		children:      wordChildren,
		negated:       true,
		prefilterSQL:  pfSQL,
		hasText:       true,
		hasPosText:    c.signal != "log",
		hasVerify:     c.signal != "log",
		hasChildAmbig: c.signal != "log",
		kind:          condMetricDatapoint,
	}, nil
}

func (c *textPlanCompiler) singleHitPrefilterSQL(rawName string, isNeg, isQuoted bool) string {
	if c.opts.SkipAttributeCatalogue || rawName == "" {
		return "true"
	}
	matchSQL := rootContextMatchSQL(c.signal, rawName)
	if !isNeg {
		return matchSQL
	}
	switch c.signal {
	case "log":
		return "not (" + matchSQL + ")"
	case "metric":
		if !isQuoted {
			return "not (" + matchSQL + ")"
		}
		// Negated quoted phrases stay conservative when child records could split words across owners.
		resCtx := contextColumnMatchSQL(rawName, 0, "mr.resource_id")
		scopeCtx := contextColumnMatchSQL(rawName, 1, "mr.scope_id")
		return "not ((exists(select 1 from " + rawName + " where signal = 0::utinyint) or exists(select 1 from " + rawName + " where signal = 1::utinyint)) and exists(select 1 from metric_records mr where mr.id = s.id and (" + resCtx + " or " + scopeCtx + ")))"
	case "experiment":
		if !isQuoted {
			return "not (" + matchSQL + ")"
		}
		return "true"
	case "span":
		// Preserve multi-span traces where another span does not match the negated word,
		// excluding only spans whose own shared resource or scope already contains it.
		resCtx := contextColumnMatchSQL(rawName, 0, "s.resource.id")
		scopeCtx := contextColumnMatchSQL(rawName, 1, "s.scope.id")
		return "not (" + resCtx + " or " + scopeCtx + ")"
	default:
		return "true"
	}
}

func (c *textPlanCompiler) compileConditionLeaf(node *search.QueryNode, q *search.Query) (compiledBranch, error) {
	if q.FieldOperator == "" {
		return compiledBranch{}, fmt.Errorf("invalid condition: missing field or operator: %w", search.ErrInvalidQuery)
	}
	field := q.Field
	kind := c.classifyCondition(field)

	if c.signal == "experiment" {
		if c.opts.StepVerifyMode == StepVerifyScalarOnly && kind == condEvalStep && evalStepFieldUsesPayload(q) {
			return compiledBranch{isConstFalse: true}, nil
		}
		if c.opts.StepVerifyMode == StepVerifyPayloadOnly && (!evalStepFieldUsesPayload(q) || (kind != condEvalStep && kind != condEvalUnscopedDoc)) {
			return compiledBranch{isConstFalse: true}, nil
		}
	}

	if c.opts.SkipAttributeCatalogue {
		rootExactSQL := ""
		if kind == condEvalUnscopedDoc {
			tmpParams := append([]search.NamedParam(nil), *c.params...)
			if _, _, err := c.buildNativeCondsWithParams(field, q, false, &tmpParams); err != nil {
				return compiledBranch{}, err
			}
		} else if kind == condRootExact || (c.opts.EvalCaseScope && (kind == condEvalCase || kind == condEvalResult || kind == condEvalGrade || kind == condEvalStep)) {
			var err error
			rootExactSQL, _, err = c.buildNativeConds(field, q, false)
			if err != nil {
				return compiledBranch{}, err
			}
		}
		return compiledBranch{
			node:          node,
			query:         q,
			kind:          kind,
			prefilterSQL:  "true",
			rootExactSQL:  rootExactSQL,
			hasChildAmbig: kind != condRootExact,
		}, nil
	}

	startHits := len(c.attrHits)
	catPlan, handled, err := tryCompileCatalogueAttr(c.signal, field, q, c.mapper, &c.attrHits, c.params)
	if err != nil {
		return compiledBranch{}, fmt.Errorf("resolve search value: %w", err)
	}
	if handled {
		c.appendAttrHitCTEs(c.attrHits[startHits:])
		prefilterSQL := c.renderCataloguePlanAsRootSQL(catPlan)
		rootExactSQL := ""
		if kind == condRootExact {
			rootExactSQL = prefilterSQL
		}
		return compiledBranch{
			node:          node,
			query:         q,
			kind:          kind,
			prefilterSQL:  prefilterSQL,
			rootExactSQL:  rootExactSQL,
			hasChildAmbig: kind != condRootExact,
		}, nil
	}

	if c.signal == "experiment" && kind == condEvalUnscopedDoc &&
		(c.opts.StepVerifyMode == StepVerifyScalarOnly || c.opts.StepVerifyMode == StepVerifyPayloadOnly) {
		tmpParams := append([]search.NamedParam(nil), *c.params...)
		if _, _, err := c.buildNativeCondsWithParams(field, q, false, &tmpParams); err != nil {
			return compiledBranch{}, err
		}
		return compiledBranch{
			node:          node,
			query:         q,
			kind:          kind,
			prefilterSQL:  "true",
			hasChildAmbig: true,
		}, nil
	}

	nativeSQL, prefilterSQL, err := c.buildNativeConds(field, q, true)
	if err != nil {
		return compiledBranch{}, err
	}
	if c.signal == "experiment" && kind == condEvalStep && !evalStepFieldUsesPayload(q) {
		prefilterSQL = strings.Replace(prefilterSQL, "exists(select 1 from eval_steps st where ", "exists(select 1 from eval_step_rows st where ", 1)
	}
	if kind == condEvalUnscopedDoc {
		nativeSQL = ""
	}
	return compiledBranch{
		node:          node,
		query:         q,
		kind:          kind,
		prefilterSQL:  prefilterSQL,
		rootExactSQL:  nativeSQL,
		hasChildAmbig: kind != condRootExact,
	}, nil
}

func (c *textPlanCompiler) buildNativeConds(field *search.FieldDefinition, q *search.Query, correlate bool) (string, string, error) {
	return c.buildNativeCondsWithParams(field, q, correlate, c.params)
}

func (c *textPlanCompiler) buildNativeCondsWithParams(field *search.FieldDefinition, q *search.Query, correlate bool, params *[]search.NamedParam) (string, string, error) {
	exprs, err := c.mapper(field, q, params)
	if err != nil {
		return "", "", fmt.Errorf("resolve search value: %w", err)
	}
	var nativeConds, prefilterConds []string
	for _, e := range exprs {
		corr := e.Correlation
		e.Correlation = ""
		cond, err := search.BuildOperatorCondition(e, q, params)
		if err != nil {
			return "", "", fmt.Errorf("build operator condition: %w", err)
		}
		nativeConds = append(nativeConds, cond)
		if correlate {
			prefilterConds = append(prefilterConds, correlateNativeCondition(corr, cond))
		}
	}
	joiner := " and "
	if len(field.UnscopedPath()) > 0 {
		joiner = " or "
	}
	nativeSQL := nativeConds[0]
	if len(nativeConds) > 1 {
		nativeSQL = "(" + strings.Join(nativeConds, joiner) + ")"
	}
	prefilterSQL := nativeSQL
	if correlate {
		prefilterSQL = prefilterConds[0]
		if len(prefilterConds) > 1 {
			prefilterSQL = "(" + strings.Join(prefilterConds, joiner) + ")"
		}
	}
	return nativeSQL, prefilterSQL, nil
}

func correlateNativeCondition(correlation, predicate string) string {
	if correlation == "" {
		return predicate
	}
	if correlation == "unnest(s.events) as u(e)" && !strings.Contains(predicate, "select 1 from") {
		return "len(list_filter(s.events, lambda e: " + predicate + ")) > 0"
	}
	if correlation == "unnest(s.links) as u(l)" && !strings.Contains(predicate, "select 1 from") {
		return "len(list_filter(s.links, lambda l: " + predicate + ")) > 0"
	}
	joiner := " where "
	if strings.Contains(correlation, " where ") {
		joiner = " and "
	}
	return "exists(select 1 from " + correlation + joiner + predicate + ")"
}

func (c *textPlanCompiler) appendAttrHitCTEs(added []rawHit) {
	for _, h := range added {
		c.ctes = append(c.ctes, h.extraCTEs...)
		c.ctes = append(c.ctes, h.rawName+" as materialized ("+h.sql+")")
	}
}

func (c *textPlanCompiler) renderCataloguePlanAsRootSQL(p planNode) string {
	switch p.kind {
	case planConstFalse:
		return "false"
	case planConstTrue:
		return "true"
	case planRoot:
		return p.sql
	case planCand:
		rawName := strings.TrimPrefix(p.hitName, "search_hits_")
		// Locate matching rawHit by hitName.
		for _, h := range c.attrHits {
			if h.hitName == p.hitName {
				rawName = h.rawName
				break
			}
		}
		switch c.signal {
		case "span":
			return `(s.trace_id, s.span_id) in (select distinct try_cast(split_part(o.root_key,':',1) as uuid), try_cast('0x'||split_part(o.root_key,':',2) as ubigint) from search_owners o where o.signal='span' and o.id in (select id from ` + rawName + `))`
		case "log":
			return `l.id in (select distinct try_cast(o.root_key as uuid) from search_owners o where o.signal='log' and o.id in (select id from ` + rawName + `))`
		case "metric":
			return `s.id in (select distinct try_cast(o.root_key as uuid) from search_owners o where o.signal='metric' and o.id in (select id from ` + rawName + `))`
		default:
			return "true"
		}
	case planAnd, planOr:
		joiner := " and "
		if p.kind == planOr {
			joiner = " or "
		}
		parts := make([]string, len(p.children))
		for i, ch := range p.children {
			parts[i] = c.renderCataloguePlanAsRootSQL(ch)
		}
		return "(" + strings.Join(parts, joiner) + ")"
	default:
		return "false"
	}
}

func (c *textPlanCompiler) classifyCondition(field *search.FieldDefinition) textConditionKind {
	if field == nil {
		return condRootExact
	}
	if len(field.UnscopedPath()) > 0 {
		switch c.signal {
		case "span":
			return condSpanUnscopedAttr
		case "metric":
			return condMetricUnscopedAttr
		case "experiment":
			return condEvalUnscopedDoc
		default:
			return condRootExact
		}
	}
	ref, err := field.Reference(c.signal)
	if err != nil {
		return condRootExact
	}
	switch c.signal {
	case "span":
		switch ref.Owner {
		case "event":
			return condSpanEvent
		case "link":
			return condSpanLink
		default:
			return condRootExact
		}
	case "metric":
		if isMetricIdentityField(field) {
			return condRootExact
		}
		switch ref.Owner {
		case "datapoint":
			if len(ref.Path) > 1 && ref.Path[0] == "attributes" {
				return condMetricDatapoint
			}
			return condMetricDatapointValue
		case "exemplar":
			return condMetricExemplar
		default:
			return condMetricRecord
		}
	case "experiment":
		switch ref.Owner {
		case "case":
			return condEvalCase
		case "result":
			return condEvalResult
		case "grade":
			return condEvalGrade
		case "step":
			return condEvalStep
		default:
			return condRootExact
		}
	default:
		return condRootExact
	}
}

func contextColumnMatchSQL(rawName string, sigCode uint8, col string) string {
	return fmt.Sprintf("(exists(select 1 from %s where signal = %d::utinyint) and %s is not null and %s in (select root_id from %s where signal = %d::utinyint))",
		rawName, sigCode, col, col, rawName, sigCode)
}

func rootContextMatchSQL(signal, rawName string) string {
	switch signal {
	case "log":
		return "(l.id in (select root_id from " + rawName + " where signal = 3::utinyint) or " +
			contextColumnMatchSQL(rawName, 0, "l.resource.id") + " or " +
			contextColumnMatchSQL(rawName, 1, "l.scope.id") + ")"
	case "span":
		return "(s.trace_id in (select root_id from " + rawName + " where signal = 2::utinyint) or " +
			contextColumnMatchSQL(rawName, 0, "s.resource.id") + " or " +
			contextColumnMatchSQL(rawName, 1, "s.scope.id") + ")"
	case "metric":
		return "(s.id in (select root_id from " + rawName + " where signal = 4::utinyint) or " +
			"((exists(select 1 from " + rawName + " where signal = 0::utinyint) or exists(select 1 from " + rawName + " where signal = 1::utinyint)) and " +
			"exists(select 1 from metric_records mr where mr.id = s.id and (" +
			contextColumnMatchSQL(rawName, 0, "mr.resource_id") + " or " +
			contextColumnMatchSQL(rawName, 1, "mr.scope_id") + "))))"
	default:
		return "e.id in (select root_id from " + rawName + " where signal = 5::utinyint)"
	}
}

func (c *textPlanCompiler) collectBranchTokens(b compiledBranch, dst *[]compiledBranch) {
	if len(b.children) > 0 {
		for _, ch := range b.children {
			c.collectBranchTokens(ch, dst)
		}
		return
	}
	if b.hasText && !b.isConstTrue && !b.isConstFalse {
		*dst = append(*dst, b)
	}
}

// contextChunkBitmaskSQL returns a UBIGINT expression ORing bitmasks for all terms
// matching via shared resource (sigCode=0) or scope (sigCode=1) postings in chunk.
func (c *textPlanCompiler) contextChunkBitmaskSQL(chunk int, sigCode uint8, col string, root compiledBranch) string {
	var leaves []compiledBranch
	c.collectBranchTokens(root, &leaves)
	seenBit := map[uint64]bool{}
	var parts []string
	for _, leaf := range leaves {
		if leaf.term.chunk != chunk || leaf.term.bit == 0 || seenBit[leaf.term.bit] || leaf.rawName == "" {
			continue
		}
		seenBit[leaf.term.bit] = true
		parts = append(parts, fmt.Sprintf("(case when %s then %d::ubigint else 0::ubigint end)",
			contextColumnMatchSQL(leaf.rawName, sigCode, col), leaf.term.bit))
	}
	if len(parts) == 0 {
		return "0::ubigint"
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "(" + strings.Join(parts, " | ") + ")"
}

func (c *textPlanCompiler) emitSignalSQL(root compiledBranch) (string, error) {
	switch c.signal {
	case "span":
		return c.emitSpanSQL(root)
	case "metric":
		return c.emitMetricSQL(root)
	case "experiment":
		return c.emitExperimentSQL(root)
	default:
		return root.prefilterSQL, nil
	}
}

// BuildSpanMatchingSQL compiles a span search query into a complete SELECT
// statement projecting columns from spans. When untargeted text verification is
// required and positive prefilters can narrow candidates, it inserts a
// materialized candidate shortlist CTE before per-span token verification so
// DuckDB cannot push otel_token_mask across the full spans table and shared
// resource/scope hits short-circuit without invoking the UDF.
func BuildSpanMatchingSQL(
	node *search.QueryNode,
	mapper search.FieldMapper,
	timeCondition string,
	timeParams []search.NamedParam,
	scope string,
	shared *SharedScope,
	columns string,
) (string, []any, error) {
	if err := search.ValidateQueryTree(node); err != nil {
		return "", nil, err
	}
	if !search.HasUntargetedText(node) {
		cte, where, args, err := BuildSearchSQLWithScope(node, mapper, timeCondition, timeParams, "span", scope, shared)
		if err != nil {
			return "", nil, err
		}
		stmt, compactedArgs := compactSQLParamString(cte+" select "+columns+" from spans s where "+where, args, 0)
		return stmt, compactedArgs, nil
	}

	params := append([]search.NamedParam(nil), timeParams...)
	c := &textPlanCompiler{
		signal:              "span",
		mapper:              mapper,
		params:              &params,
		shared:              shared,
		tokenHitByKey:       map[string]int{},
		termByKey:           map[string]termBitRef{},
		expMaskChunks:       map[int]bool{},
		caseMaskChunks:      map[int]bool{},
		resMaskChunks:       map[int]bool{},
		expGradeMaskChunks:  map[int]bool{},
		resGradeMaskChunks:  map[int]bool{},
		prefilteredNegTerms: map[termBitRef]bool{},
	}

	root, err := c.compileNode(node)
	if err != nil {
		return "", nil, err
	}
	if root.isConstTrue {
		where := "true"
		if timeCondition != "" {
			where = timeCondition
		}
		stmt, compactedArgs := compactSQLParamString(" select "+columns+" from spans s where "+where, search.Arguments(timeParams), 0)
		return stmt, compactedArgs, nil
	}
	if root.isConstFalse {
		return " select " + columns + " from spans s where false", nil, nil
	}
	if !root.hasVerify {
		cte, where, args, err := BuildSearchSQLWithScope(node, mapper, timeCondition, timeParams, "span", scope, shared)
		if err != nil {
			return "", nil, err
		}
		stmt, compactedArgs := compactSQLParamString(cte+" select "+columns+" from spans s where "+where, args, 0)
		return stmt, compactedArgs, nil
	}

	if !canPrefilterSpanCandidates(root) {
		predicate, err := c.emitSpanSQL(root)
		if err != nil {
			return "", nil, err
		}
		if err := c.finalizeSpecs(); err != nil {
			return "", nil, err
		}
		c.emitTokenCTEs()
		cte := ""
		if len(c.ctes) > 0 {
			cte = "with " + strings.Join(c.ctes, ", ")
		}
		if timeCondition != "" {
			if predicate == "true" {
				predicate = timeCondition
			} else {
				predicate = "(" + predicate + ") and " + timeCondition
			}
		}
		stmt, compactedArgs := compactSQLParamString(cte+" select "+columns+" from spans s where "+predicate, search.Arguments(params), 0)
		return stmt, compactedArgs, nil
	}

	c.markPrefilteredNegTerms(root)

	// Stage 1: materialize candidate spans narrowed by conservative prefilterSQL + timeCondition,
	// projecting each active chunk's resource|scope context bitmask once per candidate span.
	verifyRoot := stripSatisfiedSpanRootAND(c, root)
	chunkPosBits, chunkHasNeg, chunks := collectSpanChunkStats(verifyRoot)

	candCols := make([]string, 0, 1+len(chunks))
	candCols = append(candCols, "s.*")
	internalCols := make([]string, 0, len(chunks)*2)
	c.spanCtxMaskCols = make(map[int]string, len(chunks))
	for _, chunk := range chunks {
		ctxExpr := c.spanContextOnlyMaskExpr(chunk, verifyRoot)
		colName := fmt.Sprintf("_search_ctx_mask_%d", chunk)
		candCols = append(candCols, ctxExpr+" as "+colName)
		internalCols = append(internalCols, colName)
		c.spanCtxMaskCols[chunk] = "s." + colName
	}

	candWhere := root.prefilterSQL
	if timeCondition != "" {
		if candWhere == "" || candWhere == "true" {
			candWhere = timeCondition
		} else {
			candWhere = "(" + candWhere + ") and " + timeCondition
		}
	}
	candCTE := "search_span_candidates as materialized (select " + strings.Join(candCols, ", ") + " from spans s where " + candWhere + ")"

	// Stage 1b: for AND trees without negated terms in a chunk, precompute each
	// candidate span's combined (ctx | self) mask once so span, event, and link
	// roles reuse a single scalar UBIGINT without repeating otel_token_mask.
	var baseExprs []string
	if branchHasAND(verifyRoot) {
		c.spanBaseMaskCols = make(map[int]string, len(chunks))
		for _, chunk := range chunks {
			if chunkHasNeg[chunk] || chunkPosBits[chunk] == 0 {
				continue
			}
			ctxCol := c.spanCtxMaskCols[chunk]
			baseCol := fmt.Sprintf("_search_base_mask_%d", chunk)
			allBits := fmt.Sprintf("%d::ubigint", chunkPosBits[chunk])
			expr := fmt.Sprintf(
				"(case when (%s & %s) = %s then %s else (%s | %s) end) as %s",
				ctxCol, allBits, allBits, ctxCol, ctxCol, spanSelfMaskExpr(c.specParam(chunk)), baseCol,
			)
			baseExprs = append(baseExprs, expr)
			internalCols = append(internalCols, baseCol)
			c.spanBaseMaskCols[chunk] = "s." + baseCol
		}
	}

	verifySQL, err := c.buildSpanVerifyExpr(verifyRoot)
	if err != nil {
		return "", nil, err
	}
	if verifySQL == "false" {
		return " select " + columns + " from spans s where false", nil, nil
	}
	if err := c.finalizeSpecs(); err != nil {
		return "", nil, err
	}
	c.emitTokenCTEs()
	c.ctes = append(c.ctes, candCTE)

	outCols := columns
	if strings.TrimSpace(columns) == "s.*" && len(internalCols) > 0 {
		outCols = "s.* exclude (" + strings.Join(internalCols, ", ") + ")"
	}
	fromExpr := "search_span_candidates s"
	if len(baseExprs) > 0 {
		fromExpr = "(select s.*, " + strings.Join(baseExprs, ", ") + " from search_span_candidates s) s"
	}

	stmt, compactedArgs := compactSQLParamString(
		"with "+strings.Join(c.ctes, ", ")+" select "+outCols+" from "+fromExpr+" where "+verifySQL,
		search.Arguments(params),
		0,
	)
	return stmt, compactedArgs, nil
}

func canPrefilterSpanCandidates(b compiledBranch) bool {
	if b.isConstTrue || b.isConstFalse || b.negated {
		return false
	}
	if len(b.children) == 0 {
		if b.prefilterSQL == "" || b.prefilterSQL == "true" {
			return false
		}
		if b.hasText {
			return !b.negated
		}
		if b.query != nil && isNegativeQueryOp(b.query.FieldOperator) {
			return false
		}
		return true
	}
	if b.op == "AND" {
		for _, ch := range b.children {
			if canPrefilterSpanCandidates(ch) {
				return true
			}
		}
		return false
	}
	if b.op == "OR" {
		for _, ch := range b.children {
			if !canPrefilterSpanCandidates(ch) {
				return false
			}
		}
		return len(b.children) > 0
	}
	return false
}

func stripSatisfiedSpanRootAND(c *textPlanCompiler, root compiledBranch) compiledBranch {
	if root.op != "AND" || root.negated {
		return root
	}
	var rest []compiledBranch
	for _, ch := range root.children {
		if ch.kind == condRootExact && !ch.hasText && !ch.hasVerify && !ch.hasChildAmbig {
			continue
		}
		rest = append(rest, ch)
	}
	if len(rest) == 0 || len(rest) == len(root.children) {
		return root
	}
	return c.combineGroup("AND", rest)
}

func collectSpanChunkStats(root compiledBranch) (map[int]uint64, map[int]bool, []int) {
	posBits := map[int]uint64{}
	hasNeg := map[int]bool{}
	seenChunk := map[int]bool{}
	var walk func(b compiledBranch, inNeg bool)
	walk = func(b compiledBranch, inNeg bool) {
		neg := inNeg || b.negated
		if len(b.children) > 0 {
			for _, ch := range b.children {
				walk(ch, neg)
			}
			return
		}
		if !b.hasText || b.isConstTrue || b.isConstFalse || b.term.bit == 0 {
			return
		}
		ch := b.term.chunk
		seenChunk[ch] = true
		if neg {
			hasNeg[ch] = true
		} else {
			posBits[ch] |= b.term.bit
		}
	}
	walk(root, false)
	chunks := make([]int, 0, len(seenChunk))
	for ch := range seenChunk {
		chunks = append(chunks, ch)
	}
	sort.Ints(chunks)
	return posBits, hasNeg, chunks
}

func (c *textPlanCompiler) markPrefilteredNegTerms(root compiledBranch) {
	if c.opts.SkipAttributeCatalogue {
		return
	}
	if c.prefilteredNegTerms == nil {
		c.prefilteredNegTerms = map[termBitRef]bool{}
	}
	if len(root.children) == 0 && root.negated && root.hasText {
		c.prefilteredNegTerms[root.term] = true
		return
	}
	if root.op == "AND" && !root.negated {
		for _, ch := range root.children {
			if len(ch.children) == 0 && ch.negated && ch.hasText {
				c.prefilteredNegTerms[ch.term] = true
			}
		}
	}
}

func (c *textPlanCompiler) spanContextOnlyMaskExpr(chunk int, root compiledBranch) string {
	if c.opts.SkipAttributeCatalogue {
		return "0::ubigint"
	}
	resMask := c.contextChunkBitmaskSQL(chunk, signalCodeResource, "s.resource.id", root)
	scopeMask := c.contextChunkBitmaskSQL(chunk, signalCodeScope, "s.scope.id", root)
	if resMask == "0::ubigint" && scopeMask == "0::ubigint" {
		return "0::ubigint"
	}
	if resMask == "0::ubigint" {
		return scopeMask
	}
	if scopeMask == "0::ubigint" {
		return resMask
	}
	return "(" + resMask + " | " + scopeMask + ")"
}

func (c *textPlanCompiler) emitSpanSQL(root compiledBranch) (string, error) {
	if !root.hasVerify {
		if c.opts.SkipAttributeCatalogue && root.rootExactSQL != "" {
			return root.rootExactSQL, nil
		}
		return root.prefilterSQL, nil
	}
	prevNeg := c.prefilteredNegTerms
	if !c.opts.SkipAttributeCatalogue {
		scoped := make(map[termBitRef]bool, len(prevNeg)+1)
		for k, v := range prevNeg {
			scoped[k] = v
		}
		c.prefilteredNegTerms = scoped
		defer func() { c.prefilteredNegTerms = prevNeg }()
		c.markPrefilteredNegTerms(root)
	}
	if root.op == "AND" {
		var rootParts, rest []compiledBranch
		for _, ch := range root.children {
			if ch.kind == condRootExact && !ch.hasText && !ch.hasVerify && !ch.hasChildAmbig && (!c.opts.SkipAttributeCatalogue || ch.rootExactSQL != "") {
				rootParts = append(rootParts, ch)
			} else {
				rest = append(rest, ch)
			}
		}
		if len(rest) == 0 {
			return root.prefilterSQL, nil
		}
		if len(rootParts) > 0 {
			restNode := c.combineGroup("AND", rest)
			restSQL, err := c.emitSpanSQL(restNode)
			if err != nil {
				return "", err
			}
			var parts []string
			for _, rp := range rootParts {
				if c.opts.SkipAttributeCatalogue && rp.rootExactSQL != "" {
					parts = append(parts, rp.rootExactSQL)
				} else {
					parts = append(parts, rp.prefilterSQL)
				}
			}
			parts = append(parts, restSQL)
			return "(" + strings.Join(parts, " and ") + ")", nil
		}
	}

	if root.op == "OR" && !root.hasChildAmbig {
		var parts []string
		for _, ch := range root.children {
			sub, err := c.emitSpanSQL(ch)
			if err != nil {
				return "", err
			}
			parts = append(parts, sub)
		}
		return "(" + strings.Join(parts, " or ") + ")", nil
	}

	// Emit conservative root prefilter first, followed by exact candidate verification.
	exactSQL, err := c.buildSpanVerifyExpr(root)
	if err != nil {
		return "", err
	}
	if c.opts.SkipAttributeCatalogue || root.prefilterSQL == "true" {
		return exactSQL, nil
	}
	return "(" + root.prefilterSQL + " and " + exactSQL + ")", nil
}

func (c *textPlanCompiler) spanNativeBaseMaskExpr(chunk int) string {
	sp := c.specParam(chunk)
	return "(" + spanSelfMaskExpr(sp) + " | " + spanNativeResMaskExpr(sp) + " | " + spanNativeScopeMaskExpr(sp) + ")"
}

func branchHasAND(b compiledBranch) bool {
	if len(b.children) == 0 {
		return false
	}
	if b.op == "AND" {
		return true
	}
	for _, ch := range b.children {
		if branchHasAND(ch) {
			return true
		}
	}
	return false
}

func (c *textPlanCompiler) spanBaseMaskExpr(chunk int, root compiledBranch) string {
	sp := c.specParam(chunk)
	self := spanSelfMaskExpr(sp)
	if c.opts.SkipAttributeCatalogue {
		return "(" + self + " | " + spanNativeResMaskExpr(sp) + " | " + spanNativeScopeMaskExpr(sp) + ")"
	}
	resMask := c.contextChunkBitmaskSQL(chunk, signalCodeResource, "s.resource.id", root)
	scopeMask := c.contextChunkBitmaskSQL(chunk, signalCodeScope, "s.scope.id", root)
	if resMask == "0::ubigint" && scopeMask == "0::ubigint" {
		return self
	}
	if resMask == "0::ubigint" {
		return "(" + self + " | " + scopeMask + ")"
	}
	if scopeMask == "0::ubigint" {
		return "(" + self + " | " + resMask + ")"
	}
	return "(" + self + " | " + resMask + " | " + scopeMask + ")"
}

func (c *textPlanCompiler) spanBaseMaskExprWithAliases(chunk int, sAlias, resExpr, scopeExpr string, root compiledBranch) string {
	_ = sAlias
	return c.spanBaseMaskExpr(chunk, root)
}

func (c *textPlanCompiler) buildSpanVerifyExpr(root compiledBranch) (string, error) {
	if !root.hasVerify {
		return root.prefilterSQL, nil
	}
	// Single NOT CONTAINS word/phrase: short-circuit when s.trace_id has no posting for it.
	if len(root.children) == 0 && root.negated && root.hasText {
		return c.spanSingleNegVerify(root), nil
	}
	if root.negated && len(root.children) > 0 {
		return c.spanNegGroupVerify(root, root)
	}

	// General tree: a span matches if the span itself, or any event, or any link candidate matches.
	spanCond, err := c.evalSpanRoleTree(root, root, "")
	if err != nil {
		return "", err
	}
	evCond, err := c.spanChildRoleExpr(root, root, "event")
	if err != nil {
		return "", err
	}
	lkCond, err := c.spanChildRoleExpr(root, root, "link")
	if err != nil {
		return "", err
	}
	var branches []string
	for _, cond := range []string{spanCond, evCond, lkCond} {
		if cond == "true" {
			return "true", nil
		}
		if cond != "false" {
			branches = append(branches, cond)
		}
	}
	if len(branches) == 0 {
		return "false", nil
	}
	if len(branches) == 1 {
		return branches[0], nil
	}
	return "(" + strings.Join(branches, " or ") + ")", nil
}

func (c *textPlanCompiler) spanNegGroupVerify(b, scopeRoot compiledBranch) (string, error) {
	// Multi-word unquoted NOT CONTAINS: true iff no candidate matches all negated words.
	pos := b
	pos.negated = false
	inner, err := c.evalSpanRoleTree(pos, scopeRoot, "")
	if err != nil {
		return "", err
	}
	evExpr, err := c.spanChildRoleExpr(pos, scopeRoot, "event")
	if err != nil {
		return "", err
	}
	lkExpr, err := c.spanChildRoleExpr(pos, scopeRoot, "link")
	if err != nil {
		return "", err
	}
	var hitParts []string
	for _, p := range []string{inner, evExpr, lkExpr} {
		if p != "false" {
			hitParts = append(hitParts, p)
		}
	}
	if len(hitParts) == 0 {
		return "true", nil
	}
	negSQL := "not (" + strings.Join(hitParts, " or ") + ")"
	if c.opts.SkipAttributeCatalogue {
		return negSQL, nil
	}
	posPF := c.combineGroup(pos.op, pos.children).prefilterSQL
	if posPF == "" || posPF == "true" {
		return negSQL, nil
	}
	return "(not (" + posPF + ") or " + negSQL + ")", nil
}

func (c *textPlanCompiler) spanSingleNegVerify(b compiledBranch) string {
	bitLit := fmt.Sprintf("%d::ubigint", b.term.bit)
	sp := c.specParam(b.term.chunk)
	evHas := "len(list_filter(s.events, lambda e: (" + spanEventMaskExpr(sp, "e") + " & " + bitLit + ") <> 0::ubigint)) > 0"
	lkHas := "len(list_filter(s.links, lambda l: (" + spanLinkMaskExpr(sp, "l") + " & " + bitLit + ") <> 0::ubigint)) > 0"
	selfOnlyHas := "(" + spanSelfMaskExpr(sp) + " & " + bitLit + ") <> 0::ubigint"
	spanAnyHas := "(" + selfOnlyHas + " or (len(s.events) > 0 and " + evHas + ") or (len(s.links) > 0 and " + lkHas + "))"

	if c.opts.SkipAttributeCatalogue || b.rawName == "" {
		selfHas := "(" + c.spanBaseMaskExpr(b.term.chunk, b) + " & " + bitLit + ") <> 0::ubigint"
		return "not (" + selfHas + " or (len(s.events) > 0 and " + evHas + ") or (len(s.links) > 0 and " + lkHas + "))"
	}
	traceGuard := "(s.trace_id not in (select root_id from " + b.rawName + " where signal = 2::utinyint) or not " + spanAnyHas + ")"
	if c.prefilteredNegTerms[b.term] {
		return traceGuard
	}
	if ctxCol, ok := c.spanCtxMaskCols[b.term.chunk]; ok {
		return "((" + ctxCol + " & " + bitLit + ") = 0::ubigint and " + traceGuard + ")"
	}
	resHit := contextColumnMatchSQL(b.rawName, signalCodeResource, "s.resource.id")
	scopeHit := contextColumnMatchSQL(b.rawName, signalCodeScope, "s.scope.id")
	return "(not (" + resHit + " or " + scopeHit + ") and " + traceGuard + ")"
}

func (c *textPlanCompiler) spanPositiveMaskCheckSQL(chunk int, bitMask uint64, requireAll bool, scopeRoot compiledBranch, role string) string {
	bitLit := fmt.Sprintf("%d::ubigint", bitMask)
	sp := c.specParam(chunk)
	cmpOp := " <> 0::ubigint"
	if requireAll {
		cmpOp = " = " + bitLit
	}

	if role == "event" || role == "link" {
		var childMask string
		if role == "event" {
			childMask = spanEventMaskExpr(sp, "e")
		} else {
			childMask = spanLinkMaskExpr(sp, "l")
		}
		if !branchHasAND(scopeRoot) {
			return "(" + childMask + " & " + bitLit + ")" + cmpOp
		}
		if baseCol, ok := c.spanBaseMaskCols[chunk]; ok {
			if requireAll {
				return "((" + baseCol + " & " + bitLit + ") = " + bitLit + " or ((" + baseCol + " | " + childMask + ") & " + bitLit + ") = " + bitLit + ")"
			}
			return "((" + baseCol + " & " + bitLit + ") <> 0::ubigint or (" + childMask + " & " + bitLit + ") <> 0::ubigint)"
		}
		if ctxCol, ok := c.spanCtxMaskCols[chunk]; ok {
			base := "(" + ctxCol + " | " + spanSelfMaskExpr(sp) + ")"
			return "((" + base + " | " + childMask + ") & " + bitLit + ")" + cmpOp
		}
		base := c.spanNativeBaseMaskExpr(chunk)
		return "((" + base + " | " + childMask + ") & " + bitLit + ")" + cmpOp
	}

	if baseCol, ok := c.spanBaseMaskCols[chunk]; ok {
		return "(" + baseCol + " & " + bitLit + ")" + cmpOp
	}
	if ctxCol, ok := c.spanCtxMaskCols[chunk]; ok {
		self := spanSelfMaskExpr(sp)
		if requireAll {
			return "((" + ctxCol + " & " + bitLit + ") = " + bitLit + " or ((" + ctxCol + " | " + self + ") & " + bitLit + ") = " + bitLit + ")"
		}
		return "((" + ctxCol + " & " + bitLit + ") <> 0::ubigint or (" + self + " & " + bitLit + ") <> 0::ubigint)"
	}
	if !c.opts.SkipAttributeCatalogue {
		ctxExpr := c.spanContextOnlyMaskExpr(chunk, scopeRoot)
		if ctxExpr != "0::ubigint" {
			self := spanSelfMaskExpr(sp)
			if requireAll {
				return "((" + ctxExpr + " & " + bitLit + ") = " + bitLit + " or ((" + ctxExpr + " | " + self + ") & " + bitLit + ") = " + bitLit + ")"
			}
			return "((" + ctxExpr + " & " + bitLit + ") <> 0::ubigint or (" + self + " & " + bitLit + ") <> 0::ubigint)"
		}
	}
	return "(" + c.spanBaseMaskExpr(chunk, scopeRoot) + " & " + bitLit + ")" + cmpOp
}

func spanRoleCanSatisfy(b compiledBranch, role string) bool {
	if b.isConstFalse {
		return false
	}
	if b.isConstTrue || len(b.children) == 0 {
		if b.hasText || b.kind == condRootExact || b.kind == condSpanUnscopedAttr {
			return true
		}
		if b.kind == condSpanEvent {
			return role == "event"
		}
		if b.kind == condSpanLink {
			return role == "link"
		}
		return true
	}
	if b.negated {
		return true
	}
	if b.op == "AND" {
		for _, ch := range b.children {
			if !spanRoleCanSatisfy(ch, role) {
				return false
			}
		}
		return true
	}
	for _, ch := range b.children {
		if spanRoleCanSatisfy(ch, role) {
			return true
		}
	}
	return false
}

func (c *textPlanCompiler) spanChildRoleExpr(b, scopeRoot compiledBranch, childRole string) (string, error) {
	if !spanRoleCanSatisfy(b, childRole) {
		return "false", nil
	}
	col := "s.events"
	alias := "e"
	if childRole == "link" {
		col = "s.links"
		alias = "l"
	}
	pred, err := c.evalSpanRoleTree(b, scopeRoot, childRole)
	if err != nil {
		return "", err
	}
	if pred == "false" {
		return "false", nil
	}
	if strings.Contains(pred, "select ") {
		return "(len(" + col + ") > 0 and exists(select 1 from unnest(" + col + ") as u(" + alias + ") where " + pred + "))", nil
	}
	return "(len(" + col + ") > 0 and len(list_filter(" + col + ", lambda " + alias + ": " + pred + ")) > 0)", nil
}

func (c *textPlanCompiler) evalSpanRoleTree(b, scopeRoot compiledBranch, role string) (string, error) {
	if b.isConstTrue {
		return "true", nil
	}
	if b.isConstFalse || !spanRoleCanSatisfy(b, role) {
		return "false", nil
	}
	if len(b.children) > 0 {
		if b.negated {
			return c.spanNegGroupVerify(b, scopeRoot)
		}
		joiner := " and "
		if b.op == "OR" {
			joiner = " or "
		}
		var parts []string
		chunkBits := map[int]uint64{}
		var chunkOrder []int
		for _, ch := range b.children {
			if len(ch.children) == 0 && ch.hasText && !ch.negated && !ch.isConstTrue && !ch.isConstFalse && ch.term.bit != 0 {
				if _, seen := chunkBits[ch.term.chunk]; !seen {
					chunkOrder = append(chunkOrder, ch.term.chunk)
				}
				chunkBits[ch.term.chunk] |= ch.term.bit
				continue
			}
			p, err := c.evalSpanRoleTree(ch, scopeRoot, role)
			if err != nil {
				return "", err
			}
			if b.op == "AND" && p == "false" {
				return "false", nil
			}
			if b.op == "AND" && p == "true" {
				continue
			}
			if b.op == "OR" && p == "true" {
				return "true", nil
			}
			if b.op == "OR" && p == "false" {
				continue
			}
			parts = append(parts, p)
		}
		sort.Ints(chunkOrder)
		requireAll := b.op == "AND"
		for _, chunk := range chunkOrder {
			parts = append(parts, c.spanPositiveMaskCheckSQL(chunk, chunkBits[chunk], requireAll, scopeRoot, role))
		}
		if len(parts) == 0 {
			if b.op == "AND" {
				return "true", nil
			}
			return "false", nil
		}
		if len(parts) == 1 {
			return parts[0], nil
		}
		return "(" + strings.Join(parts, joiner) + ")", nil
	}

	// Single leaf node:
	if b.hasText {
		if b.negated {
			return c.spanSingleNegVerify(b), nil
		}
		return c.spanPositiveMaskCheckSQL(b.term.chunk, b.term.bit, false, scopeRoot, role), nil
	}

	switch b.kind {
	case condSpanEvent:
		if role == "event" {
			if b.rootExactSQL != "" {
				return b.rootExactSQL, nil
			}
			return c.evalChildFieldNative(b.query, "event")
		}
		return "false", nil
	case condSpanLink:
		if role == "link" {
			if b.rootExactSQL != "" {
				return b.rootExactSQL, nil
			}
			return c.evalChildFieldNative(b.query, "link")
		}
		return "false", nil
	case condSpanUnscopedAttr:
		return c.evalSpanUnscopedNative(b.query, role)
	default:
		if b.rootExactSQL != "" {
			return b.rootExactSQL, nil
		}
		return b.prefilterSQL, nil
	}
}

func (c *textPlanCompiler) evalChildFieldNative(q *search.Query, owner string) (string, error) {
	fCopy := *q.Field
	if len(fCopy.UnscopedPath()) > 0 {
		fCopy = search.FieldDefinition{Owner: owner, Path: fCopy.UnscopedPath(), Type: fCopy.Type}
	}
	exprs, err := c.mapper(&fCopy, q, c.params)
	if err != nil {
		return "", err
	}
	conds := make([]string, len(exprs))
	for i, e := range exprs {
		e.Correlation = ""
		cond, err := search.BuildOperatorCondition(e, q, c.params)
		if err != nil {
			return "", err
		}
		conds[i] = cond
	}
	return "(" + strings.Join(conds, " and ") + ")", nil
}

func (c *textPlanCompiler) evalSpanUnscopedNative(q *search.Query, role string) (string, error) {
	owners := []string{"span", "resource", "scope"}
	if role == "event" {
		owners = append(owners, "event")
	} else if role == "link" {
		owners = append(owners, "link")
	}
	var conds []string
	path := q.Field.UnscopedPath()
	for _, owner := range owners {
		fCopy := search.FieldDefinition{Owner: owner, Path: path, Type: q.Field.Type}
		exprs, err := c.mapper(&fCopy, q, c.params)
		if err != nil {
			return "", err
		}
		for _, e := range exprs {
			e.Correlation = ""
			cond, err := search.BuildOperatorCondition(e, q, c.params)
			if err != nil {
				return "", err
			}
			conds = append(conds, cond)
		}
	}
	return "(" + strings.Join(conds, " or ") + ")", nil
}

func (c *textPlanCompiler) emitMetricSQL(root compiledBranch) (string, error) {
	if !root.hasVerify {
		return root.prefilterSQL, nil
	}
	if root.op == "AND" {
		var idParts, rest []compiledBranch
		for _, ch := range root.children {
			if ch.kind == condRootExact && !ch.hasText && !ch.hasVerify {
				idParts = append(idParts, ch)
			} else {
				rest = append(rest, ch)
			}
		}
		if len(idParts) > 0 && len(rest) > 0 {
			restNode := c.combineGroup("AND", rest)
			restSQL, err := c.emitMetricSQL(restNode)
			if err != nil {
				return "", err
			}
			var parts []string
			for _, ip := range idParts {
				parts = append(parts, ip.prefilterSQL)
			}
			parts = append(parts, restSQL)
			return "(" + strings.Join(parts, " and ") + ")", nil
		}
	}

	verifySQL, err := c.buildMetricVerifyExpr(root)
	if err != nil {
		return "", err
	}
	if root.prefilterSQL == "true" {
		return verifySQL, nil
	}
	return "(" + root.prefilterSQL + " and " + verifySQL + ")", nil
}

func (c *textPlanCompiler) needsMetricPointValues(b compiledBranch) bool {
	if b.kind == condMetricDatapointValue {
		return true
	}
	for _, ch := range b.children {
		if c.needsMetricPointValues(ch) {
			return true
		}
	}
	return false
}

func (c *textPlanCompiler) metricRecordBaseMaskExpr(chunk int, scopeRoot compiledBranch) string {
	sp := c.specParam(chunk)
	mrMask := metricRecordMaskExpr(sp, "mr")
	resMask := c.contextChunkBitmaskSQL(chunk, signalCodeResource, "mr.resource_id", scopeRoot)
	scopeMask := c.contextChunkBitmaskSQL(chunk, signalCodeScope, "mr.scope_id", scopeRoot)
	return "(" + mrMask + " | " + resMask + " | " + scopeMask + ")"
}

func (c *textPlanCompiler) buildMetricVerifyExpr(root compiledBranch) (string, error) {
	if !root.hasVerify {
		return root.prefilterSQL, nil
	}
	if root.negated {
		pos := root
		pos.negated = false
		inner, err := c.metricCandidateExistsSQL(pos, root)
		if err != nil {
			return "", err
		}
		return "not " + inner, nil
	}
	return c.metricCandidateExistsSQL(root, root)
}

func (c *textPlanCompiler) metricCandidateExistsSQL(b, scopeRoot compiledBranch) (string, error) {
	mrOnly, err := c.evalMetricRoleTree(b, scopeRoot, "")
	if err != nil {
		return "", err
	}
	dpCond, err := c.evalMetricRoleTree(b, scopeRoot, "datapoint")
	if err != nil {
		return "", err
	}
	exCond, err := c.evalMetricRoleTree(b, scopeRoot, "exemplar")
	if err != nil {
		return "", err
	}

	var dpSub string
	if dpCond != "false" {
		if c.needsMetricPointValues(b) {
			dpSub = "exists (select 1 from metric_points d where d.record_id = mr.record_id and " + dpCond + ")"
		} else {
			dpSub = "exists (select 1 from (select min(d.rowid) as sample_rowid from metric_points d where d.record_id = mr.record_id group by d.series_id) grp join metric_points d on d.rowid = grp.sample_rowid where " + dpCond + ")"
		}
	}
	var exSub string
	if exCond != "false" {
		exSub = "exists (select 1 from exemplars e join metric_points d on d.id = e.metric_datapoint_id where d.record_id = mr.record_id and " + exCond + ")"
	}

	var branches []string
	if mrOnly != "false" {
		branches = append(branches, mrOnly)
	}
	if dpSub != "" {
		branches = append(branches, dpSub)
	}
	if exSub != "" {
		branches = append(branches, exSub)
	}
	if len(branches) == 0 {
		return "false", nil
	}
	return "exists (select 1 from metric_records mr where mr.id = s.id and (" + strings.Join(branches, " or ") + "))", nil
}

func metricRoleCanSatisfy(b compiledBranch, role string) bool {
	if b.isConstFalse {
		return false
	}
	if b.isConstTrue || len(b.children) == 0 {
		if b.hasText || b.kind == condRootExact || b.kind == condMetricRecord || b.kind == condMetricUnscopedAttr {
			return true
		}
		if b.kind == condMetricDatapoint || b.kind == condMetricDatapointValue {
			return role == "datapoint" || role == "exemplar"
		}
		if b.kind == condMetricExemplar {
			return role == "exemplar"
		}
		return true
	}
	if b.negated {
		return true
	}
	if b.op == "AND" {
		for _, ch := range b.children {
			if !metricRoleCanSatisfy(ch, role) {
				return false
			}
		}
		return true
	}
	for _, ch := range b.children {
		if metricRoleCanSatisfy(ch, role) {
			return true
		}
	}
	return false
}

func (c *textPlanCompiler) evalMetricRoleTree(b, scopeRoot compiledBranch, role string) (string, error) {
	if b.isConstTrue {
		return "true", nil
	}
	if b.isConstFalse || !metricRoleCanSatisfy(b, role) {
		return "false", nil
	}
	if len(b.children) > 0 {
		if b.negated {
			pos := b
			pos.negated = false
			sub, err := c.metricCandidateExistsSQL(pos, scopeRoot)
			if err != nil {
				return "", err
			}
			return "not " + sub, nil
		}
		joiner := " and "
		if b.op == "OR" {
			joiner = " or "
		}
		var parts []string
		for _, ch := range b.children {
			p, err := c.evalMetricRoleTree(ch, scopeRoot, role)
			if err != nil {
				return "", err
			}
			if b.op == "AND" && p == "false" {
				return "false", nil
			}
			if b.op == "AND" && p == "true" {
				continue
			}
			if b.op == "OR" && p == "true" {
				return "true", nil
			}
			if b.op == "OR" && p == "false" {
				continue
			}
			parts = append(parts, p)
		}
		if len(parts) == 0 {
			if b.op == "AND" {
				return "true", nil
			}
			return "false", nil
		}
		if len(parts) == 1 {
			return parts[0], nil
		}
		return "(" + strings.Join(parts, joiner) + ")", nil
	}

	if b.hasText {
		if b.negated {
			if c.signal == "metric" && !b.isPhrase {
				return b.prefilterSQL, nil
			}
			sub, err := c.metricCandidateExistsSQL(compiledBranch{
				hasText: true, term: b.term, isPhrase: b.isPhrase, words: b.words, rawName: b.rawName,
			}, scopeRoot)
			if err != nil {
				return "", err
			}
			return "not " + sub, nil
		}
		bitLit := fmt.Sprintf("%d::ubigint", b.term.bit)
		base := c.metricRecordBaseMaskExpr(b.term.chunk, scopeRoot)
		sp := c.specParam(b.term.chunk)
		switch role {
		case "datapoint":
			return "((" + base + " | " + metricDatapointMaskExpr(sp, "d") + ") & " + bitLit + ") <> 0::ubigint", nil
		case "exemplar":
			return "((" + base + " | " + metricDatapointMaskExpr(sp, "d") + " | " + metricExemplarMaskExpr(sp, "e") + ") & " + bitLit + ") <> 0::ubigint", nil
		default:
			return "(" + base + " & " + bitLit + ") <> 0::ubigint", nil
		}
	}

	switch b.kind {
	case condRootExact:
		return b.prefilterSQL, nil
	case condMetricRecord:
		return c.evalMetricFieldOnAlias(b.query, "metric")
	case condMetricDatapoint, condMetricDatapointValue:
		if role == "datapoint" || role == "exemplar" {
			return c.evalChildFieldNative(b.query, "datapoint")
		}
		return "false", nil
	case condMetricExemplar:
		if role == "exemplar" {
			return c.evalChildFieldNative(b.query, "exemplar")
		}
		return "false", nil
	case condMetricUnscopedAttr:
		return c.evalMetricUnscopedNative(b.query, role)
	default:
		return b.prefilterSQL, nil
	}
}

func (c *textPlanCompiler) evalMetricFieldOnAlias(q *search.Query, owner string) (string, error) {
	return c.evalChildFieldNative(q, owner)
}

func (c *textPlanCompiler) evalMetricUnscopedNative(q *search.Query, role string) (string, error) {
	owners := []string{"resource", "scope"}
	if role == "datapoint" {
		owners = append(owners, "datapoint")
	} else if role == "exemplar" {
		owners = append(owners, "datapoint", "exemplar")
	}
	var conds []string
	path := q.Field.UnscopedPath()
	for _, owner := range owners {
		fCopy := search.FieldDefinition{Owner: owner, Path: path, Type: q.Field.Type}
		exprs, err := c.mapper(&fCopy, q, c.params)
		if err != nil {
			return "", err
		}
		for _, e := range exprs {
			e.Correlation = ""
			cond, err := search.BuildOperatorCondition(e, q, c.params)
			if err != nil {
				return "", err
			}
			// Replace view alias s.resource / s.scope inside metric_records mr loop.
			cond = strings.ReplaceAll(cond, "s.resource.", "mr.resource.")
			cond = strings.ReplaceAll(cond, "s.scope.", "mr.scope.")
			conds = append(conds, cond)
		}
	}
	return "(" + strings.Join(conds, " or ") + ")", nil
}

func (c *textPlanCompiler) emitExperimentSQL(root compiledBranch) (string, error) {
	if !root.hasVerify {
		return root.prefilterSQL, nil
	}
	verifySQL, err := c.buildExperimentVerifyExpr(root)
	if err != nil {
		return "", err
	}
	if root.prefilterSQL == "true" {
		return verifySQL, nil
	}
	return "(" + root.prefilterSQL + " and " + verifySQL + ")", nil
}

func (c *textPlanCompiler) buildExperimentVerifyExpr(root compiledBranch) (string, error) {
	if !root.hasVerify {
		return root.prefilterSQL, nil
	}
	if root.negated {
		pos := root
		pos.negated = false
		hit, err := c.experimentCandidateExistsSQL(pos)
		if err != nil {
			return "", err
		}
		return "not " + hit, nil
	}
	return c.experimentCandidateExistsSQL(root)
}

func (c *textPlanCompiler) expRefSQL() string {
	if c.opts.TargetExperimentExpr != "" {
		return c.opts.TargetExperimentExpr
	}
	return "e.id"
}

func (c *textPlanCompiler) evalExpMaskCTERef(chunk int, joined bool) string {
	c.expMaskChunks[chunk] = true
	if joined {
		return fmt.Sprintf("coalesce(em_%d.mask, 0::ubigint)", chunk)
	}
	if c.opts.EvalCaseScope {
		return fmt.Sprintf("coalesce((select em.mask from search_eval_exp_masks_%d em), 0::ubigint)", chunk)
	}
	return fmt.Sprintf("coalesce((select em.mask from search_eval_exp_masks_%d em where em.experiment_id = %s), 0::ubigint)", chunk, c.expRefSQL())
}

func (c *textPlanCompiler) evalCaseMaskCTERef(chunk int, joined bool) string {
	c.caseMaskChunks[chunk] = true
	if joined {
		return fmt.Sprintf("coalesce(cm_%d.mask, 0::ubigint)", chunk)
	}
	if c.opts.EvalCaseScope {
		return fmt.Sprintf("coalesce((select cm.mask from search_eval_case_masks_%d cm where cm.case_id = c.id), 0::ubigint)", chunk)
	}
	return fmt.Sprintf("coalesce((select cm.mask from search_eval_case_masks_%d cm where cm.experiment_id = c.experiment_id and cm.case_id = c.id), 0::ubigint)", chunk)
}

func (c *textPlanCompiler) evalResultMaskCTERef(chunk int, joined bool) string {
	c.resMaskChunks[chunk] = true
	if joined {
		return fmt.Sprintf("coalesce(rm_%d.mask, 0::ubigint)", chunk)
	}
	if c.opts.EvalCaseScope {
		return fmt.Sprintf("coalesce((select rm.mask from search_eval_res_masks_%d rm where rm.result_id = r.id), 0::ubigint)", chunk)
	}
	return fmt.Sprintf("coalesce((select rm.mask from search_eval_res_masks_%d rm where rm.experiment_id = r.experiment_id and rm.result_id = r.id), 0::ubigint)", chunk)
}

func (c *textPlanCompiler) evalSummaryGradesMaskExpr(chunk int, joined bool) string {
	c.expGradeMaskChunks[chunk] = true
	if joined {
		return fmt.Sprintf("coalesce(sg_%d.mask, 0::ubigint)", chunk)
	}
	if c.opts.EvalCaseScope {
		return fmt.Sprintf("coalesce((select sg.mask from search_eval_exp_grade_masks_%d sg), 0::ubigint)", chunk)
	}
	return fmt.Sprintf("coalesce((select sg.mask from search_eval_exp_grade_masks_%d sg where sg.experiment_id = %s), 0::ubigint)", chunk, c.expRefSQL())
}

func (c *textPlanCompiler) evalResultGradesMaskExpr(chunk int, joined bool) string {
	c.resGradeMaskChunks[chunk] = true
	if joined {
		return fmt.Sprintf("coalesce(rg_%d.mask, 0::ubigint)", chunk)
	}
	if c.opts.EvalCaseScope {
		return fmt.Sprintf("coalesce((select rg.mask from search_eval_res_grade_masks_%d rg where rg.result_id = r.id), 0::ubigint)", chunk)
	}
	return fmt.Sprintf("coalesce((select rg.mask from search_eval_res_grade_masks_%d rg where rg.experiment_id = r.experiment_id and rg.result_id = r.id), 0::ubigint)", chunk)
}

func sortedMaskKeys(m map[int]bool) []int {
	if len(m) == 0 {
		return nil
	}
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	return keys
}

func (c *textPlanCompiler) verifyMaskLeftJoinsSQL(condSQL, expOwner, caseOwner, resOwner string) string {
	var b strings.Builder
	for _, k := range sortedMaskKeys(c.expMaskChunks) {
		if !strings.Contains(condSQL, fmt.Sprintf("em_%d.mask", k)) {
			continue
		}
		if c.opts.EvalCaseScope {
			fmt.Fprintf(&b, " left join search_eval_exp_masks_%d em_%d on true", k, k)
		} else {
			fmt.Fprintf(&b, " left join search_eval_exp_masks_%d em_%d on em_%d.experiment_id = %s", k, k, k, expOwner)
		}
	}
	for _, k := range sortedMaskKeys(c.caseMaskChunks) {
		if caseOwner == "" || !strings.Contains(condSQL, fmt.Sprintf("cm_%d.mask", k)) {
			continue
		}
		if c.opts.EvalCaseScope {
			fmt.Fprintf(&b, " left join search_eval_case_masks_%d cm_%d on cm_%d.case_id = %s", k, k, k, caseOwner)
		} else {
			fmt.Fprintf(&b, " left join search_eval_case_masks_%d cm_%d on cm_%d.experiment_id = %s and cm_%d.case_id = %s", k, k, k, expOwner, k, caseOwner)
		}
	}
	for _, k := range sortedMaskKeys(c.resMaskChunks) {
		if resOwner == "" || !strings.Contains(condSQL, fmt.Sprintf("rm_%d.mask", k)) {
			continue
		}
		if c.opts.EvalCaseScope {
			fmt.Fprintf(&b, " left join search_eval_res_masks_%d rm_%d on rm_%d.result_id = %s", k, k, k, resOwner)
		} else {
			fmt.Fprintf(&b, " left join search_eval_res_masks_%d rm_%d on rm_%d.experiment_id = %s and rm_%d.result_id = %s", k, k, k, expOwner, k, resOwner)
		}
	}
	for _, k := range sortedMaskKeys(c.expGradeMaskChunks) {
		if !strings.Contains(condSQL, fmt.Sprintf("sg_%d.mask", k)) {
			continue
		}
		if c.opts.EvalCaseScope {
			fmt.Fprintf(&b, " left join search_eval_exp_grade_masks_%d sg_%d on true", k, k)
		} else {
			fmt.Fprintf(&b, " left join search_eval_exp_grade_masks_%d sg_%d on sg_%d.experiment_id = %s", k, k, k, expOwner)
		}
	}
	for _, k := range sortedMaskKeys(c.resGradeMaskChunks) {
		if resOwner == "" || !strings.Contains(condSQL, fmt.Sprintf("rg_%d.mask", k)) {
			continue
		}
		if c.opts.EvalCaseScope {
			fmt.Fprintf(&b, " left join search_eval_res_grade_masks_%d rg_%d on rg_%d.result_id = %s", k, k, k, resOwner)
		} else {
			fmt.Fprintf(&b, " left join search_eval_res_grade_masks_%d rg_%d on rg_%d.experiment_id = %s and rg_%d.result_id = %s", k, k, k, expOwner, k, resOwner)
		}
	}
	return b.String()
}

func (c *textPlanCompiler) activeMaskChunks() []int {
	merged := map[int]bool{}
	for _, m := range []map[int]bool{
		c.expMaskChunks,
		c.caseMaskChunks,
		c.resMaskChunks,
		c.expGradeMaskChunks,
		c.resGradeMaskChunks,
	} {
		for k, v := range m {
			if v {
				merged[k] = true
			}
		}
	}
	return sortedMaskKeys(merged)
}

func (c *textPlanCompiler) emitExperimentGradeCTEs() {
	chunks := c.activeMaskChunks()
	if c.signal != "experiment" || len(chunks) == 0 {
		return
	}
	if c.opts.EvalCaseScope {
		casesTable := c.caseScope.CasesTable
		resultsTable := c.caseScope.ResultsTable
		gradesTable := c.caseScope.GradesTable
		for _, chunk := range chunks {
			sp := c.specParam(chunk)
			if c.expMaskChunks[chunk] {
				c.ctes = append(c.ctes, fmt.Sprintf(
					"search_eval_exp_masks_%d as materialized (select %s as mask from exp_header e)",
					chunk, evalExpMaskExpr(sp, "e")))
			}
			if c.caseMaskChunks[chunk] {
				c.ctes = append(c.ctes, fmt.Sprintf(
					"search_eval_case_masks_%d as materialized (select c.id as case_id, %s as mask from %s c)",
					chunk, evalCaseMaskExpr(sp, "c"), casesTable))
			}
			if c.resMaskChunks[chunk] {
				c.ctes = append(c.ctes, fmt.Sprintf(
					"search_eval_res_masks_%d as materialized (select r.id as result_id, %s as mask from %s r where r.case_id in (select id from %s))",
					chunk, evalResultMaskExpr(sp, "r"), resultsTable, casesTable))
			}
			if c.expGradeMaskChunks[chunk] {
				c.ctes = append(c.ctes, fmt.Sprintf(
					"search_eval_exp_grade_masks_%d as materialized (select bit_or(%s) as mask from %s g where g.target_kind = 'experiment')",
					chunk, evalGradeMaskExpr(sp, "g"), gradesTable))
			}
			if c.resGradeMaskChunks[chunk] {
				c.ctes = append(c.ctes, fmt.Sprintf(
					"search_eval_res_grade_masks_%d as materialized (select g.result_id, bit_or(%s) as mask from %s g where g.target_kind <> 'experiment' group by g.result_id)",
					chunk, evalGradeMaskExpr(sp, "g"), gradesTable))
			}
		}
		return
	}
	expWhereSQL := func(col string) string {
		if c.opts.TargetExperimentExpr != "" {
			return " where " + col + " = " + c.opts.TargetExperimentExpr
		}
		if c.opts.TargetExperimentListExpr != "" {
			return " where " + col + " in " + c.opts.TargetExperimentListExpr
		}
		return ""
	}
	expAndSQL := ""
	if c.opts.TargetExperimentExpr != "" {
		expAndSQL = " and g.experiment_id = " + c.opts.TargetExperimentExpr
	} else if c.opts.TargetExperimentListExpr != "" {
		expAndSQL = " and g.experiment_id in " + c.opts.TargetExperimentListExpr
	}
	for _, chunk := range chunks {
		sp := c.specParam(chunk)
		if c.expMaskChunks[chunk] {
			c.ctes = append(c.ctes, fmt.Sprintf(
				"search_eval_exp_masks_%d as materialized (select e.id as experiment_id, %s as mask from eval_experiments e%s)",
				chunk, evalExpMaskExpr(sp, "e"), expWhereSQL("e.id")))
		}
		if c.caseMaskChunks[chunk] {
			c.ctes = append(c.ctes, fmt.Sprintf(
				"search_eval_case_masks_%d as materialized (select c.experiment_id, c.id as case_id, %s as mask from eval_cases c%s)",
				chunk, evalCaseMaskExpr(sp, "c"), expWhereSQL("c.experiment_id")))
		}
		if c.resMaskChunks[chunk] {
			c.ctes = append(c.ctes, fmt.Sprintf(
				"search_eval_res_masks_%d as materialized (select r.experiment_id, r.id as result_id, %s as mask from eval_results r%s)",
				chunk, evalResultMaskExpr(sp, "r"), expWhereSQL("r.experiment_id")))
		}
		if c.expGradeMaskChunks[chunk] {
			c.ctes = append(c.ctes, fmt.Sprintf(
				"search_eval_exp_grade_masks_%d as materialized (select g.experiment_id, bit_or(%s) as mask from eval_grades g where g.target_kind = 'experiment'%s group by g.experiment_id)",
				chunk, evalGradeMaskExpr(sp, "g"), expAndSQL))
		}
		if c.resGradeMaskChunks[chunk] {
			c.ctes = append(c.ctes, fmt.Sprintf(
				"search_eval_res_grade_masks_%d as materialized (select g.experiment_id, g.result_id, bit_or(%s) as mask from eval_grades g where g.target_kind <> 'experiment'%s group by g.experiment_id, g.result_id)",
				chunk, evalGradeMaskExpr(sp, "g"), expAndSQL))
		}
	}
}

func (c *textPlanCompiler) evalRoleCanSatisfy(b compiledBranch, role string, independentOwners bool) bool {
	if b.isConstFalse {
		return false
	}
	if b.isConstTrue {
		return !independentOwners || role == "experiment" || (c.opts.EvalCaseScope && role == "case")
	}
	if len(b.children) == 0 {
		if b.hasText {
			if independentOwners && b.negated {
				return role == "experiment" || (c.opts.EvalCaseScope && role == "case")
			}
			return true
		}
		if b.kind == condRootExact {
			return !independentOwners || role == "experiment" || (c.opts.EvalCaseScope && role == "case")
		}
		if b.kind == condEvalUnscopedDoc {
			return c.evalUnscopedSatisfiable(b.query, role, independentOwners)
		}
		if independentOwners {
			switch role {
			case "grade":
				return b.kind == condEvalGrade
			case "case":
				return b.kind == condEvalCase
			case "result":
				return b.kind == condEvalResult
			case "step":
				return b.kind == condEvalStep
			default:
				return false
			}
		}
		switch role {
		case "experiment":
			return b.kind == condEvalGrade
		case "grade":
			return b.kind == condEvalGrade
		case "case":
			return b.kind == condEvalCase || b.kind == condEvalGrade
		case "result":
			return b.kind == condEvalCase || b.kind == condEvalResult || b.kind == condEvalGrade
		case "step":
			return b.kind == condEvalCase || b.kind == condEvalResult || b.kind == condEvalGrade || b.kind == condEvalStep
		default:
			return true
		}
	}
	if b.negated {
		return !independentOwners || role == "experiment" || (c.opts.EvalCaseScope && role == "case")
	}
	if b.op == "AND" {
		for _, ch := range b.children {
			if !c.evalRoleCanSatisfy(ch, role, independentOwners) {
				return false
			}
		}
		return true
	}
	for _, ch := range b.children {
		if c.evalRoleCanSatisfy(ch, role, independentOwners) {
			return true
		}
	}
	return false
}

func evalStepFieldUsesPayload(q *search.Query) bool {
	if q == nil || q.Field == nil {
		return false
	}
	if path := q.Field.UnscopedPath(); len(path) > 0 {
		root, ok := path[0].(string)
		return ok && (root == "input" || root == "output" || root == "extras")
	}
	ref, err := q.Field.Reference("experiment")
	if err != nil || ref.Owner != "step" || len(ref.Path) == 0 {
		return false
	}
	root, ok := ref.Path[0].(string)
	return ok && (root == "input" || root == "output" || root == "extras")
}

func evalOwnersForDocRoot(root string) []string {
	switch root {
	case "config":
		return []string{"experiment"}
	case "metadata":
		return []string{"experiment", "case"}
	case "input":
		return []string{"case", "step"}
	case "target":
		return []string{"case"}
	case "output":
		return []string{"result", "step"}
	case "extras":
		return []string{"result", "grade", "step"}
	default:
		return nil
	}
}

func (c *textPlanCompiler) evalUnscopedOwnersForRole(owners []string, role string, independentOwners bool, stepMode StepVerifyMode) []string {
	var allowed []string
	for _, own := range owners {
		if independentOwners {
			switch role {
			case "experiment":
				if own == "experiment" {
					allowed = append(allowed, own)
				}
			case "grade":
				if own == "grade" {
					allowed = append(allowed, own)
				}
			case "case":
				if own == "case" || (c.opts.EvalCaseScope && own == "experiment") {
					allowed = append(allowed, own)
				}
			case "result":
				if own == "result" {
					allowed = append(allowed, own)
				}
			case "step":
				if own == "step" && stepMode != StepVerifyScalarOnly {
					allowed = append(allowed, own)
				}
			}
			continue
		}
		switch role {
		case "experiment":
			if own == "experiment" || own == "grade" {
				allowed = append(allowed, own)
			}
		case "grade":
			if own == "grade" {
				allowed = append(allowed, own)
			}
		case "case":
			if own == "experiment" || own == "case" || own == "grade" {
				allowed = append(allowed, own)
			}
		case "result":
			if own == "experiment" || own == "case" || own == "result" || own == "grade" {
				allowed = append(allowed, own)
			}
		case "step":
			if own == "experiment" || own == "case" || own == "result" || own == "grade" || (own == "step" && stepMode != StepVerifyScalarOnly) {
				allowed = append(allowed, own)
			}
		}
	}
	return allowed
}

func (c *textPlanCompiler) evalUnscopedSatisfiable(q *search.Query, role string, independentOwners bool) bool {
	if q == nil || q.Field == nil {
		return false
	}
	path := q.Field.UnscopedPath()
	if len(path) < 2 {
		return false
	}
	root, ok := path[0].(string)
	if !ok {
		return false
	}
	owners := evalOwnersForDocRoot(root)
	if len(owners) == 0 {
		return !independentOwners || role == "experiment" || (c.opts.EvalCaseScope && role == "case")
	}
	stepMode := c.effectiveStepVerifyMode(independentOwners)
	return len(c.evalUnscopedOwnersForRole(owners, role, independentOwners, stepMode)) > 0
}

func (c *textPlanCompiler) evalEvalUnscopedNative(q *search.Query, role string, independentOwners bool, stepMode StepVerifyMode) (string, error) {
	path := q.Field.UnscopedPath()
	root, ok := path[0].(string)
	if !ok || len(path) < 2 {
		return "", fmt.Errorf("unscoped field must address a document value: %w", search.ErrInvalidQuery)
	}
	owners := evalOwnersForDocRoot(root)
	if len(owners) == 0 {
		exprs, err := c.mapper(q.Field, q, c.params)
		if err != nil {
			return "", err
		}
		conds := make([]string, 0, len(exprs))
		for _, e := range exprs {
			e.Correlation = ""
			cond, err := search.BuildOperatorCondition(e, q, c.params)
			if err != nil {
				return "", err
			}
			conds = append(conds, cond)
		}
		if len(conds) == 0 {
			return "false", nil
		}
		if len(conds) == 1 {
			return conds[0], nil
		}
		return "(" + strings.Join(conds, " or ") + ")", nil
	}
	active := c.evalUnscopedOwnersForRole(owners, role, independentOwners, stepMode)
	if len(active) == 0 {
		return "false", nil
	}
	expRef := c.expRefSQL()
	var conds []string
	for _, owner := range active {
		fCopy := search.FieldDefinition{Owner: owner, Path: path, Type: q.Field.Type}
		exprs, err := c.mapper(&fCopy, q, c.params)
		if err != nil {
			return "", err
		}
		for _, e := range exprs {
			e.Correlation = ""
			cond, err := search.BuildOperatorCondition(e, q, c.params)
			if err != nil {
				return "", err
			}
			if owner == "grade" && role != "grade" {
				if c.opts.EvalCaseScope {
					switch role {
					case "experiment", "case":
						cond = "exists (select 1 from " + c.caseScope.GradesTable + " g where g.target_kind = 'experiment' and (" + cond + ") limit 1)"
					default:
						cond = "exists (select 1 from " + c.caseScope.GradesTable + " g where (g.target_kind = 'experiment' or g.result_id = r.id) and (" + cond + ") limit 1)"
					}
				} else {
					switch role {
					case "experiment", "case":
						cond = "exists (select 1 from eval_grades g where g.experiment_id = " + expRef + " and g.target_kind = 'experiment' and (" + cond + ") limit 1)"
					default:
						cond = "exists (select 1 from eval_grades g where g.experiment_id = " + expRef + " and (g.target_kind = 'experiment' or g.result_id = r.id) and (" + cond + ") limit 1)"
					}
				}
			}
			conds = append(conds, cond)
		}
	}
	if len(conds) == 0 {
		return "false", nil
	}
	if len(conds) == 1 {
		return conds[0], nil
	}
	return "(" + strings.Join(conds, " or ") + ")", nil
}

func stepBranchNeedsPayload(b compiledBranch) bool {
	if b.isConstTrue || b.isConstFalse {
		return false
	}
	if len(b.children) > 0 {
		for _, ch := range b.children {
			if stepBranchNeedsPayload(ch) {
				return true
			}
		}
		return false
	}
	if b.hasText {
		return true
	}
	return evalStepFieldUsesPayload(b.query)
}

func (c *textPlanCompiler) effectiveStepVerifyMode(independentOwners bool) StepVerifyMode {
	if c.opts.StepVerifyMode == StepVerifyScalarOnly {
		return StepVerifyScalarOnly
	}
	if !independentOwners {
		return StepVerifyFull
	}
	return c.opts.StepVerifyMode
}

func (c *textPlanCompiler) experimentCandidateExistsSQL(b compiledBranch) (string, error) {
	expRef := c.expRefSQL()
	independentOwners := !branchHasAND(b) && !b.negated
	stepMode := c.effectiveStepVerifyMode(independentOwners)

	expOnly := "false"
	gradeOnly := "false"
	caseOnly := "false"
	resOnly := "false"
	var err error

	if stepMode != StepVerifyPayloadOnly {
		expOnly, err = c.evalEvalRoleTree(b, b, "experiment", independentOwners)
		if err != nil {
			return "", err
		}
		if independentOwners {
			gradeOnly, err = c.evalEvalRoleTree(b, b, "grade", true)
			if err != nil {
				return "", err
			}
		}
		caseOnly, err = c.evalEvalRoleTree(b, b, "case", independentOwners)
		if err != nil {
			return "", err
		}
		resOnly, err = c.evalEvalRoleTree(b, b, "result", independentOwners)
		if err != nil {
			return "", err
		}
	}
	stepCond, err := c.evalEvalRoleTree(b, b, "step", independentOwners)
	if err != nil {
		return "", err
	}

	batchList := ""
	if c.opts.TargetExperimentExpr == "" && c.opts.TargetExperimentListExpr != "" {
		batchList = c.opts.TargetExperimentListExpr
	}

	var branches []string
	if expOnly != "false" {
		branches = append(branches, expOnly)
	}
	if gradeOnly != "false" {
		if independentOwners && batchList != "" {
			branches = append(branches, "e.id in (select g.experiment_id from eval_grades g where g.experiment_id in "+batchList+" and ("+gradeOnly+"))")
		} else {
			branches = append(branches, "exists (select 1 from eval_grades g where g.experiment_id = "+expRef+" and ("+gradeOnly+") limit 1)")
		}
	}
	if caseOnly != "false" {
		if independentOwners && batchList != "" {
			branches = append(branches, "e.id in (select c.experiment_id from eval_cases c where c.experiment_id in "+batchList+" and ("+caseOnly+"))")
		} else if independentOwners {
			branches = append(branches, "exists (select 1 from eval_cases c where c.experiment_id = "+expRef+" and ("+caseOnly+") limit 1)")
		} else if c.opts.TargetExperimentExpr != "" {
			caseJoins := c.verifyMaskLeftJoinsSQL(caseOnly, "e.id", "c.id", "")
			branches = append(branches, "exists (select 1 from eval_experiments e join eval_cases c on c.experiment_id = e.id"+caseJoins+" where e.id = "+expRef+" and ("+caseOnly+") limit 1)")
		} else {
			caseJoins := c.verifyMaskLeftJoinsSQL(caseOnly, "c.experiment_id", "c.id", "")
			branches = append(branches, "exists (select 1 from eval_cases c"+caseJoins+" where c.experiment_id = "+expRef+" and ("+caseOnly+") limit 1)")
		}
	}
	if resOnly != "false" {
		if independentOwners && batchList != "" {
			branches = append(branches, "e.id in (select r.experiment_id from eval_results r where r.experiment_id in "+batchList+" and ("+resOnly+"))")
		} else if independentOwners {
			branches = append(branches, "exists (select 1 from eval_results r where r.experiment_id = "+expRef+" and ("+resOnly+") limit 1)")
		} else if c.opts.TargetExperimentExpr != "" {
			resJoins := c.verifyMaskLeftJoinsSQL(resOnly, "e.id", "r.case_id", "r.id")
			branches = append(branches, "exists (select 1 from eval_experiments e join eval_results r on r.experiment_id = e.id join eval_cases c on c.experiment_id = e.id and c.id = r.case_id"+resJoins+" where e.id = "+expRef+" and ("+resOnly+") limit 1)")
		} else {
			resJoins := c.verifyMaskLeftJoinsSQL(resOnly, "r.experiment_id", "r.case_id", "r.id")
			branches = append(branches, "exists (select 1 from eval_results r join eval_cases c on c.experiment_id = r.experiment_id and c.id = r.case_id"+resJoins+" where r.experiment_id = "+expRef+" and ("+resOnly+") limit 1)")
		}
	}
	if stepCond != "false" {
		stepTable := "eval_steps"
		if stepMode == StepVerifyPayloadOnly {
			stepTable = "eval_step_payloads"
		} else if stepMode == StepVerifyScalarOnly || !stepBranchNeedsPayload(b) {
			stepTable = "eval_step_rows"
		}
		if independentOwners {
			branches = append(branches, "exists (select 1 from "+stepTable+" st where st.experiment_id = "+expRef+" and ("+stepCond+") limit 1)")
		} else if c.opts.TargetExperimentExpr != "" {
			stepJoins := c.verifyMaskLeftJoinsSQL(stepCond, "e.id", "r.case_id", "r.id")
			branches = append(branches, "exists (select 1 from eval_experiments e join "+stepTable+" st on st.experiment_id = e.id join eval_results r on r.experiment_id = e.id and r.id = st.result_id join eval_cases c on c.experiment_id = e.id and c.id = r.case_id"+stepJoins+" where e.id = "+expRef+" and ("+stepCond+") limit 1)")
		} else {
			stepJoins := c.verifyMaskLeftJoinsSQL(stepCond, "st.experiment_id", "r.case_id", "r.id")
			branches = append(branches, "exists (select 1 from "+stepTable+" st join eval_results r on r.experiment_id = st.experiment_id and r.id = st.result_id join eval_cases c on c.experiment_id = st.experiment_id and c.id = r.case_id"+stepJoins+" where st.experiment_id = "+expRef+" and ("+stepCond+") limit 1)")
		}
	}
	if len(branches) == 0 {
		return "false", nil
	}
	return "(" + strings.Join(branches, " or ") + ")", nil
}

func isPureGradeBranch(b compiledBranch) bool {
	if b.isConstFalse || b.isConstTrue || b.hasText || b.negated {
		return false
	}
	if len(b.children) == 0 {
		return b.kind == condEvalGrade
	}
	if b.op != "AND" && b.op != "OR" {
		return false
	}
	for _, ch := range b.children {
		if !isPureGradeBranch(ch) {
			return false
		}
	}
	return true
}

func (c *textPlanCompiler) evalCaseCandidateExistsSQL(b compiledBranch) (string, error) {
	if c.opts.StepVerifyMode == StepVerifyPayloadOnly && !branchHasAND(b) && !b.negated {
		stepCond, err := c.evalEvalRoleTree(b, b, "step", true)
		if err != nil {
			return "", err
		}
		return stepCond, nil
	}
	if b.negated {
		pos := b
		pos.negated = false
		hit, err := c.evalCaseCandidateExistsSQL(pos)
		if err != nil {
			return "", err
		}
		return "not " + hit, nil
	}
	independentOwners := !branchHasAND(b) && !b.negated
	stepMode := c.effectiveStepVerifyMode(independentOwners)

	caseOnly, err := c.evalEvalRoleTree(b, b, "case", independentOwners)
	if err != nil {
		return "", err
	}
	gradeOnly := "false"
	if independentOwners {
		gradeOnly, err = c.evalEvalRoleTree(b, b, "grade", true)
		if err != nil {
			return "", err
		}
	}
	resOnly, err := c.evalEvalRoleTree(b, b, "result", independentOwners)
	if err != nil {
		return "", err
	}
	stepCond, err := c.evalEvalRoleTree(b, b, "step", independentOwners)
	if err != nil {
		return "", err
	}

	var branches []string
	if caseOnly != "false" {
		if independentOwners {
			branches = append(branches, caseOnly)
		} else {
			caseJoins := c.verifyMaskLeftJoinsSQL(caseOnly, "", "c.id", "")
			if caseJoins != "" {
				branches = append(branches, "c.id in (select c.id from "+c.caseScope.CasesTable+" c cross join exp_header e"+caseJoins+" where ("+caseOnly+"))")
			} else {
				branches = append(branches, caseOnly)
			}
		}
	}
	if gradeOnly != "false" {
		branches = append(branches,
			"exists (select 1 from "+c.caseScope.GradesTable+" g where g.target_kind = 'experiment' and ("+gradeOnly+") limit 1)",
			"c.id in (select g.case_id from "+c.caseScope.GradesTable+" g where g.target_kind <> 'experiment' and g.case_id is not null and ("+gradeOnly+"))",
		)
	}
	if resOnly != "false" {
		if independentOwners {
			branches = append(branches, "c.id in (select r.case_id from "+c.caseScope.ResultsTable+" r where r.case_id is not null and ("+resOnly+"))")
		} else {
			resJoins := c.verifyMaskLeftJoinsSQL(resOnly, "", "c.id", "r.id")
			branches = append(branches, "c.id in (select r.case_id from "+c.caseScope.ResultsTable+" r join "+c.caseScope.CasesTable+" c on c.id = r.case_id cross join exp_header e"+resJoins+" where r.case_id is not null and ("+resOnly+"))")
		}
	}
	if stepCond != "false" {
		stepTable := "eval_steps"
		if stepMode == StepVerifyScalarOnly || !stepBranchNeedsPayload(b) {
			stepTable = "eval_step_rows"
		}
		if independentOwners {
			branches = append(branches, "c.id in (select st.case_id from "+stepTable+" st where st.experiment_id = "+c.caseScope.RunIDParam+" and st.case_id is not null and ("+stepCond+"))")
		} else {
			stepJoins := c.verifyMaskLeftJoinsSQL(stepCond, "", "c.id", "r.id")
			branches = append(branches, "c.id in (select r.case_id from "+stepTable+" st join "+c.caseScope.ResultsTable+" r on r.id = st.result_id join "+c.caseScope.CasesTable+" c on c.id = r.case_id cross join exp_header e"+stepJoins+" where st.experiment_id = "+c.caseScope.RunIDParam+" and r.case_id is not null and ("+stepCond+"))")
		}
	}
	if len(branches) == 0 {
		return "false", nil
	}
	return "(" + strings.Join(branches, " or ") + ")", nil
}

func (c *textPlanCompiler) evalEvalRoleTree(b, scopeRoot compiledBranch, role string, independentOwners bool) (string, error) {
	if b.isConstTrue {
		return "true", nil
	}
	if b.isConstFalse || !c.evalRoleCanSatisfy(b, role, independentOwners) {
		return "false", nil
	}
	if len(b.children) > 0 {
		if b.negated {
			pos := b
			pos.negated = false
			var hit string
			var err error
			if c.opts.EvalCaseScope {
				hit, err = c.evalCaseCandidateExistsSQL(pos)
			} else {
				hit, err = c.experimentCandidateExistsSQL(pos)
			}
			if err != nil {
				return "", err
			}
			return "not " + hit, nil
		}
		joiner := " and "
		if b.op == "OR" {
			joiner = " or "
		}
		var parts []string
		var gradeParts []string
		for _, ch := range b.children {
			if b.op == "AND" && c.signal == "experiment" && isPureGradeBranch(ch) {
				gp, err := c.evalEvalRoleTree(ch, scopeRoot, "grade", independentOwners)
				if err != nil {
					return "", err
				}
				if gp == "false" {
					return "false", nil
				}
				if gp != "true" {
					gradeParts = append(gradeParts, gp)
				}
				continue
			}
			p, err := c.evalEvalRoleTree(ch, scopeRoot, role, independentOwners)
			if err != nil {
				return "", err
			}
			if b.op == "AND" && p == "false" {
				return "false", nil
			}
			if b.op == "AND" && p == "true" {
				continue
			}
			if b.op == "OR" && p == "true" {
				return "true", nil
			}
			if b.op == "OR" && p == "false" {
				continue
			}
			parts = append(parts, p)
		}
		if len(gradeParts) > 0 {
			gExpr := gradeParts[0]
			if len(gradeParts) > 1 {
				gExpr = "(" + strings.Join(gradeParts, " and ") + ")"
			}
			if c.opts.EvalCaseScope {
				switch role {
				case "grade":
					parts = append(parts, gExpr)
				case "experiment", "case":
					parts = append(parts, "exists (select 1 from "+c.caseScope.GradesTable+" g where g.target_kind = 'experiment' and ("+gExpr+") limit 1)")
				default:
					parts = append(parts, "exists (select 1 from "+c.caseScope.GradesTable+" g where (g.target_kind = 'experiment' or g.result_id = r.id) and ("+gExpr+") limit 1)")
				}
			} else {
				expRef := c.expRefSQL()
				switch role {
				case "grade":
					parts = append(parts, gExpr)
				case "experiment", "case":
					parts = append(parts, "exists (select 1 from eval_grades g where g.experiment_id = "+expRef+" and g.target_kind = 'experiment' and ("+gExpr+") limit 1)")
				default:
					parts = append(parts, "exists (select 1 from eval_grades g where g.experiment_id = "+expRef+" and (g.target_kind = 'experiment' or g.result_id = r.id) and ("+gExpr+") limit 1)")
				}
			}
		}
		if len(parts) == 0 {
			if b.op == "AND" {
				return "true", nil
			}
			return "false", nil
		}
		if len(parts) == 1 {
			return parts[0], nil
		}
		return "(" + strings.Join(parts, joiner) + ")", nil
	}

	if b.hasText {
		if b.negated {
			if !b.isPhrase && !c.opts.EvalCaseScope {
				return b.prefilterSQL, nil
			}
			pos := compiledBranch{
				hasText: true, term: b.term, isPhrase: b.isPhrase, words: b.words, rawName: b.rawName,
			}
			var hit string
			var err error
			if c.opts.EvalCaseScope {
				hit, err = c.evalCaseCandidateExistsSQL(pos)
			} else {
				hit, err = c.experimentCandidateExistsSQL(pos)
			}
			if err != nil {
				return "", err
			}
			return "not " + hit, nil
		}
		bitLit := fmt.Sprintf("%d::ubigint", b.term.bit)
		sp := c.specParam(b.term.chunk)
		stepMode := c.effectiveStepVerifyMode(independentOwners)
		if independentOwners {
			var maskExpr string
			switch role {
			case "experiment":
				maskExpr = evalExpMaskExpr(sp, "e")
			case "grade":
				maskExpr = evalGradeMaskExpr(sp, "g")
			case "case":
				if c.opts.EvalCaseScope {
					maskExpr = "(" + c.evalExpMaskCTERef(b.term.chunk, false) + " | " + evalCaseMaskExpr(sp, "c") + ")"
				} else {
					maskExpr = evalCaseMaskExpr(sp, "c")
				}
			case "result":
				maskExpr = evalResultMaskExpr(sp, "r")
			case "step":
				switch stepMode {
				case StepVerifyScalarOnly:
					maskExpr = evalStepScalarMaskExpr(sp, "st")
				case StepVerifyPayloadOnly:
					maskExpr = evalStepPayloadMaskExpr(sp, "st")
				default:
					maskExpr = evalStepMaskExpr(sp, "st", "st")
				}
			}
			return "(" + maskExpr + " & " + bitLit + ") <> 0::ubigint", nil
		}
		expMask := evalExpMaskExpr(sp, "e")
		if role != "experiment" {
			expMask = c.evalExpMaskCTERef(b.term.chunk, true)
		}
		joinedSummary := role == "case" || role == "result" || role == "step"
		ancestorMask := "(" + expMask + " | " + c.evalSummaryGradesMaskExpr(b.term.chunk, joinedSummary) + ")"
		switch role {
		case "case":
			maskExpr := "(" + ancestorMask + " | " + c.evalCaseMaskCTERef(b.term.chunk, true) + ")"
			return "(" + maskExpr + " & " + bitLit + ") <> 0::ubigint", nil
		case "result":
			maskExpr := "(" + ancestorMask + " | " + c.evalCaseMaskCTERef(b.term.chunk, true) + " | " + c.evalResultMaskCTERef(b.term.chunk, true) + " | " + c.evalResultGradesMaskExpr(b.term.chunk, true) + ")"
			return "(" + maskExpr + " & " + bitLit + ") <> 0::ubigint", nil
		case "step":
			ancestorMask = "(" + ancestorMask + " | " + c.evalCaseMaskCTERef(b.term.chunk, true) + " | " + c.evalResultMaskCTERef(b.term.chunk, true) + " | " + c.evalResultGradesMaskExpr(b.term.chunk, true) + ")"
			stepMask := evalStepMaskExpr(sp, "st", "st")
			if stepMode == StepVerifyScalarOnly {
				stepMask = evalStepScalarMaskExpr(sp, "st")
			}
			return "((" + ancestorMask + " & " + bitLit + ") <> 0::ubigint or (" + stepMask + " & " + bitLit + ") <> 0::ubigint)", nil
		default:
			return "(" + ancestorMask + " & " + bitLit + ") <> 0::ubigint", nil
		}
	}

	expRef := c.expRefSQL()
	stepMode := c.effectiveStepVerifyMode(independentOwners)
	switch b.kind {
	case condRootExact:
		return b.rootExactSQL, nil
	case condEvalUnscopedDoc:
		return c.evalEvalUnscopedNative(b.query, role, independentOwners, stepMode)
	case condEvalCase:
		if role == "case" || role == "result" || role == "step" {
			return b.rootExactSQL, nil
		}
		return "false", nil
	case condEvalResult:
		if role == "result" || role == "step" {
			return b.rootExactSQL, nil
		}
		return "false", nil
	case condEvalStep:
		if role == "step" {
			usesPayload := evalStepFieldUsesPayload(b.query)
			if stepMode == StepVerifyScalarOnly && usesPayload {
				return "false", nil
			}
			if stepMode == StepVerifyPayloadOnly && !usesPayload {
				return "false", nil
			}
			return b.rootExactSQL, nil
		}
		return "false", nil
	case condEvalGrade:
		if c.opts.EvalCaseScope {
			switch role {
			case "grade":
				return b.rootExactSQL, nil
			case "experiment", "case":
				return "exists (select 1 from " + c.caseScope.GradesTable + " g where g.target_kind = 'experiment' and (" + b.rootExactSQL + ") limit 1)", nil
			default:
				return "exists (select 1 from " + c.caseScope.GradesTable + " g where (g.target_kind = 'experiment' or g.result_id = r.id) and (" + b.rootExactSQL + ") limit 1)", nil
			}
		}
		switch role {
		case "grade":
			return b.rootExactSQL, nil
		case "experiment", "case":
			return "exists (select 1 from eval_grades g where g.experiment_id = " + expRef + " and g.target_kind = 'experiment' and (" + b.rootExactSQL + ") limit 1)", nil
		default:
			return "exists (select 1 from eval_grades g where g.experiment_id = " + expRef + " and (g.target_kind = 'experiment' or g.result_id = r.id) and (" + b.rootExactSQL + ") limit 1)", nil
		}
	default:
		return b.prefilterSQL, nil
	}
}

func variantPartsSQL(col string) string {
	return "(case when " + col + " is null or variant_type(" + col + ") = 'VARIANT_NULL' or (variant_type(" + col + ") = 'OBJECT' and len(variant_keys(" + col + ")) = 0)" +
		" then null::struct(metadata blob, value blob)" +
		" else variant_to_parquet_variant(variant_normalize(" + col + "))::struct(metadata blob, value blob) end)"
}

func evalRootNullTextSQL(col string) string {
	return "case when variant_type(" + col + ") = 'VARIANT_NULL' then 'null' end"
}

func evalFloatTextSQL(col string) string {
	return "case when " + col + " is not null then otel_go_float_text(" + col + ") end"
}

func spanSelfMaskExpr(specParam string) string {
	return "otel_token_mask(" + specParam + ", concat_ws(' '," +
		" trace_id_wire(s.trace_id)," +
		" span_id_wire(s.span_id)," +
		" case when s.parent_span_id is not null then span_id_wire(s.parent_span_id) end," +
		" s.name, s.status_message, s.trace_state," +
		" case s.kind when 0 then 'Unspecified' when 1 then 'Internal' when 2 then 'Server' when 3 then 'Client' when 4 then 'Producer' when 5 then 'Consumer' else 'Unknown (' || s.kind::varchar || ')' end," +
		" case s.status_code when 0 then 'Unset' when 1 then 'Ok' when 2 then 'Error' else 'Unknown (' || s.status_code::varchar || ')' end" +
		"), " + variantPartsSQL("s.attributes") + ")"
}

func spanEventMaskExpr(specParam, alias string) string {
	return "otel_token_mask(" + specParam + ", coalesce(" + alias + ".name, ''), " + variantPartsSQL(alias+".attributes") + ")"
}

func spanLinkMaskExpr(specParam, alias string) string {
	return "otel_token_mask(" + specParam + ", concat_ws(' '," +
		" case when " + alias + ".linked_trace_id is not null then trace_id_wire(" + alias + ".linked_trace_id) end," +
		" case when " + alias + ".linked_span_id is not null then span_id_wire(" + alias + ".linked_span_id) end," +
		" " + alias + ".trace_state" +
		"), " + variantPartsSQL(alias+".attributes") + ")"
}

func spanNativeResMaskExpr(specParam string) string {
	return "otel_token_mask(" + specParam + ", coalesce(s.resource.schema_url, ''), " + variantPartsSQL("s.resource.attributes") + ")"
}

func spanNativeScopeMaskExpr(specParam string) string {
	return "otel_token_mask(" + specParam + ", concat_ws(' ', s.scope.name, s.scope.version, s.scope.schema_url), " + variantPartsSQL("s.scope.attributes") + ")"
}

func metricRecordMaskExpr(specParam, mr string) string {
	return "otel_token_mask(" + specParam + ", concat_ws(' ', " + mr + ".name, " + mr + ".description, " + mr + ".unit), " + variantPartsSQL(mr+".metadata") + ")"
}

func metricDatapointMaskExpr(specParam, d string) string {
	return "otel_token_mask(" + specParam + ", '', " + variantPartsSQL(d+".attributes") + ")"
}

func metricExemplarMaskExpr(specParam, e string) string {
	return "otel_token_mask(" + specParam + ", '', " + variantPartsSQL(e+".attributes") + ")"
}

func evalExpMaskExpr(specParam, e string) string {
	return "otel_token_mask(" + specParam + ", concat_ws(' '," +
		" " + e + ".evaluation, " + e + ".name, " + e + ".source, " + e + ".source_eval_id, " + e + ".source_path, " + e + ".model, " + e + ".agent, " + e + ".prompt_variant," +
		" " + e + ".observed_timestamp::varchar, " + e + ".start_time::varchar, " + e + ".end_time::varchar, " + e + ".duration::varchar," +
		" " + e + ".input_tokens::varchar, " + e + ".output_tokens::varchar, " + e + ".total_tokens::varchar, " + evalFloatTextSQL(e+".cost") + ", " + e + ".cost_currency," +
		" " + e + ".trace_id::varchar, " + e + ".span_id::varchar," +
		" " + evalRootNullTextSQL(e+".config") + ", " + evalRootNullTextSQL(e+".metadata") +
		"), " + variantPartsSQL(e+".config") + ", " + variantPartsSQL(e+".metadata") + ")"
}

func evalCaseMaskExpr(specParam, c string) string {
	return "otel_token_mask(" + specParam + ", concat_ws(' '," +
		" " + c + ".source_case_id, " + c + ".ordinal::varchar, " + c + ".name," +
		" " + evalRootNullTextSQL(c+".input") + ", " + evalRootNullTextSQL(c+".target") + ", " + evalRootNullTextSQL(c+".metadata") +
		"), " + variantPartsSQL(c+".input") + ", " + variantPartsSQL(c+".target") + ", " + variantPartsSQL(c+".metadata") + ")"
}

func evalResultMaskExpr(specParam, r string) string {
	return "otel_token_mask(" + specParam + ", concat_ws(' '," +
		" " + r + ".case_id::varchar, " + r + ".source_result_id, " + r + ".repeat_index::varchar, " + r + ".ordinal::varchar, " + r + ".status, " + r + ".error_message," +
		" " + r + ".observed_timestamp::varchar, " + r + ".start_time::varchar, " + r + ".end_time::varchar, " + r + ".duration::varchar," +
		" " + r + ".input_tokens::varchar, " + r + ".output_tokens::varchar, " + r + ".total_tokens::varchar, " + evalFloatTextSQL(r+".cost") + ", " + r + ".cost_currency," +
		" " + r + ".trace_id::varchar, " + r + ".span_id::varchar," +
		" " + evalRootNullTextSQL(r+".output") + ", " + evalRootNullTextSQL(r+".extras") +
		"), " + variantPartsSQL(r+".output") + ", " + variantPartsSQL(r+".extras") + ")"
}

func evalGradeMaskExpr(specParam, g string) string {
	return "otel_token_mask(" + specParam + ", concat_ws(' '," +
		" " + g + ".source_grade_id, " + g + ".name, " + g + ".grader, " + g + ".passed::varchar, " + evalFloatTextSQL(g+".score") + ", " + g + ".explanation," +
		" " + g + ".trace_id::varchar, " + g + ".span_id::varchar, " + g + ".observed_timestamp::varchar," +
		" " + evalRootNullTextSQL(g+".extras") +
		"), " + variantPartsSQL(g+".extras") + ")"
}

func evalStepScalarMaskExpr(specParam, st string) string {
	return "otel_token_mask(" + specParam + ", concat_ws(' '," +
		" " + st + ".source_step_id, " + st + ".ordinal::varchar, " + st + ".kind, " + st + ".name, " + st + ".status, " + st + ".error_message," +
		" " + st + ".observed_timestamp::varchar, " + st + ".start_time::varchar, " + st + ".end_time::varchar, " + st + ".duration::varchar," +
		" " + st + ".input_tokens::varchar, " + st + ".output_tokens::varchar, " + st + ".total_tokens::varchar, " + evalFloatTextSQL(st+".cost") + ", " + st + ".cost_currency," +
		" " + st + ".trace_id::varchar, " + st + ".span_id::varchar" +
		"))"
}

func evalStepPayloadMaskExpr(specParam, p string) string {
	return "otel_token_mask(" + specParam + ", concat_ws(' '," +
		" " + evalRootNullTextSQL(p+".input") + ", " + evalRootNullTextSQL(p+".output") + ", " + evalRootNullTextSQL(p+".extras") +
		"), " + variantPartsSQL(p+".input") + ", " + variantPartsSQL(p+".output") + ", " + variantPartsSQL(p+".extras") + ")"
}

func evalStepMaskExpr(specParam, st, p string) string {
	return "otel_token_mask(" + specParam + ", concat_ws(' '," +
		" " + st + ".source_step_id, " + st + ".ordinal::varchar, " + st + ".kind, " + st + ".name, " + st + ".status, " + st + ".error_message," +
		" " + st + ".observed_timestamp::varchar, " + st + ".start_time::varchar, " + st + ".end_time::varchar, " + st + ".duration::varchar," +
		" " + st + ".input_tokens::varchar, " + st + ".output_tokens::varchar, " + st + ".total_tokens::varchar, " + evalFloatTextSQL(st+".cost") + ", " + st + ".cost_currency," +
		" " + st + ".trace_id::varchar, " + st + ".span_id::varchar," +
		" " + evalRootNullTextSQL(p+".input") + ", " + evalRootNullTextSQL(p+".output") + ", " + evalRootNullTextSQL(p+".extras") +
		"), " + variantPartsSQL(p+".input") + ", " + variantPartsSQL(p+".output") + ", " + variantPartsSQL(p+".extras") + ")"
}

// NeedsTraceBatchVerify reports whether span eligibility search invokes per-span
// native verification (where top-K sorted batch verification avoids full-table UDF scans).
func NeedsTraceBatchVerify(node *search.QueryNode) bool {
	if node == nil || !search.HasUntargetedText(node) {
		return false
	}
	return !IsSinglePositiveTextWord(node)
}

// NeedsExperimentVerify reports whether experiment search requires candidate-level
// native verification across child records (quoted phrases, multi-word text, or negated text).
func NeedsExperimentVerify(node *search.QueryNode) bool {
	if node == nil || !search.HasUntargetedText(node) {
		return false
	}
	var walk func(*search.QueryNode) bool
	walk = func(n *search.QueryNode) bool {
		if n == nil {
			return false
		}
		if n.Type == "text" && n.Query != nil {
			words := splitWords(n.Query.Value)
			return IsQuotedTextQuery(n.Query.Value) || len(words) > 1
		}
		if n.Type == "condition" && n.Query != nil && n.Query.Field != nil &&
			n.Query.Field.Owner == "" && n.Query.Field.SearchScope == "global" {
			words := splitWords(n.Query.Value)
			return IsQuotedTextQuery(n.Query.Value) || len(words) > 1
		}
		if n.Type == "group" && n.Group != nil {
			if strings.EqualFold(n.Group.LogicalOperator, "AND") && len(n.Group.Children) > 1 {
				return true
			}
			for i := range n.Group.Children {
				if walk(&n.Group.Children[i]) {
					return true
				}
			}
		}
		return false
	}
	return walk(node)
}

func isNegativeQueryOp(op string) bool {
	switch strings.ToUpper(op) {
	case "!=", "NOT CONTAINS", "NOT LIKE", "NOT REGEXP", "NOT IN", "IS NULL":
		return true
	default:
		return false
	}
}

func queryHasNegation(node *search.QueryNode) bool {
	if node == nil {
		return false
	}
	if node.Type == "group" && node.Group != nil {
		for i := range node.Group.Children {
			if queryHasNegation(&node.Group.Children[i]) {
				return true
			}
		}
		return false
	}
	if node.Query != nil {
		return isNegativeQueryOp(node.Query.FieldOperator)
	}
	return false
}

func queryHasAND(node *search.QueryNode) bool {
	if node == nil {
		return false
	}
	if node.Type == "group" && node.Group != nil {
		if strings.EqualFold(node.Group.LogicalOperator, "AND") && len(node.Group.Children) > 1 {
			return true
		}
		for i := range node.Group.Children {
			if queryHasAND(&node.Group.Children[i]) {
				return true
			}
		}
		return false
	}
	if (node.Type == "text" || (node.Type == "condition" && node.Query != nil && node.Query.Field != nil && node.Query.Field.Owner == "" && node.Query.Field.SearchScope == "global")) && node.Query != nil {
		words := splitWords(node.Query.Value)
		return !IsQuotedTextQuery(node.Query.Value) && len(words) > 1
	}
	return false
}

// QueryStepNeedsPayload reports whether evaluating node may inspect eval_step_payloads.
func QueryStepNeedsPayload(node *search.QueryNode) bool {
	if node == nil {
		return false
	}
	if node.Type == "group" && node.Group != nil {
		for i := range node.Group.Children {
			if QueryStepNeedsPayload(&node.Group.Children[i]) {
				return true
			}
		}
		return false
	}
	if node.Query == nil {
		return false
	}
	if node.Type == "text" || (node.Type == "condition" && node.Query.Field != nil && node.Query.Field.Owner == "" && node.Query.Field.SearchScope == "global") {
		return len(splitWords(node.Query.Value)) > 0
	}
	return evalStepFieldUsesPayload(node.Query)
}

// CanUseScalarExperimentPreVerify reports whether positive experiment queries
// that inspect eval_step_payloads can safely confirm matches against eval_step_rows first.
func CanUseScalarExperimentPreVerify(node *search.QueryNode) bool {
	return NeedsExperimentVerify(node) && !queryHasNegation(node) && QueryStepNeedsPayload(node)
}

// CanUseSplitCaseStepVerify reports whether case-level verification can split
// cleanly into Pass 1 (eval_step_rows scalars) followed by Pass 2 (eval_step_payloads)
// and, only if multi-word phrases remain unmatched, Pass 3 (joined eval_steps).
func CanUseSplitCaseStepVerify(node *search.QueryNode) bool {
	return node != nil && !queryHasNegation(node) && !queryHasAND(node) && QueryStepNeedsPayload(node)
}

// CanUseScalarCasePreVerify reports whether positive case queries that inspect
// eval_step_payloads can safely confirm matches against eval_step_rows first.
func CanUseScalarCasePreVerify(node *search.QueryNode) bool {
	return node != nil && !queryHasNegation(node) && QueryStepNeedsPayload(node)
}

// CanUseSplitExperimentStepVerify reports whether step verification can split cleanly
// into Pass 1 (eval_step_rows scalars) followed by Pass 2 (eval_step_payloads) and,
// only if multi-word phrases remain unmatched, Pass 3 (joined eval_steps).
func CanUseSplitExperimentStepVerify(node *search.QueryNode) bool {
	return NeedsExperimentVerify(node) && !queryHasNegation(node) && !queryHasAND(node) && search.HasUntargetedText(node)
}

// QueryHasMultiWordText reports whether node contains any untargeted text term with
// more than one extracted word.
func QueryHasMultiWordText(node *search.QueryNode) bool {
	if node == nil {
		return false
	}
	if node.Type == "group" && node.Group != nil {
		for i := range node.Group.Children {
			if QueryHasMultiWordText(&node.Group.Children[i]) {
				return true
			}
		}
		return false
	}
	if (node.Type == "text" || (node.Type == "condition" && node.Query != nil && node.Query.Field != nil && node.Query.Field.Owner == "" && node.Query.Field.SearchScope == "global")) && node.Query != nil {
		return len(splitWords(node.Query.Value)) > 1
	}
	return false
}

// IsSinglePositiveTextWord reports whether node collapses to one single-word untargeted
// CONTAINS predicate (where root-grain trace postings are already 100% eligibility-exact).
func IsSinglePositiveTextWord(node *search.QueryNode) bool {
	q := singleTextQuery(node)
	if q == nil || q.FieldOperator != "CONTAINS" {
		return false
	}
	words := splitWords(q.Value)
	return len(words) == 1 && !IsQuotedTextQuery(q.Value)
}

// AppendSingleWordSpanVerifySQL builds a per-span verification predicate for
// single positive untargeted word searches (such as query_matches on selected_summaries)
// reusing rawName's already-materialized root-grain postings CTE.
func AppendSingleWordSpanVerifySQL(node *search.QueryNode, args []any, rawName string) (string, []any, error) {
	q := singleTextQuery(node)
	if q == nil {
		return "", nil, fmt.Errorf("expected single text query: %w", search.ErrInvalidQuery)
	}
	words := splitWords(q.Value)
	if len(words) != 1 {
		return "", nil, fmt.Errorf("expected single word query: %w", search.ErrInvalidQuery)
	}
	specRaw, err := json.Marshal([][]string{{strings.ToLower(words[0])}})
	if err != nil {
		return "", nil, err
	}
	args = append(args, string(specRaw))
	sp := fmt.Sprintf("$%d", len(args))
	selfHas := "(" + spanSelfMaskExpr(sp) + " & 1::ubigint) <> 0::ubigint"
	evHas := "(len(s.events) > 0 and len(list_filter(s.events, lambda e: (" + spanEventMaskExpr(sp, "e") + " & 1::ubigint) <> 0::ubigint)) > 0)"
	lkHas := "(len(s.links) > 0 and len(list_filter(s.links, lambda l: (" + spanLinkMaskExpr(sp, "l") + " & 1::ubigint) <> 0::ubigint)) > 0)"
	resHas := contextColumnMatchSQL(rawName, signalCodeResource, "s.resource.id")
	scopeHas := contextColumnMatchSQL(rawName, signalCodeScope, "s.scope.id")
	traceHas := "(s.trace_id in (select root_id from " + rawName + " where signal = 2::utinyint) and (" + selfHas + " or " + evHas + " or " + lkHas + "))"
	return "(" + resHas + " or " + scopeHas + " or " + traceHas + ")", args, nil
}
