//go:build blood_oracle

package oracle

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"sync"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/klauspost/compress/zstd"
	"google.golang.org/grpc/encoding"
	"google.golang.org/protobuf/encoding/protowire"
)

// OTAP ArrowPayloadType wire numbers matching open-telemetry/otel-arrow proto.
const (
	otapResourceAttrs            int32 = 1
	otapScopeAttrs               int32 = 2
	otapUnivariateMetrics        int32 = 10
	otapNumberDataPoints         int32 = 11
	otapSummaryDataPoints        int32 = 12
	otapHistogramDataPoints      int32 = 13
	otapExpHistogramDataPoints   int32 = 14
	otapNumberDpAttrs            int32 = 15
	otapSummaryDpAttrs           int32 = 16
	otapHistogramDpAttrs         int32 = 17
	otapExpHistogramDpAttrs      int32 = 18
	otapNumberDpExemplars        int32 = 19
	otapHistogramDpExemplars     int32 = 20
	otapExpHistogramDpExemplars  int32 = 21
	otapNumberDpExemplarAttrs    int32 = 22
	otapHistogramDpExemplarAttrs int32 = 23
	otapExpHistogramDpExAttrs    int32 = 24
	otapMetricAttrs              int32 = 26
	otapLogs                     int32 = 30
	otapLogAttrs                 int32 = 31
	otapSpans                    int32 = 40
	otapSpanAttrs                int32 = 41
	otapSpanEvents               int32 = 42
	otapSpanLinks                int32 = 43
	otapSpanEventAttrs           int32 = 44
	otapSpanLinkAttrs            int32 = 45
)

// OTAP AnyValue type codes (matching pcommon.ValueType).
const (
	otapValStr    uint8 = 1
	otapValInt    uint8 = 2
	otapValDouble uint8 = 3
	otapValBool   uint8 = 4
	otapValMap    uint8 = 5
	otapValSlice  uint8 = 6
	otapValBytes  uint8 = 7
)

// OTAP MetricType codes (matching pmetric.MetricType).
const (
	otapMetricGauge        uint8 = 1
	otapMetricSum          uint8 = 2
	otapMetricHistogram    uint8 = 3
	otapMetricExpHistogram uint8 = 4
	otapMetricSummary      uint8 = 5
)

var registerZstdOnce sync.Once

func ensureGrpcZstdRegistered() {
	registerZstdOnce.Do(func() {
		encoding.RegisterCompressor(&grpcZstdCompressor{})
	})
}

type grpcZstdCompressor struct{}

func (c *grpcZstdCompressor) Name() string { return "zstd" }

func (c *grpcZstdCompressor) Compress(w io.Writer) (io.WriteCloser, error) {
	return zstd.NewWriter(w)
}

func (c *grpcZstdCompressor) Decompress(r io.Reader) (io.Reader, error) {
	return zstd.NewReader(r)
}

// rawBytesCodec passes pre-encoded protobuf payloads through google.golang.org/grpc verbatim.
type rawBytesCodec struct{}

func (rawBytesCodec) Name() string { return "proto" }

func (rawBytesCodec) Marshal(v any) ([]byte, error) {
	b, ok := v.([]byte)
	if !ok {
		return nil, fmt.Errorf("rawBytesCodec.Marshal expects []byte, got %T", v)
	}
	return b, nil
}

func (rawBytesCodec) Unmarshal(data []byte, v any) error {
	dst, ok := v.(*[]byte)
	if !ok {
		return fmt.Errorf("rawBytesCodec.Unmarshal expects *[]byte, got %T", v)
	}
	*dst = append((*dst)[:0], data...)
	return nil
}

type otapArrowPayload struct {
	SchemaID string
	Type     int32
	Record   []byte
}

type otapBatchArrowRecords struct {
	BatchID  int64
	Payloads []otapArrowPayload
}

type otapBatchStatus struct {
	BatchID       int64
	StatusCode    int32
	StatusMessage string
}

func encodeBatchArrowRecords(bar otapBatchArrowRecords) []byte {
	var out []byte
	if bar.BatchID != 0 {
		out = protowire.AppendTag(out, 1, protowire.VarintType)
		out = protowire.AppendVarint(out, uint64(bar.BatchID))
	}
	for _, p := range bar.Payloads {
		var pb []byte
		if p.SchemaID != "" {
			pb = protowire.AppendTag(pb, 1, protowire.BytesType)
			pb = protowire.AppendString(pb, p.SchemaID)
		}
		if p.Type != 0 {
			pb = protowire.AppendTag(pb, 2, protowire.VarintType)
			pb = protowire.AppendVarint(pb, uint64(p.Type))
		}
		if len(p.Record) > 0 {
			pb = protowire.AppendTag(pb, 3, protowire.BytesType)
			pb = protowire.AppendBytes(pb, p.Record)
		}
		out = protowire.AppendTag(out, 2, protowire.BytesType)
		out = protowire.AppendBytes(out, pb)
	}
	return out
}

func decodeBatchStatus(b []byte) (otapBatchStatus, error) {
	var st otapBatchStatus
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return st, protowire.ParseError(n)
		}
		b = b[n:]
		switch num {
		case 1:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return st, protowire.ParseError(m)
			}
			st.BatchID = int64(v)
			b = b[m:]
		case 2:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return st, protowire.ParseError(m)
			}
			st.StatusCode = int32(v)
			b = b[m:]
		case 3:
			s, m := protowire.ConsumeString(b)
			if m < 0 {
				return st, protowire.ParseError(m)
			}
			st.StatusMessage = s
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return st, protowire.ParseError(m)
			}
			b = b[m:]
		}
	}
	return st, nil
}

// persistentIPCStream emits Arrow IPC stream chunks (Schema + initial DictionaryBatch on batch 1,
// delta DictionaryBatch + Zstd-compressed RecordBatch on batches 2+) reusing one ipc.Writer.
type persistentIPCStream struct {
	schemaID string
	buf      bytes.Buffer
	writer   *ipc.Writer
}

func newPersistentIPCStream(schemaID string, schema *arrow.Schema, compressZstd bool) *persistentIPCStream {
	s := &persistentIPCStream{schemaID: schemaID}
	opts := []ipc.Option{
		ipc.WithSchema(schema),
		ipc.WithDictionaryDeltas(true),
	}
	if compressZstd {
		opts = append(opts, ipc.WithZstd())
	}
	s.writer = ipc.NewWriter(&s.buf, opts...)
	return s
}

func (s *persistentIPCStream) writeBatch(rec arrow.Record) ([]byte, error) {
	s.buf.Reset()
	if err := s.writer.Write(rec); err != nil {
		return nil, err
	}
	out := make([]byte, s.buf.Len())
	copy(out, s.buf.Bytes())
	return out, nil
}

func (s *persistentIPCStream) close() {
	if s.writer != nil {
		_ = s.writer.Close()
	}
}

// Minimal RFC 8949 CBOR encoder for OTAP `ser` map/array AnyValues.
func cborAppendHead(dst []byte, major byte, n uint64) []byte {
	base := major << 5
	switch {
	case n < 24:
		return append(dst, base|byte(n))
	case n <= 0xFF:
		return append(dst, base|24, byte(n))
	case n <= 0xFFFF:
		var tmp [2]byte
		binary.BigEndian.PutUint16(tmp[:], uint16(n))
		return append(append(dst, base|25), tmp[:]...)
	default:
		var tmp [4]byte
		binary.BigEndian.PutUint32(tmp[:], uint32(n))
		return append(append(dst, base|26), tmp[:]...)
	}
}

func cborEncodeValue(v any) []byte {
	var out []byte
	switch x := v.(type) {
	case string:
		out = cborAppendHead(out, 3, uint64(len(x)))
		return append(out, x...)
	case int64:
		if x >= 0 {
			return cborAppendHead(out, 0, uint64(x))
		}
		return cborAppendHead(out, 1, uint64(-1-x))
	case float64:
		var tmp [8]byte
		binary.BigEndian.PutUint64(tmp[:], math.Float64bits(x))
		return append(append(out, 0xFB), tmp[:]...)
	case bool:
		if x {
			return []byte{0xF5}
		}
		return []byte{0xF4}
	case []any:
		out = cborAppendHead(out, 4, uint64(len(x)))
		for _, item := range x {
			out = append(out, cborEncodeValue(item)...)
		}
		return out
	case []otapKV:
		out = cborAppendHead(out, 5, uint64(len(x)))
		for _, kv := range x {
			out = append(out, cborEncodeValue(kv.K)...)
			out = append(out, cborEncodeValue(kv.V)...)
		}
		return out
	default:
		return []byte{0xF6}
	}
}

type otapKV struct {
	K string
	V any
}

type otapAttrRow struct {
	ParentID uint32
	Key      string
	Type     uint8
	Str      string
	Int      int64
	Double   float64
	Bool     bool
	Bytes    []byte
	Ser      []byte
}

func dictU8StringType() *arrow.DictionaryType {
	return &arrow.DictionaryType{IndexType: arrow.PrimitiveTypes.Uint8, ValueType: arrow.BinaryTypes.String}
}

func attrsSchemaU16() *arrow.Schema {
	return arrow.NewSchema([]arrow.Field{
		{Name: "parent_id", Type: arrow.PrimitiveTypes.Uint16, Nullable: false},
		{Name: "key", Type: dictU8StringType(), Nullable: false},
		{Name: "type", Type: arrow.PrimitiveTypes.Uint8, Nullable: false},
		{Name: "str", Type: dictU8StringType(), Nullable: true},
		{Name: "int", Type: arrow.PrimitiveTypes.Int64, Nullable: true},
		{Name: "double", Type: arrow.PrimitiveTypes.Float64, Nullable: true},
		{Name: "bool", Type: arrow.FixedWidthTypes.Boolean, Nullable: true},
		{Name: "bytes", Type: arrow.BinaryTypes.Binary, Nullable: true},
		{Name: "ser", Type: arrow.BinaryTypes.Binary, Nullable: true},
	}, nil)
}

func attrsSchemaU32() *arrow.Schema {
	return arrow.NewSchema([]arrow.Field{
		{Name: "parent_id", Type: arrow.PrimitiveTypes.Uint32, Nullable: false},
		{Name: "key", Type: dictU8StringType(), Nullable: false},
		{Name: "type", Type: arrow.PrimitiveTypes.Uint8, Nullable: false},
		{Name: "str", Type: dictU8StringType(), Nullable: true},
		{Name: "int", Type: arrow.PrimitiveTypes.Int64, Nullable: true},
		{Name: "double", Type: arrow.PrimitiveTypes.Float64, Nullable: true},
		{Name: "bool", Type: arrow.FixedWidthTypes.Boolean, Nullable: true},
		{Name: "bytes", Type: arrow.BinaryTypes.Binary, Nullable: true},
		{Name: "ser", Type: arrow.BinaryTypes.Binary, Nullable: true},
	}, nil)
}

// buildAttrsRecord builds an Arrow RecordBatch with dictionary-encoded `key` and `str` columns
// backed by persistent DictionaryBuilders so batch 2/3 emit real `isDelta=true` DictionaryBatches!
type attrsRecordEncoder struct {
	isU32   bool
	schema  *arrow.Schema
	stream  *persistentIPCStream
	keyDict *array.BinaryDictionaryBuilder
	strDict *array.BinaryDictionaryBuilder
}

func newAttrsRecordEncoder(schemaID string, isU32 bool, zstdBody bool) *attrsRecordEncoder {
	alloc := memory.DefaultAllocator
	var sch *arrow.Schema
	if isU32 {
		sch = attrsSchemaU32()
	} else {
		sch = attrsSchemaU16()
	}
	return &attrsRecordEncoder{
		isU32:   isU32,
		schema:  sch,
		stream:  newPersistentIPCStream(schemaID, sch, zstdBody),
		keyDict: array.NewDictionaryBuilder(alloc, dictU8StringType()).(*array.BinaryDictionaryBuilder),
		strDict: array.NewDictionaryBuilder(alloc, dictU8StringType()).(*array.BinaryDictionaryBuilder),
	}
}

func (e *attrsRecordEncoder) close() {
	e.keyDict.Release()
	e.strDict.Release()
	e.stream.close()
}

func (e *attrsRecordEncoder) encode(rows []otapAttrRow) ([]byte, error) {
	alloc := memory.DefaultAllocator
	var pidCol arrow.Array
	if e.isU32 {
		b := array.NewUint32Builder(alloc)
		for _, r := range rows {
			b.Append(r.ParentID)
		}
		pidCol = b.NewArray()
		b.Release()
	} else {
		b := array.NewUint16Builder(alloc)
		for _, r := range rows {
			b.Append(uint16(r.ParentID))
		}
		pidCol = b.NewArray()
		b.Release()
	}
	defer pidCol.Release()

	typeB := array.NewUint8Builder(alloc)
	intB := array.NewInt64Builder(alloc)
	dblB := array.NewFloat64Builder(alloc)
	boolB := array.NewBooleanBuilder(alloc)
	bytesB := array.NewBinaryBuilder(alloc, arrow.BinaryTypes.Binary)
	serB := array.NewBinaryBuilder(alloc, arrow.BinaryTypes.Binary)
	defer typeB.Release()
	defer intB.Release()
	defer dblB.Release()
	defer boolB.Release()
	defer bytesB.Release()
	defer serB.Release()

	for _, r := range rows {
		if err := e.keyDict.AppendString(r.Key); err != nil {
			return nil, err
		}
		typeB.Append(r.Type)
		if r.Type == otapValStr {
			if err := e.strDict.AppendString(r.Str); err != nil {
				return nil, err
			}
		} else {
			e.strDict.AppendNull()
		}
		if r.Type == otapValInt {
			intB.Append(r.Int)
		} else {
			intB.AppendNull()
		}
		if r.Type == otapValDouble {
			dblB.Append(r.Double)
		} else {
			dblB.AppendNull()
		}
		if r.Type == otapValBool {
			boolB.Append(r.Bool)
		} else {
			boolB.AppendNull()
		}
		if r.Type == otapValBytes {
			bytesB.Append(r.Bytes)
		} else {
			bytesB.AppendNull()
		}
		if r.Type == otapValMap || r.Type == otapValSlice {
			serB.Append(r.Ser)
		} else {
			serB.AppendNull()
		}
	}

	// NewDelta preserves the underlying dictionary across batches so arrow/ipc writes delta DictionaryBatches!
	keyCol := e.keyDict.NewArray()
	strCol := e.strDict.NewArray()
	typeCol := typeB.NewArray()
	intCol := intB.NewArray()
	dblCol := dblB.NewArray()
	boolCol := boolB.NewArray()
	bytesCol := bytesB.NewArray()
	serCol := serB.NewArray()
	defer keyCol.Release()
	defer strCol.Release()
	defer typeCol.Release()
	defer intCol.Release()
	defer dblCol.Release()
	defer boolCol.Release()
	defer bytesCol.Release()
	defer serCol.Release()

	rec := array.NewRecord(e.schema, []arrow.Array{
		pidCol, keyCol, typeCol, strCol, intCol, dblCol, boolCol, bytesCol, serCol,
	}, int64(len(rows)))
	defer rec.Release()
	return e.stream.writeBatch(rec)
}

func resourceStructType() *arrow.StructType {
	return arrow.StructOf(
		arrow.Field{Name: "id", Type: arrow.PrimitiveTypes.Uint16, Nullable: true},
		arrow.Field{Name: "schema_url", Type: arrow.BinaryTypes.String, Nullable: true},
		arrow.Field{Name: "dropped_attributes_count", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
	)
}

func scopeStructType() *arrow.StructType {
	return arrow.StructOf(
		arrow.Field{Name: "id", Type: arrow.PrimitiveTypes.Uint16, Nullable: true},
		arrow.Field{Name: "name", Type: arrow.BinaryTypes.String, Nullable: true},
		arrow.Field{Name: "version", Type: arrow.BinaryTypes.String, Nullable: true},
		arrow.Field{Name: "dropped_attributes_count", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
	)
}

func anyValueStructType() *arrow.StructType {
	return arrow.StructOf(
		arrow.Field{Name: "type", Type: arrow.PrimitiveTypes.Uint8, Nullable: false},
		arrow.Field{Name: "str", Type: arrow.BinaryTypes.String, Nullable: true},
		arrow.Field{Name: "int", Type: arrow.PrimitiveTypes.Int64, Nullable: true},
		arrow.Field{Name: "double", Type: arrow.PrimitiveTypes.Float64, Nullable: true},
		arrow.Field{Name: "bool", Type: arrow.FixedWidthTypes.Boolean, Nullable: true},
		arrow.Field{Name: "bytes", Type: arrow.BinaryTypes.Binary, Nullable: true},
		arrow.Field{Name: "ser", Type: arrow.BinaryTypes.Binary, Nullable: true},
	)
}

func expBucketsStructType() *arrow.StructType {
	return arrow.StructOf(
		arrow.Field{Name: "offset", Type: arrow.PrimitiveTypes.Int32, Nullable: false},
		arrow.Field{Name: "bucket_counts", Type: arrow.ListOf(arrow.PrimitiveTypes.Uint64), Nullable: false},
	)
}
