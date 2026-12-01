// Package redaction implements the viewer's shared secret redaction policy
// across OTLP Collector pipelines and non-OTLP local ingestion.
package redaction

import (
	_ "embed"
	"fmt"
	"sync"

	"go.yaml.in/yaml/v3"
)

// Mask replaces matched secrets while keeping surrounding structure intact.
const Mask = "****"

//go:embed policy.yaml
var Policy string

type policyDocument struct {
	Processors struct {
		Redaction Config `yaml:"redaction"`
	} `yaml:"processors"`
}

var (
	defaultOnce     sync.Once
	defaultConfig   Config
	defaultRedactor *Redactor
	defaultErr      error
)

// DefaultConfig returns a copy of the embedded built-in redaction configuration.
func DefaultConfig() (Config, error) {
	initDefault()
	if defaultErr != nil {
		return Config{}, defaultErr
	}
	return Config{
		BlockedKeyPatterns: append([]string(nil), defaultConfig.BlockedKeyPatterns...),
		BlockedValues:      append([]string(nil), defaultConfig.BlockedValues...),
	}, nil
}

// Default returns the compiled built-in redactor.
func Default() (*Redactor, error) {
	initDefault()
	return defaultRedactor, defaultErr
}

func initDefault() {
	defaultOnce.Do(func() {
		var doc policyDocument
		if err := yaml.Unmarshal([]byte(Policy), &doc); err != nil {
			defaultErr = fmt.Errorf("decode embedded redaction policy: %w", err)
			return
		}
		defaultConfig = doc.Processors.Redaction
		defaultRedactor, defaultErr = New(defaultConfig)
	})
}
