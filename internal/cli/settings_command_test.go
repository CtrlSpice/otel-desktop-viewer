package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSettingsCommandReadUpdateClearAndReset(t *testing.T) {
	ctx := context.Background()
	path := settings.FilePath(t.TempDir())
	mgr := settings.NewManager(
		path,
		settings.Defaults(),
		settings.DefaultSources(),
		settings.FileValues{},
		settings.WithRedactionApplier(func(_, _ []string) error { return nil }),
	)

	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/settings" {
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Body:       io.NopCloser(strings.NewReader("not found")),
			}, nil
		}
		switch r.Method {
		case http.MethodGet:
			snap, err := mgr.Get(ctx)
			require.NoError(t, err)
			if snap.RestartRequiredFields == nil {
				snap.RestartRequiredFields = []string{}
			}
			raw, err := json.Marshal(snap)
			require.NoError(t, err)
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(string(raw))),
			}, nil
		case http.MethodPut:
			var payload settings.FileValues
			require.NoError(t, decodeExactJSONFromReader(r.Body, &payload))
			snap, err := mgr.Update(ctx, payload)
			if err != nil {
				return &http.Response{
					StatusCode: http.StatusBadRequest,
					Body:       io.NopCloser(strings.NewReader(err.Error())),
				}, nil
			}
			if snap.RestartRequiredFields == nil {
				snap.RestartRequiredFields = []string{}
			}
			raw, err := json.Marshal(snap)
			require.NoError(t, err)
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(string(raw))),
			}, nil
		default:
			t.Fatalf("unexpected method %s", r.Method)
			return nil, nil
		}
	})}

	// Initial read renders table cleanly.
	out, _, err := execCLI(t, cliOptions{client: client}, "settings")
	require.NoError(t, err)
	assert.Contains(t, out, "blockedKeyPatterns")
	assert.Contains(t, out, "(none)")

	decodeSnap := func(raw string) settings.Snapshot {
		t.Helper()
		var s settings.Snapshot
		require.NoError(t, json.Unmarshal([]byte(raw), &s))
		return s
	}

	// Updating redaction patterns applies live without restartRequired and preserves comma quantifiers.
	out, _, err = execCLI(t, cliOptions{client: client},
		"settings",
		"--redact-key-pattern", "(?i)^customer_id$",
		"--redact-value-pattern", `/Users/moya`,
		"--redact-value-pattern", `\bacme_[0-9]{1,4}$`,
		"--json",
	)
	require.NoError(t, err)
	snap := decodeSnap(out)
	assert.False(t, snap.RestartRequired)
	assert.Equal(t, []string{"(?i)^customer_id$"}, snap.Effective.BlockedKeyPatterns)
	assert.Equal(t, []string{"/Users/moya", `\bacme_[0-9]{1,4}$`}, snap.Effective.BlockedValues)

	// Updating browser-port and db-max-memory preserves saved redaction rules and marks restartRequired.
	out, _, err = execCLI(t, cliOptions{client: client}, "settings", "--browser-port", "8090", "--db-max-memory", "512MB", "--json")
	require.NoError(t, err)
	snap = decodeSnap(out)
	assert.True(t, snap.RestartRequired)
	assert.Equal(t, []string{"browserPort", "dbMaxMemory"}, snap.RestartRequiredFields)
	assert.Equal(t, []string{"(?i)^customer_id$"}, snap.Effective.BlockedKeyPatterns)
	require.NotNil(t, snap.Saved.DBMaxMemory)
	assert.Equal(t, "512MB", *snap.Saved.DBMaxMemory)

	// Clearing blocked value patterns keeps blocked key patterns intact.
	out, _, err = execCLI(t, cliOptions{client: client}, "settings", "--clear-redact-value-patterns", "--json")
	require.NoError(t, err)
	snap = decodeSnap(out)
	assert.Equal(t, []string{"(?i)^customer_id$"}, snap.Effective.BlockedKeyPatterns)
	assert.Empty(t, snap.Effective.BlockedValues)

	// Invalid regex pattern and zero db-max-memory surface server validation errors.
	_, _, err = execCLI(t, cliOptions{client: client}, "settings", "--redact-value-pattern", ".*")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "matches empty text")

	_, _, err = execCLI(t, cliOptions{client: client}, "settings", "--db-max-memory", "0")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "128MB")

	// Conflicting CLI flags fail cleanly.
	_, _, err = execCLI(t, cliOptions{client: client}, "settings", "--redact-key-pattern", "foo", "--clear-redact-key-patterns")
	require.Error(t, err)
	_, _, err = execCLI(t, cliOptions{client: client}, "settings", "--reset", "--browser-port", "9000")
	require.Error(t, err)

	// --reset restores defaults across both startup and redaction fields.
	out, _, err = execCLI(t, cliOptions{client: client}, "settings", "--reset", "--json")
	require.NoError(t, err)
	snap = decodeSnap(out)
	assert.False(t, snap.RestartRequired)
	assert.Empty(t, snap.Effective.BlockedKeyPatterns)
	assert.Nil(t, snap.Saved.BrowserPort)
}
