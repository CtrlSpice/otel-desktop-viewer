//go:build !evals

package cli

import (
	"context"
	"net/http"
)

const (
	importCommandUse     = "import <file> [file...]"
	importCommandShort   = "📥 Import OTLP JSON files into a running viewer"
	importCommandLong    = "📥 Import OTLP JSON or JSONL files into a running viewer, validating before sending and splitting requests at 20 MiB. Later files continue after a failure."
	importCommandExample = "  otel-desktop-viewer import checkout-017.json --endpoint http://localhost:8000\n" +
		"  otel-desktop-viewer import traces.json logs.json metrics.jsonl"
)

func importSinglePath(ctx context.Context, client *http.Client, endpoint, path string) (int, []string, error) {
	return importOTLPFile(ctx, client, endpoint, path)
}
