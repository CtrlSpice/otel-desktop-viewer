# Secret redaction

Every OTLP pipeline runs [`internal/redaction`](../internal/redaction/) before
batching and storage. This covers gRPC, HTTP, and file imports, and
`POST /api/import-target/{signal}` applies the same redactor during lookup.
Matched secrets become `****` without dropping records or adding summary
attributes.

[`internal/redaction/policy.yaml`](../internal/redaction/policy.yaml) defines
the rules. Nonmatching values keep their structure, 64-bit integer precision,
and IEEE double bits.

## Redaction targets

- Resource and scope attributes across traces, logs, and metrics.
- Span, span-event, and span-link attributes, plus span status messages.
- Log attributes and bodies, including nested maps and arrays.
- Metric metadata, datapoint attributes, and exemplar filtered attributes.

## Rules

- **Blocked keys** replace their entire value with `****`. Covered names include
  authorization, API keys, OAuth `access` and `refresh`, tokens, client secrets,
  passwords, private keys, cookies, and `secret`. Identifiers and usage counters
  such as `credentialID` and `gen_ai.usage.input_tokens` stay untouched.
- **Blocked values** replace matched text with `****`. Covered shapes include
  Bearer and Basic headers, PEM private keys, JWTs, credentialed URLs
  (`postgres://user:pass@host` becomes `****host`), secret `key=value`
  assignments in strings, and OpenAI, Anthropic, Google Cloud and Gemini, AWS,
  Hugging Face, OpenRouter, Groq, GitHub, and Slack tokens
  ([rule provenance](../third_party/gitleaks/README.md)).
- **Nested maps and arrays** are scanned in place, so masking one child leaves
  the container and its nonmatching siblings intact.

## Limits

Unknown token formats, encoded secrets, and unlabelled values can remain, while
benign values under secret-named keys are masked.

Structural fields are not scanned, including trace and span IDs, `tracestate`,
span and event names, log event names and severity text, scope names and
versions, schema URLs, and metric names, descriptions, and units.

Masking a structured assignment inside a raw JSON string replaces the whole
string and can leave invalid JSON inside an encoded object string. Existing
databases, source files, and optional self-telemetry are not rewritten.
