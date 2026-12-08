<script module lang="ts">
  import {
    builtinFieldReference,
    getOperatorsForFieldType,
    type FieldDefinition,
  } from '@/search/model'
  import type { SearchDefinition } from '@/components/shared/Search/search-editor-api'

  function stringEvalField(
    name: string,
    owner: 'experiment' | 'result',
    description: string
  ): FieldDefinition {
    return {
      ...builtinFieldReference(name, owner),
      name,
      type: 'string',
      operators: getOperatorsForFieldType('string'),
      description,
    }
  }

  const EVALS_SEARCH_DEFINITION: SearchDefinition = {
    path: '/evals',
    label: 'runs',
    fields: [
      stringEvalField('dataset', 'experiment', 'Dataset name for the run'),
      stringEvalField('name', 'experiment', 'Run display name'),
      stringEvalField(
        'source',
        'experiment',
        'Evaluation harness or import format'
      ),
      stringEvalField('model', 'experiment', 'Evaluated model identifier'),
      stringEvalField('agent', 'experiment', 'Evaluated agent or harness'),
      stringEvalField(
        'promptVariant',
        'experiment',
        'Prompt or configuration variant'
      ),
      stringEvalField('costCurrency', 'experiment', 'Recorded cost currency'),
      {
        ...builtinFieldReference('cost', 'experiment'),
        name: 'cost',
        type: 'float64',
        operators: getOperatorsForFieldType('float64'),
        description: 'Total recorded run cost',
      },
      stringEvalField(
        'result.status',
        'result',
        'Execution status on any test case result'
      ),
      stringEvalField(
        'result.errorMessage',
        'result',
        'Error message recorded on a test case result'
      ),
    ],
    examples: [
      { label: 'Filter by dataset', query: 'dataset = "orca-bench-rca"' },
      { label: 'Filter by source tool', query: 'source = "harbor"' },
      { label: 'Find runs by model', query: 'model CONTAINS "gpt-5"' },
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
  import { FilterIcon, GitCompareIcon } from '@hugeicons/core-free-icons'
  import PageLayout from '@/components/shared/Layout/PageLayout.svelte'
  import SearchEditor from '@/components/shared/Search/SearchEditor.svelte'
  import ListHeaderControls from '@/components/shared/Search/ListHeaderControls.svelte'
  import ListFilter from '@/components/shared/Search/ListFilter.svelte'
  import FieldGroup from '@/components/shared/Detail/FieldGroup.svelte'
  import DrawerSortControl, {
    type SortOption,
  } from '@/components/shared/Drawer/DrawerSortControl.svelte'
  import FilterPopover from '@/components/shared/Toolbar/FilterPopover.svelte'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import SignalFooter from '@/components/shared/Cards/SignalFooter.svelte'
  import { INGESTION_ISSUES_ID } from '@/components/shared/Import/IngestionIssues.svelte'
  import EvalDetails from '@/features/evals/Detail/EvalDetails.svelte'
  import EvalCompareDetails from '@/features/evals/Detail/EvalCompareDetails.svelte'
  import {
    resolveEvalSelection,
    type EvalDetailSelection,
  } from '@/features/evals/Detail/eval-details'
  import EvalRunCard from './EvalRunCard.svelte'
  import EvalRunTree from './EvalRunTree.svelte'
  import EvalCompareTree from './EvalCompareTree.svelte'
  import {
    buildEvalComparison,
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
  import { foldRetryLoops, type EvalStepJumpRequest } from './eval-steps'
  import { createRead, createReadMap } from '@/services/reads'
  import { graphColorOverrides } from '@/state/graph-color-overrides.svelte'
  import { themeSignal } from '@/state/theme.svelte'
  import { createPageReadGroup } from '@/contexts/page-read-group.svelte'
  import { getRouteContext } from '@/contexts/route-context.svelte'
  import { buildSearch, navigate, readRoute, type HistoryMode } from '@/route'
  import { telemetryAPI } from '@/services/telemetry-service'
  import type { ParsedSearchRequest } from '@/search/model'
  import type {
    EvalCaseDetail,
    EvalRunDetail,
    EvalRunSummary,
    EvalStep,
    EvalStepDetail,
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

  type StepDetailTarget = {
    readonly key: string
    readonly runID: string
    readonly stepID: string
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

  const stepDetailRead = createRead<EvalStepDetail>({
    group: readGroup,
    formatError: () => 'Could not load step details.',
  })

  const stepHydrationReads = createReadMap<string, EvalCaseDetail>({
    group: readGroup,
    formatError: () => 'Could not load step details.',
  })

  const stepPayloadReads = createReadMap<string, EvalStepDetail>({
    group: readGroup,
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
        if (!cachedSteps || cachedSteps.length === 0) return res
        caseChanged = true
        return { ...res, steps: cachedSteps }
      })
      if (!caseChanged) return tc
      changed = true
      return { ...tc, results: nextResults }
    })
    return changed ? { ...run, cases: nextCases } : run
  }

  let sortColumn = $state<EvalRunSortColumn>('started')
  let sortDirection = $state<EvalSortDirection>('desc')
  let submittedRequest = $state.raw<ParsedSearchRequest | null>(null)
  let actionError = $state<string | null>(null)
  let displayedRun = $state.raw<EvalRunDetail | null>(null)
  let hydratedStepsByRun = $state.raw<HydratedStepsMap>(new Map())
  let hydratedStepPayloads = $state.raw<ReadonlyMap<string, EvalStepDetail>>(
    new Map()
  )
  let batchStepQueueToken = 0
  let workspaceJumpNonce = 0
  let activeStepJump = $state.raw<EvalStepJumpRequest | null>(null)
  let displayedCase = $state.raw<{
    readonly key: string
    readonly detail: EvalCaseDetail
  } | null>(null)
  let displayedStep = $state.raw<{
    readonly key: string
    readonly detail: EvalStepDetail
  } | null>(null)
  let selectedTreeRowID = $state<string | null>(null)
  let compareMode = $state(false)
  let compareTargetIDs = $state<string[]>([])
  let selectedCompareRowID = $state<string | null>(null)
  let showRunBackdrops = $state(true)
  let datasetSearch = $state('')
  let initialFetchTriggered = false
  let lastCaseRequestKey = ''
  let lastStepRequestKey = ''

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

  let selectedRunID = $derived(evalRunIdFromPath(routeContext.route.path))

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

  let checkedRunIDs = $derived(
    compareMode && displayedRun ? [displayedRun.id, ...compareTargetIDs] : []
  )

  let resolvedRunColors = $derived.by(() => {
    const theme = themeSignal.value
    const overrides = new Map<string, string>()
    for (const id of checkedRunIDs) {
      const override = graphColorOverrides.get(EVAL_COLOR_SCOPE, id)
      if (override) overrides.set(id, override.color)
    }
    return assignEvalRunColors(checkedRunIDs, theme, overrides)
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
        return { key: `${runIDs.join(',')}:${caseID}`, runIDs, caseID }
      }
      if (
        rawCompareSelection.selection.kind === 'case' ||
        rawCompareSelection.selection.kind === 'loop'
      ) {
        const runID = rawCompareSelection.selection.run.id
        const caseID = rawCompareSelection.selection.evalCase.id
        return { key: `${runID}:${caseID}`, runIDs: [runID], caseID }
      }
      return null
    }
    if (
      rawSingleSelection &&
      (rawSingleSelection.kind === 'case' ||
        rawSingleSelection.kind === 'repeat' ||
        rawSingleSelection.kind === 'loop')
    ) {
      const runID = rawSingleSelection.run.id
      const caseID = rawSingleSelection.evalCase.id
      return { key: `${runID}:${caseID}`, runIDs: [runID], caseID }
    }
    return null
  })

  let activeStepTarget = $derived.by((): StepDetailTarget | null => {
    if (compareMode) {
      if (
        rawCompareSelection?.kind === 'detail' &&
        rawCompareSelection.selection.kind === 'step'
      ) {
        const runID = rawCompareSelection.selection.run.id
        const stepID = rawCompareSelection.selection.step.id
        return { key: `${runID}:${stepID}`, runID, stepID }
      }
      return null
    }
    if (rawSingleSelection?.kind === 'step') {
      const runID = rawSingleSelection.run.id
      const stepID = rawSingleSelection.step.id
      return { key: `${runID}:${stepID}`, runID, stepID }
    }
    return null
  })

  let resolvedCaseDetail = $derived(
    activeCaseTarget && displayedCase?.key === activeCaseTarget.key
      ? displayedCase.detail
      : null
  )

  let resolvedStepDetail = $derived(
    activeStepTarget && displayedStep?.key === activeStepTarget.key
      ? displayedStep.detail
      : null
  )

  let detailSelection = $derived.by((): EvalDetailSelection | null => {
    if (compareMode || !rawSingleSelection) return null
    if (rawSingleSelection.kind === 'step') {
      if (!resolvedStepDetail) return null
      return {
        ...rawSingleSelection,
        step: resolvedStepDetail.step,
      }
    }
    if (!resolvedCaseDetail) return null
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
    if (rawSingleSelection.kind === 'loop') {
      const hydratedResult =
        hydratedCase.results.find(r => r.id === rawSingleSelection.result.id) ??
        rawSingleSelection.result
      const prefix = rawSingleSelection.loop.key.slice(
        0,
        rawSingleSelection.loop.key.lastIndexOf(':')
      )
      const matched = foldRetryLoops(hydratedResult.steps, prefix).find(
        item =>
          item.kind === 'loop' && item.loop.key === rawSingleSelection.loop.key
      )
      return {
        kind: 'loop',
        run: hydratedRun,
        evalCase: hydratedCase,
        caseIndex: rawSingleSelection.caseIndex,
        result: hydratedResult,
        loop:
          matched && matched.kind === 'loop'
            ? matched.loop
            : rawSingleSelection.loop,
      }
    }
    const hydratedResult =
      hydratedCase.results.find(r => r.id === rawSingleSelection.result.id) ??
      hydratedCase.results[rawSingleSelection.repeatIndex]
    if (!hydratedResult) return null
    return {
      kind: 'repeat',
      run: hydratedRun,
      evalCase: hydratedCase,
      caseIndex: rawSingleSelection.caseIndex,
      result: hydratedResult,
      repeatIndex: rawSingleSelection.repeatIndex,
    }
  })

  let compareDetailState = $derived.by(
    (): {
      readonly resolution: EvalCompareSelectionResolution
      readonly model: EvalCompareModel
    } | null => {
      if (!compareMode || !compareModel || !rawCompareSelection) return null
      if (rawCompareSelection.kind === 'compare') {
        if (!resolvedCaseDetail) return null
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
            candidate.compareKey === rawCompareSelection.row.compareKey ||
            candidate.caseID === rawCompareSelection.row.caseID
        )
        if (!row) return null
        return {
          model: hydratedModel,
          resolution: { kind: 'compare', row },
        }
      }
      if (
        rawCompareSelection.selection.kind === 'case' ||
        rawCompareSelection.selection.kind === 'loop'
      ) {
        if (!resolvedCaseDetail) return null
        const targetRun = rawCompareSelection.selection.run
        const hydratedRun = hydrateRunForCase(targetRun, resolvedCaseDetail)
        const hydratedCase = resolvedCaseDetail.casesByRunID.get(targetRun.id)
        if (!hydratedCase) return null
        if (rawCompareSelection.selection.kind === 'case') {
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
        const loopSelection = rawCompareSelection.selection
        const hydratedResult =
          hydratedCase.results.find(r => r.id === loopSelection.result.id) ??
          loopSelection.result
        const prefix = loopSelection.loop.key.slice(
          0,
          loopSelection.loop.key.lastIndexOf(':')
        )
        const matched = foldRetryLoops(hydratedResult.steps, prefix).find(
          item =>
            item.kind === 'loop' && item.loop.key === loopSelection.loop.key
        )
        return {
          model: compareModel,
          resolution: {
            kind: 'detail',
            selection: {
              kind: 'loop',
              run: hydratedRun,
              evalCase: hydratedCase,
              caseIndex: loopSelection.caseIndex,
              result: hydratedResult,
              loop:
                matched && matched.kind === 'loop'
                  ? matched.loop
                  : loopSelection.loop,
            },
          },
        }
      }
      if (rawCompareSelection.selection.kind !== 'step' || !resolvedStepDetail)
        return null
      return {
        model: compareModel,
        resolution: {
          kind: 'detail',
          selection: {
            ...rawCompareSelection.selection,
            step: resolvedStepDetail.step,
          },
        },
      }
    }
  )

  function navigateToRun(id: string | null, mode: HistoryMode = 'push') {
    const route = readRoute()
    const path = id ? `/evals/${encodeURIComponent(id)}` : '/evals'
    navigate(path + buildSearch(route.query), mode)
  }

  function loadRuns(): Promise<void> {
    initialFetchTriggered = true
    const datasets = [...selectedDatasets]
    const request = submittedRequest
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

  function cacheHydratedCaseDetail(detail: EvalCaseDetail) {
    let mutated = false
    const nextByRun = new Map(hydratedStepsByRun)
    for (const [runID, tc] of detail.casesByRunID.entries()) {
      const prevRunMap = nextByRun.get(runID)
      const nextCaseMap = new Map(prevRunMap)
      const prevResMap = nextCaseMap.get(tc.id)
      const nextResMap = new Map(prevResMap)
      let resMutated = false
      for (const res of tc.results) {
        if (res.steps.length > 0) {
          nextResMap.set(res.id, res.steps)
          resMutated = true
        }
      }
      if (resMutated || !prevRunMap?.has(tc.id)) {
        nextCaseMap.set(tc.id, nextResMap)
        nextByRun.set(runID, nextCaseMap)
        mutated = true
      }
    }
    if (mutated) {
      hydratedStepsByRun = nextByRun
    }
  }

  function clearHydratedStepsForRun(runID: string) {
    if (hydratedStepsByRun.has(runID)) {
      const next = new Map(hydratedStepsByRun)
      next.delete(runID)
      hydratedStepsByRun = next
    }
    const prefix = `${runID}:`
    const keysToDelete: string[] = []
    for (const key of stepHydrationReads.keys()) {
      if (key.startsWith(prefix)) {
        keysToDelete.push(key)
      }
    }
    for (const key of keysToDelete) {
      stepHydrationReads.delete(key)
    }
    let payloadsMutated = false
    const nextPayloads = new Map(hydratedStepPayloads)
    for (const key of nextPayloads.keys()) {
      if (key.startsWith(prefix)) {
        nextPayloads.delete(key)
        payloadsMutated = true
      }
    }
    if (payloadsMutated) {
      hydratedStepPayloads = nextPayloads
    }
    const payloadReadKeys: string[] = []
    for (const key of stepPayloadReads.keys()) {
      if (key.startsWith(prefix)) {
        payloadReadKeys.push(key)
      }
    }
    for (const key of payloadReadKeys) {
      stepPayloadReads.delete(key)
    }
  }

  function requestStepDetail(runID: string, stepID: string): Promise<void> {
    const key = `${runID}:${stepID}`
    if (hydratedStepPayloads.has(key)) return Promise.resolve()
    return stepPayloadReads.for(key).load(
      signal => telemetryAPI.getEvalStep(runID, stepID, signal),
      detail => {
        const next = new Map(hydratedStepPayloads)
        next.set(key, detail)
        hydratedStepPayloads = next
      }
    )
  }

  function handleSelectStepRange(jump: EvalStepJumpRequest) {
    activeStepJump = { ...jump, nonce: ++workspaceJumpNonce }
  }

  function cancelStepHydrations() {
    batchStepQueueToken++
    stepHydrationReads.clear()
  }

  function requestCaseSteps(runID: string, caseID: string): Promise<void> {
    if (hydratedStepsByRun.get(runID)?.has(caseID)) {
      return Promise.resolve()
    }
    const key = `${runID}:${caseID}`
    return stepHydrationReads.for(key).load(
      signal => telemetryAPI.getEvalCase([runID], caseID, signal),
      detail => {
        cacheHydratedCaseDetail(detail)
      }
    )
  }

  function requestBatchCaseSteps(
    pairs: readonly { readonly runID: string; readonly caseID: string }[]
  ) {
    const pending = pairs.filter(
      pair => !hydratedStepsByRun.get(pair.runID)?.has(pair.caseID)
    )
    if (pending.length === 0) return
    const token = ++batchStepQueueToken
    let nextIdx = 0
    const concurrency = Math.min(6, pending.length)
    const worker = async () => {
      while (token === batchStepQueueToken && nextIdx < pending.length) {
        const pair = pending[nextIdx++]!
        await requestCaseSteps(pair.runID, pair.caseID)
      }
    }
    for (let i = 0; i < concurrency; i++) {
      void worker()
    }
  }

  function loadSelectedRun(runID: string): Promise<void> {
    return runDetailRead.load(
      signal => telemetryAPI.getEvalRun(runID, signal),
      detail => {
        clearHydratedStepsForRun(detail.id)
        displayedRun = detail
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

  function loadCaseDetail(target: CaseDetailTarget): Promise<void> {
    return caseDetailRead.load(
      signal => telemetryAPI.getEvalCase(target.runIDs, target.caseID, signal),
      detail => {
        cacheHydratedCaseDetail(detail)
        displayedCase = { key: target.key, detail }
      },
      {
        onError: () => {
          displayedCase = null
        },
      }
    )
  }

  function loadStepDetail(target: StepDetailTarget): Promise<void> {
    return stepDetailRead.load(
      signal => telemetryAPI.getEvalStep(target.runID, target.stepID, signal),
      detail => {
        displayedStep = { key: target.key, detail }
      },
      {
        onError: () => {
          displayedStep = null
        },
      }
    )
  }

  async function refreshWorkspace(): Promise<void> {
    const listTask = loadRuns()
    const currentID = untrack(() => selectedRunID)
    const tasks: Promise<void>[] = [listTask]
    if (currentID !== null) {
      tasks.push(loadSelectedRun(currentID))
    }
    if (untrack(() => compareMode)) {
      for (const targetID of untrack(() => compareTargetIDs)) {
        tasks.push(
          compareRunReads.for(targetID).load(
            signal => telemetryAPI.getEvalRun(targetID, signal),
            detail => {
              clearHydratedStepsForRun(detail.id)
            }
          )
        )
      }
    }
    const caseTarget = untrack(() => activeCaseTarget)
    if (caseTarget !== null) {
      tasks.push(loadCaseDetail(caseTarget))
    }
    const stepTarget = untrack(() => activeStepTarget)
    if (stepTarget !== null) {
      tasks.push(loadStepDetail(stepTarget))
    }
    await Promise.all(tasks)
  }

  // Ensure initial fetch runs even if drawer search mounts asynchronously.
  $effect(() => {
    if (!initialFetchTriggered) {
      untrack(() => {
        void loadRuns()
      })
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

  $effect.pre(() => {
    const runID = selectedRunID
    untrack(() => {
      if (runID !== null) {
        void loadSelectedRun(runID)
      } else {
        runDetailRead.cancel()
        runDetailRead.clearError()
        displayedRun = null
        selectedTreeRowID = null
      }
    })
  })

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

  $effect.pre(() => {
    const target = activeStepTarget
    untrack(() => {
      if (!target) {
        lastStepRequestKey = ''
        stepDetailRead.cancel()
        stepDetailRead.clearError()
        return
      }
      if (target.key !== lastStepRequestKey) {
        lastStepRequestKey = target.key
        void loadStepDetail(target)
      }
    })
  })

  function handleSearchRequest(request: ParsedSearchRequest | null) {
    submittedRequest = request
    void loadRuns()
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
  }

  function toggleDraftDataset(dataset: string) {
    if (draftDatasets.has(dataset)) draftDatasets.delete(dataset)
    else draftDatasets.add(dataset)
  }

  function clearDraftDatasets() {
    draftDatasets.clear()
  }

  function applyDraftDatasets() {
    selectedDatasets.clear()
    for (const ds of draftDatasets) {
      selectedDatasets.add(ds)
    }
    void loadRuns()
  }

  function exitCompareMode() {
    cancelStepHydrations()
    stepPayloadReads.clear()
    activeStepJump = null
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
    compareMode = true
    compareTargetIDs = []
    selectedCompareRowID = null
    compareRunReads.clear()
  }

  function toggleCompareRun(runID: string) {
    if (!compareMode || !displayedRun) return
    if (runID === displayedRun.id || !comparableSet.has(runID)) return
    if (compareTargetIDs.includes(runID)) {
      compareTargetIDs = compareTargetIDs.filter(id => id !== runID)
      compareRunReads.delete(runID)
      return
    }
    compareTargetIDs = [...compareTargetIDs, runID]
    void compareRunReads.for(runID).load(
      signal => telemetryAPI.getEvalRun(runID, signal),
      detail => {
        clearHydratedStepsForRun(detail.id)
      }
    )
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
      displayedStep = null
      lastCaseRequestKey = ''
      lastStepRequestKey = ''
      caseDetailRead.clear()
      stepDetailRead.clear()
      cancelStepHydrations()
      clearHydratedStepsForRun(runID)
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

  let detailPending = $derived(
    runDetailRead.pending ||
      (compareMode && compareRunReads.pending) ||
      caseDetailRead.pending ||
      stepDetailRead.pending ||
      (activeCaseTarget !== null &&
        !resolvedCaseDetail &&
        !caseDetailRead.error) ||
      (activeStepTarget !== null &&
        !resolvedStepDetail &&
        !stepDetailRead.error)
  )

  let detailError = $derived(
    activeStepTarget
      ? stepDetailRead.error
      : activeCaseTarget
        ? caseDetailRead.error
        : null
  )

  let loadingMessage = $derived(
    runDetailRead.pending
      ? 'Loading selected run…'
      : compareRunReads.pending
        ? 'Loading compared runs…'
        : caseDetailRead.pending
          ? 'Loading test case details…'
          : stepDetailRead.pending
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
          : stepDetailRead.pending
            ? `eval-step:${stepDetailRead.requestKey}`
            : `eval-list:${listRead.requestKey}`
  )
</script>

<PageLayout
  mainTitle="Evals"
  mainSurface="base"
  items={sortedRuns}
  selectedID={selectedRunID}
  drawerID="signal-drawer"
  drawerLabel="Evals"
  itemKey={run => run.id}
  sortKey={`${sortColumn}:${sortDirection}`}
  onRefresh={() => void readGroup.refresh()}
  loading={listRead.pending && listRead.data === undefined}
  {loadingMessage}
  {loadingRequestKey}
>
  {#snippet drawerSearch()}
    <SearchEditor
      definition={EVALS_SEARCH_DEFINITION}
      variant="drawer"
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
        <div class="flex shrink-0 items-center gap-1">
          <FilterPopover
            label="Filters"
            popoverClass="filter-popover--choices"
            compact
            showHeader={false}
            showCount
            count={selectedDatasets.size}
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
                disabled={draftDatasets.size === 0}
                onclick={clearDraftDatasets}
              >
                Clear
              </button>
              <button
                type="button"
                class="btn btn-ghost btn-sm text-sm font-normal text-primary"
                disabled={setsEqual(draftDatasets, selectedDatasets)}
                onclick={() => {
                  applyDraftDatasets()
                  close()
                }}
              >
                Apply
              </button>
            {/snippet}

            <ListFilter
              label="Find datasets"
              placeholder="Find datasets…"
              bind:value={datasetSearch}
            >
              {#snippet children(filterToggle, filterField)}
                <FieldGroup label="Dataset" bare>
                  {#snippet headerAction()}
                    <span class="min-w-0 flex-1">Dataset</span>
                    {@render filterToggle()}
                  {/snippet}
                  {@render filterField()}
                  <div class="filter-options">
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
                </FieldGroup>
              {/snippet}
            </ListFilter>
          </FilterPopover>
          <button
            type="button"
            class="header-icon-button item-state tooltip tooltip-bottom"
            class:text-primary={compareMode}
            aria-label={compareMode ? 'Exit compare mode' : 'Compare runs'}
            aria-pressed={compareMode}
            data-tip={compareMode ? 'Exit compare mode' : 'Compare runs'}
            disabled={sortedRuns.length === 0 && !compareMode}
            onclick={toggleCompareMode}
          >
            <HugeiconsIcon
              icon={GitCompareIcon}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          </button>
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
      <p class="px-6 py-3 text-sm text-papaya" role="alert">{actionError}</p>
    {/if}

    {#if listRead.error && runs.length === 0}
      <p class="p-6 text-sm text-papaya" role="alert">{listRead.error}</p>
    {:else if runDetailRead.error && !displayedRun}
      <p class="p-6 text-sm text-papaya" role="alert">{runDetailRead.error}</p>
    {:else if compareMode && effectiveRun}
      <EvalCompareTree
        baseRun={effectiveRun}
        targetRuns={loadedTargetRuns}
        runColors={resolvedRunColors}
        bind:selectedRowID={selectedCompareRowID}
        pendingTargets={compareRunReads.pending}
        onRequestCaseSteps={requestCaseSteps}
        onExpandAllSteps={requestBatchCaseSteps}
        onCollapseAllSteps={cancelStepHydrations}
        onSelectStepRange={handleSelectStepRange}
      />
    {:else if effectiveRun}
      {@const activeRun = effectiveRun}
      <EvalRunTree
        run={activeRun}
        bind:selectedRowID={selectedTreeRowID}
        onRequestCaseSteps={requestCaseSteps}
        onExpandAllSteps={(runID, caseIDs) =>
          requestBatchCaseSteps(caseIDs.map(caseID => ({ runID, caseID })))}
        onCollapseAllSteps={cancelStepHydrations}
        onSelectStepRange={handleSelectStepRange}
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
    {#if compareMode}
      {#if rawCompareSelection?.kind === 'detail'}
        <EvalDetails
          selection={compareDetailState?.resolution.kind === 'detail'
            ? compareDetailState.resolution.selection
            : null}
          runColor={resolvedRunColors.get(rawCompareSelection.selection.run.id)}
          loading={detailPending}
          error={detailError}
          stepJumpRequest={activeStepJump}
          {hydratedStepPayloads}
          onRequestStepDetail={requestStepDetail}
        />
      {:else}
        <EvalCompareDetails
          model={compareDetailState?.model ?? compareModel}
          row={compareDetailState?.resolution.kind === 'compare'
            ? compareDetailState.resolution.row
            : null}
          runColors={resolvedRunColors}
          loading={detailPending}
          error={detailError}
          bind:showRunBackdrops
          stepJumpRequest={activeStepJump}
          {hydratedStepPayloads}
          onRequestStepDetail={requestStepDetail}
        />
      {/if}
    {:else}
      <EvalDetails
        selection={detailSelection}
        loading={detailPending}
        error={detailError}
        stepJumpRequest={activeStepJump}
        {hydratedStepPayloads}
        onRequestStepDetail={requestStepDetail}
      />
    {/if}
  {/snippet}

  {#snippet pageFooter()}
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
</PageLayout>

<style lang="postcss">
  @reference "../../app.css";

  .filter-hint {
    @apply my-2 px-2 text-sm;
    color: var(--color-subtle);
  }
</style>
