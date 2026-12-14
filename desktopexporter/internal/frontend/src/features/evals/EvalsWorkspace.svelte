<script module lang="ts">
  import {
    getOperatorsForFieldType,
    type FieldDefinition,
  } from '@/search/model'
  import type { SearchDefinition } from '@/components/shared/Search/search-editor-api'

  function evalField(
    name: string,
    owner: 'experiment' | 'case' | 'result' | 'grade' | 'step',
    type: 'string' | 'int64' | 'float64' | 'boolean',
    description: string,
    enumValues?: readonly string[]
  ): FieldDefinition {
    const dot = name.indexOf('.')
    const path = dot >= 0 ? [name.slice(dot + 1)] : [name]
    return {
      owner,
      path,
      name,
      type,
      operators: getOperatorsForFieldType(type),
      description,
      enumValues,
    }
  }

  const EVALS_SEARCH_DEFINITION: SearchDefinition = {
    path: '/evals',
    label: 'evals',
    fields: [
      evalField('dataset', 'experiment', 'string', 'Dataset name for the run'),
      evalField('name', 'experiment', 'string', 'Run display name'),
      evalField(
        'source',
        'experiment',
        'string',
        'Evaluation harness or import format'
      ),
      evalField(
        'sourceEvalID',
        'experiment',
        'string',
        'Source evaluation identifier'
      ),
      evalField(
        'sourcePath',
        'experiment',
        'string',
        'Source file or directory path'
      ),
      evalField('model', 'experiment', 'string', 'Evaluated model identifier'),
      evalField('agent', 'experiment', 'string', 'Evaluated agent or harness'),
      evalField(
        'promptVariant',
        'experiment',
        'string',
        'Prompt or configuration variant'
      ),
      evalField(
        'costCurrency',
        'experiment',
        'string',
        'Recorded cost currency'
      ),
      evalField('cost', 'experiment', 'float64', 'Total recorded run cost'),
      evalField(
        'inputTokens',
        'experiment',
        'int64',
        'Total input tokens across the run'
      ),
      evalField(
        'outputTokens',
        'experiment',
        'int64',
        'Total output tokens across the run'
      ),
      evalField(
        'totalTokens',
        'experiment',
        'int64',
        'Total tokens across the run'
      ),
      evalField(
        'duration',
        'experiment',
        'int64',
        'Run duration (e.g. "30s", "500ms")'
      ),
      evalField('case.name', 'case', 'string', 'Test case display name'),
      evalField(
        'case.sourceCaseID',
        'case',
        'string',
        'Source benchmark test case identifier'
      ),
      evalField(
        'case.ordinal',
        'case',
        'int64',
        'Zero-based test case ordinal'
      ),
      evalField(
        'result.status',
        'result',
        'string',
        'Execution status on any test case result'
      ),
      evalField(
        'result.errorMessage',
        'result',
        'string',
        'Error message recorded on a test case result'
      ),
      evalField(
        'result.repeatIndex',
        'result',
        'int64',
        'Zero-based repeat index on a result'
      ),
      evalField(
        'result.ordinal',
        'result',
        'int64',
        'Zero-based result ordinal'
      ),
      evalField(
        'result.inputTokens',
        'result',
        'int64',
        'Input tokens on a test case result'
      ),
      evalField(
        'result.outputTokens',
        'result',
        'int64',
        'Output tokens on a test case result'
      ),
      evalField(
        'result.totalTokens',
        'result',
        'int64',
        'Total tokens on a test case result'
      ),
      evalField(
        'result.cost',
        'result',
        'float64',
        'Cost recorded on a test case result'
      ),
      evalField('grade.name', 'grade', 'string', 'Grader metric name'),
      evalField('grade.grader', 'grade', 'string', 'Grader verifier name'),
      evalField(
        'grade.explanation',
        'grade',
        'string',
        'Grader rationale or explanation text'
      ),
      evalField(
        'grade.passed',
        'grade',
        'boolean',
        'Boolean pass verdict recorded by a grader',
        ['true', 'false']
      ),
      evalField(
        'grade.score',
        'grade',
        'float64',
        'Numeric score recorded by a grader'
      ),
      evalField(
        'step.kind',
        'step',
        'string',
        'Step kind (model, tool, observation)'
      ),
      evalField('step.name', 'step', 'string', 'Step or tool name'),
      evalField('step.status', 'step', 'string', 'Execution status on a step'),
      evalField(
        'step.errorMessage',
        'step',
        'string',
        'Error message recorded on a step'
      ),
      evalField(
        'step.hasError',
        'step',
        'boolean',
        'Whether a step failed or returned an error status',
        ['true', 'false']
      ),
      evalField(
        'step.errorPattern',
        'step',
        'string',
        'Normalized first-line error pattern on a failing step'
      ),
      evalField(
        'step.ordinal',
        'step',
        'int64',
        'Zero-based step index within a result'
      ),
      evalField('step.inputTokens', 'step', 'int64', 'Input tokens on a step'),
      evalField(
        'step.outputTokens',
        'step',
        'int64',
        'Output tokens on a step'
      ),
      evalField('step.totalTokens', 'step', 'int64', 'Total tokens on a step'),
      evalField('step.cost', 'step', 'float64', 'Cost recorded on a step'),
    ],
    examples: [
      { label: 'Filter by dataset', query: 'dataset = "orca-bench-rca"' },
      { label: 'Filter by source tool', query: 'source = "harbor"' },
      { label: 'Find runs by model', query: 'model CONTAINS "gpt-5"' },
      { label: 'Find failed tool steps', query: 'step.status = "error"' },
      {
        label: 'Find failing tool calls',
        query: 'step.kind = "tool" AND step.hasError = true',
      },
      {
        label: 'Filter by failing tool name',
        query:
          'step.name = "grafana_query_prometheus" AND step.hasError = true',
      },
      { label: 'Find failing grades', query: 'grade.passed = false' },
    ],
  }

  function evalRunIdFromPath(path: string): string | null {
    const prefix = '/evals/'
    if (!path.startsWith(prefix)) return null
    const segment = path.slice(prefix.length).split('/')[0]
    if (!segment) return null
    try {
      return decodeURIComponent(segment)
    } catch {
      return null
    }
  }

  function setsEqual(
    left: ReadonlySet<string>,
    right: ReadonlySet<string>
  ): boolean {
    if (left.size !== right.size) return false
    for (const value of left) {
      if (!right.has(value)) return false
    }
    return true
  }
</script>

<script lang="ts">
  import { untrack } from 'svelte'
  import { SvelteMap, SvelteSet } from 'svelte/reactivity'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    ArrowDown01Icon,
    ChartScatterIcon,
    FilterIcon,
    Tag01Icon,
  } from '@hugeicons/core-free-icons'
  import IconButton from '@/components/shared/IconButton.svelte'
  import PageLayout from '@/components/shared/Layout/PageLayout.svelte'
  import SearchEditor from '@/components/shared/Search/SearchEditor.svelte'
  import type { SearchEditorAPI } from '@/components/shared/Search/search-editor-api'
  import ListHeaderControls from '@/components/shared/Search/ListHeaderControls.svelte'
  import ListFilter from '@/components/shared/Search/ListFilter.svelte'
  import DrawerSortControl, {
    type SortOption,
  } from '@/components/shared/Drawer/DrawerSortControl.svelte'
  import SignalDrawerFooter from '@/components/shared/Drawer/SignalDrawerFooter.svelte'
  import FieldGroup from '@/components/shared/Detail/FieldGroup.svelte'
  import FilterPopover from '@/components/shared/Toolbar/FilterPopover.svelte'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import OverviewSection from '@/components/shared/Layout/OverviewSection.svelte'
  import SignalFooter from '@/components/shared/Cards/SignalFooter.svelte'
  import { INGESTION_ISSUES_ID } from '@/components/shared/Import/IngestionIssues.svelte'
  import EvalDetails from '@/features/evals/Detail/EvalDetails.svelte'
  import EvalCompareDetails from '@/features/evals/Detail/EvalCompareDetails.svelte'
  import {
    resolveEvalSelection,
    type EvalDetailSelection,
    type EvalDetailTab,
    type EvalDetailTabRequest,
  } from '@/features/evals/Detail/eval-details'
  import EvalParetoChart from './EvalParetoChart.svelte'
  import type { OverviewCompareBaseOption } from './OverviewCompareBasePicker.svelte'
  import EvalDrawerFacetSection from './EvalDrawerFacetSection.svelte'
  import EvalRunCard from './EvalRunCard.svelte'
  import EvalRunTree from './EvalRunTree.svelte'
  import EvalCompareTree from './EvalCompareTree.svelte'
  import EvalStepIcon from './EvalStepIcon.svelte'
  import {
    buildEvalComparison,
    caseIDFromCompareRowID,
    compareCaseKey,
    compareCaseRowID,
    compareRunRowID,
    defaultEvalRunColor,
    parseCompareRowID,
    resolveCompareSelection,
    resolveCompareTargetRunID,
    assignEvalRunColors,
    EVAL_COLOR_SCOPE,
    swapCompareBase,
    uncheckCompareRun,
    type EvalCompareModel,
    type EvalCompareSelectionResolution,
  } from './eval-compare'
  import {
    compareEvalRuns,
    evalRunDisplayNames,
    type EvalRunSortColumn,
    type EvalSortDirection,
  } from './eval-format'
  import type {
    EvalFocusedStep,
    EvalStepJumpRequest,
    EvalUserSelectedStep,
  } from './eval-steps'
  import {
    EMPTY_STEP_ERROR_SELECTION,
    collectMatchedStepIDs,
    evalStepToolKey,
    formatErrorPatternFacetTitle,
    formatToolErrorFacetTitle,
    hasActiveStepErrorFilter,
    readEvalDrawerStepErrorFilters,
    setEvalDrawerStepErrorFilter,
    type EvalStepErrorSelection,
  } from './eval-step-error-filters'
  import {
    readStoredEvalTableColumns,
    resultStepCount,
    writeStoredEvalTableColumns,
  } from './eval-tree'
  import {
    applyAnnotationOverlayToCaseDetail,
    applyAnnotationOverlayToRunDetail,
    applyAnnotationOverlayToRunSummaries,
    buildTagSuggestions,
    evalAnnotationTargetKey,
    formatEvalAnnotationError,
    resolveAnnotationEvaluation,
    type EvalAnnotationDraftTarget,
    type EvalAnnotationHandlers,
    type EvalAnnotationOverlayEntry,
    type EvalAnnotationTargetStatus,
    type EvalTagSuggestion,
  } from './eval-annotations'
  import { floatingTooltip } from './floating-tooltip'
  import {
    collectEvalRunSummaryFacets,
    filterEvalRunSummaries,
    hasActiveRunSummaryFilters,
    mergeSelectedRunFacetCounts,
    mergeSelectedRunTagFacets,
    type EvalRunSummaryFilterCriteria,
  } from './eval-run-filters'
  import {
    MAX_COMPARE_RUNS,
    buildOverviewLegendModel,
    buildParetoScatterData,
    defaultParetoXMetric,
    filterOverviewRunsByLegend,
    formatOverviewSliceValueSummary,
    resolveBrushedCompareSelection,
    resolveLegendFamilyClick,
    resolveOverviewDatasetScope,
    type EvalOverviewXMetric,
    type EvalOverviewXScaleMode,
    type EvalOverviewYMetric,
  } from './eval-overview'
  import { createRead, createReadMap } from '@/services/reads'
  import { graphColorOverrides } from '@/state/graph-color-overrides.svelte'
  import { overviewPreference } from '@/state/overview-preference.svelte'
  import { themeSignal } from '@/state/theme.svelte'
  import { confirmDeleteAll } from '@/utils/confirm-delete'
  import { getNavigationCounts } from '@/contexts/navigation-counts.svelte'
  import { createPageReadGroup } from '@/contexts/page-read-group.svelte'
  import { getRouteContext } from '@/contexts/route-context.svelte'
  import {
    buildSearch,
    navigate,
    readRoute,
    withQueryPatch,
    type HistoryMode,
  } from '@/route'
  import { telemetryAPI } from '@/services/telemetry-service'
  import type { ParsedSearchRequest, QueryNode } from '@/search/model'
  import type {
    EvalCase,
    EvalCaseDetail,
    EvalDatasetOverview,
    EvalResult,
    EvalRunDetail,
    EvalRunSummary,
    EvalStep,
    EvalStepDetail,
    EvalStepErrorFacets,
    EvalTagListResult,
    EvalToolErrorFacet,
  } from '@/types/eval-types'
  import type { ImportFailure } from '@/types/import-types'

  type EvalRunSortPreference = {
    readonly column: EvalRunSortColumn
    readonly direction: EvalSortDirection
  }

  const EVAL_RUN_SORT_STORAGE_KEY = 'odv.evalRunSort'
  const DEFAULT_EVAL_RUN_SORT: EvalRunSortPreference = {
    column: 'passRate',
    direction: 'desc',
  }

  function parseStoredRunSortColumn(value: string): EvalRunSortColumn | null {
    switch (value) {
      case 'started':
      case 'dataset':
      case 'duration':
      case 'passRate':
        return value
      default:
        return null
    }
  }

  function parseStoredRunSortDirection(
    value: string
  ): EvalSortDirection | null {
    switch (value) {
      case 'asc':
      case 'desc':
        return value
      default:
        return null
    }
  }

  function readStoredRunSort(): EvalRunSortPreference {
    if (typeof localStorage === 'undefined') return DEFAULT_EVAL_RUN_SORT
    try {
      const raw = localStorage.getItem(EVAL_RUN_SORT_STORAGE_KEY)
      if (!raw) return DEFAULT_EVAL_RUN_SORT
      const sep = raw.indexOf(':')
      if (sep <= 0) return DEFAULT_EVAL_RUN_SORT
      const column = parseStoredRunSortColumn(raw.slice(0, sep))
      const direction = parseStoredRunSortDirection(raw.slice(sep + 1))
      if (!column || !direction) return DEFAULT_EVAL_RUN_SORT
      return { column, direction }
    } catch {
      return DEFAULT_EVAL_RUN_SORT
    }
  }

  function persistRunSort(
    column: EvalRunSortColumn,
    direction: EvalSortDirection
  ) {
    if (typeof localStorage === 'undefined') return
    try {
      localStorage.setItem(EVAL_RUN_SORT_STORAGE_KEY, `${column}:${direction}`)
    } catch {
      // A full or blocked store costs persistence, not sorting interaction.
    }
  }

  const SORT_OPTIONS: SortOption<EvalRunSortColumn>[] = [
    {
      value: 'started',
      label: 'Start Time',
      description: 'Sort runs by start or import time',
    },
    {
      value: 'duration',
      label: 'Duration',
      description: 'Sort runs by total duration',
    },
    {
      value: 'dataset',
      label: 'Dataset',
      description: 'Sort runs by dataset name',
    },
    {
      value: 'passRate',
      label: 'Pass Rate',
      description: 'Sort runs by pass rate or primary score',
    },
  ]

  let {
    importFailure = null,
    onViewIssue,
  }: {
    importFailure?: ImportFailure | null
    onViewIssue?: (event: MouseEvent) => void
  } = $props()

  const routeContext = getRouteContext()
  const totals = getNavigationCounts()
  const readGroup = createPageReadGroup(() => refreshWorkspace())

  const listRead = createRead<EvalRunSummary[]>({
    group: readGroup,
    formatError: () => 'Could not load evaluation runs.',
  })

  const runDetailRead = createRead<EvalRunDetail>({
    group: readGroup,
    formatError: () => 'Could not load the selected evaluation run.',
  })

  type CaseDetailTarget = {
    readonly key: string
    readonly runIDs: readonly string[]
    readonly caseID: string
  }

  function hydrateRunForCase(
    run: EvalRunDetail,
    detail: EvalCaseDetail
  ): EvalRunDetail {
    const fullCase = detail.casesByRunID.get(run.id)
    const runInfo = detail.runs.find(r => r.runID === run.id)
    let nextCases = run.cases
    if (fullCase) {
      const detailKey = compareCaseKey(fullCase)
      let matched = false
      nextCases = run.cases.map(tc => {
        if (tc.id === fullCase.id || compareCaseKey(tc) === detailKey) {
          matched = true
          return {
            ...fullCase,
            id: tc.id,
            compareKey: fullCase.compareKey ?? tc.compareKey,
            localTags: fullCase.localTags ?? tc.localTags,
            localNote:
              fullCase.localNote !== undefined
                ? fullCase.localNote
                : tc.localNote,
          }
        }
        return tc
      })
      if (!matched) {
        nextCases = [...run.cases, fullCase]
      }
    }
    return {
      ...run,
      traceId: run.traceId ?? runInfo?.traceId ?? null,
      spanId: run.spanId ?? runInfo?.spanId ?? null,
      config: run.config ?? runInfo?.config ?? null,
      metadata: run.metadata ?? runInfo?.metadata ?? null,
      cases: nextCases,
    }
  }

  const compareRunReads = createReadMap<string, EvalRunDetail>({
    group: readGroup,
    formatError: () => 'Could not load compared evaluation run.',
  })

  const caseDetailRead = createRead<EvalCaseDetail>({
    group: readGroup,
    formatError: () => 'Could not load test case details.',
  })

  const tagListRead = createRead<EvalTagListResult>({
    group: readGroup,
    formatError: () => 'Could not load local tag suggestions.',
  })

  const annotationOverlays = new SvelteMap<string, EvalAnnotationOverlayEntry>()
  const tagPendingKeys = new SvelteSet<string>()
  const notePendingKeys = new SvelteSet<string>()
  const tagErrorByKey = new SvelteMap<string, string>()
  const noteErrorByKey = new SvelteMap<string, string>()
  const savedNoteKeys = new SvelteSet<string>()
  const tagMutationSeq = new Map<string, number>()
  const noteMutationSeq = new Map<string, number>()
  const noteSavedTimers = new Map<string, ReturnType<typeof setTimeout>>()
  let tagSuggestionsNonce = $state(0)

  $effect(() => {
    return () => {
      for (const timer of noteSavedTimers.values()) {
        clearTimeout(timer)
      }
      noteSavedTimers.clear()
    }
  })

  const datasetErrorFacetsRead = createRead<EvalStepErrorFacets>({
    group: readGroup,
    formatError: () => 'Could not load step error filters.',
  })

  const overviewRead = createRead<EvalDatasetOverview>({
    group: readGroup,
    formatError: () => 'Could not load dataset overview.',
  })

  const treeErrorFacetsRead = createRead<EvalStepErrorFacets>({
    group: readGroup,
    formatError: () => 'Could not load step error facets.',
  })

  const stepHydrationReads = createReadMap<string, EvalCaseDetail>({
    group: null,
    formatError: () => 'Could not load step details.',
  })

  const stepPayloadReads = createReadMap<string, EvalStepDetail>({
    group: null,
    formatError: () => 'Could not load step details.',
  })

  type HydratedStepsMap = ReadonlyMap<
    string,
    ReadonlyMap<string, ReadonlyMap<string, readonly EvalStep[]>>
  >

  function applyHydratedSteps(
    run: EvalRunDetail,
    hydratedByRun: HydratedStepsMap
  ): EvalRunDetail {
    const forRun = hydratedByRun.get(run.id)
    if (!forRun || forRun.size === 0) return run
    let changed = false
    const nextCases = run.cases.map(tc => {
      const forCase = forRun.get(tc.id)
      if (!forCase || forCase.size === 0) return tc
      let caseChanged = false
      const nextResults = tc.results.map(res => {
        if (res.steps.length > 0) return res
        const cachedSteps = forCase.get(res.id)
        const expectedCount = resultStepCount(res)
        if (
          !cachedSteps ||
          cachedSteps.length === 0 ||
          cachedSteps.length !== expectedCount
        ) {
          return res
        }
        caseChanged = true
        return { ...res, steps: cachedSteps }
      })
      if (!caseChanged) return tc
      changed = true
      return { ...tc, results: nextResults }
    })
    return changed ? { ...run, cases: nextCases } : run
  }

  function encodedPairKey(left: string, right: string): string {
    return `${encodeURIComponent(left)}:${encodeURIComponent(right)}`
  }

  function pairKeyMatchesFirst(key: string, expectedFirst: string): boolean {
    const colon = key.indexOf(':')
    if (colon === -1) return false
    try {
      return decodeURIComponent(key.slice(0, colon)) === expectedFirst
    } catch {
      return false
    }
  }

  function parsePairKey(
    key: string
  ): { readonly first: string; readonly second: string } | null {
    const colon = key.indexOf(':')
    if (colon === -1) return null
    try {
      return {
        first: decodeURIComponent(key.slice(0, colon)),
        second: decodeURIComponent(key.slice(colon + 1)),
      }
    } catch {
      return null
    }
  }

  const initialRunSort = readStoredRunSort()
  let sortColumn = $state<EvalRunSortColumn>(initialRunSort.column)
  let sortDirection = $state<EvalSortDirection>(initialRunSort.direction)
  let submittedRequest = $state.raw<ParsedSearchRequest | null>(null)
  let actionError = $state<string | null>(null)
  let displayedRun = $state.raw<EvalRunDetail | null>(null)
  let hydratedStepsByRun = $state.raw<HydratedStepsMap>(new Map())
  const initialColumnOverrides = readStoredEvalTableColumns()
  const disabledDefaultColumnIDs = new SvelteSet<string>(
    initialColumnOverrides.disabled
  )
  const enabledOptionalColumnIDs = new SvelteSet<string>(
    initialColumnOverrides.enabled
  )

  function persistColumnOverrides() {
    writeStoredEvalTableColumns({
      disabled: [...disabledDefaultColumnIDs],
      enabled: [...enabledOptionalColumnIDs],
    })
  }
  const MAX_HYDRATED_STEP_PAYLOADS = 200
  let hydratedStepPayloads = $state.raw<ReadonlyMap<string, EvalStepDetail>>(
    new Map()
  )
  const stepPayloadAccess = new Set<string>()
  type BatchQueueState = { token: number; active: number }
  let batchQueueState: BatchQueueState = { token: 0, active: 0 }
  const hydrationSignatures = new Map<string, string>()
  const pendingBatchPairs: {
    readonly runID: string
    readonly caseID: string
  }[] = []
  const queuedBatchKeys = new Set<string>()
  let workspaceJumpNonce = 0
  let workspaceFocusNonce = 0
  let workspaceDetailTabNonce = 0
  let activeStepJump = $state.raw<EvalStepJumpRequest | null>(null)
  let singleFocusedStep = $state.raw<EvalFocusedStep | null>(null)
  let compareFocusedStep = $state.raw<EvalFocusedStep | null>(null)
  let filterSingleFocus = $state.raw<EvalFocusedStep | null>(null)
  let filterCompareFocus = $state.raw<EvalFocusedStep | null>(null)
  let singleTabRequest = $state.raw<EvalDetailTabRequest | null>(null)
  let compareTabRequest = $state.raw<EvalDetailTabRequest | null>(null)
  let singleStepErrorSelection = $state.raw<EvalStepErrorSelection>(
    EMPTY_STEP_ERROR_SELECTION
  )
  let compareStepErrorSelection = $state.raw<EvalStepErrorSelection>(
    EMPTY_STEP_ERROR_SELECTION
  )
  let displayedTreeFacets = $state.raw<{
    readonly key: string
    readonly facets: EvalStepErrorFacets
  } | null>(null)
  let displayedDatasetFacets = $state.raw<{
    readonly scopeKey: string
    readonly facets: EvalStepErrorFacets
  } | null>(null)
  let treeFacetRefreshNonce = $state(0)
  let lastTreeFacetRefreshNonce = 0
  let searchEditorAPI = $state<SearchEditorAPI | null>(null)
  let searchEditorText = $state('')
  let draftDrawerQuery = $state('')
  let drawerToolSearch = $state('')
  let drawerPatternSearch = $state('')
  let drawerLocalTagSearch = $state('')
  let drawerFilterOpenNonce = $state(0)
  let lastTreeFacetReqKey = ''
  let lastTreeFacetRunRef: EvalRunDetail | null = null
  let activePayloadReadKey = $state<string | null>(null)
  let suppressedSingleSyncKey: string | null = null
  let suppressedCompareSyncKey: string | null = null
  let displayedBubbleStep: EvalUserSelectedStep | null = null
  let runTreeRef: EvalRunTree | undefined = $state()
  let compareTreeRef: EvalCompareTree | undefined = $state()
  let displayedCase = $state.raw<{
    readonly key: string
    readonly detail: EvalCaseDetail
  } | null>(null)
  let selectedTreeRowID = $state<string | null>(null)
  let compareMode = $state(false)
  let compareTargetIDs = $state<string[]>([])
  let hoveredRunID = $state<string | null>(null)
  const EMPTY_COMPARE_RUN_IDS: readonly string[] = []
  let selectedCompareRowID = $state<string | null>(null)
  let focusedCompareTargetRunID = $state<string | null>(null)
  let showCompareBackdrops = $state(true)
  overviewPreference.syncFromStorage()
  let overviewOpen = $derived(overviewPreference.open)
  let paretoYMetric = $state<EvalOverviewYMetric>('passPowK')
  let paretoXMetricOverride = $state<EvalOverviewXMetric | null>(null)
  let paretoXScaleOverrides = $state<{
    cost: EvalOverviewXScaleMode | null
    tokens: EvalOverviewXScaleMode | null
    duration: EvalOverviewXScaleMode | null
  }>({ cost: null, tokens: null, duration: null })
  let displayedOverview = $state.raw<EvalDatasetOverview | null>(null)
  let displayedOverviewScopeKey = ''
  let lastOverviewRequestKey = ''
  let datasetSearch = $state('')
  let initialFetchTriggered = false
  let lastCaseRequestKey = ''

  const selectedDatasets = new SvelteSet<string>()
  const draftDatasets = new SvelteSet<string>()
  const knownDatasets = new SvelteSet<string>()
  const selectedModels = new SvelteSet<string>()
  const draftModels = new SvelteSet<string>()
  const selectedAgents = new SvelteSet<string>()
  const draftAgents = new SvelteSet<string>()
  const selectedSources = new SvelteSet<string>()
  const draftSources = new SvelteSet<string>()
  const selectedRunLocalTags = new SvelteSet<string>()
  const draftRunLocalTags = new SvelteSet<string>()
  let filterRunHasNote = $state(false)
  let draftRunHasNote = $state(false)

  let hydratedDetailsByID = $derived.by(
    (): ReadonlyMap<string, EvalRunDetail> => {
      const map = new Map<string, EvalRunDetail>()
      if (displayedRun) {
        map.set(displayedRun.id, displayedRun)
      }
      for (const targetID of compareTargetIDs) {
        const data = compareRunReads.get(targetID)?.data
        if (data) map.set(data.id, data)
      }
      return map
    }
  )

  function sameStringList(
    left: readonly string[],
    right: readonly string[]
  ): boolean {
    if (left.length !== right.length) return false
    for (let i = 0; i < right.length; i += 1) {
      if (left[i] !== right[i]) return false
    }
    return true
  }

  let rawRuns = $derived(listRead.data ?? [])

  let runs = $derived(
    annotationOverlays.size === 0
      ? rawRuns
      : applyAnnotationOverlayToRunSummaries(
          rawRuns,
          hydratedDetailsByID,
          annotationOverlays
        )
  )

  let rawRunFacets = $derived(collectEvalRunSummaryFacets(runs))

  let runSummaryCriteria = $derived<EvalRunSummaryFilterCriteria>({
    models: selectedModels,
    agents: selectedAgents,
    sources: selectedSources,
    localTags: selectedRunLocalTags,
    hasNote: filterRunHasNote,
  })

  let hasRunSummaryFilters = $derived(
    hasActiveRunSummaryFilters(runSummaryCriteria)
  )

  let filteredRuns = $derived(filterEvalRunSummaries(runs, runSummaryCriteria))

  let sortedRuns = $derived(
    filteredRuns.sort((left, right) =>
      compareEvalRuns(left, right, sortColumn, sortDirection)
    )
  )

  let runDisplayNames = $derived(evalRunDisplayNames(sortedRuns))

  let datasetChoices = $derived.by(() => {
    const merged = new Set<string>([
      ...knownDatasets,
      ...selectedDatasets,
      ...draftDatasets,
    ])
    for (const run of runs) {
      const ds = run.dataset.trim()
      if (ds) merged.add(ds)
    }
    return [...merged].sort((a, b) =>
      a.localeCompare(b, undefined, { numeric: true })
    )
  })

  let visibleDatasets = $derived(
    datasetChoices.filter(
      dataset =>
        draftDatasets.has(dataset) ||
        dataset.toLowerCase().includes(datasetSearch.toLowerCase())
    )
  )

  function parseCompareQueryParam(
    raw: string | undefined,
    baseID: string | null
  ): string[] {
    if (!raw) return []
    const out: string[] = []
    for (const part of raw.split(',')) {
      let decoded: string
      try {
        decoded = decodeURIComponent(part).trim()
      } catch {
        continue
      }
      if (!decoded || decoded === baseID || out.includes(decoded)) continue
      out.push(decoded)
      if (out.length >= MAX_COMPARE_RUNS - 1) break
    }
    return out
  }

  function serializeCompareQueryParam(
    targetIDs: readonly string[]
  ): string | null {
    return targetIDs.length > 0
      ? targetIDs.map(encodeURIComponent).join(',')
      : null
  }

  let selectedRunID = $derived(evalRunIdFromPath(routeContext.route.path))
  let routeCompareTargetIDs = $derived(
    parseCompareQueryParam(routeContext.route.query.compare, selectedRunID)
  )

  let activeDatasetForOverview = $derived.by(() => {
    if (displayedRun?.dataset.trim()) {
      return displayedRun.dataset.trim()
    }
    if (selectedRunID) {
      const selected = sortedRuns.find(r => r.id === selectedRunID)
      if (selected?.dataset.trim()) return selected.dataset.trim()
    }
    return sortedRuns[0]?.dataset.trim() ?? null
  })

  let prevOverviewDatasetScope: ReturnType<
    typeof resolveOverviewDatasetScope
  > | null = null
  let overviewDatasetScope = $derived.by(() => {
    const next = resolveOverviewDatasetScope(
      sortedRuns,
      [...selectedDatasets],
      activeDatasetForOverview
    )
    if (
      prevOverviewDatasetScope &&
      prevOverviewDatasetScope.title === next.title &&
      sameStringList(
        prevOverviewDatasetScope.activeDatasets,
        next.activeDatasets
      ) &&
      sameStringList(
        prevOverviewDatasetScope.availableSwitchDatasets,
        next.availableSwitchDatasets
      )
    ) {
      return prevOverviewDatasetScope
    }
    prevOverviewDatasetScope = next
    return next
  })

  let prevOverviewRuns: readonly EvalRunSummary[] | null = null
  let overviewRuns = $derived.by(() => {
    const scope = new Set(overviewDatasetScope.activeDatasets)
    const next =
      scope.size === 0
        ? sortedRuns
        : sortedRuns.filter(run => scope.has(run.dataset.trim()))
    if (
      prevOverviewRuns &&
      prevOverviewRuns.length === next.length &&
      prevOverviewRuns.every((run, idx) => run === next[idx])
    ) {
      return prevOverviewRuns
    }
    prevOverviewRuns = next
    return next
  })

  let selectedIndex = $derived(
    selectedRunID === null
      ? -1
      : sortedRuns.findIndex(run => run.id === selectedRunID)
  )

  let effectiveRun = $derived(
    displayedRun
      ? applyAnnotationOverlayToRunDetail(
          applyHydratedSteps(displayedRun, hydratedStepsByRun),
          annotationOverlays
        )
      : null
  )

  let rawSingleSelection = $derived(
    compareMode ? null : resolveEvalSelection(effectiveRun, selectedTreeRowID)
  )

  let comparableSet = $derived(new Set(displayedRun?.comparableRunIDs ?? []))

  let prevColorOrderRunIDs: readonly string[] | null = null
  let colorOrderRunIDs = $derived.by(() => {
    const ids = new Set<string>()
    for (const run of runs) {
      ids.add(run.id)
    }
    if (displayedRun) ids.add(displayedRun.id)
    for (const id of compareTargetIDs) {
      ids.add(id)
    }
    const next = [...ids].sort((a, b) => a.localeCompare(b))
    if (prevColorOrderRunIDs && sameStringList(prevColorOrderRunIDs, next)) {
      return prevColorOrderRunIDs
    }
    prevColorOrderRunIDs = next
    return next
  })

  let modelsByRunID = $derived.by((): ReadonlyMap<string, string | null> => {
    const map = new Map<string, string | null>()
    for (const run of runs) {
      map.set(run.id, run.model)
    }
    if (displayedRun) {
      map.set(displayedRun.id, displayedRun.model)
    }
    for (const targetID of compareTargetIDs) {
      const data = compareRunReads.get(targetID)?.data
      if (data) {
        map.set(data.id, data.model)
      }
    }
    return map
  })

  let prevResolvedRunColors: ReadonlyMap<string, string> | null = null
  let resolvedRunColors = $derived.by(() => {
    const theme = themeSignal.value
    const overrides = new Map<string, string>()
    for (const id of colorOrderRunIDs) {
      const override = graphColorOverrides.get(EVAL_COLOR_SCOPE, id)
      if (override) overrides.set(id, override.color)
    }
    const next = assignEvalRunColors(
      colorOrderRunIDs,
      theme,
      overrides,
      modelsByRunID
    )
    if (
      prevResolvedRunColors &&
      prevResolvedRunColors.size === next.size &&
      [...next].every(([id, color]) => prevResolvedRunColors?.get(id) === color)
    ) {
      return prevResolvedRunColors
    }
    prevResolvedRunColors = next
    return next
  })

  let prevParetoComparedRunIDs: readonly string[] | null = null
  let paretoComparedRunIDs = $derived.by((): readonly string[] => {
    if (!compareMode || !displayedRun) {
      return EMPTY_COMPARE_RUN_IDS
    }
    const next = [displayedRun.id, ...compareTargetIDs]
    if (
      prevParetoComparedRunIDs &&
      sameStringList(prevParetoComparedRunIDs, next)
    ) {
      return prevParetoComparedRunIDs
    }
    prevParetoComparedRunIDs = next
    return next
  })

  $effect(() => {
    if (
      hoveredRunID !== null &&
      !sortedRuns.some(run => run.id === hoveredRunID)
    ) {
      hoveredRunID = null
    }
  })

  const hiddenLegendFamilies = new SvelteSet<string>()
  const selectedReasoningLevels = new SvelteSet<string>()
  const selectedPromptVariants = new SvelteSet<string>()
  let lastLegendDatasetScope = ''

  function clearLegendFilters() {
    hiddenLegendFamilies.clear()
    selectedReasoningLevels.clear()
    selectedPromptVariants.clear()
  }

  function handleLegendFamilyClick(familyKey: string) {
    const row = overviewLegendModel.families.find(
      candidate => candidate.key === familyKey
    )
    if (!row || row.disabled) return
    const next = resolveLegendFamilyClick(
      overviewLegendModel.families.map(candidate => candidate.key),
      hiddenLegendFamilies,
      familyKey
    )
    copyStringSet(next, hiddenLegendFamilies)
  }

  let overviewCompareBaseOptions = $derived.by(
    (): readonly OverviewCompareBaseOption[] => {
      if (!compareMode || paretoComparedRunIDs.length < 2) return []
      return paretoComparedRunIDs.map(id => {
        const summary = runs.find(run => run.id === id)
        const detailName =
          displayedRun?.id === id
            ? displayedRun.name
            : compareRunReads.get(id)?.data?.name
        const label =
          runDisplayNames.get(id) ?? summary?.name ?? detailName ?? id
        const color =
          resolvedRunColors.get(id) ??
          defaultEvalRunColor(id, themeSignal.value, modelsByRunID.get(id))
        return { id, label, color }
      })
    }
  )

  let overviewLegendModel = $derived(
    buildOverviewLegendModel({
      runs: overviewRuns,
      yMetric: paretoYMetric,
      sliceFilter: {
        reasoningLevels: selectedReasoningLevels,
        promptVariants: selectedPromptVariants,
      },
      colorMap: resolvedRunColors,
      theme: themeSignal.value,
    })
  )

  let reasoningValueSummary = $derived(
    formatOverviewSliceValueSummary(
      overviewLegendModel.reasoningLevels,
      selectedReasoningLevels,
      {
        totalRunCount: overviewRuns.length,
        levelCounts: overviewLegendModel.reasoningCounts,
      }
    )
  )

  let promptValueSummary = $derived(
    formatOverviewSliceValueSummary(
      overviewLegendModel.promptLevels,
      selectedPromptVariants,
      {
        totalRunCount: overviewRuns.length,
        levelCounts: overviewLegendModel.promptCounts,
      }
    )
  )

  $effect.pre(() => {
    const scopeTitle = overviewDatasetScope.title
    const model = overviewLegendModel
    const loaded = !(listRead.pending && listRead.data === undefined)
    untrack(() => {
      if (scopeTitle !== lastLegendDatasetScope) {
        lastLegendDatasetScope = scopeTitle
        clearLegendFilters()
        return
      }
      if (!loaded) return
      const validFamilies = new Set(model.families.map(f => f.key))
      const staleFamilies: string[] = []
      for (const key of hiddenLegendFamilies) {
        if (!validFamilies.has(key)) staleFamilies.push(key)
      }
      for (const key of staleFamilies) {
        hiddenLegendFamilies.delete(key)
      }
      const validReasoning = new Set(model.reasoningLevels)
      const staleReasoning: string[] = []
      for (const level of selectedReasoningLevels) {
        if (!validReasoning.has(level)) staleReasoning.push(level)
      }
      for (const level of staleReasoning) {
        selectedReasoningLevels.delete(level)
      }
      const validPrompt = new Set(model.promptLevels)
      const stalePrompts: string[] = []
      for (const prompt of selectedPromptVariants) {
        if (!validPrompt.has(prompt)) stalePrompts.push(prompt)
      }
      for (const prompt of stalePrompts) {
        selectedPromptVariants.delete(prompt)
      }
    })
  })

  let isLegendFiltered = $derived(
    hiddenLegendFamilies.size > 0 ||
      selectedReasoningLevels.size > 0 ||
      selectedPromptVariants.size > 0
  )

  let visibleOverviewRuns = $derived(
    filterOverviewRunsByLegend(overviewRuns, {
      hiddenFamilies: hiddenLegendFamilies,
      reasoningLevels: selectedReasoningLevels,
      promptVariants: selectedPromptVariants,
    })
  )

  let effectiveParetoXMetric = $derived(
    paretoXMetricOverride ?? defaultParetoXMetric(overviewRuns)
  )

  let paretoScatter = $derived(
    buildParetoScatterData({
      runs: visibleOverviewRuns,
      yMetric: paretoYMetric,
      xMetric: effectiveParetoXMetric,
      colorMap: resolvedRunColors,
      theme: themeSignal.value,
    })
  )

  let loadedTargetRuns = $derived(
    compareTargetIDs.flatMap(id => {
      if (id === effectiveRun?.id) return []
      const data = compareRunReads.get(id)?.data
      return data
        ? [
            applyAnnotationOverlayToRunDetail(
              applyHydratedSteps(data, hydratedStepsByRun),
              annotationOverlays
            ),
          ]
        : []
    })
  )

  let compareModel = $derived(
    compareMode && effectiveRun && loadedTargetRuns.length > 0
      ? buildEvalComparison(effectiveRun, loadedTargetRuns)
      : null
  )

  let activeCompareNonBaseRunIDs = $derived(
    compareModel
      ? compareModel.targetRuns.map(run => run.id)
      : EMPTY_COMPARE_RUN_IDS
  )

  let rawCompareSelection = $derived(
    compareMode
      ? resolveCompareSelection(compareModel, selectedCompareRowID)
      : null
  )

  let activeCompareTargetRunID = $derived.by(() => {
    if (!compareMode || !compareModel) return null
    const parsed = parseCompareRowID(selectedCompareRowID)
    if (
      parsed &&
      (parsed.kind === 'run' ||
        parsed.kind === 'repeat' ||
        parsed.kind === 'step') &&
      parsed.runID !== compareModel.baseRun.id &&
      compareModel.targetRuns.some(run => run.id === parsed.runID)
    ) {
      return parsed.runID
    }
    if (
      focusedCompareTargetRunID &&
      compareModel.targetRuns.some(run => run.id === focusedCompareTargetRunID)
    ) {
      return focusedCompareTargetRunID
    }
    return selectedCompareRowID
      ? resolveCompareTargetRunID(compareModel, selectedCompareRowID)
      : (compareModel.targetRuns[0]?.id ?? null)
  })

  let activeCompareTargetIndex = $derived(
    activeCompareTargetRunID !== null
      ? activeCompareNonBaseRunIDs.indexOf(activeCompareTargetRunID)
      : -1
  )

  let selectedCompareRepeatOrdinal = $derived.by((): number | null => {
    if (!compareModel || !selectedCompareRowID) return null
    const parsed = parseCompareRowID(selectedCompareRowID)
    if (!parsed || (parsed.kind !== 'repeat' && parsed.kind !== 'step')) {
      return null
    }
    const modelRow = compareModel.rows.find(r => r.caseID === parsed.caseID)
    const entry = modelRow?.entriesByRunID.get(parsed.runID)
    const results = entry?.evalCase.results ?? []
    const resultIdx = results.findIndex(r => r.id === parsed.resultID)
    if (resultIdx < 0) return null
    if (parsed.kind === 'step' && results.length <= 1) return null
    return (results[resultIdx]!.repeatIndex ?? resultIdx) + 1
  })

  let showEvalPageFooter = $derived(
    !compareMode || activeCompareNonBaseRunIDs.length > 1
  )

  function selectCompareTargetAt(nextIndex: number) {
    if (activeCompareNonBaseRunIDs.length === 0) return
    const clamped = Math.max(
      0,
      Math.min(activeCompareNonBaseRunIDs.length - 1, nextIndex)
    )
    const nextRunID = activeCompareNonBaseRunIDs[clamped]
    if (!nextRunID || nextRunID === activeCompareTargetRunID) return
    handleSelectCompareTargetRun(nextRunID)
  }

  let activeCaseTarget = $derived.by((): CaseDetailTarget | null => {
    if (compareMode) {
      if (!compareModel || !selectedCompareRowID) return null
      const selectedCaseID = caseIDFromCompareRowID(selectedCompareRowID)
      const targetCaseID =
        selectedCaseID ??
        (rawCompareSelection?.kind === 'compare'
          ? rawCompareSelection.row.caseID
          : rawCompareSelection?.selection.evalCase.id) ??
        null
      if (!targetCaseID) return null
      const matchedRow = compareModel.rows.find(r => r.caseID === targetCaseID)
      const resolvedCaseID = matchedRow?.caseID ?? targetCaseID
      const runIDs = activeCompareTargetRunID
        ? [compareModel.baseRun.id, activeCompareTargetRunID]
        : [compareModel.baseRun.id]
      return {
        key: `cmp:${runIDs.map(encodeURIComponent).join(',')}:${encodeURIComponent(resolvedCaseID)}`,
        runIDs,
        caseID: resolvedCaseID,
      }
    }
    if (rawSingleSelection) {
      const runID = rawSingleSelection.run.id
      const caseID = rawSingleSelection.evalCase.id
      return {
        key: `single:${encodedPairKey(runID, caseID)}`,
        runIDs: [runID],
        caseID,
      }
    }
    return null
  })

  let resolvedCaseDetail = $derived.by(() => {
    if (!activeCaseTarget || displayedCase?.key !== activeCaseTarget.key) {
      return null
    }
    const evalName = resolveAnnotationEvaluation(
      rawSingleSelection?.run.dataset ??
        compareModel?.baseRun.dataset ??
        effectiveRun?.dataset
    )
    return applyAnnotationOverlayToCaseDetail(
      displayedCase.detail,
      evalName,
      annotationOverlays
    )
  })

  let detailSelection = $derived.by((): EvalDetailSelection | null => {
    if (compareMode || !rawSingleSelection || !resolvedCaseDetail) return null
    const hydratedRun = hydrateRunForCase(
      rawSingleSelection.run,
      resolvedCaseDetail
    )
    const hydratedCase = resolvedCaseDetail.casesByRunID.get(
      rawSingleSelection.run.id
    )
    if (!hydratedCase) return null
    if (rawSingleSelection.kind === 'case') {
      return {
        kind: 'case',
        run: hydratedRun,
        evalCase: hydratedCase,
        caseIndex: rawSingleSelection.caseIndex,
      }
    }
    if (
      rawSingleSelection.kind === 'repeat' ||
      hydratedCase.results.length > 1
    ) {
      const targetResultID = rawSingleSelection.result.id
      const resultIdx = hydratedCase.results.findIndex(
        r => r.id === targetResultID
      )
      const fallbackIdx =
        rawSingleSelection.kind === 'repeat'
          ? rawSingleSelection.repeatIndex
          : 0
      const hydratedResult =
        (resultIdx >= 0 ? hydratedCase.results[resultIdx] : undefined) ??
        hydratedCase.results[fallbackIdx]
      if (!hydratedResult) return null
      return {
        kind: 'repeat',
        run: hydratedRun,
        evalCase: hydratedCase,
        caseIndex: rawSingleSelection.caseIndex,
        result: hydratedResult,
        repeatIndex:
          hydratedResult.repeatIndex ??
          (resultIdx >= 0 ? resultIdx : fallbackIdx),
      }
    }
    return {
      kind: 'case',
      run: hydratedRun,
      evalCase: hydratedCase,
      caseIndex: rawSingleSelection.caseIndex,
    }
  })

  let compareDetailState = $derived.by(
    (): {
      readonly resolution: EvalCompareSelectionResolution
      readonly model: EvalCompareModel
    } | null => {
      if (!compareMode || !compareModel || !resolvedCaseDetail) return null
      const targetCaseID =
        caseIDFromCompareRowID(selectedCompareRowID) ??
        (rawCompareSelection?.kind === 'compare'
          ? rawCompareSelection.row.caseID
          : rawCompareSelection?.selection.evalCase.id) ??
        compareModel.rows[0]?.caseID ??
        null
      if (!targetCaseID) return null
      const matchedSourceRow = compareModel.rows.find(
        r => r.caseID === targetCaseID
      )
      const targetCompareKey =
        matchedSourceRow?.compareKey ??
        (rawCompareSelection?.kind === 'compare'
          ? rawCompareSelection.row.compareKey
          : rawCompareSelection
            ? compareCaseKey(rawCompareSelection.selection.evalCase)
            : targetCaseID)
      const hydratedBase = hydrateRunForCase(
        compareModel.baseRun,
        resolvedCaseDetail
      )
      const activeTarget = activeCompareTargetRunID
        ? compareModel.targetRuns.find(r => r.id === activeCompareTargetRunID)
        : compareModel.targetRuns[0]
      const hydratedTarget = activeTarget
        ? hydrateRunForCase(activeTarget, resolvedCaseDetail)
        : null
      const hydratedModel = buildEvalComparison(
        hydratedBase,
        hydratedTarget ? [hydratedTarget] : []
      )
      const row = hydratedModel.rows.find(
        candidate =>
          candidate.caseID === targetCaseID ||
          candidate.compareKey === targetCompareKey
      )
      if (!row) return null
      return {
        model: hydratedModel,
        resolution: { kind: 'compare', row },
      }
    }
  )

  function navigateToRun(
    id: string | null,
    mode: HistoryMode = 'push',
    compareTargets: readonly string[] | null = compareMode
      ? compareTargetIDs
      : null
  ) {
    const route = readRoute()
    const path = id ? `/evals/${encodeURIComponent(id)}` : '/evals'
    const compareParam =
      id && compareTargets && compareTargets.length > 0
        ? serializeCompareQueryParam(compareTargets)
        : null
    const query = withQueryPatch(route.query, {
      view: null,
      compare: compareParam,
    })
    navigate(path + buildSearch(query), mode)
  }

  function loadDatasetStepErrorFacets(): Promise<void> {
    const datasets = [...selectedDatasets]
    const request = submittedRequest
    const scopeKey = JSON.stringify({
      datasets,
      predicate: request?.predicate ?? null,
    })
    return datasetErrorFacetsRead.load(
      signal =>
        telemetryAPI.getEvalStepErrorFacets(
          {
            datasets: datasets.length > 0 ? datasets : undefined,
            query: request?.predicate ?? undefined,
          },
          signal
        ),
      loaded => {
        displayedDatasetFacets = { scopeKey, facets: loaded }
      },
      {
        onError: () => {
          if (
            displayedDatasetFacets &&
            displayedDatasetFacets.scopeKey !== scopeKey
          ) {
            displayedDatasetFacets = null
          }
        },
      }
    )
  }

  function loadTagSuggestions(evaluation?: string): Promise<void> {
    const evalName = evaluation?.trim() || undefined
    return tagListRead.load(signal =>
      telemetryAPI.listEvalTags(evalName, signal)
    )
  }

  type EvalResolvedAnnotations = {
    readonly tags: readonly string[]
    readonly note: string | null
  }

  function resolveRawTargetAnnotations(
    target: EvalAnnotationDraftTarget
  ): EvalResolvedAnnotations {
    if (target.scopeKind === 'experiment') {
      const detail = hydratedDetailsByID.get(target.scopeKey)
      if (detail) {
        return {
          tags: detail.localTags ?? [],
          note: detail.localNote ?? null,
        }
      }
      const summary = rawRuns.find(r => r.id === target.scopeKey)
      return {
        tags: summary?.localTags ?? [],
        note: summary?.localNote ?? null,
      }
    }

    const evalKey = resolveAnnotationEvaluation(target.evaluation)
    const rawDetail =
      activeCaseTarget && displayedCase?.key === activeCaseTarget.key
        ? displayedCase.detail
        : null
    if (rawDetail) {
      const detailCompareKey =
        rawDetail.compareKey?.trim() ||
        rawDetail.sourceCaseID?.trim() ||
        rawDetail.caseID
      if (detailCompareKey === target.scopeKey) {
        return {
          tags: rawDetail.localTags ?? [],
          note: rawDetail.localNote ?? null,
        }
      }
    }

    for (const detail of hydratedDetailsByID.values()) {
      if (resolveAnnotationEvaluation(detail.dataset) !== evalKey) continue
      for (const tc of detail.cases) {
        if (compareCaseKey(tc) === target.scopeKey) {
          return {
            tags: tc.localTags ?? [],
            note: tc.localNote ?? null,
          }
        }
      }
    }

    return { tags: [], note: null }
  }

  function getAnnotationState(
    target: EvalAnnotationDraftTarget,
    fallbackTags?: readonly string[],
    fallbackNote?: string | null
  ): EvalAnnotationTargetStatus {
    const key = evalAnnotationTargetKey(
      target.scopeKind,
      target.evaluation,
      target.scopeKey
    )
    const overlay = annotationOverlays.get(key)
    const raw = resolveRawTargetAnnotations(target)
    const baseTags = fallbackTags ?? raw.tags
    const baseNote = fallbackNote !== undefined ? fallbackNote : raw.note
    return {
      tags: overlay?.tags ?? baseTags,
      note: overlay && overlay.note !== undefined ? overlay.note : baseNote,
      tagPending: tagPendingKeys.has(key),
      notePending: notePendingKeys.has(key),
      tagError: tagErrorByKey.get(key) ?? null,
      noteError: noteErrorByKey.get(key) ?? null,
      noteSaved: savedNoteKeys.has(key),
    }
  }

  function setTagsOverlay(key: string, tags: readonly string[]) {
    const existing = annotationOverlays.get(key)
    annotationOverlays.set(key, {
      ...existing,
      tags,
    })
  }

  function setNoteOverlay(key: string, note: string | null) {
    const existing = annotationOverlays.get(key)
    annotationOverlays.set(key, {
      ...existing,
      note,
    })
  }

  function clearAnnotationErrors(target: EvalAnnotationDraftTarget) {
    const key = evalAnnotationTargetKey(
      target.scopeKind,
      target.evaluation,
      target.scopeKey
    )
    tagErrorByKey.delete(key)
    noteErrorByKey.delete(key)
  }

  function scheduleSavedIndicatorClear(key: string) {
    const prevTimer = noteSavedTimers.get(key)
    if (prevTimer) clearTimeout(prevTimer)
    savedNoteKeys.add(key)
    const timer = setTimeout(() => {
      savedNoteKeys.delete(key)
      noteSavedTimers.delete(key)
    }, 2500)
    noteSavedTimers.set(key, timer)
  }

  async function handleAddEvalTag(
    target: EvalAnnotationDraftTarget,
    tag: string
  ): Promise<boolean> {
    const key = evalAnnotationTargetKey(
      target.scopeKind,
      target.evaluation,
      target.scopeKey
    )
    const seq = (tagMutationSeq.get(key) ?? 0) + 1
    tagMutationSeq.set(key, seq)
    const currentOverlay = annotationOverlays.get(key)
    const prevOverlayTags = currentOverlay?.tags
    const baseTags = prevOverlayTags ?? resolveRawTargetAnnotations(target).tags
    const nextTags = baseTags.includes(tag) ? baseTags : [...baseTags, tag]

    tagErrorByKey.delete(key)
    tagPendingKeys.add(key)
    setTagsOverlay(key, nextTags)

    try {
      const res = await telemetryAPI.addEvalTag({
        scopeKind: target.scopeKind,
        evaluation: target.evaluation,
        scopeKey: target.scopeKey,
        tag,
      })
      if (tagMutationSeq.get(key) === seq) {
        setTagsOverlay(key, res.tags)
      }
      tagSuggestionsNonce++
      void loadRuns()
      return true
    } catch (err) {
      if (tagMutationSeq.get(key) === seq) {
        if (prevOverlayTags !== undefined) {
          setTagsOverlay(key, prevOverlayTags)
        } else if (currentOverlay?.note !== undefined) {
          annotationOverlays.set(key, { note: currentOverlay.note })
        } else {
          annotationOverlays.delete(key)
        }
        tagErrorByKey.set(
          key,
          err instanceof Error
            ? formatEvalAnnotationError(err)
            : 'Unable to save tag.'
        )
      }
      return false
    } finally {
      if (tagMutationSeq.get(key) === seq) {
        tagPendingKeys.delete(key)
      }
    }
  }

  async function handleRemoveEvalTag(
    target: EvalAnnotationDraftTarget,
    tag: string
  ): Promise<boolean> {
    const key = evalAnnotationTargetKey(
      target.scopeKind,
      target.evaluation,
      target.scopeKey
    )
    const seq = (tagMutationSeq.get(key) ?? 0) + 1
    tagMutationSeq.set(key, seq)
    const currentOverlay = annotationOverlays.get(key)
    const prevOverlayTags = currentOverlay?.tags
    const baseTags = prevOverlayTags ?? resolveRawTargetAnnotations(target).tags
    const nextTags = baseTags.filter(item => item !== tag)

    tagErrorByKey.delete(key)
    tagPendingKeys.add(key)
    setTagsOverlay(key, nextTags)

    try {
      const res = await telemetryAPI.removeEvalTag({
        scopeKind: target.scopeKind,
        evaluation: target.evaluation,
        scopeKey: target.scopeKey,
        tag,
      })
      if (tagMutationSeq.get(key) === seq) {
        setTagsOverlay(key, res.tags)
      }
      tagSuggestionsNonce++
      void loadRuns()
      return true
    } catch (err) {
      if (tagMutationSeq.get(key) === seq) {
        if (prevOverlayTags !== undefined) {
          setTagsOverlay(key, prevOverlayTags)
        } else if (currentOverlay?.note !== undefined) {
          annotationOverlays.set(key, { note: currentOverlay.note })
        } else {
          annotationOverlays.delete(key)
        }
        tagErrorByKey.set(
          key,
          err instanceof Error
            ? formatEvalAnnotationError(err)
            : 'Unable to remove tag.'
        )
      }
      return false
    } finally {
      if (tagMutationSeq.get(key) === seq) {
        tagPendingKeys.delete(key)
      }
    }
  }

  async function handleSaveEvalNote(
    target: EvalAnnotationDraftTarget,
    note: string
  ): Promise<boolean> {
    const key = evalAnnotationTargetKey(
      target.scopeKind,
      target.evaluation,
      target.scopeKey
    )
    const seq = (noteMutationSeq.get(key) ?? 0) + 1
    noteMutationSeq.set(key, seq)
    const currentOverlay = annotationOverlays.get(key)
    const prevOverlayNote = currentOverlay?.note
    const normalizedNext = note.trim() ? note.trim() : null

    noteErrorByKey.delete(key)
    savedNoteKeys.delete(key)
    notePendingKeys.add(key)
    setNoteOverlay(key, normalizedNext)

    try {
      const res = await telemetryAPI.setEvalNote({
        scopeKind: target.scopeKind,
        evaluation: target.evaluation,
        scopeKey: target.scopeKey,
        note,
      })
      if (noteMutationSeq.get(key) === seq) {
        setNoteOverlay(key, res.note ? res.note : null)
        scheduleSavedIndicatorClear(key)
      }
      void loadRuns()
      return true
    } catch (err) {
      if (noteMutationSeq.get(key) === seq) {
        if (prevOverlayNote !== undefined) {
          setNoteOverlay(key, prevOverlayNote)
        } else if (currentOverlay?.tags !== undefined) {
          annotationOverlays.set(key, { tags: currentOverlay.tags })
        } else {
          annotationOverlays.delete(key)
        }
        noteErrorByKey.set(
          key,
          err instanceof Error
            ? formatEvalAnnotationError(err)
            : 'Unable to save note.'
        )
      }
      return false
    } finally {
      if (noteMutationSeq.get(key) === seq) {
        notePendingKeys.delete(key)
      }
    }
  }

  let availableTagSuggestions = $derived.by((): readonly EvalTagSuggestion[] =>
    buildTagSuggestions(
      effectiveRun?.availableLocalTags ?? [],
      tagListRead.data?.tags ?? [],
      [],
      ''
    )
  )

  let annotationHandlers = $derived<EvalAnnotationHandlers>({
    getState: getAnnotationState,
    suggestions: availableTagSuggestions,
    onAddTag: handleAddEvalTag,
    onRemoveTag: handleRemoveEvalTag,
    onSaveNote: handleSaveEvalNote,
    onClearErrors: clearAnnotationErrors,
  })

  function loadTreeStepErrorFacets(
    key: string,
    runIDs: readonly string[],
    query?: QueryNode | null
  ): Promise<void> {
    return treeErrorFacetsRead.load(
      signal =>
        telemetryAPI.getEvalStepErrorFacets(
          {
            runIDs,
            query: query ?? undefined,
          },
          signal
        ),
      facets => {
        displayedTreeFacets = { key, facets }
      },
      {
        onError: () => {
          if (displayedTreeFacets && displayedTreeFacets.key !== key) {
            displayedTreeFacets = null
          }
        },
      }
    )
  }

  function loadRuns(): Promise<void> {
    initialFetchTriggered = true
    const datasets = [...selectedDatasets]
    const request = submittedRequest
    void loadDatasetStepErrorFacets()
    return listRead.load(
      signal =>
        telemetryAPI.listEvalRuns(
          {
            datasets: datasets.length > 0 ? datasets : undefined,
            query: request?.predicate ?? undefined,
            limit: request?.limit ?? undefined,
          },
          signal
        ),
      loaded => {
        for (const run of loaded) {
          const ds = run.dataset.trim()
          if (ds) knownDatasets.add(ds)
        }
      }
    )
  }

  function findRawRun(runID: string): EvalRunDetail | null {
    if (displayedRun?.id === runID) return displayedRun
    for (const targetID of compareTargetIDs) {
      const value = compareRunReads.get(targetID)?.data
      if (value?.id === runID) return value
    }
    return null
  }

  function caseHydrationSignature(tc: EvalCase): string {
    return tc.results
      .map(
        res =>
          `${encodeURIComponent(res.id)}:${res.steps.length}:${resultStepCount(res)}`
      )
      .join(',')
  }

  function isResultHydrated(
    res: EvalResult,
    forCase: ReadonlyMap<string, readonly EvalStep[]> | undefined
  ): boolean {
    const expectedCount = resultStepCount(res)
    if (expectedCount === 0) return true
    if (res.steps.length > 0) return res.steps.length === expectedCount
    const cached = forCase?.get(res.id)
    return Boolean(cached && cached.length === expectedCount)
  }

  function isCaseStepsHydrated(runID: string, caseID: string): boolean {
    const rawCase = findRawRun(runID)?.cases.find(item => item.id === caseID)
    const forCase = hydratedStepsByRun.get(runID)?.get(caseID)
    if (!rawCase) {
      return Boolean(forCase && forCase.size > 0)
    }
    return rawCase.results.every(res => isResultHydrated(res, forCase))
  }

  function cacheHydratedCaseDetail(detail: EvalCaseDetail) {
    let mutated = false
    const nextByRun = new Map(hydratedStepsByRun)
    for (const [runID, tc] of detail.casesByRunID.entries()) {
      const rawRun = findRawRun(runID)
      const rawCase = rawRun?.cases.find(item => item.id === tc.id)
      if (rawRun && !rawCase) continue
      const prevRunMap = nextByRun.get(runID)
      const nextCaseMap = new Map(prevRunMap)
      const prevResMap = nextCaseMap.get(tc.id)
      const nextResMap = new Map(prevResMap)
      let resMutated = false
      for (const res of tc.results) {
        if (res.steps.length === 0) continue
        if (rawCase) {
          const rawRes = rawCase.results.find(item => item.id === res.id)
          if (!rawRes) continue
          const expectedCount = resultStepCount(rawRes)
          if (rawRes.steps.length === 0 && res.steps.length !== expectedCount) {
            continue
          }
        }
        nextResMap.set(res.id, res.steps)
        resMutated = true
      }
      if (resMutated) {
        nextCaseMap.set(tc.id, nextResMap)
        nextByRun.set(runID, nextCaseMap)
        mutated = true
      }
    }
    if (mutated) {
      hydratedStepsByRun = nextByRun
    }
  }

  function reconcileHydratedStepsForRun(freshRun: EvalRunDetail) {
    const prevRunMap = hydratedStepsByRun.get(freshRun.id)
    const validStepIDs = new Set<string>()
    const nextCaseMap = new Map<
      string,
      ReadonlyMap<string, readonly EvalStep[]>
    >()
    let stepsMutated = false

    for (const tc of freshRun.cases) {
      const prevCaseMap = prevRunMap?.get(tc.id)
      const nextResMap = new Map<string, readonly EvalStep[]>()
      for (const res of tc.results) {
        if (res.steps.length > 0) {
          for (const st of res.steps) {
            validStepIDs.add(st.id)
          }
          continue
        }
        const expectedCount = resultStepCount(res)
        const cached = prevCaseMap?.get(res.id)
        if (cached && cached.length > 0 && cached.length === expectedCount) {
          nextResMap.set(res.id, cached)
          for (const st of cached) {
            validStepIDs.add(st.id)
          }
        } else if (cached) {
          stepsMutated = true
        }
      }
      if (nextResMap.size > 0) {
        nextCaseMap.set(tc.id, nextResMap)
      } else if (prevCaseMap && prevCaseMap.size > 0) {
        stepsMutated = true
      }
    }

    if (prevRunMap) {
      for (const prevCaseID of prevRunMap.keys()) {
        if (!nextCaseMap.has(prevCaseID)) {
          stepsMutated = true
          break
        }
      }
    }

    if (prevRunMap && (stepsMutated || nextCaseMap.size !== prevRunMap.size)) {
      const nextByRun = new Map(hydratedStepsByRun)
      if (nextCaseMap.size > 0) {
        nextByRun.set(freshRun.id, nextCaseMap)
      } else {
        nextByRun.delete(freshRun.id)
      }
      hydratedStepsByRun = nextByRun
    }

    const freshSignatures = new Map<string, string>()
    for (const tc of freshRun.cases) {
      freshSignatures.set(tc.id, caseHydrationSignature(tc))
    }
    const staleHydrationKeys: string[] = []
    for (const key of stepHydrationReads.keys()) {
      const parsed = parsePairKey(key)
      if (parsed && parsed.first === freshRun.id) {
        const freshSig = freshSignatures.get(parsed.second)
        const expectedSig = hydrationSignatures.get(key)
        if (
          !freshSig ||
          (expectedSig !== undefined && freshSig !== expectedSig)
        ) {
          staleHydrationKeys.push(key)
        }
      }
    }
    for (const key of staleHydrationKeys) {
      hydrationSignatures.delete(key)
      stepHydrationReads.delete(key)
    }

    let payloadsMutated = false
    const nextPayloads = new Map(hydratedStepPayloads)
    for (const [key, detail] of nextPayloads.entries()) {
      if (detail.runID === freshRun.id && !validStepIDs.has(detail.step.id)) {
        nextPayloads.delete(key)
        stepPayloadAccess.delete(key)
        payloadsMutated = true
      }
    }
    if (payloadsMutated) {
      hydratedStepPayloads = nextPayloads
    }

    const stalePayloadKeys: string[] = []
    for (const key of stepPayloadReads.keys()) {
      const parsed = parsePairKey(key)
      if (
        parsed &&
        parsed.first === freshRun.id &&
        !validStepIDs.has(parsed.second)
      ) {
        stalePayloadKeys.push(key)
      }
    }
    for (const key of stalePayloadKeys) {
      stepPayloadReads.delete(key)
    }
  }

  function purgeHydratedRun(runID: string) {
    if (hydratedStepsByRun.has(runID)) {
      const next = new Map(hydratedStepsByRun)
      next.delete(runID)
      hydratedStepsByRun = next
    }
    const keysToDelete: string[] = []
    for (const key of stepHydrationReads.keys()) {
      if (pairKeyMatchesFirst(key, runID)) {
        keysToDelete.push(key)
      }
    }
    for (const key of keysToDelete) {
      hydrationSignatures.delete(key)
      stepHydrationReads.delete(key)
    }
    let payloadsMutated = false
    const nextPayloads = new Map(hydratedStepPayloads)
    for (const [key, detail] of nextPayloads.entries()) {
      if (detail.runID === runID || pairKeyMatchesFirst(key, runID)) {
        nextPayloads.delete(key)
        stepPayloadAccess.delete(key)
        payloadsMutated = true
      }
    }
    if (payloadsMutated) {
      hydratedStepPayloads = nextPayloads
    }
    const payloadReadKeys: string[] = []
    for (const key of stepPayloadReads.keys()) {
      if (pairKeyMatchesFirst(key, runID)) {
        payloadReadKeys.push(key)
      }
    }
    for (const key of payloadReadKeys) {
      stepPayloadReads.delete(key)
    }
  }

  function pruneInactiveHydratedRuns(
    activeBaseRunID: string | null,
    activeTargetIDs: readonly string[]
  ) {
    const activeRuns = new Set<string>()
    if (activeBaseRunID) activeRuns.add(activeBaseRunID)
    for (const targetID of activeTargetIDs) {
      activeRuns.add(targetID)
    }

    let stepsMutated = false
    const nextSteps = new Map(hydratedStepsByRun)
    for (const runID of nextSteps.keys()) {
      if (!activeRuns.has(runID)) {
        nextSteps.delete(runID)
        stepsMutated = true
      }
    }
    if (stepsMutated) {
      hydratedStepsByRun = nextSteps
    }

    const inactiveHydrationKeys: string[] = []
    for (const key of stepHydrationReads.keys()) {
      const parsed = parsePairKey(key)
      if (parsed && !activeRuns.has(parsed.first)) {
        inactiveHydrationKeys.push(key)
      }
    }
    for (const key of inactiveHydrationKeys) {
      hydrationSignatures.delete(key)
      stepHydrationReads.delete(key)
    }

    let payloadsMutated = false
    const nextPayloads = new Map(hydratedStepPayloads)
    for (const [key, detail] of nextPayloads.entries()) {
      if (!activeRuns.has(detail.runID)) {
        nextPayloads.delete(key)
        stepPayloadAccess.delete(key)
        payloadsMutated = true
      }
    }
    if (payloadsMutated) {
      hydratedStepPayloads = nextPayloads
    }
  }

  function recordHydratedStepPayload(key: string, detail: EvalStepDetail) {
    const next = new Map(hydratedStepPayloads)
    next.set(key, detail)
    stepPayloadAccess.delete(key)
    stepPayloadAccess.add(key)
    while (next.size > MAX_HYDRATED_STEP_PAYLOADS) {
      const oldestKey = stepPayloadAccess.values().next().value
      if (oldestKey === undefined) break
      stepPayloadAccess.delete(oldestKey)
      next.delete(oldestKey)
    }
    hydratedStepPayloads = next
  }

  function forceRefreshStepDetail(
    runID: string,
    stepID: string
  ): Promise<void> {
    const key = encodedPairKey(runID, stepID)
    return stepPayloadReads.for(key).load(
      signal => telemetryAPI.getEvalStep(runID, stepID, signal),
      detail => {
        recordHydratedStepPayload(key, detail)
      }
    )
  }

  function requestStepDetail(runID: string, stepID: string): Promise<void> {
    const key = encodedPairKey(runID, stepID)
    if (hydratedStepPayloads.has(key)) {
      stepPayloadAccess.delete(key)
      stepPayloadAccess.add(key)
      return Promise.resolve()
    }
    return forceRefreshStepDetail(runID, stepID)
  }

  function handleDisplayedStepChange(step: EvalUserSelectedStep | null) {
    displayedBubbleStep = step
    activePayloadReadKey = step ? encodedPairKey(step.runID, step.stepID) : null
  }

  function handleUserSelectStep(step: EvalUserSelectedStep) {
    if (compareMode) {
      const targetRowID = compareTreeRef?.syncStepSelectionRowID(step) ?? null
      if (targetRowID && targetRowID !== selectedCompareRowID) {
        suppressedCompareSyncKey = `${targetRowID}|${step.runID}|${step.caseID}|${step.resultID ?? ''}|${step.stepID}`
        selectedCompareRowID = targetRowID
      }
      return
    }
    const targetRowID = runTreeRef?.syncStepSelectionRowID(step) ?? null
    if (targetRowID && targetRowID !== selectedTreeRowID) {
      suppressedSingleSyncKey = `${targetRowID}|${step.runID}|${step.caseID}|${step.resultID ?? ''}|${step.stepID}`
      selectedTreeRowID = targetRowID
    }
  }

  function handleActivateDetailTab(tab: EvalDetailTab) {
    const req: EvalDetailTabRequest = { tab, nonce: ++workspaceDetailTabNonce }
    if (compareMode) compareTabRequest = req
    else singleTabRequest = req
  }

  function handleSelectStepRange(jump: EvalStepJumpRequest) {
    filterSingleFocus = null
    filterCompareFocus = null
    activeStepJump = { ...jump, nonce: ++workspaceJumpNonce }
    handleActivateDetailTab('steps')
  }

  function handleFilterFocus(target: EvalFocusedStep | null) {
    if (!target) {
      if (compareMode) filterCompareFocus = null
      else filterSingleFocus = null
      return
    }
    const next: EvalFocusedStep = {
      ...target,
      nonce: ++workspaceFocusNonce,
    }
    if (compareMode) filterCompareFocus = next
    else filterSingleFocus = next
    handleActivateDetailTab('steps')
  }

  function consumeStepJump(nonce: number) {
    if (activeStepJump?.nonce === nonce) {
      activeStepJump = null
    }
  }

  function cancelStepHydrations() {
    batchQueueState = { token: batchQueueState.token + 1, active: 0 }
    pendingBatchPairs.length = 0
    queuedBatchKeys.clear()
    hydrationSignatures.clear()
    stepHydrationReads.clear()
  }

  function requestCaseSteps(runID: string, caseID: string): Promise<void> {
    if (isCaseStepsHydrated(runID, caseID)) {
      return Promise.resolve()
    }
    const key = encodedPairKey(runID, caseID)
    const existing = stepHydrationReads.get(key)
    if (existing?.pending) {
      return existing.completion
    }
    const rawCase = findRawRun(runID)?.cases.find(item => item.id === caseID)
    if (rawCase) {
      hydrationSignatures.set(key, caseHydrationSignature(rawCase))
    } else {
      hydrationSignatures.delete(key)
    }
    return stepHydrationReads.for(key).load(
      signal => telemetryAPI.getEvalCase([runID], caseID, signal),
      detail => {
        hydrationSignatures.delete(key)
        cacheHydratedCaseDetail(detail)
      },
      {
        onError: () => {
          hydrationSignatures.delete(key)
        },
      }
    )
  }

  function startBatchWorkers(state: BatchQueueState) {
    const target = Math.min(6, state.active + pendingBatchPairs.length)
    while (state.active < target) {
      state.active++
      void (async () => {
        try {
          while (state === batchQueueState && pendingBatchPairs.length > 0) {
            const pair = pendingBatchPairs.shift()!
            queuedBatchKeys.delete(encodedPairKey(pair.runID, pair.caseID))
            await requestCaseSteps(pair.runID, pair.caseID)
          }
        } finally {
          state.active--
          if (
            state === batchQueueState &&
            pendingBatchPairs.length > 0 &&
            state.active < 6
          ) {
            startBatchWorkers(state)
          }
        }
      })()
    }
  }

  function requestBatchCaseSteps(
    pairs: readonly { readonly runID: string; readonly caseID: string }[]
  ) {
    for (const pair of pairs) {
      if (isCaseStepsHydrated(pair.runID, pair.caseID)) continue
      const key = encodedPairKey(pair.runID, pair.caseID)
      if (stepHydrationReads.get(key)?.pending || queuedBatchKeys.has(key)) {
        continue
      }
      queuedBatchKeys.add(key)
      pendingBatchPairs.push(pair)
    }
    if (pendingBatchPairs.length === 0) return
    startBatchWorkers(batchQueueState)
  }

  const loadedPredicateByRun = new WeakMap<
    EvalRunDetail,
    ParsedSearchRequest['predicate']
  >()

  async function fetchRunView(
    runID: string,
    signal: AbortSignal
  ): Promise<EvalRunDetail> {
    const predicate = submittedRequest?.predicate ?? null
    const detail = predicate
      ? await telemetryAPI.getEvalRun(runID, signal, predicate)
      : await telemetryAPI.getEvalRun(runID, signal)
    loadedPredicateByRun.set(detail, predicate)
    return detail
  }

  function pruneCompareTargetsForBase(detail: EvalRunDetail) {
    const nextComparable = new Set(detail.comparableRunIDs)
    const hadTargets = compareTargetIDs.length > 0
    const surviving = compareTargetIDs.filter(
      id => id !== detail.id && nextComparable.has(id)
    )
    const survivingSet = new Set(surviving)
    for (const prevID of compareTargetIDs) {
      if (!survivingSet.has(prevID)) {
        compareRunReads.delete(prevID)
        purgeHydratedRun(prevID)
      }
    }
    if (hadTargets && surviving.length === 0) {
      exitCompareWithHistory('replace')
    } else if (surviving.length !== compareTargetIDs.length) {
      compareTargetIDs = surviving
      navigateToRun(detail.id, 'replace', surviving)
    }
  }

  function loadOverviewData(): Promise<void> {
    const datasets = overviewDatasetScope.activeDatasets
    const request = submittedRequest
    const scopeKey = JSON.stringify({
      datasets,
      predicate: request?.predicate ?? null,
    })
    return overviewRead.load(
      signal =>
        telemetryAPI.getEvalDatasetOverview(
          {
            datasets: datasets.length > 0 ? datasets : undefined,
            query: request?.predicate ?? undefined,
          },
          signal
        ),
      loaded => {
        if (loaded?.summary) {
          displayedOverview = loaded
          displayedOverviewScopeKey = scopeKey
        } else if (displayedOverviewScopeKey !== scopeKey) {
          displayedOverview = null
          displayedOverviewScopeKey = ''
        }
      },
      {
        onError: () => {
          if (displayedOverview && displayedOverviewScopeKey !== scopeKey) {
            displayedOverview = null
            displayedOverviewScopeKey = ''
          }
        },
      }
    )
  }

  function loadSelectedRun(runID: string): Promise<void> {
    return runDetailRead.load(
      signal => fetchRunView(runID, signal),
      detail => {
        reconcileHydratedStepsForRun(detail)
        displayedRun = detail
        if (compareMode) {
          pruneCompareTargetsForBase(detail)
        }
      },
      {
        onError: () => {
          if (displayedRun && displayedRun.id !== runID) {
            displayedRun = null
            selectedTreeRowID = null
          }
        },
      }
    )
  }

  function loadCompareTargetRun(runID: string): Promise<void> {
    return compareRunReads.for(runID).load(
      signal => fetchRunView(runID, signal),
      detail => {
        reconcileHydratedStepsForRun(detail)
      }
    )
  }

  function retryCompareRun(runID: string) {
    if (!compareMode || !compareTargetIDs.includes(runID)) return
    void loadCompareTargetRun(runID)
  }

  function removeCompareRun(runID: string) {
    const nextTargets = compareTargetIDs.filter(id => id !== runID)
    compareRunReads.delete(runID)
    purgeHydratedRun(runID)
    if (nextTargets.length === 0) {
      exitCompareWithHistory('push')
      return
    }
    compareTargetIDs = nextTargets
    if (selectedRunID !== null) {
      navigateToRun(selectedRunID, 'push', nextTargets)
    }
  }

  function loadCaseDetail(target: CaseDetailTarget): Promise<void> {
    return caseDetailRead.load(
      signal => telemetryAPI.getEvalCase(target.runIDs, target.caseID, signal),
      detail => {
        cacheHydratedCaseDetail(detail)
        displayedCase = { key: target.key, detail }
      },
      {
        onError: () => {
          if (displayedCase && displayedCase.key !== target.key) {
            displayedCase = null
          }
        },
      }
    )
  }

  function retryDetail() {
    if (caseDetailRead.error && activeCaseTarget) {
      void loadCaseDetail(activeCaseTarget)
    }
    if (
      activePayloadReadKey &&
      stepPayloadReads.get(activePayloadReadKey)?.error &&
      displayedBubbleStep
    ) {
      void forceRefreshStepDetail(
        displayedBubbleStep.runID,
        displayedBubbleStep.stepID
      )
    }
  }

  async function refreshWorkspace(): Promise<void> {
    const currentID = untrack(() => selectedRunID)
    const runTasks: Promise<void>[] = [loadRuns()]
    if (untrack(() => overviewOpen && overviewRuns.length > 0)) {
      runTasks.push(loadOverviewData())
    }
    if (currentID !== null) {
      runTasks.push(loadSelectedRun(currentID))
    }
    if (untrack(() => compareMode)) {
      for (const targetID of untrack(() => compareTargetIDs)) {
        runTasks.push(loadCompareTargetRun(targetID))
      }
    }
    if (untrack(() => Boolean(activeTreeFacetKey))) {
      treeFacetRefreshNonce++
    }
    await Promise.all(runTasks)

    const detailTasks: Promise<void>[] = []
    const caseTarget = untrack(() => activeCaseTarget)
    if (caseTarget !== null) {
      detailTasks.push(loadCaseDetail(caseTarget))
    }
    const activeStep = untrack(() => displayedBubbleStep)
    if (activeStep !== null) {
      detailTasks.push(
        forceRefreshStepDetail(activeStep.runID, activeStep.stepID)
      )
    }
    detailTasks.push(
      loadTagSuggestions(
        untrack(
          () => effectiveRun?.dataset ?? activeDatasetForOverview ?? undefined
        )
      )
    )
    if (detailTasks.length > 0) {
      await Promise.all(detailTasks)
    }
  }

  $effect(() => {
    const evalName = resolveAnnotationEvaluation(
      effectiveRun?.dataset ?? activeDatasetForOverview
    )
    void tagSuggestionsNonce
    if (rawRuns.length === 0 && !displayedRun) return
    untrack(() => {
      void loadTagSuggestions(evalName || undefined)
    })
  })

  // Ensure initial fetch runs even if drawer search mounts asynchronously.
  $effect(() => {
    if (!initialFetchTriggered) {
      untrack(() => {
        void loadRuns()
      })
    }
  })

  // Lazily fetch grounded dataset summary totals only when the Overview section is open.
  $effect(() => {
    if (!overviewOpen) {
      lastOverviewRequestKey = ''
      overviewRead.cancel()
      overviewRead.clearError()
      return
    }
    if (listRead.pending && listRead.data === undefined) return
    if (overviewRuns.length === 0) {
      displayedOverview = null
      displayedOverviewScopeKey = ''
      lastOverviewRequestKey = ''
      overviewRead.cancel()
      overviewRead.clearError()
      return
    }
    const reqKey = JSON.stringify({
      datasets: overviewDatasetScope.activeDatasets,
      predicate: submittedRequest?.predicate ?? null,
      runs: overviewRuns.map(r => r.id),
    })
    if (reqKey !== lastOverviewRequestKey) {
      lastOverviewRequestKey = reqKey
      void loadOverviewData()
    }
  })

  // Auto-select the first run when landing on bare /evals.
  $effect(() => {
    if (
      routeContext.route.path === '/evals' &&
      selectedRunID === null &&
      sortedRuns.length > 0
    ) {
      navigateToRun(sortedRuns[0].id, 'replace')
    }
  })

  let lastHandledRunID: string | null = null
  let skipNextRunLoadID: string | null = null

  function detailMatchesCurrentPredicate(detail: EvalRunDetail): boolean {
    const activePredicate = submittedRequest?.predicate ?? null
    if (!loadedPredicateByRun.has(detail)) {
      return activePredicate === null
    }
    return loadedPredicateByRun.get(detail) === activePredicate
  }

  $effect.pre(() => {
    const runID = selectedRunID
    const urlTargets = routeCompareTargetIDs
    untrack(() => {
      const prevDisplayed = displayedRun
      const runChanged = runID !== lastHandledRunID
      if (runChanged) {
        lastHandledRunID = runID
        cancelStepHydrations()
        stepPayloadReads.clear()
        activeStepJump = null
        singleFocusedStep = null
        compareFocusedStep = null
        filterSingleFocus = null
        filterCompareFocus = null
        singleTabRequest = null
        compareTabRequest = null
        singleStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
        compareStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
        suppressedSingleSyncKey = null
        suppressedCompareSyncKey = null
        displayedBubbleStep = null
        activePayloadReadKey = null
      }

      if (runID !== null && urlTargets.length > 0) {
        const hadCompareActive = compareMode
        if (
          runChanged &&
          prevDisplayed &&
          urlTargets.includes(prevDisplayed.id) &&
          !compareRunReads.get(prevDisplayed.id)?.data
        ) {
          compareRunReads.for(prevDisplayed.id).seed(prevDisplayed)
        }

        let promotedFromCompare: EvalRunDetail | null = null
        if (runChanged && skipNextRunLoadID !== runID) {
          const candidate = compareRunReads.get(runID)?.data
          if (candidate && detailMatchesCurrentPredicate(candidate)) {
            promotedFromCompare = candidate
          }
        }

        if (!hadCompareActive) {
          selectedCompareRowID = null
        }
        compareMode = true
        const targetSet = new Set(urlTargets)
        for (const existingID of compareTargetIDs) {
          if (!targetSet.has(existingID)) {
            compareRunReads.delete(existingID)
          }
        }
        compareRunReads.delete(runID)
        if (!sameStringList(compareTargetIDs, urlTargets)) {
          compareTargetIDs = [...urlTargets]
          selectedCompareRowID = null
        }

        if (promotedFromCompare) {
          displayedRun = promotedFromCompare
          runDetailRead.seed(promotedFromCompare)
          skipNextRunLoadID = runID
        } else if (
          runChanged &&
          skipNextRunLoadID !== runID &&
          displayedRun &&
          displayedRun.id !== runID
        ) {
          displayedRun = null
          runDetailRead.clear()
        }

        for (const targetID of urlTargets) {
          const existing = compareRunReads.get(targetID)
          if (!existing?.data && !existing?.pending) {
            void loadCompareTargetRun(targetID)
          }
        }
      } else {
        if (compareMode) {
          exitCompareWithHistory(false)
        }
        if (
          runChanged &&
          skipNextRunLoadID !== runID &&
          displayedRun &&
          displayedRun.id !== runID
        ) {
          displayedRun = null
          runDetailRead.clear()
        }
      }

      pruneInactiveHydratedRuns(
        runID,
        runID !== null && urlTargets.length > 0 ? urlTargets : []
      )

      if (runID !== null) {
        if (skipNextRunLoadID === runID) {
          skipNextRunLoadID = null
        } else if (
          runChanged ||
          (displayedRun?.id !== runID &&
            !runDetailRead.pending &&
            !runDetailRead.error)
        ) {
          void loadSelectedRun(runID)
        }
      } else {
        skipNextRunLoadID = null
        runDetailRead.cancel()
        runDetailRead.clearError()
        displayedRun = null
        selectedTreeRowID = null
      }
    })
  })

  $effect.pre(() => {
    const jump = activeStepJump
    if (!jump) return
    if (compareMode) {
      if (!rawCompareSelection) return
      const currentCaseID = caseIDFromCompareRowID(selectedCompareRowID)
      if (!currentCaseID || currentCaseID !== jump.caseID) {
        activeStepJump = null
      }
      return
    }
    if (!rawSingleSelection) return
    if (
      rawSingleSelection.run.id !== jump.runID ||
      rawSingleSelection.evalCase.id !== jump.caseID
    ) {
      activeStepJump = null
    }
  })

  $effect.pre(() => {
    if (compareMode) {
      suppressedSingleSyncKey = null
      if (singleFocusedStep !== null) singleFocusedStep = null
      return
    }
    const sel = rawSingleSelection
    if (!sel || sel.kind !== 'step') {
      suppressedSingleSyncKey = null
      if (singleFocusedStep !== null) singleFocusedStep = null
      return
    }
    const syncKey = `${selectedTreeRowID ?? ''}|${sel.run.id}|${sel.evalCase.id}|${sel.result.id}|${sel.step.id}`
    if (syncKey === suppressedSingleSyncKey) {
      suppressedSingleSyncKey = null
      singleFocusedStep = null
      return
    }
    suppressedSingleSyncKey = null
    if (
      singleFocusedStep &&
      singleFocusedStep.runID === sel.run.id &&
      singleFocusedStep.caseID === sel.evalCase.id &&
      singleFocusedStep.resultID === sel.result.id &&
      singleFocusedStep.stepID === sel.step.id
    ) {
      return
    }
    singleFocusedStep = {
      nonce: ++workspaceFocusNonce,
      runID: sel.run.id,
      caseID: sel.evalCase.id,
      resultID: sel.result.id,
      stepID: sel.step.id,
    }
    filterSingleFocus = null
  })

  $effect.pre(() => {
    const focus = filterSingleFocus
    if (!focus) return
    if (compareMode) {
      filterSingleFocus = null
      return
    }
    if (rawSingleSelection && rawSingleSelection.evalCase.id !== focus.caseID) {
      filterSingleFocus = null
    }
  })

  $effect.pre(() => {
    if (!compareMode) {
      suppressedCompareSyncKey = null
      if (compareFocusedStep !== null) compareFocusedStep = null
      return
    }
    const sel = rawCompareSelection
    if (!sel || sel.kind !== 'detail' || sel.selection.kind !== 'step') {
      suppressedCompareSyncKey = null
      if (compareFocusedStep !== null) compareFocusedStep = null
      return
    }
    const stepSel = sel.selection
    const compareCaseID =
      caseIDFromCompareRowID(selectedCompareRowID) ?? stepSel.evalCase.id
    const syncKey = `${selectedCompareRowID ?? ''}|${stepSel.run.id}|${stepSel.evalCase.id}|${stepSel.result.id}|${stepSel.step.id}`
    if (syncKey === suppressedCompareSyncKey) {
      suppressedCompareSyncKey = null
      compareFocusedStep = null
      return
    }
    suppressedCompareSyncKey = null
    if (
      compareFocusedStep &&
      compareFocusedStep.runID === stepSel.run.id &&
      compareFocusedStep.caseID === stepSel.evalCase.id &&
      compareFocusedStep.compareCaseID === compareCaseID &&
      compareFocusedStep.resultID === stepSel.result.id &&
      compareFocusedStep.stepID === stepSel.step.id
    ) {
      return
    }
    compareFocusedStep = {
      nonce: ++workspaceFocusNonce,
      runID: stepSel.run.id,
      caseID: stepSel.evalCase.id,
      compareCaseID,
      resultID: stepSel.result.id,
      stepID: stepSel.step.id,
    }
    filterCompareFocus = null
  })

  $effect.pre(() => {
    const focus = filterCompareFocus
    if (!focus) return
    if (!compareMode) {
      filterCompareFocus = null
      return
    }
    const activeCaseID = caseIDFromCompareRowID(selectedCompareRowID)
    const targetCaseID = focus.compareCaseID ?? focus.caseID
    if (activeCaseID && activeCaseID !== targetCaseID) {
      filterCompareFocus = null
    }
  })

  let activeTreeFacetRunIDs = $derived.by<readonly string[]>(() => {
    if (!displayedRun) return []
    if (!compareMode) return [displayedRun.id]
    const ids = [displayedRun.id]
    for (const targetID of compareTargetIDs) {
      if (!ids.includes(targetID)) ids.push(targetID)
    }
    return ids
  })

  let activeTreeFacetPredicate = $derived(submittedRequest?.predicate ?? null)

  let activeTreeFacetKey = $derived(
    activeTreeFacetRunIDs.length > 0
      ? JSON.stringify({
          runIDs: activeTreeFacetRunIDs,
          predicate: activeTreeFacetPredicate,
        })
      : ''
  )

  let activeTreeFacets = $derived(
    activeTreeFacetKey && displayedTreeFacets?.key === activeTreeFacetKey
      ? displayedTreeFacets.facets
      : null
  )

  $effect(() => {
    const key = activeTreeFacetKey
    const runIDs = activeTreeFacetRunIDs
    const query = activeTreeFacetPredicate
    const currentRunRef = displayedRun
    const refreshNonce = treeFacetRefreshNonce
    untrack(() => {
      if (!key) {
        lastTreeFacetReqKey = ''
        lastTreeFacetRunRef = null
        lastTreeFacetRefreshNonce = refreshNonce
        treeErrorFacetsRead.cancel()
        treeErrorFacetsRead.clearError()
        return
      }
      if (
        key !== lastTreeFacetReqKey ||
        currentRunRef !== lastTreeFacetRunRef ||
        refreshNonce !== lastTreeFacetRefreshNonce
      ) {
        lastTreeFacetReqKey = key
        lastTreeFacetRunRef = currentRunRef
        lastTreeFacetRefreshNonce = refreshNonce
        void loadTreeStepErrorFacets(key, runIDs, query)
      }
    })
  })

  function retryTreeStepErrorFacets() {
    if (!activeTreeFacetKey) return
    lastTreeFacetReqKey = activeTreeFacetKey
    lastTreeFacetRunRef = displayedRun
    lastTreeFacetRefreshNonce = treeFacetRefreshNonce
    void loadTreeStepErrorFacets(
      activeTreeFacetKey,
      activeTreeFacetRunIDs,
      activeTreeFacetPredicate
    )
  }

  let effectiveSingleFocusedStep = $derived(
    singleFocusedStep ?? filterSingleFocus
  )
  let effectiveCompareFocusedStep = $derived(
    compareFocusedStep ?? filterCompareFocus
  )

  let activeDetailMatchedStepIDs = $derived.by<ReadonlySet<string> | null>(
    () => {
      const matches = activeTreeFacets?.matches ?? []
      if (compareMode) {
        if (!hasActiveStepErrorFilter(compareStepErrorSelection)) return null
        if (compareDetailState?.resolution.kind === 'compare') {
          const row = compareDetailState.resolution.row
          const combined = new Set<string>()
          for (const entry of row.entriesByRunID.values()) {
            const results = entry.evalCase.results
            for (let idx = 0; idx < results.length; idx++) {
              const res = results[idx]!
              const ordinal = (res.repeatIndex ?? idx) + 1
              if (
                selectedCompareRepeatOrdinal !== null &&
                results.length > 1 &&
                ordinal !== selectedCompareRepeatOrdinal
              ) {
                continue
              }
              const scopedIDs = collectMatchedStepIDs(
                res.steps,
                compareStepErrorSelection,
                matches,
                {
                  runID: entry.runID,
                  caseID: entry.evalCase.id,
                  compareKey: row.compareKey,
                  resultID: res.id,
                }
              )
              if (scopedIDs) {
                for (const id of scopedIDs) combined.add(id)
              }
            }
          }
          return combined
        }
        return null
      }
      if (
        !hasActiveStepErrorFilter(singleStepErrorSelection) ||
        !detailSelection
      ) {
        return null
      }
      if (detailSelection.kind === 'repeat') {
        return collectMatchedStepIDs(
          detailSelection.result.steps,
          singleStepErrorSelection,
          matches,
          {
            runID: detailSelection.run.id,
            caseID: detailSelection.evalCase.id,
            resultID: detailSelection.result.id,
          }
        )
      }
      const combined = new Set<string>()
      for (const res of detailSelection.evalCase.results) {
        const scopedIDs = collectMatchedStepIDs(
          res.steps,
          singleStepErrorSelection,
          matches,
          {
            runID: detailSelection.run.id,
            caseID: detailSelection.evalCase.id,
            resultID: res.id,
          }
        )
        if (scopedIDs) {
          for (const id of scopedIDs) combined.add(id)
        }
      }
      return combined
    }
  )

  $effect.pre(() => {
    const target = activeCaseTarget
    untrack(() => {
      if (!target) {
        lastCaseRequestKey = ''
        caseDetailRead.cancel()
        caseDetailRead.clearError()
        return
      }
      if (target.key !== lastCaseRequestKey) {
        lastCaseRequestKey = target.key
        void loadCaseDetail(target)
      }
    })
  })

  function handleSearchRequest(request: ParsedSearchRequest | null) {
    submittedRequest = request
    treeFacetRefreshNonce++
    void loadRuns()
    const currentID = selectedRunID
    if (currentID !== null) {
      void loadSelectedRun(currentID)
    }
    if (compareMode) {
      for (const targetID of compareTargetIDs) {
        void loadCompareTargetRun(targetID)
      }
    }
  }

  function handleSortChange(
    column: EvalRunSortColumn,
    direction: EvalSortDirection
  ) {
    sortColumn = column
    sortDirection = direction
    persistRunSort(column, direction)
  }

  function copyStringSet(
    source: ReadonlySet<string>,
    target: SvelteSet<string>
  ) {
    target.clear()
    for (const value of source) {
      target.add(value)
    }
  }

  function toggleStringSet(target: SvelteSet<string>, value: string) {
    if (target.has(value)) target.delete(value)
    else target.add(value)
  }

  function syncDraftFromSelected() {
    copyStringSet(selectedDatasets, draftDatasets)
    copyStringSet(selectedModels, draftModels)
    copyStringSet(selectedAgents, draftAgents)
    copyStringSet(selectedSources, draftSources)
    copyStringSet(selectedRunLocalTags, draftRunLocalTags)
    draftRunHasNote = filterRunHasNote
    draftDrawerQuery = searchEditorText
    drawerToolSearch = ''
    drawerPatternSearch = ''
    drawerLocalTagSearch = ''
  }

  function clearDraftDatasets() {
    draftDatasets.clear()
    draftModels.clear()
    draftAgents.clear()
    draftSources.clear()
    draftRunLocalTags.clear()
    draftRunHasNote = false
    const hasAppliedStepFilters =
      drawerFilterState.tool.values.length > 0 ||
      drawerFilterState.toolKind.values.length > 0 ||
      drawerFilterState.errorPattern.values.length > 0
    if (!hasAppliedStepFilters) {
      draftDrawerQuery = searchEditorText
      return
    }
    if (!drawerFilterState.editable) return
    const cleared = setEvalDrawerStepErrorFilter(
      searchEditorText,
      EVALS_SEARCH_DEFINITION.fields,
      { toolNames: [], toolKinds: [], errorPatterns: [] }
    )
    if (cleared !== null) {
      draftDrawerQuery = cleared
    }
  }

  function clearAndApplyDatasets(close: () => void) {
    clearDraftDatasets()
    applyDraftDatasets()
    close()
  }

  function applyDraftDatasets() {
    const datasetsChanged = !setsEqual(draftDatasets, selectedDatasets)
    const queryChanged =
      draftDrawerQuery !== searchEditorText &&
      Boolean(searchEditorAPI?.setQuery)
    copyStringSet(draftDatasets, selectedDatasets)
    copyStringSet(draftModels, selectedModels)
    copyStringSet(draftAgents, selectedAgents)
    copyStringSet(draftSources, selectedSources)
    copyStringSet(draftRunLocalTags, selectedRunLocalTags)
    filterRunHasNote = draftRunHasNote
    if (queryChanged) {
      searchEditorAPI?.setQuery?.(draftDrawerQuery)
      return
    }
    if (datasetsChanged) {
      void loadRuns()
    }
  }

  let drawerModelOptions = $derived(
    mergeSelectedRunFacetCounts(rawRunFacets.models, draftModels)
  )
  let drawerAgentOptions = $derived(
    mergeSelectedRunFacetCounts(rawRunFacets.agents, draftAgents)
  )
  let drawerSourceOptions = $derived(
    mergeSelectedRunFacetCounts(rawRunFacets.sources, draftSources)
  )
  let showDrawerSourceSection = $derived(
    rawRunFacets.sources.length > 1 || draftSources.size > 0
  )
  let drawerRunLocalTagItems = $derived(
    mergeSelectedRunTagFacets(rawRunFacets.localTags.tags, draftRunLocalTags)
  )
  let showDrawerRunHasNote = $derived(
    rawRunFacets.localTags.hasNoteCount > 0 || draftRunHasNote
  )
  let showDrawerRunLocalTagSection = $derived(
    rawRunFacets.localTags.hasAnyAnnotations ||
      draftRunLocalTags.size > 0 ||
      draftRunHasNote
  )
  let drawerRunLocalTagOptionCount = $derived(
    drawerRunLocalTagItems.length + (showDrawerRunHasNote ? 1 : 0)
  )
  let drawerLocalTagQuery = $derived(drawerLocalTagSearch.trim().toLowerCase())
  let visibleDrawerRunLocalTags = $derived.by(() => {
    if (!drawerLocalTagQuery) return drawerRunLocalTagItems
    return drawerRunLocalTagItems.filter(item =>
      item.tag.toLowerCase().includes(drawerLocalTagQuery)
    )
  })
  let visibleDrawerRunHasNote = $derived(
    showDrawerRunHasNote &&
      (!drawerLocalTagQuery || 'has note'.includes(drawerLocalTagQuery))
  )

  let drawerFilterState = $derived(
    readEvalDrawerStepErrorFilters(
      searchEditorText,
      EVALS_SEARCH_DEFINITION.fields
    )
  )

  let draftDrawerState = $derived(
    readEvalDrawerStepErrorFilters(
      draftDrawerQuery,
      EVALS_SEARCH_DEFINITION.fields
    )
  )

  let activeDatasetFacetScopeKey = $derived(
    JSON.stringify({
      datasets: [...selectedDatasets],
      predicate: submittedRequest?.predicate ?? null,
    })
  )

  let drawerToolFacets = $derived(
    displayedDatasetFacets?.scopeKey === activeDatasetFacetScopeKey
      ? displayedDatasetFacets.facets.toolFacets
      : []
  )
  let drawerPatternFacets = $derived(
    displayedDatasetFacets?.scopeKey === activeDatasetFacetScopeKey
      ? displayedDatasetFacets.facets.errorPatterns
      : []
  )

  let visibleDrawerToolFacets = $derived.by(() => {
    const query = drawerToolSearch.trim().toLowerCase()
    if (!query) return drawerToolFacets
    return drawerToolFacets.filter(
      f =>
        f.name.toLowerCase().includes(query) ||
        f.kind.toLowerCase().includes(query)
    )
  })

  let visibleDrawerPatternFacets = $derived.by(() => {
    const query = drawerPatternSearch.trim().toLowerCase()
    if (!query) return drawerPatternFacets
    return drawerPatternFacets.filter(
      p =>
        p.displayPattern.toLowerCase().includes(query) ||
        p.normalizedPattern.toLowerCase().includes(query) ||
        (p.sampleMessage?.toLowerCase().includes(query) ?? false)
    )
  })

  function drawerFacetKey(facet: EvalToolErrorFacet): string {
    return `${facet.kind}\0${facet.name}\0${facet.rawName ?? ''}`
  }

  function isDraftDrawerToolSelected(facet: EvalToolErrorFacet): boolean {
    return facet.rawName
      ? draftDrawerState.tool.values.includes(facet.rawName)
      : draftDrawerState.toolKind.values.includes(facet.kind)
  }

  function isDraftDrawerToolDisabled(facet: EvalToolErrorFacet): boolean {
    if (!draftDrawerState.editable || !searchEditorAPI?.setQuery) return true
    return facet.rawName
      ? draftDrawerState.tool.custom
      : draftDrawerState.toolKind.custom
  }

  function toggleDraftDrawerTool(facet: EvalToolErrorFacet) {
    let nextNames = draftDrawerState.tool.values
    let nextKinds = draftDrawerState.toolKind.values
    if (facet.rawName) {
      const rawName = facet.rawName
      nextNames = nextNames.includes(rawName)
        ? nextNames.filter(v => v !== rawName)
        : [...nextNames, rawName]
    } else {
      nextKinds = nextKinds.includes(facet.kind)
        ? nextKinds.filter(v => v !== facet.kind)
        : [...nextKinds, facet.kind]
    }
    const next = setEvalDrawerStepErrorFilter(
      draftDrawerQuery,
      EVALS_SEARCH_DEFINITION.fields,
      {
        toolNames: nextNames,
        toolKinds: nextKinds,
        errorPatterns: draftDrawerState.errorPattern.values,
      }
    )
    if (next !== null) draftDrawerQuery = next
  }

  function toggleDraftDrawerPattern(normalizedPattern: string) {
    const current = draftDrawerState.errorPattern.values
    const nextPatterns = current.includes(normalizedPattern)
      ? current.filter(v => v !== normalizedPattern)
      : [...current, normalizedPattern]
    const next = setEvalDrawerStepErrorFilter(
      draftDrawerQuery,
      EVALS_SEARCH_DEFINITION.fields,
      {
        toolNames: draftDrawerState.tool.values,
        toolKinds: draftDrawerState.toolKind.values,
        errorPatterns: nextPatterns,
      }
    )
    if (next !== null) draftDrawerQuery = next
  }

  function exitCompareWithHistory(syncUrl: false | 'push' | 'replace') {
    cancelStepHydrations()
    stepPayloadReads.clear()
    activeStepJump = null
    compareFocusedStep = null
    filterSingleFocus = null
    filterCompareFocus = null
    compareTabRequest = null
    compareStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
    suppressedCompareSyncKey = null
    displayedBubbleStep = null
    activePayloadReadKey = null
    compareMode = false
    compareTargetIDs = []
    selectedCompareRowID = null
    focusedCompareTargetRunID = null
    compareRunReads.clear()
    pruneInactiveHydratedRuns(selectedRunID, [])
    if (syncUrl !== false && selectedRunID !== null) {
      navigateToRun(selectedRunID, syncUrl, null)
    }
  }

  function exitCompareMode() {
    exitCompareWithHistory('push')
  }

  function toggleOverviewSection() {
    actionError = null
    overviewPreference.toggle()
  }

  function isSingleRunComparable(candidate: EvalRunSummary): boolean {
    const baseID = displayedRun?.id ?? selectedRunID
    if (!baseID || candidate.id === baseID) return false
    if (displayedRun && displayedRun.id === baseID) {
      return comparableSet.has(candidate.id)
    }
    const baseRun = sortedRuns.find(r => r.id === baseID)
    const baseDataset = baseRun?.dataset.trim() ?? ''
    if (!baseDataset) return false
    return candidate.dataset.trim() === baseDataset
  }

  function handleStartCompareWithRun(targetRunID: string) {
    const baseID = displayedRun?.id ?? selectedRunID
    if (!baseID || targetRunID === baseID) return
    const targetRun = sortedRuns.find(r => r.id === targetRunID)
    if (!targetRun || !isSingleRunComparable(targetRun)) return
    launchCompareRuns(baseID, [targetRunID])
  }

  function launchCompareRuns(
    baseRunID: string,
    targetRunIDs: readonly string[]
  ) {
    const cappedTargets = targetRunIDs.slice(0, MAX_COMPARE_RUNS - 1)
    actionError = null
    activeStepJump = null
    singleFocusedStep = null
    compareFocusedStep = null
    filterSingleFocus = null
    filterCompareFocus = null
    singleTabRequest = null
    compareTabRequest = null
    singleStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
    compareStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
    suppressedSingleSyncKey = null
    suppressedCompareSyncKey = null
    displayedBubbleStep = null
    activePayloadReadKey = null
    selectedCompareRowID = null
    focusedCompareTargetRunID = null
    const nextTargetSet = new Set(cappedTargets)
    if (displayedRun && nextTargetSet.has(displayedRun.id)) {
      compareRunReads.for(displayedRun.id).seed(displayedRun)
    }
    for (const prevTargetID of compareTargetIDs) {
      if (!nextTargetSet.has(prevTargetID)) {
        compareRunReads.delete(prevTargetID)
      }
    }
    compareTargetIDs = [...cappedTargets]
    compareMode = true
    navigateToRun(baseRunID, 'push', cappedTargets)
    if (displayedRun?.id === baseRunID) {
      pruneCompareTargetsForBase(displayedRun)
    }
    for (const targetID of cappedTargets) {
      const existing = compareRunReads.get(targetID)
      if (!existing?.data && !existing?.pending) {
        void loadCompareTargetRun(targetID)
      }
    }
  }

  function focusCompareRun(runID: string) {
    if (!compareMode) return
    const currentBaseID = displayedRun?.id ?? selectedRunID
    if (runID === currentBaseID) return
    focusedCompareTargetRunID = runID
    const parsed = parseCompareRowID(selectedCompareRowID)
    if (
      parsed &&
      (parsed.kind === 'run' ||
        parsed.kind === 'repeat' ||
        parsed.kind === 'step')
    ) {
      selectedCompareRowID = compareCaseRowID(parsed.caseID)
    }
  }

  function handleSelectCompareTargetRun(targetRunID: string) {
    if (!compareMode || !compareModel) return
    if (!compareModel.targetRuns.some(run => run.id === targetRunID)) return
    focusedCompareTargetRunID = targetRunID
    const currentCaseID =
      caseIDFromCompareRowID(selectedCompareRowID) ??
      (compareDetailState?.resolution.kind === 'compare'
        ? compareDetailState.resolution.row.caseID
        : compareModel.rows[0]?.caseID) ??
      null
    if (currentCaseID) {
      selectedCompareRowID = compareRunRowID(currentCaseID, targetRunID)
    }
  }

  function openSingleRun(runID: string) {
    actionError = null
    if (!compareMode && runID === selectedRunID) return
    activeStepJump = null
    navigateToRun(runID, 'push', null)
  }

  function addBrushedCompareRuns(
    brushedRunIDs: readonly string[],
    additive: boolean = false
  ) {
    const result = resolveBrushedCompareSelection({
      brushedRunIDs,
      runs: overviewRuns,
      compareMode,
      baseRunID: displayedRun?.id ?? selectedRunID,
      targetRunIDs: compareTargetIDs,
      comparableRunIDs: displayedRun?.comparableRunIDs ?? [],
      enforceComparableList: displayedRun !== null,
      activeRunID: selectedRunID,
      additive,
      yMetric: paretoYMetric,
    })
    if (result.kind === 'none') return
    if (result.kind === 'select-single') {
      openSingleRun(result.runID)
      return
    }
    if (result.kind === 'add-targets') {
      actionError = null
      const nextTargets = [...compareTargetIDs, ...result.addedRunIDs]
      compareTargetIDs = nextTargets
      if (selectedRunID !== null) {
        navigateToRun(selectedRunID, 'push', nextTargets)
      }
      for (const targetID of result.addedRunIDs) {
        void loadCompareTargetRun(targetID)
      }
      return
    }
    launchCompareRuns(result.baseRunID, result.targetRunIDs)
  }

  function handleSetCompareBase(nextBaseID: string) {
    if (!compareMode || !displayedRun) return
    const prevBaseDetail = displayedRun
    const swapped = swapCompareBase(
      prevBaseDetail.id,
      compareTargetIDs,
      nextBaseID
    )
    if (swapped.baseRunID === prevBaseDetail.id) return

    const promotedDetail = compareRunReads.get(nextBaseID)?.data ?? null
    compareRunReads.for(prevBaseDetail.id).seed(prevBaseDetail)
    compareRunReads.delete(nextBaseID)
    compareTargetIDs = swapped.targetRunIDs
    selectedCompareRowID = null
    focusedCompareTargetRunID = null
    if (promotedDetail) {
      displayedRun = promotedDetail
      runDetailRead.seed(promotedDetail)
      skipNextRunLoadID = nextBaseID
    } else {
      displayedRun = null
      runDetailRead.clear()
    }
    navigateToRun(nextBaseID, 'push', swapped.targetRunIDs)
  }

  function toggleCompareRun(runID: string) {
    if (!compareMode || !displayedRun) return
    const prevBaseID = displayedRun.id
    const isCurrentlyBase = runID === prevBaseID
    const isCurrentlyTarget = compareTargetIDs.includes(runID)

    if (isCurrentlyBase || isCurrentlyTarget) {
      const unchecked = uncheckCompareRun(prevBaseID, compareTargetIDs, runID)
      if (
        unchecked.baseRunID === prevBaseID &&
        unchecked.targetRunIDs.length === compareTargetIDs.length
      ) {
        return
      }
      if (unchecked.targetRunIDs.length === 0) {
        const nextBaseID = unchecked.baseRunID
        const promotedDetail = isCurrentlyBase
          ? (compareRunReads.get(nextBaseID)?.data ?? null)
          : null
        if (isCurrentlyBase) {
          exitCompareWithHistory(false)
          selectedTreeRowID = null
          if (promotedDetail) {
            displayedRun = promotedDetail
            runDetailRead.seed(promotedDetail)
            skipNextRunLoadID = nextBaseID
          } else {
            displayedRun = null
            runDetailRead.clear()
          }
          purgeHydratedRun(prevBaseID)
          navigateToRun(nextBaseID, 'push', null)
        } else {
          exitCompareWithHistory('push')
        }
        return
      }
      if (isCurrentlyBase) {
        const promotedDetail =
          compareRunReads.get(unchecked.baseRunID)?.data ?? null
        compareRunReads.delete(unchecked.baseRunID)
        compareTargetIDs = unchecked.targetRunIDs
        selectedCompareRowID = null
        if (promotedDetail) {
          displayedRun = promotedDetail
          runDetailRead.seed(promotedDetail)
          skipNextRunLoadID = unchecked.baseRunID
        } else {
          displayedRun = null
          runDetailRead.clear()
        }
        purgeHydratedRun(prevBaseID)
        navigateToRun(unchecked.baseRunID, 'push', unchecked.targetRunIDs)
        return
      }
      compareTargetIDs = unchecked.targetRunIDs
      compareRunReads.delete(runID)
      purgeHydratedRun(runID)
      navigateToRun(prevBaseID, 'push', unchecked.targetRunIDs)
      return
    }

    if (!comparableSet.has(runID)) return
    if (1 + compareTargetIDs.length >= MAX_COMPARE_RUNS) return
    const nextTargets = [...compareTargetIDs, runID]
    compareTargetIDs = nextTargets
    navigateToRun(prevBaseID, 'push', nextTargets)
    void loadCompareTargetRun(runID)
  }

  function selectRun(runID: string) {
    actionError = null
    if (runID !== selectedRunID) {
      activeStepJump = null
      navigateToRun(runID, 'push')
    }
  }

  function selectByIndex(targetIndex: number) {
    if (sortedRuns.length === 0) return
    const clamped = Math.max(0, Math.min(sortedRuns.length - 1, targetIndex))
    const target = sortedRuns[clamped]
    if (target) selectRun(target.id)
  }

  async function deleteSelectedRun() {
    const runID = selectedRunID
    if (!runID) return
    actionError = null
    const currentIdx = sortedRuns.findIndex(r => r.id === runID)
    const fallbackRun =
      sortedRuns[currentIdx + 1] ?? sortedRuns[currentIdx - 1] ?? null
    try {
      await telemetryAPI.deleteEvalRun(runID)
      if (displayedRun?.id === runID) {
        displayedRun = null
        selectedTreeRowID = null
      }
      displayedCase = null
      lastCaseRequestKey = ''
      singleFocusedStep = null
      compareFocusedStep = null
      suppressedSingleSyncKey = null
      suppressedCompareSyncKey = null
      displayedBubbleStep = null
      activePayloadReadKey = null
      caseDetailRead.clear()
      cancelStepHydrations()
      purgeHydratedRun(runID)
      if (compareMode) {
        exitCompareWithHistory(false)
      }
      runDetailRead.clear()
      navigateToRun(fallbackRun ? fallbackRun.id : null, 'replace', null)
      void totals?.refresh()
      await loadRuns()
    } catch (err) {
      actionError =
        err instanceof Error
          ? err.message
          : 'Could not delete the selected run.'
    }
  }

  async function clearAllEvalRuns() {
    if (!confirmDeleteAll('eval')) return
    actionError = null
    try {
      await telemetryAPI.clearEvals()
      cancelStepHydrations()
      stepPayloadReads.clear()
      hydratedStepsByRun = new Map()
      hydratedStepPayloads = new Map()
      stepPayloadAccess.clear()
      displayedRun = null
      selectedTreeRowID = null
      displayedCase = null
      lastCaseRequestKey = ''
      singleFocusedStep = null
      compareFocusedStep = null
      filterSingleFocus = null
      filterCompareFocus = null
      singleTabRequest = null
      compareTabRequest = null
      singleStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
      compareStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
      displayedTreeFacets = null
      displayedDatasetFacets = null
      lastTreeFacetReqKey = ''
      lastTreeFacetRunRef = null
      suppressedSingleSyncKey = null
      suppressedCompareSyncKey = null
      displayedBubbleStep = null
      activePayloadReadKey = null
      displayedOverview = null
      displayedOverviewScopeKey = ''
      lastOverviewRequestKey = ''
      clearLegendFilters()
      knownDatasets.clear()
      selectedDatasets.clear()
      draftDatasets.clear()
      selectedModels.clear()
      draftModels.clear()
      selectedAgents.clear()
      draftAgents.clear()
      selectedSources.clear()
      draftSources.clear()
      selectedRunLocalTags.clear()
      draftRunLocalTags.clear()
      filterRunHasNote = false
      draftRunHasNote = false
      annotationOverlays.clear()
      compareRunReads.clear()
      compareMode = false
      compareTargetIDs = []
      selectedCompareRowID = null
      focusedCompareTargetRunID = null
      caseDetailRead.clear()
      runDetailRead.clear()
      overviewRead.clear()
      treeErrorFacetsRead.clear()
      datasetErrorFacetsRead.clear()
      listRead.clear()
      navigate('/evals', 'replace')
      void totals?.refresh()
      await readGroup.refresh()
    } catch (err) {
      actionError =
        err instanceof Error
          ? err.message
          : 'Could not delete all evaluation runs.'
    }
  }

  let retainedListError = $derived(
    listRead.error && runs.length > 0 ? listRead.error : null
  )

  let retainedRunError = $derived(
    runDetailRead.error && displayedRun ? runDetailRead.error : null
  )

  let compareErrors = $derived(
    compareTargetIDs.flatMap(runID => {
      const err = compareRunReads.get(runID)?.error
      if (!err) return []
      const summary = runs.find(r => r.id === runID)
      const label = summary
        ? (runDisplayNames.get(summary.id) ?? summary.name)
        : runID
      return [{ runID, label, error: err }]
    })
  )

  let hasActiveSearch = $derived(Boolean(submittedRequest?.predicate))

  let matchingCaseCountByRunID = $derived.by(() => {
    const counts = new Map<string, number>()
    const activePredicate = submittedRequest?.predicate ?? null
    if (!activePredicate) return counts
    const addLoadedRun = (detail: EvalRunDetail | undefined) => {
      if (!detail) return
      if (
        loadedPredicateByRun.has(detail) &&
        loadedPredicateByRun.get(detail) !== activePredicate
      ) {
        return
      }
      let matchedCount = 0
      for (const tc of detail.cases) {
        if (tc.matched !== false) matchedCount++
      }
      counts.set(detail.id, matchedCount)
    }
    addLoadedRun(runDetailRead.data)
    for (const targetID of compareTargetIDs) {
      addLoadedRun(compareRunReads.get(targetID)?.data)
    }
    return counts
  })

  let detailPending = $derived(
    runDetailRead.pending ||
      (compareMode && compareRunReads.pending) ||
      caseDetailRead.pending ||
      stepPayloadReads.pending ||
      (activeCaseTarget !== null &&
        !resolvedCaseDetail &&
        !caseDetailRead.error)
  )

  let detailError = $derived(
    caseDetailRead.error ??
      (activePayloadReadKey
        ? (stepPayloadReads.get(activePayloadReadKey)?.error ?? null)
        : null)
  )

  let loadingMessage = $derived(
    runDetailRead.pending
      ? 'Loading selected run…'
      : compareRunReads.pending
        ? 'Loading compared runs…'
        : caseDetailRead.pending
          ? 'Loading test case details…'
          : stepPayloadReads.pending
            ? 'Loading step details…'
            : listRead.pending
              ? 'Loading runs…'
              : undefined
  )

  let loadingRequestKey = $derived(
    runDetailRead.pending
      ? `eval-detail:${runDetailRead.requestKey}`
      : compareRunReads.pending
        ? `eval-compare:${compareRunReads.requestKey}`
        : caseDetailRead.pending
          ? `eval-case:${caseDetailRead.requestKey}`
          : stepPayloadReads.pending
            ? `eval-step:${stepPayloadReads.requestKey}`
            : `eval-list:${listRead.requestKey}`
  )
</script>

{#snippet evalNavLeadingAfter()}
  <IconButton
    label="Overview"
    aria-pressed={overviewOpen}
    tooltip={overviewOpen ? 'Hide overview' : 'Show overview'}
    disabled={sortedRuns.length === 0 && !overviewOpen}
    onclick={toggleOverviewSection}
  >
    <HugeiconsIcon
      icon={ChartScatterIcon}
      size={17}
      strokeWidth={1.5}
      class={overviewOpen ? 'text-primary' : undefined}
      aria-hidden="true"
    />
  </IconButton>
{/snippet}

{#snippet reasoningFilterFooter(close: () => void)}
  <button
    type="button"
    class="btn btn-ghost btn-sm text-sm font-normal"
    aria-label="Clear reasoning filter"
    onclick={() => {
      selectedReasoningLevels.clear()
      close()
    }}
  >
    Clear
  </button>
{/snippet}

{#snippet promptFilterFooter(close: () => void)}
  <button
    type="button"
    class="btn btn-ghost btn-sm text-sm font-normal"
    aria-label="Clear prompt filter"
    onclick={() => {
      selectedPromptVariants.clear()
      close()
    }}
  >
    Clear
  </button>
{/snippet}

{#snippet evalOverviewSummary()}
  {@const hasLegendControls =
    overviewLegendModel.reasoningLevels.length > 0 ||
    overviewLegendModel.promptLevels.length > 0}
  {@const legendCountText = isLegendFiltered
    ? `${visibleOverviewRuns.length}/${overviewRuns.length}`
    : `${overviewRuns.length}`}
  <div
    class="eval-overview-legend"
    class:eval-overview-legend--no-controls={!hasLegendControls}
    aria-label="Overview legend"
  >
    <div class="eval-overview-legend__heading">
      <span class="truncate" title={overviewDatasetScope.title}>
        {overviewDatasetScope.title}
      </span>
      <span class="shrink-0 tabular-nums">[{legendCountText}]</span>
    </div>

    {#if overviewRead.error}
      <div
        class="eval-overview-legend__error flex items-center justify-between gap-2 text-xs text-error"
        role="alert"
      >
        <span class="min-w-0">{overviewRead.error}</span>
        <button
          type="button"
          class="btn btn-ghost btn-xs shrink-0 font-normal"
          onclick={() => void loadOverviewData()}
        >
          Retry
        </button>
      </div>
    {/if}

    {#if overviewLegendModel.families.length > 0}
      <div
        class="eval-overview-legend__families"
        style:--family-rows={Math.min(3, overviewLegendModel.families.length)}
        role="group"
        aria-label="Model families"
      >
        {#each overviewLegendModel.families as row (row.key)}
          {@const isVisible = !hiddenLegendFamilies.has(row.key)}
          <button
            type="button"
            class="eval-overview-legend__family"
            class:eval-overview-legend__family--hidden={!row.disabled &&
              !isVisible}
            aria-pressed={isVisible}
            disabled={row.disabled}
            use:floatingTooltip={row.bestScoreText
              ? `${row.label} · best ${row.bestScoreText}`
              : row.label}
            onclick={() => handleLegendFamilyClick(row.key)}
          >
            <span
              class="eval-overview-legend__dot"
              style:background-color={row.color}
              aria-hidden="true"
            ></span>
            <span class="eval-overview-legend__name">
              {row.label}
            </span>
            <span
              class="badge-count eval-overview-legend__count shrink-0 pl-1 text-right text-xs tabular-nums"
            >
              [{row.runCount}]
            </span>
          </button>
        {/each}
      </div>
    {/if}

    {#if hasLegendControls}
      <div class="eval-overview-legend__controls">
        {#if overviewLegendModel.reasoningLevels.length > 0}
          <FilterPopover
            label="Reasoning"
            anchor="inward"
            showHeader={false}
            count={selectedReasoningLevels.size}
            valueSummary={reasoningValueSummary}
            triggerClass="chart-axis-control__trigger"
            popoverClass="chart-axis-control__menu"
            footer={selectedReasoningLevels.size > 0
              ? reasoningFilterFooter
              : undefined}
          >
            {#snippet indicator(open)}
              <HugeiconsIcon
                icon={ArrowDown01Icon}
                size={13}
                strokeWidth={1.75}
                class="popover-indicator shrink-0 {open
                  ? 'popover-indicator--open'
                  : ''}"
                aria-hidden="true"
              />
            {/snippet}

            <div class="chart-axis-control__popover">
              <div class="filter-options chart-axis-control__options">
                {#each overviewLegendModel.reasoningLevels as level (level)}
                  {@const count =
                    overviewLegendModel.reasoningCounts.get(level) ?? 0}
                  <FilterOption
                    label={`Reasoning ${level} [${count}]`}
                    selected={selectedReasoningLevels.has(level)}
                    onclick={() =>
                      toggleStringSet(selectedReasoningLevels, level)}
                  >
                    <span class="min-w-0 flex-1 truncate">{level}</span>
                    <span class="shrink-0 tabular-nums text-subtle">
                      [{count}]
                    </span>
                  </FilterOption>
                {/each}
              </div>
            </div>
          </FilterPopover>
        {/if}

        {#if overviewLegendModel.promptLevels.length > 0}
          <FilterPopover
            label="Prompt"
            anchor="inward"
            showHeader={false}
            count={selectedPromptVariants.size}
            valueSummary={promptValueSummary}
            triggerClass="chart-axis-control__trigger"
            popoverClass="chart-axis-control__menu"
            footer={selectedPromptVariants.size > 0
              ? promptFilterFooter
              : undefined}
          >
            {#snippet indicator(open)}
              <HugeiconsIcon
                icon={ArrowDown01Icon}
                size={13}
                strokeWidth={1.75}
                class="popover-indicator shrink-0 {open
                  ? 'popover-indicator--open'
                  : ''}"
                aria-hidden="true"
              />
            {/snippet}

            <div class="chart-axis-control__popover">
              <div class="filter-options chart-axis-control__options">
                {#each overviewLegendModel.promptLevels as prompt (prompt)}
                  {@const count =
                    overviewLegendModel.promptCounts.get(prompt) ?? 0}
                  <FilterOption
                    label={`Prompt ${prompt} [${count}]`}
                    selected={selectedPromptVariants.has(prompt)}
                    onclick={() =>
                      toggleStringSet(selectedPromptVariants, prompt)}
                  >
                    <span class="min-w-0 flex-1 truncate">{prompt}</span>
                    <span class="shrink-0 tabular-nums text-subtle">
                      [{count}]
                    </span>
                  </FilterOption>
                {/each}
              </div>
            </div>
          </FilterPopover>
        {/if}
      </div>
    {/if}
  </div>
{/snippet}

{#snippet evalDrawerTitleAction()}
  <button
    type="button"
    class="btn btn-ghost btn-sm text-sm font-normal text-primary"
    aria-label="Clear comparison"
    use:floatingTooltip={'Exit compare mode'}
    onclick={exitCompareMode}
  >
    Clear
  </button>
{/snippet}

{#snippet evalOverview()}
  <OverviewSection
    open={overviewOpen &&
      sortedRuns.length > 0 &&
      !(listRead.error && runs.length === 0)}
    ariaLabel="Dataset overview"
  >
    <EvalParetoChart
      scatter={paretoScatter}
      yMetric={paretoYMetric}
      xMetric={effectiveParetoXMetric}
      xScaleMode={paretoXScaleOverrides[effectiveParetoXMetric]}
      {compareMode}
      activeRunID={selectedRunID}
      comparedRunIDs={paretoComparedRunIDs}
      {hoveredRunID}
      filteredByLegend={isLegendFiltered}
      legend={overviewRuns.length > 0 || Boolean(overviewRead.error)
        ? evalOverviewSummary
        : undefined}
      onChangeYMetric={next => (paretoYMetric = next)}
      onChangeXMetric={next => (paretoXMetricOverride = next)}
      onChangeXScaleMode={next => {
        paretoXScaleOverrides = {
          ...paretoXScaleOverrides,
          [effectiveParetoXMetric]: next,
        }
      }}
      onSelectRun={openSingleRun}
      onFocusCompareRun={focusCompareRun}
      onStartCompareRun={handleStartCompareWithRun}
      onToggleCompareRun={toggleCompareRun}
      onAddCompareRuns={addBrushedCompareRuns}
      onHoverRunChange={next => (hoveredRunID = next)}
    />
  </OverviewSection>
{/snippet}

{#snippet drawerRunLocalTagOptions(
  tags: typeof drawerRunLocalTagItems,
  includeHasNote: boolean,
  showEmptyHint: boolean
)}
  <div class="filter-options" role="group" aria-label="Local tags options">
    {#each tags as facet (facet.tag)}
      <FilterOption
        label={`Local tag ${facet.tag} [${facet.count}]`}
        selected={draftRunLocalTags.has(facet.tag)}
        onclick={() => toggleStringSet(draftRunLocalTags, facet.tag)}
      >
        <HugeiconsIcon
          icon={Tag01Icon}
          size={14}
          strokeWidth={1.6}
          class="shrink-0 text-subtle"
          aria-hidden="true"
        />
        <span class="min-w-0 truncate">{facet.tag}</span>
        <span class="shrink-0 tabular-nums text-subtle">[{facet.count}]</span>
      </FilterOption>
    {/each}
    {#if includeHasNote}
      <FilterOption
        label={`Has note [${rawRunFacets.localTags.hasNoteCount}]`}
        selected={draftRunHasNote}
        onclick={() => (draftRunHasNote = !draftRunHasNote)}
      >
        <span class="min-w-0 truncate text-subtle">has note</span>
        <span class="shrink-0 tabular-nums text-subtle">
          [{rawRunFacets.localTags.hasNoteCount}]
        </span>
      </FilterOption>
    {/if}
    {#if showEmptyHint && tags.length === 0 && !includeHasNote}
      <p class="filter-hint">No matching local tags.</p>
    {/if}
  </div>
{/snippet}

{#snippet evalDrawerFooter()}
  <SignalDrawerFooter
    label="eval"
    onDeleteAll={() => void clearAllEvalRuns()}
  />
{/snippet}

{#snippet evalPageFooter()}
  {#if compareMode}
    <SignalFooter
      index={activeCompareTargetIndex}
      total={activeCompareNonBaseRunIDs.length}
      label="compared run"
      onFirst={() => selectCompareTargetAt(0)}
      onPrev={() => selectCompareTargetAt(activeCompareTargetIndex - 1)}
      onNext={() => selectCompareTargetAt(activeCompareTargetIndex + 1)}
      onLast={() =>
        selectCompareTargetAt(activeCompareNonBaseRunIDs.length - 1)}
    />
  {:else}
    <SignalFooter
      index={selectedIndex}
      total={sortedRuns.length}
      label="run"
      onFirst={() => selectByIndex(0)}
      onPrev={() => selectByIndex(selectedIndex - 1)}
      onNext={() => selectByIndex(selectedIndex + 1)}
      onLast={() => selectByIndex(sortedRuns.length - 1)}
      onDelete={selectedRunID !== null
        ? () => void deleteSelectedRun()
        : undefined}
    />
  {/if}
{/snippet}

<PageLayout
  mainTitle="Evals"
  mainSurface="base"
  items={sortedRuns}
  selectedID={selectedRunID}
  drawerID="signal-drawer"
  drawerLabel="Evals"
  drawerEmptyHint={selectedDatasets.size > 0 ||
  hasRunSummaryFilters ||
  Boolean(submittedRequest?.predicate)
    ? 'Try adjusting your search or filters.'
    : 'Import an evaluation directory or file to get started.'}
  itemKey={run => run.id}
  sortKey={`${sortColumn}:${sortDirection}`}
  onRefresh={() => void readGroup.refresh()}
  loading={listRead.pending && listRead.data === undefined}
  {loadingMessage}
  {loadingRequestKey}
  hideTimeFilter={true}
  navigationLeadingAfter={evalNavLeadingAfter}
  drawerTitleAction={compareMode ? evalDrawerTitleAction : undefined}
  overview={evalOverview}
  drawerFooter={evalDrawerFooter}
  pageFooter={showEvalPageFooter ? evalPageFooter : undefined}
>
  {#snippet drawerSearch()}
    <SearchEditor
      definition={EVALS_SEARCH_DEFINITION}
      variant="drawer"
      onReady={api => {
        searchEditorAPI = api
      }}
      onQueryChange={text => {
        searchEditorText = text
      }}
      onSearchRequest={handleSearchRequest}
    />
  {/snippet}

  {#snippet drawerControls()}
    <ListHeaderControls label="Evals list controls">
      {#snippet sort()}
        <DrawerSortControl
          options={SORT_OPTIONS}
          value={sortColumn}
          direction={sortDirection}
          onchange={handleSortChange}
        />
      {/snippet}
      {#snippet filters()}
        {@const activeDrawerCount =
          selectedDatasets.size +
          selectedModels.size +
          selectedAgents.size +
          selectedSources.size +
          selectedRunLocalTags.size +
          (filterRunHasNote ? 1 : 0) +
          drawerFilterState.tool.values.length +
          drawerFilterState.toolKind.values.length +
          drawerFilterState.errorPattern.values.length}
        {@const customDrawerQuery =
          !drawerFilterState.editable ||
          drawerFilterState.tool.custom ||
          drawerFilterState.toolKind.custom ||
          drawerFilterState.errorPattern.custom}
        {@const draftDrawerEmpty =
          draftDatasets.size === 0 &&
          draftModels.size === 0 &&
          draftAgents.size === 0 &&
          draftSources.size === 0 &&
          draftRunLocalTags.size === 0 &&
          !draftRunHasNote &&
          draftDrawerState.tool.values.length === 0 &&
          draftDrawerState.toolKind.values.length === 0 &&
          draftDrawerState.errorPattern.values.length === 0}
        {@const draftDrawerUnchanged =
          setsEqual(draftDatasets, selectedDatasets) &&
          setsEqual(draftModels, selectedModels) &&
          setsEqual(draftAgents, selectedAgents) &&
          setsEqual(draftSources, selectedSources) &&
          setsEqual(draftRunLocalTags, selectedRunLocalTags) &&
          draftRunHasNote === filterRunHasNote &&
          draftDrawerQuery === searchEditorText}
        <FilterPopover
          label="Filters"
          popoverClass="filter-popover--choices"
          compact
          showHeader={false}
          showCount
          count={activeDrawerCount}
          custom={customDrawerQuery}
          onOpenChange={open => {
            if (open) {
              syncDraftFromSelected()
              datasetSearch = ''
              drawerFilterOpenNonce++
            }
          }}
        >
          {#snippet icon()}
            <HugeiconsIcon
              icon={FilterIcon}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          {/snippet}

          {#snippet footer(close)}
            <button
              type="button"
              class="btn btn-ghost btn-sm text-sm font-normal"
              aria-label="Clear filters"
              disabled={draftDrawerEmpty && activeDrawerCount === 0}
              onclick={() => clearAndApplyDatasets(close)}
            >
              Clear
            </button>
            <button
              type="button"
              class="btn btn-ghost btn-sm text-sm font-normal text-primary"
              disabled={draftDrawerUnchanged}
              onclick={() => {
                applyDraftDatasets()
                close()
              }}
            >
              Apply
            </button>
          {/snippet}

          {#if !draftDrawerState.editable && (drawerToolFacets.length > 0 || drawerPatternFacets.length > 0)}
            <p class="filter-hint" role="status">Edit query in search</p>
          {/if}

          {#if datasetErrorFacetsRead.error}
            <div
              class="flex items-center justify-between gap-2 px-2 py-1 text-xs text-error"
              role="alert"
            >
              <span class="min-w-0 truncate">
                Could not load step error filters.
              </span>
              <button
                type="button"
                class="btn btn-ghost btn-xs shrink-0 font-normal"
                onclick={() => void loadDatasetStepErrorFacets()}
              >
                Retry
              </button>
            </div>
          {/if}

          <ListFilter
            label="Find datasets"
            placeholder="Find datasets…"
            bind:value={datasetSearch}
          >
            {#snippet children(filterToggle, filterField)}
              <div class="mb-2 flex min-h-8 min-w-0 items-center gap-2">
                <span class="min-w-0 flex-1 text-sm text-subtle">
                  Dataset
                </span>
                {@render filterToggle()}
              </div>
              {@render filterField()}
              <div
                class="filter-options"
                role="group"
                aria-label="Dataset options"
              >
                {#each visibleDatasets as dataset (dataset)}
                  {@const datasetCount =
                    rawRunFacets.datasetCounts.get(dataset) ?? 0}
                  <FilterOption
                    label={`Dataset ${dataset} [${datasetCount}]`}
                    selected={draftDatasets.has(dataset)}
                    onclick={() => toggleStringSet(draftDatasets, dataset)}
                  >
                    <span class="min-w-0 truncate" title={dataset}>
                      {dataset}
                    </span>
                    <span class="shrink-0 tabular-nums text-subtle">
                      [{datasetCount}]
                    </span>
                  </FilterOption>
                {:else}
                  <p class="filter-hint">
                    {datasetSearch
                      ? 'No matching datasets.'
                      : 'No datasets recorded yet.'}
                  </p>
                {/each}
              </div>
            {/snippet}
          </ListFilter>

          {#if drawerModelOptions.length > 0}
            <span class="separator" aria-hidden="true"></span>
            <EvalDrawerFacetSection
              label="Model"
              searchLabel="Find models"
              searchPlaceholder="Find models…"
              emptyText="No matching models."
              options={drawerModelOptions}
              selected={draftModels}
              resetNonce={drawerFilterOpenNonce}
              onToggle={value => toggleStringSet(draftModels, value)}
            />
          {/if}

          {#if drawerAgentOptions.length > 0}
            <span class="separator" aria-hidden="true"></span>
            <EvalDrawerFacetSection
              label="Agent"
              searchLabel="Find agents"
              searchPlaceholder="Find agents…"
              emptyText="No matching agents."
              options={drawerAgentOptions}
              selected={draftAgents}
              resetNonce={drawerFilterOpenNonce}
              onToggle={value => toggleStringSet(draftAgents, value)}
            />
          {/if}

          {#if showDrawerSourceSection}
            <span class="separator" aria-hidden="true"></span>
            <EvalDrawerFacetSection
              label="Source"
              searchLabel="Find sources"
              searchPlaceholder="Find sources…"
              emptyText="No matching sources."
              options={drawerSourceOptions}
              selected={draftSources}
              resetNonce={drawerFilterOpenNonce}
              onToggle={value => toggleStringSet(draftSources, value)}
            />
          {/if}

          {#if showDrawerRunLocalTagSection}
            <span class="separator" aria-hidden="true"></span>
            {#if drawerRunLocalTagOptionCount > 6}
              <ListFilter
                label="Find local tags"
                placeholder="Find tags…"
                bind:value={drawerLocalTagSearch}
              >
                {#snippet children(filterToggle, filterField)}
                  <FieldGroup label="Local tags" bare>
                    {#snippet headerAction()}
                      <span class="min-w-0 flex-1">Local tags</span>
                      {@render filterToggle()}
                    {/snippet}
                    {@render filterField()}
                    {@render drawerRunLocalTagOptions(
                      visibleDrawerRunLocalTags,
                      visibleDrawerRunHasNote,
                      true
                    )}
                  </FieldGroup>
                {/snippet}
              </ListFilter>
            {:else}
              <FieldGroup label="Local tags" bare>
                {@render drawerRunLocalTagOptions(
                  drawerRunLocalTagItems,
                  showDrawerRunHasNote,
                  false
                )}
              </FieldGroup>
            {/if}
          {/if}

          {#if drawerToolFacets.length > 0 || drawerPatternFacets.length > 0}
            <span class="separator" aria-hidden="true"></span>
          {/if}

          {#if drawerToolFacets.length > 0}
            {#if drawerToolFacets.length > 6}
              <ListFilter
                label="Find failing tools"
                placeholder="Find tools…"
                bind:value={drawerToolSearch}
              >
                {#snippet children(filterToggle, filterField)}
                  <FieldGroup label="Failing tools" bare>
                    {#snippet headerAction()}
                      <span class="min-w-0 flex-1">Failing tools</span>
                      {@render filterToggle()}
                    {/snippet}
                    {@render filterField()}
                    {#if (draftDrawerState.tool.custom || draftDrawerState.toolKind.custom) && draftDrawerState.editable}
                      <p class="filter-hint">Edit tool filter in search</p>
                    {/if}
                    <div
                      class="filter-options"
                      role="group"
                      aria-label="Failing tools options"
                    >
                      {#each visibleDrawerToolFacets as facet (drawerFacetKey(facet))}
                        <FilterOption
                          label={`Failing tool ${facet.name} [${facet.caseCount}]`}
                          title={formatToolErrorFacetTitle(facet)}
                          selected={isDraftDrawerToolSelected(facet)}
                          disabled={isDraftDrawerToolDisabled(facet)}
                          onclick={() => toggleDraftDrawerTool(facet)}
                        >
                          <EvalStepIcon
                            kind={facet.kind}
                            hasError={true}
                            color="var(--color-error)"
                          />
                          <span class="min-w-0 truncate">{facet.name}</span>
                          <span class="shrink-0 tabular-nums text-subtle">
                            [{facet.caseCount}]
                          </span>
                        </FilterOption>
                      {:else}
                        <p class="filter-hint">No matching failing tools.</p>
                      {/each}
                    </div>
                  </FieldGroup>
                {/snippet}
              </ListFilter>
            {:else}
              <FieldGroup label="Failing tools" bare>
                {#if (draftDrawerState.tool.custom || draftDrawerState.toolKind.custom) && draftDrawerState.editable}
                  <p class="filter-hint">Edit tool filter in search</p>
                {/if}
                <div
                  class="filter-options"
                  role="group"
                  aria-label="Failing tools options"
                >
                  {#each drawerToolFacets as facet (drawerFacetKey(facet))}
                    <FilterOption
                      label={`Failing tool ${facet.name} [${facet.caseCount}]`}
                      title={formatToolErrorFacetTitle(facet)}
                      selected={isDraftDrawerToolSelected(facet)}
                      disabled={isDraftDrawerToolDisabled(facet)}
                      onclick={() => toggleDraftDrawerTool(facet)}
                    >
                      <EvalStepIcon
                        kind={facet.kind}
                        hasError={true}
                        color="var(--color-error)"
                      />
                      <span class="min-w-0 truncate">{facet.name}</span>
                      <span class="shrink-0 tabular-nums text-subtle">
                        [{facet.caseCount}]
                      </span>
                    </FilterOption>
                  {/each}
                </div>
              </FieldGroup>
            {/if}
          {/if}

          {#if drawerPatternFacets.length > 0}
            {#if drawerPatternFacets.length > 6}
              <ListFilter
                label="Find error patterns"
                placeholder="Find patterns…"
                bind:value={drawerPatternSearch}
              >
                {#snippet children(filterToggle, filterField)}
                  <FieldGroup label="Error patterns" bare>
                    {#snippet headerAction()}
                      <span class="min-w-0 flex-1">Error patterns</span>
                      {@render filterToggle()}
                    {/snippet}
                    {@render filterField()}
                    {#if draftDrawerState.errorPattern.custom && draftDrawerState.editable}
                      <p class="filter-hint">Edit error pattern in search</p>
                    {/if}
                    <div
                      class="filter-options"
                      role="group"
                      aria-label="Error patterns options"
                    >
                      {#each visibleDrawerPatternFacets as facet (facet.patternKey)}
                        <FilterOption
                          label={`Error pattern ${facet.displayPattern} [${facet.caseCount}]`}
                          title={formatErrorPatternFacetTitle(facet)}
                          selected={draftDrawerState.errorPattern.values.includes(
                            facet.normalizedPattern
                          )}
                          disabled={!draftDrawerState.editable ||
                            draftDrawerState.errorPattern.custom ||
                            !searchEditorAPI?.setQuery}
                          onclick={() =>
                            toggleDraftDrawerPattern(facet.normalizedPattern)}
                        >
                          <span class="filter-dot bg-error" aria-hidden="true"
                          ></span>
                          <span class="min-w-0 truncate">
                            {facet.displayPattern}
                          </span>
                          <span class="shrink-0 tabular-nums text-subtle">
                            [{facet.caseCount}]
                          </span>
                        </FilterOption>
                      {:else}
                        <p class="filter-hint">No matching error patterns.</p>
                      {/each}
                    </div>
                  </FieldGroup>
                {/snippet}
              </ListFilter>
            {:else}
              <FieldGroup label="Error patterns" bare>
                {#if draftDrawerState.errorPattern.custom && draftDrawerState.editable}
                  <p class="filter-hint">Edit error pattern in search</p>
                {/if}
                <div
                  class="filter-options"
                  role="group"
                  aria-label="Error patterns options"
                >
                  {#each drawerPatternFacets as facet (facet.patternKey)}
                    <FilterOption
                      label={`Error pattern ${facet.displayPattern} [${facet.caseCount}]`}
                      title={formatErrorPatternFacetTitle(facet)}
                      selected={draftDrawerState.errorPattern.values.includes(
                        facet.normalizedPattern
                      )}
                      disabled={!draftDrawerState.editable ||
                        draftDrawerState.errorPattern.custom ||
                        !searchEditorAPI?.setQuery}
                      onclick={() =>
                        toggleDraftDrawerPattern(facet.normalizedPattern)}
                    >
                      <span class="filter-dot bg-error" aria-hidden="true"
                      ></span>
                      <span class="min-w-0 truncate">
                        {facet.displayPattern}
                      </span>
                      <span class="shrink-0 tabular-nums text-subtle">
                        [{facet.caseCount}]
                      </span>
                    </FilterOption>
                  {/each}
                </div>
              </FieldGroup>
            {/if}
          {/if}
        </FilterPopover>
      {/snippet}
    </ListHeaderControls>
  {/snippet}

  {#snippet itemSnippet(run, selected)}
    <EvalRunCard
      {run}
      displayName={runDisplayNames.get(run.id)}
      {selected}
      {compareMode}
      isBase={compareMode && displayedRun?.id === run.id}
      canUncheckBase={compareTargetIDs.length > 0}
      canSetBase={Boolean(compareRunReads.get(run.id)?.data)}
      comparable={!compareMode ||
        displayedRun === null ||
        comparableSet.has(run.id)}
      checked={compareMode &&
        (displayedRun?.id === run.id || compareTargetIDs.includes(run.id))}
      compareLimitReached={compareMode &&
        1 + compareTargetIDs.length >= MAX_COMPARE_RUNS}
      hovered={hoveredRunID === run.id}
      runColor={resolvedRunColors.get(run.id)}
      matchingCaseCount={hasActiveSearch
        ? matchingCaseCountByRunID.get(run.id)
        : undefined}
      onclick={selectRun}
      onStartCompare={!compareMode && isSingleRunComparable(run)
        ? handleStartCompareWithRun
        : undefined}
      onToggleCompare={toggleCompareRun}
      onSetBase={handleSetCompareBase}
      onpointerenter={() => (hoveredRunID = run.id)}
      onpointerleave={() => {
        if (hoveredRunID === run.id) hoveredRunID = null
      }}
    />
  {/snippet}

  {#snippet main()}
    <div class="eval-workspace-main">
      {#if importFailure}
        <div class="m-4 shrink-0 alert alert-error">
          <span>Import issue in {importFailure.fileName}.</span>
          <a class="link" href="/#{INGESTION_ISSUES_ID}" onclick={onViewIssue}>
            View issue
          </a>
        </div>
      {/if}

      {#if actionError}
        <p class="shrink-0 px-6 py-3 text-sm text-error" role="alert">
          {actionError}
        </p>
      {/if}

      {#if retainedListError || retainedRunError}
        <div
          class="flex shrink-0 items-center justify-between gap-2 px-4 py-2 text-xs text-error"
          role="alert"
        >
          <span class="min-w-0 truncate">
            {retainedRunError ?? retainedListError}
          </span>
          <button
            type="button"
            class="btn btn-ghost btn-xs font-normal"
            onclick={() => void refreshWorkspace()}
          >
            Retry
          </button>
        </div>
      {/if}

      {#if listRead.error && runs.length === 0}
        <p class="p-6 text-sm text-error" role="alert">{listRead.error}</p>
      {:else}
        <div class="eval-workspace-table-slot">
          {#if runDetailRead.error && !displayedRun}
            <p class="p-6 text-sm text-error" role="alert">
              {runDetailRead.error}
            </p>
          {:else if compareMode && effectiveRun}
            <EvalCompareTree
              bind:this={compareTreeRef}
              baseRun={effectiveRun}
              baseDisplayName={effectiveRun
                ? runDisplayNames.get(effectiveRun.id)
                : undefined}
              {runDisplayNames}
              targetRuns={loadedTargetRuns}
              runColors={resolvedRunColors}
              baseOptions={overviewCompareBaseOptions}
              {hoveredRunID}
              onHoverRunChange={next => (hoveredRunID = next)}
              bind:selectedRowID={selectedCompareRowID}
              pendingTargets={compareRunReads.pending}
              {hasActiveSearch}
              {compareErrors}
              stepErrorFacets={activeTreeFacets}
              stepErrorFacetsError={treeErrorFacetsRead.error}
              onRetryStepErrorFacets={retryTreeStepErrorFacets}
              {disabledDefaultColumnIDs}
              {enabledOptionalColumnIDs}
              onColumnOverridesChange={persistColumnOverrides}
              onChangeBase={handleSetCompareBase}
              onRetryCompareRun={retryCompareRun}
              onRemoveCompareRun={removeCompareRun}
              onRequestCaseSteps={requestCaseSteps}
              onExpandAllSteps={requestBatchCaseSteps}
              onSelectStepRange={handleSelectStepRange}
              onFilterFocus={handleFilterFocus}
              onActivateDetailTab={handleActivateDetailTab}
              onStepErrorSelectionChange={sel => {
                compareStepErrorSelection = sel
              }}
              onExitCompare={exitCompareMode}
            />
          {:else if effectiveRun}
            {@const activeRun = effectiveRun}
            <EvalRunTree
              bind:this={runTreeRef}
              run={activeRun}
              displayName={runDisplayNames.get(activeRun.id)}
              runColor={resolvedRunColors.get(activeRun.id)}
              {hasActiveSearch}
              stepErrorFacets={activeTreeFacets}
              stepErrorFacetsError={treeErrorFacetsRead.error}
              onRetryStepErrorFacets={retryTreeStepErrorFacets}
              {disabledDefaultColumnIDs}
              {enabledOptionalColumnIDs}
              onColumnOverridesChange={persistColumnOverrides}
              bind:selectedRowID={selectedTreeRowID}
              onRequestCaseSteps={requestCaseSteps}
              onExpandAllSteps={(runID, caseIDs) =>
                requestBatchCaseSteps(
                  caseIDs.map(caseID => ({ runID, caseID }))
                )}
              onSelectStepRange={handleSelectStepRange}
              onFilterFocus={handleFilterFocus}
              onActivateDetailTab={handleActivateDetailTab}
              onStepErrorSelectionChange={sel => {
                singleStepErrorSelection = sel
              }}
            />
          {:else if !listRead.pending && sortedRuns.length === 0}
            <div class="p-6 text-sm text-subtle">
              <p>
                {selectedDatasets.size > 0 ||
                hasRunSummaryFilters ||
                submittedRequest?.predicate
                  ? 'No runs match the current search or filters.'
                  : 'No evaluations imported yet.'}
              </p>
            </div>
          {/if}
        </div>
      {/if}
    </div>
  {/snippet}

  {#snippet detail()}
    {#if compareMode}
      <EvalCompareDetails
        model={compareDetailState?.model ?? compareModel}
        row={compareDetailState?.resolution.kind === 'compare'
          ? compareDetailState.resolution.row
          : null}
        activeTargetRunID={activeCompareTargetRunID}
        selectedRepeatOrdinal={selectedCompareRepeatOrdinal}
        bind:showRunBackdrops={showCompareBackdrops}
        runColors={resolvedRunColors}
        {runDisplayNames}
        loading={detailPending}
        error={detailError}
        stepJumpRequest={activeStepJump}
        focusedStep={effectiveCompareFocusedStep}
        tabRequest={compareTabRequest}
        matchedStepIDs={activeDetailMatchedStepIDs}
        {hydratedStepPayloads}
        annotations={annotationHandlers}
        onRequestStepDetail={requestStepDetail}
        onConsumeStepJump={consumeStepJump}
        onUserSelectStep={handleUserSelectStep}
        onDisplayedStepChange={handleDisplayedStepChange}
        onRetry={retryDetail}
      />
    {:else}
      <EvalDetails
        selection={detailSelection}
        run={effectiveRun}
        runColor={detailSelection
          ? resolvedRunColors.get(detailSelection.run.id)
          : effectiveRun
            ? resolvedRunColors.get(effectiveRun.id)
            : undefined}
        runDisplayName={detailSelection
          ? runDisplayNames.get(detailSelection.run.id)
          : effectiveRun
            ? runDisplayNames.get(effectiveRun.id)
            : undefined}
        loading={detailPending}
        error={detailError}
        stepJumpRequest={activeStepJump}
        focusedStep={effectiveSingleFocusedStep}
        tabRequest={singleTabRequest}
        matchedStepIDs={activeDetailMatchedStepIDs}
        {hydratedStepPayloads}
        annotations={annotationHandlers}
        onRequestStepDetail={requestStepDetail}
        onConsumeStepJump={consumeStepJump}
        onUserSelectStep={handleUserSelectStep}
        onDisplayedStepChange={handleDisplayedStepChange}
        onRetry={retryDetail}
      />
    {/if}
  {/snippet}
</PageLayout>

<style lang="postcss">
  @reference "../../app.css";

  .eval-workspace-main {
    @apply flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden;
  }

  .eval-workspace-table-slot {
    @apply flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden;
  }

  .filter-hint {
    @apply my-2 px-2 text-sm;
    color: var(--color-subtle);
  }

  .eval-overview-legend {
    @apply flex w-full min-w-0 flex-1 flex-col items-start justify-between self-stretch;
    gap: 0.25rem;
  }

  .eval-overview-legend--no-controls {
    padding-bottom: 1.625rem;
  }

  @media (max-width: 56rem) {
    .eval-overview-legend--no-controls {
      padding-bottom: 0;
    }
  }

  .eval-overview-legend__heading {
    @apply flex min-h-6 w-full min-w-0 items-center gap-1.5 text-xs;
    color: var(--color-subtle);
  }

  .eval-overview-legend__error {
    @apply w-full;
  }

  .eval-overview-legend__controls {
    @apply flex min-h-6 min-w-0 flex-wrap items-center;
    gap: 0.375rem;
  }

  .eval-overview-legend__controls
    :global(.chart-axis-control__trigger.text-primary) {
    color: var(--color-primary);
  }

  .chart-axis-control__popover {
    @apply grid min-w-0;
    gap: 0.125rem;
  }

  .chart-axis-control__options {
    @apply min-w-0;
    gap: 0.125rem;
  }

  .eval-overview-legend__families {
    display: grid;
    grid-auto-flow: column;
    grid-template-rows: repeat(var(--family-rows, 3), auto);
    grid-auto-columns: max-content;
    column-gap: 1.25rem;
    row-gap: 0.1875rem;
    margin-left: -0.5rem;
    max-width: calc(100% + 0.5rem);
    margin-block: auto;
    overflow-x: auto;
    padding-block: 2px;
    scrollbar-width: thin;
  }

  .eval-overview-legend__family {
    @apply min-w-0 cursor-pointer rounded-full border-0 bg-transparent text-left font-sans text-xs font-normal;
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    justify-items: start;
    width: 100%;
    column-gap: 0.375rem;
    color: var(--color-base-content);
    padding: 0.1875rem 0.5rem;
    transition:
      background-color var(--motion-feedback-duration)
        var(--motion-settle-easing),
      opacity var(--motion-feedback-duration) var(--motion-settle-easing);
  }

  @media (hover: hover) {
    .eval-overview-legend__family:not(:disabled):hover {
      background-color: var(--item-hover-bg);
    }
  }

  .eval-overview-legend__family--hidden:not(:disabled) {
    opacity: 0.48;
  }

  .eval-overview-legend__family:disabled {
    opacity: 0.28;
    cursor: default;
  }

  .eval-overview-legend__family:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: -1px;
  }

  .eval-overview-legend__dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .eval-overview-legend__name {
    @apply min-w-0 truncate text-left;
  }

  .eval-overview-legend__count {
    @apply shrink-0 justify-self-end pl-1 text-right text-xs tabular-nums;
  }
</style>
