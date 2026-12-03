//go:build evals

package evals

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/duckdb/duckdb-go/v2"
)

// ImportOptions customizes optional display metadata when importing spooled temp files.
type ImportOptions struct {
	// DisplayName overrides the file/folder stem used for fallback Evaluation and Experiment names.
	DisplayName string
	// RecordedSourcePath sets SourcePath on imported Experiments (omit for spooled browser uploads).
	RecordedSourcePath *string
}

// ImportSummary aggregates outcomes across all Experiment chunks committed from one path.
type ImportSummary struct {
	Format           SourceFormat
	ExperimentIDs    []duckdb.UUID
	Experiments      int
	WrittenRecords   int
	WrittenResults   int
	SkippedUnchanged int
	RejectedResults  int
}

// ImportPath detects the container format of rawPath, streams bounded chunks through the
// matching pure mapper into IngestExperiment, and records upfront container failures in ingest_rejections.
func ImportPath(
	ctx context.Context,
	st *store.Store,
	rawPath string,
	redactor *redaction.Redactor,
	opts ImportOptions,
) (ImportSummary, error) {
	if err := ctx.Err(); err != nil {
		return ImportSummary{}, err
	}
	if redactor == nil {
		var err error
		redactor, err = redaction.Default()
		if err != nil {
			return ImportSummary{}, fmt.Errorf("load default redactor: %w", err)
		}
	}

	if preErr := checkPreDetectFileBounds(rawPath); preErr != nil {
		if !errors.Is(preErr, context.Canceled) && !errors.Is(preErr, context.DeadlineExceeded) {
			preErr = errors.Join(preErr, RecordContainerFailure(ctx, st, 1))
		}
		return ImportSummary{}, preErr
	}

	format, err := DetectPathFormat(ctx, rawPath)
	if err != nil {
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			err = errors.Join(err, RecordContainerFailure(ctx, st, 1))
		}
		return ImportSummary{}, err
	}
	if !format.IsEvalsFormat() {
		containerErr := fmt.Errorf("%w: unsupported Evals input format %q", ErrInvalidContainer, format)
		return ImportSummary{Format: format}, errors.Join(containerErr, RecordContainerFailure(ctx, st, 1))
	}

	stem := deriveDisplayStem(rawPath, opts.DisplayName)
	summary := ImportSummary{Format: format}
	seenExp := map[duckdb.UUID]bool{}
	ingestedAny := false

	emitChunked := func(batch ExperimentBatch) error {
		return ingestBatchInBoundedChunks(ctx, st, batch, redactor, func(outcome IngestOutcome) {
			ingestedAny = true
			if !seenExp[outcome.ExperimentID] {
				seenExp[outcome.ExperimentID] = true
				summary.ExperimentIDs = append(summary.ExperimentIDs, outcome.ExperimentID)
			}
			summary.WrittenRecords += outcome.WrittenRecords
			summary.WrittenResults += outcome.WrittenResults
			summary.SkippedUnchanged += outcome.SkippedUnchanged
			summary.RejectedResults += outcome.RejectedResults
		})
	}

	runErr := dispatchFormatImport(ctx, format, rawPath, stem, strings.TrimSpace(opts.DisplayName), opts.RecordedSourcePath, emitChunked)
	summary.Experiments = len(summary.ExperimentIDs)
	if runErr != nil {
		if !ingestedAny && !errors.Is(runErr, context.Canceled) && !errors.Is(runErr, context.DeadlineExceeded) &&
			errors.Is(runErr, ErrInvalidContainer) {
			if !errors.Is(runErr, errAlreadyRecordedContainerFailure) {
				runErr = errors.Join(runErr, RecordContainerFailure(ctx, st, 1))
			}
		}
		return summary, runErr
	}
	return summary, nil
}

var errAlreadyRecordedContainerFailure = errors.New("container failure already recorded")

func ingestBatchInBoundedChunks(
	ctx context.Context,
	st *store.Store,
	batch ExperimentBatch,
	redactor *redaction.Redactor,
	onOutcome func(IngestOutcome),
) error {
	if len(batch.Results) <= MaxResultsPerRecord {
		outcome, err := IngestExperiment(ctx, st, batch, redactor)
		if err != nil {
			if errors.Is(err, ErrInvalidContainer) {
				return errors.Join(err, errAlreadyRecordedContainerFailure)
			}
			return err
		}
		onOutcome(outcome)
		return nil
	}

	for start := 0; start < len(batch.Results); start += MaxResultsPerRecord {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := min(start+MaxResultsPerRecord, len(batch.Results))
		var chunk ExperimentBatch
		if start == 0 {
			chunk = batch
			chunk.Results = batch.Results[start:end]
		} else {
			chunk = ExperimentBatch{
				Evaluation:        batch.Evaluation,
				Name:              batch.Name,
				Source:            batch.Source,
				SourceEvalID:      batch.SourceEvalID,
				Model:             batch.Model,
				Agent:             batch.Agent,
				PromptVariant:     batch.PromptVariant,
				ObservedTimestamp: batch.ObservedTimestamp,
				Results:           batch.Results[start:end],
			}
		}
		outcome, err := IngestExperiment(ctx, st, chunk, redactor)
		if err != nil {
			if errors.Is(err, ErrInvalidContainer) {
				return errors.Join(err, errAlreadyRecordedContainerFailure)
			}
			return err
		}
		onOutcome(outcome)
	}
	return nil
}

func dispatchFormatImport(
	ctx context.Context,
	format SourceFormat,
	rawPath string,
	stem string,
	explicitDisplay string,
	sourcePath *string,
	emit func(ExperimentBatch) error,
) error {
	switch format {
	case FormatHarborDir:
		bundles, err := readHarborBundles(ctx, rawPath)
		if err != nil {
			return err
		}
		if len(bundles) == 1 && explicitDisplay != "" {
			bundles[0].RootName = stem
		} else if len(bundles) == 1 && strings.TrimSpace(bundles[0].RootName) == "" {
			bundles[0].RootName = stem
		}
		for _, bundle := range bundles {
			batches, mapErr := MapHarborBundle(bundle, sourcePath)
			if mapErr != nil {
				return mapErr
			}
			for _, b := range batches {
				if err := emit(b); err != nil {
					return err
				}
			}
		}
		return nil

	case FormatHarborFile:
		raw, info, err := readRegularFileBounded(rawPath, maxSingleJSONFileBytes)
		if err != nil {
			return err
		}
		doc, err := DecodeJSONValue(raw)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		batches, err := MapHarborSingleDocument(doc, stem, sourcePath, modTimeNanos(info.ModTime()))
		if err != nil {
			return err
		}
		for _, b := range batches {
			if err := emit(b); err != nil {
				return err
			}
		}
		return nil

	case FormatPromptfooSQLite:
		info, err := os.Lstat(filepath.Clean(rawPath))
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		abs, err := filepath.Abs(filepath.Clean(rawPath))
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		return streamPromptfooSQLite(ctx, abs, stem, sourcePath, modTimeNanos(info.ModTime()), emit)

	case FormatPromptfooJSON:
		raw, info, err := readRegularFileBounded(rawPath, maxSingleJSONFileBytes)
		if err != nil {
			return err
		}
		doc, err := DecodeJSONValue(raw)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		batches, err := MapPromptfooDocument(doc, stem, sourcePath, modTimeNanos(info.ModTime()))
		if err != nil {
			return err
		}
		for _, b := range batches {
			if err := emit(b); err != nil {
				return err
			}
		}
		return nil

	case FormatPromptfooJSONL:
		return streamPromptfooJSONL(ctx, rawPath, stem, sourcePath, emit)

	case FormatInspectArchive:
		return streamInspectArchive(ctx, rawPath, stem, sourcePath, emit)

	case FormatInspectSQLite:
		info, err := os.Lstat(filepath.Clean(rawPath))
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		abs, err := filepath.Abs(filepath.Clean(rawPath))
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		return streamInspectSQLite(ctx, abs, stem, sourcePath, modTimeNanos(info.ModTime()), emit)

	case FormatInspectJSON:
		raw, info, err := readRegularFileBounded(rawPath, maxSingleJSONFileBytes)
		if err != nil {
			return err
		}
		doc, err := DecodeJSONValue(raw)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		batch, err := MapInspectDocument(doc, stem, sourcePath, modTimeNanos(info.ModTime()))
		if err != nil {
			return err
		}
		return emit(batch)

	case FormatParquet:
		return streamGenericParquet(ctx, rawPath, stem, sourcePath, emit)

	case FormatGenericJSON:
		f, info, _, err := openRegularFile(rawPath)
		if err != nil {
			return err
		}
		var prefix [64]byte
		n, readErr := io.ReadFull(f, prefix[:])
		_ = f.Close()
		if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, readErr)
		}
		trimmed := stripUTF8BOM(prefix[:n])
		for len(trimmed) > 0 && (trimmed[0] == ' ' || trimmed[0] == '\t' || trimmed[0] == '\r' || trimmed[0] == '\n') {
			trimmed = trimmed[1:]
		}
		if len(trimmed) > 0 && trimmed[0] == '[' {
			return streamGenericJSONArray(ctx, rawPath, stem, sourcePath, emit)
		}
		raw, _, err := readRegularFileBounded(rawPath, maxSingleJSONFileBytes)
		if err != nil {
			return err
		}
		doc, err := DecodeJSONValue(raw)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, err)
		}
		batches, err := MapGenericJSONDocument(doc, stem, sourcePath, modTimeNanos(info.ModTime()))
		if err != nil {
			return err
		}
		for _, b := range batches {
			if err := emit(b); err != nil {
				return err
			}
		}
		return nil

	case FormatGenericJSONL:
		return streamGenericJSONL(ctx, rawPath, stem, sourcePath, emit)

	default:
		return fmt.Errorf("%w: unsupported Evals format %q", ErrInvalidContainer, format)
	}
}

func deriveDisplayStem(rawPath, override string) string {
	name := strings.TrimSpace(override)
	if name == "" {
		name = filepath.Base(filepath.Clean(rawPath))
	} else {
		name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	}
	ext := filepath.Ext(name)
	if ext != "" && len(ext) < len(name) {
		info, err := os.Lstat(filepath.Clean(rawPath))
		if err != nil || !info.IsDir() {
			name = strings.TrimSuffix(name, ext)
		}
	}
	return strings.TrimSpace(name)
}
