package rpc

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/logs"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"golang.org/x/exp/jsonrpc2"
)

type logsOverviewOptions struct {
	StartTime     *string         `json:"startTime,omitempty"`
	EndTime       *string         `json:"endTime,omitempty"`
	TargetBuckets *int            `json:"targetBuckets,omitempty"`
	Query         json.RawMessage `json:"query,omitempty"`
}

var allowedLogsOverviewFields = discoveryKeySet(
	"startTime",
	"endTime",
	"targetBuckets",
	"query",
)

func decodeLogsOverviewOptions(raw json.RawMessage) (logsOverviewOptions, error) {
	var params []json.RawMessage
	if err := json.Unmarshal(raw, &params); err != nil {
		return logsOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	if len(params) == 0 {
		return logsOverviewOptions{}, nil
	}
	if len(params) != 1 {
		return logsOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	trimmed := bytes.TrimSpace(params[0])
	if bytes.Equal(trimmed, []byte("null")) {
		return logsOverviewOptions{}, nil
	}
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return logsOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	rawFields, err := scanExactObjectFields(trimmed)
	if err != nil {
		return logsOverviewOptions{}, err
	}
	for key := range rawFields {
		if _, ok := allowedLogsOverviewFields[key]; !ok {
			return logsOverviewOptions{}, jsonrpc2.ErrInvalidParams
		}
	}
	if rawQuery, ok := rawFields["query"]; ok {
		queryTrimmed := bytes.TrimSpace(rawQuery)
		if !bytes.Equal(queryTrimmed, []byte("null")) && (len(queryTrimmed) == 0 || queryTrimmed[0] != '{') {
			return logsOverviewOptions{}, jsonrpc2.ErrInvalidParams
		}
	}
	var options logsOverviewOptions
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&options); err != nil {
		return logsOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	if _, err := dec.Token(); err != io.EOF {
		return logsOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	for _, bound := range []*string{options.StartTime, options.EndTime} {
		if bound != nil {
			if _, err := strconv.ParseUint(*bound, 10, 64); err != nil {
				return logsOverviewOptions{}, jsonrpc2.ErrInvalidParams
			}
		}
	}
	if options.TargetBuckets != nil && *options.TargetBuckets < 0 {
		return logsOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	return options, nil
}

func logsOverviewSearchSource(options logsOverviewOptions) (string, []any, error) {
	var window timerange.TimeRange
	for index, bound := range []*string{options.StartTime, options.EndTime} {
		if bound == nil {
			continue
		}
		value, err := strconv.ParseUint(*bound, 10, 64)
		if err != nil {
			return "", nil, err
		}
		if index == 0 {
			window.Start = &value
		} else {
			window.End = &value
		}
	}

	var tree *search.QueryNode
	trimmed := bytes.TrimSpace(options.Query)
	if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		if err := json.Unmarshal(trimmed, &tree); err != nil {
			return "", nil, err
		}
	}
	shared := searchindex.NewSharedScope([]searchindex.SharedSignalQuery{{
		Signal: "log",
		Node:   tree,
	}})
	ctes := make([]string, 0, 2)
	var args []any
	if shared != nil {
		ctes = append(ctes, shared.CTEs())
		args = append(args, shared.Args()...)
	}
	statement, params, err := logs.MatchingColumnsSQLWithScope(tree, window, shared, "l.timestamp, l.observed_timestamp, l.severity_number, l.resource")
	if err != nil {
		return "", nil, err
	}
	ctes = append(ctes, "filtered_logs as ("+search.RebaseParameters(statement, len(args))+")")
	args = append(args, params...)
	return "with " + strings.Join(ctes, ", "), args, nil
}

func (h *Handler) getLogsOverview(ctx context.Context, rawParams json.RawMessage) (any, error) {
	options, err := decodeLogsOverviewOptions(rawParams)
	if err != nil {
		return nil, err
	}
	targetBuckets := discovery.DefaultOverviewTargetBuckets
	if options.TargetBuckets != nil {
		targetBuckets = discovery.ClampOverviewTargetBuckets(*options.TargetBuckets)
	}
	query := discovery.LogsOverviewQuery{
		StartTime:     options.StartTime,
		EndTime:       options.EndTime,
		TargetBuckets: targetBuckets,
	}
	var prefix string
	var args []any
	trimmedQuery := bytes.TrimSpace(options.Query)
	if len(trimmedQuery) > 0 && !bytes.Equal(trimmedQuery, []byte("null")) {
		prefix, args, err = logsOverviewSearchSource(options)
		if err != nil {
			return nil, ErrInvalidQuery
		}
		query.LogsSource = "filtered_logs"
	}
	builder := discovery.Builder{Offset: len(args)}
	statement := builder.LogsOverview(query)
	if prefix == "" {
		statement = "with " + statement
	} else {
		statement = prefix + ", " + statement
	}
	allArgs := append(args, builder.Args()...)
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		var result []byte
		err := db.QueryRowContext(ctx, statement, allArgs...).Scan(&result)
		return result, err
	})
}
