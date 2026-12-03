//go:build evals

package evals

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"strconv"
	"strings"
)

// MapInspectDocument maps a parsed Inspect AI JSON log document into an ExperimentBatch.
func MapInspectDocument(doc Value, fileStem string, sourcePath *string, observedNanos uint64) (ExperimentBatch, error) {
	header, err := parseInspectHeader(doc, fileStem, sourcePath, observedNanos)
	if err != nil {
		return ExperimentBatch{}, err
	}
	reductions := doc.Field("reductions")
	if reductions.Kind() == KindArray {
		mergeInspectReductionsMetadata(&header, reductions)
	}
	if samples, ok := doc.Field("samples").AsArray(); ok {
		results := make([]ResultInput, 0, len(samples))
		for idx, s := range samples {
			results = append(results, mapInspectSample(s, nil, uint64(idx), header.ObservedTimestamp))
		}
		header.Results = results
	}
	return header, nil
}

func streamInspectArchive(
	ctx context.Context,
	rawPath string,
	fileStem string,
	sourcePath *string,
	emit func(ExperimentBatch) error,
) error {
	archive, err := openEvalZipArchive(rawPath)
	if err != nil {
		return err
	}
	defer archive.Close()

	obs := modTimeNanos(archive.info.ModTime())

	var headerBytes []byte
	if archive.hasEntry("header.json") {
		headerBytes, err = archive.readEntry("header.json")
	} else if archive.hasEntry("_journal/start.json") {
		headerBytes, err = archive.readEntry("_journal/start.json")
	} else {
		return fmt.Errorf("%w: Inspect archive missing header.json and _journal/start.json", ErrInvalidContainer)
	}
	if err != nil {
		return err
	}
	headerVal, err := DecodeJSONValue(headerBytes)
	if err != nil {
		return fmt.Errorf("%w: invalid Inspect header JSON: %w", ErrInvalidContainer, err)
	}

	baseHeader, err := parseInspectHeader(headerVal, fileStem, sourcePath, obs)
	if err != nil {
		return err
	}

	if archive.hasEntry("reductions.json") {
		redBytes, redErr := archive.readEntry("reductions.json")
		if redErr != nil {
			return redErr
		}
		redVal, decErr := DecodeJSONValue(redBytes)
		if decErr != nil {
			return fmt.Errorf("%w: invalid Inspect reductions.json: %w", ErrInvalidContainer, decErr)
		}
		mergeInspectReductionsMetadata(&baseHeader, redVal)
	}

	sampleEntries := archive.listPrefix("samples/")
	seenSampleKeys := map[string]bool{}
	sentHeader := false
	buf := make([]ResultInput, 0, MaxResultsPerRecord)
	var nextOrdinal uint64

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

	for _, entryName := range sampleEntries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !strings.HasSuffix(strings.ToLower(entryName), ".json") {
			continue
		}
		ord := nextOrdinal
		nextOrdinal++
		rawSample, readErr := archive.readEntry(entryName)
		if readErr != nil {
			return readErr
		}
		sampleVal, decErr := DecodeJSONValue(rawSample)
		if decErr != nil || sampleVal.Kind() != KindMap {
			nan := math.NaN()
			buf = append(buf, ResultInput{Ordinal: &ord, Cost: &nan})
		} else {
			if key := inspectSampleDedupKey(sampleVal); key != "" {
				seenSampleKeys[key] = true
			}
			buf = append(buf, mapInspectSample(sampleVal, nil, ord, baseHeader.ObservedTimestamp))
		}
		if len(buf) >= MaxResultsPerRecord {
			if err := flush(false); err != nil {
				return err
			}
		}
	}

	// Include any sample summaries not already covered by full samples/*.json entries.
	appendSummaryItems := func(raw []byte, label string) error {
		val, decErr := DecodeJSONValue(raw)
		if decErr != nil {
			return fmt.Errorf("%w: invalid Inspect %s: %w", ErrInvalidContainer, label, decErr)
		}
		items, ok := val.AsArray()
		if !ok {
			return nil
		}
		for _, item := range items {
			if item.Kind() != KindMap {
				continue
			}
			if key := inspectSampleDedupKey(item); key != "" && seenSampleKeys[key] {
				continue
			}
			if key := inspectSampleDedupKey(item); key != "" {
				seenSampleKeys[key] = true
			}
			ord := nextOrdinal
			nextOrdinal++
			buf = append(buf, mapInspectSample(item, nil, ord, baseHeader.ObservedTimestamp))
			if len(buf) >= MaxResultsPerRecord {
				if err := flush(false); err != nil {
					return err
				}
			}
		}
		return nil
	}

	if archive.hasEntry("summaries.json") {
		sumBytes, sumErr := archive.readEntry("summaries.json")
		if sumErr != nil && !errors.Is(sumErr, fs.ErrNotExist) {
			return sumErr
		}
		if len(sumBytes) > 0 {
			if err := appendSummaryItems(sumBytes, "summaries.json"); err != nil {
				return err
			}
		}
	} else {
		for _, jEntry := range archive.listPrefix("_journal/summaries/") {
			if !strings.HasSuffix(strings.ToLower(jEntry), ".json") {
				continue
			}
			sumBytes, sumErr := archive.readEntry(jEntry)
			if sumErr != nil {
				return sumErr
			}
			if err := appendSummaryItems(sumBytes, jEntry); err != nil {
				return err
			}
		}
	}

	return flush(true)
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
		return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
	}
	defer db.Close()

	tables, err := sqliteTableNames(ctx, db)
	if err != nil {
		return err
	}

	// Case 1: eval_logs table storing full Inspect EvalLog JSON documents.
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
			return fmt.Errorf("%w: query eval_logs: %w", ErrInvalidContainer, qErr)
		}
		defer rows.Close()
		for rows.Next() {
			var raw sql.NullString
			if sErr := rows.Scan(&raw); sErr != nil {
				return fmt.Errorf("%w: scan eval_logs: %w", ErrInvalidContainer, sErr)
			}
			if !raw.Valid || strings.TrimSpace(raw.String) == "" {
				continue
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
		return rows.Err()
	}

	if !tables["samples"] {
		return fmt.Errorf("%w: Inspect SQLite database missing samples table", ErrInvalidContainer)
	}

	baseHeader, err := readInspectSQLiteHeader(ctx, db, tables, fileStem, sourcePath, observedNanos)
	if err != nil {
		return err
	}

	// Preload attachments if small, so attachment://<id> references inside sample buffers resolve cleanly.
	attachments := map[string]string{}
	if tables["attachments"] {
		attCols, aErr := sqliteTableColumns(ctx, db, "attachments")
		if aErr == nil && attCols["id"] && attCols["content"] {
			aRows, qErr := db.QueryContext(ctx, "select id, content from attachments limit 10000")
			if qErr == nil {
				for aRows.Next() {
					var id, content sql.NullString
					if aRows.Scan(&id, &content) == nil && id.Valid && content.Valid && len(content.String) <= 1<<20 {
						attachments[id.String] = content.String
					}
				}
				_ = aRows.Close()
			}
		}
	}

	// Pre-index events by (sampleKey, epoch) when an events table exists.
	eventsBySample := map[string][]Value{}
	if tables["events"] {
		evCols, eErr := sqliteTableColumns(ctx, db, "events")
		if eErr == nil {
			sampleRefCol := firstPresentColumn(evCols, "sample_id", "id")
			dataCol := firstPresentColumn(evCols, "data", "event", "json", "payload")
			epochExpr := "1"
			if evCols["epoch"] {
				epochExpr = "coalesce(epoch, 1)"
			}
			if sampleRefCol != "" && dataCol != "" {
				evRows, qErr := db.QueryContext(ctx, "select "+sampleRefCol+", "+epochExpr+", "+dataCol+" from events order by rowid asc")
				if qErr == nil {
					for evRows.Next() {
						var sid any
						var epoch int64
						var rawData sql.NullString
						if evRows.Scan(&sid, &epoch, &rawData) == nil && rawData.Valid {
							if evVal, decErr := DecodeJSONValue([]byte(rawData.String)); decErr == nil {
								k := fmt.Sprintf("%v#%d", sid, epoch)
								eventsBySample[k] = append(eventsBySample[k], resolveInspectAttachments(evVal, attachments))
							}
						}
					}
					_ = evRows.Close()
				}
			}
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
		return fmt.Errorf("%w: query Inspect samples: %w", ErrInvalidContainer, err)
	}
	defer rows.Close()

	sentHeader := false
	buf := make([]ResultInput, 0, MaxResultsPerRecord)
	var nextOrdinal uint64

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
			return fmt.Errorf("%w: scan Inspect sample row: %w", ErrInvalidContainer, scanErr)
		}

		ord := nextOrdinal
		nextOrdinal++

		sampleVal, externalEvents, rowErr := buildInspectSampleFromSQLiteRow(
			rawID, rawEpoch, dataCol, summaryCol, inputCol, targetCol, outputCol, scoresCol, metaCol, errCol, eventsBySample, attachments,
		)
		if rowErr != nil {
			nan := math.NaN()
			buf = append(buf, ResultInput{Ordinal: &ord, Cost: &nan})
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
		return fmt.Errorf("%w: iterate Inspect samples: %w", ErrInvalidContainer, err)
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
		cols, err := sqliteTableColumns(ctx, db, tbl)
		if err != nil {
			continue
		}
		jsonCol := firstPresentColumn(cols, "data", "header", "json", "value", "eval")
		if jsonCol != "" {
			var raw sql.NullString
			if db.QueryRowContext(ctx, "select "+jsonCol+" from "+tbl+" limit 1").Scan(&raw) == nil && raw.Valid {
				if val, decErr := DecodeJSONValue([]byte(raw.String)); decErr == nil && val.Kind() == KindMap {
					if !val.Field("eval").IsRecorded() && val.Field("eval_id", "task").IsRecorded() {
						val = MapValue(map[string]Value{"eval": val})
					}
					if parsed, pErr := parseInspectHeader(val, fileStem, sourcePath, observedNanos); pErr == nil {
						return parsed, nil
					}
				}
			}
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

func deriveInspectStemIdentity(fileStem string) (string, *string) {
	trimmed := strings.TrimSpace(fileStem)
	if trimmed == "" {
		return "inspect_ai", nil
	}
	// Inspect log/buffer names follow <timestamp>_<task>_<id>.
	parts := strings.Split(trimmed, "_")
	if len(parts) >= 3 && strings.Contains(parts[0], "T") {
		id := parts[len(parts)-1]
		task := strings.Join(parts[1:len(parts)-1], "_")
		if task != "" {
			return task, CleanOptionalID(&id)
		}
	}
	return trimmed, nil
}

func buildInspectSampleFromSQLiteRow(
	rawID any,
	rawEpoch sql.NullInt64,
	dataCol, summaryCol, inputCol, targetCol, outputCol, scoresCol, metaCol, errCol sql.NullString,
	eventsBySample map[string][]Value,
	attachments map[string]string,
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
		m = mustAsMap(resolveInspectAttachments(v, attachments))
	} else if summaryCol.Valid && strings.TrimSpace(summaryCol.String) != "" {
		v, err := DecodeJSONValue([]byte(summaryCol.String))
		if err != nil || v.Kind() != KindMap {
			if err == nil {
				err = errors.New("sample summary column is not a JSON object")
			}
			return Unrecorded(), nil, err
		}
		m = mustAsMap(resolveInspectAttachments(v, attachments))
	}

	if _, hasID := m["id"]; !hasID {
		switch idVal := rawID.(type) {
		case int64:
			m["id"] = Int64Value(idVal)
		case float64:
			m["id"] = Int64Value(int64(idVal))
		case string:
			m["id"] = StringValue(idVal)
		case []byte:
			m["id"] = StringValue(string(idVal))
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
		m[field] = resolveInspectAttachments(v, attachments)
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

	var extEvents []Value
	if rawID != nil {
		k := fmt.Sprintf("%v#%d", rawID, epoch)
		extEvents = eventsBySample[k]
	}
	return MapValue(m), extEvents, nil
}

func resolveInspectAttachments(v Value, attachments map[string]string) Value {
	if len(attachments) == 0 {
		return v
	}
	switch v.Kind() {
	case KindString:
		s, _ := v.AsString()
		if strings.HasPrefix(s, "attachment://") {
			attID := strings.TrimPrefix(s, "attachment://")
			if resolved, ok := attachments[attID]; ok {
				return StringValue(resolved)
			}
		}
		return v
	case KindArray:
		items, _ := v.AsArray()
		for i, child := range items {
			items[i] = resolveInspectAttachments(child, attachments)
		}
		return ArrayValue(items...)
	case KindMap:
		entries, _ := v.AsMap()
		for k, child := range entries {
			entries[k] = resolveInspectAttachments(child, attachments)
		}
		return MapValue(entries)
	default:
		return v
	}
}

func parseInspectHeader(doc Value, fileStem string, sourcePath *string, defaultObs uint64) (ExperimentBatch, error) {
	if doc.Kind() != KindMap {
		return ExperimentBatch{}, fmt.Errorf("%w: Inspect header must be a JSON object", ErrInvalidContainer)
	}
	evalObj := doc.Field("eval")
	if evalObj.Kind() != KindMap {
		return ExperimentBatch{}, fmt.Errorf("%w: Inspect header missing eval section", ErrInvalidContainer)
	}

	task := firstString(evalObj.Field("task"), evalObj.Field("dataset").Field("name"))
	evaluation := fileStem
	if task != nil {
		evaluation = *task
	}
	if strings.TrimSpace(evaluation) == "" {
		evaluation = "inspect_ai"
	}

	evalID := CleanOptionalID(firstString(evalObj.Field("eval_id"), evalObj.Field("run_id")))
	model := OptString(evalObj.Field("model"))
	planObj := doc.Field("plan")
	agent := firstString(
		evalObj.Field("solver"),
		planObj.Field("name"),
	)

	name := evaluation
	if model != nil && *model != "" && !strings.Contains(name, *model) {
		name = evaluation + " (" + *model + ")"
	}

	stats := doc.Field("stats")
	start := ParseTimestampNanos(firstRecorded(stats.NonNullField("started_at"), evalObj.NonNullField("created")))
	end := ParseTimestampNanos(stats.NonNullField("completed_at"))
	dur := ComputeDuration(start, end)

	obs := defaultObs
	if end != nil && *end > 0 {
		obs = *end
	} else if start != nil && *start > 0 {
		obs = *start
	}

	inTok, outTok, totTok, cost, costCurr := sumInspectModelUsage(stats.Field("model_usage"), model)
	if costCurr == nil {
		costCurr = OptString(stats.Field("cost_currency", "currency"))
	}

	summaryGrades := extractInspectSummaryGrades(doc.Field("results"))

	cfgMap := map[string]Value{}
	for _, k := range []string{"config", "model_args", "task_args", "model_generate_config"} {
		if v := evalObj.NonNullField(k); v.IsRecorded() {
			cfgMap[k] = v
		}
	}
	if planObj.IsRecorded() && planObj.Kind() != KindNull {
		cfgMap["plan"] = planObj
	}
	var cfgVal Value
	if len(cfgMap) > 0 {
		cfgVal = MapValue(cfgMap)
	}

	metaMap := map[string]Value{}
	for _, k := range []string{"status", "version", "error", "git", "Revision"} {
		if v := doc.NonNullField(k); v.IsRecorded() {
			metaMap[k] = v
		}
	}
	for _, k := range []string{"task_id", "task_version", "run_id", "dataset", "packages", "metadata"} {
		if v := evalObj.NonNullField(k); v.IsRecorded() {
			metaMap[k] = v
		}
	}
	var metaVal Value
	if len(metaMap) > 0 {
		metaVal = MapValue(metaMap)
	}

	return ExperimentBatch{
		Evaluation:        evaluation,
		Name:              name,
		Source:            "inspect_ai",
		SourceEvalID:      evalID,
		SourcePath:        sourcePath,
		Model:             model,
		Agent:             agent,
		Config:            cfgVal,
		Metadata:          metaVal,
		ObservedTimestamp: obs,
		StartTime:         start,
		EndTime:           end,
		Duration:          dur,
		InputTokens:       inTok,
		OutputTokens:      outTok,
		TotalTokens:       totTok,
		Cost:              cost,
		CostCurrency:      costCurr,
		SummaryGrades:     summaryGrades,
	}, nil
}

func mergeInspectReductionsMetadata(header *ExperimentBatch, reductions Value) {
	if !reductions.IsRecorded() || reductions.Kind() == KindNull {
		return
	}
	meta := map[string]Value{}
	if existing, ok := header.Metadata.AsMap(); ok {
		meta = existing
	}
	meta["reductions"] = reductions
	header.Metadata = MapValue(meta)
}

func sumInspectModelUsage(usageVal Value, preferredModel *string) (*uint64, *uint64, *uint64, *float64, *string) {
	m, ok := usageVal.AsMap()
	if !ok || len(m) == 0 {
		return nil, nil, nil, nil, nil
	}
	// Sum across all recorded model usage entries in the run or sample.
	var sumIn, sumOut, sumTot uint64
	var hasIn, hasOut, hasTot bool
	var sumCost float64
	var hasCost bool
	var curr *string

	for _, k := range sortedMapKeys(m) {
		entry := m[k]
		if entry.Kind() != KindMap {
			continue
		}
		if u := OptUint64(entry.Field("input_tokens")); u != nil {
			sumIn += *u
			hasIn = true
		}
		if u := OptUint64(entry.Field("output_tokens")); u != nil {
			sumOut += *u
			hasOut = true
		}
		if u := OptUint64(entry.Field("total_tokens")); u != nil {
			sumTot += *u
			hasTot = true
		}
		if c := OptFloat64(entry.Field("cost", "total_cost")); c != nil {
			sumCost += *c
			hasCost = true
		}
		if curr == nil {
			curr = OptString(entry.Field("cost_currency", "currency"))
		}
	}
	_ = preferredModel
	var inPtr, outPtr, totPtr *uint64
	var costPtr *float64
	if hasIn {
		inPtr = &sumIn
	}
	if hasOut {
		outPtr = &sumOut
	}
	if hasTot {
		totPtr = &sumTot
	}
	if hasCost {
		costPtr = &sumCost
	}
	return inPtr, outPtr, totPtr, costPtr, curr
}

func extractInspectSummaryGrades(resultsVal Value) []GradeInput {
	scoresArr, ok := resultsVal.Field("scores").AsArray()
	if !ok || len(scoresArr) == 0 {
		return nil
	}
	var grades []GradeInput
	for _, scorerEntry := range scoresArr {
		scorerName := firstString(scorerEntry.Field("name"), scorerEntry.Field("scorer"))
		metricsMap, ok := scorerEntry.Field("metrics").AsMap()
		if !ok {
			continue
		}
		for _, metricKey := range sortedMapKeys(metricsMap) {
			metricObj := metricsMap[metricKey]
			score := OptFloat64(metricObj.Field("value"))
			if score == nil || math.IsNaN(*score) || math.IsInf(*score, 0) {
				continue
			}
			mName := OptString(metricObj.Field("name"))
			if mName == nil {
				kCopy := metricKey
				mName = &kCopy
			}
			grades = append(grades, GradeInput{
				Name:   mName,
				Grader: scorerName,
				Score:  score,
			})
		}
	}
	return grades
}

// mapInspectSample maps one Inspect sample JSON object.
// Integer sample.id maps to CaseInput.Ordinal (SourceCaseID: nil).
// String sample.id maps to CaseInput.SourceCaseID.
func mapInspectSample(sample Value, externalEvents []Value, fallbackOrdinal uint64, defaultObs uint64) ResultInput {
	if sample.Kind() != KindMap {
		nan := math.NaN()
		return ResultInput{Ordinal: &fallbackOrdinal, Cost: &nan}
	}

	var sourceCaseID *string
	var caseOrdinal *uint64
	idVal := sample.Field("id")
	switch idVal.Kind() {
	case KindString:
		sourceCaseID = CleanOptionalID(OptString(idVal))
	case KindInt64, KindFloat64:
		caseOrdinal = OptUint64(idVal)
	}

	inputVal := sample.NonNullField("input")
	targetVal := sample.NonNullField("target")
	caseMeta := sample.NonNullField("metadata")

	caseInput := CaseInput{
		SourceCaseID: sourceCaseID,
		Ordinal:      caseOrdinal,
		Input:        inputVal,
		Target:       targetVal,
		Metadata:     caseMeta,
	}

	var repeatIdx *uint64
	if epoch := OptUint64(sample.Field("epoch")); epoch != nil {
		var rep uint64
		if *epoch >= 1 {
			rep = *epoch - 1
		}
		repeatIdx = &rep
	}

	sourceResultID := CleanOptionalID(OptString(sample.Field("uuid")))

	outObj := sample.Field("output")
	var outputVal Value
	if outObj.Kind() == KindMap {
		outputVal = firstRecorded(outObj.NonNullField("completion"), outObj)
	} else if outObj.IsRecorded() && outObj.Kind() != KindNull {
		outputVal = outObj
	}

	errObj := sample.NonNullField("error")
	var errMsg *string
	if errObj.Kind() == KindMap {
		errMsg = firstString(errObj.Field("message"), errObj.Field("traceback"))
	} else if s := OptString(errObj); s != nil {
		errMsg = s
	}

	grades := extractInspectSampleGrades(sample)

	var status *string
	if errMsg != nil {
		st := "error"
		status = &st
	} else if limit := OptString(sample.Field("limit")); limit != nil {
		st := "limit_" + *limit
		status = &st
	} else {
		for _, g := range grades {
			if g.Passed != nil {
				st := "failed"
				if *g.Passed {
					st = "passed"
				}
				status = &st
				break
			}
		}
		if status == nil {
			st := "completed"
			status = &st
		}
	}

	dur := ParseSecondsToNanos(firstRecorded(sample.NonNullField("total_time"), sample.NonNullField("working_time")))
	inTok, outTok, totTok, cost, costCurr := sumInspectModelUsage(sample.Field("model_usage"), nil)
	if inTok == nil && outTok == nil && outObj.Kind() == KindMap {
		usage := outObj.Field("usage")
		inTok = OptUint64(usage.Field("input_tokens"))
		outTok = OptUint64(usage.Field("output_tokens"))
		totTok = OptUint64(usage.Field("total_tokens"))
	}
	if cost == nil {
		cost = OptFloat64(sample.Field("cost"))
	}
	if costCurr == nil {
		// Never invent "USD" on Inspect AI samples unless explicitly recorded.
		costCurr = OptString(sample.Field("cost_currency", "currency"))
	}

	events := externalEvents
	if sampleEvents, ok := sample.Field("events").AsArray(); ok && len(sampleEvents) > 0 {
		events = sampleEvents
	}
	steps, firstStepTS, lastStepTS := extractInspectSteps(events, sample.Field("messages"))

	var startTime, endTime *uint64
	startTime = firstStepTS
	endTime = lastStepTS
	if dur == nil {
		dur = ComputeDuration(startTime, endTime)
	}

	var obsPtr *uint64
	if endTime != nil {
		obsPtr = endTime
	} else if defaultObs > 0 {
		o := defaultObs
		obsPtr = &o
	}

	traceID := firstString(
		sample.Field("trace_id"),
		sample.Field("metadata").Field("trace_id", "otel_trace_id"),
	)
	spanHex, spanNum := extractSpanLink(firstRecorded(
		sample.NonNullField("span_id"),
		sample.Field("metadata").NonNullField("span_id", "otel_span_id"),
	))

	extrasMap := map[string]Value{}
	for _, k := range []string{"sandbox", "files", "setup", "limit", "working_time"} {
		if v := sample.NonNullField(k); v.IsRecorded() {
			extrasMap[k] = v
		}
	}
	var extras Value
	if len(extrasMap) > 0 {
		extras = MapValue(extrasMap)
	}

	ord := fallbackOrdinal
	if caseOrdinal != nil {
		ord = *caseOrdinal
	}
	return ResultInput{
		Case:              caseInput,
		SourceResultID:    sourceResultID,
		RepeatIndex:       repeatIdx,
		Ordinal:           &ord,
		Status:            status,
		ErrorMessage:      errMsg,
		Output:            outputVal,
		ObservedTimestamp: obsPtr,
		StartTime:         startTime,
		EndTime:           endTime,
		Duration:          dur,
		InputTokens:       inTok,
		OutputTokens:      outTok,
		TotalTokens:       totTok,
		Cost:              cost,
		CostCurrency:      costCurr,
		TraceID:           traceID,
		SpanIDHex:         spanHex,
		SpanID:            spanNum,
		Extras:            extras,
		Grades:            grades,
		Steps:             steps,
	}
}

func extractInspectSampleGrades(sample Value) []GradeInput {
	var grades []GradeInput
	if scoresMap, ok := sample.Field("scores").AsMap(); ok {
		for _, scorerName := range sortedMapKeys(scoresMap) {
			if g, valid := parseInspectScoreEntry(scorerName, scoresMap[scorerName]); valid {
				grades = append(grades, g)
			}
		}
		return grades
	}
	if legacyScore := sample.NonNullField("score"); legacyScore.IsRecorded() {
		if g, valid := parseInspectScoreEntry("score", legacyScore); valid {
			grades = append(grades, g)
		}
	}
	return grades
}

func parseInspectScoreEntry(scorerName string, entry Value) (GradeInput, bool) {
	if !entry.IsRecorded() || entry.Kind() == KindNull {
		return GradeInput{}, false
	}
	name := scorerName
	grader := scorerName

	if entry.Kind() != KindMap {
		score, passed := interpretInspectScoreScalar(entry)
		return GradeInput{
			Name:   &name,
			Grader: &grader,
			Passed: passed,
			Score:  score,
		}, score != nil || passed != nil
	}

	rawVal := entry.Field("value")
	score, passed := interpretInspectScoreScalar(rawVal)
	if explicitPass := OptBool(entry.Field("passed", "pass")); explicitPass != nil {
		passed = explicitPass
	}
	explanation := OptString(entry.Field("explanation"))

	extrasMap := map[string]Value{}
	for _, k := range []string{"answer", "metadata", "value"} {
		if v := entry.NonNullField(k); v.IsRecorded() {
			if k == "value" && (score != nil || passed == nil) && v.Kind() != KindMap && v.Kind() != KindString {
				continue
			}
			extrasMap[k] = v
		}
	}
	var extras Value
	if len(extrasMap) > 0 {
		extras = MapValue(extrasMap)
	}
	return GradeInput{
		Name:        &name,
		Grader:      &grader,
		Passed:      passed,
		Score:       score,
		Explanation: explanation,
		Extras:      extras,
	}, true
}

func interpretInspectScoreScalar(v Value) (*float64, *bool) {
	if !v.IsRecorded() || v.Kind() == KindNull {
		return nil, nil
	}
	if b, ok := v.AsBool(); ok {
		return nil, &b
	}
	if f, ok := v.AsFloat64(); ok {
		return &f, nil
	}
	if s, ok := v.AsString(); ok {
		upper := strings.ToUpper(strings.TrimSpace(s))
		switch upper {
		case "C", "CORRECT", "PASS", "PASSED", "TRUE":
			t := true
			return nil, &t
		case "I", "INCORRECT", "FAIL", "FAILED", "FALSE":
			f := false
			return nil, &f
		default:
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
				return &parsed, nil
			}
		}
	}
	return nil, nil
}

func extractInspectSteps(events []Value, messagesVal Value) ([]StepInput, *uint64, *uint64) {
	if len(events) > 0 {
		var steps []StepInput
		var firstTS, lastTS *uint64
		var ord uint64
		for _, ev := range events {
			if ev.Kind() != KindMap {
				continue
			}
			ts := ParseTimestampNanos(ev.Field("timestamp"))
			endTS := ParseTimestampNanos(ev.Field("completed"))
			dur := ParseSecondsToNanos(ev.Field("working_time"))
			if endTS == nil && ts != nil && dur != nil {
				e := *ts + *dur
				endTS = &e
			}
			if ts != nil && (firstTS == nil || *ts < *firstTS) {
				v := *ts
				firstTS = &v
			}
			candEnd := endTS
			if candEnd == nil {
				candEnd = ts
			}
			if candEnd != nil && (lastTS == nil || *candEnd > *lastTS) {
				v := *candEnd
				lastTS = &v
			}

			evType := strings.ToLower(derefTrim(OptString(ev.Field("event"))))
			switch evType {
			case "model":
				stepOrd := ord
				ord++
				kind := "model"
				name := OptString(ev.Field("model"))
				outObj := ev.Field("output")
				usage := outObj.Field("usage")
				var errMsg *string
				var status *string
				if s := OptString(outObj.Field("error")); s != nil {
					errMsg = s
					st := "error"
					status = &st
				}
				steps = append(steps, StepInput{
					SourceStepID:      CleanOptionalID(OptString(ev.Field("uuid"))),
					Ordinal:           &stepOrd,
					Kind:              &kind,
					Name:              name,
					Status:            status,
					ErrorMessage:      errMsg,
					Input:             ev.NonNullField("input"),
					Output:            firstRecorded(outObj.NonNullField("completion"), outObj),
					ObservedTimestamp: ts,
					StartTime:         ts,
					EndTime:           endTS,
					Duration:          dur,
					InputTokens:       OptUint64(usage.Field("input_tokens")),
					OutputTokens:      OptUint64(usage.Field("output_tokens")),
					TotalTokens:       OptUint64(usage.Field("total_tokens")),
					CostCurrency:      OptString(usage.Field("cost_currency", "currency")),
				})
			case "tool":
				stepOrd := ord
				ord++
				kind := "tool"
				name := firstString(ev.Field("function"), ev.Field("name"))
				var errMsg *string
				var status *string
				if errObj := ev.NonNullField("error"); errObj.IsRecorded() {
					st := "error"
					status = &st
					errMsg = firstString(errObj.Field("message"), errObj)
				} else {
					st := "ok"
					status = &st
				}
				steps = append(steps, StepInput{
					SourceStepID:      CleanOptionalID(firstString(ev.Field("id"), ev.Field("uuid"))),
					Ordinal:           &stepOrd,
					Kind:              &kind,
					Name:              name,
					Status:            status,
					ErrorMessage:      errMsg,
					Input:             ev.NonNullField("arguments"),
					Output:            ev.NonNullField("result"),
					ObservedTimestamp: ts,
					StartTime:         ts,
					EndTime:           endTS,
					Duration:          dur,
				})
			}
		}
		return steps, firstTS, lastTS
	}

	msgs, ok := messagesVal.AsArray()
	if !ok || len(msgs) == 0 {
		return nil, nil, nil
	}
	toolOutputs := map[string]Value{}
	toolErrors := map[string]*string{}
	for _, msg := range msgs {
		if strings.ToLower(derefTrim(OptString(msg.Field("role")))) == "tool" {
			if callID := OptString(msg.Field("tool_call_id")); callID != nil {
				toolOutputs[*callID] = msg.NonNullField("content")
				if errObj := msg.NonNullField("error"); errObj.IsRecorded() {
					toolErrors[*callID] = firstString(errObj.Field("message"), errObj)
				}
			}
		}
	}
	var steps []StepInput
	var ord uint64
	for _, msg := range msgs {
		if strings.ToLower(derefTrim(OptString(msg.Field("role")))) != "assistant" {
			continue
		}
		if content := msg.NonNullField("content"); content.IsRecorded() {
			stepOrd := ord
			ord++
			kind := "model"
			name := OptString(msg.Field("model"))
			steps = append(steps, StepInput{
				SourceStepID: CleanOptionalID(OptString(msg.Field("id"))),
				Ordinal:      &stepOrd,
				Kind:         &kind,
				Name:         name,
				Output:       content,
			})
		}
		if tcs, hasTC := msg.Field("tool_calls").AsArray(); hasTC {
			for _, tc := range tcs {
				stepOrd := ord
				ord++
				kind := "tool"
				callID := CleanOptionalID(OptString(tc.Field("id")))
				name := firstString(tc.Field("function"), tc.Field("function").Field("name"))
				args := firstRecorded(tc.NonNullField("arguments"), tc.Field("function").NonNullField("arguments"))
				var out Value
				var errMsg, status *string
				if callID != nil {
					out = toolOutputs[*callID]
					errMsg = toolErrors[*callID]
				}
				if errMsg != nil {
					st := "error"
					status = &st
				} else if out.IsRecorded() {
					st := "ok"
					status = &st
				}
				steps = append(steps, StepInput{
					SourceStepID: callID,
					Ordinal:      &stepOrd,
					Kind:         &kind,
					Name:         name,
					Status:       status,
					ErrorMessage: errMsg,
					Input:        args,
					Output:       out,
				})
			}
		}
	}
	return steps, nil, nil
}

func inspectSampleDedupKey(sample Value) string {
	idVal := sample.Field("id")
	var idPart string
	if s, ok := idVal.AsString(); ok {
		idPart = "s:" + s
	} else if i, ok := idVal.AsInt64(); ok {
		idPart = fmt.Sprintf("i:%d", i)
	} else {
		return ""
	}
	epoch := int64(1)
	if ep, ok := sample.Field("epoch").AsInt64(); ok {
		epoch = ep
	}
	return fmt.Sprintf("%s#%d", idPart, epoch)
}

func firstPresentColumn(cols map[string]bool, candidates ...string) string {
	for _, c := range candidates {
		if cols[c] {
			return c
		}
	}
	return ""
}
