import type { EvalStep } from '@/types/eval-types'
import {
  attributeValueCopy,
  structuredValueText,
} from '@/components/shared/Detail/detail-value'
import { formatDuration } from '@/utils/time'
import {
  formatEvalCompactDuration,
  formatEvalCost,
  formatEvalTokens,
  type EvalCurrencyMode,
} from './eval-format'

export type EvalStepEntry = {
  readonly index: number
  readonly step: EvalStep
}

export type EvalRetryLoop = {
  readonly key: string
  readonly groupPrefix: string
  readonly toolName: string
  readonly errCount: number
  readonly turnCount: number
  readonly startIndex: number
  readonly endIndex: number
  readonly durationNs: bigint | null
  readonly toolCallCount: number
  readonly totalTokens: bigint | null
  readonly cost: number | null
  readonly costCurrency: string | null
  readonly firstErrorMessage: string | null
  readonly tooltip: string
  readonly steps: readonly EvalStepEntry[]
}

export type EvalFoldedStepItem =
  | { readonly kind: 'loop'; readonly loop: EvalRetryLoop }
  | { readonly kind: 'step'; readonly entry: EvalStepEntry }

export type EvalBarcodeSlot = {
  readonly slotIndex: number
  readonly startIndex: number
  readonly endIndex: number
  readonly errorIndices: readonly number[]
  readonly hasError: boolean
  readonly selected: boolean
  readonly tooltip: string
}

export type EvalStepJumpRequest = {
  readonly nonce: number
  readonly runID: string
  readonly caseID: string
  readonly resultID?: string | null
  readonly startIndex: number
  readonly endIndex: number
}

export type EvalStepBodyText = {
  readonly text: string
  readonly mono: boolean
  readonly isError: boolean
}

export function isEvalStepFailed(
  step: Pick<EvalStep, 'hasError' | 'errorMessage'>
): boolean {
  return step.hasError || Boolean(step.errorMessage?.trim())
}

export function isToolStepKind(kind: string | null | undefined): boolean {
  return (kind?.trim().toLowerCase() ?? '') === 'tool'
}

export function isModelStepKind(kind: string | null | undefined): boolean {
  return (kind?.trim().toLowerCase() ?? '') === 'model'
}

function cleanSingleLine(raw: string): string {
  return raw.replace(/\s+/g, ' ').trim()
}

function stepShortErrorReason(raw: string | null): string {
  if (!raw) return ''
  const lines: string[] = []
  for (const line of raw.split('\n')) {
    const trimmed = line.trim()
    if (trimmed) lines.push(trimmed)
  }
  if (lines.length > 1) return lines[lines.length - 1] ?? ''
  return cleanSingleLine(raw)
}

export function stepDisplayName(step: Pick<EvalStep, 'kind' | 'name'>): string {
  const rawName = step.name?.trim() ?? ''
  const rawKind = step.kind?.trim() ?? ''
  return rawName || rawKind || 'step'
}

export function stepBodyText(step: EvalStep): EvalStepBodyText | null {
  const err = step.errorMessage?.trim()
  if (err) {
    return { text: err, mono: false, isError: true }
  }
  if (step.input !== null) {
    const text =
      step.input.kind === 'string'
        ? step.input.value.trim()
        : (structuredValueText(step.input) ?? '').trim()
    if (text) return { text, mono: true, isError: false }
  }
  if (step.output !== null) {
    const text = attributeValueCopy(step.output).trim()
    if (text) return { text, mono: true, isError: false }
  }
  return null
}

type TurnUnit = {
  readonly entries: readonly EvalStepEntry[]
  readonly failedToolName: string | null
  readonly healthyToolName: string | null
}

function uniformTurnTool(entries: readonly EvalStepEntry[]): {
  readonly toolName: string
  readonly toolEntries: readonly EvalStepEntry[]
} | null {
  const toolEntries: EvalStepEntry[] = []
  for (const entry of entries) {
    if (isToolStepKind(entry.step.kind)) {
      toolEntries.push(entry)
    }
  }
  if (toolEntries.length === 0) return null
  const firstToolName = toolEntries[0]!.step.name?.trim() || 'tool'
  for (const toolEntry of toolEntries) {
    const name = toolEntry.step.name?.trim() || 'tool'
    if (name !== firstToolName) return null
  }
  return { toolName: firstToolName, toolEntries }
}

function classifyTurnFailedTool(
  entries: readonly EvalStepEntry[]
): string | null {
  const match = uniformTurnTool(entries)
  if (!match) return null
  for (const toolEntry of match.toolEntries) {
    if (!isEvalStepFailed(toolEntry.step)) return null
  }
  return match.toolName
}

function classifyTurnHealthyTool(
  entries: readonly EvalStepEntry[]
): string | null {
  for (const entry of entries) {
    if (isEvalStepFailed(entry.step)) return null
  }
  return uniformTurnTool(entries)?.toolName ?? null
}

function makeTurnUnit(entries: readonly EvalStepEntry[]): TurnUnit {
  return {
    entries,
    failedToolName: classifyTurnFailedTool(entries),
    healthyToolName: classifyTurnHealthyTool(entries),
  }
}

function groupStepsIntoTurns(steps: readonly EvalStep[]): TurnUnit[] {
  const turns: TurnUnit[] = []
  let currentEntries: EvalStepEntry[] | null = null

  const flushCurrent = () => {
    if (!currentEntries || currentEntries.length === 0) return
    turns.push(makeTurnUnit(currentEntries))
    currentEntries = null
  }

  for (let idx = 0; idx < steps.length; idx++) {
    const step = steps[idx]!
    const entry: EvalStepEntry = { index: idx, step }
    if (isModelStepKind(step.kind)) {
      flushCurrent()
      currentEntries = [entry]
      continue
    }
    if (currentEntries !== null) {
      currentEntries.push(entry)
      continue
    }
    if (isToolStepKind(step.kind)) {
      turns.push(makeTurnUnit([entry]))
      continue
    }
    turns.push({
      entries: [entry],
      failedToolName: null,
      healthyToolName: null,
    })
  }
  flushCurrent()
  return turns
}

function buildFoldedTurnGroup(
  turns: readonly TurnUnit[],
  startTurn: number,
  endTurn: number,
  toolName: string,
  keyPrefix: string,
  mode: 'failed' | 'healthy'
): Extract<EvalFoldedStepItem, { kind: 'loop' }> {
  const childEntries: EvalStepEntry[] = []
  for (let k = startTurn; k < endTurn; k++) {
    for (const entry of turns[k]!.entries) {
      childEntries.push(entry)
    }
  }
  const turnCount = endTurn - startTurn
  let errCount = 0
  let toolCallCount = 0
  let durSum = 0n
  let anyDur = false
  let tokSum = 0n
  let anyTok = false
  let costSum = 0
  let anyCost = false
  const currencies = new Set<string>()
  let firstErrorMessage: string | null = null

  for (const entry of childEntries) {
    const st = entry.step
    if (mode === 'failed' && isEvalStepFailed(st)) {
      errCount++
      if (firstErrorMessage === null && st.errorMessage?.trim()) {
        firstErrorMessage = st.errorMessage.trim()
      }
    }
    if (isToolStepKind(st.kind)) {
      toolCallCount++
    }
    if (st.duration !== null) {
      durSum += st.duration
      anyDur = true
    }
    if (st.totalTokens !== null) {
      tokSum += st.totalTokens
      anyTok = true
    }
    if (st.cost !== null && Number.isFinite(st.cost)) {
      costSum += st.cost
      anyCost = true
      const cur = st.costCurrency?.trim()
      if (cur) currencies.add(cur)
    }
  }

  const startIndex = childEntries[0]!.index
  const endIndex = childEntries[childEntries.length - 1]!.index
  const shortReason =
    mode === 'failed' ? stepShortErrorReason(firstErrorMessage) : ''
  const tooltip =
    mode === 'failed'
      ? `${toolName} · Steps ${startIndex + 1} - ${endIndex + 1} · ${errCount} failed${shortReason ? ` · ${shortReason}` : ''}`
      : `${toolName} · Steps ${startIndex + 1} - ${endIndex + 1} · ${turnCount} turns`
  const singleCurrency = currencies.size === 1 ? [...currencies][0]! : null

  return {
    kind: 'loop',
    loop: {
      key: `${keyPrefix}:${encodeURIComponent(childEntries[0]!.step.id)}`,
      groupPrefix: keyPrefix,
      toolName,
      errCount,
      turnCount,
      startIndex,
      endIndex,
      durationNs: anyDur ? durSum : null,
      toolCallCount,
      totalTokens: anyTok ? tokSum : null,
      cost:
        anyCost && currencies.size <= 1 && Number.isFinite(costSum)
          ? costSum
          : null,
      costCurrency: singleCurrency,
      firstErrorMessage,
      tooltip,
      steps: childEntries,
    },
  }
}

/**
 * Folds 3+ consecutive failed turns of the exact same tool into retry-loop
 * branches and 2+ consecutive healthy turns of the exact same tool into
 * expandable tool streaks. Single turns, model-only turns without tools, and
 * mixed-tool sequences remain unfolded in chronological order.
 */
export function foldRetryLoops(
  steps: readonly EvalStep[],
  keyPrefix: string
): EvalFoldedStepItem[] {
  if (steps.length === 0) return []
  const turns = groupStepsIntoTurns(steps)
  const items: EvalFoldedStepItem[] = []

  let idx = 0
  while (idx < turns.length) {
    const turn = turns[idx]!
    if (turn.failedToolName !== null) {
      let endIdx = idx
      while (
        endIdx < turns.length &&
        turns[endIdx]!.failedToolName === turn.failedToolName
      ) {
        endIdx++
      }
      if (endIdx - idx >= 3) {
        items.push(
          buildFoldedTurnGroup(
            turns,
            idx,
            endIdx,
            turn.failedToolName,
            keyPrefix,
            'failed'
          )
        )
        idx = endIdx
        continue
      }
    } else if (turn.healthyToolName !== null) {
      let endIdx = idx
      while (
        endIdx < turns.length &&
        turns[endIdx]!.healthyToolName === turn.healthyToolName
      ) {
        endIdx++
      }
      if (endIdx - idx >= 2) {
        items.push(
          buildFoldedTurnGroup(
            turns,
            idx,
            endIdx,
            turn.healthyToolName,
            keyPrefix,
            'healthy'
          )
        )
        idx = endIdx
        continue
      }
    }

    for (const entry of turn.entries) {
      items.push({ kind: 'step', entry })
    }
    idx++
  }

  return items
}

export function resultHasRetryLoop(steps: readonly EvalStep[]): boolean {
  if (steps.length < 3) return false
  return foldRetryLoops(steps, 'probe').some(
    item => item.kind === 'loop' && item.loop.errCount > 0
  )
}

export type EvalBarcodeLayout = {
  readonly gridCols: number
  readonly slots: readonly EvalBarcodeSlot[]
}

export function buildBarcodeSlots(
  stepCount: number,
  maxSteps: number,
  steps: readonly EvalStep[],
  variant: 'left' | 'right',
  selectedIndex: number | null = null
): EvalBarcodeLayout {
  const actualSteps = Math.max(0, steps.length > 0 ? steps.length : stepCount)
  const effectiveMax = Math.max(1, maxSteps, actualSteps)
  const gridCols =
    variant === 'left'
      ? 18
      : effectiveMax <= 60
        ? Math.max(40, effectiveMax)
        : 60

  if (actualSteps === 0) {
    return { gridCols, slots: [] }
  }

  const runBlocks =
    variant === 'left'
      ? Math.max(1, Math.round(18 * (actualSteps / effectiveMax)))
      : effectiveMax <= 60
        ? actualSteps
        : Math.max(1, Math.round(gridCols * (actualSteps / effectiveMax)))

  const errorIndices: number[] = []
  for (let i = 0; i < steps.length; i++) {
    if (isEvalStepFailed(steps[i]!)) {
      errorIndices.push(i)
    }
  }

  const slots: EvalBarcodeSlot[] = []
  for (let b = 0; b < runBlocks; b++) {
    const startIndex = Math.floor((b / runBlocks) * actualSteps)
    const endIndex =
      b === runBlocks - 1
        ? actualSteps
        : Math.max(
            startIndex + 1,
            Math.floor(((b + 1) / runBlocks) * actualSteps)
          )
    const binErrs: number[] = []
    for (const idx of errorIndices) {
      if (idx >= startIndex && idx < endIndex) {
        binErrs.push(idx)
      }
    }
    const hasError = binErrs.length > 0
    const sliceLen = endIndex - startIndex
    const targetIdx = hasError ? binErrs[0]! : startIndex
    const targetStep = steps[targetIdx]
    const errSnippet = targetStep?.errorMessage
      ? cleanSingleLine(targetStep.errorMessage)
      : ''
    const durText =
      targetStep && targetStep.duration !== null
        ? formatDuration(targetStep.duration)
        : ''
    const stepName = targetStep ? stepDisplayName(targetStep) : ''

    let tooltip = ''
    if (sliceLen === 1) {
      if (hasError) {
        tooltip = `Step ${startIndex + 1}${stepName ? ` · ${stepName}` : ''}${errSnippet ? ` · ${errSnippet}` : ' · Failed'}`
      } else {
        tooltip = `Step ${startIndex + 1}${stepName ? ` · ${stepName}` : ''}${durText ? ` · ${durText}` : ''}`
      }
    } else if (hasError) {
      tooltip = `Steps ${startIndex + 1} - ${endIndex} · ${binErrs.length} failed${errSnippet ? ` · ${errSnippet}` : ''}`
    } else {
      tooltip = `Steps ${startIndex + 1} - ${endIndex} · ${sliceLen} ${sliceLen === 1 ? 'step' : 'steps'}`
    }

    const selected =
      selectedIndex !== null &&
      selectedIndex >= startIndex &&
      selectedIndex < endIndex

    slots.push({
      slotIndex: b,
      startIndex,
      endIndex,
      errorIndices: binErrs,
      hasError,
      selected,
      tooltip,
    })
  }

  return { gridCols, slots }
}

export function formatStepRangeCell(counts: readonly number[]): string {
  if (counts.length === 0) return ''
  let min = Infinity
  let max = 0
  for (const count of counts) {
    if (count < min) min = count
    if (count > max) max = count
  }
  if (max <= 0 || !Number.isFinite(min)) return ''
  return min === max ? String(min) : `${min} - ${max}`
}

export function formatLoopRowDuration(loop: EvalRetryLoop): string {
  return loop.durationNs !== null
    ? formatEvalCompactDuration(loop.durationNs)
    : ''
}

export function formatLoopRowTokens(loop: EvalRetryLoop): string {
  return formatEvalTokens(loop.totalTokens)
}

export function formatLoopRowCost(
  loop: EvalRetryLoop,
  fallbackCurrency: string | null,
  currencyMode: EvalCurrencyMode
): string {
  return formatEvalCost(
    loop.cost,
    loop.costCurrency ?? fallbackCurrency,
    currencyMode
  )
}
