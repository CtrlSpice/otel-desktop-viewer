import type { EvalStep } from '@/types/eval-types'
import {
  attributeValueCopy,
  structuredValueText,
} from '@/components/shared/Detail/detail-value'
import { formatDuration } from '@/utils/time'

export type EvalStepKindName = 'model' | 'tool' | 'observation' | 'unknown'

export type EvalStepEntry = {
  readonly index: number
  readonly step: EvalStep
}

export type EvalStepTreeNode = {
  readonly step: EvalStep
  readonly depth: number
  readonly childCount: number
}

export type VisibleEvalStepNode = EvalStepTreeNode & {
  readonly subtreeCollapsed: boolean
}

export type EvalBarcodeSlotKind = 'model' | 'tool' | 'unknown'

export type EvalBarcodeSlot = {
  readonly slotIndex: number
  readonly startIndex: number
  readonly endIndex: number
  readonly errorIndices: readonly number[]
  readonly hasError: boolean
  readonly dimError?: boolean
  readonly kind: EvalBarcodeSlotKind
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

export type EvalFocusedStep = {
  readonly nonce: number
  readonly runID: string
  readonly caseID: string
  readonly compareCaseID?: string
  readonly resultID: string | null
  readonly stepID: string
}

export type EvalUserSelectedStep = {
  readonly runID: string
  readonly caseID: string
  readonly compareCaseID?: string
  readonly resultID: string | null
  readonly stepID: string
}

export type EvalStepBodyText = {
  readonly text: string
  readonly mono: boolean
  readonly isError: boolean
}

export type EvalTraceRef = {
  readonly traceId: string
  readonly spanId: string | null
}

export type EvalTraceRecord = {
  readonly traceId: string | null
  readonly spanId?: string | null
}

export function atomicTraceRef(
  record: EvalTraceRecord | null | undefined
): EvalTraceRef | null {
  const traceId = record?.traceId?.trim()
  if (!traceId) return null
  return {
    traceId,
    spanId: record?.spanId?.trim() || null,
  }
}

export function isEvalStepFailed(
  step: Pick<EvalStep, 'hasError' | 'errorMessage'>
): boolean {
  return step.hasError || Boolean(step.errorMessage?.trim())
}

export function normalizeEvalStepKind(
  kind: string | null | undefined
): EvalStepKindName {
  const normalized = kind?.trim().toLowerCase() ?? ''
  if (
    normalized === 'model' ||
    normalized === 'tool' ||
    normalized === 'observation'
  ) {
    return normalized
  }
  return 'unknown'
}

export function stepIconLabel(
  kind: string | null | undefined,
  hasError = false
): string {
  const raw = kind?.trim() ?? ''
  const base = raw ? `${raw} step` : 'step'
  return hasError ? `${base}, failed` : base
}

export function isToolStepKind(kind: string | null | undefined): boolean {
  return normalizeEvalStepKind(kind) === 'tool'
}

export function isModelStepKind(kind: string | null | undefined): boolean {
  return normalizeEvalStepKind(kind) === 'model'
}

function cleanSingleLine(raw: string): string {
  return raw.replace(/\s+/g, ' ').trim()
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

/**
 * Resolves step depth and direct child counts in DFS pre-order.
 * Preserves DuckDB recursive-CTE depth and childCount directly when present,
 * and falls back to computing hierarchy from parentStepID in older fixtures.
 */
export function resolveEvalStepTree(
  steps: readonly EvalStep[]
): EvalStepTreeNode[] {
  if (steps.length === 0) return []
  if (steps.every(s => s.depth !== undefined && s.childCount !== undefined)) {
    return steps.map(step => ({
      step,
      depth: Math.max(0, step.depth ?? 0),
      childCount: Math.max(0, step.childCount ?? 0),
    }))
  }

  const idToIndex = new Map<string, number>()
  for (let i = 0; i < steps.length; i++) {
    const id = steps[i]!.id
    if (!idToIndex.has(id)) idToIndex.set(id, i)
  }

  const childrenByParent = new Map<number, number[]>()
  const roots: number[] = []
  for (let i = 0; i < steps.length; i++) {
    const parentID = steps[i]!.parentStepID?.trim() || null
    const parentIdx = parentID ? idToIndex.get(parentID) : undefined
    if (parentIdx !== undefined && parentIdx !== i) {
      const existing = childrenByParent.get(parentIdx)
      if (existing) existing.push(i)
      else childrenByParent.set(parentIdx, [i])
    } else {
      roots.push(i)
    }
  }

  const nodes: EvalStepTreeNode[] = []
  const visited = new Set<number>()

  function visit(idx: number, computedDepth: number) {
    if (visited.has(idx)) return
    visited.add(idx)
    const step = steps[idx]!
    const rawChildren = childrenByParent.get(idx) ?? []
    const activeChildren: number[] = []
    for (const childIdx of rawChildren) {
      if (!visited.has(childIdx)) activeChildren.push(childIdx)
    }
    nodes.push({
      step,
      depth: step.depth !== undefined ? Math.max(0, step.depth) : computedDepth,
      childCount:
        step.childCount !== undefined
          ? Math.max(0, step.childCount)
          : activeChildren.length,
    })
    for (const childIdx of activeChildren) {
      visit(childIdx, computedDepth + 1)
    }
  }

  for (const rootIdx of roots) {
    visit(rootIdx, 0)
  }
  for (let i = 0; i < steps.length; i++) {
    if (!visited.has(i)) visit(i, 0)
  }

  return nodes
}

/**
 * Filters a pre-order step tree to currently visible rows, skipping
 * descendants beneath collapsed branch steps.
 */
export function collectVisibleEvalStepNodes(
  steps: readonly EvalStep[],
  isCollapsed: (step: EvalStep) => boolean
): VisibleEvalStepNode[] {
  const nodes = resolveEvalStepTree(steps)
  const visible: VisibleEvalStepNode[] = []
  let hiddenBelowDepth: number | null = null

  for (const node of nodes) {
    if (hiddenBelowDepth !== null) {
      if (node.depth > hiddenBelowDepth) continue
      hiddenBelowDepth = null
    }
    const hasChildren = node.childCount > 0
    const subtreeCollapsed = hasChildren && isCollapsed(node.step)
    if (subtreeCollapsed) {
      hiddenBelowDepth = node.depth
    }
    visible.push({
      step: node.step,
      depth: node.depth,
      childCount: node.childCount,
      subtreeCollapsed,
    })
  }

  return visible
}

export function findClosestVisibleStepID(
  steps: readonly EvalStep[],
  targetStepID: string,
  isStepVisible: (stepID: string) => boolean
): string | null {
  const byID = new Map<string, EvalStep>()
  for (const step of steps) {
    if (!byID.has(step.id)) byID.set(step.id, step)
  }
  const visited = new Set<string>([targetStepID])
  let current = byID.get(targetStepID)?.parentStepID?.trim() || null
  while (current && !visited.has(current)) {
    if (isStepVisible(current)) return current
    visited.add(current)
    current = byID.get(current)?.parentStepID?.trim() || null
  }
  return null
}

export type EvalBarcodeLayout = {
  readonly gridCols: number
  readonly slots: readonly EvalBarcodeSlot[]
}

export type EvalBarcodeSlotOptions = {
  readonly maxVisualSlots?: number
  readonly unhydratedErrorOrders?: readonly number[]
  readonly matchedErrorOrders?: ReadonlySet<number> | null
  readonly hasErrorFallback?: boolean
}

export const DEFAULT_LEFT_BARCODE_SLOTS = 17

function classifyBarcodeSlotKind(
  steps: readonly EvalStep[],
  startIndex: number,
  endIndex: number
): EvalBarcodeSlotKind {
  if (steps.length === 0) return 'unknown'
  let hasToolOrObs = false
  const limit = Math.min(steps.length, endIndex)
  for (let i = Math.max(0, startIndex); i < limit; i++) {
    const step = steps[i]
    if (!step) continue
    if (isModelStepKind(step.kind)) return 'model'
    if (
      isToolStepKind(step.kind) ||
      normalizeEvalStepKind(step.kind) === 'observation'
    ) {
      hasToolOrObs = true
    }
  }
  return hasToolOrObs ? 'tool' : 'unknown'
}

export function buildBarcodeSlots(
  stepCount: number,
  maxSteps: number,
  steps: readonly EvalStep[],
  variant: 'left' | 'right',
  selectedIndex: number | null = null,
  matchedStepIDs: ReadonlySet<string> | null = null,
  options?: EvalBarcodeSlotOptions
): EvalBarcodeLayout {
  const actualSteps = Math.max(0, steps.length > 0 ? steps.length : stepCount)
  const effectiveMax = Math.max(1, maxSteps, actualSteps)
  const maxVisualSlots = Math.max(
    6,
    Math.floor(options?.maxVisualSlots ?? DEFAULT_LEFT_BARCODE_SLOTS)
  )
  const gridCols =
    variant === 'left'
      ? Math.min(effectiveMax, maxVisualSlots)
      : effectiveMax <= 60
        ? Math.max(40, effectiveMax)
        : 60

  if (actualSteps === 0) {
    return { gridCols, slots: [] }
  }

  const runBlocks =
    variant === 'left'
      ? effectiveMax <= maxVisualSlots
        ? actualSteps
        : Math.max(
            1,
            Math.min(
              gridCols,
              Math.round(maxVisualSlots * (actualSteps / effectiveMax))
            )
          )
      : effectiveMax <= 60
        ? actualSteps
        : Math.max(1, Math.round(gridCols * (actualSteps / effectiveMax)))

  const errorIndices: number[] = []
  if (steps.length > 0) {
    for (let i = 0; i < steps.length; i++) {
      if (isEvalStepFailed(steps[i]!)) {
        errorIndices.push(i)
      }
    }
  } else {
    const seenOrders = new Set<number>()
    for (const rawOrder of options?.unhydratedErrorOrders ?? []) {
      if (!Number.isFinite(rawOrder)) continue
      const clamped = Math.max(
        0,
        Math.min(actualSteps - 1, Math.trunc(rawOrder))
      )
      seenOrders.add(clamped)
    }
    if (seenOrders.size === 0 && options?.hasErrorFallback) {
      seenOrders.add(actualSteps - 1)
    }
    for (const order of [...seenOrders].sort((left, right) => left - right)) {
      errorIndices.push(order)
    }
  }
  const matchedErrorOrders = options?.matchedErrorOrders ?? null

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
    const dimError =
      hasError &&
      (steps.length > 0
        ? matchedStepIDs !== null &&
          !binErrs.some(idx => {
            const step = steps[idx]
            return step ? matchedStepIDs.has(step.id) : false
          })
        : matchedErrorOrders !== null &&
          !binErrs.some(idx => matchedErrorOrders.has(idx)))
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
      dimError,
      kind: classifyBarcodeSlotKind(steps, startIndex, endIndex),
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
