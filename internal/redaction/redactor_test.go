package redaction

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"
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
			name:      "modern OpenAI admin key ending with hyphen",
			input:     `{"key":"sk-admin-` + strings.Repeat("aB3_", 12) + `-"}`,
			forbidden: "aB3_",
		},
		{
			name:      "Gemini / GCP API key",
			input:     "AIza" + strings.Repeat("B7-x_", 7),
			forbidden: "B7-x_",
		},
		{
			name:      "Gemini / GCP API key ending with hyphen",
			input:     "AIza" + strings.Repeat("B", 34) + "-",
			forbidden: "AIzaBBBB",
		},
		{
			name:      "AWS access key IDs across IAM prefixes",
			input:     "AKIAIOSFODNN7EXAMPLE ASIAIOSFODNN7EXAMPLE ABIAIOSFODNN7EXAMPLE ACCAIOSFODNN7EXAMPLE A3T9IOSFODNN7EXAMPLE",
			forbidden: "IOSFODNN7EXAMPLE",
		},
		{
			name:      "Hugging Face user and org tokens",
			input:     "hf_" + strings.Repeat("aB3", 11) + "z api_org_" + strings.Repeat("kM9", 11) + "q",
			forbidden: "aB3aB3",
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
			name:      "Slack enterprise token",
			input:     "xoxe-1234567890-1234567890-1234567890-" + strings.Repeat("a", 30),
			forbidden: "1234567890",
		},
		{
			name:      "Postgres URL password",
			input:     "dial failed: postgres://admin:super-secret-pw@db.internal:5432/app?sslmode=disable",
			forbidden: "super-secret-pw",
		},
		{
			name:      "Postgres URL password containing at-sign and colon",
			input:     "dial failed: postgres://admin:p@ss:secret@db.internal:5432/app",
			forbidden: "secret",
		},
		{
			name:      "Postgres IPv6 URL password",
			input:     "postgres://admin:ipv6-secret@[::1]:5432/app",
			forbidden: "ipv6-secret",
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
		{
			name:      "provider token inside query assignment",
			input:     "https://example.test/cb?access_token=hf_" + strings.Repeat("z", 34) + "&count=1",
			forbidden: "zzzzzz",
		},
	}

	for _, tc := range secretInputs {
		t.Run(tc.name, func(t *testing.T) {
			got := r.String(tc.input)
			assert.NotEqual(t, tc.input, got)
			assert.NotContains(t, got, tc.forbidden)
			assert.NotContains(t, got, "p@ss")
			assert.Contains(t, got, Mask)
		})
	}
}

func TestDefaultRedactorPreservesBenignURLsAndIdentifiers(t *testing.T) {
	r, err := Default()
	require.NoError(t, err)

	for _, benign := range []string{
		"http://127.0.0.1:4318/v1/traces",
		"http://[::1]:4318/v1/traces",
		"endpoints=http://127.0.0.1:4318,ops@example.com",
		"[http://localhost:8080](mailto:ops@example.com)",
		"https://api.example.test:8443/v1/users/@alice",
		"postgres://readonly@localhost:5432/analytics",
		"hf_dataset_v2",
		"gen_ai.usage.input_tokens",
		"credentialID",
	} {
		assert.Equal(t, benign, r.String(benign))
	}
}

func TestRedactPDataAllMetricTypesAndBlockedValueKinds(t *testing.T) {
	r, err := Default()
	require.NoError(t, err)

	attrs := pcommon.NewMap()
	attrs.PutInt("secret", 12345)
	attrs.PutBool("password", true)
	attrs.PutEmptyBytes("token").FromRaw([]byte{1, 2, 3})
	attrs.PutEmpty("api_key")
	attrs.PutStr("private_key", "line1\nline2")
	mixed := attrs.PutEmptySlice("mixed")
	mixed.AppendEmpty().SetStr("Bearer secret-in-slice")
	mixed.AppendEmpty().SetInt(99)
	mixed.AppendEmpty().SetBool(true)

	r.redactMap(attrs)
	for _, k := range []string{"secret", "password", "token", "api_key", "private_key"} {
		v, ok := attrs.Get(k)
		require.True(t, ok)
		assert.Equal(t, pcommon.ValueTypeStr, v.Type())
		assert.Equal(t, Mask, v.Str())
	}
	gotSlice, ok := attrs.Get("mixed")
	require.True(t, ok)
	assert.Equal(t, Mask, gotSlice.Slice().At(0).Str())
	assert.Equal(t, int64(99), gotSlice.Slice().At(1).Int())
	assert.Equal(t, true, gotSlice.Slice().At(2).Bool())

	md := pmetric.NewMetrics()
	sm := md.ResourceMetrics().AppendEmpty().ScopeMetrics().AppendEmpty()

	sum := sm.Metrics().AppendEmpty()
	sumDP := sum.SetEmptySum().DataPoints().AppendEmpty()
	sumDP.Attributes().PutStr("api_key", "secret-sum")
	sumDP.Exemplars().AppendEmpty().FilteredAttributes().PutStr("token", "secret-sum-ex")

	hist := sm.Metrics().AppendEmpty()
	histDP := hist.SetEmptyHistogram().DataPoints().AppendEmpty()
	histDP.Attributes().PutStr("api_key", "secret-hist")
	histDP.Exemplars().AppendEmpty().FilteredAttributes().PutStr("token", "secret-hist-ex")

	expHist := sm.Metrics().AppendEmpty()
	expDP := expHist.SetEmptyExponentialHistogram().DataPoints().AppendEmpty()
	expDP.Attributes().PutStr("api_key", "secret-exphist")
	expDP.Exemplars().AppendEmpty().FilteredAttributes().PutStr("token", "secret-exphist-ex")

	summary := sm.Metrics().AppendEmpty()
	summaryDP := summary.SetEmptySummary().DataPoints().AppendEmpty()
	summaryDP.Attributes().PutStr("api_key", "secret-summary")

	r.Metrics(md)
	assert.Equal(t, Mask, sumDP.Attributes().AsRaw()["api_key"])
	assert.Equal(t, Mask, sumDP.Exemplars().At(0).FilteredAttributes().AsRaw()["token"])
	assert.Equal(t, Mask, histDP.Attributes().AsRaw()["api_key"])
	assert.Equal(t, Mask, histDP.Exemplars().At(0).FilteredAttributes().AsRaw()["token"])
	assert.Equal(t, Mask, expDP.Attributes().AsRaw()["api_key"])
	assert.Equal(t, Mask, expDP.Exemplars().At(0).FilteredAttributes().AsRaw()["token"])
	assert.Equal(t, Mask, summaryDP.Attributes().AsRaw()["api_key"])
}

func TestNilRedactorAndInvalidConfigs(t *testing.T) {
	var nilRedactor *Redactor
	assert.False(t, nilRedactor.IsBlockedKey("password"))
	assert.Equal(t, "secret", nilRedactor.String("secret"))

	var nilCfg *Config
	require.Error(t, nilCfg.Validate())

	_, err := New(Config{BlockedKeyPatterns: []string{"("}})
	require.Error(t, err)

	_, err = New(Config{BlockedValues: []string{"[unclosed"}})
	require.Error(t, err)

	_, err = compileProcessorConfig(nil)
	require.Error(t, err)
}
