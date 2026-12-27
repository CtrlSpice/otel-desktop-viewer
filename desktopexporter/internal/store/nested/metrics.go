package nested

import (
	"context"
	"crypto/sha256"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/google/uuid"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
)

const pointFlushBatchSize = 16384

var ErrUnsupportedMetricType = errors.New("unsupported metric type")

type preparedExemplar struct {
	id         duckdb.UUID
	filtered   []byte
	entryStart int
	entryEnd   int
}

type preparedPoint struct {
	id           duckdb.UUID
	attributes   []byte
	attributeKey string
	entryStart   int
	entryEnd     int
	exemplars    []preparedExemplar
}

type preparedMetric struct {
	metric      pmetric.Metric
	id          duckdb.UUID
	recordID    duckdb.UUID
	resIdx      int
	scopeIdx    int
	temporality int32
	monotonic   bool
	metadata    []byte
	points      []preparedPoint
}

// PreparedMetrics holds a validated, pre-encoded metrics batch ready to be
// committed inside a single DuckDB transaction.
type PreparedMetrics struct {
	sealed      bool
	consumed    bool
	resources   []ingest.PreparedResource
	scopes      []ingest.PreparedScope
	metrics     []preparedMetric
	catalogue   searchindex.Batch
	preRejected map[int]error
}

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
	return metricIdentity(m, r["payload_id"].(duckdb.UUID), s["id"].(duckdb.UUID))
}

func metricIdentity(m pmetric.Metric, resourcePayloadID, scopeID duckdb.UUID) (duckdb.UUID, int32, bool) {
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
	id := stableID(
		ingest.FormatUUID(resourcePayloadID),
		ingest.FormatUUID(scopeID),
		m.Name(),
		m.Unit(),
		m.Type().String(),
		strconv.FormatInt(int64(temporality), 10),
		strconv.FormatBool(monotonic),
	)
	return id, temporality, monotonic
}

func isSupportedMetricType(t pmetric.MetricType) bool {
	switch t {
	case pmetric.MetricTypeGauge, pmetric.MetricTypeSum, pmetric.MetricTypeHistogram, pmetric.MetricTypeExponentialHistogram:
		return true
	default:
		return false
	}
}

func rejectMetric(preRejected map[int]error, ordinal int, metric pmetric.Metric, fallback error) {
	if !isSupportedMetricType(metric.Type()) {
		preRejected[ordinal] = fmt.Errorf("%w: %s", ErrUnsupportedMetricType, metric.Type())
		return
	}
	preRejected[ordinal] = fallback
}

func preparePoint(ctx context.Context, attrs pcommon.Map, exemplars pmetric.ExemplarSlice, dst []searchindex.Entry) (preparedPoint, []searchindex.Entry, error) {
	if err := ctx.Err(); err != nil {
		return preparedPoint{}, nil, err
	}
	entryStart := len(dst)
	raw, attrKey, dst, err := ingest.EncodeDatapointAttributes(attrs, dst)
	if err != nil {
		return preparedPoint{}, nil, err
	}
	entryEnd := len(dst)
	var preparedExemplars []preparedExemplar
	if exLen := exemplars.Len(); exLen > 0 {
		preparedExemplars = make([]preparedExemplar, 0, exLen)
		for _, ex := range exemplars.All() {
			exStart := len(dst)
			filtered, nextDst, err := ingest.EncodeAttributes("attributes", ex.FilteredAttributes(), dst)
			if err != nil {
				return preparedPoint{}, nil, err
			}
			dst = nextDst
			preparedExemplars = append(preparedExemplars, preparedExemplar{
				id:         duckdb.UUID(uuid.New()),
				filtered:   filtered,
				entryStart: exStart,
				entryEnd:   len(dst),
			})
		}
	}
	return preparedPoint{
		id:           duckdb.UUID(uuid.New()),
		attributes:   raw,
		attributeKey: attrKey,
		entryStart:   entryStart,
		entryEnd:     entryEnd,
		exemplars:    preparedExemplars,
	}, dst, nil
}

func prepareMetricPoints(ctx context.Context, metric pmetric.Metric, dst []searchindex.Entry) ([]preparedPoint, []searchindex.Entry, error) {
	switch metric.Type() {
	case pmetric.MetricTypeGauge:
		dps := metric.Gauge().DataPoints()
		points := make([]preparedPoint, 0, dps.Len())
		for _, dp := range dps.All() {
			pt, nextDst, err := preparePoint(ctx, dp.Attributes(), dp.Exemplars(), dst)
			if err != nil {
				return nil, nil, err
			}
			dst = nextDst
			points = append(points, pt)
		}
		return points, dst, nil
	case pmetric.MetricTypeSum:
		dps := metric.Sum().DataPoints()
		points := make([]preparedPoint, 0, dps.Len())
		for _, dp := range dps.All() {
			pt, nextDst, err := preparePoint(ctx, dp.Attributes(), dp.Exemplars(), dst)
			if err != nil {
				return nil, nil, err
			}
			dst = nextDst
			points = append(points, pt)
		}
		return points, dst, nil
	case pmetric.MetricTypeHistogram:
		dps := metric.Histogram().DataPoints()
		points := make([]preparedPoint, 0, dps.Len())
		for _, dp := range dps.All() {
			pt, nextDst, err := preparePoint(ctx, dp.Attributes(), dp.Exemplars(), dst)
			if err != nil {
				return nil, nil, err
			}
			dst = nextDst
			points = append(points, pt)
		}
		return points, dst, nil
	case pmetric.MetricTypeExponentialHistogram:
		dps := metric.ExponentialHistogram().DataPoints()
		points := make([]preparedPoint, 0, dps.Len())
		for _, dp := range dps.All() {
			pt, nextDst, err := preparePoint(ctx, dp.Attributes(), dp.Exemplars(), dst)
			if err != nil {
				return nil, nil, err
			}
			dst = nextDst
			points = append(points, pt)
		}
		return points, dst, nil
	default:
		return nil, nil, fmt.Errorf("%w: %s", ErrUnsupportedMetricType, metric.Type())
	}
}

// PrepareMetrics validates, encodes, and catalogues sealed metrics outside
// DuckDB's write lock. Any per-metric encoding or validation failure rejects
// only that metric ordinal without touching sibling metrics.
func PrepareMetrics(ctx context.Context, sealed redaction.RedactedMetrics) (*PreparedMetrics, error) {
	m, err := sealed.Metrics()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	prepared := &PreparedMetrics{
		sealed:      true,
		preRejected: map[int]error{},
	}
	var metricEntries []searchindex.Entry
	ordinal := 0

	for _, rm := range m.ResourceMetrics().All() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		res, resErr := ingest.EncodeResource(rm.Resource(), rm.SchemaUrl())
		if resErr != nil {
			for _, sm := range rm.ScopeMetrics().All() {
				for _, metric := range sm.Metrics().All() {
					rejectMetric(prepared.preRejected, ordinal, metric, resErr)
					ordinal++
				}
			}
			continue
		}
		resAdded := false
		resIdx := -1

		for _, sm := range rm.ScopeMetrics().All() {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			scope, scopeErr := ingest.EncodeScope(sm.Scope(), sm.SchemaUrl())
			if scopeErr != nil {
				for _, metric := range sm.Metrics().All() {
					rejectMetric(prepared.preRejected, ordinal, metric, scopeErr)
					ordinal++
				}
				continue
			}
			scopeAdded := false
			scopeIdx := -1

			for _, metric := range sm.Metrics().All() {
				current := ordinal
				ordinal++
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if !isSupportedMetricType(metric.Type()) {
					prepared.preRejected[current] = fmt.Errorf("%w: %s", ErrUnsupportedMetricType, metric.Type())
					continue
				}
				if !utf8.ValidString(metric.Name()) {
					prepared.preRejected[current] = fmt.Errorf("%w in metric name", ingest.ErrInvalidUTF8)
					continue
				}
				if !utf8.ValidString(metric.Description()) {
					prepared.preRejected[current] = fmt.Errorf("%w in metric description", ingest.ErrInvalidUTF8)
					continue
				}
				if !utf8.ValidString(metric.Unit()) {
					prepared.preRejected[current] = fmt.Errorf("%w in metric unit", ingest.ErrInvalidUTF8)
					continue
				}

				clear(metricEntries)
				metricEntries = metricEntries[:0]

				metadata, nextEntries, err := ingest.EncodeAttributes("metadata", metric.Metadata(), metricEntries)
				if err != nil {
					prepared.preRejected[current] = err
					continue
				}
				metricEntries = nextEntries
				metaEnd := len(metricEntries)

				points, nextEntries, err := prepareMetricPoints(ctx, metric, metricEntries)
				if err != nil {
					if ctxErr := ctx.Err(); ctxErr != nil {
						return nil, ctxErr
					}
					prepared.preRejected[current] = err
					continue
				}
				metricEntries = nextEntries

				if !resAdded {
					resIdx = len(prepared.resources)
					prepared.resources = append(prepared.resources, res)
					resAdded = true
				}
				if !scopeAdded {
					scopeIdx = len(prepared.scopes)
					prepared.scopes = append(prepared.scopes, scope)
					scopeAdded = true
				}

				id, temporality, mono := metricIdentity(metric, res.PayloadID, scope.ID)
				recordID := duckdb.UUID(uuid.New())
				prepared.metrics = append(prepared.metrics, preparedMetric{
					metric:      metric,
					id:          id,
					recordID:    recordID,
					resIdx:      resIdx,
					scopeIdx:    scopeIdx,
					temporality: temporality,
					monotonic:   mono,
					metadata:    metadata,
					points:      points,
				})

				resCtx := prepared.resources[resIdx].SearchContext
				scopeCtx := prepared.scopes[scopeIdx].SearchContext
				for i := range points {
					pt := &points[i]
					for j := range pt.exemplars {
						ex := &pt.exemplars[j]
						catalogueExemplar(&prepared.catalogue, id, pt.id, ex.id, metricEntries[ex.entryStart:ex.entryEnd])
					}
					cataloguePoint(&prepared.catalogue, id, recordID, pt.id, metricEntries[pt.entryStart:pt.entryEnd], resCtx, scopeCtx)
				}
				catalogueMetric(&prepared.catalogue, id, recordID, metricEntries[:metaEnd], resCtx, scopeCtx, metric.Name(), metric.Description(), metric.Unit())
				clear(metricEntries)
				metricEntries = metricEntries[:0]
			}
		}
	}

	return prepared, nil
}

// IngestPreparedMetrics writes a pre-staged metrics batch in a single DuckDB
// transaction. Each PreparedMetrics may only be consumed once.
func IngestPreparedMetrics(ctx context.Context, conn driver.Conn, prepared *PreparedMetrics) (rejected ingest.Rejected, err error) {
	if prepared == nil || !prepared.sealed {
		return ingest.Rejected{}, redaction.ErrUnsealedPayload
	}
	if prepared.consumed {
		return ingest.Rejected{}, errors.New("IngestPreparedMetrics: prepared batch already consumed")
	}
	prepared.consumed = true
	defer func() {
		err = ingest.InterruptedContextError(ctx, err)
		if rejected.Count() == 0 {
			rejected = ingest.Rejected{}
		}
	}()
	if err := ctx.Err(); err != nil {
		return ingest.Rejected{}, err
	}

	rejected = ingest.NewRejected(prepared.preRejected)
	if len(prepared.metrics) == 0 {
		return rejected, nil
	}

	txErr := ingest.InTransaction(ctx, conn, func() error {
		a := metricAppender(ctx, conn)
		defer a.Discard()
		p := pointAppender(ctx, conn)
		defer p.Discard()
		ex := exemplarAppender(ctx, conn)
		defer ex.Discard()

		lastResIdx, lastScopeIdx := -1, -1
		for i := range prepared.metrics {
			if err := ctx.Err(); err != nil {
				return err
			}
			pm := &prepared.metrics[i]
			res := &prepared.resources[pm.resIdx]
			scope := &prepared.scopes[pm.scopeIdx]
			if pm.resIdx != lastResIdx || pm.scopeIdx != lastScopeIdx {
				a.SetContext(res.AppenderMap(), scope.AppenderMap())
				lastResIdx, lastScopeIdx = pm.resIdx, pm.scopeIdx
			}

			b := a.Builder()
			b.Field(0).(*array.StringBuilder).Append(ingest.FormatUUID(pm.id))
			b.Field(1).(*array.StringBuilder).Append(ingest.FormatUUID(res.ID))
			b.Field(2).(*array.StringBuilder).Append(ingest.FormatUUID(res.PayloadID))
			b.Field(3).(*array.StringBuilder).Append(ingest.FormatUUID(scope.ID))
			b.Field(4).(*array.StringBuilder).Append(pm.metric.Name())
			b.Field(5).(*array.StringBuilder).Append(pm.metric.Description())
			b.Field(6).(*array.StringBuilder).Append(pm.metric.Unit())
			b.Field(7).(*array.BinaryBuilder).Append(pm.metadata)
			b.Field(8).(*array.StringBuilder).Append(pm.metric.Type().String())
			b.Field(9).(*array.Int32Builder).Append(pm.temporality)
			b.Field(10).(*array.BooleanBuilder).Append(pm.monotonic)
			b.Field(11).(*array.StringBuilder).Append(res.ServiceName)
			b.Field(14).(*array.StringBuilder).Append(ingest.FormatUUID(pm.recordID))
			a.FinishParent()
			if a.Len() >= pointFlushBatchSize {
				if err := a.Flush(); err != nil {
					return err
				}
			}

			writer := &pointWriter{
				record:     pm.recordID,
				metric:     pm.id,
				resourceID: res.ID,
				points:     p,
				exemplars:  ex,
			}
			switch pm.metric.Type() {
			case pmetric.MetricTypeGauge:
				dps := pm.metric.Gauge().DataPoints()
				for j := 0; j < dps.Len(); j++ {
					if err := writer.number(dps.At(j), &pm.points[j]); err != nil {
						return err
					}
				}
			case pmetric.MetricTypeSum:
				dps := pm.metric.Sum().DataPoints()
				for j := 0; j < dps.Len(); j++ {
					if err := writer.number(dps.At(j), &pm.points[j]); err != nil {
						return err
					}
				}
			case pmetric.MetricTypeHistogram:
				dps := pm.metric.Histogram().DataPoints()
				for j := 0; j < dps.Len(); j++ {
					if err := writer.histogram(dps.At(j), &pm.points[j]); err != nil {
						return err
					}
				}
			case pmetric.MetricTypeExponentialHistogram:
				dps := pm.metric.ExponentialHistogram().DataPoints()
				for j := 0; j < dps.Len(); j++ {
					if err := writer.exponential(dps.At(j), &pm.points[j]); err != nil {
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
		return prepared.catalogue.Write(ctx, conn)
	})
	if txErr != nil {
		return ingest.Rejected{}, txErr
	}
	return rejected, nil
}

// IngestMetrics prepares and writes a sealed metrics batch on conn.
func IngestMetrics(ctx context.Context, conn driver.Conn, sealed redaction.RedactedMetrics) (ingest.Rejected, error) {
	prepared, err := PrepareMetrics(ctx, sealed)
	if err != nil {
		return ingest.Rejected{}, err
	}
	return IngestPreparedMetrics(ctx, conn, prepared)
}

type pointWriter struct {
	record, metric, resourceID duckdb.UUID
	points, exemplars          *arrowingest.Appender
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

func (w *pointWriter) prefix(id duckdb.UUID, t, start pcommon.Timestamp, flags pmetric.DataPointFlags) {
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
}

func (w *pointWriter) suffix(pt *preparedPoint, exemplars pmetric.ExemplarSlice) error {
	b := w.pb()
	b.Field(24).(*array.BinaryBuilder).Append(pt.attributes)
	b.Field(25).(*array.StringBuilder).Append(pt.attributeKey)
	w.u32(26, uint32(len(pt.exemplars)))
	w.points.FinishRow()
	if w.points.Len() >= pointFlushBatchSize {
		if err := w.points.Flush(); err != nil {
			return err
		}
	}

	eb := w.exemplars.Builder()
	for exOrdinal := 0; exOrdinal < len(pt.exemplars); exOrdinal++ {
		ex := exemplars.At(exOrdinal)
		pex := &pt.exemplars[exOrdinal]
		eb.Field(0).(*array.StringBuilder).Append(ingest.FormatUUID(pex.id))
		eb.Field(1).(*array.StringBuilder).Append(ingest.FormatUUID(pt.id))
		eb.Field(2).(*array.StringBuilder).Append(ingest.FormatUUID(w.metric))
		eb.Field(3).(*array.Uint32Builder).Append(uint32(exOrdinal))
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
		eb.Field(9).(*array.BinaryBuilder).Append(pex.filtered)
		w.exemplars.FinishRow()
		if w.exemplars.Len() >= pointFlushBatchSize {
			if err := w.exemplars.Flush(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *pointWriter) number(dp pmetric.NumberDataPoint, pt *preparedPoint) error {
	w.prefix(pt.id, dp.Timestamp(), dp.StartTimestamp(), dp.Flags())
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
	return w.suffix(pt, dp.Exemplars())
}

func (w *pointWriter) histogram(dp pmetric.HistogramDataPoint, pt *preparedPoint) error {
	w.prefix(pt.id, dp.Timestamp(), dp.StartTimestamp(), dp.Flags())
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
	return w.suffix(pt, dp.Exemplars())
}

func (w *pointWriter) exponential(dp pmetric.ExponentialHistogramDataPoint, pt *preparedPoint) error {
	w.prefix(pt.id, dp.Timestamp(), dp.StartTimestamp(), dp.Flags())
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
	return w.suffix(pt, dp.Exemplars())
}
