//go:build evals

package evals

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	maxInspectSQLiteAttachmentRows  int   = 50_000
	maxInspectSQLiteAttachmentBytes int64 = 32 << 20
	maxInspectSQLiteEventRows       int   = 200_000
	maxInspectSQLiteEventBytes      int64 = 128 << 20
)

func wrapSQLiteContainerErr(ctx context.Context, prefix string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, ErrInvalidContainer) {
		return err
	}
	return fmt.Errorf("%w: %s: %w", ErrInvalidContainer, prefix, err)
}

// sqliteTableNames returns ordinary B-tree user table names in sqlite_schema, excluding SQLite virtual tables.
func sqliteTableNames(ctx context.Context, db *sql.DB) (map[string]bool, error) {
	rows, err := db.QueryContext(
		ctx,
		`select name from sqlite_schema where type = 'table' and coalesce(rootpage, 0) > 0 and lower(coalesce(sql, '')) not like 'create virtual table%'`,
	)
	if err != nil {
		return nil, wrapSQLiteContainerErr(ctx, "query sqlite_schema", err)
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, wrapSQLiteContainerErr(ctx, "scan sqlite_schema", err)
		}
		tables[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, wrapSQLiteContainerErr(ctx, "iterate sqlite_schema", err)
	}
	return tables, nil
}

// sqliteTableColumns returns the existing column set for a verified non-virtual table name.
func sqliteTableColumns(ctx context.Context, db *sql.DB, tableName string) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `select name from pragma_table_info(?)`, tableName)
	if err != nil {
		return nil, wrapSQLiteContainerErr(ctx, "inspect columns of "+tableName, err)
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, wrapSQLiteContainerErr(ctx, "scan column of "+tableName, err)
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, wrapSQLiteContainerErr(ctx, "iterate columns of "+tableName, err)
	}
	return cols, nil
}

func firstPresentColumn(cols map[string]bool, candidates ...string) string {
	for _, c := range candidates {
		if cols[c] {
			return c
		}
	}
	return ""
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
		return wrapSQLiteContainerErr(ctx, "open Promptfoo SQLite", err)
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
		return wrapSQLiteContainerErr(ctx, "query Promptfoo evals", err)
	}
	var headers []evalHeaderRow
	for rows.Next() {
		var h evalHeaderRow
		if scanErr := rows.Scan(&h.id, &h.createdAt, &h.author, &h.description, &h.configRaw, &h.promptsRaw, &h.resultsRaw); scanErr != nil {
			_ = rows.Close()
			return wrapSQLiteContainerErr(ctx, "scan Promptfoo evals", scanErr)
		}
		headers = append(headers, h)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return wrapSQLiteContainerErr(ctx, "iterate Promptfoo evals", err)
	}
	_ = rows.Close()

	for _, h := range headers {
		if err := ctx.Err(); err != nil {
			return err
		}
		var configVal, promptsVal, legacyResultsVal Value
		if h.configRaw.Valid && strings.TrimSpace(h.configRaw.String) != "" {
			v, decErr := DecodeJSONValue([]byte(h.configRaw.String))
			if decErr != nil {
				return fmt.Errorf("%w: decode Promptfoo evals.config for %q: %w", ErrInvalidContainer, h.id, decErr)
			}
			configVal = v
		}
		if h.promptsRaw.Valid && strings.TrimSpace(h.promptsRaw.String) != "" {
			v, decErr := DecodeJSONValue([]byte(h.promptsRaw.String))
			if decErr != nil {
				return fmt.Errorf("%w: decode Promptfoo evals.prompts for %q: %w", ErrInvalidContainer, h.id, decErr)
			}
			promptsVal = v
		}
		if h.resultsRaw.Valid && strings.TrimSpace(h.resultsRaw.String) != "" {
			v, decErr := DecodeJSONValue([]byte(h.resultsRaw.String))
			if decErr != nil {
				return fmt.Errorf("%w: decode Promptfoo evals.results for %q: %w", ErrInvalidContainer, h.id, decErr)
			}
			legacyResultsVal = v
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
			if mapErr != nil {
				return mapErr
			}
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

func preScanPromptfooSQLiteGroups(
	ctx context.Context,
	db *sql.DB,
	resCols map[string]bool,
	rawEvalID string,
	promptMetas []promptfooPromptMeta,
) (bool, int, *promptfooGroupKey, error) {
	colExpr := func(name string) string {
		if resCols[name] {
			return name
		}
		return "null"
	}
	q := "select distinct " + strings.Join([]string{
		colExpr("prompt_idx"),
		colExpr("prompt_id"),
		colExpr("prompt"),
		colExpr("provider"),
	}, ", ") + " from eval_results where eval_id = ?"

	rows, err := db.QueryContext(ctx, q, rawEvalID)
	if err != nil {
		return false, 0, nil, wrapSQLiteContainerErr(ctx, "pre-scan Promptfoo eval_results groups", err)
	}
	defer rows.Close()

	groups := map[promptfooGroupKey]bool{}
	providers := map[string]bool{}
	var firstGroup *promptfooGroupKey

	decodeLooseTextOrJSON := func(raw sql.NullString) Value {
		if !raw.Valid || strings.TrimSpace(raw.String) == "" {
			return Unrecorded()
		}
		if v, decErr := DecodeJSONValue([]byte(raw.String)); decErr == nil {
			return v
		}
		return StringValue(raw.String)
	}

	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return false, 0, nil, err
		}
		var (
			pIdx        sql.NullInt64
			pID         sql.NullString
			promptRaw   sql.NullString
			providerRaw sql.NullString
		)
		if scanErr := rows.Scan(&pIdx, &pID, &promptRaw, &providerRaw); scanErr != nil {
			return false, 0, nil, wrapSQLiteContainerErr(ctx, "scan Promptfoo group pre-scan", scanErr)
		}
		m := map[string]Value{}
		if pIdx.Valid {
			m["promptIdx"] = Int64Value(pIdx.Int64)
		}
		if pID.Valid && strings.TrimSpace(pID.String) != "" {
			m["promptId"] = StringValue(pID.String)
		}
		if pv := decodeLooseTextOrJSON(promptRaw); pv.IsRecorded() {
			m["prompt"] = pv
		}
		if prov := decodeLooseTextOrJSON(providerRaw); prov.IsRecorded() {
			m["provider"] = prov
		}
		key := extractPromptfooRowGroupKey(MapValue(m), promptMetas)
		if firstGroup == nil {
			kCopy := key
			firstGroup = &kCopy
		}
		groups[key] = true
		if key.model != "" {
			providers[key.model] = true
		}
	}
	if err := rows.Err(); err != nil {
		return false, 0, nil, wrapSQLiteContainerErr(ctx, "iterate Promptfoo group pre-scan", err)
	}
	multiGroup := len(groups) > 1 || (len(groups) == 0 && len(promptMetas) > 1)
	return multiGroup, len(providers), firstGroup, nil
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
	globalMultiGroup, distinctProviders, fallbackGroup, preErr := preScanPromptfooSQLiteGroups(ctx, db, resCols, rawEvalID, promptMetas)
	if preErr != nil {
		return 0, preErr
	}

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
		return 0, wrapSQLiteContainerErr(ctx, "query Promptfoo eval_results", err)
	}
	defer rows.Close()

	totalRows := 0
	sentHeader := map[promptfooGroupKey]bool{}
	var activeOrder []promptfooGroupKey
	buffers := map[promptfooGroupKey][]ResultInput{}

	flushGroup := func(key promptfooGroupKey) error {
		chunk := buffers[key]
		if len(chunk) == 0 {
			return nil
		}
		buffers[key] = nil
		firstForGroup := !sentHeader[key]
		sentHeader[key] = true

		expName := evaluation
		if suffix := formatPromptfooGroupSuffix(key, globalMultiGroup); suffix != "" {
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
			applyPromptfooMetaToHeader(&batch, key, promptMetas, distinctProviders)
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
			return totalRows, wrapSQLiteContainerErr(ctx, "scan Promptfoo eval_results", scanErr)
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
			} else if fallbackGroup != nil {
				key = *fallbackGroup
			}
			resInput = ResultInput{
				Ordinal:  &ord,
				RowError: rowFault,
			}
		} else {
			key, resInput = mapPromptfooResultRow(rowObj, ord, promptMetas, obs)
		}

		if _, exists := buffers[key]; !exists {
			activeOrder = append(activeOrder, key)
		}
		buffers[key] = append(buffers[key], resInput)
		if len(buffers[key]) >= MaxResultsPerRecord {
			if fErr := flushGroup(key); fErr != nil {
				return totalRows, fErr
			}
		}
	}
	if err := rows.Err(); err != nil {
		return totalRows, wrapSQLiteContainerErr(ctx, "iterate Promptfoo eval_results", err)
	}

	for _, key := range activeOrder {
		if fErr := flushGroup(key); fErr != nil {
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
		m["createdAt"] = Uint64Value(*ts)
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

func streamInspectSQLite(
	ctx context.Context,
	absPath string,
	fileStem string,
	sourcePath *string,
	observedNanos uint64,
	emit func(ExperimentBatch) error,
) error {
	db, err := OpenSQLiteReadOnly(ctx, absPath)
	if err != nil {
		return wrapSQLiteContainerErr(ctx, "open Inspect SQLite", err)
	}
	defer db.Close()

	tables, err := sqliteTableNames(ctx, db)
	if err != nil {
		return err
	}

	if tables["eval_logs"] {
		cols, colErr := sqliteTableColumns(ctx, db, "eval_logs")
		if colErr != nil {
			return colErr
		}
		jsonCol := firstPresentColumn(cols, "data", "log", "json", "payload", "header")
		if jsonCol == "" {
			return fmt.Errorf("%w: Inspect eval_logs table has no JSON column", ErrInvalidContainer)
		}
		rows, qErr := db.QueryContext(ctx, "select "+jsonCol+" from eval_logs order by rowid asc")
		if qErr != nil {
			return wrapSQLiteContainerErr(ctx, "query eval_logs", qErr)
		}
		defer rows.Close()
		for rows.Next() {
			if err := ctx.Err(); err != nil {
				return err
			}
			var raw sql.NullString
			if sErr := rows.Scan(&raw); sErr != nil {
				return wrapSQLiteContainerErr(ctx, "scan eval_logs", sErr)
			}
			if !raw.Valid || strings.TrimSpace(raw.String) == "" {
				continue
			}
			if int64(len(raw.String)) > maxSingleJSONFileBytes {
				return fmt.Errorf("%w: eval_logs row exceeds %d bytes", ErrInvalidContainer, maxSingleJSONFileBytes)
			}
			docVal, decErr := DecodeJSONValue([]byte(raw.String))
			if decErr != nil {
				return fmt.Errorf("%w: decode eval_logs row: %w", ErrInvalidContainer, decErr)
			}
			batch, mapErr := MapInspectDocument(docVal, fileStem, sourcePath, observedNanos)
			if mapErr != nil {
				return mapErr
			}
			if emitErr := emit(batch); emitErr != nil {
				return emitErr
			}
		}
		if err := rows.Err(); err != nil {
			return wrapSQLiteContainerErr(ctx, "iterate eval_logs", err)
		}
		return nil
	}

	if !tables["samples"] {
		return fmt.Errorf("%w: Inspect SQLite database missing samples table", ErrInvalidContainer)
	}

	baseHeader, err := readInspectSQLiteHeader(ctx, db, tables, fileStem, sourcePath, observedNanos)
	if err != nil {
		return err
	}

	attachments := map[string]string{}
	if tables["attachments"] {
		attCols, aErr := sqliteTableColumns(ctx, db, "attachments")
		if aErr != nil {
			return aErr
		}
		if attCols["id"] && attCols["content"] {
			aRows, qErr := db.QueryContext(ctx, "select id, content from attachments")
			if qErr != nil {
				return wrapSQLiteContainerErr(ctx, "query Inspect attachments", qErr)
			}
			var totalAttBytes int64
			var attCount int
			for aRows.Next() {
				if err := ctx.Err(); err != nil {
					_ = aRows.Close()
					return err
				}
				attCount++
				if attCount > maxInspectSQLiteAttachmentRows {
					_ = aRows.Close()
					return fmt.Errorf("%w: Inspect attachments table exceeds %d rows", ErrInvalidContainer, maxInspectSQLiteAttachmentRows)
				}
				var id, content sql.NullString
				if sErr := aRows.Scan(&id, &content); sErr != nil {
					_ = aRows.Close()
					return wrapSQLiteContainerErr(ctx, "scan Inspect attachment", sErr)
				}
				if id.Valid && content.Valid {
					totalAttBytes += int64(len(id.String)) + int64(len(content.String))
					if totalAttBytes > maxInspectSQLiteAttachmentBytes {
						_ = aRows.Close()
						return fmt.Errorf("%w: Inspect attachments table exceeds %d bytes", ErrInvalidContainer, maxInspectSQLiteAttachmentBytes)
					}
					attachments[id.String] = content.String
				}
			}
			if rErr := aRows.Err(); rErr != nil {
				_ = aRows.Close()
				return wrapSQLiteContainerErr(ctx, "iterate Inspect attachments", rErr)
			}
			_ = aRows.Close()
		}
	}

	eventsBySample := map[string][]Value{}
	if tables["events"] {
		evCols, eErr := sqliteTableColumns(ctx, db, "events")
		if eErr != nil {
			return eErr
		}
		sampleRefCol := firstPresentColumn(evCols, "sample_id", "id")
		dataCol := firstPresentColumn(evCols, "data", "event", "json", "payload")
		epochExpr := "1"
		if evCols["epoch"] {
			epochExpr = "coalesce(epoch, 1)"
		}
		if sampleRefCol != "" && dataCol != "" {
			evRows, qErr := db.QueryContext(ctx, "select "+sampleRefCol+", "+epochExpr+", "+dataCol+" from events order by rowid asc")
			if qErr != nil {
				return wrapSQLiteContainerErr(ctx, "query Inspect events", qErr)
			}
			var totalEventBytes int64
			var evCount int
			for evRows.Next() {
				if err := ctx.Err(); err != nil {
					_ = evRows.Close()
					return err
				}
				evCount++
				if evCount > maxInspectSQLiteEventRows {
					_ = evRows.Close()
					return fmt.Errorf("%w: Inspect events table exceeds %d rows", ErrInvalidContainer, maxInspectSQLiteEventRows)
				}
				var sid any
				var epoch int64
				var rawData sql.NullString
				if sErr := evRows.Scan(&sid, &epoch, &rawData); sErr != nil {
					_ = evRows.Close()
					return wrapSQLiteContainerErr(ctx, "scan Inspect event", sErr)
				}
				if !rawData.Valid || strings.TrimSpace(rawData.String) == "" {
					continue
				}
				totalEventBytes += int64(len(rawData.String))
				if totalEventBytes > maxInspectSQLiteEventBytes {
					_ = evRows.Close()
					return fmt.Errorf("%w: Inspect events table exceeds %d bytes", ErrInvalidContainer, maxInspectSQLiteEventBytes)
				}
				evVal, decErr := DecodeJSONValue([]byte(rawData.String))
				if decErr != nil {
					_ = evRows.Close()
					return fmt.Errorf("%w: decode Inspect event JSON: %w", ErrInvalidContainer, decErr)
				}
				sidKey := normalizeSQLiteSampleIDKey(sid)
				if sidKey != "" {
					k := sidKey + "#" + strconv.FormatInt(epoch, 10)
					eventsBySample[k] = append(eventsBySample[k], evVal)
				}
			}
			if rErr := evRows.Err(); rErr != nil {
				_ = evRows.Close()
				return wrapSQLiteContainerErr(ctx, "iterate Inspect events", rErr)
			}
			_ = evRows.Close()
		}
	}

	sCols, err := sqliteTableColumns(ctx, db, "samples")
	if err != nil {
		return err
	}
	colOrNull := func(names ...string) string {
		for _, n := range names {
			if sCols[n] {
				return n
			}
		}
		return "null"
	}

	query := "select " + strings.Join([]string{
		colOrNull("id", "sample_id"),
		colOrNull("epoch"),
		colOrNull("data", "sample", "json"),
		colOrNull("summary"),
		colOrNull("input"),
		colOrNull("target"),
		colOrNull("output"),
		colOrNull("scores", "score"),
		colOrNull("metadata"),
		colOrNull("error"),
	}, ", ") + " from samples order by rowid asc"

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return wrapSQLiteContainerErr(ctx, "query Inspect samples", err)
	}
	defer rows.Close()

	sentHeader := false
	buf := make([]ResultInput, 0, MaxResultsPerRecord)
	var nextOrdinal uint64
	runAttachmentBudget := maxArchiveAttachmentExpBytes

	flush := func(forceHeader bool) error {
		if len(buf) == 0 && (!forceHeader || sentHeader) {
			return nil
		}
		var batch ExperimentBatch
		if !sentHeader {
			batch = baseHeader
			sentHeader = true
		} else {
			batch = ExperimentBatch{
				Evaluation:        baseHeader.Evaluation,
				Name:              baseHeader.Name,
				Source:            baseHeader.Source,
				SourceEvalID:      baseHeader.SourceEvalID,
				Model:             baseHeader.Model,
				Agent:             baseHeader.Agent,
				PromptVariant:     baseHeader.PromptVariant,
				ObservedTimestamp: baseHeader.ObservedTimestamp,
			}
		}
		batch.Results = buf
		buf = make([]ResultInput, 0, MaxResultsPerRecord)
		return emit(batch)
	}

	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var (
			rawID      any
			rawEpoch   sql.NullInt64
			dataCol    sql.NullString
			summaryCol sql.NullString
			inputCol   sql.NullString
			targetCol  sql.NullString
			outputCol  sql.NullString
			scoresCol  sql.NullString
			metaCol    sql.NullString
			errCol     sql.NullString
		)
		if scanErr := rows.Scan(
			&rawID, &rawEpoch, &dataCol, &summaryCol, &inputCol, &targetCol, &outputCol, &scoresCol, &metaCol, &errCol,
		); scanErr != nil {
			return wrapSQLiteContainerErr(ctx, "scan Inspect sample row", scanErr)
		}

		ord := nextOrdinal
		nextOrdinal++

		sampleVal, externalEvents, rowErr := buildInspectSampleFromSQLiteRow(
			rawID, rawEpoch, dataCol, summaryCol, inputCol, targetCol, outputCol, scoresCol, metaCol, errCol, eventsBySample, attachments, &runAttachmentBudget,
		)
		if rowErr != nil {
			if runAttachmentBudget < 0 {
				return fmt.Errorf("%w: %w", ErrInvalidContainer, rowErr)
			}
			buf = append(buf, ResultInput{Ordinal: &ord, RowError: rowErr})
		} else {
			buf = append(buf, mapInspectSample(sampleVal, externalEvents, ord, baseHeader.ObservedTimestamp))
		}
		if len(buf) >= MaxResultsPerRecord {
			if fErr := flush(false); fErr != nil {
				return fErr
			}
		}
	}
	if err := rows.Err(); err != nil {
		return wrapSQLiteContainerErr(ctx, "iterate Inspect samples", err)
	}
	return flush(true)
}

func readInspectSQLiteHeader(
	ctx context.Context,
	db *sql.DB,
	tables map[string]bool,
	fileStem string,
	sourcePath *string,
	observedNanos uint64,
) (ExperimentBatch, error) {
	for _, tbl := range []string{"header", "eval", "start", "meta", "metadata"} {
		if !tables[tbl] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return ExperimentBatch{}, err
		}
		cols, err := sqliteTableColumns(ctx, db, tbl)
		if err != nil {
			return ExperimentBatch{}, err
		}
		jsonCol := firstPresentColumn(cols, "data", "header", "json", "value", "eval")
		if jsonCol == "" {
			continue
		}
		var raw sql.NullString
		scanErr := db.QueryRowContext(ctx, "select "+jsonCol+" from "+tbl+" limit 1").Scan(&raw)
		if errors.Is(scanErr, sql.ErrNoRows) {
			continue
		}
		if scanErr != nil {
			return ExperimentBatch{}, wrapSQLiteContainerErr(ctx, "query Inspect "+tbl+" header", scanErr)
		}
		if !raw.Valid || strings.TrimSpace(raw.String) == "" {
			continue
		}
		val, decErr := DecodeJSONValue([]byte(raw.String))
		if decErr != nil || val.Kind() != KindMap {
			if decErr == nil {
				decErr = errors.New("header JSON must be an object")
			}
			return ExperimentBatch{}, fmt.Errorf("%w: invalid Inspect %s JSON: %w", ErrInvalidContainer, tbl, decErr)
		}
		if !val.Field("eval").IsRecorded() && val.Field("eval_id", "task").IsRecorded() {
			val = MapValue(map[string]Value{"eval": val})
		}
		parsed, pErr := parseInspectHeader(val, fileStem, sourcePath, observedNanos)
		if pErr == nil {
			return parsed, nil
		}
	}

	evaluation, evalID := deriveInspectStemIdentity(fileStem)
	return ExperimentBatch{
		Evaluation:        evaluation,
		Name:              fileStem,
		Source:            "inspect_ai",
		SourceEvalID:      evalID,
		SourcePath:        sourcePath,
		ObservedTimestamp: observedNanos,
	}, nil
}

func normalizeSQLiteSampleIDKey(raw any) string {
	switch v := raw.(type) {
	case nil:
		return ""
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		i := int64(v)
		if float64(i) == v {
			return strconv.FormatInt(i, 10)
		}
		return strconv.FormatFloat(v, 'g', -1, 64)
	case string:
		return strings.TrimSpace(v)
	case []byte:
		return strings.TrimSpace(string(v))
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func normalizeValueSampleIDKey(v Value) string {
	switch v.Kind() {
	case KindString:
		s, _ := v.AsString()
		return strings.TrimSpace(s)
	case KindInt64:
		i, _ := v.AsInt64()
		return strconv.FormatInt(i, 10)
	case KindUint64:
		u, _ := v.AsUint64()
		return strconv.FormatUint(u, 10)
	case KindFloat64:
		if u, ok := v.AsUint64(); ok {
			return strconv.FormatUint(u, 10)
		}
		f, _ := v.AsFloat64()
		return strconv.FormatFloat(f, 'g', -1, 64)
	default:
		return ""
	}
}

func buildInspectSampleFromSQLiteRow(
	rawID any,
	rawEpoch sql.NullInt64,
	dataCol, summaryCol, inputCol, targetCol, outputCol, scoresCol, metaCol, errCol sql.NullString,
	eventsBySample map[string][]Value,
	attachments map[string]string,
	runAttachmentBudget *int64,
) (Value, []Value, error) {
	m := map[string]Value{}
	if dataCol.Valid && strings.TrimSpace(dataCol.String) != "" {
		v, err := DecodeJSONValue([]byte(dataCol.String))
		if err != nil || v.Kind() != KindMap {
			if err == nil {
				err = errors.New("sample data column is not a JSON object")
			}
			return Unrecorded(), nil, err
		}
		m = mustAsMap(v)
	} else if summaryCol.Valid && strings.TrimSpace(summaryCol.String) != "" {
		v, err := DecodeJSONValue([]byte(summaryCol.String))
		if err != nil || v.Kind() != KindMap {
			if err == nil {
				err = errors.New("sample summary column is not a JSON object")
			}
			return Unrecorded(), nil, err
		}
		m = mustAsMap(v)
	}

	if _, hasID := m["id"]; !hasID {
		switch idVal := rawID.(type) {
		case int64:
			m["id"] = Int64Value(idVal)
		case float64:
			i := int64(idVal)
			if float64(i) == idVal {
				m["id"] = Int64Value(i)
			} else {
				m["id"] = Float64Value(idVal)
			}
		case string:
			m["id"] = StringValue(idVal)
		case []byte:
			s := string(idVal)
			if iv, pErr := strconv.ParseInt(strings.TrimSpace(s), 10, 64); pErr == nil {
				m["id"] = Int64Value(iv)
			} else {
				m["id"] = StringValue(s)
			}
		}
	}
	epoch := int64(1)
	if rawEpoch.Valid {
		epoch = rawEpoch.Int64
		if _, hasEpoch := m["epoch"]; !hasEpoch {
			m["epoch"] = Int64Value(epoch)
		}
	} else if ep, ok := m["epoch"].AsInt64(); ok {
		epoch = ep
	}

	decodeOptCol := func(field string, col sql.NullString, allowPlainString bool) error {
		if _, exists := m[field]; exists || !col.Valid || strings.TrimSpace(col.String) == "" {
			return nil
		}
		v, err := DecodeJSONValue([]byte(col.String))
		if err != nil {
			if allowPlainString {
				m[field] = StringValue(col.String)
				return nil
			}
			return fmt.Errorf("%s: %w", field, err)
		}
		m[field] = v
		return nil
	}

	if err := decodeOptCol("input", inputCol, true); err != nil {
		return Unrecorded(), nil, err
	}
	if err := decodeOptCol("target", targetCol, true); err != nil {
		return Unrecorded(), nil, err
	}
	if err := decodeOptCol("output", outputCol, true); err != nil {
		return Unrecorded(), nil, err
	}
	if err := decodeOptCol("scores", scoresCol, false); err != nil {
		return Unrecorded(), nil, err
	}
	if err := decodeOptCol("metadata", metaCol, false); err != nil {
		return Unrecorded(), nil, err
	}
	if err := decodeOptCol("error", errCol, true); err != nil {
		return Unrecorded(), nil, err
	}

	sampleIDKey := normalizeSQLiteSampleIDKey(rawID)
	if sampleIDKey == "" {
		sampleIDKey = normalizeValueSampleIDKey(m["id"])
	}
	var rawExternalEvents []Value
	if sampleIDKey != "" {
		rawExternalEvents = eventsBySample[sampleIDKey+"#"+strconv.FormatInt(epoch, 10)]
	}

	return resolveInspectSampleAttachments(MapValue(m), attachments, rawExternalEvents, runAttachmentBudget)
}
