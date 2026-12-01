package redaction

import (
	"context"
	"fmt"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/processor"
	"go.opentelemetry.io/collector/processor/processorhelper"
)

// Type is the Collector component type for the viewer's redaction processor.
var Type = component.MustNewType("redaction")

// NewFactory returns a Collector processor.Factory backed by Redactor.
func NewFactory() processor.Factory {
	return processor.NewFactory(
		Type,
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
	return New(*rc)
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
	return processorhelper.NewTraces(
		ctx,
		set,
		cfg,
		next,
		func(_ context.Context, td ptrace.Traces) (ptrace.Traces, error) {
			r.Traces(td)
			return td, nil
		},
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
	return processorhelper.NewLogs(
		ctx,
		set,
		cfg,
		next,
		func(_ context.Context, ld plog.Logs) (plog.Logs, error) {
			r.Logs(ld)
			return ld, nil
		},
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
	return processorhelper.NewMetrics(
		ctx,
		set,
		cfg,
		next,
		func(_ context.Context, md pmetric.Metrics) (pmetric.Metrics, error) {
			r.Metrics(md)
			return md, nil
		},
		processorhelper.WithCapabilities(consumer.Capabilities{MutatesData: true}),
	)
}
