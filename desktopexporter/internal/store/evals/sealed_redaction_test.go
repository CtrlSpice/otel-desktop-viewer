package evals

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func strPtrSealed(s string) *string   { return &s }
func u64PtrSealed(v uint64) *uint64   { return &v }
func boolPtrSealed(b bool) *bool      { return &b }
func f64PtrSealed(v float64) *float64 { return &v }

func TestValueRedactAndEncodeVariantFailClosed(t *testing.T) {
	t.Parallel()
	red := redactiontest.Default(t)

	for _, tc := range []struct {
		name string
		val  Value
	}{
		{name: "unrecorded", val: Unrecorded()},
		{name: "string", val: StringValue("Bearer secret-token-123")},
		{name: "bytes", val: BytesValue([]byte("Bearer secret-bytes-123"))},
		{name: "array", val: ArrayValue(StringValue("Bearer arr-secret"))},
		{name: "map", val: MapValue(map[string]Value{"api_key": StringValue("raw")})},
	} {
		t.Run("nil_redactor_"+tc.name, func(t *testing.T) {
			rv, err := tc.val.Redact(nil)
			require.ErrorIs(t, err, redaction.ErrNilRedactor)
			assert.False(t, rv.IsSealed())
			assert.False(t, rv.IsRecorded())
			assert.Equal(t, KindUnrecorded, rv.Kind())

			encoded, encErr := rv.EncodeVariant()
			require.ErrorIs(t, encErr, redaction.ErrUnsealedPayload)
			assert.Nil(t, encoded)
		})
	}

	var zeroRV RedactedValue
	assert.False(t, zeroRV.IsSealed())
	assert.False(t, zeroRV.IsRecorded())
	assert.Equal(t, KindUnrecorded, zeroRV.Kind())
	_, err := zeroRV.EncodeVariant()
	require.ErrorIs(t, err, redaction.ErrUnsealedPayload)

	sealedUnrecorded, err := Unrecorded().Redact(red)
	require.NoError(t, err)
	assert.True(t, sealedUnrecorded.IsSealed())
	assert.False(t, sealedUnrecorded.IsRecorded())
	assert.Equal(t, KindUnrecorded, sealedUnrecorded.Kind())
	encodedNil, err := sealedUnrecorded.EncodeVariant()
	require.NoError(t, err)
	assert.Nil(t, encodedNil)

	sealedStr, err := StringValue("sensitive-value-marker").Redact(red)
	require.NoError(t, err)
	assert.True(t, sealedStr.IsSealed())
	assert.True(t, sealedStr.IsRecorded())
	assert.Equal(t, KindString, sealedStr.Kind())
	encodedStr, err := sealedStr.EncodeVariant()
	require.NoError(t, err)
	assert.NotEmpty(t, encodedStr)

	assert.Equal(t, "[redacted-value]", fmt.Sprint(sealedStr))
	assert.Equal(t, "[redacted-value]", fmt.Sprintf("%#v", sealedStr))
	var logBuf bytes.Buffer
	slog.New(slog.NewTextHandler(&logBuf, nil)).Info("val", "data", sealedStr)
	assert.Contains(t, logBuf.String(), "[redacted-value]")
	assert.NotContains(t, logBuf.String(), "sensitive-value-marker")
}

func assertZeroEvalAndRejectionRows(t *testing.T, st *store.Store) {
	t.Helper()
	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		for _, table := range []string{
			"eval_records",
			"eval_step_rows",
			"eval_step_payloads",
			"search_owners",
			"ingest_rejections",
		} {
			var count int
			require.NoError(t, db.QueryRow("select count(*) from "+table).Scan(&count), "table=%s", table)
			assert.Equal(t, 0, count, "expected 0 rows in %s", table)
		}
		return nil
	}))
}

func TestIngestExperimentAndImportPathNilRedactorFailClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })

	batch := ExperimentBatch{
		Evaluation:        "nil-redactor-suite",
		Name:              "run-1",
		Source:            "harbor",
		ObservedTimestamp: 1_700_000_000_000_000_000,
		Results: []ResultInput{
			{
				Case:   CaseInput{SourceCaseID: strPtrSealed("c1"), Input: StringValue("Bearer secret123")},
				Status: strPtrSealed("passed"),
				Steps:  []StepInput{{SourceStepID: strPtrSealed("s1"), Kind: strPtrSealed("tool"), Name: strPtrSealed("run")}},
			},
		},
	}

	_, err = IngestExperiment(ctx, st, batch, nil)
	require.ErrorIs(t, err, redaction.ErrNilRedactor)
	assertZeroEvalAndRejectionRows(t, st)

	jsonPath := filepath.Join(t.TempDir(), "eval.json")
	require.NoError(t, os.WriteFile(jsonPath, []byte(`[{"input":"Bearer secret123","output":"ok"}]`), 0o600))
	_, err = ImportPath(ctx, st, jsonPath, nil, ImportOptions{})
	require.ErrorIs(t, err, redaction.ErrNilRedactor)
	assertZeroEvalAndRejectionRows(t, st)
}

func TestAnnotationsNilRedactorAndUnsealedFailClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })

	red := redactiontest.Default(t)
	out, err := IngestExperiment(ctx, st, ExperimentBatch{
		Evaluation:        "anno-nil-suite",
		Name:              "run-1",
		Source:            "harbor",
		ObservedTimestamp: 1_700_000_000_000_000_000,
		Results: []ResultInput{
			{
				Case:   CaseInput{SourceCaseID: strPtrSealed("case-1"), Input: StringValue("prompt")},
				Status: strPtrSealed("failed"),
			},
		},
	}, red)
	require.NoError(t, err)
	runID := ingest.FormatUUID(out.ExperimentID)

	require.NoError(t, st.WithDBWrite(func(db *sql.DB) error {
		_, err := AddTagWithRedactor(ctx, db, AnnotationScopeExperiment, "", runID, "keep-tag", red)
		require.NoError(t, err)
		_, err = SetNoteWithRedactor(ctx, db, AnnotationScopeExperiment, "", runID, "keep-note", red)
		require.NoError(t, err)

		_, err = AddTagWithRedactor(ctx, db, AnnotationScopeExperiment, "", runID, "new-tag", nil)
		require.ErrorIs(t, err, redaction.ErrNilRedactor)

		_, err = RemoveTagWithRedactor(ctx, db, AnnotationScopeExperiment, "", runID, "keep-tag", nil)
		require.ErrorIs(t, err, redaction.ErrNilRedactor)

		_, err = SetNoteWithRedactor(ctx, db, AnnotationScopeExperiment, "", runID, "updated-note", nil)
		require.ErrorIs(t, err, redaction.ErrNilRedactor)

		_, err = SetNoteWithRedactor(ctx, db, AnnotationScopeExperiment, "", runID, "", nil)
		require.ErrorIs(t, err, redaction.ErrNilRedactor)

		var tagCount int
		require.NoError(t, db.QueryRow(`select count(*) from eval_tags`).Scan(&tagCount))
		assert.Equal(t, 1, tagCount)

		var note string
		require.NoError(t, db.QueryRow(`select note from eval_notes where scope_key = $1`, runID).Scan(&note))
		assert.Equal(t, "keep-note", note)
		return nil
	}))

	_, err = normalizeSealedEvalTag(redaction.RedactedString{})
	require.ErrorIs(t, err, redaction.ErrUnsealedPayload)
	_, err = normalizeSealedEvalNote(redaction.RedactedString{})
	require.ErrorIs(t, err, redaction.ErrUnsealedPayload)
}

func TestStoreDoorsRejectUnsealedPayloadsAndWriteZeroRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })

	sealedOK := redactiontest.SealString(t, "ok")
	expID := duckdb.UUID(uuid.New())
	caseID := duckdb.UUID(uuid.New())
	resID := duckdb.UUID(uuid.New())
	stepID := duckdb.UUID(uuid.New())
	gradeID := duckdb.UUID(uuid.New())

	validExp := func() *preparedExperiment {
		return &preparedExperiment{
			id:                expID,
			evaluation:        sealedOK,
			name:              sealedOK,
			source:            sealedOK,
			observedTimestamp: 1_700_000_000_000_000_000,
		}
	}

	t.Run("insertEvalRecord_unsealed_fields", func(t *testing.T) {
		recordCases := []struct {
			name    string
			exp     *preparedExperiment
			cases   []preparedCase
			results []preparedResult
		}{
			{
				name: "unsealed_evaluation",
				exp:  &preparedExperiment{id: expID, name: sealedOK, source: sealedOK},
			},
			{
				name: "unsealed_sourcePath_storedString",
				exp: func() *preparedExperiment {
					e := validExp()
					e.sourcePath = &storedString{}
					return e
				}(),
			},
			{
				name: "unsealed_summary_grade_explanation",
				exp: func() *preparedExperiment {
					e := validExp()
					e.summaryGrades = []preparedGrade{{id: gradeID, explanation: &storedString{}}}
					return e
				}(),
			},
			{
				name:  "unsealed_case_name",
				exp:   validExp(),
				cases: []preparedCase{{id: caseID, name: &storedString{}}},
			},
			{
				name:    "unsealed_result_status",
				exp:     validExp(),
				results: []preparedResult{{id: resID, caseID: caseID, status: &redaction.RedactedString{}}},
			},
			{
				name: "unsealed_result_grade_grader",
				exp:  validExp(),
				results: []preparedResult{{
					id:     resID,
					caseID: caseID,
					grades: []preparedGrade{{id: gradeID, grader: &storedString{}}},
				}},
			},
		}

		for _, tc := range recordCases {
			t.Run(tc.name, func(t *testing.T) {
				err := st.WithConn(func(conn driver.Conn) error {
					return insertEvalRecord(ctx, conn, tc.exp, duckdb.UUID(uuid.New()), tc.cases, tc.results)
				})
				require.ErrorIs(t, err, redaction.ErrUnsealedPayload)
				assertZeroEvalAndRejectionRows(t, st)
			})
		}
	})

	t.Run("insertEvalSteps_unsealed_fields", func(t *testing.T) {
		stepCases := []struct {
			name string
			step preparedStep
		}{
			{name: "unsealed_sourceStepID", step: preparedStep{id: stepID, sourceStepID: &redaction.RedactedString{}}},
			{name: "unsealed_parentStepID", step: preparedStep{id: stepID, parentStepID: &stepLink{}}},
			{name: "unsealed_turnStepID", step: preparedStep{id: stepID, turnStepID: &stepLink{}}},
			{name: "unsealed_kind", step: preparedStep{id: stepID, kind: &redaction.RedactedString{}}},
			{name: "unsealed_name", step: preparedStep{id: stepID, name: &redaction.RedactedString{}}},
			{name: "unsealed_status", step: preparedStep{id: stepID, status: &redaction.RedactedString{}}},
			{name: "unsealed_errorMessage", step: preparedStep{id: stepID, errorMessage: &redaction.RedactedString{}}},
			{name: "unsealed_costCurrency", step: preparedStep{id: stepID, costCurrency: &redaction.RedactedString{}}},
		}
		for _, tc := range stepCases {
			t.Run(tc.name, func(t *testing.T) {
				err := st.WithConn(func(conn driver.Conn) error {
					return insertEvalSteps(ctx, conn, expID, []preparedResult{{
						id:     resID,
						caseID: caseID,
						steps:  []preparedStep{tc.step},
					}})
				})
				require.ErrorIs(t, err, redaction.ErrUnsealedPayload)
				assertZeroEvalAndRejectionRows(t, st)
			})
		}
	})

	t.Run("search_builders_and_helpers_fail_closed", func(t *testing.T) {
		rootKey := ingest.FormatUUID(expID)
		expRef := "experiment:experiment:" + rootKey

		_, err := (*storedString)(nil).value()
		require.ErrorIs(t, err, redaction.ErrUnsealedPayload)
		_, err = (*stepLink)(nil).value()
		require.ErrorIs(t, err, redaction.ErrUnsealedPayload)

		_, err = buildExperimentSearchObj(&preparedExperiment{id: expID, name: sealedOK, source: sealedOK})
		require.ErrorIs(t, err, redaction.ErrUnsealedPayload)

		_, err = buildCaseSearchObj(expID, expRef, preparedCase{id: caseID, name: &storedString{}})
		require.ErrorIs(t, err, redaction.ErrUnsealedPayload)

		_, err = buildResultSearchObj(rootKey, expRef, preparedResult{id: resID, caseID: caseID, errorMessage: &redaction.RedactedString{}})
		require.ErrorIs(t, err, redaction.ErrUnsealedPayload)

		_, err = buildGradeSearchObj(rootKey, expRef, preparedGrade{id: gradeID, explanation: &storedString{}})
		require.ErrorIs(t, err, redaction.ErrUnsealedPayload)

		_, err = buildPreparedCase(expID, expRef, caseID, redactedCaseInput{})
		require.ErrorIs(t, err, redaction.ErrUnsealedPayload)

		_, _, _, _, err = extractStepScalarExtras(RedactedValue{})
		require.ErrorIs(t, err, redaction.ErrUnsealedPayload)

		err = resolveStepLinks([]preparedStep{{id: stepID, parentStepID: &stepLink{}}})
		require.ErrorIs(t, err, redaction.ErrUnsealedPayload)

		_, _, _, err = prepareBatch(ExperimentBatch{Evaluation: "e", Source: "s"}, nil, 1)
		require.ErrorIs(t, err, redaction.ErrNilRedactor)

		_, _, err = redactAndIdentifyCase(nil, CaseInput{Input: StringValue("x")})
		require.ErrorIs(t, err, redaction.ErrNilRedactor)

		_, err = prepareResult(nil, expID, 1, caseID, expRef, ResultInput{})
		require.ErrorIs(t, err, redaction.ErrNilRedactor)

		_, err = prepareGrade(nil, rootKey, expRef, GradeInput{}, func(_, _, _ *string) duckdb.UUID { return gradeID })
		require.ErrorIs(t, err, redaction.ErrNilRedactor)

		_, err = prepareStep(nil, rootKey, expRef, resID, 0, StepInput{})
		require.ErrorIs(t, err, redaction.ErrNilRedactor)
	})
}

func TestDeterministicIDParityWithSecretsRedactedAcrossAllStoredAndSearchColumns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st, err := store.NewStore(ctx, "", zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })

	red := redactiontest.Default(t)

	const (
		tokEval   = "sk-proj-evalSecretToken1234567890abcd"
		tokName   = "sk-proj-nameSecretToken1234567890abcd"
		tokSrc    = "sk-proj-srcSecretToken1234567890abcde"
		tokEvalID = "sk-proj-evalIDToken1234567890abcdefgh"
		tokPath   = "sk-proj-pathSecretToken1234567890abcd"
		tokModel  = "sk-proj-modelSecretToken1234567890abc"
		tokAgent  = "sk-proj-agentSecretToken1234567890abc"
		tokPrompt = "sk-proj-promptSecretToken1234567890ab"
		tokCaseID = "sk-proj-caseIDToken1234567890abcdefgh"
		tokCaseIn = "sk-proj-caseInToken1234567890abcdefgh"
		tokCaseTg = "sk-proj-caseTgToken1234567890abcdefgh"
		tokResID  = "sk-proj-resIDToken1234567890abcdefghi"
		tokResErr = "sk-proj-resErrToken1234567890abcdefgh"
		tokResOut = "sk-proj-resOutToken1234567890abcdefgh"
		tokSumGrd = "sk-proj-sumGrdToken1234567890abcdefgh"
		tokResGrd = "sk-proj-resGrdToken1234567890abcdefgh"
		tokStepID = "sk-proj-stepIDToken1234567890abcdefgh"
		tokExtPar = "sk-proj-extParToken1234567890abcdefgh"
		tokStpErr = "sk-proj-stpErrToken1234567890abcdefgh"
	)

	caseInput := CaseInput{
		SourceCaseID: strPtrSealed("case-" + tokCaseID),
		Ordinal:      u64PtrSealed(1),
		Name:         strPtrSealed("Case " + tokCaseID),
		Input:        StringValue("prompt " + tokCaseIn),
		Target:       StringValue("target " + tokCaseTg),
		Metadata:     MapValue(map[string]Value{"api_key": StringValue("meta-" + tokCaseIn)}),
	}
	sumGrade := GradeInput{
		SourceGradeID: strPtrSealed("sg-" + tokSumGrd),
		Name:          strPtrSealed("sum-" + tokSumGrd),
		Grader:        strPtrSealed("grader-" + tokSumGrd),
		Passed:        boolPtrSealed(true),
		Score:         f64PtrSealed(1.0),
		Explanation:   strPtrSealed("exp-" + tokSumGrd),
		Extras:        MapValue(map[string]Value{"note": StringValue("Bearer " + tokSumGrd)}),
	}
	resGrade := GradeInput{
		SourceGradeID: strPtrSealed("rg-" + tokResGrd),
		Name:          strPtrSealed("res-" + tokResGrd),
		Grader:        strPtrSealed("rgrader-" + tokResGrd),
		Passed:        boolPtrSealed(false),
		Score:         f64PtrSealed(0.0),
		Explanation:   strPtrSealed("rexp-" + tokResGrd),
		Extras:        MapValue(map[string]Value{"note": StringValue("Bearer " + tokResGrd)}),
	}
	stepIn := StepInput{
		SourceStepID: strPtrSealed("step-" + tokStepID),
		ParentStepID: strPtrSealed("ext-" + tokExtPar),
		Ordinal:      u64PtrSealed(0),
		Kind:         strPtrSealed("tool-" + tokStepID),
		Name:         strPtrSealed("call-" + tokStepID),
		Status:       strPtrSealed("err-" + tokStepID),
		ErrorMessage: strPtrSealed("boom " + tokStpErr),
		Input:        StringValue("in " + tokStepID),
		Output:       StringValue("out " + tokStepID),
		CostCurrency: strPtrSealed("cur-" + tokStepID),
		Extras:       MapValue(map[string]Value{"secret": StringValue(tokStepID)}),
	}

	batch := ExperimentBatch{
		Evaluation:        "eval-" + tokEval,
		Name:              "run-" + tokName,
		Source:            "src-" + tokSrc,
		SourceEvalID:      strPtrSealed("eid-" + tokEvalID),
		SourcePath:        strPtrSealed("/tmp/" + tokPath),
		Model:             strPtrSealed("model-" + tokModel),
		Agent:             strPtrSealed("agent-" + tokAgent),
		PromptVariant:     strPtrSealed("pv-" + tokPrompt),
		CostCurrency:      strPtrSealed("usd-" + tokEval),
		Config:            MapValue(map[string]Value{"token": StringValue(tokEval)}),
		Metadata:          MapValue(map[string]Value{"info": StringValue("Bearer " + tokName)}),
		ObservedTimestamp: 1_700_000_000_000_000_000,
		SummaryGrades:     []GradeInput{sumGrade},
		Results: []ResultInput{
			{
				Case:           caseInput,
				SourceResultID: strPtrSealed("res-" + tokResID),
				RepeatIndex:    u64PtrSealed(0),
				Status:         strPtrSealed("fail-" + tokResID),
				ErrorMessage:   strPtrSealed("err " + tokResErr),
				Output:         StringValue("out " + tokResOut),
				CostCurrency:   strPtrSealed("usd-" + tokResID),
				Extras:         MapValue(map[string]Value{"detail": StringValue(tokResOut)}),
				Grades:         []GradeInput{resGrade},
				Steps:          []StepInput{stepIn},
			},
		},
	}

	// Expected deterministic UUIDs hashed strictly over RAW inputs.
	wantExpID := ExperimentID(
		strings.TrimSpace(batch.Source),
		batch.SourceEvalID,
		strings.TrimSpace(batch.Evaluation),
		strings.TrimSpace(batch.Name),
		batch.Model,
		batch.Agent,
		batch.PromptVariant,
	)
	wantCaseID, err := CaseID(caseInput.SourceCaseID, caseInput.Input, caseInput.Target)
	require.NoError(t, err)
	wantResID := ResultID(wantExpID, batch.Results[0].SourceResultID, wantCaseID, batch.Results[0].RepeatIndex)
	wantSumGradeID := SummaryGradeID(wantExpID, sumGrade.SourceGradeID, sumGrade.Name, sumGrade.Grader, 0)
	wantResGradeID := ResultGradeID(wantResID, resGrade.SourceGradeID, resGrade.Name, resGrade.Grader, 0)
	wantStepID := StepID(wantResID, stepIn.SourceStepID, stepIn.Ordinal, 0, stepIn.Kind, stepIn.Name)

	out, err := IngestExperiment(ctx, st, batch, red)
	require.NoError(t, err)
	assert.Equal(t, wantExpID, out.ExperimentID)

	allTokens := []string{
		tokEval, tokName, tokSrc, tokEvalID, tokPath, tokModel, tokAgent, tokPrompt,
		tokCaseID, tokCaseIn, tokCaseTg, tokResID, tokResErr, tokResOut,
		tokSumGrd, tokResGrd, tokStepID, tokExtPar, tokStpErr,
	}

	require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
		var gotExpID, gotCaseID, gotResID, gotStepID string
		require.NoError(t, db.QueryRow(`select id::varchar from eval_experiments`).Scan(&gotExpID))
		require.NoError(t, db.QueryRow(`select id::varchar from eval_cases`).Scan(&gotCaseID))
		require.NoError(t, db.QueryRow(`select id::varchar from eval_results`).Scan(&gotResID))
		require.NoError(t, db.QueryRow(`select id::varchar from eval_step_rows`).Scan(&gotStepID))
		assert.Equal(t, ingest.FormatUUID(wantExpID), gotExpID)
		assert.Equal(t, ingest.FormatUUID(wantCaseID), gotCaseID)
		assert.Equal(t, ingest.FormatUUID(wantResID), gotResID)
		assert.Equal(t, ingest.FormatUUID(wantStepID), gotStepID)

		var gotGradeIDs []string
		rows, err := db.Query(`select id::varchar from eval_grades`)
		require.NoError(t, err)
		defer rows.Close()
		for rows.Next() {
			var gid string
			require.NoError(t, rows.Scan(&gid))
			gotGradeIDs = append(gotGradeIDs, gid)
		}
		require.NoError(t, rows.Err())
		assert.ElementsMatch(t, []string{ingest.FormatUUID(wantSumGradeID), ingest.FormatUUID(wantResGradeID)}, gotGradeIDs)

		// Dump every stored table and searchindex table as text and assert zero secret leakage.
		dumpQueries := []struct {
			name string
			sql  string
		}{
			{"eval_records", `select cast(eval_records as varchar) from eval_records`},
			{"eval_step_rows", `select cast(eval_step_rows as varchar) from eval_step_rows`},
			{"eval_step_payloads", `select cast(eval_step_payloads as varchar) from eval_step_payloads`},
			{"search_owners", `select cast(search_owners as varchar) from search_owners`},
			{"search_paths", `select cast(search_paths as varchar) from search_paths`},
			{"search_values", `select cast(search_values as varchar) from search_values`},
			{"search_tokens", `select cast(search_tokens as varchar) from search_tokens`},
		}
		for _, dq := range dumpQueries {
			qRows, qErr := db.Query(dq.sql)
			require.NoError(t, qErr, dq.name)
			var combined strings.Builder
			for qRows.Next() {
				var rowStr string
				require.NoError(t, qRows.Scan(&rowStr))
				combined.WriteString(rowStr)
				combined.WriteByte('\n')
			}
			require.NoError(t, qRows.Err())
			require.NoError(t, qRows.Close())
			dumped := combined.String()
			for _, secret := range allTokens {
				assert.NotContains(t, dumped, secret, "leaked secret in %s", dq.name)
			}
		}

		// Confirm external dangling parentStepID was redacted (not dropped, not raw).
		var gotParent string
		require.NoError(t, db.QueryRow(`select parent_step_id from eval_step_rows`).Scan(&gotParent))
		assert.Equal(t, "ext-"+redaction.Mask, gotParent)
		return nil
	}))
}

func TestInheritStoredStateParityAndStepLinksUnderCustomRedactor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("inheritStoredState_multi_revision_parity", func(t *testing.T) {
		st, err := store.NewStore(ctx, "", zap.NewNop())
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, st.Close()) })
		red := redactiontest.Default(t)

		rev1 := ExperimentBatch{
			Evaluation:        "inherit-suite",
			Name:              "run-inherit",
			Source:            "harbor",
			SourceEvalID:      strPtrSealed("inherit-1"),
			SourcePath:        strPtrSealed("/runs/sk-proj-pathSecretToken1234567890abcd/results.json"),
			CostCurrency:      strPtrSealed("USD"),
			Config:            MapValue(map[string]Value{"mode": StringValue("fast"), "api_key": StringValue("raw-cfg-key")}),
			Metadata:          MapValue(map[string]Value{"owner": StringValue("team-a")}),
			ObservedTimestamp: 1_700_000_000_000_000_000,
			SummaryGrades: []GradeInput{
				{
					SourceGradeID: strPtrSealed("sg-1"),
					Name:          strPtrSealed("accuracy"),
					Grader:        strPtrSealed("judge"),
					Score:         f64PtrSealed(0.9),
					Explanation:   strPtrSealed("token Bearer gradeSecret123"),
				},
			},
			Results: []ResultInput{
				{
					Case: CaseInput{
						SourceCaseID: strPtrSealed("case-1"),
						Ordinal:      u64PtrSealed(1),
						Name:         strPtrSealed("Case Bearer caseSecret123"),
						Input:        StringValue("prompt-1"),
						Metadata:     MapValue(map[string]Value{"difficulty": StringValue("hard")}),
					},
					SourceResultID: strPtrSealed("res-1"),
					Status:         strPtrSealed("passed"),
				},
			},
		}
		out1, err := IngestExperiment(ctx, st, rev1, red)
		require.NoError(t, err)
		assert.Equal(t, 1, out1.WrittenResults)

		// Revision 2 omits SourcePath, CostCurrency, Config, Metadata, SummaryGrades, ObservedTimestamp,
		// and re-ingests the same Case without Name/Metadata while adding a second Result.
		rev2 := ExperimentBatch{
			Evaluation:   "inherit-suite",
			Name:         "run-inherit",
			Source:       "harbor",
			SourceEvalID: strPtrSealed("inherit-1"),
			Results: []ResultInput{
				{
					Case: CaseInput{
						SourceCaseID: strPtrSealed("case-1"),
						Input:        StringValue("prompt-1"),
					},
					SourceResultID: strPtrSealed("res-2"),
					Status:         strPtrSealed("failed"),
				},
			},
		}
		out2, err := IngestExperiment(ctx, st, rev2, red)
		require.NoError(t, err)
		assert.Equal(t, out1.ExperimentID, out2.ExperimentID)
		assert.Equal(t, 1, out2.WrittenResults)

		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			var srcPath, currency, cfgStr, metaStr string
			var obs uint64
			require.NoError(t, db.QueryRow(`select source_path, cost_currency, config::varchar, metadata::varchar, observed_timestamp from eval_experiments`).Scan(&srcPath, &currency, &cfgStr, &metaStr, &obs))
			assert.Equal(t, "/runs/"+redaction.Mask+"/results.json", srcPath)
			assert.Equal(t, "USD", currency)
			assert.Contains(t, cfgStr, redaction.Mask)
			assert.NotContains(t, cfgStr, "raw-cfg-key")
			assert.Contains(t, metaStr, "team-a")
			assert.Equal(t, uint64(1_700_000_000_000_000_000), obs)

			var sumExp string
			require.NoError(t, db.QueryRow(`select explanation from eval_grades where result_id is null`).Scan(&sumExp))
			assert.Equal(t, "token "+redaction.Mask, sumExp)

			var caseName, caseMeta string
			require.NoError(t, db.QueryRow(`select name, metadata::varchar from eval_cases`).Scan(&caseName, &caseMeta))
			assert.Equal(t, "Case "+redaction.Mask, caseName)
			assert.Contains(t, caseMeta, "hard")
			return nil
		}))
	})

	t.Run("resolveStepLinks_preserves_UUIDs_under_hex_matching_custom_redactor", func(t *testing.T) {
		st, err := store.NewStore(ctx, "", zap.NewNop())
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, st.Close()) })

		// Deliberately aggressive custom pattern matching any 4+ hex digits;
		// canonical UUID links minted by resolveStepLinks must NOT be redacted.
		customRed, err := redaction.WithCustomRules(nil, []string{`[0-9a-fA-F]{4,}`})
		require.NoError(t, err)

		expBatch := ExperimentBatch{
			Evaluation:        "link-suite",
			Name:              "run-links",
			Source:            "harbor",
			ObservedTimestamp: 1_700_000_000_000_000_000,
			Results: []ResultInput{
				{
					Case:           CaseInput{SourceCaseID: strPtrSealed("c-link"), Input: StringValue("q")},
					SourceResultID: strPtrSealed("r-link"),
					Status:         strPtrSealed("passed"),
					Steps: []StepInput{
						{
							SourceStepID: strPtrSealed("model-root"),
							Ordinal:      u64PtrSealed(0),
							Kind:         strPtrSealed("model"),
							Name:         strPtrSealed("llm"),
							localKey:     "local-model",
						},
						{
							// Pass 2: tool pointing to model via parent_step_id (bySource) lifts into turn_step_id.
							SourceStepID: strPtrSealed("tool-child"),
							ParentStepID: strPtrSealed("model-root"),
							Ordinal:      u64PtrSealed(1),
							Kind:         strPtrSealed("tool"),
							Name:         strPtrSealed("grep"),
						},
						{
							// Local key resolution via turnLocalKey.
							SourceStepID: strPtrSealed("obs-local"),
							Ordinal:      u64PtrSealed(2),
							Kind:         strPtrSealed("observation"),
							Name:         strPtrSealed("out"),
							turnLocalKey: "local-model",
						},
						{
							// External dangling reference matching custom redactor must be redacted.
							SourceStepID: strPtrSealed("dangling"),
							ParentStepID: strPtrSealed("ext-deadbeef-ref"),
							Ordinal:      u64PtrSealed(3),
							Kind:         strPtrSealed("tool"),
							Name:         strPtrSealed("ext"),
						},
						{
							// Pass 3: 2-node turn cycle breaks by clearing earliest cycle member.
							SourceStepID: strPtrSealed("cyc-a"),
							TurnStepID:   strPtrSealed("cyc-b"),
							Ordinal:      u64PtrSealed(4),
							Kind:         strPtrSealed("model"),
							Name:         strPtrSealed("cyc-a"),
						},
						{
							SourceStepID: strPtrSealed("cyc-b"),
							TurnStepID:   strPtrSealed("cyc-a"),
							Ordinal:      u64PtrSealed(5),
							Kind:         strPtrSealed("model"),
							Name:         strPtrSealed("cyc-b"),
						},
					},
				},
			},
		}

		_, err = IngestExperiment(ctx, st, expBatch, customRed)
		require.NoError(t, err)

		type stepRow struct {
			id       string
			parentID sql.NullString
			turnID   sql.NullString
		}
		byOrder := map[uint32]stepRow{}
		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			rows, qErr := db.Query(`select step_order, id::varchar, parent_step_id, turn_step_id from eval_step_rows order by step_order`)
			require.NoError(t, qErr)
			defer rows.Close()
			for rows.Next() {
				var order uint32
				var r stepRow
				require.NoError(t, rows.Scan(&order, &r.id, &r.parentID, &r.turnID))
				byOrder[order] = r
			}
			return rows.Err()
		}))

		modelID := byOrder[0].id
		// Step 1 (tool-child): parent lifted to nil, turn_step_id == exact model UUID (not masked!).
		assert.False(t, byOrder[1].parentID.Valid)
		assert.True(t, byOrder[1].turnID.Valid)
		assert.Equal(t, modelID, byOrder[1].turnID.String)
		_, parseErr := uuid.Parse(byOrder[1].turnID.String)
		require.NoError(t, parseErr)

		// Step 2 (obs-local): resolved via turnLocalKey to exact model UUID.
		assert.True(t, byOrder[2].turnID.Valid)
		assert.Equal(t, modelID, byOrder[2].turnID.String)

		// Step 3 (dangling): non-UUID unresolved external ref redacted.
		assert.True(t, byOrder[3].parentID.Valid)
		assert.Equal(t, "ext-"+redaction.Mask+"-ref", byOrder[3].parentID.String)

		// Steps 4 & 5 (2-node cycle): earliest (step 4) cleared, step 5 still points to step 4's exact UUID.
		assert.False(t, byOrder[4].turnID.Valid)
		assert.True(t, byOrder[5].turnID.Valid)
		assert.Equal(t, byOrder[4].id, byOrder[5].turnID.String)
	})

	t.Run("extractStepScalarExtras_no_double_redaction_or_trim_mismatch", func(t *testing.T) {
		st, err := store.NewStore(ctx, "", zap.NewNop())
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, st.Close()) })

		// Two non-idempotent / anchor-sensitive custom rules:
		// - `\*{2}` would double-expand "****" into "********" if redacted twice.
		// - `^step-` would mask "  step-1  " if trimmed before a second redaction pass.
		customRed, err := redaction.WithCustomRules(nil, []string{`\*{2}`, `^step-`})
		require.NoError(t, err)

		batch := ExperimentBatch{
			Evaluation:        "extras-link-suite",
			Name:              "run-extras-links",
			Source:            "harbor",
			ObservedTimestamp: 1_700_000_000_000_000_000,
			Results: []ResultInput{
				{
					Case:           CaseInput{SourceCaseID: strPtrSealed("c-ex"), Input: StringValue("q")},
					SourceResultID: strPtrSealed("r-ex"),
					Status:         strPtrSealed("passed"),
					Steps: []StepInput{
						{
							SourceStepID: strPtrSealed("  step-1  "),
							Ordinal:      u64PtrSealed(0),
							Kind:         strPtrSealed("agent"),
							Name:         strPtrSealed("root"),
						},
						{
							// Whitespace-padded parent_step_id in Extras must match bySource["step-1"]
							// identically to SourceStepID sealing-then-trimming.
							SourceStepID: strPtrSealed("child-1"),
							Ordinal:      u64PtrSealed(1),
							Kind:         strPtrSealed("tool"),
							Name:         strPtrSealed("child"),
							Extras: MapValue(map[string]Value{
								"parent_step_id": StringValue("  step-1  "),
							}),
						},
						{
							// Secret in Extras.parent_step_id must be masked once to "****",
							// matching eval_step_payloads.extras without expanding to "********".
							SourceStepID: strPtrSealed("dangling-secret"),
							Ordinal:      u64PtrSealed(2),
							Kind:         strPtrSealed("tool"),
							Name:         strPtrSealed("ext"),
							Extras: MapValue(map[string]Value{
								"parent_step_id": StringValue("Bearer rawSecretTok123"),
							}),
						},
					},
				},
			},
		}

		_, err = IngestExperiment(ctx, st, batch, customRed)
		require.NoError(t, err)

		type stepRow struct {
			id       string
			parentID sql.NullString
		}
		byOrder := map[uint32]stepRow{}
		require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
			rows, qErr := db.Query(`select step_order, id::varchar, parent_step_id from eval_step_rows order by step_order`)
			require.NoError(t, qErr)
			defer rows.Close()
			for rows.Next() {
				var order uint32
				var r stepRow
				require.NoError(t, rows.Scan(&order, &r.id, &r.parentID))
				byOrder[order] = r
			}
			return rows.Err()
		}))

		// Step 1 resolved via bySource["step-1"] to Step 0's canonical UUID.
		assert.True(t, byOrder[1].parentID.Valid)
		assert.Equal(t, byOrder[0].id, byOrder[1].parentID.String)

		// Step 2 masked once to "****" (not expanded to "********").
		assert.True(t, byOrder[2].parentID.Valid)
		assert.Equal(t, redaction.Mask, byOrder[2].parentID.String)
	})
}
