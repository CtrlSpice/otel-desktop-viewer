package evals

import (
	"context"
	"database/sql/driver"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowbridge"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/duckdb/duckdb-go/v2"
)

func arrowField(name string, dt arrow.DataType) arrow.Field {
	return arrow.Field{Name: name, Type: dt, Nullable: true}
}

var (
	arrowText = arrow.BinaryTypes.String
	arrowBlob = arrow.BinaryTypes.Binary
	arrowBool = arrow.FixedWidthTypes.Boolean
	arrowU64  = arrow.PrimitiveTypes.Uint64
	arrowF64  = arrow.PrimitiveTypes.Float64

	summaryGradeStruct = arrow.StructOf(
		arrowField("id", arrowText),
		arrowField("source_grade_id", arrowText),
		arrowField("name", arrowText),
		arrowField("grader", arrowText),
		arrowField("passed", arrowBool),
		arrowField("score", arrowF64),
		arrowField("explanation", arrowText),
		arrowField("trace_id", arrowText),
		arrowField("span_id", arrowU64),
		arrowField("observed_timestamp", arrowU64),
		arrowField("extras", arrowBlob),
	)

	caseStruct = arrow.StructOf(
		arrowField("id", arrowText),
		arrowField("source_case_id", arrowText),
		arrowField("ordinal", arrowU64),
		arrowField("name", arrowText),
		arrowField("input", arrowBlob),
		arrowField("target", arrowBlob),
		arrowField("metadata", arrowBlob),
	)

	resultStruct = arrow.StructOf(
		arrowField("id", arrowText),
		arrowField("case_id", arrowText),
		arrowField("source_result_id", arrowText),
		arrowField("repeat_index", arrowU64),
		arrowField("ordinal", arrowU64),
		arrowField("status", arrowText),
		arrowField("error_message", arrowText),
		arrowField("output", arrowBlob),
		arrowField("observed_timestamp", arrowU64),
		arrowField("start_time", arrowU64),
		arrowField("end_time", arrowU64),
		arrowField("duration", arrowU64),
		arrowField("input_tokens", arrowU64),
		arrowField("output_tokens", arrowU64),
		arrowField("total_tokens", arrowU64),
		arrowField("cost", arrowF64),
		arrowField("cost_currency", arrowText),
		arrowField("trace_id", arrowText),
		arrowField("span_id", arrowU64),
		arrowField("extras", arrowBlob),
	)

	gradeStruct = arrow.StructOf(
		arrowField("id", arrowText),
		arrowField("result_id", arrowText),
		arrowField("case_id", arrowText),
		arrowField("source_grade_id", arrowText),
		arrowField("name", arrowText),
		arrowField("grader", arrowText),
		arrowField("passed", arrowBool),
		arrowField("score", arrowF64),
		arrowField("explanation", arrowText),
		arrowField("trace_id", arrowText),
		arrowField("span_id", arrowU64),
		arrowField("observed_timestamp", arrowU64),
		arrowField("extras", arrowBlob),
	)

	arrowU32 = arrow.PrimitiveTypes.Uint32

	evalRecordFields = []arrow.Field{
		arrowField("id", arrowText),
		arrowField("record_id", arrowText),
		arrowField("evaluation", arrowText),
		arrowField("name", arrowText),
		arrowField("source", arrowText),
		arrowField("source_eval_id", arrowText),
		arrowField("source_path", arrowText),
		arrowField("model", arrowText),
		arrowField("agent", arrowText),
		arrowField("prompt_variant", arrowText),
		arrowField("config", arrowBlob),
		arrowField("metadata", arrowBlob),
		arrowField("observed_timestamp", arrowU64),
		arrowField("start_time", arrowU64),
		arrowField("end_time", arrowU64),
		arrowField("duration", arrowU64),
		arrowField("input_tokens", arrowU64),
		arrowField("output_tokens", arrowU64),
		arrowField("total_tokens", arrowU64),
		arrowField("cost", arrowF64),
		arrowField("cost_currency", arrowText),
		arrowField("trace_id", arrowText),
		arrowField("span_id", arrowU64),
		arrowField("summary_grades", arrow.ListOf(summaryGradeStruct)),
		arrowField("cases", arrow.ListOf(caseStruct)),
		arrowField("results", arrow.ListOf(resultStruct)),
		arrowField("grades", arrow.ListOf(gradeStruct)),
	}

	evalStepRowFields = []arrow.Field{
		arrowField("id", arrowText),
		arrowField("experiment_id", arrowText),
		arrowField("result_id", arrowText),
		arrowField("case_id", arrowText),
		arrowField("source_step_id", arrowText),
		arrowField("parent_step_id", arrowText),
		arrowField("turn_step_id", arrowText),
		arrowField("ordinal", arrowU64),
		arrowField("step_order", arrowU32),
		arrowField("kind", arrowText),
		arrowField("name", arrowText),
		arrowField("status", arrowText),
		arrowField("error_message", arrowText),
		arrowField("observed_timestamp", arrowU64),
		arrowField("start_time", arrowU64),
		arrowField("end_time", arrowU64),
		arrowField("duration", arrowU64),
		arrowField("input_tokens", arrowU64),
		arrowField("output_tokens", arrowU64),
		arrowField("cache_tokens", arrowU64),
		arrowField("reasoning_tokens", arrowU64),
		arrowField("total_tokens", arrowU64),
		arrowField("cost", arrowF64),
		arrowField("cost_currency", arrowText),
		arrowField("trace_id", arrowText),
		arrowField("span_id", arrowU64),
	}

	evalStepPayloadFields = []arrow.Field{
		arrowField("experiment_id", arrowText),
		arrowField("step_id", arrowText),
		arrowField("input", arrowBlob),
		arrowField("output", arrowBlob),
		arrowField("extras", arrowBlob),
	}

	evalRecordSchema      = arrow.NewSchema(evalRecordFields, nil)
	evalStepRowSchema     = arrow.NewSchema(evalStepRowFields, nil)
	evalStepPayloadSchema = arrow.NewSchema(evalStepPayloadFields, nil)
	insertEvalSQL         = buildInsertEvalSQL()
	insertStepRowSQL      = buildInsertStepRowSQL()
	insertStepPayloadSQL  = buildInsertStepPayloadSQL()
)

func buildInsertEvalSQL() string {
	cols := make([]string, len(evalRecordFields))
	for i, f := range evalRecordFields {
		cols[i] = f.Name
	}
	return `insert into eval_records(` + strings.Join(cols, ",") + `) select * replace(
		id::uuid as id,
		record_id::uuid as record_id,
		variant_bytes_to_variant(config) as config,
		variant_bytes_to_variant(metadata) as metadata,
		trace_id::uuid as trace_id,
		list_transform(summary_grades, lambda g: struct_update(g,
			id := g.id::uuid,
			trace_id := g.trace_id::uuid,
			extras := variant_bytes_to_variant(g.extras))) as summary_grades,
		list_transform(cases, lambda c: struct_update(c,
			id := c.id::uuid,
			input := variant_bytes_to_variant(c.input),
			target := variant_bytes_to_variant(c.target),
			metadata := variant_bytes_to_variant(c.metadata))) as cases,
		list_transform(results, lambda r: struct_update(r,
			id := r.id::uuid,
			case_id := r.case_id::uuid,
			output := variant_bytes_to_variant(r.output),
			trace_id := r.trace_id::uuid,
			extras := variant_bytes_to_variant(r.extras))) as results,
		list_transform(grades, lambda g: struct_update(g,
			id := g.id::uuid,
			result_id := g.result_id::uuid,
			case_id := g.case_id::uuid,
			trace_id := g.trace_id::uuid,
			extras := variant_bytes_to_variant(g.extras))) as grades
	) from appended_data`
}

func buildInsertStepRowSQL() string {
	cols := make([]string, len(evalStepRowFields))
	for i, f := range evalStepRowFields {
		cols[i] = f.Name
	}
	return `insert into eval_step_rows(` + strings.Join(cols, ",") + `) select * replace(
		id::uuid as id,
		experiment_id::uuid as experiment_id,
		result_id::uuid as result_id,
		case_id::uuid as case_id,
		trace_id::uuid as trace_id
	) from appended_data`
}

func buildInsertStepPayloadSQL() string {
	cols := make([]string, len(evalStepPayloadFields))
	for i, f := range evalStepPayloadFields {
		cols[i] = f.Name
	}
	return `insert into eval_step_payloads(` + strings.Join(cols, ",") + `) select * replace(
		experiment_id::uuid as experiment_id,
		step_id::uuid as step_id,
		variant_bytes_to_variant(input) as input,
		variant_bytes_to_variant(output) as output,
		variant_bytes_to_variant(extras) as extras
	) from appended_data`
}

func appendRedactedStr(b *array.StringBuilder, v redaction.RedactedString) error {
	raw, err := v.Value()
	if err != nil {
		return err
	}
	b.Append(raw)
	return nil
}

func appendOptRedactedStr(b *array.StringBuilder, v *redaction.RedactedString) error {
	if v == nil {
		b.AppendNull()
		return nil
	}
	return appendRedactedStr(b, *v)
}

func appendOptStoredStr(b *array.StringBuilder, v *storedString) error {
	if v == nil {
		b.AppendNull()
		return nil
	}
	raw, err := v.value()
	if err != nil {
		return err
	}
	b.Append(raw)
	return nil
}

func appendOptStepLink(b *array.StringBuilder, v *stepLink) error {
	if v == nil {
		b.AppendNull()
		return nil
	}
	raw, err := v.value()
	if err != nil {
		return err
	}
	b.Append(raw)
	return nil
}

func validatePreparedStepSealed(s preparedStep) error {
	for _, rs := range []*redaction.RedactedString{s.sourceStepID, s.kind, s.name, s.status, s.errorMessage, s.costCurrency} {
		if rs != nil {
			if _, err := rs.Value(); err != nil {
				return err
			}
		}
	}
	for _, link := range []*stepLink{s.parentStepID, s.turnStepID} {
		if link != nil {
			if _, err := link.value(); err != nil {
				return err
			}
		}
	}
	return nil
}

func appendOptUUID(b *array.StringBuilder, v *duckdb.UUID) {
	if v == nil {
		b.AppendNull()
		return
	}
	b.Append(ingest.FormatUUID(*v))
}

func appendOptU64(b *array.Uint64Builder, v *uint64) {
	if v == nil {
		b.AppendNull()
		return
	}
	b.Append(*v)
}

func appendOptF64(b *array.Float64Builder, v *float64) {
	if v == nil {
		b.AppendNull()
		return
	}
	b.Append(*v)
}

func appendOptBool(b *array.BooleanBuilder, v *bool) {
	if v == nil {
		b.AppendNull()
		return
	}
	b.Append(*v)
}

func appendOptVariant(b *array.BinaryBuilder, raw []byte) {
	if raw == nil {
		b.AppendNull()
		return
	}
	b.Append(raw)
}

func insertEvalRecord(ctx context.Context, conn driver.Conn, exp *preparedExperiment, recordID duckdb.UUID, cases []preparedCase, results []preparedResult) error {
	b := array.NewRecordBuilder(arrowbridge.Allocator(), evalRecordSchema)
	defer b.Release()

	b.Field(0).(*array.StringBuilder).Append(ingest.FormatUUID(exp.id))
	b.Field(1).(*array.StringBuilder).Append(ingest.FormatUUID(recordID))
	if err := appendRedactedStr(b.Field(2).(*array.StringBuilder), exp.evaluation); err != nil {
		return err
	}
	if err := appendRedactedStr(b.Field(3).(*array.StringBuilder), exp.name); err != nil {
		return err
	}
	if err := appendRedactedStr(b.Field(4).(*array.StringBuilder), exp.source); err != nil {
		return err
	}
	if err := appendOptRedactedStr(b.Field(5).(*array.StringBuilder), exp.sourceEvalID); err != nil {
		return err
	}
	if err := appendOptStoredStr(b.Field(6).(*array.StringBuilder), exp.sourcePath); err != nil {
		return err
	}
	if err := appendOptRedactedStr(b.Field(7).(*array.StringBuilder), exp.model); err != nil {
		return err
	}
	if err := appendOptRedactedStr(b.Field(8).(*array.StringBuilder), exp.agent); err != nil {
		return err
	}
	if err := appendOptRedactedStr(b.Field(9).(*array.StringBuilder), exp.promptVariant); err != nil {
		return err
	}
	appendOptVariant(b.Field(10).(*array.BinaryBuilder), exp.configBytes)
	appendOptVariant(b.Field(11).(*array.BinaryBuilder), exp.metadataBytes)
	b.Field(12).(*array.Uint64Builder).Append(exp.observedTimestamp)
	appendOptU64(b.Field(13).(*array.Uint64Builder), exp.startTime)
	appendOptU64(b.Field(14).(*array.Uint64Builder), exp.endTime)
	appendOptU64(b.Field(15).(*array.Uint64Builder), exp.duration)
	appendOptU64(b.Field(16).(*array.Uint64Builder), exp.inputTokens)
	appendOptU64(b.Field(17).(*array.Uint64Builder), exp.outputTokens)
	appendOptU64(b.Field(18).(*array.Uint64Builder), exp.totalTokens)
	appendOptF64(b.Field(19).(*array.Float64Builder), exp.cost)
	if err := appendOptStoredStr(b.Field(20).(*array.StringBuilder), exp.costCurrency); err != nil {
		return err
	}
	appendOptUUID(b.Field(21).(*array.StringBuilder), exp.traceID)
	appendOptU64(b.Field(22).(*array.Uint64Builder), exp.spanID)

	summaryList := b.Field(23).(*array.ListBuilder)
	summaryList.Append(true)
	sg := summaryList.ValueBuilder().(*array.StructBuilder)
	for _, g := range exp.summaryGrades {
		sg.Append(true)
		sg.FieldBuilder(0).(*array.StringBuilder).Append(ingest.FormatUUID(g.id))
		if err := appendOptStoredStr(sg.FieldBuilder(1).(*array.StringBuilder), g.sourceGradeID); err != nil {
			return err
		}
		if err := appendOptStoredStr(sg.FieldBuilder(2).(*array.StringBuilder), g.name); err != nil {
			return err
		}
		if err := appendOptStoredStr(sg.FieldBuilder(3).(*array.StringBuilder), g.grader); err != nil {
			return err
		}
		appendOptBool(sg.FieldBuilder(4).(*array.BooleanBuilder), g.passed)
		appendOptF64(sg.FieldBuilder(5).(*array.Float64Builder), g.score)
		if err := appendOptStoredStr(sg.FieldBuilder(6).(*array.StringBuilder), g.explanation); err != nil {
			return err
		}
		appendOptUUID(sg.FieldBuilder(7).(*array.StringBuilder), g.traceID)
		appendOptU64(sg.FieldBuilder(8).(*array.Uint64Builder), g.spanID)
		appendOptU64(sg.FieldBuilder(9).(*array.Uint64Builder), g.observedTimestamp)
		appendOptVariant(sg.FieldBuilder(10).(*array.BinaryBuilder), g.extrasBytes)
	}

	caseList := b.Field(24).(*array.ListBuilder)
	caseList.Append(true)
	cb := caseList.ValueBuilder().(*array.StructBuilder)
	for _, c := range cases {
		cb.Append(true)
		cb.FieldBuilder(0).(*array.StringBuilder).Append(ingest.FormatUUID(c.id))
		if err := appendOptStoredStr(cb.FieldBuilder(1).(*array.StringBuilder), c.sourceCaseID); err != nil {
			return err
		}
		appendOptU64(cb.FieldBuilder(2).(*array.Uint64Builder), c.ordinal)
		if err := appendOptStoredStr(cb.FieldBuilder(3).(*array.StringBuilder), c.name); err != nil {
			return err
		}
		appendOptVariant(cb.FieldBuilder(4).(*array.BinaryBuilder), c.inputBytes)
		appendOptVariant(cb.FieldBuilder(5).(*array.BinaryBuilder), c.targetBytes)
		appendOptVariant(cb.FieldBuilder(6).(*array.BinaryBuilder), c.metadataBytes)
	}

	resultList := b.Field(25).(*array.ListBuilder)
	resultList.Append(true)
	rb := resultList.ValueBuilder().(*array.StructBuilder)
	gradeList := b.Field(26).(*array.ListBuilder)
	gradeList.Append(true)
	gb := gradeList.ValueBuilder().(*array.StructBuilder)

	for _, r := range results {
		rb.Append(true)
		rb.FieldBuilder(0).(*array.StringBuilder).Append(ingest.FormatUUID(r.id))
		rb.FieldBuilder(1).(*array.StringBuilder).Append(ingest.FormatUUID(r.caseID))
		if err := appendOptRedactedStr(rb.FieldBuilder(2).(*array.StringBuilder), r.sourceResultID); err != nil {
			return err
		}
		appendOptU64(rb.FieldBuilder(3).(*array.Uint64Builder), r.repeatIndex)
		appendOptU64(rb.FieldBuilder(4).(*array.Uint64Builder), r.ordinal)
		if err := appendOptRedactedStr(rb.FieldBuilder(5).(*array.StringBuilder), r.status); err != nil {
			return err
		}
		if err := appendOptRedactedStr(rb.FieldBuilder(6).(*array.StringBuilder), r.errorMessage); err != nil {
			return err
		}
		appendOptVariant(rb.FieldBuilder(7).(*array.BinaryBuilder), r.outputBytes)
		appendOptU64(rb.FieldBuilder(8).(*array.Uint64Builder), r.observedTimestamp)
		appendOptU64(rb.FieldBuilder(9).(*array.Uint64Builder), r.startTime)
		appendOptU64(rb.FieldBuilder(10).(*array.Uint64Builder), r.endTime)
		appendOptU64(rb.FieldBuilder(11).(*array.Uint64Builder), r.duration)
		appendOptU64(rb.FieldBuilder(12).(*array.Uint64Builder), r.inputTokens)
		appendOptU64(rb.FieldBuilder(13).(*array.Uint64Builder), r.outputTokens)
		appendOptU64(rb.FieldBuilder(14).(*array.Uint64Builder), r.totalTokens)
		appendOptF64(rb.FieldBuilder(15).(*array.Float64Builder), r.cost)
		if err := appendOptRedactedStr(rb.FieldBuilder(16).(*array.StringBuilder), r.costCurrency); err != nil {
			return err
		}
		appendOptUUID(rb.FieldBuilder(17).(*array.StringBuilder), r.traceID)
		appendOptU64(rb.FieldBuilder(18).(*array.Uint64Builder), r.spanID)
		appendOptVariant(rb.FieldBuilder(19).(*array.BinaryBuilder), r.extrasBytes)

		for _, g := range r.grades {
			gb.Append(true)
			gb.FieldBuilder(0).(*array.StringBuilder).Append(ingest.FormatUUID(g.id))
			gb.FieldBuilder(1).(*array.StringBuilder).Append(ingest.FormatUUID(r.id))
			gb.FieldBuilder(2).(*array.StringBuilder).Append(ingest.FormatUUID(r.caseID))
			if err := appendOptStoredStr(gb.FieldBuilder(3).(*array.StringBuilder), g.sourceGradeID); err != nil {
				return err
			}
			if err := appendOptStoredStr(gb.FieldBuilder(4).(*array.StringBuilder), g.name); err != nil {
				return err
			}
			if err := appendOptStoredStr(gb.FieldBuilder(5).(*array.StringBuilder), g.grader); err != nil {
				return err
			}
			appendOptBool(gb.FieldBuilder(6).(*array.BooleanBuilder), g.passed)
			appendOptF64(gb.FieldBuilder(7).(*array.Float64Builder), g.score)
			if err := appendOptStoredStr(gb.FieldBuilder(8).(*array.StringBuilder), g.explanation); err != nil {
				return err
			}
			appendOptUUID(gb.FieldBuilder(9).(*array.StringBuilder), g.traceID)
			appendOptU64(gb.FieldBuilder(10).(*array.Uint64Builder), g.spanID)
			appendOptU64(gb.FieldBuilder(11).(*array.Uint64Builder), g.observedTimestamp)
			appendOptVariant(gb.FieldBuilder(12).(*array.BinaryBuilder), g.extrasBytes)
		}
	}

	batch := b.NewRecordBatch()
	defer batch.Release()
	return arrowbridge.Insert(ctx, conn, insertEvalSQL, batch)
}

const stepInsertChunkSize = 16384

func insertEvalSteps(ctx context.Context, conn driver.Conn, expID duckdb.UUID, results []preparedResult) error {
	for _, r := range results {
		for _, s := range r.steps {
			if err := validatePreparedStepSealed(s); err != nil {
				return err
			}
		}
	}

	expStr := ingest.FormatUUID(expID)
	alloc := arrowbridge.Allocator()
	rowBuilder := array.NewRecordBuilder(alloc, evalStepRowSchema)
	defer rowBuilder.Release()
	payloadBuilder := array.NewRecordBuilder(alloc, evalStepPayloadSchema)
	defer payloadBuilder.Release()

	rowCount := 0
	payloadCount := 0
	flushRows := func() error {
		if rowCount == 0 {
			return nil
		}
		batch := rowBuilder.NewRecordBatch()
		err := arrowbridge.Insert(ctx, conn, insertStepRowSQL, batch)
		batch.Release()
		rowCount = 0
		return err
	}
	flushPayloads := func() error {
		if payloadCount == 0 {
			return nil
		}
		batch := payloadBuilder.NewRecordBatch()
		err := arrowbridge.Insert(ctx, conn, insertStepPayloadSQL, batch)
		batch.Release()
		payloadCount = 0
		return err
	}

	for _, r := range results {
		if len(r.steps) == 0 {
			continue
		}
		resStr := ingest.FormatUUID(r.id)
		caseStr := ingest.FormatUUID(r.caseID)
		for stepOrder, s := range r.steps {
			stepStr := ingest.FormatUUID(s.id)
			rowBuilder.Field(0).(*array.StringBuilder).Append(stepStr)
			rowBuilder.Field(1).(*array.StringBuilder).Append(expStr)
			rowBuilder.Field(2).(*array.StringBuilder).Append(resStr)
			rowBuilder.Field(3).(*array.StringBuilder).Append(caseStr)
			if err := appendOptRedactedStr(rowBuilder.Field(4).(*array.StringBuilder), s.sourceStepID); err != nil {
				return err
			}
			if err := appendOptStepLink(rowBuilder.Field(5).(*array.StringBuilder), s.parentStepID); err != nil {
				return err
			}
			if err := appendOptStepLink(rowBuilder.Field(6).(*array.StringBuilder), s.turnStepID); err != nil {
				return err
			}
			appendOptU64(rowBuilder.Field(7).(*array.Uint64Builder), s.ordinal)
			rowBuilder.Field(8).(*array.Uint32Builder).Append(uint32(stepOrder))
			if err := appendOptRedactedStr(rowBuilder.Field(9).(*array.StringBuilder), s.kind); err != nil {
				return err
			}
			if err := appendOptRedactedStr(rowBuilder.Field(10).(*array.StringBuilder), s.name); err != nil {
				return err
			}
			if err := appendOptRedactedStr(rowBuilder.Field(11).(*array.StringBuilder), s.status); err != nil {
				return err
			}
			if err := appendOptRedactedStr(rowBuilder.Field(12).(*array.StringBuilder), s.errorMessage); err != nil {
				return err
			}
			appendOptU64(rowBuilder.Field(13).(*array.Uint64Builder), s.observedTimestamp)
			appendOptU64(rowBuilder.Field(14).(*array.Uint64Builder), s.startTime)
			appendOptU64(rowBuilder.Field(15).(*array.Uint64Builder), s.endTime)
			appendOptU64(rowBuilder.Field(16).(*array.Uint64Builder), s.duration)
			appendOptU64(rowBuilder.Field(17).(*array.Uint64Builder), s.inputTokens)
			appendOptU64(rowBuilder.Field(18).(*array.Uint64Builder), s.outputTokens)
			appendOptU64(rowBuilder.Field(19).(*array.Uint64Builder), s.cacheTokens)
			appendOptU64(rowBuilder.Field(20).(*array.Uint64Builder), s.reasoningTokens)
			appendOptU64(rowBuilder.Field(21).(*array.Uint64Builder), s.totalTokens)
			appendOptF64(rowBuilder.Field(22).(*array.Float64Builder), s.cost)
			if err := appendOptRedactedStr(rowBuilder.Field(23).(*array.StringBuilder), s.costCurrency); err != nil {
				return err
			}
			appendOptUUID(rowBuilder.Field(24).(*array.StringBuilder), s.traceID)
			appendOptU64(rowBuilder.Field(25).(*array.Uint64Builder), s.spanID)
			rowCount++
			if rowCount >= stepInsertChunkSize {
				if err := flushRows(); err != nil {
					return err
				}
			}

			if s.inputBytes != nil || s.outputBytes != nil || s.extrasBytes != nil {
				payloadBuilder.Field(0).(*array.StringBuilder).Append(expStr)
				payloadBuilder.Field(1).(*array.StringBuilder).Append(stepStr)
				appendOptVariant(payloadBuilder.Field(2).(*array.BinaryBuilder), s.inputBytes)
				appendOptVariant(payloadBuilder.Field(3).(*array.BinaryBuilder), s.outputBytes)
				appendOptVariant(payloadBuilder.Field(4).(*array.BinaryBuilder), s.extrasBytes)
				payloadCount++
				if payloadCount >= stepInsertChunkSize {
					if err := flushPayloads(); err != nil {
						return err
					}
				}
			}
		}
	}

	if err := flushRows(); err != nil {
		return err
	}
	return flushPayloads()
}
