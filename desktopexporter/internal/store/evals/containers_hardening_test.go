package evals

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction/redactiontest"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet"
	"github.com/apache/arrow-go/v18/parquet/compress"
	"github.com/apache/arrow-go/v18/parquet/metadata"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func writeCompressedTestParquet(t *testing.T, rowCount int, payloadSize int) []byte {
	t.Helper()
	sc := arrow.NewSchema([]arrow.Field{
		{Name: "input", Type: arrow.BinaryTypes.String, Nullable: false},
		{Name: "output", Type: arrow.BinaryTypes.String, Nullable: false},
	}, nil)

	bInput := array.NewStringBuilder(memory.DefaultAllocator)
	defer bInput.Release()
	bOutput := array.NewStringBuilder(memory.DefaultAllocator)
	defer bOutput.Release()

	payload := strings.Repeat("x", payloadSize)
	for idx := 0; idx < rowCount; idx++ {
		bInput.Append("q-" + strconv.Itoa(idx))
		bOutput.Append(payload)
	}

	arrInput := bInput.NewArray()
	defer arrInput.Release()
	arrOutput := bOutput.NewArray()
	defer arrOutput.Release()

	rec := array.NewRecordBatch(sc, []arrow.Array{arrInput, arrOutput}, int64(rowCount))
	defer rec.Release()

	var buf bytes.Buffer
	props := parquet.NewWriterProperties(
		parquet.WithCompression(compress.Codecs.Zstd),
		parquet.WithDictionaryDefault(false),
	)
	fw, err := pqarrow.NewFileWriter(sc, &buf, props, pqarrow.DefaultWriterProps())
	require.NoError(t, err)
	require.NoError(t, fw.Write(rec))
	require.NoError(t, fw.Close())
	return buf.Bytes()
}

func mutateParquetFooter(t *testing.T, raw []byte, mutate func(fmd *metadata.FileMetaData)) []byte {
	t.Helper()
	require.Greater(t, len(raw), 12)
	footerLen := int(binary.LittleEndian.Uint32(raw[len(raw)-8 : len(raw)-4]))
	footerStart := len(raw) - 8 - footerLen
	require.GreaterOrEqual(t, footerStart, 4)

	fmd, err := metadata.NewFileMetaData(raw[footerStart:len(raw)-8], nil)
	require.NoError(t, err)
	mutate(fmd)

	newFooter, err := fmd.Serialize(context.Background())
	require.NoError(t, err)

	var out bytes.Buffer
	_, err = out.Write(raw[:footerStart])
	require.NoError(t, err)
	_, err = out.Write(newFooter)
	require.NoError(t, err)
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(newFooter)))
	_, err = out.Write(lenBuf[:])
	require.NoError(t, err)
	_, err = out.Write(parquetMagic)
	require.NoError(t, err)
	return out.Bytes()
}

func TestParquetReaderHardeningBounds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("rejects wide schema above maxParquetColumns", func(t *testing.T) {
		t.Parallel()
		colCount := maxParquetColumns + 1
		fields := make([]arrow.Field, colCount)
		cols := make([]arrow.Array, colCount)
		for idx := 0; idx < colCount; idx++ {
			fields[idx] = arrow.Field{Name: "c" + strconv.Itoa(idx), Type: arrow.PrimitiveTypes.Int32, Nullable: true}
			b := array.NewInt32Builder(memory.DefaultAllocator)
			b.Append(1)
			cols[idx] = b.NewArray()
			b.Release()
		}
		defer func() {
			for _, col := range cols {
				col.Release()
			}
		}()

		sc := arrow.NewSchema(fields, nil)
		rec := array.NewRecordBatch(sc, cols, 1)
		defer rec.Release()

		path := filepath.Join(t.TempDir(), "wide.parquet")
		f, err := os.Create(path)
		require.NoError(t, err)
		fw, err := pqarrow.NewFileWriter(sc, f, parquet.NewWriterProperties(), pqarrow.DefaultWriterProps())
		require.NoError(t, err)
		require.NoError(t, fw.Write(rec))
		require.NoError(t, fw.Close())

		err = streamParquetFile(ctx, path, 64, func(rows []map[string]Value, modTimeNanos uint64) error {
			return nil
		})
		require.ErrorIs(t, err, ErrInvalidContainer)
		assert.Contains(t, err.Error(), "column count")
	})

	t.Run("rejects negative footer byte sizes", func(t *testing.T) {
		t.Parallel()
		base := writeCompressedTestParquet(t, 4, 64)

		negRG := mutateParquetFooter(t, base, func(fmd *metadata.FileMetaData) {
			fmd.RowGroups[0].TotalByteSize = -1
		})
		negRGPath := filepath.Join(t.TempDir(), "neg-rg.parquet")
		require.NoError(t, os.WriteFile(negRGPath, negRG, 0o600))
		err := streamParquetFile(ctx, negRGPath, 64, func(rows []map[string]Value, modTimeNanos uint64) error {
			return nil
		})
		require.ErrorIs(t, err, ErrInvalidContainer)

		negCol := mutateParquetFooter(t, base, func(fmd *metadata.FileMetaData) {
			fmd.RowGroups[0].Columns[0].MetaData.TotalUncompressedSize = -1
		})
		negColPath := filepath.Join(t.TempDir(), "neg-col.parquet")
		require.NoError(t, os.WriteFile(negColPath, negCol, 0o600))
		err = streamParquetFile(ctx, negColPath, 64, func(rows []map[string]Value, modTimeNanos uint64) error {
			return nil
		})
		require.ErrorIs(t, err, ErrInvalidContainer)
	})

	t.Run("column chunk uncompressed sum catches zeroed row group TotalByteSize", func(t *testing.T) {
		t.Parallel()
		base := writeCompressedTestParquet(t, 32, 8*1024)
		zeroedRG := mutateParquetFooter(t, base, func(fmd *metadata.FileMetaData) {
			fmd.RowGroups[0].TotalByteSize = 0
		})
		p := filepath.Join(t.TempDir(), "zero-rg.parquet")
		require.NoError(t, os.WriteFile(p, zeroedRG, 0o600))

		called := false
		err := streamParquetFileWithLimits(ctx, p, 16, 64*1024, maxParquetColumns, func(rows []map[string]Value, modTimeNanos uint64) error {
			called = true
			return nil
		})
		require.ErrorIs(t, err, ErrInvalidContainer)
		assert.False(t, called)
	})

	t.Run("byte-tracking allocator catches fully zeroed Thrift footer decompression", func(t *testing.T) {
		t.Parallel()
		// 64 rows * 32 KiB = 2 MiB uncompressed, Zstd-compressed to a few KiB on disk, with all footer sizes zeroed.
		base := writeCompressedTestParquet(t, 64, 32*1024)
		spoofed := mutateParquetFooter(t, base, func(fmd *metadata.FileMetaData) {
			fmd.RowGroups[0].TotalByteSize = 0
			for idx := range fmd.RowGroups[0].Columns {
				fmd.RowGroups[0].Columns[idx].MetaData.TotalUncompressedSize = 0
			}
		})
		p := filepath.Join(t.TempDir(), "spoofed-zero.parquet")
		require.NoError(t, os.WriteFile(p, spoofed, 0o600))

		err := streamParquetFileWithLimits(ctx, p, 16, 256*1024, maxParquetColumns, func(rows []map[string]Value, modTimeNanos uint64) error {
			return nil
		})
		require.ErrorIs(t, err, ErrInvalidContainer)
	})

	t.Run("accepts valid multi-row-group multi-batch file at 65 percent of limit", func(t *testing.T) {
		t.Parallel()
		sc := arrow.NewSchema([]arrow.Field{
			{Name: "input", Type: arrow.BinaryTypes.String, Nullable: false},
			{Name: "output", Type: arrow.BinaryTypes.String, Nullable: false},
		}, nil)

		const rowGroups = 4
		const rowsPerGroup = 80
		const totalRows = rowGroups * rowsPerGroup
		const limitBytes int64 = 1 << 20

		p := filepath.Join(t.TempDir(), "valid-multi-rg.parquet")
		f, err := os.Create(p)
		require.NoError(t, err)
		props := parquet.NewWriterProperties(
			parquet.WithCompression(compress.Codecs.Zstd),
			parquet.WithDictionaryDefault(false),
			parquet.WithMaxRowGroupLength(rowsPerGroup),
		)
		fw, err := pqarrow.NewFileWriter(sc, f, props, pqarrow.DefaultWriterProps())
		require.NoError(t, err)

		for rg := 0; rg < rowGroups; rg++ {
			bIn := array.NewStringBuilder(memory.DefaultAllocator)
			bOut := array.NewStringBuilder(memory.DefaultAllocator)
			for idx := 0; idx < rowsPerGroup; idx++ {
				rowNum := rg*rowsPerGroup + idx
				prefix := "row-" + strconv.Itoa(rowNum) + "-"
				bIn.Append("q-" + strconv.Itoa(rowNum))
				bOut.Append(prefix + strings.Repeat("m", 1980-len(prefix)))
			}
			aIn := bIn.NewArray()
			aOut := bOut.NewArray()
			bIn.Release()
			bOut.Release()

			rec := array.NewRecordBatch(sc, []arrow.Array{aIn, aOut}, rowsPerGroup)
			require.NoError(t, fw.Write(rec))
			rec.Release()
			aIn.Release()
			aOut.Release()
		}
		require.NoError(t, fw.Close())

		gotRows := 0
		chunks := 0
		err = streamParquetFileWithLimits(ctx, p, 32, limitBytes, maxParquetColumns, func(rows []map[string]Value, modTimeNanos uint64) error {
			gotRows += len(rows)
			chunks++
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, totalRows, gotRows)
		assert.GreaterOrEqual(t, chunks, 10)
	})

	t.Run("rejects string dictionary RLE bomb exceeding limit", func(t *testing.T) {
		t.Parallel()
		sc := arrow.NewSchema([]arrow.Field{
			{Name: "input", Type: arrow.BinaryTypes.String, Nullable: false},
			{Name: "output", Type: arrow.BinaryTypes.String, Nullable: false},
		}, nil)

		bIn := array.NewStringBuilder(memory.DefaultAllocator)
		defer bIn.Release()
		bOut := array.NewStringBuilder(memory.DefaultAllocator)
		defer bOut.Release()

		repeated := strings.Repeat("d", 8*1024)
		for idx := 0; idx < 256; idx++ {
			bIn.Append("same-q")
			bOut.Append(repeated)
		}
		aIn := bIn.NewArray()
		defer aIn.Release()
		aOut := bOut.NewArray()
		defer aOut.Release()

		rec := array.NewRecordBatch(sc, []arrow.Array{aIn, aOut}, 256)
		defer rec.Release()

		p := filepath.Join(t.TempDir(), "dict-bomb.parquet")
		f, err := os.Create(p)
		require.NoError(t, err)
		props := parquet.NewWriterProperties(
			parquet.WithCompression(compress.Codecs.Zstd),
			parquet.WithDictionaryDefault(true),
		)
		fw, err := pqarrow.NewFileWriter(sc, f, props, pqarrow.DefaultWriterProps())
		require.NoError(t, err)
		require.NoError(t, fw.Write(rec))
		require.NoError(t, fw.Close())

		err = streamParquetFileWithLimits(ctx, p, 64, 512*1024, maxParquetColumns, func(rows []map[string]Value, modTimeNanos uint64) error {
			return nil
		})
		require.ErrorIs(t, err, ErrInvalidContainer)
	})

	t.Run("rejects null column RLE bomb exceeding limit", func(t *testing.T) {
		t.Parallel()
		sc := arrow.NewSchema([]arrow.Field{
			{Name: "input", Type: arrow.BinaryTypes.String, Nullable: true},
			{Name: "output", Type: arrow.BinaryTypes.String, Nullable: true},
			{Name: "target", Type: arrow.BinaryTypes.String, Nullable: true},
			{Name: "notes", Type: arrow.BinaryTypes.String, Nullable: true},
		}, nil)

		const nullRows = 20_000
		cols := make([]arrow.Array, 4)
		for c := 0; c < 4; c++ {
			b := array.NewStringBuilder(memory.DefaultAllocator)
			b.AppendNulls(nullRows)
			cols[c] = b.NewArray()
			b.Release()
		}
		defer func() {
			for _, col := range cols {
				col.Release()
			}
		}()

		rec := array.NewRecordBatch(sc, cols, nullRows)
		defer rec.Release()

		p := filepath.Join(t.TempDir(), "null-bomb.parquet")
		f, err := os.Create(p)
		require.NoError(t, err)
		props := parquet.NewWriterProperties(parquet.WithCompression(compress.Codecs.Zstd))
		fw, err := pqarrow.NewFileWriter(sc, f, props, pqarrow.DefaultWriterProps())
		require.NoError(t, err)
		require.NoError(t, fw.Write(rec))
		require.NoError(t, fw.Close())

		err = streamParquetFileWithLimits(ctx, p, 256, 512*1024, maxParquetColumns, func(rows []map[string]Value, modTimeNanos uint64) error {
			return nil
		})
		require.ErrorIs(t, err, ErrInvalidContainer)
	})

	t.Run("allocator guards negative size, overflow, rollback, and Free clamping", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, int64(math.MaxInt64), parquetCumulativeAllocCap(math.MaxInt64/4))

		alloc := newParquetTrackingAllocator(memory.DefaultAllocator, 1024, 2048)
		b := alloc.Allocate(512)
		assert.Equal(t, int64(512), alloc.live)
		assert.Equal(t, int64(512), alloc.peak)
		assert.Equal(t, int64(512), alloc.cumulative)

		// Rejected Allocate does not pollute live, peak, or cumulative.
		assert.Panics(t, func() {
			_ = alloc.Allocate(600)
		})
		assert.Equal(t, int64(512), alloc.live)
		assert.Equal(t, int64(512), alloc.peak)
		assert.Equal(t, int64(512), alloc.cumulative)

		// Rejected Reallocate does not pollute live, peak, or cumulative.
		assert.Panics(t, func() {
			_ = alloc.Reallocate(1200, b)
		})
		assert.Equal(t, int64(512), alloc.live)
		assert.Equal(t, int64(512), alloc.peak)
		assert.Equal(t, int64(512), alloc.cumulative)

		// Shrinking Reallocate and Free clamp live cleanly at 0.
		b = alloc.Reallocate(128, b)
		assert.Equal(t, int64(128), alloc.live)
		alloc.Free(b)
		assert.Zero(t, alloc.live)
		alloc.Free(make([]byte, 64))
		assert.Zero(t, alloc.live)
	})
}

type repeatingByteReader struct {
	prefix    []byte
	fill      byte
	total     int64
	delivered int64
}

func (r *repeatingByteReader) Read(p []byte) (int, error) {
	if r.delivered >= r.total {
		return 0, io.EOF
	}
	n := 0
	for n < len(p) && r.delivered < r.total {
		if r.delivered < int64(len(r.prefix)) {
			p[n] = r.prefix[r.delivered]
		} else {
			p[n] = r.fill
		}
		r.delivered++
		n++
	}
	return n, nil
}

func TestJSONLDetectionBoundAndFirstLineGuard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("detectJSONStreamFormatBounded stops at scan cap on huge line-1 token", func(t *testing.T) {
		t.Parallel()
		const capBytes int64 = 64 * 1024
		src := &repeatingByteReader{
			prefix: []byte(`{"input":"`),
			fill:   'a',
			total:  16 << 20,
		}
		_, err := detectJSONStreamFormatBounded(ctx, src, ".jsonl", capBytes)
		require.ErrorIs(t, err, ErrInvalidContainer)
		assert.LessOrEqual(t, src.delivered, capBytes+1)
	})

	t.Run("streamJSONLines fails container immediately when first non-empty line is invalid", func(t *testing.T) {
		t.Parallel()
		for _, payload := range []string{
			"not-json\n{\"input\":\"q1\",\"output\":\"a1\"}\n",
			"[1, 2, 3]\n{\"input\":\"q1\",\"output\":\"a1\"}\n",
			"   \nnot-json\n{\"input\":\"q1\",\"output\":\"a1\"}\n",
		} {
			chunksCalled := 0
			err := streamJSONLines(ctx, strings.NewReader(payload), 2, func(rows []jsonlRow) error {
				chunksCalled++
				return nil
			})
			require.ErrorIs(t, err, ErrInvalidContainer)
			assert.Zero(t, chunksCalled)
		}
	})
}

func TestHarborDirectoryStreamingAndByteBudgetBounds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "config.json"), []byte(`{"job_name":"stream-job"}`), 0o600))
	for i := range 5 {
		tDir := filepath.Join(root, "trial-"+strconv.Itoa(i))
		require.NoError(t, os.MkdirAll(tDir, 0o700))
		resJSON := `{"task_name":"task-` + strconv.Itoa(i) + `","trial_name":"t-` + strconv.Itoa(i) + `","agent_info":{"name":"codex","model_info":{"name":"gpt-5"}},"verifier_result":{"rewards":{"reward":1.0}}}`
		require.NoError(t, os.WriteFile(filepath.Join(tDir, "result.json"), []byte(resJSON), 0o600))
	}

	var chunkCount, totalResults int
	err := streamHarborDirWithLimits(ctx, root, "stream-job", "", nil, harborLimits{
		maxTotalRaw:     10 << 20,
		maxArtifactRaw:  1 << 20,
		maxBatchRaw:     10 << 20,
		maxBatchDecoded: 10 << 20,
		maxTrialDecoded: 1 << 20,
		maxBatchTrials:  2,
	}, func(b ExperimentBatch) error {
		chunkCount++
		totalResults += len(b.Results)
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, 3, chunkCount, "5 trials with maxBatchTrials=2 must emit 3 bounded chunks")
	assert.Equal(t, 5, totalResults)

	// Exceeding cumulative Harbor raw byte limit must reject with ErrInvalidContainer.
	overBudgetErr := streamHarborDirWithLimits(ctx, root, "stream-job", "", nil, harborLimits{
		maxTotalRaw:     400,
		maxArtifactRaw:  1 << 20,
		maxBatchRaw:     10 << 20,
		maxBatchDecoded: 10 << 20,
		maxTrialDecoded: 1 << 20,
		maxBatchTrials:  2,
	}, func(b ExperimentBatch) error {
		return nil
	})
	require.ErrorIs(t, overBudgetErr, ErrInvalidContainer)
}

func TestParquetArrowDurationUnitsAndOverflowGuards(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	buildDurationFieldAndArray := func(t *testing.T, colName string, unit arrow.TimeUnit, val arrow.Duration) (arrow.Field, *array.Duration) {
		t.Helper()
		dt := &arrow.DurationType{Unit: unit}
		bDur := array.NewDurationBuilder(memory.DefaultAllocator, dt)
		defer bDur.Release()
		bDur.Append(val)
		arr := bDur.NewArray().(*array.Duration)
		t.Cleanup(arr.Release)
		return arrow.Field{Name: colName, Type: dt, Nullable: false}, arr
	}

	cases := []struct {
		name     string
		col      string
		unit     arrow.TimeUnit
		raw      arrow.Duration
		wantNano uint64
	}{
		{name: "duration seconds", col: "duration", unit: arrow.Second, raw: 5, wantNano: 5_000_000_000},
		{name: "duration milliseconds", col: "duration", unit: arrow.Millisecond, raw: 250, wantNano: 250_000_000},
		{name: "duration microseconds", col: "duration", unit: arrow.Microsecond, raw: 750, wantNano: 750_000},
		{name: "duration nanoseconds", col: "duration", unit: arrow.Nanosecond, raw: 999, wantNano: 999},
		{name: "duration_ms no double scale", col: "duration_ms", unit: arrow.Millisecond, raw: 250, wantNano: 250_000_000},
		{name: "duration_s no double scale", col: "duration_s", unit: arrow.Second, raw: 3, wantNano: 3_000_000_000},
		{name: "duration_s from millisecond Arrow unit", col: "duration_s", unit: arrow.Millisecond, raw: 1500, wantNano: 1_500_000_000},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			st, err := store.NewStore(ctx, "", zap.NewNop())
			require.NoError(t, err)
			defer st.Close()

			field, durArr := buildDurationFieldAndArray(t, tc.col, tc.unit, tc.raw)
			durVal, err := arrowFieldValueAt(field, durArr, 0)
			require.NoError(t, err)

			// Verify raw arrowValueAt always converts *array.Duration to exact nanoseconds.
			nsVal, err := arrowValueAt(durArr, 0)
			require.NoError(t, err)
			gotRawNS, ok := nsVal.AsUint64()
			require.True(t, ok)
			assert.Equal(t, tc.wantNano, gotRawNS)

			// Feed through mapTabularValuesToBatches + IngestExperiment (same path as streamGenericParquet).
			row := MapValue(map[string]Value{
				"case_id": StringValue("c1"),
				"input":   StringValue("q1"),
				"output":  StringValue("a1"),
				tc.col:    durVal,
			})
			batches := mapTabularValuesToBatches([]Value{row}, 0, tabularExpGroupKey{
				evaluation: "dur-test",
				name:       "dur-test",
				source:     "parquet",
			}, nil, 1_700_000_000_000_000_000)
			require.Len(t, batches, 1)
			_, err = IngestExperiment(ctx, st, batches[0], redactiontest.Default(t))
			require.NoError(t, err)

			require.NoError(t, st.WithDBRead(func(db *sql.DB) error {
				var got uint64
				require.NoError(t, db.QueryRowContext(ctx, `select duration from eval_results limit 1`).Scan(&got))
				assert.Equal(t, tc.wantNano, got)
				return nil
			}))
		})
	}

	t.Run("handles negative duration and rejects overflowing Arrow duration", func(t *testing.T) {
		t.Parallel()
		_, negArr := buildDurationFieldAndArray(t, "duration", arrow.Second, -5)
		negVal, err := arrowValueAt(negArr, 0)
		require.NoError(t, err)
		negI64, ok := negVal.AsInt64()
		require.True(t, ok)
		assert.Equal(t, int64(-5_000_000_000), negI64)

		overField, overArr := buildDurationFieldAndArray(t, "duration", arrow.Second, arrow.Duration(math.MaxInt64))
		_, err = arrowFieldValueAt(overField, overArr, 0)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "overflows")
	})
}

func TestHarborEarlyProbeErrorAndInspectLateArchiveRollback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("Harbor early probe error attaches to single real group and keeps SummaryGrades without phantom empty experiment", func(t *testing.T) {
		t.Parallel()
		st, err := store.NewStore(ctx, "", zap.NewNop())
		require.NoError(t, err)
		defer st.Close()

		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "config.json"), []byte(`{
			"job_id": "hb-early-probe-1",
			"dataset_name": "swe-bench"
		}`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(root, "result.json"), []byte(`{
			"id": "hb-early-probe-1",
			"n_total_trials": 2,
			"stats": {"evals": {"main": {"n_trials": 2, "metrics": [{"mean": 0.5}]}}}
		}`), 0o600))

		// Alphabetically first trial fails probing (corrupt result.json); job header has no agent/model.
		badTrial := filepath.Join(root, "a-bad-trial")
		goodTrial := filepath.Join(root, "b-good-trial")
		require.NoError(t, os.MkdirAll(badTrial, 0o700))
		require.NoError(t, os.MkdirAll(goodTrial, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(badTrial, "result.json"), []byte(`{"task_name": broken`), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(goodTrial, "result.json"), []byte(`{
			"task_name": "django-1",
			"trial_name": "b-good-trial",
			"agent_info": {"name": "codex", "model_info": {"name": "gpt-5"}},
			"verifier_result": {"rewards": {"reward": 1.0}}
		}`), 0o600))

		sum, err := ImportPath(ctx, st, root, redactiontest.Default(t), ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 1, sum.Experiments, "must not create a phantom empty experiment row")
		assert.Equal(t, 1, sum.WrittenResults)
		assert.Equal(t, 1, sum.RejectedResults)

		runs, err := ListRuns(ctx, st, ListRunsOptions{})
		require.NoError(t, err)
		require.Len(t, runs, 1)
		require.NotNil(t, runs[0].Agent)
		assert.Equal(t, "codex", *runs[0].Agent)
		require.NotNil(t, runs[0].Model)
		assert.Equal(t, "gpt-5", *runs[0].Model)
		assert.NotEmpty(t, runs[0].SummaryGrades, "SummaryGrades must be preserved on single real group")
	})

	t.Run("Harbor job with zero valid trials fails container while multi-group job plus corrupt trial keeps valid runs", func(t *testing.T) {
		t.Parallel()
		red := redactiontest.Default(t)

		// Case 1: 0 valid trials still fails as ErrInvalidContainer with zero empty runs.
		stZero, err := store.NewStore(ctx, "", zap.NewNop())
		require.NoError(t, err)
		defer stZero.Close()

		zeroRoot := t.TempDir()
		for _, name := range []string{"t1", "t2"} {
			td := filepath.Join(zeroRoot, name)
			require.NoError(t, os.MkdirAll(td, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(td, "result.json"), []byte(`{bad`), 0o600))
		}
		_, err = ImportPath(ctx, stZero, zeroRoot, red, ImportOptions{})
		require.ErrorIs(t, err, ErrInvalidContainer)
		require.NoError(t, stZero.WithDBRead(func(db *sql.DB) error {
			var expCount, rejCount int
			require.NoError(t, db.QueryRowContext(ctx, `select count(*) from eval_experiments`).Scan(&expCount))
			require.NoError(t, db.QueryRowContext(ctx, `select coalesce(sum(occurrences), 0)::integer from ingest_rejections where signal = 'evals'`).Scan(&rejCount))
			assert.Zero(t, expCount)
			assert.Equal(t, 1, rejCount)
			return nil
		}))

		// Case 2: 2 valid model groups + 1 corrupt trial preserves both runs and records rejection.
		stMulti, err := store.NewStore(ctx, "", zap.NewNop())
		require.NoError(t, err)
		defer stMulti.Close()

		multiRoot := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(multiRoot, "a-bad"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(multiRoot, "a-bad", "result.json"), []byte(`{bad`), 0o600))
		for _, pair := range []struct{ dir, agent, model string }{
			{"b-codex", "codex", "gpt-5"},
			{"c-claude", "claude", "claude-4"},
		} {
			td := filepath.Join(multiRoot, pair.dir)
			require.NoError(t, os.MkdirAll(td, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(td, "result.json"), []byte(fmt.Sprintf(`{
				"task_name": "t",
				"trial_name": "%s",
				"agent_info": {"name": "%s", "model_info": {"name": "%s"}}
			}`, pair.dir, pair.agent, pair.model)), 0o600))
		}
		sum, err := ImportPath(ctx, stMulti, multiRoot, red, ImportOptions{})
		require.NoError(t, err)
		assert.Equal(t, 2, sum.Experiments)
		assert.Equal(t, 2, sum.WrittenResults)
		assert.Equal(t, 1, sum.RejectedResults)
		require.NoError(t, stMulti.WithDBRead(func(db *sql.DB) error {
			var expCount, resCount, rejCount int
			require.NoError(t, db.QueryRowContext(ctx, `select count(*) from eval_experiments`).Scan(&expCount))
			require.NoError(t, db.QueryRowContext(ctx, `select count(*) from eval_results`).Scan(&resCount))
			require.NoError(t, db.QueryRowContext(ctx, `select coalesce(sum(occurrences), 0)::integer from ingest_rejections where signal = 'evals'`).Scan(&rejCount))
			assert.Equal(t, 2, expCount)
			assert.Equal(t, 2, resCount)
			assert.Equal(t, 1, rejCount)
			return nil
		}))
	})

	t.Run("Inspect archive with >512 samples and late corrupt summary or budget error leaves zero committed chunks", func(t *testing.T) {
		t.Parallel()
		red := redactiontest.Default(t)

		buildLargeArchive := func(t *testing.T, summariesPayload []byte, extraHugeSample bool) string {
			t.Helper()
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			zw.RegisterCompressor(93, func(out io.Writer) (io.WriteCloser, error) {
				return zstd.NewWriter(out)
			})
			hw, err := zw.CreateHeader(&zip.FileHeader{Name: "header.json", Method: 93})
			require.NoError(t, err)
			_, err = hw.Write([]byte(`{"version":2,"status":"success","eval":{"eval_id":"late-err-1","task":"late-task","model":"openai/gpt-4.1"}}`))
			require.NoError(t, err)

			// Emit 515 valid samples (> MaxResultsPerRecord=512) so single-pass streaming would commit chunk 0 before reaching summaries.json.
			for idx := 1; idx <= 515; idx++ {
				sw, sErr := zw.CreateHeader(&zip.FileHeader{
					Name:   fmt.Sprintf("samples/%04d_epoch_1.json", idx),
					Method: 93,
				})
				require.NoError(t, sErr)
				_, sErr = fmt.Fprintf(sw, `{"id":%d,"epoch":1,"input":"q%d","output":{"completion":"a%d"}}`, idx, idx, idx)
				require.NoError(t, sErr)
			}

			if extraHugeSample {
				// 9 attachments x 30 MiB = 270 MiB > maxArchiveAttachmentExpBytes (256 MiB) on sample 516.
				attStr := strings.Repeat("Z", 30<<20)
				for k := range 9 {
					sw, sErr := zw.CreateHeader(&zip.FileHeader{
						Name:   fmt.Sprintf("samples/9%03d_epoch_1.json", k),
						Method: 93,
					})
					require.NoError(t, sErr)
					_, _ = sw.Write([]byte(`{"id":`))
					_, _ = sw.Write([]byte(strconv.Itoa(1000 + k)))
					_, _ = sw.Write([]byte(`,"epoch":1,"input":"attachment://big","attachments":{"big":"`))
					_, _ = sw.Write([]byte(attStr))
					_, _ = sw.Write([]byte(`"}}`))
				}
			}

			if summariesPayload != nil {
				smw, smErr := zw.CreateHeader(&zip.FileHeader{Name: "summaries.json", Method: 93})
				require.NoError(t, smErr)
				_, smErr = smw.Write(summariesPayload)
				require.NoError(t, smErr)
			}

			require.NoError(t, zw.Close())
			p := filepath.Join(t.TempDir(), "late-fail.eval")
			require.NoError(t, os.WriteFile(p, buf.Bytes(), 0o600))
			return p
		}

		// Subtest 1: corrupt trailing summaries.json after 515 valid samples.
		stSum, err := store.NewStore(ctx, "", zap.NewNop())
		require.NoError(t, err)
		defer stSum.Close()

		corruptSummaryArchive := buildLargeArchive(t, []byte(`[{corrupt-trailing-summary`), false)
		_, err = ImportPath(ctx, stSum, corruptSummaryArchive, red, ImportOptions{})
		require.ErrorIs(t, err, ErrInvalidContainer)
		require.NoError(t, stSum.WithDBRead(func(db *sql.DB) error {
			var recCount, resCount int
			require.NoError(t, db.QueryRowContext(ctx, `select count(*) from eval_records`).Scan(&recCount))
			require.NoError(t, db.QueryRowContext(ctx, `select count(*) from eval_results`).Scan(&resCount))
			assert.Zero(t, recCount, "no half-committed eval_records allowed on late archive error")
			assert.Zero(t, resCount, "no half-committed eval_results allowed on late archive error")
			return nil
		}))

		// Subtest 2: attachment expansion budget overflow after 515 valid samples.
		stBudget, err := store.NewStore(ctx, "", zap.NewNop())
		require.NoError(t, err)
		defer stBudget.Close()

		budgetArchive := buildLargeArchive(t, nil, true)
		_, err = ImportPath(ctx, stBudget, budgetArchive, red, ImportOptions{})
		require.ErrorIs(t, err, ErrInvalidContainer)
		require.NoError(t, stBudget.WithDBRead(func(db *sql.DB) error {
			var recCount int
			require.NoError(t, db.QueryRowContext(ctx, `select count(*) from eval_records`).Scan(&recCount))
			assert.Zero(t, recCount, "no half-committed eval_records allowed on late budget overflow")
			return nil
		}))
	})
}

func TestEpochIntToNanosOverflowGuards(t *testing.T) {
	t.Parallel()
	for _, overflow := range []uint64{
		18_446_744_074,         // 1e9 scale overflow (< 1e11)
		99_999_999_999,         // 1e9 scale upper bound
		18_446_744_073_710,     // 1e6 scale overflow (< 1e14)
		99_999_999_999_999,     // 1e6 scale upper bound
		18_446_744_073_709_552, // 1e3 scale overflow (< 1e17)
		99_999_999_999_999_999, // 1e3 scale upper bound
	} {
		assert.Nil(t, epochIntToNanos(overflow), "u=%d", overflow)
	}
	assert.Equal(t, uint64(18_446_744_073_000_000_000), *epochIntToNanos(18_446_744_073))
	assert.Equal(t, uint64(18_446_744_073_709_000_000), *epochIntToNanos(18_446_744_073_709))
	assert.Equal(t, uint64(18_446_744_073_709_551_000), *epochIntToNanos(18_446_744_073_709_551))
	assert.Equal(t, uint64(math.MaxUint64), *epochIntToNanos(math.MaxUint64))
}
