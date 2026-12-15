# Gitleaks pattern attribution

`internal/redaction/policy.yaml` adapts selected token regular expressions from
[Gitleaks v8.30.1 (`config/gitleaks.toml`)](https://github.com/gitleaks/gitleaks/blob/83d9cd684c87d95d656c1458ef04895a7f1cbd8e/config/gitleaks.toml)
under the upstream MIT licence in [`LICENSE`](LICENSE).

Source rule IDs:

- `jwt` (with viewer length bounds covering compact JWT headers and payloads)
- `openai-api-key` (plus viewer patterns for `sk-proj-`, `sk-svcacct-`, `sk-admin-` and `sk-None-` keys)
- `anthropic-api-key`, `anthropic-admin-api-key` (plus viewer patterns for versioned `sk-ant-api*`, `sk-ant-admin*`, `sk-ant-oat*` and `sk-ant-ort*` keys)
- `gcp-api-key`
- `aws-access-token`
- `huggingface-access-token`, `huggingface-organization-api-token` (with alphanumeric `[A-Za-z0-9]{34}` suffixes)
- `github-pat`, `github-oauth`, `github-app-token`, `github-refresh-token`
- `github-fine-grained-pat`
- `slack-bot-token`, `slack-user-token` (plus `xoxe-` enterprise tokens), `slack-app-token`

Each adapted rule keeps only the token pattern, combines prefixes within a
provider family, and omits upstream capture groups and trailing delimiters so
adjacent punctuation stays intact.

The viewer runs these regular expressions directly and replaces the full match
with `****`. It does not use Gitleaks `secretGroup` extraction, entropy checks,
keyword prefilters or allowlists, so matching token shapes are masked even in
low-entropy examples. Broad rules such as `generic-api-key` are omitted because
without those filters they match ordinary identifiers.

Key patterns, string assignments, Bearer, Basic and other HTTP authorization
credentials, PEM and PGP private keys, credentialed URLs, and OpenRouter and
Groq keys are defined by this repository rather than Gitleaks.

Updates require reviewing the upstream rule and its accompanying metadata,
updating the pinned provenance and fixtures, and running the redaction tests.
There is no runtime download or automatic ruleset update.
