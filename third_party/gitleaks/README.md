# Gitleaks pattern attribution

`internal/redaction/policy.yaml` adapts selected token regexes from
[Gitleaks v8.30.1, config/gitleaks.toml](https://github.com/gitleaks/gitleaks/blob/83d9cd684c87d95d656c1458ef04895a7f1cbd8e/config/gitleaks.toml).
The pinned release commit is `83d9cd684c87d95d656c1458ef04895a7f1cbd8e`.
The upstream MIT license is included in this directory.

Source rule IDs:

- `jwt`
- `openai-api-key` (extended with viewer policy for modern `sk-proj-`, `sk-svcacct-`, and `sk-admin-` tokens)
- `anthropic-api-key`, `anthropic-admin-api-key`
- `gcp-api-key`
- `aws-access-token`
- `huggingface-access-token`, `huggingface-organization-api-token` (broadened to alphanumeric `[A-Za-z0-9]{34}` suffixes)
- `github-pat`, `github-oauth`, `github-app-token`, `github-refresh-token`
- `github-fine-grained-pat`
- `slack-bot-token`, `slack-user-token`, `slack-app-token`

Adaptations: extract the token expression, remove capture groups used only for
secret extraction and trailing context delimiters, and combine equivalent
prefixes within a provider family. Trailing delimiters are unnecessary for
masking the token and can consume punctuation belonging to adjacent telemetry
fields.

This is a pinned regex subset, not the Gitleaks detector. The viewer redactor
replaces the entire regex match with `****`. It has no Gitleaks `secretGroup`,
entropy, keyword prefilter, path allowlist, stopword, or per-rule allowlist
semantics. These distinctive token shapes deliberately mask even low-entropy
examples. Upstream entropy checks and allowlists can suppress such examples in
Gitleaks. No general high-entropy detector or Gitleaks `generic-api-key` rule
is imported because using its regex alone would overmatch identifiers and
ordinary telemetry.

The secret-key assignments, authorization schemes, PEM rule, credentialed
connection URL rule, OpenRouter rule, and Groq rule are viewer policy rather
than imported Gitleaks rules.

Updates require reviewing the upstream rule and its accompanying metadata,
updating the pinned provenance and fixtures, and running the redaction tests.
There is no runtime download or automatic ruleset update.
