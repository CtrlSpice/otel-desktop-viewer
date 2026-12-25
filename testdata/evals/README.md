# Shared Evals datasets

Fixed evaluation JSON envelopes matching the viewer's tabular import format.
They correlate directly with `testdata/otlp/small` so trace and span icons link
to stored telemetry.

| Dataset | Contents | Stored records after one load |
| --- | --- | --- |
| `checkout-triage/` | Four `k=3` model runs across six checkout investigation tasks correlated with `testdata/otlp/small` | 4 experiments, 6 cases, 72 results |

Load the paired OTLP dataset and all four evaluation runs into a running viewer:

```sh
make populate-traces populate-logs populate-metrics OTLP_DATASET=testdata/otlp/small
otel-desktop-viewer import testdata/evals/checkout-triage/*.json --endpoint http://localhost:8000
```

- Keep JSON indented with two spaces and a trailing newline.
- `manifest.json` lists the included files, paired OTLP dataset, and expected counts.
- Run `go test ./internal/testdataset ./desktopexporter/internal/store/evals` to validate formatting, manifest counts, trace correlations, and import behaviour.
