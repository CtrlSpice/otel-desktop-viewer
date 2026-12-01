// Package redaction masks secrets in telemetry strings and pdata records.
package redaction

import (
	_ "embed"
	"fmt"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"
)

const mask = "****"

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
		defaultRedactor, defaultErr = newRedactor(doc.Processors.Redaction)
	})
	return defaultRedactor, defaultErr
}
