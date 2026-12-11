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
    return segment ? decodeURIComponent(segment) : null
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
  import { SvelteSet } from 'svelte/reactivity'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { FilterIcon } from '@hugeicons/core-free-icons'
  import PageLayout from '@/components/shared/Layout/PageLayout.svelte'
  import SearchEditor from '@/components/shared/Search/SearchEditor.svelte'
  import type { SearchEditorAPI } from '@/components/shared/Search/search-editor-api'
  import ListHeaderControls from '@/components/shared/Search/ListHeaderControls.svelte'
  import ListFilter from '@/components/shared/Search/ListFilter.svelte'
  import DrawerSortControl, {
    type SortOption,
  } from '@/components/shared/Drawer/DrawerSortControl.svelte'
  import FieldGroup from '@/components/shared/Detail/FieldGroup.svelte'
  import FilterPopover from '@/components/shared/Toolbar/FilterPopover.svelte'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import SignalFooter from '@/components/shared/Cards/SignalFooter.svelte'
  import { INGESTION_ISSUES_ID } from '@/components/shared/Import/IngestionIssues.svelte'
  import EvalDetails from '@/features/evals/Detail/EvalDetails.svelte'
  import EvalCompareDetails from '@/features/evals/Detail/EvalCompareDetails.svelte'
  import EvalOverviewDetails from '@/features/evals/Detail/EvalOverviewDetails.svelte'
  import {
    resolveEvalSelection,
    type EvalDetailSelection,
  } from '@/features/evals/Detail/eval-details'
  import EvalDatasetOverview from './EvalDatasetOverview.svelte'
  import EvalRunCard from './EvalRunCard.svelte'
  import EvalRunTree from './EvalRunTree.svelte'
  import EvalCompareTree from './EvalCompareTree.svelte'
  import EvalStepIcon from './EvalStepIcon.svelte'
  import EvalWorkspaceModeControls from './EvalWorkspaceModeControls.svelte'
  import {
    buildEvalComparison,
    caseIDFromCompareRowID,
    compareCaseKey,
    defaultEvalRunColor,
    resolveCompareSelection,
    assignEvalRunColors,
    EVAL_COLOR_SCOPE,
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
  import { evalCaseRowID, resultStepCount } from './eval-tree'
  import {
    resolveOverviewCurrencyMode,
    resolveOverviewDatasetScope,
    validateCompareLaunchFromOverview,
  } from './eval-overview'
  import { createRead, createReadMap } from '@/services/reads'
  import { graphColorOverrides } from '@/state/graph-color-overrides.svelte'
  import { themeSignal } from '@/state/theme.svelte'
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
    EvalDatasetCaseOutcomes,
    EvalDatasetOverview as EvalDatasetOverviewData,
    EvalResult,
    EvalRunDetail,
    EvalRunSummary,
    EvalStep,
    EvalStepDetail,
    EvalStepErrorFacets,
    EvalToolErrorFacet,
  } from '@/types/eval-types'
  import type { ImportFailure } from '@/types/import-types'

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
          return { ...fullCase, id: tc.id }
        }
        return tc
      })
      if (!matched) {
        nextCases = [...run.cases, fullCase]
      }
    }
    return {
      ...run,
      traceID: run.traceID ?? runInfo?.traceID ?? null,
      spanID: run.spanID ?? runInfo?.spanID ?? null,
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

  const overviewRead = createRead<EvalDatasetOverviewData>({
    group: readGroup,
    formatError: () => 'Could not load dataset overview.',
  })

  const caseOutcomesRead = createRead<EvalDatasetCaseOutcomes>({
    group: readGroup,
    formatError: () => 'Could not load case outcomes across runs.',
  })

  const datasetErrorFacetsRead = createRead<EvalStepErrorFacets>({
    group: readGroup,
    formatError: () => 'Could not load step error filters.',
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

  let sortColumn = $state<EvalRunSortColumn>('started')
  let sortDirection = $state<EvalSortDirection>('desc')
  let submittedRequest = $state.raw<ParsedSearchRequest | null>(null)
  let actionError = $state<string | null>(null)
  let displayedRun = $state.raw<EvalRunDetail | null>(null)
  let hydratedStepsByRun = $state.raw<HydratedStepsMap>(new Map())
  const disabledDefaultColumnIDs = new SvelteSet<string>()
  const enabledOptionalColumnIDs = new SvelteSet<string>()
  let hydratedStepPayloads = $state.raw<ReadonlyMap<string, EvalStepDetail>>(
    new Map()
  )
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
  let activeStepJump = $state.raw<EvalStepJumpRequest | null>(null)
  let singleFocusedStep = $state.raw<EvalFocusedStep | null>(null)
  let compareFocusedStep = $state.raw<EvalFocusedStep | null>(null)
  let filterSingleFocus = $state.raw<EvalFocusedStep | null>(null)
  let filterCompareFocus = $state.raw<EvalFocusedStep | null>(null)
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
  let selectedCompareRowID = $state<string | null>(null)
  let overviewDatasetOverride = $state<string | null>(null)
  let stagedRunIDs = $state<string[]>([])
  let selectedOverviewCaseKey = $state<string | null>(null)
  let displayedOverview = $state.raw<EvalDatasetOverviewData | null>(null)
  let displayedOverviewScopeKey = ''
  let displayedCaseOutcomes = $state.raw<EvalDatasetCaseOutcomes | null>(null)
  let showRunBackdrops = $state(true)
  let datasetSearch = $state('')
  let initialFetchTriggered = false
  let lastCaseRequestKey = ''
  let lastOverviewRequestKey = ''
  let lastOutcomesRequestKey = ''

  const selectedDatasets = new SvelteSet<string>()
  const draftDatasets = new SvelteSet<string>()
  const knownDatasets = new SvelteSet<string>()

  let runs = $derived(listRead.data ?? [])

  let sortedRuns = $derived(
    [...runs].sort((left, right) =>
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

  let overviewMode = $derived(routeContext.route.query.view === 'overview')

  let selectedRunID = $derived(evalRunIdFromPath(routeContext.route.path))

  let overviewDatasetScope = $derived(
    resolveOverviewDatasetScope(
      sortedRuns,
      [...selectedDatasets],
      overviewDatasetOverride
    )
  )

  let overviewRuns = $derived.by(() => {
    const scope = new Set(overviewDatasetScope.activeDatasets)
    if (scope.size === 0) return sortedRuns
    return sortedRuns.filter(run => scope.has(run.dataset.trim()))
  })

  let activeStagedRunIDs = $derived.by(() => {
    const visible = new Set(overviewRuns.map(run => run.id))
    const out: string[] = []
    for (const id of stagedRunIDs) {
      if (visible.has(id)) out.push(id)
    }
    return out
  })

  let overviewCurrencyMode = $derived(
    resolveOverviewCurrencyMode(
      overviewRuns,
      displayedOverview?.summary.costCurrency ?? null
    )
  )

  let selectedOverviewCase = $derived.by(() => {
    if (!selectedOverviewCaseKey || !displayedOverview) return null
    return (
      displayedOverview.cases.find(
        c => c.canonicalCaseKey === selectedOverviewCaseKey
      ) ?? null
    )
  })

  let resolvedCaseOutcomes = $derived(
    selectedOverviewCaseKey &&
      displayedCaseOutcomes?.canonicalCaseKey === selectedOverviewCaseKey
      ? displayedCaseOutcomes
      : null
  )

  let selectedIndex = $derived(
    selectedRunID === null
      ? -1
      : sortedRuns.findIndex(run => run.id === selectedRunID)
  )

  let effectiveRun = $derived(
    displayedRun ? applyHydratedSteps(displayedRun, hydratedStepsByRun) : null
  )

  let rawSingleSelection = $derived(
    compareMode ? null : resolveEvalSelection(effectiveRun, selectedTreeRowID)
  )

  let comparableSet = $derived(new Set(displayedRun?.comparableRunIDs ?? []))

  let colorOrderRunIDs = $derived.by(() => {
    const stableRemaining = runs
      .map(run => run.id)
      .sort((a, b) => a.localeCompare(b))
    if (compareMode && displayedRun) {
      const prioritized = [displayedRun.id, ...compareTargetIDs]
      const seen = new Set(prioritized)
      for (const id of stableRemaining) {
        if (!seen.has(id)) {
          seen.add(id)
          prioritized.push(id)
        }
      }
      return prioritized
    }
    if (displayedRun && !stableRemaining.includes(displayedRun.id)) {
      return [displayedRun.id, ...stableRemaining]
    }
    return stableRemaining
  })

  let resolvedRunColors = $derived.by(() => {
    const theme = themeSignal.value
    const overrides = new Map<string, string>()
    for (const id of colorOrderRunIDs) {
      const override = graphColorOverrides.get(EVAL_COLOR_SCOPE, id)
      if (override) overrides.set(id, override.color)
    }
    return assignEvalRunColors(colorOrderRunIDs, theme, overrides)
  })

  let loadedTargetRuns = $derived(
    compareTargetIDs.flatMap(id => {
      const data = compareRunReads.get(id)?.data
      return data ? [applyHydratedSteps(data, hydratedStepsByRun)] : []
    })
  )

  let compareModel = $derived(
    compareMode && effectiveRun && loadedTargetRuns.length > 0
      ? buildEvalComparison(effectiveRun, loadedTargetRuns)
      : null
  )

  let rawCompareSelection = $derived(
    compareMode
      ? resolveCompareSelection(compareModel, selectedCompareRowID)
      : null
  )

  let activeCaseTarget = $derived.by((): CaseDetailTarget | null => {
    if (compareMode) {
      if (!compareModel || !rawCompareSelection) return null
      if (rawCompareSelection.kind === 'compare') {
        const runIDs = compareModel.runs.map(run => run.id)
        const caseID = rawCompareSelection.row.caseID
        return {
          key: `cmp:${runIDs.map(encodeURIComponent).join(',')}:${encodeURIComponent(caseID)}`,
          runIDs,
          caseID,
        }
      }
      if (rawCompareSelection.selection.kind === 'step') {
        const compareCaseID =
          caseIDFromCompareRowID(selectedCompareRowID) ??
          rawCompareSelection.selection.evalCase.id
        const matchedRow = compareModel.rows.find(
          r => r.caseID === compareCaseID
        )
        const targetCaseID = matchedRow?.caseID ?? compareCaseID
        const runIDs = compareModel.runs.map(run => run.id)
        return {
          key: `cmp:${runIDs.map(encodeURIComponent).join(',')}:${encodeURIComponent(targetCaseID)}`,
          runIDs,
          caseID: targetCaseID,
        }
      }
      if (rawCompareSelection.selection.kind === 'case') {
        const runID = rawCompareSelection.selection.run.id
        const caseID = rawCompareSelection.selection.evalCase.id
        return {
          key: `single:${encodedPairKey(runID, caseID)}`,
          runIDs: [runID],
          caseID,
        }
      }
      return null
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

  let resolvedCaseDetail = $derived(
    activeCaseTarget && displayedCase?.key === activeCaseTarget.key
      ? displayedCase.detail
      : null
  )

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
      if (!compareMode || !compareModel || !rawCompareSelection) return null
      if (
        rawCompareSelection.kind === 'compare' ||
        rawCompareSelection.selection.kind === 'step'
      ) {
        if (!resolvedCaseDetail) return null
        const targetCaseID =
          rawCompareSelection.kind === 'compare'
            ? rawCompareSelection.row.caseID
            : (caseIDFromCompareRowID(selectedCompareRowID) ??
              rawCompareSelection.selection.evalCase.id)
        const targetCompareKey =
          rawCompareSelection.kind === 'compare'
            ? rawCompareSelection.row.compareKey
            : compareCaseKey(rawCompareSelection.selection.evalCase)
        const hydratedBase = hydrateRunForCase(
          compareModel.baseRun,
          resolvedCaseDetail
        )
        const hydratedTargets = compareModel.targetRuns.map(run =>
          hydrateRunForCase(run, resolvedCaseDetail)
        )
        const hydratedModel = buildEvalComparison(hydratedBase, hydratedTargets)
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
      if (rawCompareSelection.selection.kind === 'case') {
        if (!resolvedCaseDetail) return null
        const targetRun = rawCompareSelection.selection.run
        const hydratedRun = hydrateRunForCase(targetRun, resolvedCaseDetail)
        const hydratedCase = resolvedCaseDetail.casesByRunID.get(targetRun.id)
        if (!hydratedCase) return null
        return {
          model: compareModel,
          resolution: {
            kind: 'detail',
            selection: {
              kind: 'case',
              run: hydratedRun,
              evalCase: hydratedCase,
              caseIndex: rawCompareSelection.selection.caseIndex,
            },
          },
        }
      }
      return null
    }
  )

  function navigateToRun(
    id: string | null,
    mode: HistoryMode = 'push',
    view: 'overview' | null = null
  ) {
    const route = readRoute()
    const path = id ? `/evals/${encodeURIComponent(id)}` : '/evals'
    const query = withQueryPatch(route.query, { view })
    navigate(path + buildSearch(query), mode)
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
        displayedOverview = loaded
        displayedOverviewScopeKey = scopeKey
        if (
          selectedOverviewCaseKey &&
          !loaded.cases.some(
            c => c.canonicalCaseKey === selectedOverviewCaseKey
          )
        ) {
          selectedOverviewCaseKey = null
          displayedCaseOutcomes = null
          lastOutcomesRequestKey = ''
          caseOutcomesRead.cancel()
          caseOutcomesRead.clearError()
        }
      },
      {
        onError: () => {
          if (displayedOverview && displayedOverviewScopeKey !== scopeKey) {
            displayedOverview = null
            displayedOverviewScopeKey = ''
            selectedOverviewCaseKey = null
            displayedCaseOutcomes = null
            lastOutcomesRequestKey = ''
            caseOutcomesRead.cancel()
            caseOutcomesRead.clearError()
          }
        },
      }
    )
  }

  function loadOverviewCaseOutcomes(canonicalCaseKey: string): Promise<void> {
    const datasets = overviewDatasetScope.activeDatasets
    const request = submittedRequest
    return caseOutcomesRead.load(
      signal =>
        telemetryAPI.getEvalDatasetCaseOutcomes(
          {
            datasets: datasets.length > 0 ? datasets : undefined,
            query: request?.predicate ?? undefined,
            canonicalCaseKey,
          },
          signal
        ),
      loaded => {
        displayedCaseOutcomes = loaded
      },
      {
        onError: () => {
          if (
            displayedCaseOutcomes &&
            displayedCaseOutcomes.canonicalCaseKey !== canonicalCaseKey
          ) {
            displayedCaseOutcomes = null
          }
        },
      }
    )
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
      stepHydrationReads.delete(key)
    }
    let payloadsMutated = false
    const nextPayloads = new Map(hydratedStepPayloads)
    for (const [key, detail] of nextPayloads.entries()) {
      if (detail.runID === runID || pairKeyMatchesFirst(key, runID)) {
        nextPayloads.delete(key)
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

  function forceRefreshStepDetail(
    runID: string,
    stepID: string
  ): Promise<void> {
    const key = encodedPairKey(runID, stepID)
    return stepPayloadReads.for(key).load(
      signal => telemetryAPI.getEvalStep(runID, stepID, signal),
      detail => {
        const next = new Map(hydratedStepPayloads)
        next.set(key, detail)
        hydratedStepPayloads = next
      }
    )
  }

  function requestStepDetail(runID: string, stepID: string): Promise<void> {
    const key = encodedPairKey(runID, stepID)
    if (hydratedStepPayloads.has(key)) return Promise.resolve()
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

  function handleSelectStepRange(jump: EvalStepJumpRequest) {
    filterSingleFocus = null
    filterCompareFocus = null
    activeStepJump = { ...jump, nonce: ++workspaceJumpNonce }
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
      }
    }
    if (hadTargets && surviving.length === 0) {
      if (detail.comparableRunIDs.length === 0) {
        exitCompareMode()
      } else {
        compareTargetIDs = []
        selectedCompareRowID = null
      }
    } else if (surviving.length !== compareTargetIDs.length) {
      compareTargetIDs = surviving
    }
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
    compareTargetIDs = compareTargetIDs.filter(id => id !== runID)
    compareRunReads.delete(runID)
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
    const inOverview = untrack(() => overviewMode)
    const runTasks: Promise<void>[] = [loadRuns()]
    if (inOverview && untrack(() => sortedRuns.length > 0)) {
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
    const overviewCaseKey = inOverview
      ? untrack(() => selectedOverviewCaseKey)
      : null
    if (overviewCaseKey !== null) {
      detailTasks.push(loadOverviewCaseOutcomes(overviewCaseKey))
    }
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
    if (detailTasks.length > 0) {
      await Promise.all(detailTasks)
    }
  }

  // Ensure initial fetch runs even if drawer search mounts asynchronously.
  $effect(() => {
    if (!initialFetchTriggered) {
      untrack(() => {
        void loadRuns()
      })
    }
  })

  // Keep Overview data synchronized when Overview mode is active.
  $effect(() => {
    if (!overviewMode) {
      lastOverviewRequestKey = ''
      lastOutcomesRequestKey = ''
      overviewRead.cancel()
      overviewRead.clearError()
      caseOutcomesRead.cancel()
      caseOutcomesRead.clearError()
      return
    }
    if (compareMode) {
      untrack(() => exitCompareMode())
    }
    if (listRead.pending && listRead.data === undefined) return
    if (overviewRuns.length === 0) {
      displayedOverview = null
      displayedOverviewScopeKey = ''
      selectedOverviewCaseKey = null
      displayedCaseOutcomes = null
      lastOverviewRequestKey = ''
      lastOutcomesRequestKey = ''
      overviewRead.cancel()
      overviewRead.clearError()
      caseOutcomesRead.cancel()
      caseOutcomesRead.clearError()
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

  // Keep selected Hardest Case outcomes synchronized in Overview mode.
  $effect(() => {
    if (!overviewMode || !selectedOverviewCaseKey) {
      lastOutcomesRequestKey = ''
      caseOutcomesRead.cancel()
      caseOutcomesRead.clearError()
      return
    }
    const reqKey = JSON.stringify({
      caseKey: selectedOverviewCaseKey,
      datasets: overviewDatasetScope.activeDatasets,
      predicate: submittedRequest?.predicate ?? null,
    })
    if (reqKey !== lastOutcomesRequestKey) {
      lastOutcomesRequestKey = reqKey
      void loadOverviewCaseOutcomes(selectedOverviewCaseKey)
    }
  })

  // Auto-select the first run when landing on bare /evals outside Overview.
  $effect(() => {
    if (
      !overviewMode &&
      routeContext.route.path === '/evals' &&
      selectedRunID === null &&
      sortedRuns.length > 0
    ) {
      navigateToRun(sortedRuns[0].id, 'replace')
    }
  })

  let lastHandledRunID: string | null = null

  $effect.pre(() => {
    const runID = selectedRunID
    untrack(() => {
      if (runID !== lastHandledRunID) {
        lastHandledRunID = runID
        cancelStepHydrations()
        stepPayloadReads.clear()
        activeStepJump = null
        singleFocusedStep = null
        compareFocusedStep = null
        filterSingleFocus = null
        filterCompareFocus = null
        singleStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
        compareStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
        suppressedSingleSyncKey = null
        suppressedCompareSyncKey = null
        displayedBubbleStep = null
        activePayloadReadKey = null
      }
      if (runID !== null) {
        void loadSelectedRun(runID)
      } else {
        runDetailRead.cancel()
        runDetailRead.clearError()
        displayedRun = null
        selectedTreeRowID = null
        if (compareMode) {
          exitCompareMode()
        }
      }
    })
  })

  $effect.pre(() => {
    const jump = activeStepJump
    if (!jump) return
    if (compareMode) {
      if (!rawCompareSelection) return
      const currentCaseID = caseIDFromCompareRowID(selectedCompareRowID)
      if (
        (rawCompareSelection.kind === 'detail' &&
          rawCompareSelection.selection.kind === 'case') ||
        currentCaseID !== jump.caseID
      ) {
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
    if (overviewMode || !displayedRun) return []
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
          const steps: EvalStep[] = []
          for (const entry of compareDetailState.resolution.row.entriesByRunID.values()) {
            for (const res of entry.evalCase.results) {
              for (const step of res.steps) {
                steps.push(step)
              }
            }
          }
          return collectMatchedStepIDs(
            steps,
            compareStepErrorSelection,
            matches
          )
        }
        if (
          compareDetailState?.resolution.kind === 'detail' &&
          compareDetailState.resolution.selection.kind === 'case'
        ) {
          const steps =
            compareDetailState.resolution.selection.evalCase.results.flatMap(
              res => res.steps
            )
          return collectMatchedStepIDs(
            steps,
            compareStepErrorSelection,
            matches
          )
        }
        return null
      }
      if (
        !hasActiveStepErrorFilter(singleStepErrorSelection) ||
        !detailSelection
      ) {
        return null
      }
      const steps =
        detailSelection.kind === 'repeat'
          ? detailSelection.result.steps
          : detailSelection.evalCase.results.flatMap(res => res.steps)
      return collectMatchedStepIDs(steps, singleStepErrorSelection, matches)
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
  }

  function syncDraftFromSelected() {
    draftDatasets.clear()
    for (const ds of selectedDatasets) {
      draftDatasets.add(ds)
    }
    draftDrawerQuery = searchEditorText
    drawerToolSearch = ''
    drawerPatternSearch = ''
  }

  function toggleDraftDataset(dataset: string) {
    if (draftDatasets.has(dataset)) draftDatasets.delete(dataset)
    else draftDatasets.add(dataset)
  }

  function clearDraftDatasets() {
    draftDatasets.clear()
    const cleared = setEvalDrawerStepErrorFilter(
      draftDrawerQuery,
      EVALS_SEARCH_DEFINITION.fields,
      { toolNames: [], toolKinds: [], errorPatterns: [] }
    )
    if (cleared !== null) {
      draftDrawerQuery = cleared
    }
  }

  function applyDraftDatasets() {
    const datasetsChanged = !setsEqual(draftDatasets, selectedDatasets)
    const queryChanged =
      draftDrawerQuery !== searchEditorText &&
      Boolean(searchEditorAPI?.setQuery)
    selectedDatasets.clear()
    for (const ds of draftDatasets) {
      selectedDatasets.add(ds)
    }
    if (queryChanged) {
      searchEditorAPI?.setQuery?.(draftDrawerQuery)
      return
    }
    if (datasetsChanged) {
      void loadRuns()
    }
  }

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

  function exitCompareMode() {
    cancelStepHydrations()
    stepPayloadReads.clear()
    activeStepJump = null
    compareFocusedStep = null
    filterSingleFocus = null
    filterCompareFocus = null
    compareStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
    suppressedCompareSyncKey = null
    displayedBubbleStep = null
    activePayloadReadKey = null
    compareMode = false
    compareTargetIDs = []
    selectedCompareRowID = null
    compareRunReads.clear()
  }

  function toggleCompareMode() {
    if (compareMode) {
      exitCompareMode()
      return
    }
    if (!displayedRun && sortedRuns.length > 0) {
      selectRun(sortedRuns[0].id)
    }
    activeStepJump = null
    singleFocusedStep = null
    compareFocusedStep = null
    filterSingleFocus = null
    filterCompareFocus = null
    compareStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
    suppressedSingleSyncKey = null
    suppressedCompareSyncKey = null
    displayedBubbleStep = null
    activePayloadReadKey = null
    compareMode = true
    compareTargetIDs = []
    selectedCompareRowID = null
    compareRunReads.clear()
  }

  function toggleOverviewMode() {
    actionError = null
    if (overviewMode) {
      const targetID = selectedRunID ?? sortedRuns[0]?.id ?? null
      navigateToRun(targetID, 'push', null)
      return
    }
    if (compareMode) {
      exitCompareMode()
    }
    const route = readRoute()
    const query = withQueryPatch(route.query, { view: 'overview' })
    navigate(route.path + buildSearch(query), 'push')
  }

  function toggleStageRun(runID: string) {
    if (stagedRunIDs.includes(runID)) {
      stagedRunIDs = stagedRunIDs.filter(id => id !== runID)
      return
    }
    stagedRunIDs = [...stagedRunIDs, runID]
  }

  function toggleCompareFromControls() {
    if (overviewMode) {
      if (activeStagedRunIDs.length >= 2) {
        const validation = validateCompareLaunchFromOverview(
          activeStagedRunIDs,
          overviewRuns
        )
        if (!validation.ok) {
          actionError = validation.message
          return
        }
        actionError = null
        activeStepJump = null
        singleFocusedStep = null
        compareFocusedStep = null
        filterSingleFocus = null
        filterCompareFocus = null
        singleStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
        compareStepErrorSelection = EMPTY_STEP_ERROR_SELECTION
        suppressedSingleSyncKey = null
        suppressedCompareSyncKey = null
        displayedBubbleStep = null
        activePayloadReadKey = null
        selectedCompareRowID = null
        compareRunReads.clear()
        compareTargetIDs = [...validation.targetRunIDs]
        compareMode = true
        navigateToRun(validation.baseRunID, 'push', null)
        if (displayedRun?.id === validation.baseRunID) {
          pruneCompareTargetsForBase(displayedRun)
        }
        for (const targetID of validation.targetRunIDs) {
          void loadCompareTargetRun(targetID)
        }
        return
      }
      navigateToRun(selectedRunID ?? sortedRuns[0]?.id ?? null, 'push', null)
      toggleCompareMode()
      return
    }
    toggleCompareMode()
  }

  function inspectRunFromOverview(runID: string, caseID?: string) {
    actionError = null
    activeStepJump = null
    if (caseID) {
      selectedTreeRowID = evalCaseRowID(caseID)
    }
    navigateToRun(runID, 'push', null)
  }

  function toggleCompareRun(runID: string) {
    if (!compareMode || !displayedRun) return
    if (runID === displayedRun.id || !comparableSet.has(runID)) return
    if (compareTargetIDs.includes(runID)) {
      removeCompareRun(runID)
      return
    }
    compareTargetIDs = [...compareTargetIDs, runID]
    void loadCompareTargetRun(runID)
  }

  function selectRun(runID: string) {
    actionError = null
    if (overviewMode || runID !== selectedRunID) {
      activeStepJump = null
      navigateToRun(runID, 'push', null)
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
        exitCompareMode()
      }
      runDetailRead.clear()
      navigateToRun(fallbackRun ? fallbackRun.id : null, 'replace')
      await loadRuns()
    } catch (err) {
      actionError =
        err instanceof Error
          ? err.message
          : 'Could not delete the selected run.'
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
    overviewMode
      ? caseOutcomesRead.pending
      : runDetailRead.pending ||
          (compareMode && compareRunReads.pending) ||
          caseDetailRead.pending ||
          stepPayloadReads.pending ||
          (activeCaseTarget !== null &&
            !resolvedCaseDetail &&
            !caseDetailRead.error)
  )

  let detailError = $derived(
    overviewMode
      ? caseOutcomesRead.error
      : (caseDetailRead.error ??
          (activePayloadReadKey
            ? (stepPayloadReads.get(activePayloadReadKey)?.error ?? null)
            : null))
  )

  let loadingMessage = $derived(
    overviewMode
      ? overviewRead.pending
        ? 'Loading dataset overview…'
        : caseOutcomesRead.pending
          ? 'Loading case outcomes…'
          : listRead.pending
            ? 'Loading runs…'
            : undefined
      : runDetailRead.pending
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
    overviewMode
      ? overviewRead.pending
        ? `eval-overview:${overviewRead.requestKey}`
        : caseOutcomesRead.pending
          ? `eval-case-outcomes:${caseOutcomesRead.requestKey}`
          : `eval-list:${listRead.requestKey}`
      : runDetailRead.pending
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

{#snippet modeControls()}
  <EvalWorkspaceModeControls
    mode={overviewMode ? 'overview' : compareMode ? 'compare' : 'single'}
    stagedCount={activeStagedRunIDs.length}
    overviewDisabled={sortedRuns.length === 0 && !overviewMode}
    compareDisabled={sortedRuns.length === 0 && !compareMode}
    onToggleOverview={toggleOverviewMode}
    onToggleCompare={toggleCompareFromControls}
  />
{/snippet}

{#snippet evalPageFooter()}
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
{/snippet}

<PageLayout
  mainTitle="Evals"
  mainSurface="base"
  items={sortedRuns}
  selectedID={overviewMode ? null : selectedRunID}
  drawerID="signal-drawer"
  drawerLabel="Evals"
  drawerEmptyHint={selectedDatasets.size > 0 ||
  Boolean(submittedRequest?.predicate)
    ? 'Try adjusting your search or dataset filter.'
    : 'Import an evaluation directory or file to get started.'}
  itemKey={run => run.id}
  sortKey={`${sortColumn}:${sortDirection}`}
  onRefresh={() => void readGroup.refresh()}
  loading={listRead.pending && listRead.data === undefined}
  {loadingMessage}
  {loadingRequestKey}
  hideTimeFilter={true}
  pageFooter={overviewMode ? undefined : evalPageFooter}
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
          draftDrawerState.tool.values.length === 0 &&
          draftDrawerState.toolKind.values.length === 0 &&
          draftDrawerState.errorPattern.values.length === 0}
        {@const draftDrawerUnchanged =
          setsEqual(draftDatasets, selectedDatasets) &&
          draftDrawerQuery === searchEditorText}
        <div class="flex shrink-0 items-center gap-1">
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
                disabled={draftDrawerEmpty}
                onclick={clearDraftDatasets}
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
                    <FilterOption
                      label={`Dataset ${dataset}`}
                      selected={draftDatasets.has(dataset)}
                      onclick={() => toggleDraftDataset(dataset)}
                    >
                      <span class="min-w-0 truncate" title={dataset}>
                        {dataset}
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
        </div>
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
      comparable={!compareMode ||
        displayedRun === null ||
        comparableSet.has(run.id)}
      checked={compareMode &&
        (displayedRun?.id === run.id || compareTargetIDs.includes(run.id))}
      runColor={resolvedRunColors.get(run.id)}
      matchingCaseCount={hasActiveSearch
        ? matchingCaseCountByRunID.get(run.id)
        : undefined}
      onclick={selectRun}
      onToggleCompare={toggleCompareRun}
    />
  {/snippet}

  {#snippet main()}
    {#if importFailure}
      <div class="m-4 alert alert-error">
        <span>Import issue in {importFailure.fileName}.</span>
        <a class="link" href="/#{INGESTION_ISSUES_ID}" onclick={onViewIssue}>
          View issue
        </a>
      </div>
    {/if}

    {#if actionError}
      <p class="px-6 py-3 text-sm text-error" role="alert">{actionError}</p>
    {/if}

    {#if retainedListError || retainedRunError}
      <div
        class="flex items-center justify-between gap-2 px-4 py-2 text-xs text-error"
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
    {:else if overviewMode}
      <EvalDatasetOverview
        runs={overviewRuns}
        datasetScope={overviewDatasetScope}
        overview={displayedOverview}
        pending={overviewRead.pending}
        error={overviewRead.error}
        runColors={resolvedRunColors}
        stagedRunIDs={activeStagedRunIDs}
        selectedCaseKey={selectedOverviewCaseKey}
        right={modeControls}
        onSelectDataset={dataset => {
          overviewDatasetOverride = dataset
          selectedOverviewCaseKey = null
          displayedCaseOutcomes = null
          stagedRunIDs = []
        }}
        onToggleStageRun={toggleStageRun}
        onInspectRun={runID => inspectRunFromOverview(runID)}
        onSelectCase={caseKey => (selectedOverviewCaseKey = caseKey)}
        onRetry={() => void loadOverviewData()}
      />
    {:else if runDetailRead.error && !displayedRun}
      <p class="p-6 text-sm text-error" role="alert">{runDetailRead.error}</p>
    {:else if compareMode && effectiveRun}
      <EvalCompareTree
        bind:this={compareTreeRef}
        baseRun={effectiveRun}
        baseDisplayName={runDisplayNames.get(effectiveRun.id)}
        targetRuns={loadedTargetRuns}
        runColors={resolvedRunColors}
        bind:selectedRowID={selectedCompareRowID}
        pendingTargets={compareRunReads.pending}
        {hasActiveSearch}
        {compareErrors}
        stepErrorFacets={activeTreeFacets}
        stepErrorFacetsError={treeErrorFacetsRead.error}
        onRetryStepErrorFacets={retryTreeStepErrorFacets}
        {disabledDefaultColumnIDs}
        {enabledOptionalColumnIDs}
        right={modeControls}
        onRetryCompareRun={retryCompareRun}
        onRemoveCompareRun={removeCompareRun}
        onRequestCaseSteps={requestCaseSteps}
        onExpandAllSteps={requestBatchCaseSteps}
        onCollapseAllSteps={cancelStepHydrations}
        onSelectStepRange={handleSelectStepRange}
        onFilterFocus={handleFilterFocus}
        onStepErrorSelectionChange={sel => {
          compareStepErrorSelection = sel
        }}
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
        right={modeControls}
        bind:selectedRowID={selectedTreeRowID}
        onRequestCaseSteps={requestCaseSteps}
        onExpandAllSteps={(runID, caseIDs) =>
          requestBatchCaseSteps(caseIDs.map(caseID => ({ runID, caseID })))}
        onCollapseAllSteps={cancelStepHydrations}
        onSelectStepRange={handleSelectStepRange}
        onFilterFocus={handleFilterFocus}
        onStepErrorSelectionChange={sel => {
          singleStepErrorSelection = sel
        }}
      />
    {:else if !listRead.pending && sortedRuns.length === 0}
      <div class="p-6 text-sm text-subtle">
        <p>
          {selectedDatasets.size > 0 || submittedRequest?.predicate
            ? 'No runs match the current search or dataset filter.'
            : 'No evaluations imported yet.'}
        </p>
      </div>
    {/if}
  {/snippet}

  {#snippet detail()}
    {#if overviewMode}
      <EvalOverviewDetails
        selectedCaseKey={selectedOverviewCaseKey}
        overviewCase={selectedOverviewCase}
        caseOutcomes={resolvedCaseOutcomes}
        loading={caseOutcomesRead.pending}
        error={caseOutcomesRead.error}
        currencyMode={overviewCurrencyMode}
        runColors={resolvedRunColors}
        {runDisplayNames}
        onInspectOutcome={(runID, caseID) =>
          inspectRunFromOverview(runID, caseID)}
        onRetry={() => {
          if (selectedOverviewCaseKey) {
            void loadOverviewCaseOutcomes(selectedOverviewCaseKey)
          }
        }}
      />
    {:else if compareMode}
      {#if rawCompareSelection?.kind === 'detail' && rawCompareSelection.selection.kind === 'case'}
        <EvalDetails
          selection={compareDetailState?.resolution.kind === 'detail'
            ? compareDetailState.resolution.selection
            : null}
          runColor={resolvedRunColors.get(rawCompareSelection.selection.run.id)}
          runDisplayName={runDisplayNames.get(
            rawCompareSelection.selection.run.id
          )}
          loading={detailPending}
          error={detailError}
          stepJumpRequest={activeStepJump}
          focusedStep={effectiveCompareFocusedStep}
          matchedStepIDs={activeDetailMatchedStepIDs}
          {hydratedStepPayloads}
          onRequestStepDetail={requestStepDetail}
          onConsumeStepJump={consumeStepJump}
          onUserSelectStep={handleUserSelectStep}
          onDisplayedStepChange={handleDisplayedStepChange}
          onRetry={retryDetail}
        />
      {:else}
        <EvalCompareDetails
          model={compareDetailState?.model ?? compareModel}
          row={compareDetailState?.resolution.kind === 'compare'
            ? compareDetailState.resolution.row
            : null}
          runColors={resolvedRunColors}
          {runDisplayNames}
          loading={detailPending}
          error={detailError}
          bind:showRunBackdrops
          stepJumpRequest={activeStepJump}
          focusedStep={effectiveCompareFocusedStep}
          matchedStepIDs={activeDetailMatchedStepIDs}
          {hydratedStepPayloads}
          onRequestStepDetail={requestStepDetail}
          onConsumeStepJump={consumeStepJump}
          onUserSelectStep={handleUserSelectStep}
          onDisplayedStepChange={handleDisplayedStepChange}
          onRetry={retryDetail}
        />
      {/if}
    {:else}
      <EvalDetails
        selection={detailSelection}
        runColor={detailSelection
          ? resolvedRunColors.get(detailSelection.run.id)
          : undefined}
        runDisplayName={detailSelection
          ? runDisplayNames.get(detailSelection.run.id)
          : undefined}
        loading={detailPending}
        error={detailError}
        stepJumpRequest={activeStepJump}
        focusedStep={effectiveSingleFocusedStep}
        matchedStepIDs={activeDetailMatchedStepIDs}
        {hydratedStepPayloads}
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

  .filter-hint {
    @apply my-2 px-2 text-sm;
    color: var(--color-subtle);
  }
</style>
