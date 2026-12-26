package rpc

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/spans"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/timerange"
	"github.com/CtrlSpice/otel-desktop-viewer/internal/discovery"
	"golang.org/x/exp/jsonrpc2"
)

type tracesOverviewOptions struct {
	StartTime     *string         `json:"startTime,omitempty"`
	EndTime       *string         `json:"endTime,omitempty"`
	TargetBuckets *int            `json:"targetBuckets,omitempty"`
	Query         json.RawMessage `json:"query,omitempty"`
}

var allowedTracesOverviewFields = discoveryKeySet(
	"startTime",
	"endTime",
	"targetBuckets",
	"query",
)

func decodeTracesOverviewOptions(raw json.RawMessage) (tracesOverviewOptions, error) {
	var params []json.RawMessage
	if err := json.Unmarshal(raw, &params); err != nil {
		return tracesOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	if len(params) == 0 {
		return tracesOverviewOptions{}, nil
	}
	if len(params) != 1 {
		return tracesOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	trimmed := bytes.TrimSpace(params[0])
	if bytes.Equal(trimmed, []byte("null")) {
		return tracesOverviewOptions{}, nil
	}
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return tracesOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	rawFields, err := scanExactObjectFields(trimmed)
	if err != nil {
		return tracesOverviewOptions{}, err
	}
	for key := range rawFields {
		if _, ok := allowedTracesOverviewFields[key]; !ok {
			return tracesOverviewOptions{}, jsonrpc2.ErrInvalidParams
		}
	}
	var options tracesOverviewOptions
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&options); err != nil {
		return tracesOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	if _, err := dec.Token(); err != io.EOF {
		return tracesOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	for _, bound := range []*string{options.StartTime, options.EndTime} {
		if bound != nil {
			if _, err := strconv.ParseUint(*bound, 10, 64); err != nil {
				return tracesOverviewOptions{}, jsonrpc2.ErrInvalidParams
			}
		}
	}
	if options.TargetBuckets != nil && *options.TargetBuckets < 0 {
		return tracesOverviewOptions{}, jsonrpc2.ErrInvalidParams
	}
	return options, nil
}

func tracesOverviewSearchSources(options tracesOverviewOptions) (string, []any, error) {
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
	shared := searchindex.NewSharedScope([]searchindex.SharedSignalQuery{
		{Signal: "span", Node: tree},
	})
	ctes := make([]string, 0, 4)
	var args []any
	if shared != nil {
		ctes = append(ctes, shared.CTEs())
		args = append(args, shared.Args()...)
	}

	statement, params, err := spans.MatchingColumnsSQLWithScope(tree, window, shared, "s.trace_id")
	if err != nil {
		return "", nil, err
	}
	ctes = append(ctes, "matching_spans as ("+search.RebaseParameters(statement, len(args))+")")
	args = append(args, params...)
	ctes = append(ctes, "matching_trace_ids as (select distinct trace_id from matching_spans)")
	ctes = append(ctes, "overview_source_spans as (select sp.trace_id, sp.span_id, sp.parent_span_id, sp.start_time, sp.end_time, sp.status_code, sp.resource from spans sp join matching_trace_ids mt on mt.trace_id = sp.trace_id)")

	return "with " + strings.Join(ctes, ", "), args, nil
}

func (h *Handler) getTracesOverview(ctx context.Context, rawParams json.RawMessage) (any, error) {
	options, err := decodeTracesOverviewOptions(rawParams)
	if err != nil {
		return nil, err
	}
	targetBuckets := discovery.DefaultOverviewTargetBuckets
	if options.TargetBuckets != nil {
		targetBuckets = discovery.ClampOverviewTargetBuckets(*options.TargetBuckets)
	}
	query := discovery.TracesOverviewQuery{
		StartTime:     options.StartTime,
		EndTime:       options.EndTime,
		TargetBuckets: targetBuckets,
	}
	var prefix string
	var args []any
	trimmedQuery := bytes.TrimSpace(options.Query)
	if len(trimmedQuery) > 0 && !bytes.Equal(trimmedQuery, []byte("null")) {
		var searchErr error
		prefix, args, searchErr = tracesOverviewSearchSources(options)
		if searchErr != nil {
			return nil, ErrInvalidQuery
		}
		query.SpansSource = "overview_source_spans"
	}
	builder := discovery.Builder{Offset: len(args)}
	statement := builder.TracesOverview(query)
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
