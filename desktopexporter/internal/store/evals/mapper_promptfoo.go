//go:build evals

package evals

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type promptfooGroupKey struct {
	model         string
	promptVariant string
}

type promptfooPromptMeta struct {
	raw           string
	label         string
	id            string
	provider      string
	summaryGrades []GradeInput
	inputTokens   *uint64
	outputTokens  *uint64
	totalTokens   *uint64
	cost          *float64
}

// MapPromptfooDocument maps a parsed Promptfoo JSON export (v2 or v3) into ExperimentBatches.
func MapPromptfooDocument(doc Value, fileStem string, sourcePath *string, observedNanos uint64) ([]ExperimentBatch, error) {
	if doc.Kind() != KindMap {
		return nil, fmt.Errorf("%w: Promptfoo JSON root must be an object", ErrInvalidContainer)
	}

	evalID := CleanOptionalID(OptString(doc.Field("evalId", "id")))
	config := doc.Field("config")
	promptsVal := doc.Field("prompts")
	resultsContainer := doc.Field("results")

	var summaryObj Value
	var resultItems []Value
	hasResultItems := false

	if resultsContainer.Kind() == KindMap {
		summaryObj = resultsContainer
		if !promptsVal.IsRecorded() {
			promptsVal = resultsContainer.Field("prompts")
		}
		if arr, ok := resultsContainer.Field("results").AsArray(); ok {
			resultItems = arr
			hasResultItems = true
		} else if tableRows := extractPromptfooLegacyTableRows(resultsContainer.Field("table")); len(tableRows) > 0 {
			resultItems = tableRows
			hasResultItems = true
		}
	} else if arr, ok := resultsContainer.AsArray(); ok {
		summaryObj = doc
		resultItems = arr
		hasResultItems = true
	} else if tableRows := extractPromptfooLegacyTableRows(doc.Field("table")); len(tableRows) > 0 {
		summaryObj = doc
		resultItems = tableRows
		hasResultItems = true
	} else if resultsContainer.Kind() == KindNull {
		summaryObj = doc
	} else {
		return nil, fmt.Errorf("%w: missing Promptfoo results payload", ErrInvalidContainer)
	}

	evaluation := extractPromptfooEvaluation(doc, config, summaryObj, fileStem, evalID)
	createdNanos := ParseTimestampNanos(firstRecorded(
		doc.NonNullField("createdAt", "timestamp"),
		summaryObj.NonNullField("timestamp", "createdAt"),
	))
	obs := observedNanos
	if createdNanos != nil && *createdNanos > 0 {
		obs = *createdNanos
	}

	promptMetas := parsePromptfooPrompts(promptsVal)
	plannedCases := extractPromptfooPlannedCases(config)
	metaVal := extractPromptfooMetadata(doc, summaryObj)

	if !hasResultItems || len(resultItems) == 0 {
		return buildPromptfooHeaderOnlyBatches(
			evaluation, evalID, sourcePath, config, metaVal, obs, createdNanos, promptMetas, plannedCases,
		), nil
	}

	var order []promptfooGroupKey
	grouped := map[promptfooGroupKey][]ResultInput{}
	for idx, rawRow := range resultItems {
		key, resInput := mapPromptfooResultRow(rawRow, uint64(idx), promptMetas, obs)
		if _, exists := grouped[key]; !exists {
			order = append(order, key)
		}
		grouped[key] = append(grouped[key], resInput)
	}

	return buildPromptfooGroupedBatches(
		evaluation, evalID, sourcePath, config, metaVal, obs, createdNanos, promptMetas, plannedCases, order, grouped,
	), nil
}

func streamPromptfooJSONL(
	ctx context.Context,
	rawPath string,
	fileStem string,
	sourcePath *string,
	emit func(ExperimentBatch) error,
) error {
	f, info, _, err := openRegularFile(rawPath)
	if err != nil {
		return err
	}
	defer f.Close()
	obs := modTimeNanos(info.ModTime())

	var globalOrdinal uint64
	return streamJSONLines(ctx, f, MaxResultsPerRecord, func(rows []jsonlRow) error {
		var order []promptfooGroupKey
		grouped := map[promptfooGroupKey][]ResultInput{}
		for _, item := range rows {
			ord := globalOrdinal
			globalOrdinal++
			if item.RowFault != nil {
				nan := math.NaN()
				defKey := promptfooGroupKey{}
				if len(order) > 0 {
					defKey = order[0]
				} else {
					order = append(order, defKey)
				}
				grouped[defKey] = append(grouped[defKey], ResultInput{
					Ordinal: &ord,
					Cost:    &nan,
				})
				continue
			}
			// A JSONL line might be a full Promptfoo export envelope or a single result row.
			if looksLikePromptfooDocument(item.Value) {
				batches, mapErr := MapPromptfooDocument(item.Value, fileStem, sourcePath, obs)
				if mapErr != nil {
					return mapErr
				}
				for _, b := range batches {
					if err := emit(b); err != nil {
						return err
					}
				}
				continue
			}
			key, resInput := mapPromptfooResultRow(item.Value, ord, nil, obs)
			if _, exists := grouped[key]; !exists {
				order = append(order, key)
			}
			grouped[key] = append(grouped[key], resInput)
		}

		for _, key := range order {
			expName := fileStem
			if suffix := formatPromptfooGroupSuffix(key, len(order) > 1); suffix != "" {
				expName = fileStem + " (" + suffix + ")"
			}
			batch := ExperimentBatch{
				Evaluation:        fileStem,
				Name:              expName,
				Source:            "promptfoo",
				SourcePath:        sourcePath,
				Model:             optNonEmpty(key.model),
				PromptVariant:     optNonEmpty(key.promptVariant),
				ObservedTimestamp: obs,
				Results:           grouped[key],
			}
			if err := emit(batch); err != nil {
				return err
			}
		}
		return nil
	})
}

func streamPromptfooSQLite(
	ctx context.Context,
	absPath string,
	fileStem string,
	sourcePath *string,
	observedNanos uint64,
	emit func(ExperimentBatch) error,
) error {
	db, err := OpenSQLiteReadOnly(ctx, absPath)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	defer db.Close()

	tables, err := sqliteTableNames(ctx, db)
	if err != nil {
		return err
	}
	if !tables["evals"] {
		return fmt.Errorf("%w: missing Promptfoo evals table", ErrInvalidContainer)
	}

	evalCols, err := sqliteTableColumns(ctx, db, "evals")
	if err != nil {
		return err
	}
	if !evalCols["id"] {
		return fmt.Errorf("%w: Promptfoo evals table missing id column", ErrInvalidContainer)
	}

	hasEvalResultsTable := tables["eval_results"]
	var resCols map[string]bool
	if hasEvalResultsTable {
		resCols, err = sqliteTableColumns(ctx, db, "eval_results")
		if err != nil {
			return err
		}
	}

	type evalHeaderRow struct {
		id          string
		createdAt   any
		author      sql.NullString
		description sql.NullString
		configRaw   sql.NullString
		promptsRaw  sql.NullString
		resultsRaw  sql.NullString
	}

	selectParts := []string{"id"}
	for _, col := range []string{"created_at", "author", "description", "config", "prompts", "results"} {
		if evalCols[col] {
			selectParts = append(selectParts, col)
		} else {
			selectParts = append(selectParts, "null")
		}
	}
	orderClause := "order by rowid asc"
	if evalCols["created_at"] {
		orderClause = "order by created_at asc, rowid asc"
	}
	query := "select " + strings.Join(selectParts, ", ") + " from evals " + orderClause

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return fmt.Errorf("%w: query Promptfoo evals: %w", ErrInvalidContainer, err)
	}
	var headers []evalHeaderRow
	for rows.Next() {
		var h evalHeaderRow
		if scanErr := rows.Scan(&h.id, &h.createdAt, &h.author, &h.description, &h.configRaw, &h.promptsRaw, &h.resultsRaw); scanErr != nil {
			_ = rows.Close()
			return fmt.Errorf("%w: scan Promptfoo evals: %w", ErrInvalidContainer, scanErr)
		}
		headers = append(headers, h)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("%w: iterate Promptfoo evals: %w", ErrInvalidContainer, err)
	}
	_ = rows.Close()

	for _, h := range headers {
		if err := ctx.Err(); err != nil {
			return err
		}
		var configVal, promptsVal, legacyResultsVal Value
		if h.configRaw.Valid && strings.TrimSpace(h.configRaw.String) != "" {
			if v, decErr := DecodeJSONValue([]byte(h.configRaw.String)); decErr == nil {
				configVal = v
			}
		}
		if h.promptsRaw.Valid && strings.TrimSpace(h.promptsRaw.String) != "" {
			if v, decErr := DecodeJSONValue([]byte(h.promptsRaw.String)); decErr == nil {
				promptsVal = v
			}
		}
		if h.resultsRaw.Valid && strings.TrimSpace(h.resultsRaw.String) != "" {
			if v, decErr := DecodeJSONValue([]byte(h.resultsRaw.String)); decErr == nil {
				legacyResultsVal = v
			}
		}

		evalID := CleanOptionalID(&h.id)
		evaluation := ""
		if h.description.Valid && strings.TrimSpace(h.description.String) != "" {
			evaluation = strings.TrimSpace(h.description.String)
		}
		if evaluation == "" {
			evaluation = extractPromptfooEvaluation(Unrecorded(), configVal, legacyResultsVal, fileStem, evalID)
		}

		createdNanos := parseSQLiteAnyTimestamp(h.createdAt)
		obs := observedNanos
		if createdNanos != nil && *createdNanos > 0 {
			obs = *createdNanos
		}

		if !promptsVal.IsRecorded() && legacyResultsVal.Kind() == KindMap {
			promptsVal = legacyResultsVal.Field("prompts")
		}
		promptMetas := parsePromptfooPrompts(promptsVal)
		plannedCases := extractPromptfooPlannedCases(configVal)

		metaEntries := map[string]Value{}
		if h.author.Valid && strings.TrimSpace(h.author.String) != "" {
			metaEntries["author"] = StringValue(strings.TrimSpace(h.author.String))
		}
		if legacyResultsVal.Kind() == KindMap {
			if st := legacyResultsVal.NonNullField("stats"); st.IsRecorded() {
				metaEntries["stats"] = st
			}
		}
		var metaVal Value
		if len(metaEntries) > 0 {
			metaVal = MapValue(metaEntries)
		}

		streamedNormalized := false
		if hasEvalResultsTable && resCols["eval_id"] {
			count, streamErr := streamPromptfooNormalizedResults(
				ctx, db, resCols, h.id, evaluation, evalID, sourcePath, configVal, metaVal, obs, createdNanos, promptMetas, plannedCases, emit,
			)
			if streamErr != nil {
				return streamErr
			}
			streamedNormalized = count > 0
		}

		if streamedNormalized {
			continue
		}

		// Fall back to legacy evals.results JSON column or emit header-only Experiment.
		if legacyResultsVal.IsRecorded() && legacyResultsVal.Kind() != KindNull {
			docMap := map[string]Value{
				"evalId":  StringValue(h.id),
				"results": legacyResultsVal,
			}
			if configVal.IsRecorded() {
				docMap["config"] = configVal
			}
			if promptsVal.IsRecorded() {
				docMap["prompts"] = promptsVal
			}
			if evaluation != "" {
				docMap["description"] = StringValue(evaluation)
			}
			if metaVal.IsRecorded() {
				docMap["metadata"] = metaVal
			}
			batches, mapErr := MapPromptfooDocument(MapValue(docMap), fileStem, sourcePath, obs)
			if mapErr == nil && len(batches) > 0 {
				for i := range batches {
					if createdNanos != nil && batches[i].StartTime == nil {
						batches[i].StartTime = createdNanos
					}
					if emitErr := emit(batches[i]); emitErr != nil {
						return emitErr
					}
				}
				continue
			}
		}

		for _, b := range buildPromptfooHeaderOnlyBatches(
			evaluation, evalID, sourcePath, configVal, metaVal, obs, createdNanos, promptMetas, plannedCases,
		) {
			if emitErr := emit(b); emitErr != nil {
				return emitErr
			}
		}
	}
	return nil
}

func streamPromptfooNormalizedResults(
	ctx context.Context,
	db *sql.DB,
	resCols map[string]bool,
	rawEvalID string,
	evaluation string,
	evalID *string,
	sourcePath *string,
	configVal Value,
	metaVal Value,
	obs uint64,
	createdNanos *uint64,
	promptMetas []promptfooPromptMeta,
	plannedCases []CaseInput,
	emit func(ExperimentBatch) error,
) (int, error) {
	colExpr := func(name string) string {
		if resCols[name] {
			return name
		}
		return "null"
	}
	cols := []string{
		colExpr("id"),
		colExpr("prompt_idx"),
		colExpr("test_idx"),
		colExpr("test_case"),
		colExpr("prompt"),
		colExpr("prompt_id"),
		colExpr("provider"),
		colExpr("latency_ms"),
		colExpr("cost"),
		colExpr("response"),
		colExpr("error"),
		colExpr("failure_reason"),
		colExpr("success"),
		colExpr("score"),
		colExpr("grading_result"),
		colExpr("named_scores"),
		colExpr("metadata"),
		colExpr("created_at"),
	}
	orderParts := []string{}
	if resCols["test_idx"] {
		orderParts = append(orderParts, "test_idx asc")
	}
	if resCols["prompt_idx"] {
		orderParts = append(orderParts, "prompt_idx asc")
	}
	orderParts = append(orderParts, "rowid asc")

	q := "select " + strings.Join(cols, ", ") + " from eval_results where eval_id = ? order by " + strings.Join(orderParts, ", ")
	rows, err := db.QueryContext(ctx, q, rawEvalID)
	if err != nil {
		return 0, fmt.Errorf("%w: query Promptfoo eval_results: %w", ErrInvalidContainer, err)
	}
	defer rows.Close()

	totalRows := 0
	sentHeader := map[promptfooGroupKey]bool{}
	var activeOrder []promptfooGroupKey
	buffers := map[promptfooGroupKey][]ResultInput{}

	flushGroup := func(key promptfooGroupKey, multiGroup bool) error {
		chunk := buffers[key]
		if len(chunk) == 0 {
			return nil
		}
		buffers[key] = nil
		firstForGroup := !sentHeader[key]
		sentHeader[key] = true

		expName := evaluation
		if suffix := formatPromptfooGroupSuffix(key, multiGroup); suffix != "" {
			expName = evaluation + " (" + suffix + ")"
		}

		batch := ExperimentBatch{
			Evaluation:        evaluation,
			Name:              expName,
			Source:            "promptfoo",
			SourceEvalID:      evalID,
			SourcePath:        sourcePath,
			Model:             optNonEmpty(key.model),
			PromptVariant:     optNonEmpty(key.promptVariant),
			ObservedTimestamp: obs,
			StartTime:         createdNanos,
			Results:           chunk,
		}
		if firstForGroup {
			batch.Config = configVal
			batch.Metadata = metaVal
			batch.Cases = plannedCases
			applyPromptfooMetaToHeader(&batch, key, promptMetas)
		}
		return emit(batch)
	}

	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return totalRows, err
		}
		var (
			id            sql.NullString
			promptIdx     sql.NullInt64
			testIdx       sql.NullInt64
			testCaseRaw   sql.NullString
			promptRaw     sql.NullString
			promptID      sql.NullString
			providerRaw   sql.NullString
			latencyMs     sql.NullFloat64
			cost          sql.NullFloat64
			responseRaw   sql.NullString
			errStr        sql.NullString
			failureReason any
			success       any
			score         sql.NullFloat64
			gradingRaw    sql.NullString
			namedRaw      sql.NullString
			metadataRaw   sql.NullString
			rowCreatedAt  any
		)
		if scanErr := rows.Scan(
			&id, &promptIdx, &testIdx, &testCaseRaw, &promptRaw, &promptID,
			&providerRaw, &latencyMs, &cost, &responseRaw, &errStr, &failureReason,
			&success, &score, &gradingRaw, &namedRaw, &metadataRaw, &rowCreatedAt,
		); scanErr != nil {
			return totalRows, fmt.Errorf("%w: scan Promptfoo eval_results: %w", ErrInvalidContainer, scanErr)
		}

		ord := uint64(totalRows)
		if testIdx.Valid && testIdx.Int64 >= 0 {
			ord = uint64(testIdx.Int64)
		}
		totalRows++

		rowObj, rowFault := buildPromptfooRowValueFromSQLite(
			id, promptIdx, testIdx, testCaseRaw, promptRaw, promptID,
			providerRaw, latencyMs, cost, responseRaw, errStr, failureReason,
			success, score, gradingRaw, namedRaw, metadataRaw, rowCreatedAt,
		)
		var key promptfooGroupKey
		var resInput ResultInput
		if rowFault != nil {
			if len(activeOrder) > 0 {
				key = activeOrder[0]
			}
			nan := math.NaN()
			resInput = ResultInput{
				Ordinal: &ord,
				Cost:    &nan,
			}
		} else {
			key, resInput = mapPromptfooResultRow(rowObj, ord, promptMetas, obs)
		}

		if _, exists := buffers[key]; !exists {
			activeOrder = append(activeOrder, key)
		}
		buffers[key] = append(buffers[key], resInput)
		if len(buffers[key]) >= MaxResultsPerRecord {
			if fErr := flushGroup(key, len(activeOrder) > 1 || len(promptMetas) > 1); fErr != nil {
				return totalRows, fErr
			}
		}
	}
	if err := rows.Err(); err != nil {
		return totalRows, fmt.Errorf("%w: iterate Promptfoo eval_results: %w", ErrInvalidContainer, err)
	}

	multiGroup := len(activeOrder) > 1
	for _, key := range activeOrder {
		if fErr := flushGroup(key, multiGroup); fErr != nil {
			return totalRows, fErr
		}
	}
	return totalRows, nil
}

func buildPromptfooRowValueFromSQLite(
	id sql.NullString,
	promptIdx, testIdx sql.NullInt64,
	testCaseRaw, promptRaw, promptID, providerRaw sql.NullString,
	latencyMs, cost sql.NullFloat64,
	responseRaw, errStr sql.NullString,
	failureReason, success any,
	score sql.NullFloat64,
	gradingRaw, namedRaw, metadataRaw sql.NullString,
	rowCreatedAt any,
) (Value, error) {
	m := map[string]Value{}
	if id.Valid && strings.TrimSpace(id.String) != "" {
		m["id"] = StringValue(id.String)
	}
	if promptIdx.Valid {
		m["promptIdx"] = Int64Value(promptIdx.Int64)
	}
	if testIdx.Valid {
		m["testIdx"] = Int64Value(testIdx.Int64)
	}
	if promptID.Valid && strings.TrimSpace(promptID.String) != "" {
		m["promptId"] = StringValue(promptID.String)
	}
	if latencyMs.Valid {
		m["latencyMs"] = Float64Value(latencyMs.Float64)
	}
	if cost.Valid {
		m["cost"] = Float64Value(cost.Float64)
	}
	if errStr.Valid && strings.TrimSpace(errStr.String) != "" {
		m["error"] = StringValue(errStr.String)
	}
	if score.Valid {
		m["score"] = Float64Value(score.Float64)
	}
	if b, ok := parseSQLiteBool(success); ok {
		m["success"] = BoolValue(b)
	}
	if fr, ok := parseSQLiteInt(failureReason); ok {
		m["failureReason"] = Int64Value(fr)
	}
	if ts := parseSQLiteAnyTimestamp(rowCreatedAt); ts != nil {
		m["createdAt"] = Int64Value(int64(*ts))
	}

	parseJSONCol := func(key string, raw sql.NullString, allowPlainText bool) error {
		if !raw.Valid || strings.TrimSpace(raw.String) == "" {
			return nil
		}
		v, err := DecodeJSONValue([]byte(raw.String))
		if err != nil {
			if allowPlainText {
				m[key] = StringValue(raw.String)
				return nil
			}
			return fmt.Errorf("%s: %w", key, err)
		}
		m[key] = v
		return nil
	}

	if err := parseJSONCol("testCase", testCaseRaw, false); err != nil {
		return Unrecorded(), err
	}
	if err := parseJSONCol("prompt", promptRaw, true); err != nil {
		return Unrecorded(), err
	}
	if err := parseJSONCol("provider", providerRaw, true); err != nil {
		return Unrecorded(), err
	}
	if err := parseJSONCol("response", responseRaw, true); err != nil {
		return Unrecorded(), err
	}
	if err := parseJSONCol("gradingResult", gradingRaw, false); err != nil {
		return Unrecorded(), err
	}
	if err := parseJSONCol("namedScores", namedRaw, false); err != nil {
		return Unrecorded(), err
	}
	if err := parseJSONCol("metadata", metadataRaw, false); err != nil {
		return Unrecorded(), err
	}
	return MapValue(m), nil
}

func mapPromptfooResultRow(row Value, defaultOrdinal uint64, promptMetas []promptfooPromptMeta, defaultObs uint64) (promptfooGroupKey, ResultInput) {
	if row.Kind() != KindMap {
		nan := math.NaN()
		return promptfooGroupKey{}, ResultInput{Ordinal: &defaultOrdinal, Cost: &nan}
	}

	promptIdx := OptUint64(row.Field("promptIdx", "prompt_idx"))
	var matchedMeta *promptfooPromptMeta
	if promptIdx != nil && int(*promptIdx) < len(promptMetas) {
		matchedMeta = &promptMetas[int(*promptIdx)]
	}

	model := extractPromptfooProviderLabel(row.Field("provider"))
	if model == "" && matchedMeta != nil {
		model = matchedMeta.provider
	}

	promptVariant := extractPromptfooVariantLabel(row.Field("prompt"), row.Field("promptId", "prompt_id"), promptIdx, matchedMeta)
	groupKey := promptfooGroupKey{model: model, promptVariant: promptVariant}

	testCase := row.Field("testCase", "test", "test_case")
	vars := firstRecorded(row.NonNullField("vars"), testCase.NonNullField("vars"))
	promptField := row.Field("prompt")
	inputVal := vars
	if !inputVal.IsRecorded() {
		if promptField.Kind() == KindMap {
			inputVal = firstRecorded(promptField.NonNullField("raw", "label"))
		} else if promptField.IsRecorded() && promptField.Kind() != KindNull {
			inputVal = promptField
		}
	}

	targetVal := extractPromptfooExpectedTarget(testCase)
	caseIDStr := firstString(
		testCase.Field("metadata").Field("id", "case_id", "task_id"),
		testCase.Field("id"),
	)
	testOrd := OptUint64(row.Field("testIdx", "test_idx"))
	if testOrd == nil {
		ordCopy := defaultOrdinal
		testOrd = &ordCopy
	}
	var caseOrdinal *uint64
	if caseIDStr == nil {
		caseOrdinal = testOrd
	}
	caseName := OptString(testCase.Field("description", "name"))
	caseMeta := testCase.NonNullField("metadata", "options")

	caseInput := CaseInput{
		SourceCaseID: CleanOptionalID(caseIDStr),
		Ordinal:      caseOrdinal,
		Name:         caseName,
		Input:        inputVal,
		Target:       targetVal,
		Metadata:     caseMeta,
	}

	sourceResultID := CleanOptionalID(OptString(row.Field("id")))
	resp := row.Field("response")
	var outputVal Value
	if resp.Kind() == KindMap {
		outputVal = firstRecorded(resp.NonNullField("output", "text", "content"))
	} else if resp.IsRecorded() && resp.Kind() != KindNull {
		outputVal = resp
	}
	if !outputVal.IsRecorded() {
		outputVal = row.NonNullField("output")
	}

	dur := ParseMillisToNanos(firstRecorded(
		row.NonNullField("latencyMs", "latency_ms"),
		resp.NonNullField("latencyMs", "latency_ms"),
	))

	tokUsage := firstRecorded(
		resp.NonNullField("tokenUsage", "token_usage"),
		row.NonNullField("tokenUsage", "token_usage"),
	)
	inTok := OptUint64(tokUsage.Field("prompt", "input", "promptTokens", "input_tokens"))
	outTok := OptUint64(tokUsage.Field("completion", "output", "completionTokens", "output_tokens"))
	totTok := OptUint64(tokUsage.Field("total", "totalTokens", "total_tokens"))

	cost := OptFloat64(firstRecorded(row.NonNullField("cost"), resp.NonNullField("cost")))
	var costCurrency *string
	if cost != nil {
		costCurrency = OptString(row.Field("costCurrency", "cost_currency", "currency"))
		if costCurrency == nil {
			usd := "USD"
			costCurrency = &usd
		}
	}

	errMsg := firstString(row.Field("error"), resp.Field("error"))
	success := OptBool(row.Field("success"))
	failureReason, hasFailureReason := row.Field("failureReason", "failure_reason").AsInt64()

	var status *string
	if (hasFailureReason && failureReason == 2) || (errMsg != nil && (success == nil || !*success)) {
		// In Promptfoo, ResultFailureReason.ERROR == 2, whereas ASSERT == 1 is an assertion failure.
		if hasFailureReason && failureReason == 1 {
			st := "failed"
			status = &st
		} else {
			st := "error"
			status = &st
		}
	} else if success != nil {
		if *success {
			st := "passed"
			status = &st
		} else {
			st := "failed"
			status = &st
		}
	} else {
		st := "completed"
		status = &st
	}

	grades := extractPromptfooGrades(row)
	steps := extractPromptfooSteps(resp, row)

	rowMeta := row.Field("metadata")
	respMeta := resp.Field("metadata")
	traceID := firstString(
		row.Field("traceId", "trace_id"),
		rowMeta.Field("traceId", "trace_id"),
		respMeta.Field("traceId", "trace_id"),
	)
	spanHex, spanNum := extractSpanLink(firstRecorded(
		row.NonNullField("spanId", "span_id"),
		rowMeta.NonNullField("spanId", "span_id"),
		respMeta.NonNullField("spanId", "span_id"),
	))
	if traceID == nil {
		if tp := firstString(rowMeta.Field("traceparent"), respMeta.Field("traceparent")); tp != nil {
			tID, sID := parseW3CTraceparent(*tp)
			traceID = tID
			if spanHex == nil && spanNum == nil {
				spanHex = sID
			}
		}
	}

	obsPtr := ParseTimestampNanos(row.Field("createdAt", "timestamp"))
	if obsPtr == nil && defaultObs > 0 {
		o := defaultObs
		obsPtr = &o
	}

	extrasMap := map[string]Value{}
	if rowMeta.IsRecorded() && rowMeta.Kind() != KindNull {
		extrasMap["metadata"] = rowMeta
	}
	if cached := tokUsage.NonNullField("cached", "numRequests"); cached.IsRecorded() {
		extrasMap["token_usage_details"] = tokUsage
	}
	if guardrails := resp.NonNullField("guardrails"); guardrails.IsRecorded() {
		extrasMap["guardrails"] = guardrails
	}
	var extras Value
	if len(extrasMap) > 0 {
		extras = MapValue(extrasMap)
	}

	return groupKey, ResultInput{
		Case:              caseInput,
		SourceResultID:    sourceResultID,
		Ordinal:           testOrd,
		Status:            status,
		ErrorMessage:      errMsg,
		Output:            outputVal,
		ObservedTimestamp: obsPtr,
		Duration:          dur,
		InputTokens:       inTok,
		OutputTokens:      outTok,
		TotalTokens:       totTok,
		Cost:              cost,
		CostCurrency:      costCurrency,
		TraceID:           traceID,
		SpanIDHex:         spanHex,
		SpanID:            spanNum,
		Extras:            extras,
		Grades:            grades,
		Steps:             steps,
	}
}

func extractPromptfooGrades(row Value) []GradeInput {
	var grades []GradeInput
	grading := row.Field("gradingResult", "grading_result")
	topScore := OptFloat64(firstRecorded(grading.NonNullField("score"), row.NonNullField("score")))
	topPass := OptBool(firstRecorded(grading.NonNullField("pass"), row.NonNullField("success")))
	topReason := OptString(grading.Field("reason"))

	if grading.Kind() == KindMap || topScore != nil || topPass != nil {
		name := "overall"
		grader := OptString(grading.Field("assertion").Field("type"))
		var extras Value
		if grading.Kind() == KindMap {
			if tok := grading.NonNullField("tokensUsed"); tok.IsRecorded() {
				extras = MapValue(map[string]Value{"tokensUsed": tok})
			}
		}
		grades = append(grades, GradeInput{
			Name:        &name,
			Grader:      grader,
			Passed:      topPass,
			Score:       topScore,
			Explanation: topReason,
			Extras:      extras,
		})
	}

	emittedMetric := map[string]bool{}
	if comps, ok := grading.Field("componentResults").AsArray(); ok {
		for idx, comp := range comps {
			assertion := comp.Field("assertion")
			grader := OptString(assertion.Field("type"))
			metricName := OptString(assertion.Field("metric"))
			if metricName == nil {
				if grader != nil {
					metricName = grader
				} else {
					fallback := fmt.Sprintf("assertion_%d", idx+1)
					metricName = &fallback
				}
			} else {
				emittedMetric[*metricName] = true
			}
			grades = append(grades, GradeInput{
				Name:        metricName,
				Grader:      grader,
				Passed:      OptBool(comp.Field("pass")),
				Score:       OptFloat64(comp.Field("score")),
				Explanation: OptString(comp.Field("reason")),
			})
		}
	}

	if named, ok := firstRecorded(row.NonNullField("namedScores", "named_scores"), grading.NonNullField("namedScores")).AsMap(); ok {
		for _, k := range sortedMapKeys(named) {
			if emittedMetric[k] {
				continue
			}
			if s := OptFloat64(named[k]); s != nil {
				name := k
				grades = append(grades, GradeInput{
					Name:  &name,
					Score: s,
				})
			}
		}
	}
	return grades
}

func extractPromptfooSteps(resp, row Value) []StepInput {
	rawCalls, ok := firstRecorded(resp.Field("toolCalls", "functionCall"), row.Field("toolCalls")).AsArray()
	if !ok || len(rawCalls) == 0 {
		return nil
	}
	steps := make([]StepInput, 0, len(rawCalls))
	for i, tc := range rawCalls {
		ord := uint64(i)
		kind := "tool"
		fn := tc.Field("function")
		name := firstString(tc.Field("name"), fn.Field("name"))
		args := firstRecorded(tc.NonNullField("arguments", "args", "input"), fn.NonNullField("arguments"))
		out := tc.NonNullField("output", "result")
		id := CleanOptionalID(OptString(tc.Field("id", "tool_call_id")))
		steps = append(steps, StepInput{
			SourceStepID: id,
			Ordinal:      &ord,
			Kind:         &kind,
			Name:         name,
			Input:        args,
			Output:       out,
		})
	}
	return steps
}

func extractPromptfooEvaluation(doc, config, summary Value, fileStem string, evalID *string) string {
	for _, candidate := range []Value{
		doc.Field("description"),
		config.Field("description"),
		summary.Field("description"),
	} {
		if s := OptString(candidate); s != nil {
			return *s
		}
	}
	if strings.TrimSpace(fileStem) != "" {
		return strings.TrimSpace(fileStem)
	}
	if evalID != nil {
		return *evalID
	}
	return "promptfoo"
}

func extractPromptfooProviderLabel(provider Value) string {
	if s := OptString(provider); s != nil {
		return *s
	}
	if provider.Kind() == KindMap {
		if s := firstString(provider.Field("label"), provider.Field("id")); s != nil {
			return *s
		}
	}
	return ""
}

func extractPromptfooVariantLabel(promptVal, promptIDVal Value, promptIdx *uint64, meta *promptfooPromptMeta) string {
	if promptVal.Kind() == KindMap {
		if s := firstString(promptVal.Field("label"), promptVal.Field("id")); s != nil {
			return *s
		}
	}
	if s := OptString(promptIDVal); s != nil {
		return *s
	}
	if meta != nil {
		if meta.label != "" {
			return meta.label
		}
		if meta.id != "" {
			return meta.id
		}
	}
	if promptIdx != nil && *promptIdx > 0 {
		return fmt.Sprintf("prompt_%d", *promptIdx)
	}
	return ""
}

func extractPromptfooExpectedTarget(testCase Value) Value {
	if testCase.Kind() != KindMap {
		return Unrecorded()
	}
	if exp := testCase.NonNullField("expected", "target"); exp.IsRecorded() {
		return exp
	}
	assertArr, ok := testCase.Field("assert").AsArray()
	if !ok || len(assertArr) == 0 {
		return Unrecorded()
	}
	if len(assertArr) == 1 {
		if val := assertArr[0].NonNullField("value"); val.IsRecorded() {
			return val
		}
	}
	return testCase.Field("assert")
}

func parsePromptfooPrompts(promptsVal Value) []promptfooPromptMeta {
	arr, ok := promptsVal.AsArray()
	if !ok {
		return nil
	}
	out := make([]promptfooPromptMeta, 0, len(arr))
	for _, p := range arr {
		pm := promptfooPromptMeta{
			raw:      derefTrim(OptString(p.Field("raw"))),
			label:    derefTrim(OptString(p.Field("label", "display"))),
			id:       derefTrim(OptString(p.Field("id"))),
			provider: derefTrim(OptString(p.Field("provider"))),
		}
		metrics := p.Field("metrics")
		if metrics.Kind() == KindMap {
			tok := metrics.Field("tokenUsage")
			pm.inputTokens = OptUint64(tok.Field("prompt", "input"))
			pm.outputTokens = OptUint64(tok.Field("completion", "output"))
			pm.totalTokens = OptUint64(tok.Field("total"))
			pm.cost = OptFloat64(metrics.Field("cost", "totalCost"))

			if score := OptFloat64(metrics.Field("score")); score != nil {
				name := "score"
				pm.summaryGrades = append(pm.summaryGrades, GradeInput{Name: &name, Score: score})
			}
			if named, ok := metrics.Field("namedScores").AsMap(); ok {
				for _, k := range sortedMapKeys(named) {
					if s := OptFloat64(named[k]); s != nil {
						name := k
						pm.summaryGrades = append(pm.summaryGrades, GradeInput{Name: &name, Score: s})
					}
				}
			}
		}
		out = append(out, pm)
	}
	return out
}

func extractPromptfooPlannedCases(config Value) []CaseInput {
	tests, ok := config.Field("tests").AsArray()
	if !ok || len(tests) == 0 {
		return nil
	}
	cases := make([]CaseInput, 0, len(tests))
	for i, tc := range tests {
		if tc.Kind() != KindMap {
			continue
		}
		ord := uint64(i)
		caseID := firstString(tc.Field("metadata").Field("id", "case_id"), tc.Field("id"))
		var caseOrd *uint64
		if caseID == nil {
			caseOrd = &ord
		}
		cases = append(cases, CaseInput{
			SourceCaseID: CleanOptionalID(caseID),
			Ordinal:      caseOrd,
			Name:         OptString(tc.Field("description", "name")),
			Input:        tc.NonNullField("vars"),
			Target:       extractPromptfooExpectedTarget(tc),
			Metadata:     tc.NonNullField("metadata"),
		})
	}
	return cases
}

func extractPromptfooMetadata(doc, summary Value) Value {
	m := map[string]Value{}
	if v := doc.NonNullField("metadata", "author", "version"); v.IsRecorded() {
		m["document"] = v
	}
	if st := summary.NonNullField("stats"); st.IsRecorded() {
		m["stats"] = st
	}
	if v := summary.NonNullField("version"); v.IsRecorded() {
		m["schema_version"] = v
	}
	if len(m) == 0 {
		return Unrecorded()
	}
	return MapValue(m)
}

func extractPromptfooLegacyTableRows(tableVal Value) []Value {
	if tableVal.Kind() != KindMap {
		return nil
	}
	head := tableVal.Field("head")
	prompts, _ := head.Field("prompts").AsArray()
	varNames, _ := head.Field("vars").AsArray()
	body, ok := tableVal.Field("body").AsArray()
	if !ok || len(body) == 0 {
		return nil
	}
	var out []Value
	for testIdx, bodyRow := range body {
		outputs, ok := bodyRow.Field("outputs").AsArray()
		if !ok {
			continue
		}
		varsMap := map[string]Value{}
		if varVals, hasVars := bodyRow.Field("vars").AsArray(); hasVars {
			for vIdx, vv := range varVals {
				key := fmt.Sprintf("var_%d", vIdx)
				if vIdx < len(varNames) {
					if vn := OptString(varNames[vIdx]); vn != nil {
						key = *vn
					}
				}
				varsMap[key] = vv
			}
		}
		for pIdx, cell := range outputs {
			if cell.Kind() != KindMap {
				continue
			}
			rowMap := mustAsMap(cell)
			rowMap["testIdx"] = Int64Value(int64(testIdx))
			rowMap["promptIdx"] = Int64Value(int64(pIdx))
			if len(varsMap) > 0 && !cell.Field("vars").IsRecorded() {
				rowMap["vars"] = MapValue(varsMap)
			}
			if tc := bodyRow.NonNullField("test"); tc.IsRecorded() && !cell.Field("testCase").IsRecorded() {
				rowMap["testCase"] = tc
			}
			if pIdx < len(prompts) {
				p := prompts[pIdx]
				if !cell.Field("provider").IsRecorded() {
					if prov := p.NonNullField("provider"); prov.IsRecorded() {
						rowMap["provider"] = prov
					}
				}
				if !cell.Field("prompt").IsRecorded() {
					rowMap["prompt"] = p
				}
			}
			if !cell.Field("response").IsRecorded() {
				if text := cell.NonNullField("text"); text.IsRecorded() {
					rowMap["response"] = MapValue(map[string]Value{"output": text})
				}
			}
			if !cell.Field("success").IsRecorded() {
				if pass := cell.NonNullField("pass"); pass.IsRecorded() {
					rowMap["success"] = pass
				}
			}
			out = append(out, MapValue(rowMap))
		}
	}
	return out
}

func buildPromptfooHeaderOnlyBatches(
	evaluation string,
	evalID *string,
	sourcePath *string,
	config, meta Value,
	obs uint64,
	createdNanos *uint64,
	promptMetas []promptfooPromptMeta,
	plannedCases []CaseInput,
) []ExperimentBatch {
	if len(promptMetas) == 0 {
		return []ExperimentBatch{{
			Evaluation:        evaluation,
			Name:              evaluation,
			Source:            "promptfoo",
			SourceEvalID:      evalID,
			SourcePath:        sourcePath,
			Config:            config,
			Metadata:          meta,
			ObservedTimestamp: obs,
			StartTime:         createdNanos,
			Cases:             plannedCases,
		}}
	}
	multi := len(promptMetas) > 1
	batches := make([]ExperimentBatch, 0, len(promptMetas))
	for _, pm := range promptMetas {
		variant := pm.label
		if variant == "" {
			variant = pm.id
		}
		key := promptfooGroupKey{model: pm.provider, promptVariant: variant}
		expName := evaluation
		if suffix := formatPromptfooGroupSuffix(key, multi); suffix != "" {
			expName = evaluation + " (" + suffix + ")"
		}
		batch := ExperimentBatch{
			Evaluation:        evaluation,
			Name:              expName,
			Source:            "promptfoo",
			SourceEvalID:      evalID,
			SourcePath:        sourcePath,
			Model:             optNonEmpty(pm.provider),
			PromptVariant:     optNonEmpty(variant),
			Config:            config,
			Metadata:          meta,
			ObservedTimestamp: obs,
			StartTime:         createdNanos,
			Cases:             plannedCases,
			SummaryGrades:     pm.summaryGrades,
			InputTokens:       pm.inputTokens,
			OutputTokens:      pm.outputTokens,
			TotalTokens:       pm.totalTokens,
		}
		if pm.cost != nil {
			usd := "USD"
			batch.Cost = pm.cost
			batch.CostCurrency = &usd
		}
		batches = append(batches, batch)
	}
	return batches
}

func buildPromptfooGroupedBatches(
	evaluation string,
	evalID *string,
	sourcePath *string,
	config, meta Value,
	obs uint64,
	createdNanos *uint64,
	promptMetas []promptfooPromptMeta,
	plannedCases []CaseInput,
	order []promptfooGroupKey,
	grouped map[promptfooGroupKey][]ResultInput,
) []ExperimentBatch {
	multi := len(order) > 1
	batches := make([]ExperimentBatch, 0, len(order))
	for _, key := range order {
		expName := evaluation
		if suffix := formatPromptfooGroupSuffix(key, multi); suffix != "" {
			expName = evaluation + " (" + suffix + ")"
		}
		batch := ExperimentBatch{
			Evaluation:        evaluation,
			Name:              expName,
			Source:            "promptfoo",
			SourceEvalID:      evalID,
			SourcePath:        sourcePath,
			Model:             optNonEmpty(key.model),
			PromptVariant:     optNonEmpty(key.promptVariant),
			Config:            config,
			Metadata:          meta,
			ObservedTimestamp: obs,
			StartTime:         createdNanos,
			Cases:             plannedCases,
			Results:           grouped[key],
		}
		applyPromptfooMetaToHeader(&batch, key, promptMetas)
		batches = append(batches, batch)
	}
	return batches
}

func applyPromptfooMetaToHeader(batch *ExperimentBatch, key promptfooGroupKey, promptMetas []promptfooPromptMeta) {
	for _, pm := range promptMetas {
		variant := pm.label
		if variant == "" {
			variant = pm.id
		}
		if (pm.provider == "" || pm.provider == key.model) && (variant == "" || variant == key.promptVariant) {
			if len(pm.summaryGrades) > 0 {
				batch.SummaryGrades = pm.summaryGrades
			}
			batch.InputTokens = pm.inputTokens
			batch.OutputTokens = pm.outputTokens
			batch.TotalTokens = pm.totalTokens
			if pm.cost != nil {
				usd := "USD"
				batch.Cost = pm.cost
				batch.CostCurrency = &usd
			}
			return
		}
	}
}

func formatPromptfooGroupSuffix(key promptfooGroupKey, multi bool) string {
	if !multi {
		return ""
	}
	if key.model != "" && key.promptVariant != "" && key.model != key.promptVariant {
		return key.model + " / " + key.promptVariant
	}
	if key.model != "" {
		return key.model
	}
	return key.promptVariant
}

func parseW3CTraceparent(raw string) (*string, *string) {
	parts := strings.Split(strings.TrimSpace(raw), "-")
	if len(parts) != 4 || len(parts[1]) != 32 || len(parts[2]) != 16 {
		return nil, nil
	}
	tid := parts[1]
	sid := parts[2]
	return &tid, &sid
}

func parseSQLiteAnyTimestamp(raw any) *uint64 {
	switch v := raw.(type) {
	case nil:
		return nil
	case int64:
		if v <= 0 {
			return nil
		}
		return epochIntToNanos(uint64(v))
	case float64:
		return epochFloatToNanos(v)
	case string:
		return ParseTimestampNanos(StringValue(v))
	case []byte:
		return ParseTimestampNanos(StringValue(string(v)))
	default:
		return nil
	}
}

func parseSQLiteBool(raw any) (bool, bool) {
	switch v := raw.(type) {
	case bool:
		return v, true
	case int64:
		return v != 0, true
	case float64:
		return v != 0, true
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(v))
		if err == nil {
			return b, true
		}
	}
	return false, false
}

func parseSQLiteInt(raw any) (int64, bool) {
	switch v := raw.(type) {
	case int64:
		return v, true
	case float64:
		return int64(v), true
	case string:
		i, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err == nil {
			return i, true
		}
	}
	return 0, false
}
