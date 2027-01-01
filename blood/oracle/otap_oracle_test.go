//go:build blood_oracle

package oracle

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"
	"github.com/apache/arrow-go/v18/arrow/memory"
	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	metricspb "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/encoding/gzip"
)

const (
	otapPathTracesExp = "/opentelemetry.proto.experimental.arrow.v1.ArrowTracesService/ArrowTraces"
	otapPathLogsExp   = "/opentelemetry.proto.experimental.arrow.v1.ArrowLogsService/ArrowLogs"
	otapPathMetrics   = "/opentelemetry.proto.arrow.v1.ArrowMetricsService/ArrowMetrics"
)

func mustHexBytes(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

// secretFixture builds test secrets dynamically to verify redaction end-to-end.
func secretBearerFixture() string { return "Bearer " + "otap_live_secret_token_987654321" }
func secretDsnFixture() string {
	return "postgres://admin:" + "otap_db_secret_pw" + "@db.internal:5432/app"
}

// streamOtapBatches opens a real HTTP/2 bidirectional gRPC stream, sends each batch_id in order,
// verifies an immediate BatchStatus(OK) DATA frame before CloseSend, and confirms clean EOF.
func streamOtapBatches(
	ctx context.Context,
	conn *grpc.ClientConn,
	method string,
	compressor string,
	batches []otapBatchArrowRecords,
) error {
	opts := []grpc.CallOption{grpc.ForceCodec(rawBytesCodec{})}
	if compressor != "" {
		opts = append(opts, grpc.UseCompressor(compressor))
	}
	desc := &grpc.StreamDesc{
		StreamName:    method,
		ServerStreams: true,
		ClientStreams: true,
	}
	stream, err := conn.NewStream(ctx, desc, method, opts...)
	if err != nil {
		return fmt.Errorf("NewStream(%s): %w", method, err)
	}
	for _, b := range batches {
		wire := encodeBatchArrowRecords(b)
		if err := stream.SendMsg(wire); err != nil {
			return fmt.Errorf("%s batch_id=%d SendMsg: %w", method, b.BatchID, err)
		}
		var resp []byte
		if err := stream.RecvMsg(&resp); err != nil {
			return fmt.Errorf("%s batch_id=%d RecvMsg: %w", method, b.BatchID, err)
		}
		st, err := decodeBatchStatus(resp)
		if err != nil {
			return fmt.Errorf("%s batch_id=%d decode BatchStatus: %w", method, b.BatchID, err)
		}
		if st.BatchID != b.BatchID || st.StatusCode != 0 {
			return fmt.Errorf("%s batch_id=%d expected OK, got batch_id=%d code=%d msg=%q",
				method, b.BatchID, st.BatchID, st.StatusCode, st.StatusMessage)
		}
	}
	if err := stream.CloseSend(); err != nil {
		return fmt.Errorf("%s CloseSend: %w", method, err)
	}
	var trailing []byte
	err = stream.RecvMsg(&trailing)
	if err != io.EOF {
		return fmt.Errorf("%s expected io.EOF after CloseSend, got %v", method, err)
	}
	return nil
}

// buildPairedTraceDataset constructs 3 batches of identical traces as both OTLP protobuf
// and OTAP Arrow IPC streams (reusing schemas + emitting dictionary deltas + Zstd body buffers).
func buildPairedTraceDataset() ([]grpcOtlpCall, []otapBatchArrowRecords, error) {
	alloc := memory.DefaultAllocator
	spansSchema := arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.PrimitiveTypes.Uint16, Nullable: true},
		{Name: "resource", Type: resourceStructType(), Nullable: true},
		{Name: "scope", Type: scopeStructType(), Nullable: true},
		{Name: "schema_url", Type: arrow.BinaryTypes.String, Nullable: true},
		{Name: "start_time_unix_nano", Type: &arrow.TimestampType{Unit: arrow.Nanosecond}, Nullable: false},
		{Name: "duration_time_unix_nano", Type: &arrow.DurationType{Unit: arrow.Nanosecond}, Nullable: false},
		{Name: "trace_id", Type: &arrow.FixedSizeBinaryType{ByteWidth: 16}, Nullable: false},
		{Name: "span_id", Type: &arrow.FixedSizeBinaryType{ByteWidth: 8}, Nullable: false},
		{Name: "parent_span_id", Type: &arrow.FixedSizeBinaryType{ByteWidth: 8}, Nullable: true},
		{Name: "name", Type: dictU8StringType(), Nullable: false},
		{Name: "kind", Type: arrow.PrimitiveTypes.Int32, Nullable: true},
		{Name: "trace_state", Type: arrow.BinaryTypes.String, Nullable: true},
		{Name: "dropped_attributes_count", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "dropped_events_count", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "dropped_links_count", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "flags", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "status", Type: arrow.StructOf(
			arrow.Field{Name: "code", Type: arrow.PrimitiveTypes.Int32, Nullable: true},
			arrow.Field{Name: "status_message", Type: arrow.BinaryTypes.String, Nullable: true},
		), Nullable: true},
	}, nil)

	eventsSchema := arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "parent_id", Type: arrow.PrimitiveTypes.Uint16, Nullable: false},
		{Name: "time_unix_nano", Type: &arrow.TimestampType{Unit: arrow.Nanosecond}, Nullable: false},
		{Name: "name", Type: dictU8StringType(), Nullable: false},
		{Name: "dropped_attributes_count", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
	}, nil)

	linksSchema := arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "parent_id", Type: arrow.PrimitiveTypes.Uint16, Nullable: false},
		{Name: "trace_id", Type: &arrow.FixedSizeBinaryType{ByteWidth: 16}, Nullable: false},
		{Name: "span_id", Type: &arrow.FixedSizeBinaryType{ByteWidth: 8}, Nullable: false},
		{Name: "trace_state", Type: arrow.BinaryTypes.String, Nullable: true},
		{Name: "dropped_attributes_count", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "flags", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
	}, nil)

	spansStream := newPersistentIPCStream("spans-v1", spansSchema, true)
	eventsStream := newPersistentIPCStream("span-events-v1", eventsSchema, true)
	linksStream := newPersistentIPCStream("span-links-v1", linksSchema, true)
	resAttrsEnc := newAttrsRecordEncoder("trace-res-attrs-v1", false, true)
	scopeAttrsEnc := newAttrsRecordEncoder("trace-scope-attrs-v1", false, true)
	spanAttrsEnc := newAttrsRecordEncoder("trace-span-attrs-v1", false, true)
	evAttrsEnc := newAttrsRecordEncoder("trace-ev-attrs-v1", true, true)
	lkAttrsEnc := newAttrsRecordEncoder("trace-lk-attrs-v1", true, true)
	defer spansStream.close()
	defer eventsStream.close()
	defer linksStream.close()
	defer resAttrsEnc.close()
	defer scopeAttrsEnc.close()
	defer spanAttrsEnc.close()
	defer evAttrsEnc.close()
	defer lkAttrsEnc.close()

	spanNameDict := array.NewDictionaryBuilder(alloc, dictU8StringType()).(*array.BinaryDictionaryBuilder)
	evNameDict := array.NewDictionaryBuilder(alloc, dictU8StringType()).(*array.BinaryDictionaryBuilder)
	defer spanNameDict.Release()
	defer evNameDict.Release()

	var otlpCalls []grpcOtlpCall
	var otapBatches []otapBatchArrowRecords

	for batchIdx := 1; batchIdx <= 3; batchIdx++ {
		baseTS := int64(1_791_359_760_000_000_000) + int64(batchIdx)*1_000_000_000
		tidHex := fmt.Sprintf("1000000000000000000000000000000%d", batchIdx)
		s1Hex := fmt.Sprintf("20000000000000%d1", batchIdx)
		s2Hex := fmt.Sprintf("20000000000000%d2", batchIdx)
		lkTidHex := fmt.Sprintf("9000000000000000000000000000000%d", batchIdx)
		lkSidHex := fmt.Sprintf("80000000000000%d9", batchIdx)
		tid := mustHexBytes(tidHex)
		s1 := mustHexBytes(s1Hex)
		s2 := mustHexBytes(s2Hex)
		lkTid := mustHexBytes(lkTidHex)
		lkSid := mustHexBytes(lkSidHex)

		// New dictionary value introduced per batch to exercise dictionary delta updates on batch 2 & 3!
		spanName1 := "GET /checkout"
		spanName2 := fmt.Sprintf("db.query.batch_%d", batchIdx)
		attrKeyDynamic := fmt.Sprintf("batch.tag_%d", batchIdx)
		attrValDynamic := fmt.Sprintf("val_%d", batchIdx)

		cborArr := cborEncodeValue([]any{"alpha", int64(batchIdx), true})
		cborMap := cborEncodeValue([]otapKV{{K: "nested", V: fmt.Sprintf("m%d", batchIdx)}, {K: "n", V: int64(7)}})

		// --- Build OTLP protobuf equivalent ---
		otlpReq := &coltracepb.ExportTraceServiceRequest{
			ResourceSpans: []*tracepb.ResourceSpans{
				{
					SchemaUrl: "https://opentelemetry.io/schemas/1.26.0",
					Resource: &resourcepb.Resource{
						DroppedAttributesCount: 1,
						Attributes: []*commonpb.KeyValue{
							{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "otap-checkout"}}},
							{Key: "deployment.env", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "prod"}}},
						},
					},
					ScopeSpans: []*tracepb.ScopeSpans{
						{
							SchemaUrl: "https://opentelemetry.io/schemas/scope",
							Scope: &commonpb.InstrumentationScope{
								Name:                   "otap.tracer",
								Version:                "1.0.0",
								DroppedAttributesCount: 0,
								Attributes: []*commonpb.KeyValue{
									{Key: "scope.kind", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "arrow"}}},
								},
							},
							Spans: []*tracepb.Span{
								{
									TraceId:                tid,
									SpanId:                 s1,
									Name:                   spanName1,
									Kind:                   tracepb.Span_SPAN_KIND_SERVER,
									StartTimeUnixNano:      uint64(baseTS),
									EndTimeUnixNano:        uint64(baseTS + 50_000_000),
									TraceState:             "vendor=ok",
									DroppedAttributesCount: 0,
									DroppedEventsCount:     0,
									DroppedLinksCount:      0,
									Flags:                  1,
									Status:                 &tracepb.Status{Code: tracepb.Status_STATUS_CODE_OK, Message: "handled"},
									Attributes: []*commonpb.KeyValue{
										{Key: "http.status_code", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: 200}}},
										{Key: "authorization", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: secretBearerFixture()}}},
										{Key: "otap.list", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_ArrayValue{ArrayValue: &commonpb.ArrayValue{
											Values: []*commonpb.AnyValue{
												{Value: &commonpb.AnyValue_StringValue{StringValue: "alpha"}},
												{Value: &commonpb.AnyValue_IntValue{IntValue: int64(batchIdx)}},
												{Value: &commonpb.AnyValue_BoolValue{BoolValue: true}},
											},
										}}}},
									},
									Events: []*tracepb.Span_Event{
										{
											TimeUnixNano: uint64(baseTS + 10_000_000),
											Name:         "cache.hit",
											Attributes: []*commonpb.KeyValue{
												{Key: "cache.tier", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "l1"}}},
											},
										},
									},
									Links: []*tracepb.Span_Link{
										{
											TraceId:    lkTid,
											SpanId:     lkSid,
											TraceState: "linked=1",
											Flags:      1,
											Attributes: []*commonpb.KeyValue{
												{Key: "link.reason", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "async"}}},
											},
										},
									},
								},
								{
									TraceId:           tid,
									SpanId:            s2,
									ParentSpanId:      s1,
									Name:              spanName2,
									Kind:              tracepb.Span_SPAN_KIND_CLIENT,
									StartTimeUnixNano: uint64(baseTS + 15_000_000),
									EndTimeUnixNano:   uint64(baseTS + 35_000_000),
									Flags:             1,
									Status:            &tracepb.Status{Code: tracepb.Status_STATUS_CODE_ERROR, Message: "retry"},
									Attributes: []*commonpb.KeyValue{
										{Key: "db.url", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: secretDsnFixture()}}},
										{Key: attrKeyDynamic, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: attrValDynamic}}},
										{Key: "otap.map", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_KvlistValue{KvlistValue: &commonpb.KeyValueList{
											Values: []*commonpb.KeyValue{
												{Key: "nested", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: fmt.Sprintf("m%d", batchIdx)}}},
												{Key: "n", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: 7}}},
											},
										}}}},
									},
									Events: []*tracepb.Span_Event{
										{
											// Same event name "cache.hit" as span 0 -> exercises conditional EventParentIdDecoder delta!
											TimeUnixNano: uint64(baseTS + 20_000_000),
											Name:         "cache.hit",
											Attributes: []*commonpb.KeyValue{
												{Key: "cache.tier", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "l2"}}},
											},
										},
									},
									Links: []*tracepb.Span_Link{
										{
											// Same trace_id as span 0 -> exercises conditional LinkParentIdDecoder delta!
											TraceId:    lkTid,
											SpanId:     lkSid,
											TraceState: "linked=2",
											Flags:      1,
											Attributes: []*commonpb.KeyValue{
												{Key: "link.reason", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "fanout"}}},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		}
		otlpCalls = append(otlpCalls, grpcOtlpCall{
			Signal:   "traces",
			Name:     fmt.Sprintf("otap_trace_batch_%d", batchIdx),
			TraceReq: otlpReq,
		})

		// --- Build OTAP Arrow IPC tables ---
		// SPANS (2 rows: span 0 id=0, span 1 id delta=+1 -> 1; resource.id=0 then delta=0; scope.id=0 then delta=0)
		idB := array.NewUint16Builder(alloc)
		resB := array.NewStructBuilder(alloc, resourceStructType())
		scB := array.NewStructBuilder(alloc, scopeStructType())
		sUrlB := array.NewStringBuilder(alloc)
		startB := array.NewTimestampBuilder(alloc, &arrow.TimestampType{Unit: arrow.Nanosecond})
		durB := array.NewDurationBuilder(alloc, &arrow.DurationType{Unit: arrow.Nanosecond})
		tidB := array.NewFixedSizeBinaryBuilder(alloc, &arrow.FixedSizeBinaryType{ByteWidth: 16})
		sidB := array.NewFixedSizeBinaryBuilder(alloc, &arrow.FixedSizeBinaryType{ByteWidth: 8})
		psidB := array.NewFixedSizeBinaryBuilder(alloc, &arrow.FixedSizeBinaryType{ByteWidth: 8})
		kindB := array.NewInt32Builder(alloc)
		tsB := array.NewStringBuilder(alloc)
		dacB := array.NewUint32Builder(alloc)
		decB := array.NewUint32Builder(alloc)
		dlcB := array.NewUint32Builder(alloc)
		flB := array.NewUint32Builder(alloc)
		stType := spansSchema.Field(16).Type.(*arrow.StructType)
		stB := array.NewStructBuilder(alloc, stType)

		// Row 0 (span_id_num = 0)
		idB.Append(0)
		resB.Append(true)
		resB.FieldBuilder(0).(*array.Uint16Builder).Append(0)
		resB.FieldBuilder(1).(*array.StringBuilder).Append("https://opentelemetry.io/schemas/1.26.0")
		resB.FieldBuilder(2).(*array.Uint32Builder).Append(1)
		scB.Append(true)
		scB.FieldBuilder(0).(*array.Uint16Builder).Append(0)
		scB.FieldBuilder(1).(*array.StringBuilder).Append("otap.tracer")
		scB.FieldBuilder(2).(*array.StringBuilder).Append("1.0.0")
		scB.FieldBuilder(3).(*array.Uint32Builder).Append(0)
		sUrlB.Append("https://opentelemetry.io/schemas/scope")
		startB.Append(arrow.Timestamp(baseTS))
		durB.Append(arrow.Duration(50_000_000))
		tidB.Append(tid)
		sidB.Append(s1)
		psidB.AppendNull()
		if err := spanNameDict.AppendString(spanName1); err != nil {
			return nil, nil, err
		}
		kindB.Append(int32(tracepb.Span_SPAN_KIND_SERVER))
		tsB.Append("vendor=ok")
		dacB.Append(0)
		decB.Append(0)
		dlcB.Append(0)
		flB.Append(1)
		stB.Append(true)
		stB.FieldBuilder(0).(*array.Int32Builder).Append(int32(tracepb.Status_STATUS_CODE_OK))
		stB.FieldBuilder(1).(*array.StringBuilder).Append("handled")

		// Row 1 (span_id_num delta = +1 -> 1; resource.id delta = 0; scope.id delta = 0)
		idB.Append(1)
		resB.Append(true)
		resB.FieldBuilder(0).(*array.Uint16Builder).Append(0)
		resB.FieldBuilder(1).(*array.StringBuilder).Append("https://opentelemetry.io/schemas/1.26.0")
		resB.FieldBuilder(2).(*array.Uint32Builder).Append(1)
		scB.Append(true)
		scB.FieldBuilder(0).(*array.Uint16Builder).Append(0)
		scB.FieldBuilder(1).(*array.StringBuilder).Append("otap.tracer")
		scB.FieldBuilder(2).(*array.StringBuilder).Append("1.0.0")
		scB.FieldBuilder(3).(*array.Uint32Builder).Append(0)
		sUrlB.Append("https://opentelemetry.io/schemas/scope")
		startB.Append(arrow.Timestamp(baseTS + 15_000_000))
		durB.Append(arrow.Duration(20_000_000))
		tidB.Append(tid)
		sidB.Append(s2)
		psidB.Append(s1)
		if err := spanNameDict.AppendString(spanName2); err != nil {
			return nil, nil, err
		}
		kindB.Append(int32(tracepb.Span_SPAN_KIND_CLIENT))
		tsB.Append("")
		dacB.Append(0)
		decB.Append(0)
		dlcB.Append(0)
		flB.Append(1)
		stB.Append(true)
		stB.FieldBuilder(0).(*array.Int32Builder).Append(int32(tracepb.Status_STATUS_CODE_ERROR))
		stB.FieldBuilder(1).(*array.StringBuilder).Append("retry")

		spanCols := []arrow.Array{
			idB.NewArray(), resB.NewArray(), scB.NewArray(), sUrlB.NewArray(),
			startB.NewArray(), durB.NewArray(), tidB.NewArray(), sidB.NewArray(), psidB.NewArray(),
			spanNameDict.NewArray(), kindB.NewArray(), tsB.NewArray(), dacB.NewArray(), decB.NewArray(),
			dlcB.NewArray(), flB.NewArray(), stB.NewArray(),
		}
		spansRec := array.NewRecord(spansSchema, spanCols, 2)
		spansIPC, err := spansStream.writeBatch(spansRec)
		spansRec.Release()
		for _, c := range spanCols {
			c.Release()
		}
		idB.Release()
		resB.Release()
		scB.Release()
		sUrlB.Release()
		startB.Release()
		durB.Release()
		tidB.Release()
		sidB.Release()
		psidB.Release()
		kindB.Release()
		tsB.Release()
		dacB.Release()
		decB.Release()
		dlcB.Release()
		flB.Release()
		stB.Release()
		if err != nil {
			return nil, nil, err
		}

		// SPAN_EVENTS (event 0 -> span 0 with name "cache.hit"; event 1 -> span 1 via delta parent_id=+1 with same name "cache.hit"!)
		evIdB := array.NewUint32Builder(alloc)
		evPidB := array.NewUint16Builder(alloc)
		evTsB := array.NewTimestampBuilder(alloc, &arrow.TimestampType{Unit: arrow.Nanosecond})
		evDacB := array.NewUint32Builder(alloc)
		evIdB.Append(0)
		evPidB.Append(0)
		evTsB.Append(arrow.Timestamp(baseTS + 10_000_000))
		if err := evNameDict.AppendString("cache.hit"); err != nil {
			return nil, nil, err
		}
		evDacB.Append(0)
		evIdB.Append(1)  // delta +1 -> event id 1
		evPidB.Append(1) // same name "cache.hit" -> conditional delta 0+1 = span 1!
		evTsB.Append(arrow.Timestamp(baseTS + 20_000_000))
		if err := evNameDict.AppendString("cache.hit"); err != nil {
			return nil, nil, err
		}
		evDacB.Append(0)
		evCols := []arrow.Array{evIdB.NewArray(), evPidB.NewArray(), evTsB.NewArray(), evNameDict.NewArray(), evDacB.NewArray()}
		evRec := array.NewRecord(eventsSchema, evCols, 2)
		eventsIPC, err := eventsStream.writeBatch(evRec)
		evRec.Release()
		for _, c := range evCols {
			c.Release()
		}
		evIdB.Release()
		evPidB.Release()
		evTsB.Release()
		evDacB.Release()
		if err != nil {
			return nil, nil, err
		}

		// SPAN_LINKS (link 0 -> span 0; link 1 -> same trace_id so conditional delta +1 -> span 1!)
		lkIdB := array.NewUint32Builder(alloc)
		lkPidB := array.NewUint16Builder(alloc)
		lkTidB := array.NewFixedSizeBinaryBuilder(alloc, &arrow.FixedSizeBinaryType{ByteWidth: 16})
		lkSidB := array.NewFixedSizeBinaryBuilder(alloc, &arrow.FixedSizeBinaryType{ByteWidth: 8})
		lkTsB := array.NewStringBuilder(alloc)
		lkDacB := array.NewUint32Builder(alloc)
		lkFlB := array.NewUint32Builder(alloc)
		lkIdB.Append(0)
		lkPidB.Append(0)
		lkTidB.Append(lkTid)
		lkSidB.Append(lkSid)
		lkTsB.Append("linked=1")
		lkDacB.Append(0)
		lkFlB.Append(1)
		lkIdB.Append(1)
		lkPidB.Append(1) // same trace_id -> delta 0+1 = span 1!
		lkTidB.Append(lkTid)
		lkSidB.Append(lkSid)
		lkTsB.Append("linked=2")
		lkDacB.Append(0)
		lkFlB.Append(1)
		lkCols := []arrow.Array{lkIdB.NewArray(), lkPidB.NewArray(), lkTidB.NewArray(), lkSidB.NewArray(), lkTsB.NewArray(), lkDacB.NewArray(), lkFlB.NewArray()}
		lkRec := array.NewRecord(linksSchema, lkCols, 2)
		linksIPC, err := linksStream.writeBatch(lkRec)
		lkRec.Release()
		for _, c := range lkCols {
			c.Release()
		}
		lkIdB.Release()
		lkPidB.Release()
		lkTidB.Release()
		lkSidB.Release()
		lkTsB.Release()
		lkDacB.Release()
		lkFlB.Release()
		if err != nil {
			return nil, nil, err
		}

		resAttrsIPC, err := resAttrsEnc.encode([]otapAttrRow{
			{ParentID: 0, Key: "service.name", Type: otapValStr, Str: "otap-checkout"},
			{ParentID: 0, Key: "deployment.env", Type: otapValStr, Str: "prod"},
		})
		if err != nil {
			return nil, nil, err
		}
		scopeAttrsIPC, err := scopeAttrsEnc.encode([]otapAttrRow{
			{ParentID: 0, Key: "scope.kind", Type: otapValStr, Str: "arrow"},
		})
		if err != nil {
			return nil, nil, err
		}
		spanAttrsIPC, err := spanAttrsEnc.encode([]otapAttrRow{
			{ParentID: 0, Key: "http.status_code", Type: otapValInt, Int: 200},
			{ParentID: 0, Key: "authorization", Type: otapValStr, Str: secretBearerFixture()},
			{ParentID: 0, Key: "otap.list", Type: otapValSlice, Ser: cborArr},
			{ParentID: 1, Key: "db.url", Type: otapValStr, Str: secretDsnFixture()},
			{ParentID: 1, Key: attrKeyDynamic, Type: otapValStr, Str: attrValDynamic},
			{ParentID: 1, Key: "otap.map", Type: otapValMap, Ser: cborMap},
		})
		if err != nil {
			return nil, nil, err
		}
		evAttrsIPC, err := evAttrsEnc.encode([]otapAttrRow{
			{ParentID: 0, Key: "cache.tier", Type: otapValStr, Str: "l1"},
			{ParentID: 1, Key: "cache.tier", Type: otapValStr, Str: "l2"},
		})
		if err != nil {
			return nil, nil, err
		}
		lkAttrsIPC, err := lkAttrsEnc.encode([]otapAttrRow{
			{ParentID: 0, Key: "link.reason", Type: otapValStr, Str: "async"},
			{ParentID: 1, Key: "link.reason", Type: otapValStr, Str: "fanout"},
		})
		if err != nil {
			return nil, nil, err
		}

		otapBatches = append(otapBatches, otapBatchArrowRecords{
			BatchID: int64(batchIdx),
			Payloads: []otapArrowPayload{
				{SchemaID: resAttrsEnc.stream.schemaID, Type: otapResourceAttrs, Record: resAttrsIPC},
				{SchemaID: scopeAttrsEnc.stream.schemaID, Type: otapScopeAttrs, Record: scopeAttrsIPC},
				{SchemaID: spanAttrsEnc.stream.schemaID, Type: otapSpanAttrs, Record: spanAttrsIPC},
				{SchemaID: evAttrsEnc.stream.schemaID, Type: otapSpanEventAttrs, Record: evAttrsIPC},
				{SchemaID: lkAttrsEnc.stream.schemaID, Type: otapSpanLinkAttrs, Record: lkAttrsIPC},
				{SchemaID: eventsStream.schemaID, Type: otapSpanEvents, Record: eventsIPC},
				{SchemaID: linksStream.schemaID, Type: otapSpanLinks, Record: linksIPC},
				{SchemaID: spansStream.schemaID, Type: otapSpans, Record: spansIPC},
			},
		})
	}
	return otlpCalls, otapBatches, nil
}

// buildPairedLogsDataset constructs 3 batches of identical logs covering Str/Int/Double/Bool/Bytes/CBOR bodies + secret redaction.
func buildPairedLogsDataset() ([]grpcOtlpCall, []otapBatchArrowRecords, error) {
	alloc := memory.DefaultAllocator
	logsSchema := arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.PrimitiveTypes.Uint16, Nullable: true},
		{Name: "resource", Type: resourceStructType(), Nullable: true},
		{Name: "scope", Type: scopeStructType(), Nullable: true},
		{Name: "schema_url", Type: arrow.BinaryTypes.String, Nullable: true},
		{Name: "time_unix_nano", Type: &arrow.TimestampType{Unit: arrow.Nanosecond}, Nullable: false},
		{Name: "observed_time_unix_nano", Type: &arrow.TimestampType{Unit: arrow.Nanosecond}, Nullable: false},
		{Name: "trace_id", Type: &arrow.FixedSizeBinaryType{ByteWidth: 16}, Nullable: true},
		{Name: "span_id", Type: &arrow.FixedSizeBinaryType{ByteWidth: 8}, Nullable: true},
		{Name: "severity_number", Type: arrow.PrimitiveTypes.Int32, Nullable: true},
		{Name: "severity_text", Type: dictU8StringType(), Nullable: true},
		{Name: "body", Type: anyValueStructType(), Nullable: true},
		{Name: "dropped_attributes_count", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "flags", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "event_name", Type: arrow.BinaryTypes.String, Nullable: true},
	}, nil)

	logsStream := newPersistentIPCStream("logs-v1", logsSchema, true)
	resAttrsEnc := newAttrsRecordEncoder("log-res-attrs-v1", false, true)
	scopeAttrsEnc := newAttrsRecordEncoder("log-scope-attrs-v1", false, true)
	logAttrsEnc := newAttrsRecordEncoder("log-attrs-v1", false, true)
	defer logsStream.close()
	defer resAttrsEnc.close()
	defer scopeAttrsEnc.close()
	defer logAttrsEnc.close()

	sevDict := array.NewDictionaryBuilder(alloc, dictU8StringType()).(*array.BinaryDictionaryBuilder)
	defer sevDict.Release()

	var otlpCalls []grpcOtlpCall
	var otapBatches []otapBatchArrowRecords

	for batchIdx := 1; batchIdx <= 3; batchIdx++ {
		baseTS := int64(1_791_359_770_000_000_000) + int64(batchIdx)*1_000_000_000
		tid := mustHexBytes(fmt.Sprintf("1000000000000000000000000000000%d", batchIdx))
		sid := mustHexBytes(fmt.Sprintf("20000000000000%d1", batchIdx))
		sevLabel := fmt.Sprintf("INFO_%d", batchIdx)
		cborMap := cborEncodeValue([]otapKV{{K: "msg", V: "structured"}, {K: "batch", V: int64(batchIdx)}})

		otlpReq := &collogspb.ExportLogsServiceRequest{
			ResourceLogs: []*logspb.ResourceLogs{
				{
					SchemaUrl: "https://opentelemetry.io/schemas/1.26.0",
					Resource: &resourcepb.Resource{
						Attributes: []*commonpb.KeyValue{
							{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "otap-logger"}}},
						},
					},
					ScopeLogs: []*logspb.ScopeLogs{
						{
							Scope: &commonpb.InstrumentationScope{Name: "otap.log", Version: "1.0.0"},
							LogRecords: []*logspb.LogRecord{
								{
									TimeUnixNano:         uint64(baseTS),
									ObservedTimeUnixNano: uint64(baseTS + 100),
									TraceId:              tid,
									SpanId:               sid,
									SeverityNumber:       logspb.SeverityNumber_SEVERITY_NUMBER_INFO,
									SeverityText:         sevLabel,
									Body:                 &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "token=" + secretBearerFixture()}},
									Flags:                1,
									EventName:            "auth.audit",
									Attributes: []*commonpb.KeyValue{
										{Key: "log.batch", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: int64(batchIdx)}}},
										{Key: "log.ok", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_BoolValue{BoolValue: true}}},
									},
								},
								{
									TimeUnixNano:         uint64(baseTS + 500),
									ObservedTimeUnixNano: uint64(baseTS + 600),
									SeverityNumber:       logspb.SeverityNumber_SEVERITY_NUMBER_WARN,
									SeverityText:         "WARN",
									Body: &commonpb.AnyValue{Value: &commonpb.AnyValue_KvlistValue{KvlistValue: &commonpb.KeyValueList{
										Values: []*commonpb.KeyValue{
											{Key: "msg", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "structured"}}},
											{Key: "batch", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: int64(batchIdx)}}},
										},
									}}},
									Attributes: []*commonpb.KeyValue{
										{Key: "log.ratio", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_DoubleValue{DoubleValue: 0.75}}},
										{Key: "log.raw", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_BytesValue{BytesValue: []byte{0xde, 0xad}}}},
									},
								},
							},
						},
					},
				},
			},
		}
		otlpCalls = append(otlpCalls, grpcOtlpCall{
			Signal: "logs",
			Name:   fmt.Sprintf("otap_logs_batch_%d", batchIdx),
			LogReq: otlpReq,
		})

		idB := array.NewUint16Builder(alloc)
		resB := array.NewStructBuilder(alloc, resourceStructType())
		scB := array.NewStructBuilder(alloc, scopeStructType())
		sUrlB := array.NewStringBuilder(alloc)
		tsB := array.NewTimestampBuilder(alloc, &arrow.TimestampType{Unit: arrow.Nanosecond})
		obsB := array.NewTimestampBuilder(alloc, &arrow.TimestampType{Unit: arrow.Nanosecond})
		tidB := array.NewFixedSizeBinaryBuilder(alloc, &arrow.FixedSizeBinaryType{ByteWidth: 16})
		sidB := array.NewFixedSizeBinaryBuilder(alloc, &arrow.FixedSizeBinaryType{ByteWidth: 8})
		sevNumB := array.NewInt32Builder(alloc)
		bodyB := array.NewStructBuilder(alloc, anyValueStructType())
		dacB := array.NewUint32Builder(alloc)
		flB := array.NewUint32Builder(alloc)
		evNameB := array.NewStringBuilder(alloc)

		// Row 0
		idB.Append(0)
		resB.Append(true)
		resB.FieldBuilder(0).(*array.Uint16Builder).Append(0)
		resB.FieldBuilder(1).(*array.StringBuilder).Append("https://opentelemetry.io/schemas/1.26.0")
		resB.FieldBuilder(2).(*array.Uint32Builder).Append(0)
		scB.Append(true)
		scB.FieldBuilder(0).(*array.Uint16Builder).Append(0)
		scB.FieldBuilder(1).(*array.StringBuilder).Append("otap.log")
		scB.FieldBuilder(2).(*array.StringBuilder).Append("1.0.0")
		scB.FieldBuilder(3).(*array.Uint32Builder).Append(0)
		sUrlB.Append("")
		tsB.Append(arrow.Timestamp(baseTS))
		obsB.Append(arrow.Timestamp(baseTS + 100))
		tidB.Append(tid)
		sidB.Append(sid)
		sevNumB.Append(int32(logspb.SeverityNumber_SEVERITY_NUMBER_INFO))
		if err := sevDict.AppendString(sevLabel); err != nil {
			return nil, nil, err
		}
		bodyB.Append(true)
		bodyB.FieldBuilder(0).(*array.Uint8Builder).Append(otapValStr)
		bodyB.FieldBuilder(1).(*array.StringBuilder).Append("token=" + secretBearerFixture())
		bodyB.FieldBuilder(2).(*array.Int64Builder).AppendNull()
		bodyB.FieldBuilder(3).(*array.Float64Builder).AppendNull()
		bodyB.FieldBuilder(4).(*array.BooleanBuilder).AppendNull()
		bodyB.FieldBuilder(5).(*array.BinaryBuilder).AppendNull()
		bodyB.FieldBuilder(6).(*array.BinaryBuilder).AppendNull()
		dacB.Append(0)
		flB.Append(1)
		evNameB.Append("auth.audit")

		// Row 1
		idB.Append(1)
		resB.Append(true)
		resB.FieldBuilder(0).(*array.Uint16Builder).Append(0)
		resB.FieldBuilder(1).(*array.StringBuilder).Append("https://opentelemetry.io/schemas/1.26.0")
		resB.FieldBuilder(2).(*array.Uint32Builder).Append(0)
		scB.Append(true)
		scB.FieldBuilder(0).(*array.Uint16Builder).Append(0)
		scB.FieldBuilder(1).(*array.StringBuilder).Append("otap.log")
		scB.FieldBuilder(2).(*array.StringBuilder).Append("1.0.0")
		scB.FieldBuilder(3).(*array.Uint32Builder).Append(0)
		sUrlB.Append("")
		tsB.Append(arrow.Timestamp(baseTS + 500))
		obsB.Append(arrow.Timestamp(baseTS + 600))
		tidB.AppendNull()
		sidB.AppendNull()
		sevNumB.Append(int32(logspb.SeverityNumber_SEVERITY_NUMBER_WARN))
		if err := sevDict.AppendString("WARN"); err != nil {
			return nil, nil, err
		}
		bodyB.Append(true)
		bodyB.FieldBuilder(0).(*array.Uint8Builder).Append(otapValMap)
		bodyB.FieldBuilder(1).(*array.StringBuilder).AppendNull()
		bodyB.FieldBuilder(2).(*array.Int64Builder).AppendNull()
		bodyB.FieldBuilder(3).(*array.Float64Builder).AppendNull()
		bodyB.FieldBuilder(4).(*array.BooleanBuilder).AppendNull()
		bodyB.FieldBuilder(5).(*array.BinaryBuilder).AppendNull()
		bodyB.FieldBuilder(6).(*array.BinaryBuilder).Append(cborMap)
		dacB.Append(0)
		flB.Append(0)
		evNameB.Append("")

		cols := []arrow.Array{
			idB.NewArray(), resB.NewArray(), scB.NewArray(), sUrlB.NewArray(),
			tsB.NewArray(), obsB.NewArray(), tidB.NewArray(), sidB.NewArray(),
			sevNumB.NewArray(), sevDict.NewArray(), bodyB.NewArray(), dacB.NewArray(), flB.NewArray(), evNameB.NewArray(),
		}
		rec := array.NewRecord(logsSchema, cols, 2)
		logsIPC, err := logsStream.writeBatch(rec)
		rec.Release()
		for _, c := range cols {
			c.Release()
		}
		idB.Release()
		resB.Release()
		scB.Release()
		sUrlB.Release()
		tsB.Release()
		obsB.Release()
		tidB.Release()
		sidB.Release()
		sevNumB.Release()
		bodyB.Release()
		dacB.Release()
		flB.Release()
		evNameB.Release()
		if err != nil {
			return nil, nil, err
		}

		resIPC, err := resAttrsEnc.encode([]otapAttrRow{
			{ParentID: 0, Key: "service.name", Type: otapValStr, Str: "otap-logger"},
		})
		if err != nil {
			return nil, nil, err
		}
		scIPC, err := scopeAttrsEnc.encode(nil)
		if err != nil {
			return nil, nil, err
		}
		laIPC, err := logAttrsEnc.encode([]otapAttrRow{
			{ParentID: 0, Key: "log.batch", Type: otapValInt, Int: int64(batchIdx)},
			{ParentID: 0, Key: "log.ok", Type: otapValBool, Bool: true},
			{ParentID: 1, Key: "log.ratio", Type: otapValDouble, Double: 0.75},
			{ParentID: 1, Key: "log.raw", Type: otapValBytes, Bytes: []byte{0xde, 0xad}},
		})
		if err != nil {
			return nil, nil, err
		}

		otapBatches = append(otapBatches, otapBatchArrowRecords{
			BatchID: int64(batchIdx),
			Payloads: []otapArrowPayload{
				{SchemaID: resAttrsEnc.stream.schemaID, Type: otapResourceAttrs, Record: resIPC},
				{SchemaID: scopeAttrsEnc.stream.schemaID, Type: otapScopeAttrs, Record: scIPC},
				{SchemaID: logAttrsEnc.stream.schemaID, Type: otapLogAttrs, Record: laIPC},
				{SchemaID: logsStream.schemaID, Type: otapLogs, Record: logsIPC},
			},
		})
	}
	return otlpCalls, otapBatches, nil
}

// buildPairedMetricsDataset constructs 3 batches of identical metrics covering Gauge, Sum,
// Histogram, ExponentialHistogram, Summary, DP attributes, and Exemplars + Exemplar attributes.
func buildPairedMetricsDataset() ([]grpcOtlpCall, []otapBatchArrowRecords, error) {
	alloc := memory.DefaultAllocator
	metricsSchema := arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.PrimitiveTypes.Uint16, Nullable: false},
		{Name: "resource", Type: resourceStructType(), Nullable: true},
		{Name: "scope", Type: scopeStructType(), Nullable: true},
		{Name: "schema_url", Type: arrow.BinaryTypes.String, Nullable: true},
		{Name: "metric_type", Type: arrow.PrimitiveTypes.Uint8, Nullable: false},
		{Name: "name", Type: dictU8StringType(), Nullable: false},
		{Name: "description", Type: arrow.BinaryTypes.String, Nullable: true},
		{Name: "unit", Type: arrow.BinaryTypes.String, Nullable: true},
		{Name: "aggregation_temporality", Type: arrow.PrimitiveTypes.Int32, Nullable: true},
		{Name: "is_monotonic", Type: arrow.FixedWidthTypes.Boolean, Nullable: true},
	}, nil)

	ndpSchema := arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "parent_id", Type: arrow.PrimitiveTypes.Uint16, Nullable: false},
		{Name: "start_time_unix_nano", Type: &arrow.TimestampType{Unit: arrow.Nanosecond}, Nullable: true},
		{Name: "time_unix_nano", Type: &arrow.TimestampType{Unit: arrow.Nanosecond}, Nullable: false},
		{Name: "int_value", Type: arrow.PrimitiveTypes.Int64, Nullable: true},
		{Name: "double_value", Type: arrow.PrimitiveTypes.Float64, Nullable: true},
		{Name: "flags", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
	}, nil)

	hdpSchema := arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "parent_id", Type: arrow.PrimitiveTypes.Uint16, Nullable: false},
		{Name: "start_time_unix_nano", Type: &arrow.TimestampType{Unit: arrow.Nanosecond}, Nullable: true},
		{Name: "time_unix_nano", Type: &arrow.TimestampType{Unit: arrow.Nanosecond}, Nullable: false},
		{Name: "count", Type: arrow.PrimitiveTypes.Uint64, Nullable: false},
		{Name: "sum", Type: arrow.PrimitiveTypes.Float64, Nullable: true},
		{Name: "bucket_counts", Type: arrow.ListOf(arrow.PrimitiveTypes.Uint64), Nullable: false},
		{Name: "explicit_bounds", Type: arrow.ListOf(arrow.PrimitiveTypes.Float64), Nullable: false},
		{Name: "min", Type: arrow.PrimitiveTypes.Float64, Nullable: true},
		{Name: "max", Type: arrow.PrimitiveTypes.Float64, Nullable: true},
		{Name: "flags", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
	}, nil)

	ehdpSchema := arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "parent_id", Type: arrow.PrimitiveTypes.Uint16, Nullable: false},
		{Name: "start_time_unix_nano", Type: &arrow.TimestampType{Unit: arrow.Nanosecond}, Nullable: true},
		{Name: "time_unix_nano", Type: &arrow.TimestampType{Unit: arrow.Nanosecond}, Nullable: false},
		{Name: "count", Type: arrow.PrimitiveTypes.Uint64, Nullable: false},
		{Name: "sum", Type: arrow.PrimitiveTypes.Float64, Nullable: true},
		{Name: "scale", Type: arrow.PrimitiveTypes.Int32, Nullable: false},
		{Name: "zero_count", Type: arrow.PrimitiveTypes.Uint64, Nullable: false},
		{Name: "zero_threshold", Type: arrow.PrimitiveTypes.Float64, Nullable: true},
		{Name: "positive", Type: expBucketsStructType(), Nullable: true},
		{Name: "negative", Type: expBucketsStructType(), Nullable: true},
		{Name: "min", Type: arrow.PrimitiveTypes.Float64, Nullable: true},
		{Name: "max", Type: arrow.PrimitiveTypes.Float64, Nullable: true},
		{Name: "flags", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
	}, nil)

	exSchema := arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.PrimitiveTypes.Uint32, Nullable: true},
		{Name: "parent_id", Type: arrow.PrimitiveTypes.Uint32, Nullable: false},
		{Name: "time_unix_nano", Type: &arrow.TimestampType{Unit: arrow.Nanosecond}, Nullable: false},
		{Name: "int_value", Type: arrow.PrimitiveTypes.Int64, Nullable: true},
		{Name: "double_value", Type: arrow.PrimitiveTypes.Float64, Nullable: true},
		{Name: "trace_id", Type: &arrow.FixedSizeBinaryType{ByteWidth: 16}, Nullable: true},
		{Name: "span_id", Type: &arrow.FixedSizeBinaryType{ByteWidth: 8}, Nullable: true},
	}, nil)

	metricsStream := newPersistentIPCStream("metrics-v1", metricsSchema, true)
	ndpStream := newPersistentIPCStream("ndp-v1", ndpSchema, true)
	hdpStream := newPersistentIPCStream("hdp-v1", hdpSchema, true)
	ehdpStream := newPersistentIPCStream("ehdp-v1", ehdpSchema, true)
	nexStream := newPersistentIPCStream("nex-v1", exSchema, true)
	hexStream := newPersistentIPCStream("hex-v1", exSchema, true)
	ehexStream := newPersistentIPCStream("ehex-v1", exSchema, true)
	resAttrsEnc := newAttrsRecordEncoder("m-res-attrs-v1", false, true)
	ndpAttrsEnc := newAttrsRecordEncoder("m-ndp-attrs-v1", true, true)
	hdpAttrsEnc := newAttrsRecordEncoder("m-hdp-attrs-v1", true, true)
	ehdpAttrsEnc := newAttrsRecordEncoder("m-ehdp-attrs-v1", true, true)
	nexAttrsEnc := newAttrsRecordEncoder("m-nex-attrs-v1", true, true)
	hexAttrsEnc := newAttrsRecordEncoder("m-hex-attrs-v1", true, true)
	ehexAttrsEnc := newAttrsRecordEncoder("m-ehex-attrs-v1", true, true)
	defer metricsStream.close()
	defer ndpStream.close()
	defer hdpStream.close()
	defer ehdpStream.close()
	defer nexStream.close()
	defer hexStream.close()
	defer ehexStream.close()
	defer resAttrsEnc.close()
	defer ndpAttrsEnc.close()
	defer hdpAttrsEnc.close()
	defer ehdpAttrsEnc.close()
	defer nexAttrsEnc.close()
	defer hexAttrsEnc.close()
	defer ehexAttrsEnc.close()

	mNameDict := array.NewDictionaryBuilder(alloc, dictU8StringType()).(*array.BinaryDictionaryBuilder)
	defer mNameDict.Release()

	var otlpCalls []grpcOtlpCall
	var otapBatches []otapBatchArrowRecords

	for batchIdx := 1; batchIdx <= 3; batchIdx++ {
		baseTS := int64(1_791_359_780_000_000_000) + int64(batchIdx)*1_000_000_000
		tid := mustHexBytes(fmt.Sprintf("1000000000000000000000000000000%d", batchIdx))
		sid := mustHexBytes(fmt.Sprintf("20000000000000%d1", batchIdx))
		hSum := 42.5 + float64(batchIdx)
		hMin := 1.0
		hMax := 25.0
		ehSum := 12.25 + float64(batchIdx)
		ehMin := -2.0
		ehMax := 8.0
		gaugeName := fmt.Sprintf("otap.cpu.usage.%d", batchIdx)

		otlpReq := &colmetricspb.ExportMetricsServiceRequest{
			ResourceMetrics: []*metricspb.ResourceMetrics{
				{
					SchemaUrl: "https://opentelemetry.io/schemas/1.26.0",
					Resource: &resourcepb.Resource{
						Attributes: []*commonpb.KeyValue{
							{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "otap-metrics"}}},
						},
					},
					ScopeMetrics: []*metricspb.ScopeMetrics{
						{
							Scope: &commonpb.InstrumentationScope{Name: "otap.meter", Version: "1.0.0"},
							Metrics: []*metricspb.Metric{
								{
									Name:        gaugeName,
									Description: "CPU utilization",
									Unit:        "1",
									Data: &metricspb.Metric_Gauge{
										Gauge: &metricspb.Gauge{
											DataPoints: []*metricspb.NumberDataPoint{
												{
													StartTimeUnixNano: uint64(baseTS - 1000),
													TimeUnixNano:      uint64(baseTS),
													Value:             &metricspb.NumberDataPoint_AsDouble{AsDouble: 0.42 + float64(batchIdx)*0.1},
													Attributes: []*commonpb.KeyValue{
														{Key: "host", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: fmt.Sprintf("n%d", batchIdx)}}},
													},
													Exemplars: []*metricspb.Exemplar{
														{
															TimeUnixNano: uint64(baseTS),
															Value:        &metricspb.Exemplar_AsDouble{AsDouble: 0.42},
															TraceId:      tid,
															SpanId:       sid,
															FilteredAttributes: []*commonpb.KeyValue{
																{Key: "ex.tag", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "gauge"}}},
															},
														},
													},
												},
											},
										},
									},
								},
								{
									Name:        "otap.requests.total",
									Description: "Request counter",
									Unit:        "{req}",
									Data: &metricspb.Metric_Sum{
										Sum: &metricspb.Sum{
											AggregationTemporality: metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE,
											IsMonotonic:            true,
											DataPoints: []*metricspb.NumberDataPoint{
												{
													StartTimeUnixNano: uint64(baseTS - 5000),
													TimeUnixNano:      uint64(baseTS),
													Value:             &metricspb.NumberDataPoint_AsInt{AsInt: int64(100 * batchIdx)},
													Attributes: []*commonpb.KeyValue{
														{Key: "route", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "/checkout"}}},
													},
												},
											},
										},
									},
								},
								{
									Name:        "otap.latency.ms",
									Description: "Latency histogram",
									Unit:        "ms",
									Data: &metricspb.Metric_Histogram{
										Histogram: &metricspb.Histogram{
											AggregationTemporality: metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE,
											DataPoints: []*metricspb.HistogramDataPoint{
												{
													StartTimeUnixNano: uint64(baseTS - 5000),
													TimeUnixNano:      uint64(baseTS),
													Count:             5,
													Sum:               &hSum,
													BucketCounts:      []uint64{1, 2, 2},
													ExplicitBounds:    []float64{5.0, 20.0},
													Min:               &hMin,
													Max:               &hMax,
													Attributes: []*commonpb.KeyValue{
														{Key: "hist.env", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "prod"}}},
													},
													Exemplars: []*metricspb.Exemplar{
														{
															TimeUnixNano: uint64(baseTS),
															Value:        &metricspb.Exemplar_AsDouble{AsDouble: 12.5},
															TraceId:      tid,
															SpanId:       sid,
															FilteredAttributes: []*commonpb.KeyValue{
																{Key: "ex.tag", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "hist"}}},
															},
														},
													},
												},
											},
										},
									},
								},
								{
									Name:        "otap.exp.latency",
									Description: "Exp histogram",
									Unit:        "ms",
									Data: &metricspb.Metric_ExponentialHistogram{
										ExponentialHistogram: &metricspb.ExponentialHistogram{
											AggregationTemporality: metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA,
											DataPoints: []*metricspb.ExponentialHistogramDataPoint{
												{
													StartTimeUnixNano: uint64(baseTS - 5000),
													TimeUnixNano:      uint64(baseTS),
													Count:             6,
													Sum:               &ehSum,
													Scale:             2,
													ZeroCount:         1,
													ZeroThreshold:     0.001,
													Positive:          &metricspb.ExponentialHistogramDataPoint_Buckets{Offset: 1, BucketCounts: []uint64{2, 1}},
													Negative:          &metricspb.ExponentialHistogramDataPoint_Buckets{Offset: 0, BucketCounts: []uint64{2}},
													Min:               &ehMin,
													Max:               &ehMax,
													Attributes: []*commonpb.KeyValue{
														{Key: "exp.env", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "prod"}}},
													},
													Exemplars: []*metricspb.Exemplar{
														{
															TimeUnixNano: uint64(baseTS),
															Value:        &metricspb.Exemplar_AsInt{AsInt: 9},
															TraceId:      tid,
															SpanId:       sid,
															FilteredAttributes: []*commonpb.KeyValue{
																{Key: "ex.tag", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "exp"}}},
															},
														},
													},
												},
											},
										},
									},
								},
								{
									Name:        "otap.legacy.summary",
									Description: "Unsupported summary parity check",
									Unit:        "ms",
									Data: &metricspb.Metric_Summary{
										Summary: &metricspb.Summary{},
									},
								},
							},
						},
					},
				},
			},
		}
		otlpCalls = append(otlpCalls, grpcOtlpCall{
			Signal: "metrics",
			Name:   fmt.Sprintf("otap_metrics_batch_%d", batchIdx),
			MetReq: otlpReq,
		})

		// --- Build UNIVARIATE_METRICS (5 rows: metric ids 0..4 via delta 0,1,1,1,1) ---
		mIdB := array.NewUint16Builder(alloc)
		mResB := array.NewStructBuilder(alloc, resourceStructType())
		mScB := array.NewStructBuilder(alloc, scopeStructType())
		mUrlB := array.NewStringBuilder(alloc)
		mTypB := array.NewUint8Builder(alloc)
		mDescB := array.NewStringBuilder(alloc)
		mUnitB := array.NewStringBuilder(alloc)
		mTempB := array.NewInt32Builder(alloc)
		mMonoB := array.NewBooleanBuilder(alloc)

		type mRowSpec struct {
			idDelta uint16
			typ     uint8
			name    string
			desc    string
			unit    string
			temp    int32
			mono    bool
		}
		mSpecs := []mRowSpec{
			{0, otapMetricGauge, gaugeName, "CPU utilization", "1", 0, false},
			{1, otapMetricSum, "otap.requests.total", "Request counter", "{req}", int32(metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE), true},
			{1, otapMetricHistogram, "otap.latency.ms", "Latency histogram", "ms", int32(metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE), false},
			{1, otapMetricExpHistogram, "otap.exp.latency", "Exp histogram", "ms", int32(metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA), false},
			{1, otapMetricSummary, "otap.legacy.summary", "Unsupported summary parity check", "ms", 0, false},
		}
		for _, ms := range mSpecs {
			mIdB.Append(ms.idDelta)
			mResB.Append(true)
			mResB.FieldBuilder(0).(*array.Uint16Builder).Append(0)
			mResB.FieldBuilder(1).(*array.StringBuilder).Append("https://opentelemetry.io/schemas/1.26.0")
			mResB.FieldBuilder(2).(*array.Uint32Builder).Append(0)
			mScB.Append(true)
			mScB.FieldBuilder(0).(*array.Uint16Builder).Append(0)
			mScB.FieldBuilder(1).(*array.StringBuilder).Append("otap.meter")
			mScB.FieldBuilder(2).(*array.StringBuilder).Append("1.0.0")
			mScB.FieldBuilder(3).(*array.Uint32Builder).Append(0)
			mUrlB.Append("")
			mTypB.Append(ms.typ)
			if err := mNameDict.AppendString(ms.name); err != nil {
				return nil, nil, err
			}
			mDescB.Append(ms.desc)
			mUnitB.Append(ms.unit)
			mTempB.Append(ms.temp)
			mMonoB.Append(ms.mono)
		}
		mCols := []arrow.Array{
			mIdB.NewArray(), mResB.NewArray(), mScB.NewArray(), mUrlB.NewArray(),
			mTypB.NewArray(), mNameDict.NewArray(), mDescB.NewArray(), mUnitB.NewArray(), mTempB.NewArray(), mMonoB.NewArray(),
		}
		mRec := array.NewRecord(metricsSchema, mCols, int64(len(mSpecs)))
		metricsIPC, err := metricsStream.writeBatch(mRec)
		mRec.Release()
		for _, c := range mCols {
			c.Release()
		}
		mIdB.Release()
		mResB.Release()
		mScB.Release()
		mUrlB.Release()
		mTypB.Release()
		mDescB.Release()
		mUnitB.Release()
		mTempB.Release()
		mMonoB.Release()
		if err != nil {
			return nil, nil, err
		}

		// NUMBER_DATA_POINTS (dp 0 -> metric 0 gauge double; dp 1 -> metric 1 sum int)
		nIdB := array.NewUint32Builder(alloc)
		nPidB := array.NewUint16Builder(alloc)
		nStB := array.NewTimestampBuilder(alloc, &arrow.TimestampType{Unit: arrow.Nanosecond})
		nTsB := array.NewTimestampBuilder(alloc, &arrow.TimestampType{Unit: arrow.Nanosecond})
		nIntB := array.NewInt64Builder(alloc)
		nDblB := array.NewFloat64Builder(alloc)
		nFlB := array.NewUint32Builder(alloc)
		nIdB.Append(0)
		nPidB.Append(0)
		nStB.Append(arrow.Timestamp(baseTS - 1000))
		nTsB.Append(arrow.Timestamp(baseTS))
		nIntB.AppendNull()
		nDblB.Append(0.42 + float64(batchIdx)*0.1)
		nFlB.Append(0)
		nIdB.Append(1)  // dp_id delta +1 -> 1
		nPidB.Append(1) // parent_id delta +1 -> metric 1
		nStB.Append(arrow.Timestamp(baseTS - 5000))
		nTsB.Append(arrow.Timestamp(baseTS))
		nIntB.Append(int64(100 * batchIdx))
		nDblB.AppendNull()
		nFlB.Append(0)
		nCols := []arrow.Array{nIdB.NewArray(), nPidB.NewArray(), nStB.NewArray(), nTsB.NewArray(), nIntB.NewArray(), nDblB.NewArray(), nFlB.NewArray()}
		nRec := array.NewRecord(ndpSchema, nCols, 2)
		ndpIPC, err := ndpStream.writeBatch(nRec)
		nRec.Release()
		for _, c := range nCols {
			c.Release()
		}
		nIdB.Release()
		nPidB.Release()
		nStB.Release()
		nTsB.Release()
		nIntB.Release()
		nDblB.Release()
		nFlB.Release()
		if err != nil {
			return nil, nil, err
		}

		// HISTOGRAM_DATA_POINTS (dp 0 -> metric 2)
		hIdB := array.NewUint32Builder(alloc)
		hPidB := array.NewUint16Builder(alloc)
		hStB := array.NewTimestampBuilder(alloc, &arrow.TimestampType{Unit: arrow.Nanosecond})
		hTsB := array.NewTimestampBuilder(alloc, &arrow.TimestampType{Unit: arrow.Nanosecond})
		hCntB := array.NewUint64Builder(alloc)
		hSumB := array.NewFloat64Builder(alloc)
		hBcB := array.NewListBuilder(alloc, arrow.PrimitiveTypes.Uint64)
		hEbB := array.NewListBuilder(alloc, arrow.PrimitiveTypes.Float64)
		hMinB := array.NewFloat64Builder(alloc)
		hMaxB := array.NewFloat64Builder(alloc)
		hFlB := array.NewUint32Builder(alloc)
		hIdB.Append(0)
		hPidB.Append(2)
		hStB.Append(arrow.Timestamp(baseTS - 5000))
		hTsB.Append(arrow.Timestamp(baseTS))
		hCntB.Append(5)
		hSumB.Append(hSum)
		hBcB.Append(true)
		hBcB.ValueBuilder().(*array.Uint64Builder).AppendValues([]uint64{1, 2, 2}, nil)
		hEbB.Append(true)
		hEbB.ValueBuilder().(*array.Float64Builder).AppendValues([]float64{5.0, 20.0}, nil)
		hMinB.Append(hMin)
		hMaxB.Append(hMax)
		hFlB.Append(0)
		hCols := []arrow.Array{hIdB.NewArray(), hPidB.NewArray(), hStB.NewArray(), hTsB.NewArray(), hCntB.NewArray(), hSumB.NewArray(), hBcB.NewArray(), hEbB.NewArray(), hMinB.NewArray(), hMaxB.NewArray(), hFlB.NewArray()}
		hRec := array.NewRecord(hdpSchema, hCols, 1)
		hdpIPC, err := hdpStream.writeBatch(hRec)
		hRec.Release()
		for _, c := range hCols {
			c.Release()
		}
		hIdB.Release()
		hPidB.Release()
		hStB.Release()
		hTsB.Release()
		hCntB.Release()
		hSumB.Release()
		hBcB.Release()
		hEbB.Release()
		hMinB.Release()
		hMaxB.Release()
		hFlB.Release()
		if err != nil {
			return nil, nil, err
		}

		// EXP_HISTOGRAM_DATA_POINTS (dp 0 -> metric 3)
		eIdB := array.NewUint32Builder(alloc)
		ePidB := array.NewUint16Builder(alloc)
		eStB := array.NewTimestampBuilder(alloc, &arrow.TimestampType{Unit: arrow.Nanosecond})
		eTsB := array.NewTimestampBuilder(alloc, &arrow.TimestampType{Unit: arrow.Nanosecond})
		eCntB := array.NewUint64Builder(alloc)
		eSumB := array.NewFloat64Builder(alloc)
		eScB := array.NewInt32Builder(alloc)
		eZcB := array.NewUint64Builder(alloc)
		eZtB := array.NewFloat64Builder(alloc)
		ePosB := array.NewStructBuilder(alloc, expBucketsStructType())
		eNegB := array.NewStructBuilder(alloc, expBucketsStructType())
		eMinB := array.NewFloat64Builder(alloc)
		eMaxB := array.NewFloat64Builder(alloc)
		eFlB := array.NewUint32Builder(alloc)
		eIdB.Append(0)
		ePidB.Append(3)
		eStB.Append(arrow.Timestamp(baseTS - 5000))
		eTsB.Append(arrow.Timestamp(baseTS))
		eCntB.Append(6)
		eSumB.Append(ehSum)
		eScB.Append(2)
		eZcB.Append(1)
		eZtB.Append(0.001)
		ePosB.Append(true)
		ePosB.FieldBuilder(0).(*array.Int32Builder).Append(1)
		ePosList := ePosB.FieldBuilder(1).(*array.ListBuilder)
		ePosList.Append(true)
		ePosList.ValueBuilder().(*array.Uint64Builder).AppendValues([]uint64{2, 1}, nil)
		eNegB.Append(true)
		eNegB.FieldBuilder(0).(*array.Int32Builder).Append(0)
		eNegList := eNegB.FieldBuilder(1).(*array.ListBuilder)
		eNegList.Append(true)
		eNegList.ValueBuilder().(*array.Uint64Builder).AppendValues([]uint64{2}, nil)
		eMinB.Append(ehMin)
		eMaxB.Append(ehMax)
		eFlB.Append(0)
		eCols := []arrow.Array{eIdB.NewArray(), ePidB.NewArray(), eStB.NewArray(), eTsB.NewArray(), eCntB.NewArray(), eSumB.NewArray(), eScB.NewArray(), eZcB.NewArray(), eZtB.NewArray(), ePosB.NewArray(), eNegB.NewArray(), eMinB.NewArray(), eMaxB.NewArray(), eFlB.NewArray()}
		eRec := array.NewRecord(ehdpSchema, eCols, 1)
		ehdpIPC, err := ehdpStream.writeBatch(eRec)
		eRec.Release()
		for _, c := range eCols {
			c.Release()
		}
		eIdB.Release()
		ePidB.Release()
		eStB.Release()
		eTsB.Release()
		eCntB.Release()
		eSumB.Release()
		eScB.Release()
		eZcB.Release()
		eZtB.Release()
		ePosB.Release()
		eNegB.Release()
		eMinB.Release()
		eMaxB.Release()
		eFlB.Release()
		if err != nil {
			return nil, nil, err
		}

		// Exemplar helper
		buildSingleEx := func(stream *persistentIPCStream, isInt bool, iv int64, dv float64) ([]byte, error) {
			xId := array.NewUint32Builder(alloc)
			xPid := array.NewUint32Builder(alloc)
			xTs := array.NewTimestampBuilder(alloc, &arrow.TimestampType{Unit: arrow.Nanosecond})
			xIv := array.NewInt64Builder(alloc)
			xDv := array.NewFloat64Builder(alloc)
			xTid := array.NewFixedSizeBinaryBuilder(alloc, &arrow.FixedSizeBinaryType{ByteWidth: 16})
			xSid := array.NewFixedSizeBinaryBuilder(alloc, &arrow.FixedSizeBinaryType{ByteWidth: 8})
			xId.Append(0)
			xPid.Append(0)
			xTs.Append(arrow.Timestamp(baseTS))
			if isInt {
				xIv.Append(iv)
				xDv.AppendNull()
			} else {
				xIv.AppendNull()
				xDv.Append(dv)
			}
			xTid.Append(tid)
			xSid.Append(sid)
			xCols := []arrow.Array{xId.NewArray(), xPid.NewArray(), xTs.NewArray(), xIv.NewArray(), xDv.NewArray(), xTid.NewArray(), xSid.NewArray()}
			xRec := array.NewRecord(exSchema, xCols, 1)
			b, err := stream.writeBatch(xRec)
			xRec.Release()
			for _, c := range xCols {
				c.Release()
			}
			xId.Release()
			xPid.Release()
			xTs.Release()
			xIv.Release()
			xDv.Release()
			xTid.Release()
			xSid.Release()
			return b, err
		}
		nexIPC, err := buildSingleEx(nexStream, false, 0, 0.42)
		if err != nil {
			return nil, nil, err
		}
		hexIPC, err := buildSingleEx(hexStream, false, 0, 12.5)
		if err != nil {
			return nil, nil, err
		}
		ehexIPC, err := buildSingleEx(ehexStream, true, 9, 0)
		if err != nil {
			return nil, nil, err
		}

		resIPC, err := resAttrsEnc.encode([]otapAttrRow{{ParentID: 0, Key: "service.name", Type: otapValStr, Str: "otap-metrics"}})
		if err != nil {
			return nil, nil, err
		}
		ndpAIPC, err := ndpAttrsEnc.encode([]otapAttrRow{
			{ParentID: 0, Key: "host", Type: otapValStr, Str: fmt.Sprintf("n%d", batchIdx)},
			{ParentID: 1, Key: "route", Type: otapValStr, Str: "/checkout"},
		})
		if err != nil {
			return nil, nil, err
		}
		hdpAIPC, err := hdpAttrsEnc.encode([]otapAttrRow{{ParentID: 0, Key: "hist.env", Type: otapValStr, Str: "prod"}})
		if err != nil {
			return nil, nil, err
		}
		ehdpAIPC, err := ehdpAttrsEnc.encode([]otapAttrRow{{ParentID: 0, Key: "exp.env", Type: otapValStr, Str: "prod"}})
		if err != nil {
			return nil, nil, err
		}
		nexAIPC, err := nexAttrsEnc.encode([]otapAttrRow{{ParentID: 0, Key: "ex.tag", Type: otapValStr, Str: "gauge"}})
		if err != nil {
			return nil, nil, err
		}
		hexAIPC, err := hexAttrsEnc.encode([]otapAttrRow{{ParentID: 0, Key: "ex.tag", Type: otapValStr, Str: "hist"}})
		if err != nil {
			return nil, nil, err
		}
		ehexAIPC, err := ehexAttrsEnc.encode([]otapAttrRow{{ParentID: 0, Key: "ex.tag", Type: otapValStr, Str: "exp"}})
		if err != nil {
			return nil, nil, err
		}

		otapBatches = append(otapBatches, otapBatchArrowRecords{
			BatchID: int64(batchIdx),
			Payloads: []otapArrowPayload{
				{SchemaID: resAttrsEnc.stream.schemaID, Type: otapResourceAttrs, Record: resIPC},
				{SchemaID: ndpAttrsEnc.stream.schemaID, Type: otapNumberDpAttrs, Record: ndpAIPC},
				{SchemaID: hdpAttrsEnc.stream.schemaID, Type: otapHistogramDpAttrs, Record: hdpAIPC},
				{SchemaID: ehdpAttrsEnc.stream.schemaID, Type: otapExpHistogramDpAttrs, Record: ehdpAIPC},
				{SchemaID: nexAttrsEnc.stream.schemaID, Type: otapNumberDpExemplarAttrs, Record: nexAIPC},
				{SchemaID: hexAttrsEnc.stream.schemaID, Type: otapHistogramDpExemplarAttrs, Record: hexAIPC},
				{SchemaID: ehexAttrsEnc.stream.schemaID, Type: otapExpHistogramDpExAttrs, Record: ehexAIPC},
				{SchemaID: nexStream.schemaID, Type: otapNumberDpExemplars, Record: nexIPC},
				{SchemaID: hexStream.schemaID, Type: otapHistogramDpExemplars, Record: hexIPC},
				{SchemaID: ehexStream.schemaID, Type: otapExpHistogramDpExemplars, Record: ehexIPC},
				{SchemaID: ndpStream.schemaID, Type: otapNumberDataPoints, Record: ndpIPC},
				{SchemaID: hdpStream.schemaID, Type: otapHistogramDataPoints, Record: hdpIPC},
				{SchemaID: ehdpStream.schemaID, Type: otapExpHistogramDataPoints, Record: ehdpIPC},
				{SchemaID: metricsStream.schemaID, Type: otapUnivariateMetrics, Record: metricsIPC},
			},
		})
	}
	return otlpCalls, otapBatches, nil
}

func TestOracleOtapDifferential(t *testing.T) {
	ensureGrpcZstdRegistered()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	repoRoot, err := findRepoRoot()
	if err != nil {
		t.Fatalf("find repo root: %v", err)
	}
	goBin, bloodBin, err := resolveBinaries(repoRoot)
	if err != nil {
		t.Fatalf("resolve binaries: %v", err)
	}
	ddlDir := filepath.Join(repoRoot, "desktopexporter", "internal", "store", "queries", "ddl")
	outRoot := filepath.Join(repoRoot, "blood", "oracle", "out", "otap-differential")
	if err := os.MkdirAll(outRoot, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outRoot, err)
	}

	traceOtlp, traceOtap, err := buildPairedTraceDataset()
	if err != nil {
		t.Fatalf("buildPairedTraceDataset: %v", err)
	}
	assertOtapWireSchemaReuseAndDeltaDicts(t, traceOtap)
	logOtlp, logOtap, err := buildPairedLogsDataset()
	if err != nil {
		t.Fatalf("buildPairedLogsDataset: %v", err)
	}
	metOtlp, metOtap, err := buildPairedMetricsDataset()
	if err != nil {
		t.Fatalf("buildPairedMetricsDataset: %v", err)
	}

	var allOtlp []grpcOtlpCall
	allOtlp = append(allOtlp, traceOtlp...)
	allOtlp = append(allOtlp, logOtlp...)
	allOtlp = append(allOtlp, metOtlp...)

	otlpDB := filepath.Join(outRoot, "reference_otlp_grpc.duckdb")
	otapDB := filepath.Join(outRoot, "actual_otap_grpc.duckdb")

	// 1. Ingest reference telemetry via unary OTLP/gRPC into Blood.
	if err := runBloodGrpcIngest(ctx, bloodBin, otlpDB, ddlDir, allOtlp, 1); err != nil {
		t.Fatalf("reference Blood OTLP/gRPC ingest failed: %v", err)
	}

	// 2. Ingest exact same telemetry via bidirectional OTAP/gRPC (zstd + gzip + identity, schema reuse + delta dicts) into Blood.
	removeDBFiles(otapDB)
	cmd := exec.CommandContext(ctx, bloodBin,
		"--db", otapDB,
		"--listen", "127.0.0.1:0",
		"--grpc-listen", "127.0.0.1:0",
		"--ddl-dir", ddlDir,
		"--profile",
	)
	httpURL, grpcAddr, cleanup, err := startBloodProcessWithGrpc(cmd)
	if err != nil {
		t.Fatalf("start blood for OTAP: %v", err)
	}
	if err := waitForHTTP(ctx, httpURL+"/healthz", 15*time.Second); err != nil {
		cleanup()
		t.Fatalf("blood healthz failed: %v", err)
	}
	conn, err := grpc.NewClient(grpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		cleanup()
		t.Fatalf("grpc dial OTAP: %v", err)
	}
	if err := streamOtapBatches(ctx, conn, otapPathTracesExp, "zstd", traceOtap); err != nil {
		_ = conn.Close()
		cleanup()
		t.Fatalf("OTAP Traces stream failed: %v", err)
	}
	if err := streamOtapBatches(ctx, conn, otapPathLogsExp, gzip.Name, logOtap); err != nil {
		_ = conn.Close()
		cleanup()
		t.Fatalf("OTAP Logs stream failed: %v", err)
	}
	if err := streamOtapBatches(ctx, conn, otapPathMetrics, "", metOtap); err != nil {
		_ = conn.Close()
		cleanup()
		t.Fatalf("OTAP Metrics stream failed: %v", err)
	}
	_ = conn.Close()
	cleanup()

	// 3. Compare DuckDB tables + CLI output row-for-row against OTLP/gRPC reference DB!
	catalogChecks := checkBloodPureCatalog(ctx, otapDB)

	otlpSrv, err := startViewerServer(ctx, goBin, otlpDB)
	if err != nil {
		t.Fatalf("open reference OTLP db: %v", err)
	}
	defer otlpSrv.stop()

	otapSrv, err := startViewerServer(ctx, goBin, otapDB)
	if err != nil {
		t.Fatalf("open actual OTAP db: %v", err)
	}
	defer otapSrv.stop()

	dbChecks, err := compareDatabases(ctx, otlpSrv, otapSrv)
	if err != nil {
		t.Fatalf("compareDatabases failed: %v", err)
	}
	cliChecks, err := compareCLICommands(ctx, otlpSrv, otapSrv)
	if err != nil {
		t.Fatalf("compareCLICommands failed: %v", err)
	}

	allChecks := append(append(catalogChecks, dbChecks...), cliChecks...)
	for _, chk := range allChecks {
		if chk.Pass {
			t.Logf("[PASS] %s (otlp=%d, otap=%d)", chk.Name, chk.GoRows, chk.BlRows)
		} else {
			t.Errorf("[FAIL] %s: %s", chk.Name, chk.Detail)
		}
	}

	// 4. Verify secret redaction in OTAP DuckDB: raw secrets absent, masked `****` present!
	for _, secret := range []string{"otap_live_secret_token_987654321", "otap_db_secret_pw"} {
		res, err := otapSrv.querySQL(ctx, fmt.Sprintf(`select count(*)::varchar from spans where attributes::varchar like '%%%s%%'`, secret), 10)
		if err != nil || len(res.Rows) != 1 || fmt.Sprint(res.Rows[0][0]) != "0" {
			t.Fatalf("unredacted secret %q leaked into OTAP spans table: rows=%v err=%v", secret, res.Rows, err)
		}
		lres, err := otapSrv.querySQL(ctx, fmt.Sprintf(`select count(*)::varchar from logs where body::varchar like '%%%s%%'`, secret), 10)
		if err != nil || len(lres.Rows) != 1 || fmt.Sprint(lres.Rows[0][0]) != "0" {
			t.Fatalf("unredacted secret %q leaked into OTAP logs table: rows=%v err=%v", secret, lres.Rows, err)
		}
	}
	redCheck, err := otapSrv.querySQL(ctx, `select count(*)::varchar from spans where attributes::varchar like '%****%'`, 10)
	if err != nil || len(redCheck.Rows) != 1 || strings.TrimSpace(fmt.Sprint(redCheck.Rows[0][0])) != "6" {
		t.Fatalf("expected all 6 OTAP spans to contain redacted **** mask, got rows=%v err=%v", redCheck.Rows, err)
	}
}

// inspectArrowIpcMessages walks an Arrow IPC stream byte slice directly, verifying
// FlatBuffers Message framing and returning the Schema count plus the exact
// DictionaryBatch.isDelta flags encoded in each DictionaryBatch FlatBuffers header.
func inspectArrowIpcMessages(rec []byte) (schemas int, dictIsDeltas []bool, err error) {
	readU16 := func(off int) (uint16, error) {
		if off < 0 || off+2 > len(rec) {
			return 0, fmt.Errorf("truncated u16 at %d", off)
		}
		return binary.LittleEndian.Uint16(rec[off : off+2]), nil
	}
	readU32 := func(off int) (uint32, error) {
		if off < 0 || off+4 > len(rec) {
			return 0, fmt.Errorf("truncated u32 at %d", off)
		}
		return binary.LittleEndian.Uint32(rec[off : off+4]), nil
	}
	readI32 := func(off int) (int32, error) {
		u, e := readU32(off)
		return int32(u), e
	}
	readI64 := func(off int) (int64, error) {
		if off < 0 || off+8 > len(rec) {
			return 0, fmt.Errorf("truncated i64 at %d", off)
		}
		return int64(binary.LittleEndian.Uint64(rec[off : off+8])), nil
	}
	fbSlot := func(meta []byte, tablePos int, vtableSlot int) (int, bool, error) {
		if tablePos < 0 || tablePos+4 > len(meta) {
			return 0, false, fmt.Errorf("table out of bounds at %d", tablePos)
		}
		vtRel := int32(binary.LittleEndian.Uint32(meta[tablePos : tablePos+4]))
		vtPos := tablePos - int(vtRel)
		if vtPos < 0 || vtPos+4 > len(meta) {
			return 0, false, fmt.Errorf("vtable out of bounds at %d", vtPos)
		}
		vtSize := int(binary.LittleEndian.Uint16(meta[vtPos : vtPos+2]))
		if vtableSlot+2 > vtSize {
			return 0, false, nil
		}
		if vtPos+vtableSlot+2 > len(meta) {
			return 0, false, fmt.Errorf("vtable slot %d out of bounds", vtableSlot)
		}
		off := int(binary.LittleEndian.Uint16(meta[vtPos+vtableSlot : vtPos+vtableSlot+2]))
		if off == 0 {
			return 0, false, nil
		}
		return tablePos + off, true, nil
	}

	pos := 0
	for pos+4 <= len(rec) {
		tag, e := readU32(pos)
		if e != nil {
			return 0, nil, e
		}
		pos += 4
		metaLen := tag
		if tag == 0xFFFFFFFF {
			metaLen, e = readU32(pos)
			if e != nil {
				return 0, nil, e
			}
			pos += 4
		}
		if metaLen == 0 {
			break
		}
		if pos+int(metaLen) > len(rec) {
			return 0, nil, fmt.Errorf("metadata length %d exceeds record len %d", metaLen, len(rec))
		}
		meta := rec[pos : pos+int(metaLen)]
		pos += int(metaLen)
		if len(meta) < 4 {
			return 0, nil, fmt.Errorf("short flatbuffers message")
		}
		root := int(binary.LittleEndian.Uint32(meta[0:4]))
		// Arrow Message table vtable slots: 4=version, 6=header_type, 8=header, 10=bodyLength.
		htPos, hasHT, e := fbSlot(meta, root, 6)
		if e != nil {
			return 0, nil, e
		}
		var headerType byte
		if hasHT {
			if htPos >= len(meta) {
				return 0, nil, fmt.Errorf("header_type out of bounds")
			}
			headerType = meta[htPos]
		}
		bodyLen := int64(0)
		blPos, hasBL, e := fbSlot(meta, root, 10)
		if e != nil {
			return 0, nil, e
		}
		if hasBL {
			if blPos+8 > len(meta) {
				return 0, nil, fmt.Errorf("bodyLength out of bounds")
			}
			bodyLen = int64(binary.LittleEndian.Uint64(meta[blPos : blPos+8]))
		}
		if bodyLen < 0 || pos+int(bodyLen) > len(rec) {
			return 0, nil, fmt.Errorf("invalid bodyLength %d", bodyLen)
		}
		switch headerType {
		case 1: // Schema
			schemas++
		case 2: // DictionaryBatch
			hdrPos, hasHdr, e := fbSlot(meta, root, 8)
			if e != nil || !hasHdr || hdrPos+4 > len(meta) {
				return 0, nil, fmt.Errorf("missing DictionaryBatch header table: %v", e)
			}
			dictPos := hdrPos + int(binary.LittleEndian.Uint32(meta[hdrPos:hdrPos+4]))
			// Arrow DictionaryBatch vtable slots: 4=id, 6=data, 8=isDelta.
			deltaPos, hasDelta, e := fbSlot(meta, dictPos, 8)
			if e != nil {
				return 0, nil, e
			}
			isDelta := false
			if hasDelta {
				if deltaPos >= len(meta) {
					return 0, nil, fmt.Errorf("isDelta out of bounds")
				}
				isDelta = meta[deltaPos] != 0
			}
			dictIsDeltas = append(dictIsDeltas, isDelta)
		}
		pos += int(bodyLen)
		_ = readU16
		_ = readI32
		_ = readI64
	}
	return schemas, dictIsDeltas, nil
}

// assertOtapWireSchemaReuseAndDeltaDicts verifies via arrow-go's MessageReader and direct
// FlatBuffers header inspection that batch 1 emits Schema + initial (isDelta == false)
// DictionaryBatches, while batches 2 and 3 omit Schema (reusing per-schema_id state)
// and emit real `isDelta == true` DictionaryBatches on the wire.
func assertOtapWireSchemaReuseAndDeltaDicts(t *testing.T, batches []otapBatchArrowRecords) {
	t.Helper()
	if len(batches) != 3 {
		t.Fatalf("expected 3 trace batches, got %d", len(batches))
	}
	initialDictCount := 0
	deltaDictCount := 0
	for bi, b := range batches {
		schemasInBatch := 0
		for _, p := range b.Payloads {
			if p.Type != otapSpans && p.Type != otapSpanAttrs {
				continue
			}
			mr := ipc.NewMessageReader(bytes.NewReader(p.Record))
			mrSchemas := 0
			mrDicts := 0
			for {
				msg, err := mr.Message()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatalf("batch %d payload %d ipc.MessageReader: %v", b.BatchID, p.Type, err)
				}
				switch msg.Type() {
				case ipc.MessageSchema:
					mrSchemas++
				case ipc.MessageDictionaryBatch:
					mrDicts++
				}
				msg.Release()
			}
			mr.Release()

			fbSchemas, fbDictDeltas, err := inspectArrowIpcMessages(p.Record)
			if err != nil {
				t.Fatalf("batch %d payload %d inspectArrowIpcMessages: %v", b.BatchID, p.Type, err)
			}
			if fbSchemas != mrSchemas || len(fbDictDeltas) != mrDicts {
				t.Fatalf("batch %d payload %d message count mismatch: fb=(%d,%d) mr=(%d,%d)",
					b.BatchID, p.Type, fbSchemas, len(fbDictDeltas), mrSchemas, mrDicts)
			}
			schemasInBatch += fbSchemas
			for _, isDelta := range fbDictDeltas {
				if bi == 0 {
					if isDelta {
						t.Fatalf("batch %d payload %d expected initial DictionaryBatch (isDelta=false), got isDelta=true", b.BatchID, p.Type)
					}
					initialDictCount++
				} else {
					if !isDelta {
						t.Fatalf("batch %d payload %d expected delta DictionaryBatch (isDelta=true), got isDelta=false", b.BatchID, p.Type)
					}
					deltaDictCount++
				}
			}
		}
		if bi == 0 && schemasInBatch != 2 {
			t.Fatalf("batch 1 expected 2 Schema messages (SPANS + SPAN_ATTRS), got %d", schemasInBatch)
		}
		if bi > 0 && schemasInBatch != 0 {
			t.Fatalf("batch %d must reuse schemas (expected 0 Schema messages, got %d)", b.BatchID, schemasInBatch)
		}
	}
	if initialDictCount < 2 {
		t.Fatalf("expected >= 2 initial (isDelta=false) DictionaryBatches on batch 1, got %d", initialDictCount)
	}
	if deltaDictCount < 2 {
		t.Fatalf("expected >= 2 delta (isDelta=true) DictionaryBatches on batches 2..3, got %d", deltaDictCount)
	}
	t.Logf("[PASS] verified Arrow IPC schema reuse (0 Schema msgs on batches 2..3), %d initial (isDelta=false) and %d delta (isDelta=true) DictionaryBatches on wire", initialDictCount, deltaDictCount)
}
