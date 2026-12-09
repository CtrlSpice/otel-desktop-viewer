//go:build evals

package evals

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
)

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

	postHeaderReadBytes := archive.totalReadBytes
	sampleEntries := archive.listPrefix("samples/")
	summaryEntries := archive.listPrefix("_journal/summaries/")
	hasSummariesFile := archive.hasEntry("summaries.json")

	// Validate all sample and summary entries within byte/attachment budgets before emitting any chunks to DuckDB.
	valBudget := maxArchiveAttachmentExpBytes
	for _, entryName := range sampleEntries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !strings.HasSuffix(strings.ToLower(entryName), ".json") {
			continue
		}
		rawSample, readErr := archive.readEntry(entryName)
		if readErr != nil {
			return readErr
		}
		sampleVal, decErr := DecodeJSONValue(rawSample)
		if decErr == nil && sampleVal.Kind() == KindMap {
			_, _, attErr := resolveInspectSampleAttachments(sampleVal, nil, nil, &valBudget)
			if attErr != nil && valBudget < 0 {
				return fmt.Errorf("%w: %w", ErrInvalidContainer, attErr)
			}
		}
	}

	validateSummaryBytes := func(raw []byte, label string) error {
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
			_, _, attErr := resolveInspectSampleAttachments(item, nil, nil, &valBudget)
			if attErr != nil && valBudget < 0 {
				return fmt.Errorf("%w: %w", ErrInvalidContainer, attErr)
			}
		}
		return nil
	}

	if hasSummariesFile {
		sumBytes, sumErr := archive.readEntry("summaries.json")
		if sumErr != nil && !errors.Is(sumErr, fs.ErrNotExist) {
			return sumErr
		}
		if len(sumBytes) > 0 {
			if err := validateSummaryBytes(sumBytes, "summaries.json"); err != nil {
				return err
			}
		}
	} else {
		for _, jEntry := range summaryEntries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !strings.HasSuffix(strings.ToLower(jEntry), ".json") {
				continue
			}
			sumBytes, sumErr := archive.readEntry(jEntry)
			if sumErr != nil {
				return sumErr
			}
			if err := validateSummaryBytes(sumBytes, jEntry); err != nil {
				return err
			}
		}
	}

	archive.totalReadBytes = postHeaderReadBytes
	seenSampleKeys := map[string]bool{}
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
			rowErr := decErr
			if rowErr == nil {
				rowErr = errors.New("Inspect sample entry must be a JSON object")
			}
			buf = append(buf, ResultInput{Ordinal: &ord, RowError: fmt.Errorf("%s: %w", entryName, rowErr)})
		} else {
			resolvedSample, _, attErr := resolveInspectSampleAttachments(sampleVal, nil, nil, &runAttachmentBudget)
			if attErr != nil {
				if runAttachmentBudget < 0 {
					return fmt.Errorf("%w: %w", ErrInvalidContainer, attErr)
				}
				buf = append(buf, ResultInput{Ordinal: &ord, RowError: fmt.Errorf("%s: %w", entryName, attErr)})
			} else {
				if key := inspectSampleDedupKey(resolvedSample); key != "" {
					seenSampleKeys[key] = true
				}
				buf = append(buf, mapInspectSample(resolvedSample, nil, ord, baseHeader.ObservedTimestamp))
			}
		}
		if len(buf) >= MaxResultsPerRecord {
			if err := flush(false); err != nil {
				return err
			}
		}
	}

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
			resolvedItem, _, attErr := resolveInspectSampleAttachments(item, nil, nil, &runAttachmentBudget)
			if attErr != nil {
				if runAttachmentBudget < 0 {
					return fmt.Errorf("%w: %w", ErrInvalidContainer, attErr)
				}
				ord := nextOrdinal
				nextOrdinal++
				buf = append(buf, ResultInput{Ordinal: &ord, RowError: attErr})
				continue
			}
			if key := inspectSampleDedupKey(resolvedItem); key != "" && seenSampleKeys[key] {
				continue
			}
			if key := inspectSampleDedupKey(resolvedItem); key != "" {
				seenSampleKeys[key] = true
			}
			ord := nextOrdinal
			nextOrdinal++
			buf = append(buf, mapInspectSample(resolvedItem, nil, ord, baseHeader.ObservedTimestamp))
			if len(buf) >= MaxResultsPerRecord {
				if err := flush(false); err != nil {
					return err
				}
			}
		}
		return nil
	}

	if hasSummariesFile {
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
		for _, jEntry := range summaryEntries {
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

	// Pre-scan distinct (model, promptVariant) groups so Experiment naming stays stable across 512-row chunk flushes.
	distinctGroups := map[promptfooGroupKey]bool{}
	var firstGroup promptfooGroupKey
	hasFirstGroup := false
	if preErr := streamJSONLines(ctx, f, MaxResultsPerRecord, func(rows []jsonlRow) error {
		for _, item := range rows {
			if item.RowFault != nil || looksLikePromptfooDocument(item.Value) {
				continue
			}
			key := extractPromptfooRowGroupKey(item.Value, nil)
			if !hasFirstGroup {
				firstGroup = key
				hasFirstGroup = true
			}
			distinctGroups[key] = true
		}
		return nil
	}); preErr != nil {
		return preErr
	}
	globalMultiGroup := len(distinctGroups) > 1
	if _, seekErr := f.Seek(0, io.SeekStart); seekErr != nil {
		return fmt.Errorf("%w: %w", ErrInvalidContainer, seekErr)
	}

	var globalOrdinal uint64
	return streamJSONLines(ctx, f, MaxResultsPerRecord, func(rows []jsonlRow) error {
		var order []promptfooGroupKey
		grouped := map[promptfooGroupKey][]ResultInput{}
		for _, item := range rows {
			ord := globalOrdinal
			globalOrdinal++
			if item.RowFault != nil {
				var defKey promptfooGroupKey
				if len(order) > 0 {
					defKey = order[0]
				} else if hasFirstGroup {
					defKey = firstGroup
				}
				if _, exists := grouped[defKey]; !exists {
					order = append(order, defKey)
				}
				grouped[defKey] = append(grouped[defKey], ResultInput{
					Ordinal:  &ord,
					RowError: item.RowFault,
				})
				continue
			}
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
			if suffix := formatPromptfooGroupSuffix(key, globalMultiGroup); suffix != "" {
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

func streamGenericParquet(
	ctx context.Context,
	rawPath string,
	fileStem string,
	sourcePath *string,
	emit func(ExperimentBatch) error,
) error {
	evalName := strings.TrimSpace(fileStem)
	if evalName == "" {
		evalName = "parquet"
	}
	defaults := tabularExpGroupKey{
		evaluation: evalName,
		name:       evalName,
		source:     "parquet",
	}
	var baseOrd uint64
	return streamParquetFile(ctx, rawPath, MaxResultsPerRecord, func(rows []map[string]Value, modTimeNanos uint64) error {
		if len(rows) == 0 {
			return emit(ExperimentBatch{
				Evaluation:        defaults.evaluation,
				Name:              defaults.name,
				Source:            defaults.source,
				SourcePath:        sourcePath,
				ObservedTimestamp: modTimeNanos,
			})
		}
		vals := make([]Value, len(rows))
		for i, r := range rows {
			vals[i] = MapValue(r)
		}
		batches := mapTabularValuesToBatches(vals, baseOrd, defaults, sourcePath, modTimeNanos)
		baseOrd += uint64(len(vals))
		for _, b := range batches {
			if err := emit(b); err != nil {
				return err
			}
		}
		return nil
	})
}

func streamGenericJSONArray(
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

	var bom [3]byte
	n, readErr := io.ReadFull(f, bom[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: %w", ErrInvalidContainer, readErr)
	}
	if !(n == 3 && bytes.Equal(bom[:], []byte{0xef, 0xbb, 0xbf})) {
		if _, sErr := f.Seek(0, io.SeekStart); sErr != nil {
			return fmt.Errorf("%w: %w", ErrInvalidContainer, sErr)
		}
	}

	evalName := strings.TrimSpace(fileStem)
	if evalName == "" {
		evalName = "json"
	}
	defaults := tabularExpGroupKey{
		evaluation: evalName,
		name:       evalName,
		source:     "json",
	}
	obs := modTimeNanos(info.ModTime())
	var baseOrd uint64
	return streamJSONArrayElements(ctx, f, MaxResultsPerRecord, func(items []Value) error {
		if len(items) == 0 {
			return emit(ExperimentBatch{
				Evaluation:        defaults.evaluation,
				Name:              defaults.name,
				Source:            defaults.source,
				SourcePath:        sourcePath,
				ObservedTimestamp: obs,
			})
		}
		batches := mapTabularValuesToBatches(items, baseOrd, defaults, sourcePath, obs)
		baseOrd += uint64(len(items))
		for _, b := range batches {
			if err := emit(b); err != nil {
				return err
			}
		}
		return nil
	})
}

func streamGenericJSONL(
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

	evalName := strings.TrimSpace(fileStem)
	if evalName == "" {
		evalName = "jsonl"
	}
	defaults := tabularExpGroupKey{
		evaluation: evalName,
		name:       evalName,
		source:     "jsonl",
	}
	obs := modTimeNanos(info.ModTime())
	var baseOrd uint64

	return streamJSONLines(ctx, f, MaxResultsPerRecord, func(rows []jsonlRow) error {
		var order []tabularExpGroupKey
		grouped := map[tabularExpGroupKey][]ResultInput{}
		for _, item := range rows {
			ord := baseOrd
			baseOrd++
			if item.RowFault != nil {
				key := defaults
				if len(order) > 0 {
					key = order[0]
				} else {
					order = append(order, key)
				}
				grouped[key] = append(grouped[key], ResultInput{
					Ordinal:  &ord,
					RowError: item.RowFault,
				})
				continue
			}
			key, res := mapTabularRow(item.Value, ord, defaults, obs)
			if _, exists := grouped[key]; !exists {
				order = append(order, key)
			}
			grouped[key] = append(grouped[key], res)
		}
		for _, key := range order {
			batch := ExperimentBatch{
				Evaluation:        key.evaluation,
				Name:              key.name,
				Source:            key.source,
				SourceEvalID:      optNonEmpty(key.sourceEvalID),
				SourcePath:        sourcePath,
				Model:             optNonEmpty(key.model),
				Agent:             optNonEmpty(key.agent),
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
