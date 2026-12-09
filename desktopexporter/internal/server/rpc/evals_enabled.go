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
	"golang.org/x/exp/jsonrpc2"
)

// Evals JSON-RPC error codes, allocated after the shared telemetry codes.
const (
	ErrCodeEvalRunNotFound   = -32012
	ErrCodeInvalidEvalRunID  = -32013
	ErrCodeEvalCaseNotFound  = -32014
	ErrCodeInvalidEvalCaseID = -32015
	ErrCodeAmbiguousEvalCase = -32016
	ErrCodeEvalStepNotFound  = -32017
	ErrCodeInvalidEvalStepID = -32018
	ErrCodeAmbiguousEvalStep = -32019
)

var (
	ErrEvalRunNotFound   = jsonrpc2.NewError(ErrCodeEvalRunNotFound, "Evaluation run not found")
	ErrInvalidEvalRunID  = jsonrpc2.NewError(ErrCodeInvalidEvalRunID, "Invalid evaluation run ID")
	ErrEvalCaseNotFound  = jsonrpc2.NewError(ErrCodeEvalCaseNotFound, "Evaluation case not found")
	ErrInvalidEvalCaseID = jsonrpc2.NewError(ErrCodeInvalidEvalCaseID, "Invalid evaluation case ID")
	ErrAmbiguousEvalCase = jsonrpc2.NewError(ErrCodeAmbiguousEvalCase, "Evaluation case identifier matches multiple cases")
	ErrEvalStepNotFound  = jsonrpc2.NewError(ErrCodeEvalStepNotFound, "Evaluation step not found")
	ErrInvalidEvalStepID = jsonrpc2.NewError(ErrCodeInvalidEvalStepID, "Invalid evaluation step ID")
	ErrAmbiguousEvalStep = jsonrpc2.NewError(ErrCodeAmbiguousEvalStep, "Evaluation step identifier matches multiple runs")
)

func init() {
	MethodParamNames["searchEvalRunSummaries"] = []string{"startTime", "endTime", "query", "datasets", "limit", "sort"}
	MethodParamNames["getEvalRunView"] = []string{"runID", "query"}
	MethodParamNames["getEvalCase"] = []string{"runIDs", "caseID"}
	MethodParamNames["getEvalStep"] = []string{"stepID", "runID", "limit"}
	MethodParamNames["deleteEvalRun"] = []string{"runID"}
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
	default:
		return nil
	}
}

func (h *Handler) handleEvals(ctx context.Context, req *jsonrpc2.Request) (any, bool, error) {
	switch req.Method {
	case "getEvalAttributeDefinitions":
		res, err := h.getEvalAttributeDefinitions(ctx, req)
		return res, true, err
	case "searchEvalRunSummaries":
		res, err := h.searchEvalRunSummaries(ctx, req)
		return res, true, err
	case "getEvalRunView":
		res, err := h.getEvalRunView(ctx, req)
		return res, true, err
	case "getEvalCase":
		res, err := h.getEvalCase(ctx, req)
		return res, true, err
	case "getEvalStep":
		res, err := h.getEvalStep(ctx, req)
		return res, true, err
	case "deleteEvalRun":
		res, err := h.deleteEvalRun(ctx, req)
		return res, true, err
	case "clearEvals":
		res, err := h.clearEvals(ctx, req)
		return res, true, err
	default:
		return nil, false, nil
	}
}

// A map rather than a switch avoids matching Arrow-only cases as extra RPC
// method names in OpenRPC and parameter coverage checks.
func (h *Handler) readArrowEvals(ctx context.Context, method string, params json.RawMessage) (*arrowread.Result, bool, error) {
	readers := map[string]func(context.Context, json.RawMessage) (*arrowread.Result, error){
		"getEvalAttributeDefinitions": func(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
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
		},
		"searchEvalRunSummaries": func(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
			opts, err := parseSearchEvalRunSummariesParams(params)
			if err != nil {
				return nil, err
			}
			return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
				return evals.SearchRunSummariesArrow(ctx, db, opts)
			})
		},
		"getEvalRunView": func(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
			runID, query, err := parseGetEvalRunViewParams(params)
			if err != nil {
				return nil, err
			}
			return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
				return evals.GetRunViewArrow(ctx, db, runID, query)
			})
		},
		"getEvalCase": func(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
			runIDs, caseID, err := parseGetEvalCaseParams(params)
			if err != nil {
				return nil, err
			}
			return h.arrowRead(ctx, func(db *sql.DB) (*arrowread.Result, error) {
				return evals.GetCaseArrow(ctx, db, runIDs, caseID)
			})
		},
		"getEvalStep": func(ctx context.Context, params json.RawMessage) (*arrowread.Result, error) {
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
		},
	}
	read, ok := readers[method]
	if !ok {
		return nil, false, nil
	}
	res, err := read(ctx, params)
	return res, true, err
}

func (h *Handler) getEvalAttributeDefinitions(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	if err := validateNoParams(req.Params); err != nil {
		return nil, jsonrpc2.ErrInvalidParams
	}
	return handlerRead(ctx, h, func(db *sql.DB) (json.RawMessage, error) {
		return searchindex.DefinitionsJSON(ctx, db, "experiment", "")
	})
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
	var limit *int64
	if len(params) >= 5 && params[4] != nil {
		parsedLimit, limitErr := parseTimestampParam(params[4], "limit")
		if limitErr != nil {
			return evals.SearchRunSummariesOptions{}, limitErr
		}
		if parsedLimit < 1 {
			return evals.SearchRunSummariesOptions{}, fmt.Errorf("limit must be positive: %w", jsonrpc2.ErrInvalidParams)
		}
		limit = &parsedLimit
	}
	var sortSpec *search.Sort
	if len(params) >= 6 && params[5] != nil {
		rawSort, ok := params[5].(map[string]any)
		if !ok {
			return evals.SearchRunSummariesOptions{}, fmt.Errorf("sort must be an object: %w", jsonrpc2.ErrInvalidParams)
		}
		field, fieldOK := rawSort["field"].(string)
		direction, directionOK := rawSort["direction"].(string)
		if !fieldOK || !directionOK || len(rawSort) != 2 {
			return evals.SearchRunSummariesOptions{}, fmt.Errorf("sort must contain only string field and direction properties: %w", jsonrpc2.ErrInvalidParams)
		}
		sortSpec = &search.Sort{Field: field, Direction: direction}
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
	return h.clearSignal(ctx, evals.Clear, "Evals cleared successfully")
}
