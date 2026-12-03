//go:build evals

package evals

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/google/uuid"
)

func stableUUID(parts ...string) duckdb.UUID {
	sum := sha256Bytes(parts...)
	var id duckdb.UUID
	copy(id[:], sum[:16])
	return id
}

func derefTrim(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

// ExperimentID computes the deterministic SHA-256 UUID for an Experiment.
// When sourceEvalID is present, display labels and file paths do not alter the ID.
func ExperimentID(source string, sourceEvalID *string, evaluation, name string, model, agent, promptVariant *string) duckdb.UUID {
	evalID := derefTrim(sourceEvalID)
	if evalID != "" {
		return stableUUID(
			"eval:experiment",
			strings.TrimSpace(source),
			evalID,
			derefTrim(model),
			derefTrim(agent),
			derefTrim(promptVariant),
		)
	}
	return stableUUID(
		"eval:experiment:unnamed",
		strings.TrimSpace(source),
		strings.TrimSpace(evaluation),
		strings.TrimSpace(name),
		derefTrim(model),
		derefTrim(agent),
		derefTrim(promptVariant),
	)
}

// CleanOptionalID returns a trimmed identifier, or nil when raw is nil or whitespace.
// Numeric string identifiers (such as "1001" or "0042") are preserved verbatim,
// while unnamed array positions belong on CaseInput.Ordinal rather than SourceCaseID.
func CleanOptionalID(raw *string) *string {
	if raw == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// CaseID hashes an optional source task ID together with the canonical input
// and expected target digests so shared Cases match across Experiments regardless of Ordinal.
func CaseID(sourceCaseID *string, input, target Value) (duckdb.UUID, error) {
	inDigest, err := input.CanonicalDigest()
	if err != nil {
		return duckdb.UUID{}, fmt.Errorf("case input: %w", err)
	}
	targetDigest, err := target.CanonicalDigest()
	if err != nil {
		return duckdb.UUID{}, fmt.Errorf("case target: %w", err)
	}
	named := derefTrim(CleanOptionalID(sourceCaseID))
	return stableUUID("eval:case", named, inDigest, targetDigest), nil
}

// ResultID hashes Experiment UUID plus received source result ID, falling back
// to Case UUID and repeat index when source result ID is absent.
func ResultID(experimentID duckdb.UUID, sourceResultID *string, caseID duckdb.UUID, repeatIndex *uint64) duckdb.UUID {
	if src := derefTrim(sourceResultID); src != "" {
		return stableUUID("eval:result:source", ingest.FormatUUID(experimentID), src)
	}
	var repeat uint64
	if repeatIndex != nil {
		repeat = *repeatIndex
	}
	return stableUUID(
		"eval:result:case",
		ingest.FormatUUID(experimentID),
		ingest.FormatUUID(caseID),
		strconv.FormatUint(repeat, 10),
	)
}

// SummaryGradeID hashes Experiment UUID and source grade ID (or name, grader, and ordinal).
func SummaryGradeID(experimentID duckdb.UUID, sourceGradeID, name, grader *string, ordinal uint64) duckdb.UUID {
	if src := derefTrim(sourceGradeID); src != "" {
		return stableUUID("eval:grade:experiment:source", ingest.FormatUUID(experimentID), src)
	}
	return stableUUID(
		"eval:grade:experiment",
		ingest.FormatUUID(experimentID),
		derefTrim(name),
		derefTrim(grader),
		strconv.FormatUint(ordinal, 10),
	)
}

// ResultGradeID hashes Result UUID and source grade ID (or name, grader, and ordinal).
func ResultGradeID(resultID duckdb.UUID, sourceGradeID, name, grader *string, ordinal uint64) duckdb.UUID {
	if src := derefTrim(sourceGradeID); src != "" {
		return stableUUID("eval:grade:result:source", ingest.FormatUUID(resultID), src)
	}
	return stableUUID(
		"eval:grade:result",
		ingest.FormatUUID(resultID),
		derefTrim(name),
		derefTrim(grader),
		strconv.FormatUint(ordinal, 10),
	)
}

// StepID hashes Result UUID and source step ID, or ordinal, slice index, kind, and name.
func StepID(resultID duckdb.UUID, sourceStepID *string, ordinal *uint64, sliceIndex uint64, kind, name *string) duckdb.UUID {
	if src := derefTrim(sourceStepID); src != "" {
		return stableUUID("eval:step:source", ingest.FormatUUID(resultID), src)
	}
	ordText := ""
	if ordinal != nil {
		ordText = strconv.FormatUint(*ordinal, 10)
	}
	return stableUUID(
		"eval:step:ordinal",
		ingest.FormatUUID(resultID),
		ordText,
		strconv.FormatUint(sliceIndex, 10),
		derefTrim(kind),
		derefTrim(name),
	)
}

// NormalizeTraceID parses a 32-hex-char OTLP trace ID or 36-char UUID string.
// Empty strings and all-zero trace IDs normalize to nil so trace_id is never all-zeros in DuckDB.
// Raw invalid strings are never echoed in returned errors so misaligned secret inputs cannot leak.
func NormalizeTraceID(raw *string) (*duckdb.UUID, error) {
	if raw == nil {
		return nil, nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return nil, nil
	}
	var parsed uuid.UUID
	if len(s) == 32 {
		decoded, err := hex.DecodeString(s)
		if err != nil {
			return nil, errors.New("invalid trace_id: expected 32 hex digits")
		}
		copy(parsed[:], decoded)
	} else {
		var err error
		parsed, err = uuid.Parse(s)
		if err != nil {
			return nil, errors.New("invalid trace_id: expected 32-hex or UUID format")
		}
	}
	if parsed == uuid.Nil {
		return nil, nil
	}
	out := duckdb.UUID(parsed)
	return &out, nil
}

// NormalizeSpanID parses an optional 16-hex-char OTLP span ID or uint64 span ID.
// Zero span IDs normalize to nil so unrecorded span links stay SQL NULL.
func NormalizeSpanID(hexID *string, numericID *uint64) (*uint64, error) {
	if numericID != nil && *numericID != 0 {
		v := *numericID
		return &v, nil
	}
	if hexID == nil {
		return nil, nil
	}
	s := strings.TrimSpace(*hexID)
	if s == "" {
		return nil, nil
	}
	if len(s) != 16 {
		return nil, errors.New("invalid span_id: expected 16 hex digits")
	}
	decoded, err := hex.DecodeString(s)
	if err != nil {
		return nil, errors.New("invalid span_id: invalid hex digits")
	}
	v := binary.BigEndian.Uint64(decoded)
	if v == 0 {
		return nil, nil
	}
	return &v, nil
}
