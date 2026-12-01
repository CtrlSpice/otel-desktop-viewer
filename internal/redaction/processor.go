package redaction

import (
	"context"
	"fmt"
	"sync/atomic"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/processor"
	"go.opentelemetry.io/collector/processor/processorhelper"
)

var processorType = component.MustNewType("redaction")

// Provider exposes the active Redactor from a Collector host extension so
// runtime settings updates apply to incoming telemetry without restarting.
type Provider interface {
	Redactor() *Redactor
}

// NewFactory returns a Collector processor.Factory backed by Redactor.
func NewFactory() processor.Factory {
	return processor.NewFactory(
		processorType,
		createDefaultConfig,
		processor.WithTraces(createTracesProcessor, component.StabilityLevelBeta),
		processor.WithLogs(createLogsProcessor, component.StabilityLevelBeta),
		processor.WithMetrics(createMetricsProcessor, component.StabilityLevelBeta),
	)
}

func createDefaultConfig() component.Config {
	return &Config{}
}

func compileProcessorConfig(cfg component.Config) (*Redactor, error) {
	rc, ok := cfg.(*Config)
	if !ok || rc == nil {
		return nil, fmt.Errorf("unexpected redaction config %T", cfg)
	}
	return newRedactor(*rc)
}

type activeSource struct {
	fallback *Redactor
	provider atomic.Pointer[Provider]
}

func newActiveSource(fallback *Redactor) *activeSource {
	return &activeSource{fallback: fallback}
}

func (s *activeSource) start(_ context.Context, host component.Host) error {
	if host == nil {
		return nil
	}
	for _, ext := range host.GetExtensions() {
		if p, ok := ext.(Provider); ok {
			s.provider.Store(&p)
			break
		}
	}
	return nil
}

func (s *activeSource) current() *Redactor {
	if pp := s.provider.Load(); pp != nil {
		if r := (*pp).Redactor(); r != nil {
			return r
		}
	}
	return s.fallback
}

func createTracesProcessor(
	ctx context.Context,
	set processor.Settings,
	cfg component.Config,
	next consumer.Traces,
) (processor.Traces, error) {
	r, err := compileProcessorConfig(cfg)
	if err != nil {
		return nil, err
	}
	src := newActiveSource(r)
	return processorhelper.NewTraces(
		ctx,
		set,
		cfg,
		next,
		func(_ context.Context, td ptrace.Traces) (ptrace.Traces, error) {
			src.current().Traces(td)
			return td, nil
		},
		processorhelper.WithStart(src.start),
		processorhelper.WithCapabilities(consumer.Capabilities{MutatesData: true}),
	)
}

func createLogsProcessor(
	ctx context.Context,
	set processor.Settings,
	cfg component.Config,
	next consumer.Logs,
) (processor.Logs, error) {
	r, err := compileProcessorConfig(cfg)
	if err != nil {
		return nil, err
	}
	src := newActiveSource(r)
	return processorhelper.NewLogs(
		ctx,
		set,
		cfg,
		next,
		func(_ context.Context, ld plog.Logs) (plog.Logs, error) {
			src.current().Logs(ld)
			return ld, nil
		},
		processorhelper.WithStart(src.start),
		processorhelper.WithCapabilities(consumer.Capabilities{MutatesData: true}),
	)
}

func createMetricsProcessor(
	ctx context.Context,
	set processor.Settings,
	cfg component.Config,
	next consumer.Metrics,
) (processor.Metrics, error) {
	r, err := compileProcessorConfig(cfg)
	if err != nil {
		return nil, err
	}
	src := newActiveSource(r)
	return processorhelper.NewMetrics(
		ctx,
		set,
		cfg,
		next,
		func(_ context.Context, md pmetric.Metrics) (pmetric.Metrics, error) {
			src.current().Metrics(md)
			return md, nil
		},
		processorhelper.WithStart(src.start),
		processorhelper.WithCapabilities(consumer.Capabilities{MutatesData: true}),
	)
}
