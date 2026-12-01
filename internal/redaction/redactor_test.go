package redaction

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultRedactorMasksExpandedSecrets(t *testing.T) {
	r, err := Default()
	require.NoError(t, err)

	secretInputs := []struct {
		name      string
		input     string
		forbidden string
	}{
		{
			name:      "modern OpenAI project key without legacy marker",
			input:     "sk-proj-" + strings.Repeat("xK9_", 24),
			forbidden: "xK9_",
		},
		{
			name:      "Gemini / GCP API key",
			input:     "AIza" + strings.Repeat("B7-x_", 7),
			forbidden: "B7-x_",
		},
		{
			name:      "AWS access key ID",
			input:     "AKIAIOSFODNN7EXAMPLE",
			forbidden: "IOSFODNN7EXAMPLE",
		},
		{
			name:      "AWS temporary session access key ID",
			input:     "ASIAIOSFODNN7EXAMPLE",
			forbidden: "IOSFODNN7EXAMPLE",
		},
		{
			name:      "Hugging Face user token",
			input:     "hf_" + strings.Repeat("aB3", 11) + "z",
			forbidden: "aB3aB3",
		},
		{
			name:      "Hugging Face org token",
			input:     "api_org_" + strings.Repeat("kM9", 11) + "q",
			forbidden: "kM9kM9",
		},
		{
			name:      "OpenRouter API key",
			input:     "sk-or-v1-" + strings.Repeat("ab12cd34", 8),
			forbidden: "ab12cd34",
		},
		{
			name:      "Groq API key",
			input:     "gsk_" + strings.Repeat("Qp8w", 13),
			forbidden: "Qp8w",
		},
		{
			name:      "Postgres URL password",
			input:     "dial failed: postgres://admin:super-secret-pw@db.internal:5432/app?sslmode=disable",
			forbidden: "super-secret-pw",
		},
		{
			name:      "Redis empty-username URL password",
			input:     "redis://:super-secret-redis@127.0.0.1:6379/0",
			forbidden: "super-secret-redis",
		},
		{
			name:      "HTTPS URL userinfo password inside JSON",
			input:     `{"endpoint":"https://svc:super-secret-http@api.example.test/v1"}`,
			forbidden: "super-secret-http",
		},
	}

	for _, tc := range secretInputs {
		t.Run(tc.name, func(t *testing.T) {
			got := r.String(tc.input)
			assert.NotEqual(t, tc.input, got)
			assert.NotContains(t, got, tc.forbidden)
			assert.Contains(t, got, Mask)
		})
	}
}

func TestDefaultRedactorPreservesBenignURLsAndIdentifiers(t *testing.T) {
	r, err := Default()
	require.NoError(t, err)

	for _, benign := range []string{
		"http://127.0.0.1:4318/v1/traces",
		"https://api.example.test:8443/v1/users/@alice",
		"postgres://readonly@localhost:5432/analytics",
		"hf_dataset_v2",
		"gen_ai.usage.input_tokens",
		"credentialID",
	} {
		assert.Equal(t, benign, r.String(benign))
	}
}

func TestRedactValuePreservesNestedTypesAndDoesNotMutateInput(t *testing.T) {
	r, err := Default()
	require.NoError(t, err)

	original := map[string]any{
		"caseID":      "checkout-failure",
		"inputTokens": uint64(18446744073709551615),
		"score":       json.Number("0.5000"),
		"apiKey":      map[string]any{"nested": "secret-object"},
		"nested": map[string]any{
			"password": "secret-password",
			"count":    int64(math.MaxInt64),
			"steps": []any{
				"Bearer secret-bearer-token",
				map[string]any{
					"tool": "postgres://user:secret-db-pw@localhost:5432/app",
					"ok":   true,
				},
			},
		},
	}

	got, ok := r.Value(original).(map[string]any)
	require.True(t, ok)

	// Input map must stay untouched.
	assert.Equal(t, "secret-password", original["nested"].(map[string]any)["password"])

	assert.Equal(t, "checkout-failure", got["caseID"])
	assert.Equal(t, uint64(18446744073709551615), got["inputTokens"])
	assert.Equal(t, json.Number("0.5000"), got["score"])
	assert.Equal(t, Mask, got["apiKey"])

	nested, ok := got["nested"].(map[string]any)
	require.True(t, ok, "nested map must stay a map rather than flattening to a string")
	assert.Equal(t, Mask, nested["password"])
	assert.Equal(t, int64(math.MaxInt64), nested["count"])

	steps, ok := nested["steps"].([]any)
	require.True(t, ok)
	assert.Equal(t, Mask, steps[0])
	stepMap, ok := steps[1].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "****localhost:5432/app", stepMap["tool"])
	assert.Equal(t, true, stepMap["ok"])
}

func TestNewRejectsInvalidRegex(t *testing.T) {
	_, err := New(Config{BlockedKeyPatterns: []string{"("}})
	require.Error(t, err)

	_, err = New(Config{BlockedValues: []string{"[unclosed"}})
	require.Error(t, err)
}
