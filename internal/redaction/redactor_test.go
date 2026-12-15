package redaction

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/processor"
)

func TestDefaultRedactorMasksSecretPatterns(t *testing.T) {
	r, err := Default()
	require.NoError(t, err)

	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "OpenAI project key",
			input: "sk-proj-" + strings.Repeat("xK9_", 24),
			want:  Mask,
		},
		{
			name:  "OpenAI admin key ending with hyphen",
			input: `{"key":"sk-admin-` + strings.Repeat("aB3_", 12) + `-"}`,
			want:  `{"key":"` + Mask + `"}`,
		},
		{
			name:  "Gemini and GCP API key",
			input: "AIza" + strings.Repeat("B7-x_", 7),
			want:  Mask,
		},
		{
			name:  "Gemini and GCP API key ending with hyphen",
			input: "AIza" + strings.Repeat("B", 34) + "-",
			want:  Mask,
		},
		{
			name: "AWS access key IDs across IAM prefixes",
			input: strings.Join([]string{
				"AKIA" + "IOSFODNN7EXAMPLE",
				"ASIA" + "IOSFODNN7EXAMPLE",
				"ABIA" + "IOSFODNN7EXAMPLE",
				"ACCA" + "IOSFODNN7EXAMPLE",
				"A3T9" + "IOSFODNN7EXAMPLE",
			}, " "),
			want: "**** **** **** **** ****",
		},
		{
			name:  "Hugging Face user and org tokens",
			input: "hf_" + strings.Repeat("aB3", 11) + "z api_org_" + strings.Repeat("kM9", 11) + "q",
			want:  "**** ****",
		},
		{
			name:  "OpenRouter API key",
			input: "sk-or-v1-" + strings.Repeat("ab12cd34", 8),
			want:  Mask,
		},
		{
			name:  "Groq API key",
			input: "gsk_" + strings.Repeat("Qp8w", 13),
			want:  Mask,
		},
		{
			name:  "Slack enterprise token",
			input: "xoxe-1234567890-1234567890-1234567890-" + strings.Repeat("a", 30),
			want:  Mask,
		},
		{
			name:  "Postgres URL password",
			input: "dial failed: postgres://admin:super-secret-pw@db.internal:5432/app?sslmode=disable",
			want:  "dial failed: ****db.internal:5432/app?sslmode=disable",
		},
		{
			name:  "Postgres URL password containing at-sign and colon",
			input: "dial failed: postgres://admin:p@ss:secret@db.internal:5432/app",
			want:  "dial failed: ****db.internal:5432/app",
		},
		{
			name:  "Postgres IPv6 URL password",
			input: "postgres://admin:ipv6-secret@[::1]:5432/app",
			want:  "****[::1]:5432/app",
		},
		{
			name:  "Redis empty-username URL password",
			input: "redis://:super-secret-redis@127.0.0.1:6379/0",
			want:  "****127.0.0.1:6379/0",
		},
		{
			name:  "additional database, broker, and WebSocket URL schemes",
			input: "mysql://u:pw1@h1 mariadb://u:pw2@h2 mongodb+srv://u:pw3@h3 rediss://:pw4@h4 amqps://u:pw5@h5 clickhouse://u:pw6@h6 sqlserver://u:pw7@h7 mssql://u:pw8@h8 nats://u:pw9@h9 wss://u:pw10@h10",
			want:  "****h1 ****h2 ****h3 ****h4 ****h5 ****h6 ****h7 ****h8 ****h9 ****h10",
		},
		{
			name:  "HTTPS URL userinfo password inside JSON",
			input: `{"endpoint":"https://svc:super-secret-http@api.example.test/v1"}`,
			want:  `{"endpoint":"****api.example.test/v1"}`,
		},
		{
			name:  "provider token inside query assignment",
			input: "https://example.test/cb?access_token=hf_" + strings.Repeat("z", 34) + "&count=1",
			want:  "https://example.test/cb****&count=1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, r.String(tc.input))
		})
	}
}

func TestDefaultRedactorPreservesBenignURLsProseAndIdentifiers(t *testing.T) {
	r, err := Default()
	require.NoError(t, err)

	for _, benign := range []string{
		"http://127.0.0.1:4318/v1/traces",
		"http://[::1]:4318/v1/traces",
		"endpoints=http://127.0.0.1:4318,ops@example.com",
		"https://app.example.test/cb?target=http://127.0.0.1:4318&user=ops@example.com",
		"endpoint=http://127.0.0.1:4318;contact=ops@example.com",
		"|http://127.0.0.1:4318|ops@example.com|",
		"[http://localhost:8080](mailto:ops@example.com)",
		"https://api.example.test:8443/v1/users/@alice",
		"postgres://readonly@localhost:5432/analytics",
		`{"auto_refresh":false,"last_refresh":1700000000,"user_access":["read"]}`,
		"run a basic check before retrying",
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
	attrs.PutStr("openaiApiKey", "camel-secret-1")
	attrs.PutStr("dbPassword", "camel-secret-2")
	attrs.PutStr("jwtSecret", "camel-secret-3")
	attrs.PutStr("githubToken", "camel-secret-4")
	attrs.PutInt("inputTokens", 512)
	attrs.PutStr("postgres://admin:secret@localhost:5432/db", "ok")
	attrs.PutInt("sk-proj-"+strings.Repeat("aB1_", 24), 10)
	attrs.PutInt("sk-proj-"+strings.Repeat("zY9_", 24), 20)
	attrs.PutEmptyBytes("payload_bytes").FromRaw([]byte("Authorization: Bearer topsecret"))
	attrs.PutEmptyBytes("binary_bytes").FromRaw([]byte{0x00, 0xff, 0xfe, 0x42})
	mixed := attrs.PutEmptySlice("mixed")
	mixed.AppendEmpty().SetStr("Bearer secret-in-slice")
	mixed.AppendEmpty().SetInt(99)
	mixed.AppendEmpty().SetBool(true)

	r.redactMap(attrs)
	for _, k := range []string{"secret", "password", "token", "api_key", "private_key", "openaiApiKey", "dbPassword", "jwtSecret", "githubToken"} {
		v, ok := attrs.Get(k)
		require.True(t, ok)
		assert.Equal(t, pcommon.ValueTypeStr, v.Type())
		assert.Equal(t, Mask, v.Str())
	}
	inTok, ok := attrs.Get("inputTokens")
	require.True(t, ok)
	assert.Equal(t, int64(512), inTok.Int())
	_, rawDSNKeyExists := attrs.Get("postgres://admin:secret@localhost:5432/db")
	assert.False(t, rawDSNKeyExists)
	maskedDSNKeyVal, ok := attrs.Get("****localhost:5432/db")
	require.True(t, ok)
	assert.Equal(t, "ok", maskedDSNKeyVal.Str())
	collided1, ok := attrs.Get("**** (1)")
	require.True(t, ok)
	assert.Equal(t, int64(10), collided1.Int())
	collided2, ok := attrs.Get("**** (2)")
	require.True(t, ok)
	assert.Equal(t, int64(20), collided2.Int())
	payloadBytes, ok := attrs.Get("payload_bytes")
	require.True(t, ok)
	assert.Equal(t, []byte(Mask), payloadBytes.Bytes().AsRaw())
	binaryBytes, ok := attrs.Get("binary_bytes")
	require.True(t, ok)
	assert.Equal(t, []byte{0x00, 0xff, 0xfe, 0x42}, binaryBytes.Bytes().AsRaw())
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
	nilRedactor.Traces(ptrace.NewTraces())
	nilRedactor.Logs(plog.NewLogs())
	nilRedactor.Metrics(pmetric.NewMetrics())

	var nilCfg *Config
	require.Error(t, nilCfg.Validate())

	_, err := newRedactor(Config{BlockedKeyPatterns: []string{"("}})
	require.Error(t, err)

	_, err = newRedactor(Config{BlockedValues: []string{"[unclosed"}})
	require.Error(t, err)

	_, err = compileProcessorConfig(nil)
	require.Error(t, err)
	_, err = compileProcessorConfig(struct{}{})
	require.Error(t, err)
}

type stubRedactorHost struct {
	component.Host
	ext map[component.ID]component.Component
}

func (h stubRedactorHost) GetExtensions() map[component.ID]component.Component {
	return h.ext
}

type stubRedactorExtension struct {
	component.Component
	ptr *atomic.Pointer[Redactor]
}

func (e stubRedactorExtension) Redactor() *Redactor {
	return e.ptr.Load()
}

func TestWithCustomRulesValidationAndHotSwap(t *testing.T) {
	base, err := Default()
	require.NoError(t, err)
	same, err := WithCustomRules(nil, nil)
	require.NoError(t, err)
	assert.Same(t, base, same)

	custom, err := WithCustomRules(
		[]string{`(?i)^customer_id$`},
		[]string{`/Users/moya`, `\bacme_live_[A-Za-z0-9]{8,}`},
	)
	require.NoError(t, err)

	attrs := pcommon.NewMap()
	attrs.PutStr("customer_id", "48219")
	attrs.PutStr("api_key", "built-in-still-active")
	attrs.PutStr("note", "path=/Users/moya/db id=acme_live_AbCd1234EfGh")
	custom.redactMap(attrs)
	assert.Equal(t, Mask, attrs.AsRaw()["customer_id"])
	assert.Equal(t, Mask, attrs.AsRaw()["api_key"])
	assert.Equal(t, "path=****/db id=****", attrs.AsRaw()["note"])

	for _, good := range []string{
		`Bearer\s+\S+`,
		`(?P<id>secret_[0-9]+)`,
		`(?<id>secret_[0-9]+)`,
		`(?U:BEGIN.+END)`,
		`(?i)(?m)secret`,
		`prefix_(?i)secret`,
		`\x{41}+`,
		`\QC:\Users\moya\E`,
		`token_end\z`,
	} {
		require.NoError(t, ValidateCustomPattern(good), "expected %q to be valid", good)
	}

	for _, bad := range []struct {
		name string
		expr string
		want string
	}{
		{name: "empty", expr: "   ", want: "cannot be empty"},
		{name: "newline", expr: "foo\nbar", want: "control characters"},
		{name: "invalid utf8", expr: string([]byte{0xff}), want: "UTF-8"},
		{name: "too long", expr: strings.Repeat("a", MaxCustomPatternLength+1), want: "exceeds"},
		{name: "empty match wildcard", expr: ".*", want: "matches empty text"},
		{name: "empty match anchor", expr: "^", want: "matches empty text"},
		{name: "empty match optional", expr: "(foo)?", want: "matches empty text"},
		{name: "empty match word boundary", expr: `\b`, want: "matches empty text"},
		{name: "empty match anchored word boundary", expr: `^\b$`, want: "matches empty text"},
		{name: "empty match alternate word boundary", expr: `secret|\b`, want: "matches empty text"},
		{name: "empty match alternate optional", expr: `a|(b)?`, want: "matches empty text"},
		{name: "empty match literal quote", expr: `\Q\E`, want: "matches empty text"},
		{name: "empty match bare flags", expr: `(?i)`, want: "matches empty text"},
		{name: "empty match end text", expr: `\z`, want: "matches empty text"},
		{name: "windows backslash escape", expr: `C:\Users\moya`, want: `double backslashes`},
		{name: "unclosed group", expr: "(abc", want: "invalid regular expression"},
	} {
		t.Run(bad.name, func(t *testing.T) {
			err := ValidateCustomPattern(bad.expr)
			require.Error(t, err)
			assert.Contains(t, err.Error(), bad.want)
		})
	}

	tooMany := make([]string, MaxCustomPatterns+1)
	for i := range tooMany {
		tooMany[i] = "rule"
	}
	require.ErrorContains(t, ValidateCustomPatterns("blockedValues", tooMany), "cannot exceed")

	// Processor swaps live when a Provider extension updates its atomic Redactor.
	var live atomic.Pointer[Redactor]
	live.Store(base)
	host := stubRedactorHost{
		Host: componenttest.NewNopHost(),
		ext: map[component.ID]component.Component{
			component.MustNewID("duckdb"): stubRedactorExtension{ptr: &live},
		},
	}
	sink := &consumertest.LogsSink{}
	factory := NewFactory()
	lp, err := factory.CreateLogs(
		context.Background(),
		processor.Settings{ID: component.MustNewID("redaction"), TelemetrySettings: componenttest.NewNopTelemetrySettings()},
		createDefaultConfig(),
		sink,
	)
	require.NoError(t, err)
	require.NoError(t, lp.Start(context.Background(), host))
	t.Cleanup(func() { require.NoError(t, lp.Shutdown(context.Background())) })

	sendLog := func(body string) string {
		ld := plog.NewLogs()
		ld.ResourceLogs().AppendEmpty().ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().Body().SetStr(body)
		require.NoError(t, lp.ConsumeLogs(context.Background(), ld))
		all := sink.AllLogs()
		return all[len(all)-1].ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().At(0).Body().Str()
	}

	assert.Equal(t, "opened /Users/moya/secret", sendLog("opened /Users/moya/secret"))
	live.Store(custom)
	assert.Equal(t, "opened ****/secret", sendLog("opened /Users/moya/secret"))
}

func TestOverlappingAndChainedValuePatternsResolveAgainstOriginalInput(t *testing.T) {
	cases := []struct {
		name     string
		patterns []string
		input    string
		want     string
	}{
		{
			name:     "prefix pattern followed by longer overlapping pattern",
			patterns: []string{`job-[0-9]+`, `job-[0-9]+/[a-z]+`},
			input:    "job-7/private",
			want:     "****",
		},
		{
			name:     "longer pattern followed by prefix pattern",
			patterns: []string{`job-[0-9]+/[a-z]+`, `job-[0-9]+`},
			input:    "job-7/private",
			want:     "****",
		},
		{
			name:     "staggered partial overlap merges into one mask",
			patterns: []string{`alpha_[0-9]+`, `[0-9]+_omega`},
			input:    "prefix alpha_123_omega suffix",
			want:     "prefix **** suffix",
		},
		{
			name:     "does not chain onto synthetic mask output",
			patterns: []string{`secret`, `\*\*\*\*/suffix`},
			input:    "secret/suffix",
			want:     "****/suffix",
		},
		{
			name:     "non-overlapping adjacent matches mask independently",
			patterns: []string{`foo`, `bar`},
			input:    "foobar",
			want:     "********",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := WithCustomRules(nil, tc.patterns)
			require.NoError(t, err)
			assert.Equal(t, tc.want, r.String(tc.input))
			assert.Equal(t, []byte(tc.want), r.Bytes([]byte(tc.input)))
		})
	}
}

func TestHardenedKeyAndValueRedactionRules(t *testing.T) {
	r, err := Default()
	require.NoError(t, err)

	blockedKeys := []string{
		"secret_key",
		"aws_secret_key",
		"signing_key",
		"encryption_key",
		"bearer_token",
		"awsSecretKey",
		"jwtSigningKey",
		"dataEncryptionKey",
	}
	for _, k := range blockedKeys {
		assert.True(t, r.IsBlockedKey(k), "expected key %q to be blocked", k)
	}

	benignKeys := []string{
		"public_key",
		"cache_key",
		"primary_key",
		"session_key",
		"publicKey",
		"cacheKey",
		"inputTokens",
		"maxTokens",
		"notapikey",
	}
	for _, k := range benignKeys {
		assert.False(t, r.IsBlockedKey(k), "expected key %q to stay unblocked", k)
	}

	pgpPrivate := "-----BEGIN PGP PRIVATE KEY BLOCK-----\nVersion: GnuPG\n\nabc123secret\n-----END PGP PRIVATE KEY BLOCK-----"
	assert.Equal(t, Mask, r.String(pgpPrivate))

	pgpPublic := "-----BEGIN PGP PUBLIC KEY BLOCK-----\nVersion: GnuPG\n\nabc123public\n-----END PGP PUBLIC KEY BLOCK-----"
	assert.Equal(t, pgpPublic, r.String(pgpPublic))

	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "Authorization Token header preserves trailing header",
			input: "Authorization: Token tok_secret_123, X-Other: ok",
			want:  "****, X-Other: ok",
		},
		{
			name:  "Authorization ApiKey header preserves next line",
			input: "Authorization: ApiKey key_secret_123\nHost: example.com",
			want:  "****\nHost: example.com",
		},
		{
			name:  "Authorization Api-Key header",
			input: "Authorization: Api-Key key_secret_456, X-Other: ok",
			want:  "****, X-Other: ok",
		},
		{
			name:  "Authorization Bot header",
			input: "Authorization: Bot bot_secret_789\nHost: example.com",
			want:  "****\nHost: example.com",
		},
		{
			name:  "Proxy-Authorization OAuth header",
			input: "Proxy-Authorization: OAuth oauth_secret_abc, X-Other: ok",
			want:  "****, X-Other: ok",
		},
		{
			name:  "compact JWT",
			input: "eyJhbGciOiJub25lIn0.eyJzdWIiOiIxMjM0In0.sig1234567890",
			want:  Mask,
		},
		{
			name:  "OpenAI sk-None key",
			input: "sk-None-" + strings.Repeat("aB1_", 6),
			want:  Mask,
		},
		{
			name:  "OpenAI 20+ char sk-proj key",
			input: "sk-proj-" + strings.Repeat("xY2_", 6),
			want:  Mask,
		},
		{
			name:  "Anthropic api04 key",
			input: "sk-ant-api04-" + strings.Repeat("kM9_", 6),
			want:  Mask,
		},
		{
			name:  "Anthropic oat01 key",
			input: "sk-ant-oat01-" + strings.Repeat("kM9_", 6),
			want:  Mask,
		},
		{
			name:  "Anthropic ort01 key",
			input: "sk-ant-ort01-" + strings.Repeat("kM9_", 6),
			want:  Mask,
		},
		{
			name:  "OpenRouter v2 key",
			input: "sk-or-v2-" + strings.Repeat("Ab12Cd34", 4),
			want:  Mask,
		},
		{
			name:  "JSON-escaped scalar assignment",
			input: `{\"api_key\":\"opaque_secret\",\"ok\":1}`,
			want:  `{\****,\"ok\":1}`,
		},
		{
			name:  "JSON-escaped scalar assignment with space",
			input: `{\"api_key\": \"opaque_secret\"}`,
			want:  `{\****}`,
		},
		{
			name:  "JSON-escaped scalar assignment with escaped quote",
			input: `{\"api_key\":\"a\\\"b\",\"ok\":1}`,
			want:  `{\****,\"ok\":1}`,
		},
		{
			name:  "JSON-escaped scalar assignment with escaped backslash",
			input: `{\"api_key\":\"a\\\\\",\"ok\":1}`,
			want:  `{\****,\"ok\":1}`,
		},
		{
			name:  "JSON-escaped scalar assignment with newline escape",
			input: `{\"api_key\":\"a\\nb\",\"ok\":1}`,
			want:  `{\****,\"ok\":1}`,
		},
		{
			name:  "JSON-escaped container assignment",
			input: `{\"api_key\":{\"nested\":\"secret\"}}`,
			want:  Mask,
		},
		{
			name:  "JSON-escaped benign fields stay intact",
			input: `{\"auto_refresh\":false,\"user_access\":[\"read\"]}`,
			want:  `{\"auto_refresh\":false,\"user_access\":[\"read\"]}`,
		},
		{
			name:  "camelCase JSON scalar assignment",
			input: `{"openaiApiKey":"opaque_value","inputTokens":512}`,
			want:  `{"****,"inputTokens":512}`,
		},
		{
			name:  "camelCase query scalar assignment",
			input: `dbPassword=hunter2&ok=1`,
			want:  `****&ok=1`,
		},
		{
			name:  "camelCase JSON-escaped scalar assignment",
			input: `{\"openaiApiKey\":\"opaque_value\",\"ok\":1}`,
			want:  `{\"****,\"ok\":1}`,
		},
		{
			name:  "camelCase JSON-escaped container assignment",
			input: `{\"openaiApiKey\":{\"nested\":\"secret\"}}`,
			want:  Mask,
		},
		{
			name:  "camelCase case-sensitive benign fields stay intact",
			input: `{"notapikey":"ok","monkey":"ok","maxTokens":10,"tokenizer":"cl100k"}`,
			want:  `{"notapikey":"ok","monkey":"ok","maxTokens":10,"tokenizer":"cl100k"}`,
		},
		{
			name:  "container assignment with signing_key",
			input: `{"signing_key":["k1"]}`,
			want:  Mask,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, r.String(tc.input))
		})
	}
}
