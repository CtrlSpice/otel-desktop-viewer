package spans

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowread"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/queries"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
)

// SearchTraceSummaries returns trace summaries in the time range matching the optional criteria.
func SearchTraceSummaries(ctx context.Context, db *sql.DB, timeRange timerange.TimeRange, criteria any) (json.RawMessage, error) {
	return searchTraceSummaries(ctx, db, timeRange, criteria, search.ResultOptions{})
}

// SearchTraceSummariesWithLimit returns at most limit trace summaries.
func SearchTraceSummariesWithLimit(ctx context.Context, db *sql.DB, timeRange timerange.TimeRange, criteria any, limit int64) (json.RawMessage, error) {
	return searchTraceSummaries(ctx, db, timeRange, criteria, search.ResultOptions{Limit: &limit})
}

func SearchTraceSummariesWithOptions(ctx context.Context, db *sql.DB, timeRange timerange.TimeRange, criteria any, options search.ResultOptions) (json.RawMessage, error) {
	return searchTraceSummaries(ctx, db, timeRange, criteria, options)
}

func searchTraceSummaries(ctx context.Context, db *sql.DB, timeRange timerange.TimeRange, criteria any, options search.ResultOptions) (json.RawMessage, error) {
	finalQuery, args, empty, err := prepareTraceSummariesQuery(ctx, db, timeRange, criteria, options, false)
	if err != nil {
		return nil, err
	}
	if empty {
		return json.RawMessage("[]"), nil
	}

	var raw []byte
	if err := db.QueryRowContext(ctx, finalQuery, args...).Scan(&raw); err != nil {
		return nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrSpansStoreInternal, err)
	}
	if raw == nil {
		return json.RawMessage("[]"), nil
	}
	return json.RawMessage(raw), nil
}

func searchTraceSummariesArrow(ctx context.Context, db *sql.DB, timeRange timerange.TimeRange, criteria any, options search.ResultOptions) (*arrowread.Result, error) {
	finalQuery, args, _, err := prepareTraceSummariesQuery(ctx, db, timeRange, criteria, options, true)
	if err != nil {
		return nil, err
	}
	return arrowread.Read(ctx, db, finalQuery, args...)
}

func prepareTraceSummariesQuery(ctx context.Context, db *sql.DB, timeRange timerange.TimeRange, criteria any, options search.ResultOptions, native bool) (string, []any, bool, error) {
	var searchTree *search.QueryNode
	if criteria != nil {
		var err error
		searchTree, err = search.ParseQueryTree(criteria)
		if err != nil {
			return "", nil, false, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrInvalidTraceQuery, err)
		}
	}
	if options.Limit != nil && searchindex.NeedsTraceBatchVerify(searchTree) {
		if *options.Limit < 1 {
			return "", nil, false, fmt.Errorf("SearchTraceSummaries: limit must be positive: %w", ErrInvalidTraceLimit)
		}
		winningIDs, err := findVerifiedTraceIDs(ctx, db, timeRange, searchTree, options)
		if err != nil {
			return "", nil, false, err
		}
		query, args, err := verifiedTraceSummariesSQL(searchTree, options, winningIDs, native)
		if err != nil {
			return "", nil, false, err
		}
		return query, args, len(winningIDs) == 0, nil
	}
	query, args, err := renderTraceSummariesSQL(searchTree, timeRange, options, native)
	return query, args, false, err
}

func findVerifiedTraceIDs(ctx context.Context, db *sql.DB, timeRange timerange.TimeRange, searchTree *search.QueryNode, options search.ResultOptions) ([]string, error) {
	orderBy, err := traceSummaryOrderBy(options.Sort)
	if err != nil {
		return nil, err
	}
	timeCondition, timeParams := search.TimePredicate("s.start_time", timeRange.Start, timeRange.End)
	pfCTEs, pfWhere, pfArgs, err := searchindex.BuildSearchSQLWithOptions(searchTree, traceFieldMapper(), timeCondition, timeParams, "span", spanDocumentScope, nil, searchindex.SearchOptions{RootPrefilterOnly: true})
	if err != nil {
		return nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrInvalidTraceQuery, err)
	}
	exCTEs, exWhere, exArgs, err := searchindex.BuildSearchSQL(searchTree, traceFieldMapper(), timeCondition, timeParams, "span", spanDocumentScope)
	if err != nil {
		return nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrInvalidTraceQuery, err)
	}

	pfPrefix := "with "
	if pfCTEs != "" {
		pfPrefix = pfCTEs + ",\n\t\t"
	}
	candLimitParam := fmt.Sprintf("$%d", len(pfArgs)+1)
	candOffsetParam := fmt.Sprintf("$%d", len(pfArgs)+2)
	candSQL := pfPrefix + `eligible_spans as materialized (
			select distinct s.trace_id
			` + spanSearchFrom + `
			where ` + pfWhere + `
		),
		trace_summaries as (
			select distinct on (s.trace_id)
				s.trace_id,
				case when s.parent_span_id is null then nullif(s.service_name, '') end as service_name,
				case when s.parent_span_id is null then s.name end as root_name,
				min(s.start_time) over (partition by s.trace_id) as trace_start_time,
				max(s.end_time) over (partition by s.trace_id) as trace_end_time,
				count(*) over (partition by s.trace_id) as span_count,
				count(case when s.status_code = 2 then 1 end) over (partition by s.trace_id) as error_count
			from spans s
			join eligible_spans selected on selected.trace_id = s.trace_id
			order by
				s.trace_id,
				case when s.parent_span_id is null then 0 else 1 end
		)
		select trace_id::varchar
		from trace_summaries
		order by ` + orderBy + `
		limit ` + candLimitParam + ` offset ` + candOffsetParam

	batchParam := fmt.Sprintf("$%d", len(exArgs)+1)
	batchCTE := "verify_batch_spans as materialized (select s.* from spans s where s.trace_id in (select id from uuid_list(" + batchParam + ")))"
	verifyPrefix := "with " + batchCTE + " "
	if exCTEs != "" {
		verifyPrefix = exCTEs + ", " + batchCTE + " "
	}
	verifySQL := verifyPrefix + `select distinct s.trace_id::varchar from verify_batch_spans s where (` + exWhere + `)`

	target := *options.Limit
	batchSize := max(int64(256), target*2)
	var offset int64
	winning := make([]string, 0, target)

	for int64(len(winning)) < target {
		cArgs := append(append([]any(nil), pfArgs...), batchSize, offset)
		rows, qErr := db.QueryContext(ctx, candSQL, cArgs...)
		if qErr != nil {
			return nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrSpansStoreInternal, qErr)
		}
		var batch []string
		for rows.Next() {
			var id string
			if sErr := rows.Scan(&id); sErr != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrSpansStoreInternal, sErr)
			}
			batch = append(batch, id)
		}
		if rErr := rows.Err(); rErr != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrSpansStoreInternal, rErr)
		}
		if cErr := rows.Close(); cErr != nil {
			return nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrSpansStoreInternal, cErr)
		}
		if len(batch) == 0 {
			break
		}

		vArgs := append(append([]any(nil), exArgs...), batch)
		vRows, vErr := db.QueryContext(ctx, verifySQL, vArgs...)
		if vErr != nil {
			return nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrSpansStoreInternal, vErr)
		}
		verified := make(map[string]bool, len(batch))
		for vRows.Next() {
			var id string
			if sErr := vRows.Scan(&id); sErr != nil {
				_ = vRows.Close()
				return nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrSpansStoreInternal, sErr)
			}
			verified[id] = true
		}
		if rErr := vRows.Err(); rErr != nil {
			_ = vRows.Close()
			return nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrSpansStoreInternal, rErr)
		}
		if cErr := vRows.Close(); cErr != nil {
			return nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrSpansStoreInternal, cErr)
		}
		for _, id := range batch {
			if verified[id] {
				winning = append(winning, id)
				if int64(len(winning)) >= target {
					break
				}
			}
		}
		if int64(len(batch)) < batchSize {
			break
		}
		offset += int64(len(batch))
		batchSize = min(batchSize*4, 16_384)
	}
	return winning, nil
}

func verifiedTraceSummariesSQL(searchTree *search.QueryNode, options search.ResultOptions, winningIDs []string, native bool) (string, []any, error) {
	orderBy, err := traceSummaryOrderBy(options.Sort)
	if err != nil {
		return "", nil, err
	}
	cteSQL, _, queryWhere, args, err := buildTraceSQL(searchTree, timerange.TimeRange{})
	if err != nil {
		return "", nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrInvalidTraceQuery, err)
	}
	eligibilityWhere := "false"
	if len(winningIDs) > 0 {
		args = append(args, winningIDs)
		eligibilityWhere = fmt.Sprintf("s.trace_id in (select id from uuid_list($%d))", len(args))
	}
	materializeMatches := searchindex.NeedsTraceBatchVerify(searchTree) || searchindex.IsSinglePositiveTextWord(searchTree)
	return renderTraceSummariesWith(cteSQL, eligibilityWhere, queryWhere, args, searchTree != nil, materializeMatches, orderBy, "", native)
}

// searchTraceSummariesSQL renders the trace-summary query and its bound arguments.
// Split out for the same reason as getTraceViewSQL: so a golden test can pin the
// rendered text without standing up a store.
func searchTraceSummariesSQL(timeRange timerange.TimeRange, criteria any, options search.ResultOptions) (string, []any, error) {
	return traceSummariesSQL(timeRange, criteria, options, false)
}

func traceSummariesSQL(timeRange timerange.TimeRange, criteria any, options search.ResultOptions, native bool) (string, []any, error) {
	var searchTree *search.QueryNode
	if criteria != nil {
		var err error
		searchTree, err = search.ParseQueryTree(criteria)
		if err != nil {
			return "", nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrInvalidTraceQuery, err)
		}
	}
	return renderTraceSummariesSQL(searchTree, timeRange, options, native)
}

func renderTraceSummariesSQL(searchTree *search.QueryNode, timeRange timerange.TimeRange, options search.ResultOptions, native bool) (string, []any, error) {
	cteSQL, eligibilityWhere, queryWhere, args, err := buildTraceSQL(searchTree, timeRange)
	if err != nil {
		return "", nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrInvalidTraceQuery, err)
	}

	// service_name comes from spans.service_name (denormalized at
	// ingest from the service.name resource attribute) rather than
	// resolving it through resource_id; same value, no join and no array
	// unnest on a per-trace aggregate.
	//
	// `hasRootSpan` makes the orphaned-trace state explicit so consumers
	// don't have to infer it from a null rootSpan. rootSpan carries only
	// serviceName + name (the root span's timing is not useful for
	// summary display -- trace-level startTime and durationNs are
	// computed from the min/max across ALL spans). startTime and
	// durationNs are precomputed from span bounds so the summary always
	// reflects wall-clock coverage.
	orderBy, err := traceSummaryOrderBy(options.Sort)
	if err != nil {
		return "", nil, err
	}
	limitClause := ""
	if options.Limit != nil {
		if *options.Limit < 1 {
			return "", nil, fmt.Errorf("SearchTraceSummaries: limit must be positive: %w", ErrInvalidTraceLimit)
		}
		args = append(args, *options.Limit)
		if searchTree != nil {
			limitClause = fmt.Sprintf("\n\t\t\tlimit $%d", len(args))
		} else {
			limitClause = "\n\t\t\tlimit ?"
		}
	}
	materializeMatches := searchindex.NeedsTraceBatchVerify(searchTree) || searchindex.IsSinglePositiveTextWord(searchTree)
	return renderTraceSummariesWith(cteSQL, eligibilityWhere, queryWhere, args, searchTree != nil, materializeMatches, orderBy, limitClause, native)
}

func renderTraceSummariesWith(cteSQL, eligibilityWhere, queryWhere string, args []any, hasSearch, materializeMatches bool, orderBy, limitClause string, native bool) (string, []any, error) {
	matchCTEs := ""
	matchJoin := ""
	matchProjection := ""
	if hasSearch {
		identity := `json_object(
				'traceID', replace(trace_id::varchar, '-', ''),
				'spanID', span_id_wire(span_id)
			)`
		if native {
			identity = `struct_pack(traceID := trace_id_wire(trace_id), spanID := span_id_wire(span_id))`
		}
		if materializeMatches {
			matchCTEs = fmt.Sprintf(`
		query_matches_spans as materialized (
			select s.*
			%s
			join selected_summaries selected on selected.trace_id = s.trace_id
		),
		query_matches as materialized (
			select distinct s.trace_id, s.span_id, s.start_time
			from query_matches_spans s
			where %s
		),
		matched_span_lists as (
			select trace_id as matched_trace_id, list(%s order by start_time, span_id) as matched_spans
			from query_matches
			group by trace_id
		),`, spanSearchFrom, queryWhere, identity)
		} else {
			matchCTEs = fmt.Sprintf(`
		query_matches as materialized (
			select distinct s.trace_id, s.span_id, s.start_time
			%s
			join selected_summaries selected on selected.trace_id = s.trace_id
			where %s
		),
		matched_span_lists as (
			select trace_id as matched_trace_id, list(%s order by start_time, span_id) as matched_spans
			from query_matches
			group by trace_id
		),`, spanSearchFrom, queryWhere, identity)
		}
		matchJoin = "\n\t\tjoin matched_span_lists matches on matches.matched_trace_id = sub.trace_id"
		matchProjection = ",\n\t\t\t'matchedSpans', to_json(matches.matched_spans)"
	}

	render := queries.Render
	if native {
		render = queries.RenderArrow
	}
	finalQuery, err := render(queries.SearchTraceSummaries, searchTraceSummariesParams{
		CTEs:             cteSQL,
		From:             spanSearchFrom,
		EligibilityWhere: eligibilityWhere,
		MatchCTEs:        matchCTEs,
		MatchJoin:        matchJoin,
		MatchProjection:  matchProjection,
		Order:            orderBy,
		Limit:            limitClause,
	})
	if err != nil {
		return "", nil, fmt.Errorf("SearchTraceSummaries: %w: %w", ErrSpansStoreInternal, err)
	}

	return finalQuery, args, nil
}

func traceSummaryOrderBy(sortOption *search.Sort) (string, error) {
	if sortOption == nil {
		return "trace_start_time desc, trace_id asc", nil
	}
	expressions := map[string]string{
		"serviceName":  "coalesce(service_name, '')",
		"rootSpanName": "coalesce(root_name, '')",
		"startTime":    "trace_start_time",
		"duration":     "(trace_end_time::hugeint - trace_start_time::hugeint)",
		"spanCount":    "span_count",
		"errorCount":   "error_count",
	}
	expression, ok := expressions[sortOption.Field]
	if !ok {
		return "", fmt.Errorf("unsupported trace sort field %q: %w", sortOption.Field, search.ErrInvalidSort)
	}
	direction, err := search.SortDirectionSQL(sortOption.Direction)
	if err != nil {
		return "", err
	}
	nulls := "nulls last"
	if sortOption.Field == "duration" && direction == "desc" {
		// compareByOptionalBigintField in frontend/src/utils/compare.ts puts
		// missing values after defined ones before descending reverses the order.
		nulls = "nulls first"
	}
	return fmt.Sprintf("%s %s %s, trace_id asc", expression, direction, nulls), nil
}

// GetTraceAttributeDefinitions returns attribute definitions across retained traces.
func GetTraceAttributeDefinitions(ctx context.Context, db *sql.DB) (json.RawMessage, error) {
	return traceAttributeKeys(ctx, db)
}

// GetFieldValueCompletions returns distinct values of one completable span column
// matching term, most frequent first, as a JSON string array. Backs value
// completion in the search box.
//
// term is a substring match, case-insensitive, with LIKE wildcards escaped so
// a literal % or _ in the term matches itself. An empty term returns the top
// values by frequency, which is what the empty value position wants. limit is
// clamped by the caller. A field not in the allowlist is an error rather than
// an empty result, so a typo in a caller shows up as one.
func GetFieldValueCompletions(ctx context.Context, db *sql.DB, field, term string, limit int64) (json.RawMessage, error) {
	query, args, err := searchindex.FieldValuesSQL("traces", field, term, limit)
	if err != nil {
		return nil, fmt.Errorf("GetFieldValueCompletions: %w: field %q has no value completion", ErrInvalidTraceQuery, field)
	}
	raw, err := searchindex.FieldValuesJSON(ctx, db, query, args)
	if err != nil {
		return nil, fmt.Errorf("GetFieldValueCompletions: %w: %w", ErrSpansStoreInternal, err)
	}
	return raw, nil
}

func GetTraceAttributeDefinitionsByTraceID(ctx context.Context, db *sql.DB, traceID string) (json.RawMessage, error) {
	raw, err := searchindex.DefinitionsJSON(ctx, db, "span", traceID)
	if err != nil {
		return nil, fmt.Errorf("GetTraceAttributeDefinitionsByTraceID: %w: %w", ErrSpansStoreInternal, err)
	}
	return raw, nil
}

func traceAttributeKeys(ctx context.Context, db *sql.DB) (json.RawMessage, error) {
	return searchindex.Definitions(ctx, db, "span")
}

func buildTraceSQL(queryNode *search.QueryNode, timeRange timerange.TimeRange) (cteSQL string, eligibilityWhere string, queryWhere string, args []any, err error) {
	timeCondition, timeParams := search.TimePredicate("s.start_time", timeRange.Start, timeRange.End)
	if searchindex.IsSinglePositiveTextWord(queryNode) {
		cteSQL, eligibilityWhere, args, err = searchindex.BuildSearchSQLWithOptions(queryNode, traceFieldMapper(), timeCondition, timeParams, "span", spanDocumentScope, nil, searchindex.SearchOptions{TraceLevelEligibility: true})
		if err != nil {
			return "", "", "", nil, err
		}
		queryWhere, args, err = searchindex.AppendSingleWordSpanVerifySQL(queryNode, args, "search_postings_hits")
		return cteSQL, eligibilityWhere, queryWhere, args, err
	}
	cteSQL, eligibilityWhere, args, err = searchindex.BuildSearchSQL(queryNode, traceFieldMapper(), timeCondition, timeParams, "span", spanDocumentScope)
	if err != nil || queryNode == nil {
		return cteSQL, eligibilityWhere, "", args, err
	}
	// Keep time bindings in the parameter list so query references retain
	// the same positions as eligibilityWhere.
	_, queryWhere, _, err = searchindex.BuildSearchSQL(queryNode, traceFieldMapper(), "", timeParams, "span", spanDocumentScope)
	return cteSQL, eligibilityWhere, queryWhere, args, err
}

// MatchingRowsSQL shares the trace search predicate with cross-signal discovery.
// It returns matching spans, rather than expanding them to their complete traces.
func MatchingRowsSQL(queryNode *search.QueryNode, timeRange timerange.TimeRange) (string, []any, error) {
	return MatchingRowsSQLWithScope(queryNode, timeRange, nil)
}

// MatchingRowsSQLWithScope shares hoisted token lookups across signals when shared is non-nil.
func MatchingRowsSQLWithScope(queryNode *search.QueryNode, timeRange timerange.TimeRange, shared *searchindex.SharedScope) (string, []any, error) {
	return MatchingColumnsSQLWithScope(queryNode, timeRange, shared, "s.*")
}

// MatchingColumnsSQLWithScope projects explicit columns instead of s.* when callers need only summary fields.
func MatchingColumnsSQLWithScope(queryNode *search.QueryNode, timeRange timerange.TimeRange, shared *searchindex.SharedScope, columns string) (string, []any, error) {
	timeCondition, timeParams := search.TimePredicate("s.start_time", timeRange.Start, timeRange.End)
	cte, where, args, err := searchindex.BuildSearchSQLWithScope(queryNode, traceFieldMapper(), timeCondition, timeParams, "span", spanDocumentScope, shared)
	return cte + " select " + columns + " " + spanSearchFrom + " where " + where, args, err
}

// Two idioms compare a trace id in this file, and they are not
// interchangeable. Which one applies depends on the operation:
//
//   - Exact lookup -- "give me this trace" -- compares uuid to uuid, here.
//     The caller has already normalised the id (normalizeUUID in the RPC
//     handler), so the value is well-formed, and uuid equality is what
//     idx_spans_traceid can actually serve.
//
//   - Fuzzy search -- "find traces whose id contains abc" -- compares text to
//     text, in mapTraceFieldExpression. It has to: LIKE against a uuid column
//     would match the dashed internal rendering rather than the wire form the
//     UI displays, and a half-typed id must match nothing rather than abort the
//     query. That predicate is deliberately not indexable.
//
// try_cast rather than a plain cast keeps the second property in the first
// idiom: a malformed id yields NULL, the comparison matches nothing, and the
// caller gets ErrTraceIDNotFound -- the same outcome as before, instead of a
// query error surfacing as an internal failure.
func buildSpanSQL(queryNode *search.QueryNode, traceID string) (cteSQL string, whereSQL string, args []any, err error) {
	params := []search.NamedParam{
		{Name: "trace_id", Value: traceID},
	}

	return searchindex.BuildSearchSQLWithOptions(queryNode, traceFieldMapper(), "s.trace_id = try_cast($1 as uuid)", params, "span", spanDocumentScope, nil, searchindex.SearchOptions{SkipAttributeCatalogue: true})
}

const spanDocumentScope = "try_cast(split_part(search_record.root_key,':',1) as uuid)=s.trace_id and try_cast('0x'||split_part(search_record.root_key,':',2) as ubigint)=s.span_id"

// spanSearchFrom is the FROM clause every span search predicate is written
// against. Resource and scope fields live on each span.
const spanSearchFrom = `from spans s`

var spanColumns = map[string]struct{}{
	"flags":                    {},
	"trace_id":                 {},
	"trace_state":              {},
	"span_id":                  {},
	"parent_span_id":           {},
	"name":                     {},
	"kind":                     {},
	"start_time":               {},
	"end_time":                 {},
	"service_name":             {},
	"dropped_attributes_count": {},
	"dropped_events_count":     {},
	"dropped_links_count":      {},
	"status_code":              {},
	"status_message":           {},
}

// Columns reachable on the joined resources / scopes rows. resource.* and
// scope.* search fields validate against these instead of spanColumns.
var resourceColumns = map[string]struct{}{
	"dropped_attributes_count": {},
}

var scopeColumns = map[string]struct{}{
	"name":                     {},
	"version":                  {},
	"dropped_attributes_count": {},
}

var eventColumns = map[string]struct{}{
	"id":                       {},
	"name":                     {},
	"timestamp":                {},
	"dropped_attributes_count": {},
}

var linkColumns = map[string]struct{}{
	"flags":                    {},
	"id":                       {},
	"span_id":                  {},
	"linked_trace_id":          {},
	"linked_span_id":           {},
	"trace_state":              {},
	"dropped_attributes_count": {},
}

func traceFieldMapper() search.FieldMapper {
	return search.Resolver("span", map[string]search.ValueOwner{
		"span":     {Documents: map[string]string{"attributes": "s.attributes"}},
		"resource": {Documents: map[string]string{"attributes": "s.resource.attributes"}},
		"scope":    {Documents: map[string]string{"attributes": "s.scope.attributes"}},
		"event":    {Documents: map[string]string{"attributes": "e.attributes"}, Correlation: "unnest(s.events) as u(e)"},
		"link":     {Documents: map[string]string{"attributes": "l.attributes"}, Correlation: "unnest(s.links) as u(l)"},
	}, mapTraceFieldExpression, search.RejectUnindexedText)
}

func mapTraceFieldExpression(field *search.FieldDefinition) (search.ResolvedExpression, error) {
	if field.Name == "serviceIdentity" || field.Name == "resource.serviceIdentity" {
		tmpl, target, nullExpr, notNullExpr := discovery.ServiceIdentityExpr("s.resource.id")
		return search.ResolvedExpression{
			SQL:               target,
			PredicateTemplate: tmpl,
			NullSQL:           nullExpr,
			NotNullSQL:        notNullExpr,
			OperandMode:       search.TextOperand,
		}, nil
	}
	if resourceField, found := strings.CutPrefix(field.Name, "resource."); found {
		col := util.CamelToSnake(resourceField)
		if err := util.ValidateColumnName(col, resourceColumns); err != nil {
			return search.ResolvedExpression{}, fmt.Errorf("trace field %q: %w: %w", field.Name, err, ErrInvalidTraceQuery)
		}
		if resourceField == "droppedAttributesCount" {
			return search.NativeInteger("s.resource." + col), nil
		}
		return search.Text("s.resource." + col), nil
	}
	if scopeField, found := strings.CutPrefix(field.Name, "scope."); found {
		col := util.CamelToSnake(scopeField)
		if err := util.ValidateColumnName(col, scopeColumns); err != nil {
			return search.ResolvedExpression{}, fmt.Errorf("trace field %q: %w: %w", field.Name, err, ErrInvalidTraceQuery)
		}
		if scopeField == "droppedAttributesCount" {
			return search.NativeInteger("s.scope." + col), nil
		}
		return search.Text("s.scope." + col), nil
	}
	if col, found := strings.CutPrefix(field.Name, "event."); found {
		snake := util.CamelToSnake(col)
		if err := util.ValidateColumnName(snake, eventColumns); err != nil {
			return search.ResolvedExpression{}, fmt.Errorf("event field %q: %w: %w", field.Name, err, ErrInvalidTraceQuery)
		}
		expr := "e." + snake
		if col == "timestamp" {
			return search.Timestamp(expr), nil
		}
		if col == "droppedAttributesCount" {
			return search.NativeInteger(expr), nil
		}
		return search.Text(expr), nil
	}
	if col, found := strings.CutPrefix(field.Name, "link."); found {
		snake := util.CamelToSnake(col)
		// The served link JSON calls the linked target "spanID" and
		// "traceID" (OTLP wire shape); the owning span is implicit in where
		// the link appears. Alias both wire names to the linked_ columns so
		// searching what the UI displays actually matches.
		switch snake {
		case "span_id":
			snake = "linked_span_id"
		case "trace_id":
			snake = "linked_trace_id"
		}
		if err := util.ValidateColumnName(snake, linkColumns); err != nil {
			return search.ResolvedExpression{}, fmt.Errorf("link field %q: %w: %w", field.Name, err, ErrInvalidTraceQuery)
		}
		colExpr := "l." + snake
		// Compare IDs in wire form so malformed input matches nothing instead
		// of being cast to the native integer type.
		switch snake {
		case "linked_span_id":
			colExpr = "span_id_wire(l." + snake + ")"
		case "linked_trace_id":
			colExpr = "replace(l.linked_trace_id::varchar, '-', '')"
		}
		expr := colExpr
		if col == "flags" || col == "droppedAttributesCount" {
			return search.NativeInteger(expr), nil
		}
		if snake == "linked_span_id" || snake == "linked_trace_id" {
			return search.WireID(expr), nil
		}
		return search.Text(expr), nil
	}
	if field.Name == "duration" {
		return search.Duration("(s.end_time::hugeint - s.start_time::hugeint)"), nil
	}
	if field.Name == "spanID" || field.Name == "parentSpanID" {
		col := util.CamelToSnake(field.Name)
		return search.WireID("span_id_wire(s." + col + ")"), nil
	}
	if field.Name == "traceID" {
		// Wire-form comparison, same reasoning as the link.traceID branch.
		return search.WireID("replace(s.trace_id::varchar, '-', '')"), nil
	}
	// Keep established readable enum fields searchable while the database owns
	// the received numbers. The explicit numeric fields make unknown codes
	// queryable without teaching the generic search layer about OTel enums.
	switch field.Name {
	case "kind":
		return search.Text(`case s.kind
			when 0 then 'Unspecified' when 1 then 'Internal' when 2 then 'Server'
			when 3 then 'Client' when 4 then 'Producer' when 5 then 'Consumer'
			else 'Unknown (' || s.kind::varchar || ')' end`), nil
	case "statusCode":
		return search.Text(`case s.status_code
			when 0 then 'Unset' when 1 then 'Ok' when 2 then 'Error'
			else 'Unknown (' || s.status_code::varchar || ')' end`), nil
	case "kindCode":
		return search.NativeInteger("s.kind"), nil
	case "statusCodeValue":
		return search.NativeInteger("s.status_code"), nil
	}
	if field.Name == "" {
		return search.ResolvedExpression{}, fmt.Errorf("empty field name: %w", ErrInvalidTraceQuery)
	}
	col := util.CamelToSnake(field.Name)
	if err := util.ValidateColumnName(col, spanColumns); err != nil {
		return search.ResolvedExpression{}, fmt.Errorf("trace field %q: %w: %w", field.Name, err, ErrInvalidTraceQuery)
	}
	expr := "s." + col
	switch field.Name {
	case "startTime", "endTime":
		return search.Timestamp(expr), nil
	case "flags", "droppedAttributesCount", "droppedEventsCount", "droppedLinksCount":
		return search.NativeInteger(expr), nil
	default:
		return search.Text(expr), nil
	}
}
