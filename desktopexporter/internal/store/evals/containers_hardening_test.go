//go:build evals

package evals

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet"
	"github.com/apache/arrow-go/v18/parquet/compress"
	"github.com/apache/arrow-go/v18/parquet/metadata"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
