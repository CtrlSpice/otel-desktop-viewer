// Package redaction implements the viewer's secret redaction processor and
// lookup normalizer.
package redaction

import (
	_ "embed"
	"fmt"
	"strings"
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
	defaultRedactor *Redactor
	defaultErr      error
)

// Default returns the compiled built-in redactor.
func Default() (*Redactor, error) {
	defaultOnce.Do(func() {
		var doc policyDocument
		dec := yaml.NewDecoder(strings.NewReader(Policy))
		dec.KnownFields(true)
		if err := dec.Decode(&doc); err != nil {
			defaultErr = fmt.Errorf("decode embedded redaction policy: %w", err)
			return
		}
		defaultRedactor, defaultErr = New(doc.Processors.Redaction)
	})
	return defaultRedactor, defaultErr
}
