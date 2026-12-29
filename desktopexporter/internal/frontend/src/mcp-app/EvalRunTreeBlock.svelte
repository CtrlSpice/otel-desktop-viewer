<script lang="ts">
  import { untrack } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import EvalCompareTree from '@/features/evals/EvalCompareTree.svelte'
  import ErrorNotice from '@/components/shared/ErrorNotice.svelte'
  import EvalRunTree from '@/features/evals/EvalRunTree.svelte'
  import {
    assignEvalRunColors,
    buildEvalComparison,
    compareCaseKey,
    compareCaseOutcomeCategory,
    compareCaseRowID,
    compareRunRowID,
    parseCompareRowID,
    resolveCompareCurrencyMode,
    type EvalCompareOutcomeCategory,
  } from '@/features/evals/eval-compare'
  import {
    evalRunDisplayNames,
    formatEvalCompactDuration,
    formatEvalCost,
    formatEvalScore,
    formatEvalTokens,
    resolveRunCurrencyMode,
    type EvalCurrencyMode,
  } from '@/features/evals/eval-format'
  import {
    collectVisibleEvalStepNodes,
    formatEvalTurnRowLabel,
    summarizeEvalTurnMetrics,
  } from '@/features/evals/eval-steps'
  import {
    evalCaseRowID,
    isFailedTestCase,
    parseEvalToggleKey,
  } from '@/features/evals/eval-tree'
  import { themeSignal } from '@/state/theme.svelte'
  import type {
    EvalCase,
    EvalCaseDetail,
    EvalResult,
    EvalRunDetail,
    EvalStep,
  } from '@/types/eval-types'
  import {
    decodeEvalCaseDetailBase64,
    decodeEvalRunViewBase64,
  } from './decode-arrow'
  import {
    fetchEvalStepPayload,
    stepNeedsPayloadFetch,
  } from './eval-step-payload'
  import McpEvalDetail, {
    type EvalComparisonDetailRow,
    type EvalDetailIdentifier,
    type EvalDetailStat,
    type EvalStepPayloadSection,
  } from './McpEvalDetail.svelte'
  import type {
    EvalCaseInspectResult,
    EvalRunTreeBlockData,
    EvalRunTreeOverlay,
    EvalStepInspectResult,
  } from './types'

  type DetailSelection = {
    readonly key: string
    readonly kind: 'run' | 'case' | 'repeat' | 'step'
    readonly label: string
    readonly labelSuffix?: string
    readonly stepKind?: string | null
    readonly title: string
    readonly subtitle?: string
    readonly isError: boolean
    readonly errorMessage?: string | null
    readonly comparisonRows?: readonly EvalComparisonDetailRow[]
    readonly stats: readonly EvalDetailStat[]
    readonly identifiers: readonly EvalDetailIdentifier[]
    readonly runId?: string
    readonly targetSteps?: readonly EvalStep[]
  }

  type Props = {
    data: EvalRunTreeBlockData
    overlay?: EvalRunTreeOverlay
    stackTitle?: string
    canAttachContext: boolean
    attachedKeys: ReadonlySet<string>
    onFetchArrowFrame?: (handleId: string) => Promise<string>
    onInspectEvalCase?: (
      runIds: string[],
      caseId: string
    ) => Promise<EvalCaseInspectResult | null>
    onInspectEvalStep?: (
      runId: string,
      stepId: string
    ) => Promise<EvalStepInspectResult | null>
    onToggleAttachContext: (key: string, label: string, text: string) => void
  }

  let {
    data,
    overlay,
    stackTitle,
    canAttachContext,
    attachedKeys,
    onFetchArrowFrame,
    onInspectEvalCase,
    onInspectEvalStep,
    onToggleAttachContext,
  }: Props = $props()

  let rawRuns = $state.raw<EvalRunDetail[]>([])
  let caseDetailsByID = $state.raw<Map<string, EvalCaseDetail>>(new Map())
  let stepDetailsByKey = $state.raw<Map<string, EvalStep>>(new Map())
  let decodeError = $state('')
  let inspectError = $state('')
  let stepError = $state('')
  let loadingFrames = $state(false)
  let loadingSteps = $state(false)
  let stepRequestKey = $state('')
  let activeSelectedRowID = $state<string | null>(null)
  let detailSelectionRowID = $state<string | null>(null)
  let selectedBaseRunID = $state<string | null>(null)
  let blockWidth = $state(0)
  let userInteracted = false

  type WidthTier = 'unknown' | 'narrow' | 'medium' | 'wide'
  const widthTier = $derived<WidthTier>(
    blockWidth === 0
      ? 'unknown'
      : blockWidth < 580
        ? 'narrow'
        : blockWidth < 680
          ? 'medium'
          : 'wide'
  )
  const disabledDefaultColumnIDs = new SvelteSet<string>()
  let appliedWidthTier: WidthTier = 'unknown'

  $effect(() => {
    const next = widthTier
    if (next === 'unknown' || next === appliedWidthTier) return
    appliedWidthTier = next
    disabledDefaultColumnIDs.clear()
    if (next === 'narrow') {
      disabledDefaultColumnIDs.add('steps')
    } else if (next === 'medium') {
      disabledDefaultColumnIDs.add('cost')
      disabledDefaultColumnIDs.add('tokens')
      disabledDefaultColumnIDs.add('duration')
    }
  })

  const inFlightCaseIDs = new Set<string>()
  const inFlightSteps = new Map<string, Promise<EvalStep | null>>()
  let loadGeneration = 0
  let stepLoadGeneration = 0

  function stepCacheKey(runId: string, stepId: string): string {
    return `${runId}:${stepId}`
  }

  function hydrateRunForCase(
    run: EvalRunDetail,
    detail: EvalCaseDetail
  ): EvalRunDetail {
    const fullCase = detail.casesByRunID.get(run.id)
    const runInfo = detail.runs.find(item => item.runID === run.id)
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

  function orderRunFrames(current: EvalRunTreeBlockData) {
    const byID = new Map<string, EvalRunTreeBlockData['runFrames'][number]>()
    for (const ref of current.runFrames) {
      if (!byID.has(ref.runId)) byID.set(ref.runId, ref)
    }
    const ordered: EvalRunTreeBlockData['runFrames'][number][] = []
    const added = new Set<string>()
    const pushRef = (runId: string) => {
      const ref = byID.get(runId)
      if (!ref || added.has(runId)) return
      added.add(runId)
      ordered.push(ref)
    }
    pushRef(current.baseRunId)
    for (const compareId of current.compareRunIds ?? []) {
      pushRef(compareId)
    }
    for (const ref of current.runFrames) {
      pushRef(ref.runId)
    }
    return ordered
  }

  function findCaseRowForFocus(
    runs: readonly EvalRunDetail[],
    focusCaseId: string,
    compareMode: boolean
  ): string | null {
    const base = runs[0]
    if (!base) return null
    if (!compareMode) {
      for (const tc of base.cases) {
        if (
          tc.id === focusCaseId ||
          tc.sourceCaseID === focusCaseId ||
          tc.compareKey === focusCaseId
        ) {
          return evalCaseRowID(tc.id)
        }
      }
      return null
    }
    const compareModel = buildEvalComparison(base, runs.slice(1))
    for (const row of compareModel.rows) {
      if (
        row.caseID === focusCaseId ||
        row.compareKey === focusCaseId ||
        row.sourceCaseID === focusCaseId
      ) {
        return compareCaseRowID(row.caseID)
      }
      for (const entry of row.entriesByRunID.values()) {
        if (
          entry.evalCase.id === focusCaseId ||
          entry.evalCase.sourceCaseID === focusCaseId
        ) {
          return compareCaseRowID(row.caseID)
        }
      }
    }
    return null
  }

  $effect(() => {
    const current = data
    const focusCaseId = overlay?.focusCaseId
    loadGeneration += 1
    stepLoadGeneration += 1
    const myGeneration = loadGeneration
    decodeError = ''
    inspectError = ''
    stepError = ''
    loadingSteps = false
    stepRequestKey = ''
    caseDetailsByID = new Map()
    stepDetailsByKey = new Map()
    inFlightCaseIDs.clear()
    inFlightSteps.clear()
    activeSelectedRowID = null
    detailSelectionRowID = null
    selectedBaseRunID = current.baseRunId
    userInteracted = false

    let cancelled = false

    async function load() {
      loadingFrames = true
      try {
        const orderedRefs = orderRunFrames(current)
        const decoded: EvalRunDetail[] = []
        for (const ref of orderedRefs) {
          let frameBase64 = ref.frame ?? ''
          if (
            !frameBase64 &&
            current.encoding === 'arrow-handle' &&
            ref.handleId &&
            onFetchArrowFrame
          ) {
            frameBase64 = await onFetchArrowFrame(ref.handleId)
          }
          if (cancelled || myGeneration !== loadGeneration) return
          if (!frameBase64) {
            throw new Error(
              `Eval run Arrow frame is unavailable for ${ref.runId}.`
            )
          }
          decoded.push(decodeEvalRunViewBase64(frameBase64))
        }
        if (decoded.length === 0) {
          rawRuns = []
          decodeError = 'No evaluation run frames were provided.'
          return
        }
        rawRuns = decoded
        if (focusCaseId) {
          const focused = findCaseRowForFocus(
            decoded,
            focusCaseId,
            decoded.length > 1
          )
          if (focused) {
            activeSelectedRowID = focused
            detailSelectionRowID = focused
          }
        }
      } catch (err) {
        if (!cancelled && myGeneration === loadGeneration) {
          rawRuns = []
          decodeError = err instanceof Error ? err.message : String(err)
        }
      } finally {
        if (!cancelled && myGeneration === loadGeneration) {
          loadingFrames = false
        }
      }
    }

    void load()
    return () => {
      cancelled = true
    }
  })

  const hydratedRuns = $derived.by(() => {
    if (caseDetailsByID.size === 0) return rawRuns
    const uniqueDetails = new Set(caseDetailsByID.values())
    return rawRuns.map(run => {
      let next = run
      for (const detail of uniqueDetails) {
        next = hydrateRunForCase(next, detail)
      }
      return next
    })
  })

  function orderRunsWithBase(
    runs: readonly EvalRunDetail[],
    baseID: string | null
  ): EvalRunDetail[] {
    if (!baseID || runs.length <= 1) return [...runs]
    const idx = runs.findIndex(run => run.id === baseID)
    if (idx <= 0) return [...runs]
    return [runs[idx]!, ...runs.slice(0, idx), ...runs.slice(idx + 1)]
  }

  function filterRunsForCompare(
    runs: readonly EvalRunDetail[],
    outcomes: readonly EvalCompareOutcomeCategory[] | undefined
  ): readonly EvalRunDetail[] {
    if (runs.length <= 1 || !outcomes || outcomes.length === 0) return runs
    const allowedOutcomes = new Set(outcomes)
    const compareModel = buildEvalComparison(runs[0]!, runs.slice(1))
    const allowedKeys = new Set<string>()
    for (const row of compareModel.rows) {
      const category = compareCaseOutcomeCategory(row, compareModel)
      if (category !== null && allowedOutcomes.has(category)) {
        allowedKeys.add(row.compareKey)
      }
    }
    return runs.map(run => {
      const nextCases: EvalCase[] = []
      for (const tc of run.cases) {
        if (allowedKeys.has(compareCaseKey(tc))) nextCases.push(tc)
      }
      return { ...run, cases: nextCases }
    })
  }

  const orderedHydratedRuns = $derived(
    orderRunsWithBase(hydratedRuns, selectedBaseRunID)
  )

  const filteredRuns = $derived.by(() => {
    if (orderedHydratedRuns.length === 0) return []
    const base = orderedHydratedRuns[0]!
    if (orderedHydratedRuns.length === 1) {
      if (!overlay?.failedOnly) return orderedHydratedRuns
      const primaryGrader = base.graders[0] ?? null
      const failedCases: EvalCase[] = []
      for (const tc of base.cases) {
        if (isFailedTestCase(tc, primaryGrader)) failedCases.push(tc)
      }
      return [{ ...base, cases: failedCases }]
    }
    return filterRunsForCompare(orderedHydratedRuns, overlay?.outcomes)
  })

  const allRunIDs = $derived(rawRuns.map(run => run.id))
  const isCompareMode = $derived(filteredRuns.length > 1)
  const baseRun = $derived(filteredRuns[0] ?? null)
  const targetRuns = $derived(isCompareMode ? filteredRuns.slice(1) : [])
  const displayNames = $derived(evalRunDisplayNames(filteredRuns))

  const runColors = $derived.by(() => {
    const ids = filteredRuns.map(run => run.id)
    const models = new Map<string, string | null>(
      filteredRuns.map(run => [run.id, run.model])
    )
    return assignEvalRunColors(ids, themeSignal.value, models)
  })

  const currencyMode = $derived<EvalCurrencyMode>(
    isCompareMode
      ? resolveCompareCurrencyMode(filteredRuns)
      : baseRun
        ? resolveRunCurrencyMode(baseRun)
        : { kind: 'none' }
  )

  function resolveCachedDetail(caseID: string): EvalCaseDetail | undefined {
    const direct = caseDetailsByID.get(caseID)
    if (direct) return direct
    return undefined
  }

  async function requestCaseDetail(caseID: string): Promise<void> {
    if (!onInspectEvalCase || allRunIDs.length === 0) return
    if (resolveCachedDetail(caseID) || inFlightCaseIDs.has(caseID)) return
    const myGeneration = loadGeneration
    inFlightCaseIDs.add(caseID)
    inspectError = ''
    try {
      const result = await onInspectEvalCase(allRunIDs, caseID)
      if (myGeneration !== loadGeneration || !result) return
      let frameBase64 = result.caseFrame ?? ''
      if (
        !frameBase64 &&
        result.encoding === 'arrow-handle' &&
        result.caseHandleId &&
        onFetchArrowFrame
      ) {
        frameBase64 = await onFetchArrowFrame(result.caseHandleId)
        if (myGeneration !== loadGeneration) return
      }
      if (!frameBase64) return
      const decoded = decodeEvalCaseDetailBase64(frameBase64)
      const next = new Map(caseDetailsByID)
      next.set(caseID, decoded)
      next.set(decoded.caseID, decoded)
      for (const runCase of decoded.casesByRunID.values()) {
        next.set(runCase.id, decoded)
      }
      caseDetailsByID = next
    } catch (err) {
      if (myGeneration === loadGeneration) {
        inspectError = err instanceof Error ? err.message : String(err)
      }
    } finally {
      inFlightCaseIDs.delete(caseID)
    }
  }

  function handleRequestCaseSteps(_runID: string, caseID: string) {
    void requestCaseDetail(caseID)
  }

  function handleExpandSingleRunSteps(
    _runID: string,
    caseIDs: readonly string[]
  ) {
    const seen = new Set<string>()
    for (const caseID of caseIDs) {
      if (seen.has(caseID)) continue
      seen.add(caseID)
      void requestCaseDetail(caseID)
    }
  }

  function handleExpandCompareSteps(
    pairs: readonly { readonly runID: string; readonly caseID: string }[]
  ) {
    const seen = new Set<string>()
    for (const pair of pairs) {
      if (seen.has(pair.caseID)) continue
      seen.add(pair.caseID)
      void requestCaseDetail(pair.caseID)
    }
  }

  type FoundStepNode = {
    readonly step: EvalStep
    readonly turnSteps: readonly EvalStep[]
    readonly order: number
  }

  function findStepNodeInResult(
    result: EvalResult,
    stepID: string
  ): FoundStepNode | null {
    const visibleNodes = collectVisibleEvalStepNodes(result.steps, () => false)
    for (let i = 0; i < visibleNodes.length; i += 1) {
      const node = visibleNodes[i]!
      if (node.step.id === stepID) {
        return {
          step: node.step,
          turnSteps: node.turnSteps,
          order: i + 1,
        }
      }
      const child = node.turnSteps.find(item => item.id === stepID)
      if (child) {
        return {
          step: child,
          turnSteps: [],
          order: i + 1,
        }
      }
    }
    return null
  }

  function buildCaseDetail(
    tc: EvalCase,
    run: EvalRunDetail | null,
    keyPrefix: string
  ): DetailSelection {
    const stats: EvalDetailStat[] = []
    if (tc.results.length > 0) {
      stats.push({ label: 'Repeats', value: String(tc.results.length) })
    }
    const primaryResult = tc.results[0]
    if (tc.results.length === 1 && primaryResult) {
      if (primaryResult.status) {
        stats.push({ label: 'Status', value: primaryResult.status })
      }
      for (const grade of primaryResult.grades) {
        if (grade.score !== null && Number.isFinite(grade.score)) {
          stats.push({
            label: grade.name,
            value: formatEvalScore(grade.score),
          })
        } else if (grade.passed !== null) {
          stats.push({
            label: grade.name,
            value: grade.passed ? 'Pass' : 'Fail',
          })
        }
      }
      if (primaryResult.duration !== null) {
        stats.push({
          label: 'Duration',
          value: formatEvalCompactDuration(primaryResult.duration),
        })
      }
      if (primaryResult.totalTokens !== null) {
        stats.push({
          label: 'Tokens',
          value: formatEvalTokens(primaryResult.totalTokens),
        })
      }
      if (primaryResult.cost !== null && Number.isFinite(primaryResult.cost)) {
        stats.push({
          label: 'Cost',
          value: formatEvalCost(
            primaryResult.cost,
            primaryResult.costCurrency,
            currencyMode
          ),
        })
      }
    } else if (tc.toolCallCount > 0) {
      stats.push({ label: 'Tools', value: String(tc.toolCallCount) })
    }
    const identifiers: EvalDetailIdentifier[] = [
      { label: 'caseId', value: tc.id },
    ]
    if (tc.results.length === 1 && primaryResult?.traceId) {
      identifiers.push({ label: 'traceId', value: primaryResult.traceId })
    }
    return {
      key: `${keyPrefix}:case:${tc.id}`,
      kind: 'case',
      label: 'Case',
      labelSuffix: run ? (displayNames.get(run.id) ?? run.name) : undefined,
      title: tc.name || tc.sourceCaseID || tc.id,
      subtitle: tc.hasError ? 'Error' : undefined,
      isError: tc.hasError,
      errorMessage:
        tc.results.length === 1 ? primaryResult?.errorMessage : null,
      stats,
      identifiers,
    }
  }

  function buildRepeatDetail(
    tc: EvalCase,
    result: EvalResult,
    run: EvalRunDetail,
    keyPrefix: string
  ): DetailSelection {
    const repeatNumber =
      result.repeatIndex !== null
        ? result.repeatIndex + 1
        : tc.results.indexOf(result) + 1
    const stats: EvalDetailStat[] = []
    if (result.status) stats.push({ label: 'Status', value: result.status })
    for (const grade of result.grades) {
      if (grade.score !== null && Number.isFinite(grade.score)) {
        stats.push({ label: grade.name, value: formatEvalScore(grade.score) })
      } else if (grade.passed !== null) {
        stats.push({ label: grade.name, value: grade.passed ? 'Pass' : 'Fail' })
      }
    }
    if (result.totalTokens !== null) {
      stats.push({
        label: 'Tokens',
        value: formatEvalTokens(result.totalTokens),
      })
    }
    if (result.cost !== null && Number.isFinite(result.cost)) {
      stats.push({
        label: 'Cost',
        value: formatEvalCost(result.cost, result.costCurrency, currencyMode),
      })
    }
    if (result.duration !== null) {
      stats.push({
        label: 'Duration',
        value: formatEvalCompactDuration(result.duration),
      })
    }
    const identifiers: EvalDetailIdentifier[] = [
      { label: 'resultId', value: result.id },
    ]
    if (result.traceId) {
      identifiers.push({ label: 'traceId', value: result.traceId })
    }
    return {
      key: `${keyPrefix}:repeat:${run.id}:${result.id}`,
      kind: 'repeat',
      label: 'Repeat',
      labelSuffix: String(repeatNumber),
      title: tc.name || tc.sourceCaseID || tc.id,
      subtitle: displayNames.get(run.id) ?? run.name,
      isError: result.hasError,
      errorMessage: result.errorMessage,
      stats,
      identifiers,
    }
  }

  function buildStepDetail(
    step: EvalStep,
    turnSteps: readonly EvalStep[],
    order: number,
    run: EvalRunDetail,
    keyPrefix: string
  ): DetailSelection {
    const rowLabel = formatEvalTurnRowLabel(step, turnSteps)
    const metrics = summarizeEvalTurnMetrics(step, turnSteps)
    const effectiveStatus =
      turnSteps.length === 1
        ? (turnSteps[0]!.status ?? step.status)
        : step.status
    const errorMessage =
      turnSteps.find(item => item.errorMessage)?.errorMessage ??
      step.errorMessage
    const traceId = metrics.traceRef?.traceId ?? step.traceId
    const resolvedStepID = turnSteps.length === 1 ? turnSteps[0]!.id : step.id
    const stats: EvalDetailStat[] = []
    if (effectiveStatus) {
      stats.push({ label: 'Status', value: effectiveStatus })
    }
    if (metrics.totalTokens !== null) {
      stats.push({
        label: 'Tokens',
        value: formatEvalTokens(metrics.totalTokens),
      })
    }
    if (metrics.cost !== null && Number.isFinite(metrics.cost)) {
      stats.push({
        label: 'Cost',
        value: formatEvalCost(
          metrics.cost,
          metrics.costCurrency ?? step.costCurrency,
          currencyMode
        ),
      })
    }
    if (metrics.duration !== null) {
      stats.push({
        label: 'Duration',
        value: formatEvalCompactDuration(metrics.duration),
      })
    }
    const identifiers: EvalDetailIdentifier[] = [
      { label: 'stepId', value: resolvedStepID },
    ]
    if (traceId) {
      identifiers.push({ label: 'traceId', value: traceId })
    }
    const stepKind = rowLabel.iconKind || step.kind
    const targetSteps =
      turnSteps.length === 1
        ? [turnSteps[0]!]
        : turnSteps.length > 1
          ? [step, ...turnSteps]
          : [step]
    return {
      key: `${keyPrefix}:step:${run.id}:${resolvedStepID}`,
      kind: 'step',
      label: 'Step',
      labelSuffix: String(order),
      stepKind,
      title: rowLabel.qualifier
        ? `${rowLabel.label} ${rowLabel.qualifier}`
        : rowLabel.label,
      subtitle:
        stepKind && stepKind !== 'unknown'
          ? stepKind
          : (displayNames.get(run.id) ?? run.name),
      isError: metrics.hasError,
      errorMessage,
      stats,
      identifiers,
      runId: run.id,
      targetSteps,
    }
  }

  const detailSelection = $derived.by((): DetailSelection | null => {
    const rowID = detailSelectionRowID
    if (!rowID || !baseRun) return null
    const keyPrefix = `eval-tree:${baseRun.id}`

    if (!isCompareMode) {
      const parsed = parseEvalToggleKey(rowID)
      if (!parsed) return null
      const tc = baseRun.cases.find(item => item.id === parsed.caseID)
      if (!tc) return null
      if (parsed.kind === 'case') {
        return buildCaseDetail(tc, baseRun, keyPrefix)
      }
      if (parsed.kind === 'repeat' && parsed.resultID) {
        const res = tc.results.find(item => item.id === parsed.resultID)
        return res ? buildRepeatDetail(tc, res, baseRun, keyPrefix) : null
      }
      if (parsed.kind === 'step' && parsed.stepID) {
        const results = parsed.resultID
          ? tc.results.filter(item => item.id === parsed.resultID)
          : tc.results
        for (const res of results) {
          const found = findStepNodeInResult(res, parsed.stepID)
          if (found) {
            return buildStepDetail(
              found.step,
              found.turnSteps,
              found.order,
              baseRun,
              keyPrefix
            )
          }
        }
      }
      return null
    }

    const parsed = parseCompareRowID(rowID)
    if (!parsed) return null
    const compareModel = buildEvalComparison(baseRun, targetRuns)
    const row = compareModel.rows.find(item => item.caseID === parsed.caseID)
    if (!row) return null
    if (parsed.kind === 'case') {
      const representative =
        row.entriesByRunID.get(baseRun.id)?.evalCase ??
        row.entriesByRunID.values().next().value?.evalCase
      if (!representative) return null
      const stats: EvalDetailStat[] = []
      const outcome = compareCaseOutcomeCategory(row, compareModel)
      if (outcome !== null) {
        stats.push({ label: 'Outcome', value: outcome.replace('_', ' ') })
      }
      stats.push({
        label: 'Runs',
        value: String(row.entriesByRunID.size),
      })
      const comparisonRows: EvalComparisonDetailRow[] = []
      const primaryGrader = compareModel.primaryGraderName
      for (const run of filteredRuns) {
        const entry = row.entriesByRunID.get(run.id)
        if (!entry) continue
        const isBase = run.id === baseRun.id
        const cell = entry.primaryCell
        const valueParts = [cell.valueText, cell.qualifier].filter(Boolean)
        const valueText =
          valueParts.join(' ') ||
          (entry.outcome === 'pass'
            ? 'Pass'
            : entry.outcome === 'fail'
              ? 'Fail'
              : entry.evalCase.hasError
                ? 'Error'
                : '—')
        const metaParts: string[] = []
        if (entry.costText) metaParts.push(entry.costText)
        if (entry.stepCount > 0) {
          metaParts.push(
            entry.stepCount === 1 ? '1 step' : `${entry.stepCount} steps`
          )
        }
        const explanation =
          primaryGrader !== null
            ? entry.graderExplanations.get(primaryGrader)?.trim()
            : null
        const noteText =
          entry.errorMessages[0]?.trim() ||
          (entry.outcome === 'fail' || entry.evalCase.hasError
            ? explanation || null
            : null)
        comparisonRows.push({
          key: `${row.caseID}:${run.id}`,
          label: displayNames.get(run.id) ?? run.name,
          model: run.model,
          color: runColors.get(run.id) ?? 'var(--color-primary)',
          isBase,
          valueText,
          deltaText: isBase ? null : (entry.primaryDelta?.text ?? null),
          deltaTone: entry.primaryDelta?.tone,
          metaText: metaParts.join(' · ') || null,
          noteText,
          isError: entry.outcome === 'fail' || entry.evalCase.hasError,
        })
      }
      return {
        key: `${keyPrefix}:compare-case:${parsed.caseID}`,
        kind: 'case',
        label: 'Case',
        title:
          representative.name || representative.sourceCaseID || parsed.caseID,
        isError: comparisonRows.some(item => item.isError),
        comparisonRows,
        stats,
        identifiers: [{ label: 'caseId', value: representative.id }],
      }
    }

    const run = filteredRuns.find(item => item.id === parsed.runID)
    if (!run) return null
    const tc = row.entriesByRunID.get(parsed.runID)?.evalCase
    if (!tc) return null

    if (parsed.kind === 'run') {
      return buildCaseDetail(tc, run, keyPrefix)
    }
    if (parsed.kind === 'repeat') {
      const res = tc.results.find(item => item.id === parsed.resultID)
      return res ? buildRepeatDetail(tc, res, run, keyPrefix) : null
    }
    const res = tc.results.find(item => item.id === parsed.resultID)
    if (!res) return null
    const found = findStepNodeInResult(res, parsed.stepID)
    return found
      ? buildStepDetail(
          found.step,
          found.turnSteps,
          found.order,
          run,
          keyPrefix
        )
      : null
  })

  function loadStepDetail(
    runId: string,
    stepId: string,
    fetcher: NonNullable<Props['onInspectEvalStep']>,
    myLoadGen: number
  ): Promise<EvalStep | null> {
    const cacheKey = stepCacheKey(runId, stepId)
    const existing = inFlightSteps.get(cacheKey)
    if (existing) return existing
    const promise = (async () => {
      try {
        const decoded = await fetchEvalStepPayload(
          runId,
          stepId,
          fetcher,
          onFetchArrowFrame
        )
        if (decoded && myLoadGen === loadGeneration) {
          const next = new Map(stepDetailsByKey)
          next.set(cacheKey, decoded)
          stepDetailsByKey = next
        }
        return decoded
      } finally {
        inFlightSteps.delete(cacheKey)
      }
    })()
    inFlightSteps.set(cacheKey, promise)
    return promise
  }

  $effect(() => {
    const sel = detailSelection
    const fetcher = onInspectEvalStep
    const myLoadGen = loadGeneration
    stepError = ''
    if (!sel || sel.kind !== 'step' || !sel.runId || !sel.targetSteps?.length) {
      loadingSteps = false
      stepRequestKey = ''
      return
    }
    const runId = sel.runId
    const cachedMap = untrack(() => stepDetailsByKey)
    const missing = sel.targetSteps.filter(
      step =>
        !cachedMap.has(stepCacheKey(runId, step.id)) &&
        stepNeedsPayloadFetch(step)
    )
    if (!fetcher || missing.length === 0) {
      loadingSteps = false
      stepRequestKey = sel.key
      return
    }
    const myStepGen = ++stepLoadGeneration
    let cancelled = false
    loadingSteps = true
    stepRequestKey = sel.key

    async function hydrateSelectedSteps() {
      const errors: string[] = []
      await Promise.all(
        missing.map(async step => {
          try {
            await loadStepDetail(runId, step.id, fetcher!, myLoadGen)
          } catch (err) {
            if (
              !cancelled &&
              myLoadGen === loadGeneration &&
              myStepGen === stepLoadGeneration
            ) {
              errors.push(err instanceof Error ? err.message : String(err))
            }
          }
        })
      )
      if (
        cancelled ||
        myLoadGen !== loadGeneration ||
        myStepGen !== stepLoadGeneration
      ) {
        return
      }
      if (errors.length > 0) stepError = errors[0]!
      loadingSteps = false
    }

    void hydrateSelectedSteps()
    return () => {
      cancelled = true
    }
  })

  const detailStepPayloads = $derived.by((): EvalStepPayloadSection[] => {
    const sel = detailSelection
    if (!sel || sel.kind !== 'step' || !sel.runId || !sel.targetSteps?.length) {
      return []
    }
    const runId = sel.runId
    return sel.targetSteps.map(rawStep => {
      const step =
        stepDetailsByKey.get(stepCacheKey(runId, rawStep.id)) ?? rawStep
      const rowLabel = formatEvalTurnRowLabel(step, [])
      const label = rowLabel.qualifier
        ? `${rowLabel.label} ${rowLabel.qualifier}`
        : rowLabel.label
      return {
        key: stepCacheKey(runId, step.id),
        label,
        stepKind: rowLabel.iconKind || step.kind,
        runId,
        stepId: step.id,
        input: step.input,
        output: step.output,
        extras: step.extras,
      }
    })
  })

  function remapRowIDForNextBase(
    rowID: string | null,
    currentBase: EvalRunDetail,
    currentTargets: readonly EvalRunDetail[],
    nextBase: EvalRunDetail,
    nextTargets: readonly EvalRunDetail[]
  ): string | null {
    if (!rowID) return null
    const parsed = parseCompareRowID(rowID)
    if (!parsed) return null
    const currentModel = buildEvalComparison(currentBase, currentTargets)
    const currentRow = currentModel.rows.find(
      item => item.caseID === parsed.caseID
    )
    const targetCompareKey = currentRow?.compareKey ?? parsed.caseID
    const nextModel = buildEvalComparison(nextBase, nextTargets)
    const nextRow = nextModel.rows.find(
      item => item.compareKey === targetCompareKey
    )
    if (!nextRow) return null
    if (parsed.kind === 'case') {
      return compareCaseRowID(nextRow.caseID)
    }
    const entry = nextRow.entriesByRunID.get(parsed.runID)
    if (!entry) return null
    if (parsed.kind === 'run') {
      return compareRunRowID(nextRow.caseID, parsed.runID)
    }
    if (nextRow.caseID !== parsed.caseID) return null
    const res = entry.evalCase.results.find(item => item.id === parsed.resultID)
    if (!res) return null
    if (parsed.kind === 'repeat') return rowID
    return findStepNodeInResult(res, parsed.stepID) ? rowID : null
  }

  function handleChangeBase(nextBaseRunID: string) {
    if (!baseRun || nextBaseRunID === baseRun.id) return
    if (!orderedHydratedRuns.some(run => run.id === nextBaseRunID)) return
    const nextOrdered = orderRunsWithBase(orderedHydratedRuns, nextBaseRunID)
    const nextFiltered = filterRunsForCompare(nextOrdered, overlay?.outcomes)
    const nextBase = nextFiltered[0]
    if (!nextBase) {
      selectedBaseRunID = nextBaseRunID
      activeSelectedRowID = null
      detailSelectionRowID = null
      return
    }
    const nextTargets = nextFiltered.slice(1)
    activeSelectedRowID = remapRowIDForNextBase(
      activeSelectedRowID,
      baseRun,
      targetRuns,
      nextBase,
      nextTargets
    )
    detailSelectionRowID = remapRowIDForNextBase(
      detailSelectionRowID,
      baseRun,
      targetRuns,
      nextBase,
      nextTargets
    )
    selectedBaseRunID = nextBaseRunID
  }

  function handleSelectedRowChange(next: string | null) {
    activeSelectedRowID = next
    if (userInteracted) {
      detailSelectionRowID = next
    }
  }

  function isTreeRowInteractionTarget(target: EventTarget | null): boolean {
    if (!(target instanceof Element)) return false
    return target.closest('[data-selectable-row]') !== null
  }

  function observeTreeRowInteraction(node: HTMLDivElement) {
    const markIfRow = (event: Event) => {
      if (isTreeRowInteractionTarget(event.target)) {
        userInteracted = true
      }
    }
    node.addEventListener('pointerdown', markIfRow, true)
    node.addEventListener('click', markIfRow, true)
    node.addEventListener('keydown', markIfRow, true)
    return {
      destroy() {
        node.removeEventListener('pointerdown', markIfRow, true)
        node.removeEventListener('click', markIfRow, true)
        node.removeEventListener('keydown', markIfRow, true)
      },
    }
  }

  function handleToggleAttach() {
    if (!detailSelection) return
    const lines = [`${detailSelection.label}: ${detailSelection.title}`]
    if (detailSelection.subtitle) {
      lines.push(`Context: ${detailSelection.subtitle}`)
    }
    if (detailSelection.errorMessage) {
      lines.push(`Error: ${detailSelection.errorMessage}`)
    }
    if (detailSelection.comparisonRows?.length) {
      for (const row of detailSelection.comparisonRows) {
        const parts = [row.isBase ? `${row.label} (base)` : row.label]
        parts.push(row.valueText)
        if (row.deltaText) parts.push(`delta ${row.deltaText}`)
        if (row.metaText) parts.push(row.metaText)
        if (row.noteText) parts.push(`note: ${row.noteText}`)
        lines.push(`- ${parts.join(' · ')}`)
      }
    }
    for (const stat of detailSelection.stats) {
      lines.push(`${stat.label}: ${stat.value}`)
    }
    for (const id of detailSelection.identifiers) {
      lines.push(`${id.label}: ${id.value}`)
    }
    onToggleAttachContext(
      detailSelection.key,
      detailSelection.title,
      lines.join('\n')
    )
  }
</script>

<div
  class="mcp-eval-tree-block"
  class:mcp-eval-tree-block--compact-run-labels={blockWidth > 0 &&
    blockWidth < 900}
  class:mcp-eval-tree-block--narrow-header={blockWidth > 0 && blockWidth < 580}
  bind:clientWidth={blockWidth}
>
  {#if loadingFrames}
    <p class="mcp-eval-tree-block__state">Loading eval runs…</p>
  {:else if decodeError}
    <ErrorNotice surface="bare" message={decodeError} />
  {:else if baseRun}
    {#if inspectError}
      <ErrorNotice surface="bare" message={inspectError} />
    {/if}
    <div class="mcp-eval-tree-block__tree" use:observeTreeRowInteraction>
      {#if isCompareMode}
        <EvalCompareTree
          bare
          {baseRun}
          title={stackTitle}
          baseDisplayName={displayNames.get(baseRun.id)}
          runDisplayNames={displayNames}
          {targetRuns}
          {runColors}
          showTraceLinks={false}
          onChangeBase={handleChangeBase}
          {disabledDefaultColumnIDs}
          bind:selectedRowID={
            () => activeSelectedRowID, handleSelectedRowChange
          }
          onRequestCaseSteps={handleRequestCaseSteps}
          onExpandAllSteps={handleExpandCompareSteps}
        />
      {:else}
        <EvalRunTree
          bare
          run={baseRun}
          displayName={stackTitle || displayNames.get(baseRun.id)}
          runColor={runColors.get(baseRun.id)}
          showTraceLinks={false}
          {disabledDefaultColumnIDs}
          bind:selectedRowID={
            () => activeSelectedRowID, handleSelectedRowChange
          }
          onRequestCaseSteps={handleRequestCaseSteps}
          onExpandAllSteps={handleExpandSingleRunSteps}
        />
      {/if}
    </div>
    {#if detailSelection}
      <McpEvalDetail
        kind={detailSelection.kind}
        label={detailSelection.label}
        labelSuffixText={detailSelection.labelSuffix}
        stepKind={detailSelection.stepKind}
        title={detailSelection.title}
        subtitle={detailSelection.subtitle}
        isError={detailSelection.isError}
        errorMessage={detailSelection.errorMessage}
        comparisonRows={detailSelection.comparisonRows}
        stats={detailSelection.stats}
        identifiers={detailSelection.identifiers}
        stepPayloads={detailStepPayloads}
        loading={detailSelection.kind === 'step' ? loadingSteps : false}
        error={detailSelection.kind === 'step' ? stepError : ''}
        requestKey={detailSelection.kind === 'step'
          ? stepRequestKey
          : undefined}
        {canAttachContext}
        {attachedKeys}
        isAttached={attachedKeys.has(detailSelection.key)}
        onToggleAttach={handleToggleAttach}
        onToggleFieldAttach={onToggleAttachContext}
        onClose={() => (detailSelectionRowID = null)}
      />
    {/if}
  {/if}
</div>

<style lang="postcss">
  @reference "../app.css";

  .mcp-eval-tree-block {
    @apply flex min-w-0 flex-col gap-2 overflow-hidden bg-transparent;
  }

  .mcp-eval-tree-block--compact-run-labels :global(.eval-compare-tree__model) {
    display: none;
  }

  .mcp-eval-tree-block--narrow-header :global(.pane-header) {
    flex-wrap: wrap;
    row-gap: 0.375rem;
    height: auto;
    min-height: var(--pane-header-single-h);
    padding-block: 0.375rem;
  }

  .mcp-eval-tree-block--narrow-header :global(.pane-header__top) {
    flex: 1 1 100%;
    min-width: 0;
  }

  .mcp-eval-tree-block--narrow-header
    :global(.pane-header__top > .pane-header__title-action) {
    flex: 1 1 auto;
    min-width: 0;
  }

  .mcp-eval-tree-block--narrow-header
    :global(.eval-compare-tree__title-actions) {
    flex: 1 1 auto;
    justify-content: space-between;
  }

  .mcp-eval-tree-block--narrow-header :global(.pane-header__right) {
    margin-left: auto;
  }

  .mcp-eval-tree-block__tree {
    @apply flex min-h-0 flex-col overflow-hidden;
    max-height: 28rem;
  }

  .mcp-eval-tree-block__state {
    @apply px-4 py-6 text-sm text-subtle;
  }
</style>
