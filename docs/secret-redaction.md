# Secret redaction

The viewer masks matching secrets with `****` before storing telemetry received
over OTLP gRPC, OTLP HTTP or file import, evaluation run imports, local
evaluation tags and notes, and evaluation import error responses. Stored,
displayed, queried and downloaded records use the masked values, and matching
records are kept rather than dropped.

The built-in rules in [`policy.yaml`](../internal/redaction/policy.yaml) are
compiled into the binary and always run on ingestion. You can layer additional Go
regular expressions onto them in **Settings > Redaction**, with `settings` on the
CLI, or per launch with `--redact-key-pattern` and `--redact-value-pattern`
(which add to saved rules for that run without modifying `settings.json`).
Saved custom rules apply right away to newly received telemetry without
restarting the viewer.

## Coverage

- Resource and Scope attributes across traces, metrics and logs.
- Span, event and link attributes, plus span status messages.
- Log attributes and bodies, including nested maps and arrays.
- Metric metadata, datapoint attributes and exemplar attributes.
- Evaluation run imports across experiment config and metadata, cases, results,
  grades, step payloads, error messages and verified reward details.
- Local evaluation tags and notes, as well as evaluation import error responses.

Inside unblocked maps and arrays, only matching entries are masked. Nonmatching
fields keep their types and values.

## Rules

- **Blocked keys** replace their entire value, including numbers or nested
  containers, with `****`. Matching ignores case on whole keys and trailing `.`,
  `_` or `-` segments (such as `http.request.header.authorization` or
  `clientSecret`), plus bare `access` and `refresh` keys. Covered names include
  authorization, API keys, secret keys, signing keys, encryption keys, tokens,
  client secrets, passwords, private keys, cookies and `secret`. Identifiers and
  counters such as `credentialID`, `token_count` and `gen_ai.usage.input_tokens`
  stay untouched.
- **Blocked values** replace each match in a string with `****`. Covered shapes
  include Bearer, Basic and other HTTP authorization credentials, PEM and PGP
  private keys, JWTs, credentialed
  URLs (`postgres://user:pass@host` becomes `****host`), secret `key=value` or
  `"key":"value"` assignments in strings, and OpenAI, Anthropic, Google Cloud,
  Gemini, AWS, Hugging Face, OpenRouter, Groq, GitHub and Slack tokens
  ([rule attribution](../third_party/gitleaks/README.md)).

## Limits

Unknown token formats, encoded or escaped secrets (such as raw base64 without
`Basic ` or multiply escaped JSON quotes) and unlabelled secret strings are not
masked. Benign values under secret-named keys are still masked.

Structural fields are not scanned, including trace and span IDs, `tracestate`,
span and event names, log event names and severity text, Scope names and
versions, schema URLs, and Metric names, descriptions and units.

Masking a `"key":"value"` pair inside a JSON-encoded string leaves `{****,...}`,
and a `"key":{...}` or `"key":[...]` assignment replaces the whole string with
`****`. Either case leaves text that is no longer valid JSON.

Existing databases and imported source files are not modified. Optional
`--self-telemetry-endpoint` exports bypass ingestion redaction.
