//go:build evals

package evals

import "github.com/duckdb/duckdb-go/v2"

const (
	// RejectionSignal identifies Evals rows in ingest_rejections and getStats.
	RejectionSignal = "evals"

	// KindEvalRefused tallies individual Result rows rejected by validation or DuckDB.
	KindEvalRefused = "eval_refused"

	// KindContainerInvalid tallies unreadable or malformed Eval files, archives, or Experiment headers.
	KindContainerInvalid = "eval_container_invalid"

	// MaxResultsPerRecord bounds each appended eval_records row so large runs stream in chunks.
	MaxResultsPerRecord = 512
)

// GradeInput describes one received Grade attached to an Experiment or Result.
type GradeInput struct {
	SourceGradeID     *string
	Name              *string
	Grader            *string
	Passed            *bool
	Score             *float64
	Explanation       *string
	TraceID           *string
	SpanIDHex         *string
	SpanID            *uint64
	ObservedTimestamp *uint64
	Extras            Value
}

// StepInput describes one recorded tool call, model turn, or retry on a Result.
type StepInput struct {
	SourceStepID      *string
	ParentStepID      *string
	TurnStepID        *string
	Ordinal           *uint64
	Kind              *string
	Name              *string
	Status            *string
	ErrorMessage      *string
	Input             Value
	Output            Value
	ObservedTimestamp *uint64
	StartTime         *uint64
	EndTime           *uint64
	Duration          *uint64
	InputTokens       *uint64
	OutputTokens      *uint64
	TotalTokens       *uint64
	Cost              *float64
	CostCurrency      *string
	TraceID           *string
	SpanIDHex         *string
	SpanID            *uint64
	Extras            Value
	localKey          string
	parentLocalKey    string
	turnLocalKey      string
}

// CaseInput describes one reusable task Case in an Evaluation.
type CaseInput struct {
	SourceCaseID *string
	Ordinal      *uint64
	Name         *string
	Input        Value
	Target       Value
	Metadata     Value
}

// ResultInput describes one execution of a Case (including repeats) in an Experiment.
type ResultInput struct {
	Case              CaseInput
	SourceResultID    *string
	RepeatIndex       *uint64
	Ordinal           *uint64
	Status            *string
	ErrorMessage      *string
	Output            Value
	ObservedTimestamp *uint64
	StartTime         *uint64
	EndTime           *uint64
	Duration          *uint64
	InputTokens       *uint64
	OutputTokens      *uint64
	TotalTokens       *uint64
	Cost              *float64
	CostCurrency      *string
	TraceID           *string
	SpanIDHex         *string
	SpanID            *uint64
	Extras            Value
	Grades            []GradeInput
	Steps             []StepInput
	RowError          error
}

// ExperimentBatch describes one Experiment header, planned/unrun Cases, and Result rows to ingest.
type ExperimentBatch struct {
	Evaluation        string
	Name              string
	Source            string
	SourceEvalID      *string
	SourcePath        *string
	Model             *string
	Agent             *string
	PromptVariant     *string
	Config            Value
	Metadata          Value
	ObservedTimestamp uint64
	StartTime         *uint64
	EndTime           *uint64
	Duration          *uint64
	InputTokens       *uint64
	OutputTokens      *uint64
	TotalTokens       *uint64
	Cost              *float64
	CostCurrency      *string
	TraceID           *string
	SpanIDHex         *string
	SpanID            *uint64
	SummaryGrades     []GradeInput
	Cases             []CaseInput
	Results           []ResultInput
}

// IngestOutcome reports what IngestExperiment committed or refused.
type IngestOutcome struct {
	ExperimentID     duckdb.UUID
	WrittenRecords   int
	WrittenResults   int
	SkippedUnchanged int
	RejectedResults  int
}
