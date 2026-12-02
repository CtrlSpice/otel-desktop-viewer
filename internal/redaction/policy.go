// Package redaction masks secrets in telemetry strings and pdata records.
package redaction

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"
)

// Mask replaces redacted secret substrings and blocked key values.
const Mask = "****"

const mask = Mask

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

// WithCustomRules returns a Redactor that layers validated user key and value
// patterns onto the built-in redaction policy.
func WithCustomRules(blockedKeyPatterns, blockedValues []string) (*Redactor, error) {
	if err := ValidateCustomPatterns("blockedKeyPatterns", blockedKeyPatterns); err != nil {
		return nil, err
	}
	if err := ValidateCustomPatterns("blockedValues", blockedValues); err != nil {
		return nil, err
	}
	base, err := Default()
	if err != nil {
		return nil, err
	}
	if len(blockedKeyPatterns) == 0 && len(blockedValues) == 0 {
		return base, nil
	}
	extra, err := newRedactor(Config{
		BlockedKeyPatterns: blockedKeyPatterns,
		BlockedValues:      blockedValues,
	})
	if err != nil {
		return nil, err
	}
	keys := make([]*regexp.Regexp, 0, len(base.keyPatterns)+len(extra.keyPatterns))
	keys = append(keys, base.keyPatterns...)
	keys = append(keys, extra.keyPatterns...)

	values := make([]*regexp.Regexp, 0, len(base.valuePatterns)+len(extra.valuePatterns))
	values = append(values, base.valuePatterns...)
	values = append(values, extra.valuePatterns...)

	return &Redactor{keyPatterns: keys, valuePatterns: values}, nil
}
