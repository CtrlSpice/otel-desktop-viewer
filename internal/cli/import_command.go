package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/internal/viewerquery"
	"github.com/spf13/cobra"
)

func newImportCommand(client *http.Client) *cobra.Command {
	var endpoint string
	cmd := &cobra.Command{
		Use: importCommandUse, Short: importCommandShort,
		Long:    importCommandLong,
		Example: importCommandExample,
		Args:    cobra.MinimumNArgs(1), SilenceUsage: true, SilenceErrors: true,
		RunE: func(cmd *cobra.Command, files []string) error {
			resolvedEndpoint := resolveCommandEndpoint(cmd, endpoint)
			var rows [][]any
			failed := false
			for _, path := range files {
				if err := cmd.Context().Err(); err != nil {
					return err
				}
				accepted, issues, err := importSinglePath(cmd.Context(), client, resolvedEndpoint, path)
				if err != nil {
					if cmd.Context().Err() != nil {
						return cmd.Context().Err()
					}
					issues = append(issues, err.Error())
				}
				result := "Received"
				if accepted == 0 {
					result = "No requests sent"
				}
				if len(issues) > 0 {
					failed = true
					result = "Rejected: " + strings.Join(issues, "; ")
				}
				rows = append(rows, []any{path, accepted, result})
			}
			if _, err := io.WriteString(cmd.OutOrStdout(), detailTable([]string{"FILE", "ACCEPTED REQUESTS", "RESULT"}, rows)); err != nil {
				return err
			}
			if failed {
				return errors.New("one or more files had import issues; accepted requests may already have stored telemetry")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&endpoint, "endpoint", defaultViewerEndpoint, "Viewer HTTP URL")
	return cmd
}

func importOTLPFile(ctx context.Context, client *http.Client, endpoint, path string) (int, []string, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return 0, nil, err
	}
	if !info.Mode().IsRegular() {
		return 0, nil, errors.New("import requires a regular JSON or JSONL file")
	}
	plan, err := scanImportFile(ctx, file, info.Size())
	if err != nil {
		return 0, nil, err
	}
	issues := plan.issues
	if len(plan.resources[0])+len(plan.resources[1])+len(plan.resources[2]) == 0 {
		return 0, issues, nil
	}
	port, err := fetchImportHTTPPort(ctx, client, endpoint)
	if err != nil {
		return 0, issues, err
	}
	base, err := url.Parse(endpoint)
	if err != nil {
		return 0, issues, err
	}
	base.Scheme = "http"
	base.Host = net.JoinHostPort(base.Hostname(), strconv.Itoa(port))
	base.User, base.RawQuery, base.Fragment, base.RawPath = nil, "", "", ""
	accepted := 0
	for kind, resources := range plan.resources {
		base.Path = "/v1/" + importSignals[kind]
		report := func(issue string) { issues = append(issues, importSignals[kind]+": "+issue) }
		err := batchImportFile(ctx, file, kind, resources, importRequestBytes, func(body io.Reader, size int64) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			request, err := http.NewRequestWithContext(ctx, http.MethodPost, base.String(), body)
			if err != nil {
				return err
			}
			request.ContentLength = size
			request.Header.Set("Content-Type", "application/json")
			response, err := client.Do(request)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				report(err.Error())
				return nil
			}
			issue, err := importResponseIssue(response)
			if err != nil {
				report(err.Error())
			} else if issue != "" {
				report(issue)
			} else {
				accepted++
			}
			return ctx.Err()
		}, report)
		if err != nil {
			return accepted, issues, err
		}
	}
	return accepted, issues, nil
}

func fetchImportHTTPPort(ctx context.Context, client *http.Client, endpoint string) (int, error) {
	base, err := url.Parse(endpoint)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return 0, fmt.Errorf("invalid viewer endpoint %q", endpoint)
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/import-config"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return 0, fmt.Errorf("create viewer request: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, fmt.Errorf("contact viewer at %s: %w", base.String(), err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		if message := strings.TrimSpace(string(body)); message != "" {
			return 0, fmt.Errorf("viewer import-config error (%s): %s", response.Status, message)
		}
		return 0, fmt.Errorf("viewer returned HTTP %s", response.Status)
	}
	var config struct {
		Port int `json:"otlpHttpPort"`
	}
	if err := viewerquery.DecodeExactJSONReader(response.Body, &config); err != nil || config.Port < 1 || config.Port > 65535 {
		return 0, errors.New("viewer returned an invalid OTLP HTTP port")
	}
	return config.Port, nil
}

func importResponseIssue(response *http.Response) (string, error) {
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return "", err
	}
	var fields map[string]json.RawMessage
	parseErr := decodeExactJSON(body, &fields)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var message string
		if parseErr == nil {
			_ = decodeExactJSON(fields["message"], &message)
		}
		if strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message), nil
		}
		if text := strings.TrimSpace(string(body)); text != "" {
			return text, nil
		}
		return "HTTP " + response.Status, nil
	}
	if parseErr != nil || fields == nil {
		return "", errors.New("invalid OTLP response: expected a JSON object")
	}
	partial, exists := fields["partialSuccess"]
	if !exists {
		return "", nil
	}
	var values map[string]json.RawMessage
	if err := decodeExactJSON(partial, &values); err != nil || values == nil {
		return "", errors.New("invalid OTLP partial-success response")
	}
	const maxSafeInteger uint64 = 9007199254740991
	count := "0"
	for _, key := range []string{"rejectedSpans", "rejectedLogRecords", "rejectedDataPoints"} {
		value, exists := values[key]
		if !exists || isJSONNull(value) {
			continue
		}
		trimmed := bytes.TrimSpace(value)
		if len(trimmed) > 0 && trimmed[0] == '"' {
			if err := decodeExactJSON(trimmed, &count); err != nil {
				return "", errors.New("invalid OTLP rejected-record count")
			}
		} else {
			// Numeric response counts follow the browser's safe-integer validation.
			var raw any
			if err := decodeExactJSON(trimmed, &raw); err != nil {
				return "", errors.New("invalid OTLP rejected-record count")
			}
			number, ok := raw.(json.Number)
			if !ok {
				return "", errors.New("invalid OTLP rejected-record count")
			}
			parsed, err := strconv.ParseUint(number.String(), 10, 64)
			if err != nil || parsed > maxSafeInteger {
				return "", errors.New("invalid OTLP rejected-record count")
			}
			count = strconv.FormatUint(parsed, 10)
		}
		break
	}
	if count == "" {
		return "", errors.New("invalid OTLP rejected-record count")
	}
	for _, digit := range count {
		if digit < '0' || digit > '9' {
			return "", errors.New("invalid OTLP rejected-record count")
		}
	}
	var message string
	if raw, exists := values["errorMessage"]; exists {
		if isJSONNull(raw) || decodeExactJSON(raw, &message) != nil {
			return "", errors.New("invalid OTLP error message")
		}
	}
	if message != "" {
		return message, nil
	}
	if strings.TrimLeft(count, "0") != "" {
		return fmt.Sprintf("The receiver rejected %s records", count), nil
	}
	return "", nil
}
