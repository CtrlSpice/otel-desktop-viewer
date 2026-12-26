package nested

import (
	"context"
	"crypto/sha256"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/google/uuid"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
)

const pointFlushBatchSize = 16384

var ErrUnsupportedMetricType = errors.New("unsupported metric type")

func stableID(parts ...string) duckdb.UUID {
	h := sha256.New()
	var length [8]byte
	for _, p := range parts {
		binary.LittleEndian.PutUint64(length[:], uint64(len(p)))
		h.Write(length[:])
		h.Write([]byte(p))
	}
	var id duckdb.UUID
	copy(id[:], h.Sum(nil))
	return id
}

func MetricIdentity(m pmetric.Metric, r, s map[string]any) (duckdb.UUID, int32, bool) {
	var temporality int32
	var monotonic bool
	switch m.Type() {
	case pmetric.MetricTypeSum:
		temporality = int32(m.Sum().AggregationTemporality())
		monotonic = m.Sum().IsMonotonic()
	case pmetric.MetricTypeHistogram:
		temporality = int32(m.Histogram().AggregationTemporality())
	case pmetric.MetricTypeExponentialHistogram:
		temporality = int32(m.ExponentialHistogram().AggregationTemporality())
	}
	id := stableID(ingest.FormatUUID(r["payload_id"].(duckdb.UUID)), ingest.FormatUUID(s["id"].(duckdb.UUID)), m.Name(), m.Unit(), m.Type().String(), strconv.FormatInt(int64(temporality), 10), strconv.FormatBool(monotonic))
	return id, temporality, monotonic
}

func IngestMetrics(ctx context.Context, conn driver.Conn, sealed redaction.RedactedMetrics) (ingest.Rejected, error) {
	m, err := sealed.Metrics()
	if err != nil {
		return ingest.Rejected{}, err
	}
	count := 0
	skip := map[int]error{}
	for _, r := range m.ResourceMetrics().All() {
		for _, s := range r.ScopeMetrics().All() {
			for _, metric := range s.Metrics().All() {
				switch metric.Type() {
				case pmetric.MetricTypeGauge, pmetric.MetricTypeSum, pmetric.MetricTypeHistogram, pmetric.MetricTypeExponentialHistogram:
				default:
					skip[count] = fmt.Errorf("%w: %s", ErrUnsupportedMetricType, metric.Type())
				}
				count++
			}
		}
	}
	return ingest.BisectingWrite(ctx, count, skip, func(lo, hi int) error {
		return ingest.InTransaction(ctx, conn, func() (err error) {
			a := metricAppender(ctx, conn)
			defer a.Discard()
			p := pointAppender(ctx, conn)
			defer p.Discard()
			ex := exemplarAppender(ctx, conn)
			defer ex.Discard()
			var catalogue searchindex.Batch
			ordinal := 0
			for _, rm := range m.ResourceMetrics().All() {
				resource, err := ingest.ResourceInput(rm.Resource(), rm.SchemaUrl())
				if err != nil {
					return err
				}
				resourceID := resource["id"].(duckdb.UUID)
				service := ""
				if v, ok := util.LastValue(rm.Resource().Attributes(), "service.name"); ok {
					service = v.AsString()
				}
				for _, sm := range rm.ScopeMetrics().All() {
					scope, err := ingest.ScopeInput(sm.Scope(), sm.SchemaUrl())
					if err != nil {
						return err
					}
					a.SetContext(resource, scope)
					for _, metric := range sm.Metrics().All() {
						current := ordinal
						ordinal++
						if _, bad := skip[current]; bad || current < lo || current >= hi {
							continue
						}
						if err := ctx.Err(); err != nil {
							return err
						}
						id, temporality, mono := MetricIdentity(metric, resource, scope)
						metadata, err := ingest.AttributeBytes(metric.Metadata())
						if err != nil {
							return err
						}
						b := a.Builder()
						b.Field(0).(*array.StringBuilder).Append(ingest.FormatUUID(id))
						b.Field(1).(*array.StringBuilder).Append(ingest.FormatUUID(resourceID))
						b.Field(2).(*array.StringBuilder).Append(ingest.FormatUUID(resource["payload_id"].(duckdb.UUID)))
						b.Field(3).(*array.StringBuilder).Append(ingest.FormatUUID(scope["id"].(duckdb.UUID)))
						for i, v := range []string{metric.Name(), metric.Description(), metric.Unit()} {
							b.Field(i + 4).(*array.StringBuilder).Append(v)
						}
						b.Field(7).(*array.BinaryBuilder).Append(metadata)
						b.Field(8).(*array.StringBuilder).Append(metric.Type().String())
						b.Field(9).(*array.Int32Builder).Append(temporality)
						b.Field(10).(*array.BooleanBuilder).Append(mono)
						b.Field(11).(*array.StringBuilder).Append(service)
						recordID := duckdb.UUID(uuid.New())
						b.Field(14).(*array.StringBuilder).Append(ingest.FormatUUID(recordID))
						a.FinishParent()
						if a.Len() >= pointFlushBatchSize {
							if err := a.Flush(); err != nil {
								return err
							}
						}

						writer := &pointWriter{
							record:     recordID,
							metric:     id,
							resourceID: resourceID,
							points:     p,
							exemplars:  ex,
							resource:   resource,
							scope:      scope,
							catalogue:  &catalogue,
						}
						switch metric.Type() {
						case pmetric.MetricTypeGauge:
							for _, dp := range metric.Gauge().DataPoints().All() {
								if err := writer.number(dp); err != nil {
									return err
								}
							}
						case pmetric.MetricTypeSum:
							for _, dp := range metric.Sum().DataPoints().All() {
								if err := writer.number(dp); err != nil {
									return err
								}
							}
						case pmetric.MetricTypeHistogram:
							for _, dp := range metric.Histogram().DataPoints().All() {
								if err := writer.histogram(dp); err != nil {
									return err
								}
							}
						case pmetric.MetricTypeExponentialHistogram:
							for _, dp := range metric.ExponentialHistogram().DataPoints().All() {
								if err := writer.exponential(dp); err != nil {
									return err
								}
							}
						}
						if err := catalogueMetric(&catalogue, id, recordID, metadata, resource, scope, metric.Name(), metric.Description(), metric.Unit()); err != nil {
							return err
						}
					}
				}
			}
			if err := a.Close(); err != nil {
				return err
			}
			if err := p.Close(); err != nil {
				return err
			}
			if err := ex.Close(); err != nil {
				return err
			}
			if err := catalogue.Write(ctx, conn); err != nil {
				return fmt.Errorf("%w: %w", ingest.ErrNotRowFault, err)
			}
			return nil
		})
	})
}

type pointWriter struct {
	record, metric, resourceID duckdb.UUID
	points, exemplars          *arrowingest.Appender
	resource, scope            map[string]any
	catalogue                  *searchindex.Batch
	ordinal                    uint32
}

func (w *pointWriter) pb() *array.RecordBuilder { return w.points.Builder() }
func (w *pointWriter) null(i int)               { w.pb().Field(i).AppendNull() }
func (w *pointWriter) u32(i int, v uint32)      { w.pb().Field(i).(*array.Uint32Builder).Append(v) }
func (w *pointWriter) u64(i int, v uint64)      { w.pb().Field(i).(*array.Uint64Builder).Append(v) }
func (w *pointWriter) i32(i int, v int32)       { w.pb().Field(i).(*array.Int32Builder).Append(v) }
func (w *pointWriter) f64(i int, v float64)     { w.pb().Field(i).(*array.Float64Builder).Append(v) }
func (w *pointWriter) optional(i int, has bool, v float64) {
	if has {
		w.f64(i, v)
	} else {
		w.null(i)
	}
}
func (w *pointWriter) listU64(i int, v []uint64) {
	b := w.pb().Field(i).(*array.ListBuilder)
	b.Append(true)
	b.ValueBuilder().(*array.Uint64Builder).AppendValues(v, nil)
}

func (w *pointWriter) prefix(t, start pcommon.Timestamp, flags pmetric.DataPointFlags) duckdb.UUID {
	id := duckdb.UUID(uuid.New())
	b := w.pb()
	b.Field(0).(*array.StringBuilder).Append(ingest.FormatUUID(id))
	b.Field(1).(*array.StringBuilder).Append(ingest.FormatUUID(w.record))
	w.u32(2, w.ordinal)
	w.ordinal++
	b.Field(3).(*array.StringBuilder).Append(ingest.FormatUUID(w.metric))
	b.Field(4).(*array.StringBuilder).Append(ingest.FormatUUID(w.resourceID))
	w.u64(5, uint64(t))
	w.u64(6, uint64(start))
	w.u32(7, uint32(flags))
	return id
}

func (w *pointWriter) suffix(id duckdb.UUID, attrs pcommon.Map, exemplars pmetric.ExemplarSlice) error {
	raw, err := ingest.AttributeBytes(attrs)
	if err != nil {
		return err
	}
	b := w.pb()
	b.Field(24).(*array.BinaryBuilder).Append(raw)
	ids, err := ingest.AttributeIdentities(attrs)
	if err != nil {
		return err
	}
	parts := make([]string, len(ids))
	for i, aid := range ids {
		parts[i] = ingest.FormatUUID(aid)
	}
	b.Field(25).(*array.StringBuilder).Append(strings.Join(parts, ","))
	w.u32(26, uint32(exemplars.Len()))
	w.points.FinishRow()
	if w.points.Len() >= pointFlushBatchSize {
		if err := w.points.Flush(); err != nil {
			return err
		}
	}

	eb := w.exemplars.Builder()
	var exOrdinal uint32
	for _, ex := range exemplars.All() {
		eid := duckdb.UUID(uuid.New())
		eb.Field(0).(*array.StringBuilder).Append(ingest.FormatUUID(eid))
		eb.Field(1).(*array.StringBuilder).Append(ingest.FormatUUID(id))
		eb.Field(2).(*array.StringBuilder).Append(ingest.FormatUUID(w.metric))
		eb.Field(3).(*array.Uint32Builder).Append(exOrdinal)
		exOrdinal++
		eb.Field(4).(*array.Uint64Builder).Append(uint64(ex.Timestamp()))
		switch ex.ValueType() {
		case pmetric.ExemplarValueTypeDouble:
			eb.Field(5).(*array.Float64Builder).Append(ex.DoubleValue())
			eb.Field(6).AppendNull()
		case pmetric.ExemplarValueTypeInt:
			eb.Field(5).AppendNull()
			eb.Field(6).(*array.Int64Builder).Append(ex.IntValue())
		default:
			eb.Field(5).AppendNull()
			eb.Field(6).AppendNull()
		}
		if tid := ex.TraceID(); tid.IsEmpty() {
			eb.Field(7).AppendNull()
		} else {
			eb.Field(7).(*array.StringBuilder).Append(uuid.UUID(tid).String())
		}
		if sid := ex.SpanID(); sid.IsEmpty() {
			eb.Field(8).AppendNull()
		} else {
			eb.Field(8).(*array.Uint64Builder).Append(binary.BigEndian.Uint64(sid[:]))
		}
		filtered, err := ingest.AttributeBytes(ex.FilteredAttributes())
		if err != nil {
			return err
		}
		eb.Field(9).(*array.BinaryBuilder).Append(filtered)
		w.exemplars.FinishRow()
		if w.exemplars.Len() >= pointFlushBatchSize {
			if err := w.exemplars.Flush(); err != nil {
				return err
			}
		}
		if err := w.catalogue.Exemplar(w.metric, id, eid, filtered); err != nil {
			return err
		}
	}
	return cataloguePoint(w.catalogue, w.metric, w.record, id, raw, w.resource, w.scope)
}

func (w *pointWriter) number(dp pmetric.NumberDataPoint) error {
	id := w.prefix(dp.Timestamp(), dp.StartTimestamp(), dp.Flags())
	switch dp.ValueType() {
	case pmetric.NumberDataPointValueTypeDouble:
		w.f64(8, dp.DoubleValue())
		w.null(9)
	case pmetric.NumberDataPointValueTypeInt:
		w.null(8)
		w.pb().Field(9).(*array.Int64Builder).Append(dp.IntValue())
	default:
		w.null(8)
		w.null(9)
	}
	w.pb().Field(10).(*array.StringBuilder).Append(dp.ValueType().String())
	for i := 11; i < 24; i++ {
		w.null(i)
	}
	return w.suffix(id, dp.Attributes(), dp.Exemplars())
}

func (w *pointWriter) histogram(dp pmetric.HistogramDataPoint) error {
	id := w.prefix(dp.Timestamp(), dp.StartTimestamp(), dp.Flags())
	for i := 8; i < 11; i++ {
		w.null(i)
	}
	w.u64(11, dp.Count())
	w.optional(12, dp.HasSum(), dp.Sum())
	w.optional(13, dp.HasMin(), dp.Min())
	w.optional(14, dp.HasMax(), dp.Max())
	w.listU64(15, dp.BucketCounts().AsRaw())
	bounds := w.pb().Field(16).(*array.ListBuilder)
	bounds.Append(true)
	bounds.ValueBuilder().(*array.Float64Builder).AppendValues(dp.ExplicitBounds().AsRaw(), nil)
	for i := 17; i < 24; i++ {
		w.null(i)
	}
	return w.suffix(id, dp.Attributes(), dp.Exemplars())
}

func (w *pointWriter) exponential(dp pmetric.ExponentialHistogramDataPoint) error {
	id := w.prefix(dp.Timestamp(), dp.StartTimestamp(), dp.Flags())
	for i := 8; i < 11; i++ {
		w.null(i)
	}
	w.u64(11, dp.Count())
	w.optional(12, dp.HasSum(), dp.Sum())
	w.optional(13, dp.HasMin(), dp.Min())
	w.optional(14, dp.HasMax(), dp.Max())
	w.null(15)
	w.null(16)
	w.i32(17, dp.Scale())
	w.u64(18, dp.ZeroCount())
	w.f64(19, dp.ZeroThreshold())
	w.i32(20, dp.Positive().Offset())
	w.listU64(21, dp.Positive().BucketCounts().AsRaw())
	w.i32(22, dp.Negative().Offset())
	w.listU64(23, dp.Negative().BucketCounts().AsRaw())
	return w.suffix(id, dp.Attributes(), dp.Exemplars())
}
