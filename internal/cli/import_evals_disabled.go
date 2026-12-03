//go:build !evals

package cli

import (
	"context"
	"net/http"
)

func importSinglePath(ctx context.Context, client *http.Client, endpoint, path string) (int, []string, error) {
	return importOTLPFile(ctx, client, endpoint, path)
}
