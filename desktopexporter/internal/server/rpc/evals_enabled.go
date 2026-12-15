//go:build evals

package rpc

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowread"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/search"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"go.uber.org/zap"
	"golang.org/x/exp/jsonrpc2"
)

// Evals JSON-RPC error codes, allocated after the shared telemetry codes.
const (
	ErrCodeEvalRunNotFound              = -32012
	ErrCodeInvalidEvalRunID             = -32013
	ErrCodeEvalCaseNotFound             = -32014
	ErrCodeInvalidEvalCaseID            = -32015
	ErrCodeAmbiguousEvalCase            = -32016
	ErrCodeEvalStepNotFound             = -32017
	ErrCodeInvalidEvalStepID            = -32018
	ErrCodeAmbiguousEvalStep            = -32019
	ErrCodeInvalidEvalAnnotationScope   = -32020
	ErrCodeInvalidEvalTag               = -32021
	ErrCodeEvalNoteTooLong              = -32022
	ErrCodeEvalAnnotationTargetNotFound = -32023
)

var (
	ErrEvalRunNotFound              = jsonrpc2.NewError(ErrCodeEvalRunNotFound, "Evaluation run not found")
	ErrInvalidEvalRunID             = jsonrpc2.NewError(ErrCodeInvalidEvalRunID, "Invalid evaluation run ID")
	ErrEvalCaseNotFound             = jsonrpc2.NewError(ErrCodeEvalCaseNotFound, "Evaluation case not found")
	ErrInvalidEvalCaseID            = jsonrpc2.NewError(ErrCodeInvalidEvalCaseID, "Invalid evaluation case ID")
	ErrAmbiguousEvalCase            = jsonrpc2.NewError(ErrCodeAmbiguousEvalCase, "Evaluation case identifier matches multiple cases")
	ErrEvalStepNotFound             = jsonrpc2.NewError(ErrCodeEvalStepNotFound, "Evaluation step not found")
	ErrInvalidEvalStepID            = jsonrpc2.NewError(ErrCodeInvalidEvalStepID, "Invalid evaluation step ID")
	ErrAmbiguousEvalStep            = jsonrpc2.NewError(ErrCodeAmbiguousEvalStep, "Evaluation step identifier matches multiple runs")
	ErrInvalidEvalAnnotationScope   = jsonrpc2.NewError(ErrCodeInvalidEvalAnnotationScope, "Invalid evaluation annotation scope")
	ErrInvalidEvalTag               = jsonrpc2.NewError(ErrCodeInvalidEvalTag, "Invalid evaluation tag")
	ErrEvalNoteTooLong              = jsonrpc2.NewError(ErrCodeEvalNoteTooLong, "Evaluation note exceeds maximum length")
	ErrEvalAnnotationTargetNotFound = jsonrpc2.NewError(ErrCodeEvalAnnotationTargetNotFound, "Evaluation annotation target not found")
)

func init() {
	MethodParamNames["searchEvalRunSummaries"] = []string{"startTime", "endTime", "query", "datasets", "limit", "sort"}
	MethodParamNames["getEvalRunView"] = []string{"runID", "query"}
	MethodParamNames["getEvalCase"] = []string{"runIDs", "caseID"}
	MethodParamNames["getEvalStep"] = []string{"stepID", "runID", "limit"}
	MethodParamNames["getEvalDatasetOverview"] = []string{"startTime", "endTime", "query", "datasets", "minRuns", "caseLimit", "caseSort"}
	MethodParamNames["getEvalDatasetCaseOutcomes"] = []string{"startTime", "endTime", "query", "datasets", "canonicalCaseKey", "limit"}
	MethodParamNames["getEvalStepErrorFacets"] = []string{"runIDs", "datasets", "startTime", "endTime", "query", "limit"}
	MethodParamNames["addEvalTag"] = []string{"scopeKind", "evaluation", "scopeKey", "tag"}
	MethodParamNames["removeEvalTag"] = []string{"scopeKind", "evaluation", "scopeKey", "tag"}
	MethodParamNames["setEvalNote"] = []string{"scopeKind", "evaluation", "scopeKey", "note"}
	MethodParamNames["listEvalTags"] = []string{"evaluation"}
	MethodParamNames["deleteEvalRun"] = []string{"runID"}

	rpcDispatch["getEvalAttributeDefinitions"] = (*Handler).getEvalAttributeDefinitions
	rpcDispatch["searchEvalRunSummaries"] = (*Handler).searchEvalRunSummaries
	rpcDispatch["getEvalRunView"] = (*Handler).getEvalRunView
	rpcDispatch["getEvalCase"] = (*Handler).getEvalCase
	rpcDispatch["getEvalStep"] = (*Handler).getEvalStep
	rpcDispatch["getEvalDatasetOverview"] = (*Handler).getEvalDatasetOverview
	rpcDispatch["getEvalDatasetCaseOutcomes"] = (*Handler).getEvalDatasetCaseOutcomes
	rpcDispatch["getEvalStepErrorFacets"] = (*Handler).getEvalStepErrorFacets
	rpcDispatch["addEvalTag"] = (*Handler).addEvalTag
	rpcDispatch["removeEvalTag"] = (*Handler).removeEvalTag
	rpcDispatch["setEvalNote"] = (*Handler).setEvalNote
	rpcDispatch["listEvalTags"] = (*Handler).listEvalTags
	rpcDispatch["deleteEvalRun"] = (*Handler).deleteEvalRun
	rpcDispatch["clearEvals"] = (*Handler).clearEvals

	arrowDispatch["getEvalAttributeDefinitions"] = (*Handler).arrowEvalAttributeDefinitions
	arrowDispatch["searchEvalRunSummaries"] = (*Handler).arrowSearchEvalRunSummaries
	arrowDispatch["getEvalRunView"] = (*Handler).arrowEvalRunView
	arrowDispatch["getEvalCase"] = (*Handler).arrowEvalCase
	arrowDispatch["getEvalStep"] = (*Handler).arrowEvalStep
	arrowDispatch["getEvalDatasetOverview"] = (*Handler).arrowEvalDatasetOverview
	arrowDispatch["getEvalDatasetCaseOutcomes"] = (*Handler).arrowEvalDatasetCaseOutcomes
	arrowDispatch["getEvalStepErrorFacets"] = (*Handler).arrowEvalStepErrorFacets
}

func appendEvalArrowErrors(badRequest, notFound []error) ([]error, []error) {
	badRequest = append(badRequest,
		ErrInvalidEvalRunID,
		ErrInvalidEvalCaseID,
		ErrAmbiguousEvalCase,
		ErrInvalidEvalStepID,
		ErrAmbiguousEvalStep,
	)
	notFound = append(notFound,
		ErrEvalRunNotFound,
		ErrEvalCaseNotFound,
		ErrEvalStepNotFound,
	)
	return badRequest, notFound
}

func mapEvalStoreError(err error) error {
	switch {
	case errors.Is(err, evals.ErrRunNotFound):
		return ErrEvalRunNotFound
	case errors.Is(err, evals.ErrInvalidRunID):
		return ErrInvalidEvalRunID
	case errors.Is(err, evals.ErrCaseNotFound):
		return ErrEvalCaseNotFound
	case errors.Is(err, evals.ErrInvalidCaseID):
		return ErrInvalidEvalCaseID
	case errors.Is(err, evals.ErrAmbiguousCase):
		return ErrAmbiguousEvalCase
	case errors.Is(err, evals.ErrStepNotFound):
		return ErrEvalStepNotFound
	case errors.Is(err, evals.ErrInvalidStepID):
		return ErrInvalidEvalStepID
	case errors.Is(err, evals.ErrAmbiguousStep):
		return ErrAmbiguousEvalStep
	case errors.Is(err, evals.ErrInvalidEvalQuery):
		return ErrInvalidQuery
	case errors.Is(err, evals.ErrInvalidEvalLimit):
		return jsonrpc2.ErrInvalidParams
	case errors.Is(err, evals.ErrInvalidEvalAnnotationScope):
		return ErrInvalidEvalAnnotationScope
	case errors.Is(err, evals.ErrInvalidEvalTag):
		return ErrInvalidEvalTag
	case errors.Is(err, evals.ErrEvalNoteTooLong):
		return ErrEvalNoteTooLong
	case errors.Is(err, evals.ErrAnnotationTargetNotFound):
		return ErrEvalAnnotationTargetNotFound
	default:
		return nil
	}
}

func (h *Handler) arrowEvalAttributeDefinitions(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	if err := validateNoParams(params); err != nil {
		return nil, jsonrpc2.ErrInvalidParams
	}
	query, args, err := searchindex.DefinitionsArrowSQL("experiment", "")
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return arrowread.Read(ctx, db, query, args...)
	})
}

func (h *Handler) arrowSearchEvalRunSummaries(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	opts, err := parseSearchEvalRunSummariesParams(params)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return evals.SearchRunSummariesArrow(ctx, db, opts)
	})
}

func (h *Handler) arrowEvalRunView(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	runID, query, err := parseGetEvalRunViewParams(params)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return evals.GetRunViewArrow(ctx, db, runID, query)
	})
}

func (h *Handler) arrowEvalCase(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	runIDs, caseID, err := parseGetEvalCaseParams(params)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return evals.GetCaseArrow(ctx, db, runIDs, caseID)
	})
}

func (h *Handler) arrowEvalStep(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	arrowParams, err := decodePositionalParams(params, 1, 2)
	if err != nil {
		return nil, err
	}
	stepID, err := parseIDParam(arrowParams[0], ErrInvalidEvalStepID, normalizeUUID)
	if err != nil {
		return nil, err
	}
	var runID *string
	if len(arrowParams) == 2 && arrowParams[1] != nil {
		id, runErr := parseIDParam(arrowParams[1], ErrInvalidEvalRunID, normalizeUUID)
		if runErr != nil {
			return nil, runErr
		}
		runID = &id
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return evals.GetStepArrow(ctx, db, stepID, runID)
	})
}

func (h *Handler) arrowEvalDatasetOverview(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	opts, err := parseGetEvalDatasetOverviewParams(params)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return evals.GetDatasetOverviewArrow(ctx, db, opts)
	})
}

func (h *Handler) arrowEvalDatasetCaseOutcomes(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	opts, err := parseGetEvalDatasetCaseOutcomesParams(params)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return evals.GetDatasetCaseOutcomesArrow(ctx, db, opts)
	})
}

func (h *Handler) arrowEvalStepErrorFacets(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
	opts, err := parseGetEvalStepErrorFacetsParams(params)
	if err != nil {
		return nil, err
	}
	return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
		return evals.GetStepErrorFacetsArrow(ctx, db, opts)
	})
}

func (h *Handler) getEvalAttributeDefinitions(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	if err := validateNoParams(req.Params); err != nil {
		return nil, jsonrpc2.ErrInvalidParams
	}
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		return searchindex.DefinitionsJSON(ctx, db, "experiment", "")
	})
}

func parseOptionalPositiveInt64Param(params []any, index int, name string) (*int64, error) {
	if len(params) <= index || params[index] == nil {
		return nil, nil
	}
	parsed, err := parseTimestampParam(params[index], name)
	if err != nil {
		return nil, err
	}
	if parsed < 1 {
		return nil, fmt.Errorf("%s must be positive: %w", name, jsonrpc2.ErrInvalidParams)
	}
	return &parsed, nil
}

func parseOptionalSortParam(params []any, index int, name string) (*search.Sort, error) {
	if len(params) <= index || params[index] == nil {
		return nil, nil
	}
	rawSort, ok := params[index].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an object: %w", name, jsonrpc2.ErrInvalidParams)
	}
	field, fieldOK := rawSort["field"].(string)
	direction, directionOK := rawSort["direction"].(string)
	if !fieldOK || !directionOK || len(rawSort) != 2 {
		return nil, fmt.Errorf("%s must contain only string field and direction properties: %w", name, jsonrpc2.ErrInvalidParams)
	}
	return &search.Sort{Field: field, Direction: direction}, nil
}

func parseSearchEvalRunSummariesParams(raw json.RawMessage) (evals.SearchRunSummariesOptions, error) {
	params, err := decodePositionalParams(raw, 0, 6)
	if err != nil {
		return evals.SearchRunSummariesOptions{}, err
	}
	var startParam, endParam any
	if len(params) >= 1 {
		startParam = params[0]
	}
	if len(params) >= 2 {
		endParam = params[1]
	}
	timeRange, err := parseTimeRange(startParam, endParam)
	if err != nil {
		return evals.SearchRunSummariesOptions{}, err
	}
	var query any
	if len(params) >= 3 {
		query = params[2]
	}
	datasets, err := parseOptionalStringList(params, 3)
	if err != nil {
		return evals.SearchRunSummariesOptions{}, err
	}
	limit, err := parseOptionalPositiveInt64Param(params, 4, "limit")
	if err != nil {
		return evals.SearchRunSummariesOptions{}, err
	}
	sortSpec, err := parseOptionalSortParam(params, 5, "sort")
	if err != nil {
		return evals.SearchRunSummariesOptions{}, err
	}
	return evals.SearchRunSummariesOptions{
		TimeRange: timeRange,
		Criteria:  query,
		Datasets:  datasets,
		Options: search.ResultOptions{
			Limit: limit,
			Sort:  sortSpec,
		},
	}, nil
}

func parseGetEvalDatasetOverviewParams(raw json.RawMessage) (evals.DatasetOverviewOptions, error) {
	params, err := decodePositionalParams(raw, 0, 7)
	if err != nil {
		return evals.DatasetOverviewOptions{}, err
	}
	var startParam, endParam any
	if len(params) >= 1 {
		startParam = params[0]
	}
	if len(params) >= 2 {
		endParam = params[1]
	}
	timeRange, err := parseTimeRange(startParam, endParam)
	if err != nil {
		return evals.DatasetOverviewOptions{}, err
	}
	var query any
	if len(params) >= 3 {
		query = params[2]
	}
	datasets, err := parseOptionalStringList(params, 3)
	if err != nil {
		return evals.DatasetOverviewOptions{}, err
	}
	minRuns, err := parseOptionalPositiveInt64Param(params, 4, "minRuns")
	if err != nil {
		return evals.DatasetOverviewOptions{}, err
	}
	caseLimit, err := parseOptionalPositiveInt64Param(params, 5, "caseLimit")
	if err != nil {
		return evals.DatasetOverviewOptions{}, err
	}
	caseSort, err := parseOptionalSortParam(params, 6, "caseSort")
	if err != nil {
		return evals.DatasetOverviewOptions{}, err
	}
	return evals.DatasetOverviewOptions{
		TimeRange: timeRange,
		Criteria:  query,
		Datasets:  datasets,
		MinRuns:   minRuns,
		CaseLimit: caseLimit,
		CaseSort:  caseSort,
	}, nil
}

func parseGetEvalDatasetCaseOutcomesParams(raw json.RawMessage) (evals.DatasetCaseOutcomesOptions, error) {
	params, err := decodePositionalParams(raw, 5, 6)
	if err != nil {
		return evals.DatasetCaseOutcomesOptions{}, err
	}
	timeRange, err := parseTimeRange(params[0], params[1])
	if err != nil {
		return evals.DatasetCaseOutcomesOptions{}, err
	}
	datasets, err := parseOptionalStringList(params, 3)
	if err != nil {
		return evals.DatasetCaseOutcomesOptions{}, err
	}
	rawCaseKey, ok := params[4].(string)
	if !ok || strings.TrimSpace(rawCaseKey) == "" {
		return evals.DatasetCaseOutcomesOptions{}, ErrInvalidEvalCaseID
	}
	limit, err := parseOptionalPositiveInt64Param(params, 5, "limit")
	if err != nil {
		return evals.DatasetCaseOutcomesOptions{}, err
	}
	return evals.DatasetCaseOutcomesOptions{
		TimeRange:        timeRange,
		Criteria:         params[2],
		Datasets:         datasets,
		CanonicalCaseKey: rawCaseKey,
		Limit:            limit,
	}, nil
}

func (h *Handler) getEvalDatasetOverview(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	opts, err := parseGetEvalDatasetOverviewParams(req.Params)
	if err != nil {
		return nil, err
	}
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		return evals.GetDatasetOverviewJSON(ctx, db, opts)
	})
}

func (h *Handler) getEvalDatasetCaseOutcomes(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	opts, err := parseGetEvalDatasetCaseOutcomesParams(req.Params)
	if err != nil {
		return nil, err
	}
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		return evals.GetDatasetCaseOutcomesJSON(ctx, db, opts)
	})
}

func parseGetEvalStepErrorFacetsParams(raw json.RawMessage) (evals.StepErrorFacetsOptions, error) {
	params, err := decodePositionalParams(raw, 0, 6)
	if err != nil {
		return evals.StepErrorFacetsOptions{}, err
	}
	var runIDs []string
	if len(params) >= 1 && params[0] != nil {
		const maxEvalFacetRunIDs = 64
		rawRuns, ok := params[0].([]any)
		if !ok || len(rawRuns) > maxEvalFacetRunIDs {
			return evals.StepErrorFacetsOptions{}, jsonrpc2.ErrInvalidParams
		}
		runIDs = make([]string, 0, len(rawRuns))
		for _, entry := range rawRuns {
			runID, idErr := parseIDParam(entry, ErrInvalidEvalRunID, normalizeUUID)
			if idErr != nil {
				return evals.StepErrorFacetsOptions{}, idErr
			}
			runIDs = append(runIDs, runID)
		}
	}
	datasets, err := parseOptionalStringList(params, 1)
	if err != nil {
		return evals.StepErrorFacetsOptions{}, err
	}
	var startParam, endParam any
	if len(params) >= 3 {
		startParam = params[2]
	}
	if len(params) >= 4 {
		endParam = params[3]
	}
	timeRange, err := parseTimeRange(startParam, endParam)
	if err != nil {
		return evals.StepErrorFacetsOptions{}, err
	}
	var query any
	if len(params) >= 5 {
		query = params[4]
	}
	limit, err := parseOptionalPositiveInt64Param(params, 5, "limit")
	if err != nil {
		return evals.StepErrorFacetsOptions{}, err
	}
	if limit != nil && *limit > 100 {
		return evals.StepErrorFacetsOptions{}, jsonrpc2.ErrInvalidParams
	}
	return evals.StepErrorFacetsOptions{
		RunIDs:    runIDs,
		Datasets:  datasets,
		TimeRange: timeRange,
		Criteria:  query,
		Limit:     limit,
	}, nil
}

func (h *Handler) getEvalStepErrorFacets(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	opts, err := parseGetEvalStepErrorFacetsParams(req.Params)
	if err != nil {
		return nil, err
	}
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		return evals.GetStepErrorFacetsJSON(ctx, db, opts)
	})
}

func (h *Handler) searchEvalRunSummaries(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	opts, err := parseSearchEvalRunSummariesParams(req.Params)
	if err != nil {
		return nil, err
	}
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		return evals.SearchRunSummariesJSON(ctx, db, opts)
	})
}

func parseGetEvalRunViewParams(raw json.RawMessage) (string, any, error) {
	params, err := decodePositionalParams(raw, 1, 2)
	if err != nil {
		return "", nil, err
	}
	runID, err := parseIDParam(params[0], ErrInvalidEvalRunID, normalizeUUID)
	if err != nil {
		return "", nil, err
	}
	var query any
	if len(params) == 2 {
		query = params[1]
	}
	return runID, query, nil
}

func (h *Handler) getEvalRunView(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	runID, query, err := parseGetEvalRunViewParams(req.Params)
	if err != nil {
		return nil, err
	}
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		return evals.GetRunViewJSON(ctx, db, runID, query)
	})
}

func parseGetEvalCaseParams(raw json.RawMessage) ([]string, string, error) {
	params, err := decodePositionalParams(raw, 2, 2)
	if err != nil {
		return nil, "", err
	}
	const maxEvalCaseRunIDs = 64
	rawRuns, ok := params[0].([]any)
	if !ok || len(rawRuns) == 0 || len(rawRuns) > maxEvalCaseRunIDs {
		return nil, "", jsonrpc2.ErrInvalidParams
	}
	runIDs := make([]string, 0, len(rawRuns))
	for _, entry := range rawRuns {
		runID, idErr := parseIDParam(entry, ErrInvalidEvalRunID, normalizeUUID)
		if idErr != nil {
			return nil, "", idErr
		}
		runIDs = append(runIDs, runID)
	}
	rawCaseID, ok := params[1].(string)
	if !ok || strings.TrimSpace(rawCaseID) == "" {
		return nil, "", ErrInvalidEvalCaseID
	}
	return runIDs, rawCaseID, nil
}

func (h *Handler) getEvalCase(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	runIDs, caseID, err := parseGetEvalCaseParams(req.Params)
	if err != nil {
		return nil, err
	}
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		return evals.GetCaseJSON(ctx, db, runIDs, caseID)
	})
}

type getEvalStepParams struct {
	stepID string
	runID  *string
	limit  int64
}

func parseGetEvalStepParams(raw json.RawMessage) (getEvalStepParams, error) {
	params, err := decodePositionalParams(raw, 1, 3)
	if err != nil {
		return getEvalStepParams{}, err
	}
	stepID, err := parseIDParam(params[0], ErrInvalidEvalStepID, normalizeUUID)
	if err != nil {
		return getEvalStepParams{}, err
	}
	var runID *string
	if len(params) >= 2 && params[1] != nil {
		id, runErr := parseIDParam(params[1], ErrInvalidEvalRunID, normalizeUUID)
		if runErr != nil {
			return getEvalStepParams{}, runErr
		}
		runID = &id
	}
	limit := int64(25)
	if len(params) == 3 && params[2] != nil {
		parsed, limitErr := parseTimestampParam(params[2], "limit")
		if limitErr != nil || parsed < 1 || parsed == math.MaxInt64 {
			return getEvalStepParams{}, jsonrpc2.ErrInvalidParams
		}
		limit = parsed
	}
	return getEvalStepParams{stepID: stepID, runID: runID, limit: limit}, nil
}

type evalStepNotFoundResult struct {
	Status string  `json:"status"`
	StepID string  `json:"stepID"`
	RunID  *string `json:"runID"`
}

type evalStepAmbiguousResult struct {
	Status     string          `json:"status"`
	StepID     string          `json:"stepID"`
	MatchCount int64           `json:"matchCount"`
	Summaries  json.RawMessage `json:"summaries"`
	Truncated  bool            `json:"truncated"`
}

type evalStepFoundResult struct {
	Status string          `json:"status"`
	RunID  string          `json:"runID"`
	Step   json.RawMessage `json:"step"`
}

func (h *Handler) getEvalStep(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	args, err := parseGetEvalStepParams(req.Params)
	if err != nil {
		return nil, err
	}
	return handlerSnapshotRead(ctx, h, func(tx *sql.Tx) (any, error) {
		targetRunID := args.runID
		if targetRunID == nil {
			summaries, matchCount, sumErr := evals.GetStepSummaries(ctx, tx, args.stepID, args.limit+1)
			if sumErr != nil {
				return nil, sumErr
			}
			var rows []json.RawMessage
			if uErr := json.Unmarshal(summaries, &rows); uErr != nil {
				return nil, uErr
			}
			if matchCount == 0 {
				return evalStepNotFoundResult{Status: "notFound", StepID: args.stepID}, nil
			}
			if matchCount == 1 {
				var summary struct {
					RunID string `json:"runID"`
				}
				if len(rows) != 1 || json.Unmarshal(rows[0], &summary) != nil || summary.RunID == "" {
					return nil, errors.New("invalid eval step summary result")
				}
				targetRunID = &summary.RunID
			} else {
				truncated := int64(len(rows)) > args.limit
				if truncated {
					rows = rows[:args.limit]
				}
				bounded, mErr := json.Marshal(rows)
				if mErr != nil {
					return nil, mErr
				}
				return evalStepAmbiguousResult{
					Status:     "ambiguous",
					StepID:     args.stepID,
					MatchCount: matchCount,
					Summaries:  bounded,
					Truncated:  truncated,
				}, nil
			}
		}

		step, stepErr := evals.GetStepJSON(ctx, tx, *targetRunID, args.stepID)
		if stepErr != nil {
			return nil, stepErr
		}
		if step == nil {
			return evalStepNotFoundResult{Status: "notFound", StepID: args.stepID, RunID: targetRunID}, nil
		}
		return evalStepFoundResult{Status: "found", RunID: *targetRunID, Step: step}, nil
	})
}

func parseEvalAnnotationWriteParams(raw json.RawMessage) (scopeKind, evaluation, scopeKey, value string, err error) {
	params, err := decodePositionalParams(raw, 4, 4)
	if err != nil {
		return "", "", "", "", err
	}
	scopeKind, ok := params[0].(string)
	if !ok {
		return "", "", "", "", jsonrpc2.ErrInvalidParams
	}
	if params[1] != nil {
		evaluation, ok = params[1].(string)
		if !ok {
			return "", "", "", "", jsonrpc2.ErrInvalidParams
		}
	}
	scopeKey, ok = params[2].(string)
	if !ok {
		return "", "", "", "", jsonrpc2.ErrInvalidParams
	}
	value, ok = params[3].(string)
	if !ok {
		return "", "", "", "", jsonrpc2.ErrInvalidParams
	}
	return scopeKind, evaluation, scopeKey, value, nil
}

func (h *Handler) addEvalTag(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	scopeKind, evaluation, scopeKey, tag, err := parseEvalAnnotationWriteParams(req.Params)
	if err != nil {
		return nil, err
	}
	redactor, err := h.activeRedactor()
	if err != nil {
		h.logger.Error("loading active redactor for eval tag", zap.Error(err))
		return nil, jsonrpc2.ErrInternal
	}
	var out evals.EvalTagMutationResult
	if err := h.store.WithDBWrite(func(db *sql.DB) error {
		var innerErr error
		out, innerErr = evals.AddTagWithRedactor(ctx, db, scopeKind, evaluation, scopeKey, tag, redactor)
		return innerErr
	}); err != nil {
		return nil, h.handleStoreError(ctx, err)
	}
	return out, nil
}

func (h *Handler) removeEvalTag(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	scopeKind, evaluation, scopeKey, tag, err := parseEvalAnnotationWriteParams(req.Params)
	if err != nil {
		return nil, err
	}
	redactor, err := h.activeRedactor()
	if err != nil {
		h.logger.Error("loading active redactor for eval tag removal", zap.Error(err))
		return nil, jsonrpc2.ErrInternal
	}
	var out evals.EvalTagMutationResult
	if err := h.store.WithDBWrite(func(db *sql.DB) error {
		var innerErr error
		out, innerErr = evals.RemoveTagWithRedactor(ctx, db, scopeKind, evaluation, scopeKey, tag, redactor)
		return innerErr
	}); err != nil {
		return nil, h.handleStoreError(ctx, err)
	}
	return out, nil
}

func (h *Handler) setEvalNote(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	scopeKind, evaluation, scopeKey, note, err := parseEvalAnnotationWriteParams(req.Params)
	if err != nil {
		return nil, err
	}
	redactor, err := h.activeRedactor()
	if err != nil {
		h.logger.Error("loading active redactor for eval note", zap.Error(err))
		return nil, jsonrpc2.ErrInternal
	}
	var out evals.EvalNoteMutationResult
	if err := h.store.WithDBWrite(func(db *sql.DB) error {
		var innerErr error
		out, innerErr = evals.SetNoteWithRedactor(ctx, db, scopeKind, evaluation, scopeKey, note, redactor)
		return innerErr
	}); err != nil {
		return nil, h.handleStoreError(ctx, err)
	}
	return out, nil
}

func (h *Handler) listEvalTags(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	params, err := decodePositionalParams(req.Params, 0, 1)
	if err != nil {
		return nil, err
	}
	evaluation := ""
	if len(params) == 1 && params[0] != nil {
		rawEval, ok := params[0].(string)
		if !ok {
			return nil, jsonrpc2.ErrInvalidParams
		}
		evaluation = rawEval
	}
	return handlerRead(ctx, h, func(db *sql.DB) (evals.EvalTagListResult, error) {
		return evals.ListTags(ctx, db, evaluation)
	})
}

func (h *Handler) deleteEvalRun(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	runID, err := parseSingleIDParam(req.Params, ErrInvalidEvalRunID, normalizeUUID)
	if err != nil {
		return nil, err
	}
	deleted, err := evals.DeleteRun(ctx, h.store, runID)
	if err != nil {
		return nil, h.handleStoreError(ctx, err)
	}
	return map[string]bool{"deleted": deleted}, nil
}

func (h *Handler) clearEvals(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	if err := validateNoParams(req.Params); err != nil {
		return nil, jsonrpc2.ErrInvalidParams
	}
	return h.clearSignal(ctx, req, evals.Clear, "Evals cleared successfully")
}
