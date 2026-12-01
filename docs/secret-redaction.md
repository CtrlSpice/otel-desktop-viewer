# Secret redaction

The viewer runs its built-in [`internal/redaction`](../internal/redaction/)
processor before batching and storage in every OTLP pipeline. This covers HTTP,
gRPC, and browser telemetry imports, and the same Go redactor is shared with
local non-OTLP ingestion. Queries and downloads see the processed values.

[`internal/redaction/policy.yaml`](../internal/redaction/policy.yaml) defines
the built-in policy. It keeps ordinary attributes, masks matches with `****`,
and adds no summary attributes. Discussing credentials or authentication does
not itself cause a record to be dropped.

Any value under a blocked key, including multiline text or a nested container,
is replaced with one `****` mask.

## Covered data

- Resource and instrumentation-scope attributes across all three signals.
- Span, span-event, and span-link attributes, plus span status messages.
- Log attributes and bodies, including nested body maps and arrays.
- Metric metadata, datapoint attributes, and exemplar filtered attributes.
- Secret assignments in strings, including JSON-encoded text, shell assignments,
  query strings, and credentialed database or HTTP connection URLs.

Key rules cover authorization, API keys, access/refresh/session/ID/auth tokens,
client secrets, passwords, private keys, cookies, `secret`, and `token`. Bare
`access` and `refresh` keys are treated as OAuth secret fields. Matching
ignores case and accepts common camel-case, underscore, and hyphen spellings.

Value rules cover Bearer and Basic authorization, PEM private keys, JWT shapes,
credentialed connection URLs (`postgres://user:pass@host`, `redis://:pass@host`,
and related database, broker, and HTTP schemes), and selected OpenAI,
Anthropic, Google Cloud / Gemini, AWS, Hugging Face, OpenRouter, Groq, GitHub,
and Slack token shapes.

Pinned token patterns come from a subset of Gitleaks v8.30.1 alongside viewer
AI and URL rules. See [source rules and attribution](../third_party/gitleaks/README.md)
for the exact provenance. Distinctive token shapes are masked even in
low-entropy examples. Broad generic-key detectors are excluded to preserve
identifiers.

This log body stays unchanged:

```json
["credential created", "{\"credentialID\":\"keep-id\",\"integrationID\":\"keep-integration\",\"type\":\"oauth\",\"active\":true}"]
```

Adding `access` or `refresh` secrets inside the encoded object masks those
assignments while keeping the event and nonmatching metadata. Credential IDs,
trace and span IDs, timestamps, and usage counters such as
`gen_ai.usage.input_tokens` and `gen_ai.usage.output_tokens` are not blocked
keys.

Composite maps and slices in attributes, metadata, and log bodies are redacted
recursively in place. Matching one child masks only that child while keeping the
container structure and sibling types intact, including 64-bit integers and
exact IEEE double bits.

## Limits

Unknown token formats, encoded or escaped secrets, and values without matching
keys or patterns can remain. False positives are possible, such as a benign
value stored under a secret-key name.

Structural identifiers are not scanned, including span and event names, log
event names and severity text, scope names and versions, schema URLs, and
metric names, descriptions, and units.

A structured secret assignment inside a raw string masks the containing string
because regular expressions cannot delimit arbitrary nested JSON. Masked
JSON-encoded strings may therefore be invalid JSON.

Existing database contents and original source files are not rewritten. The
viewer's optional self-telemetry uses a separate export path and does not pass
through these ingestion pipelines.
