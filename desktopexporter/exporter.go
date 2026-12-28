package desktopexporter

import (
	"context"
	"database/sql/driver"
	"errors"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"

	"go.uber.org/zap"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/metrics"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/telemetry"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/redaction"
)

type storeOwner interface {
	Store() *store.Store
}

// storeHost is the extension capability required by the exporter.
type storeHost interface {
	storeOwner
	redaction.Provider
}

// desktopExporter writes one signal's batches to the extension-owned store.
type desktopExporter struct {
	tel *telemetry.Telemetry

	// logger reports rows the store refused. Those are not errors -- the batch
	// landed without them -- so nothing else would ever mention them.
	logger *zap.Logger

	// store and redactor are resolved in Start and never change afterwards.
	// The collector guarantees extensions are started first, so by the time
	// the pipeline calls the push functions both are non-nil. Calling
	// redactor.Redactor() on each push picks up live settings reloads.
	store    *store.Store
	redactor redaction.Provider
}

func newDesktopExporter(cfg *Config, settings component.TelemetrySettings) (*desktopExporter, error) {
	tel, err := telemetry.New(settings, cfg.SelfTelemetry(), cfg.InstrumentIngest())
	if err != nil {
		return nil, err
	}
	logger := settings.Logger
	if logger == nil {
		logger = zap.NewNop()
	}
	return &desktopExporter{tel: tel, logger: logger}, nil
}

// Start resolves the shared store and active redactor provider from the
// collector's extensions. Exactly one store-owning extension must be
// configured: none is a configuration error (add `duckdb:` under extensions
// and service::extensions), and more than one would make the choice fall to
// map iteration order, so it is rejected rather than silently picking a writer
// target at random.
func (e *desktopExporter) Start(_ context.Context, host component.Host) error {
	if host == nil {
		return errors.New("no store extension configured: add `duckdb` to extensions and service::extensions")
	}
	var owners []storeOwner
	for _, ext := range host.GetExtensions() {
		if so, ok := ext.(storeOwner); ok {
			owners = append(owners, so)
		}
	}
	if len(owners) == 0 {
		return errors.New("no store extension configured: add `duckdb` to extensions and service::extensions")
	}
	if len(owners) > 1 {
		return errors.New("multiple store extensions configured; the desktop exporter needs exactly one duckdb extension")
	}
	so := owners[0]
	st := so.Store()
	if st == nil {
		return errors.New("no store extension configured: add `duckdb` to extensions and service::extensions")
	}
	sh, ok := so.(storeHost)
	if !ok || sh.Redactor() == nil {
		return errors.New("store extension does not provide a redactor")
	}
	e.store = st
	e.redactor = sh
	return nil
}

func (e *desktopExporter) activeRedactor() *redaction.Redactor {
	if e.redactor == nil {
		return nil
	}
	return e.redactor.Redactor()
}

// Each push path seals and pre-stages the batch outside WithConn, then writes
// inside WithConn. Telemetry measures the full push path and its item count.
//
// Each path applies IngestTimeout because queued batches use a fresh context
// after the client request has completed.
func withIngestTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, IngestTimeout)
}

func (e *desktopExporter) pushTraces(ctx context.Context, source ptrace.Traces) error {
	ctx, cancel := withIngestTimeout(ctx)
	defer cancel()

	items := source.SpanCount()
	ctx, end := e.tel.Ingest(ctx, "traces", items)
	sealed, err := e.activeRedactor().SealTraces(source)
	if err != nil {
		end(err)
		return err
	}
	prepared, err := spans.Prepare(ctx, sealed)
	if err != nil {
		end(err)
		return err
	}
	var rejected ingest.Rejected
	err = e.store.WithConn(func(conn driver.Conn) error {
		var iErr error
		rejected, iErr = spans.IngestPrepared(ctx, conn, prepared)
		return iErr
	})
	end(err)
	e.reportRejected("traces", "spans", items, rejected)
	return err
}

func (e *desktopExporter) pushMetrics(ctx context.Context, source pmetric.Metrics) error {
	ctx, cancel := withIngestTimeout(ctx)
	defer cancel()

	items := source.DataPointCount()
	ctx, end := e.tel.Ingest(ctx, "metrics", items)
	sealed, err := e.activeRedactor().SealMetrics(source)
	if err != nil {
		end(err)
		return err
	}
	prepared, err := metrics.Prepare(ctx, sealed)
	if err != nil {
		end(err)
		return err
	}
	var rejected ingest.Rejected
	err = e.store.WithConn(func(conn driver.Conn) error {
		var iErr error
		rejected, iErr = metrics.IngestPrepared(ctx, conn, prepared)
		return iErr
	})
	end(err)
	e.reportRejected("metrics", "metrics", items, rejected)
	return err
}

func (e *desktopExporter) pushLogs(ctx context.Context, source plog.Logs) error {
	ctx, cancel := withIngestTimeout(ctx)
	defer cancel()

	items := source.LogRecordCount()
	ctx, end := e.tel.Ingest(ctx, "logs", items)
	sealed, err := e.activeRedactor().SealLogs(source)
	if err != nil {
		end(err)
		return err
	}
	prepared, err := logs.Prepare(ctx, sealed)
	if err != nil {
		end(err)
		return err
	}
	var rejected ingest.Rejected
	err = e.store.WithConn(func(conn driver.Conn) error {
		var iErr error
		rejected, iErr = logs.IngestPrepared(ctx, conn, prepared)
		return iErr
	})
	end(err)
	e.reportRejected("logs", "records", items, rejected)
	return err
}

// reportRejected logs rows the store would not take. The batch itself
// succeeded, so without this the sender sees telemetry silently missing: no
// error, no dropped_items, nothing. unit names what was counted, since a
// metrics batch is measured in datapoints but refused a metric at a time.
func (e *desktopExporter) reportRejected(signal, unit string, items int, r ingest.Rejected) {
	if r.Count() == 0 {
		return
	}
	e.logger.Warn("store refused part of a batch",
		zap.String("signal", signal),
		zap.Int("rejected", r.Count()),
		zap.Int("batch_"+unit, items),
		// Every distinct reason, because a batch can be refused for more than
		// one and naming only the first would hide the others.
		zap.Any("reasons", r.Reasons()),
	)
}
