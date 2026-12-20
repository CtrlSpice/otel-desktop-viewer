import type { AttributeValue } from '@/types/api-types'
import type { EvalResult, EvalStep } from '@/types/eval-types'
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
  readonly turnSteps: readonly EvalStep[]
  readonly depth: number
  readonly childCount: number
}

export type VisibleEvalStepNode = EvalStepTreeNode & {
  readonly subtreeCollapsed: boolean
}

export type EvalTurnGroup = {
  readonly rootStep: EvalStep
  readonly turnSteps: readonly EvalStep[]
}

export type EvalTurnRowLabel = {
  readonly label: string
  readonly qualifier: string
  readonly iconKind: string | null
}

export type EvalTurnMetrics = {
  readonly hasError: boolean
  readonly hasToolError: boolean
  readonly toolCallCount: number
  readonly duration: bigint | null
  readonly totalTokens: bigint | null
  readonly cost: number | null
  readonly costCurrency: string | null
  readonly traceRef: EvalTraceRef | null
}

export type EvalPhaseCapsuleKind = 'tool' | 'error'

export type StepsErrorTick = {
  readonly offsetPercent: number
  readonly widthPercent: number
  readonly dimmed?: boolean
  readonly turnIndex?: number
  readonly resultID?: string
}

export type EvalPhaseCapsule = {
  readonly slotIndex: number
  readonly kind: EvalPhaseCapsuleKind
  readonly startIndex: number
  readonly endIndex: number
  readonly turnCount: number
  readonly errorIndices: readonly number[]
  readonly errorTicks?: readonly StepsErrorTick[]
  readonly hasError: boolean
  readonly dimError: boolean
  readonly selected: boolean
  readonly tooltip: string
}

export type StepsRulerTick = {
  readonly value: number
  readonly offsetPercent: number
  readonly label: string
}

export type StepsRulerAxis = {
  readonly layoutDurationNs: bigint
  readonly unit: string
  readonly intervalNs: bigint
  readonly ticks: readonly StepsRulerTick[]
}

export type StepsAggregateSegment = {
  readonly id: string
  readonly stepCount: number
  readonly color: string
  readonly hasError: boolean
  readonly errorTicks?: readonly StepsErrorTick[]
  readonly tooltip: string
}

export type CombinedErrorTickPart = {
  readonly weight: number
  readonly resultID?: string
  readonly options: BuildPhaseCapsulesOptions
}

export type BuildPhaseCapsulesOptions = {
  readonly turnCount?: number
  readonly turnMask?: string
  readonly stepCount?: number
  readonly steps?: readonly EvalStep[]
  readonly selectedIndex?: number | null
  readonly matchedStepIDs?: ReadonlySet<string> | null
  readonly unhydratedErrorOrders?: readonly number[]
  readonly matchedErrorOrders?: ReadonlySet<number> | null
  readonly hasErrorFallback?: boolean
  readonly resultID?: string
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

export type EvalFocusFailedStepTarget = {
  readonly runID: string
  readonly caseID: string
  readonly resultID: string
  readonly stepID: string
}

export type EvalFocusFailedStepRequest = EvalFocusFailedStepTarget & {
  readonly nonce: number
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

function codepointLength(text: string): number {
  let count = 0
  for (const _ of text) count++
  return count
}

function sliceCodepoints(text: string, maxChars: number): string {
  if (maxChars <= 0) return ''
  let out = ''
  let count = 0
  for (const ch of text) {
    if (count >= maxChars) break
    out += ch
    count++
  }
  return out
}

function previewBodyItem(value: AttributeValue): string {
  switch (value.kind) {
    case 'map': {
      const count = value.childCount ?? value.value.length
      return `object (${count} fields)`
    }
    case 'array': {
      const count = value.childCount ?? value.value.length
      return `array (${count} items)`
    }
    case 'empty':
      return 'empty'
    case 'bytes': {
      const head = sliceCodepoints(value.value, 48)
      return `bytes (base64): ${head}${codepointLength(value.value) > 48 ? '…' : ''}`
    }
    case 'string': {
      const collapsed = value.value.replace(/\s+/g, ' ')
      const limited =
        codepointLength(collapsed) > 200
          ? `${sliceCodepoints(collapsed, 200)}…`
          : collapsed
      return JSON.stringify(limited)
    }
    case 'bool':
      return String(value.value)
    case 'int64':
      return value.value.toString()
    case 'double':
      return Object.is(value.value, -0) ? '-0' : String(value.value)
  }
}

export function formatAttributeValueBodyPreview(
  value: AttributeValue | null
): string | null {
  if (!value) return null
  switch (value.kind) {
    case 'string': {
      const collapsed = value.value.replace(/\s+/g, ' ')
      if (codepointLength(collapsed) > 300) {
        return `${sliceCodepoints(collapsed, 299)}…`
      }
      return collapsed
    }
    case 'map': {
      const entries =
        value.value.length > 0 ? value.value : (value.previewChildren ?? [])
      const total = value.childCount ?? entries.length
      const items = entries.slice(0, 3).map(entry => {
        const key =
          codepointLength(entry.key) > 32
            ? `${sliceCodepoints(entry.key, 32)}…`
            : entry.key
        return `${key}: ${previewBodyItem(entry.value)}`
      })
      const suffix = total > 3 ? `, … (+${total - 3} fields)` : ''
      return `{${items.join(', ')}${suffix}}`
    }
    case 'array': {
      const children =
        value.value.length > 0 ? value.value : (value.previewChildren ?? [])
      const total = value.childCount ?? children.length
      const items = children.slice(0, 3).map(item => previewBodyItem(item))
      const suffix = total > 3 ? `, … (+${total - 3} items)` : ''
      return `[${items.join(', ')}${suffix}]`
    }
    default:
      return previewBodyItem(value)
  }
}

export function resolveToolStepInputPreview(
  step: EvalStep
): string | undefined {
  const serverPreview = step.inputPreview?.trim()
  if (serverPreview && serverPreview !== 'empty') {
    return serverPreview
  }
  const formatted = formatAttributeValueBodyPreview(step.input)?.trim()
  if (formatted && formatted !== 'empty') {
    return formatted
  }
  return undefined
}

export function toolStepPreviewDescription(step: EvalStep): string | undefined {
  const inputPreview = resolveToolStepInputPreview(step)
  if (inputPreview) return inputPreview
  const body = stepBodyText(step)?.text
  if (!body) return undefined
  const singleLine = cleanSingleLine(body)
  return singleLine || undefined
}

export function resolveTurnRowInputPreview(
  step: EvalStep,
  turnSteps: readonly EvalStep[]
): string | null {
  if (turnSteps.length > 0) {
    return resolveToolStepInputPreview(turnSteps[0]!) ?? null
  }
  if (isToolStepKind(step.kind)) {
    return resolveToolStepInputPreview(step) ?? null
  }
  return null
}

type IndexedEvalStep = {
  readonly step: EvalStep
  readonly arrayIndex: number
}

type GroupedTurnIndex = {
  readonly nodes: EvalStepTreeNode[]
  readonly ownerRootIDByStepID: ReadonlyMap<string, string>
  readonly nodeByRootID: ReadonlyMap<string, EvalStepTreeNode>
}

function compareAttachedTurnSteps(
  left: IndexedEvalStep,
  right: IndexedEvalStep
): number {
  if (
    left.step.ordinal !== null &&
    right.step.ordinal !== null &&
    left.step.ordinal !== right.step.ordinal
  ) {
    return left.step.ordinal - right.step.ordinal
  }
  return left.arrayIndex - right.arrayIndex
}

function groupEvalTurnSteps(steps: readonly EvalStep[]): GroupedTurnIndex {
  if (steps.length === 0) {
    return {
      nodes: [],
      ownerRootIDByStepID: new Map(),
      nodeByRootID: new Map(),
    }
  }

  const idToIndex = new Map<string, number>()
  for (let i = 0; i < steps.length; i++) {
    const id = steps[i]!.id
    if (id && !idToIndex.has(id)) idToIndex.set(id, i)
  }

  // Group attached child steps onto their owning root turn step via turnStepID.
  const ownerIndexByStep = Array.from<number>({ length: steps.length })
  for (let i = 0; i < steps.length; i++) {
    let cursor = i
    const path = [cursor]
    const seen = new Set<number>(path)
    let owner = cursor
    while (true) {
      const turnID = steps[cursor]!.turnStepID?.trim() || null
      if (!turnID) {
        owner = cursor
        break
      }
      const nextIdx = idToIndex.get(turnID)
      if (nextIdx === undefined || nextIdx === cursor) {
        owner = cursor
        break
      }
      if (seen.has(nextIdx)) {
        const cycle = path.slice(path.indexOf(nextIdx))
        let canonicalRoot = cycle[0]!
        for (let j = 1; j < cycle.length; j++) {
          if (cycle[j]! < canonicalRoot) canonicalRoot = cycle[j]!
        }
        owner = canonicalRoot
        break
      }
      path.push(nextIdx)
      seen.add(nextIdx)
      cursor = nextIdx
    }
    ownerIndexByStep[i] = owner
  }

  const attachedByRootIndex = new Map<number, IndexedEvalStep[]>()
  const rootStepIndices: number[] = []
  for (let i = 0; i < steps.length; i++) {
    const ownerIdx = ownerIndexByStep[i]!
    if (ownerIdx === i) {
      rootStepIndices.push(i)
    } else {
      const bucket = attachedByRootIndex.get(ownerIdx)
      if (bucket) bucket.push({ step: steps[i]!, arrayIndex: i })
      else
        attachedByRootIndex.set(ownerIdx, [{ step: steps[i]!, arrayIndex: i }])
    }
  }

  const rootNodesRaw: {
    readonly step: EvalStep
    readonly turnSteps: readonly EvalStep[]
  }[] = []
  const rootPosByRootID = new Map<string, number>()
  const ownerRootIDByStepID = new Map<string, string>()

  for (const rootStepIdx of rootStepIndices) {
    const rootStep = steps[rootStepIdx]!
    const attachedEntries = attachedByRootIndex.get(rootStepIdx) ?? []
    attachedEntries.sort(compareAttachedTurnSteps)
    const turnSteps: EvalStep[] = []
    for (const entry of attachedEntries) {
      turnSteps.push(entry.step)
      if (entry.step.id && !ownerRootIDByStepID.has(entry.step.id)) {
        ownerRootIDByStepID.set(entry.step.id, rootStep.id)
      }
    }
    if (rootStep.id && !ownerRootIDByStepID.has(rootStep.id)) {
      ownerRootIDByStepID.set(rootStep.id, rootStep.id)
    }
    const rootPos = rootNodesRaw.length
    if (rootStep.id && !rootPosByRootID.has(rootStep.id)) {
      rootPosByRootID.set(rootStep.id, rootPos)
    }
    rootNodesRaw.push({ step: rootStep, turnSteps })
  }

  // Resolve containment edges strictly across root turn nodes, remapping any
  // parentStepID that points at an attached tool step to that step's owning turn.
  const childrenByRoot = new Map<number, number[]>()
  const topRoots: number[] = []
  for (let rIdx = 0; rIdx < rootNodesRaw.length; rIdx++) {
    const parentID = rootNodesRaw[rIdx]!.step.parentStepID?.trim() || null
    const ownerParentID = parentID
      ? (ownerRootIDByStepID.get(parentID) ?? null)
      : null
    const parentRootPos =
      ownerParentID !== null ? rootPosByRootID.get(ownerParentID) : undefined
    if (parentRootPos !== undefined && parentRootPos !== rIdx) {
      const existing = childrenByRoot.get(parentRootPos)
      if (existing) existing.push(rIdx)
      else childrenByRoot.set(parentRootPos, [rIdx])
    } else {
      topRoots.push(rIdx)
    }
  }

  const nodes: EvalStepTreeNode[] = []
  const nodeByRootID = new Map<string, EvalStepTreeNode>()
  const visited = new Set<number>()

  function visit(rootPos: number, computedDepth: number) {
    if (visited.has(rootPos)) return
    visited.add(rootPos)
    const rawNode = rootNodesRaw[rootPos]!
    const rawChildren = childrenByRoot.get(rootPos) ?? []
    const activeChildren: number[] = []
    for (const childPos of rawChildren) {
      if (!visited.has(childPos)) activeChildren.push(childPos)
    }
    const treeNode: EvalStepTreeNode = {
      step: rawNode.step,
      turnSteps: rawNode.turnSteps,
      depth: computedDepth,
      childCount: activeChildren.length,
    }
    nodes.push(treeNode)
    if (rawNode.step.id && !nodeByRootID.has(rawNode.step.id)) {
      nodeByRootID.set(rawNode.step.id, treeNode)
    }
    for (const childPos of activeChildren) {
      visit(childPos, computedDepth + 1)
    }
  }

  for (const rootPos of topRoots) {
    visit(rootPos, 0)
  }
  for (let rIdx = 0; rIdx < rootNodesRaw.length; rIdx++) {
    if (!visited.has(rIdx)) visit(rIdx, 0)
  }

  return { nodes, ownerRootIDByStepID, nodeByRootID }
}

/**
 * Groups steps into unified turn nodes using turnStepID and resolves
 * containment depth and direct child counts strictly across root turn nodes.
 */
export function resolveEvalStepTree(
  steps: readonly EvalStep[]
): EvalStepTreeNode[] {
  return groupEvalTurnSteps(steps).nodes
}

/**
 * Filters a pre-order turn tree to currently visible rows, skipping
 * descendants beneath collapsed containment parent turns.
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
      turnSteps: node.turnSteps,
      depth: node.depth,
      childCount: node.childCount,
      subtreeCollapsed,
    })
  }

  return visible
}

export function resolveTurnGroupForStep(
  steps: readonly EvalStep[],
  stepID: string
): EvalTurnGroup | null {
  if (!stepID || steps.length === 0) return null
  const { ownerRootIDByStepID, nodeByRootID } = groupEvalTurnSteps(steps)
  const rootID = ownerRootIDByStepID.get(stepID)
  if (!rootID) return null
  const node = nodeByRootID.get(rootID)
  if (!node) return null
  return { rootStep: node.step, turnSteps: node.turnSteps }
}

export function resolveTargetTurnStep(
  steps: readonly EvalStep[],
  targetIndex: number,
  stepIDOverride?: string,
  preferFailed = false
): EvalStep | null {
  const groupedNodes = resolveEvalStepTree(steps)
  if (groupedNodes.length === 0) return null
  if (stepIDOverride) {
    const overridden = resolveTurnGroupForStep(steps, stepIDOverride)?.rootStep
    if (overridden) return overridden
  }
  let idx = Math.min(Math.max(0, targetIndex), groupedNodes.length - 1)
  if (preferFailed) {
    const node = groupedNodes[idx]
    const nodeFailed =
      node !== undefined &&
      (isEvalStepFailed(node.step) || node.turnSteps.some(isEvalStepFailed))
    if (!nodeFailed) {
      const firstFailedIdx = groupedNodes.findIndex(
        item =>
          isEvalStepFailed(item.step) || item.turnSteps.some(isEvalStepFailed)
      )
      if (firstFailedIdx >= 0) idx = firstFailedIdx
    }
  }
  return groupedNodes[idx]?.step ?? groupedNodes[0]?.step ?? null
}

export function resolveAncestorTurnIDs(
  steps: readonly EvalStep[],
  targetStepID: string
): string[] {
  if (!targetStepID || steps.length === 0) return []
  const { ownerRootIDByStepID, nodeByRootID } = groupEvalTurnSteps(steps)
  const startRootID = ownerRootIDByStepID.get(targetStepID) ?? targetStepID
  const visited = new Set<string>([startRootID])
  const ancestors: string[] = []
  let parentID =
    nodeByRootID.get(startRootID)?.step.parentStepID?.trim() || null
  while (parentID) {
    const parentRootID = ownerRootIDByStepID.get(parentID) ?? null
    if (!parentRootID || visited.has(parentRootID)) break
    visited.add(parentRootID)
    ancestors.push(parentRootID)
    parentID = nodeByRootID.get(parentRootID)?.step.parentStepID?.trim() || null
  }
  return ancestors
}

export function findClosestVisibleStepID(
  steps: readonly EvalStep[],
  targetStepID: string,
  isStepVisible: (stepID: string) => boolean
): string | null {
  if (!targetStepID || steps.length === 0) return null
  const { ownerRootIDByStepID } = groupEvalTurnSteps(steps)
  const ownerRootID = ownerRootIDByStepID.get(targetStepID) ?? null
  if (
    ownerRootID &&
    ownerRootID !== targetStepID &&
    isStepVisible(ownerRootID)
  ) {
    return ownerRootID
  }
  for (const ancestorID of resolveAncestorTurnIDs(steps, targetStepID)) {
    if (isStepVisible(ancestorID)) return ancestorID
  }
  return null
}

export function formatEvalTurnRowLabel(
  step: EvalStep,
  turnSteps: readonly EvalStep[]
): EvalTurnRowLabel {
  if (turnSteps.length === 0) {
    return {
      label: stepDisplayName(step),
      qualifier: '',
      iconKind: step.kind,
    }
  }

  const groups: { readonly name: string; count: number }[] = []
  const indexByName = new Map<string, number>()
  for (const child of turnSteps) {
    const name = stepDisplayName(child)
    const existingIdx = indexByName.get(name)
    if (existingIdx !== undefined) {
      groups[existingIdx]!.count++
    } else {
      indexByName.set(name, groups.length)
      groups.push({ name, count: 1 })
    }
  }

  if (groups.length === 1) {
    const only = groups[0]!
    return {
      label: only.name,
      qualifier: only.count > 1 ? `[${only.count}]` : '',
      iconKind: 'tool',
    }
  }

  const parts: string[] = []
  for (const group of groups) {
    parts.push(group.count > 1 ? `${group.name} [${group.count}]` : group.name)
  }
  return {
    label: parts.join(' · '),
    qualifier: '',
    iconKind: 'tool',
  }
}

export function summarizeEvalTurnMetrics(
  step: EvalStep,
  turnSteps: readonly EvalStep[]
): EvalTurnMetrics {
  const allSteps = [step, ...turnSteps]
  let hasError = false
  let hasToolError = false
  let toolCallCount = 0
  let durationSum = 0n
  let hasDuration = false
  let tokenSum = 0n
  let hasTokens = false
  let costSum = 0
  let hasCost = false
  const costCurrencies = new Set<string>()
  const normalizedCostCurrencies = new Set<string>()
  let traceRef: EvalTraceRef | null = null

  for (const current of allSteps) {
    const failed = isEvalStepFailed(current)
    if (failed) hasError = true
    if (isToolStepKind(current.kind)) {
      toolCallCount++
      if (failed) hasToolError = true
    }
    if (current.duration !== null) {
      durationSum += current.duration
      hasDuration = true
    }
    if (current.totalTokens !== null) {
      tokenSum += current.totalTokens
      hasTokens = true
    }
    if (
      current.cost !== null &&
      current.cost !== undefined &&
      Number.isFinite(current.cost)
    ) {
      costSum += current.cost
      hasCost = true
    }
    const curr = current.costCurrency?.trim()
    if (curr) {
      costCurrencies.add(curr)
      normalizedCostCurrencies.add(curr.toUpperCase())
    }
    if (traceRef === null) {
      traceRef = atomicTraceRef(current)
    }
  }

  const singleCurrency =
    normalizedCostCurrencies.size <= 1 ? ([...costCurrencies][0] ?? null) : null
  const validCost =
    hasCost && normalizedCostCurrencies.size <= 1 && Number.isFinite(costSum)
      ? costSum
      : null

  return {
    hasError,
    hasToolError,
    toolCallCount,
    duration: hasDuration ? durationSum : null,
    totalTokens: hasTokens ? tokenSum : null,
    cost: validCost,
    costCurrency: validCost !== null ? singleCurrency : null,
    traceRef,
  }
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

const MAX_PHASE_CAPSULES = 6

type TurnMaskCode = 'E' | 's' | 'm' | 't' | 'a' | 'o'

type PhaseTurnDescriptor = {
  readonly index: number
  readonly code: TurnMaskCode
  readonly isError: boolean
  readonly isMatchedError: boolean
  readonly node: EvalStepTreeNode | null
}

type MutablePhaseRun = {
  kind: EvalPhaseCapsuleKind
  startIndex: number
  endIndex: number
  errorIndices: number[]
  matchedErrorCount: number
}

function classifyTurnNodeCode(node: EvalStepTreeNode): TurnMaskCode {
  if (isEvalStepFailed(node.step) || node.turnSteps.some(isEvalStepFailed)) {
    return 'E'
  }
  if (node.childCount > 0) return 's'
  if (isModelStepKind(node.step.kind)) {
    let toolCount = 0
    for (const child of node.turnSteps) {
      if (isToolStepKind(child.kind)) toolCount++
    }
    if (toolCount >= 2) return 'm'
    if (toolCount === 1 || node.turnSteps.length > 0) return 't'
    return 'a'
  }
  return 'o'
}

function normalizeMaskChar(ch: string): TurnMaskCode {
  switch (ch) {
    case 'E':
    case 's':
    case 'm':
    case 't':
    case 'a':
    case 'o':
      return ch
    default:
      return 't'
  }
}

function mapApproxOrderToNearestIndex(
  rawOrder: number,
  totalRawSteps: number,
  totalTurns: number,
  candidateTurnIndices: readonly number[]
): number | null {
  if (candidateTurnIndices.length === 0 || totalTurns <= 0) return null
  const denom = Math.max(1, totalRawSteps)
  const approx = Math.max(
    0,
    Math.min(totalTurns - 1, Math.floor((rawOrder / denom) * totalTurns))
  )
  let best = candidateTurnIndices[0]!
  let bestDist = Math.abs(best - approx)
  for (let i = 1; i < candidateTurnIndices.length; i++) {
    const candidate = candidateTurnIndices[i]!
    const dist = Math.abs(candidate - approx)
    if (dist < bestDist) {
      best = candidate
      bestDist = dist
    }
  }
  return best
}

function buildPhaseTurnDescriptors(
  options: BuildPhaseCapsulesOptions
): PhaseTurnDescriptor[] {
  const steps = options.steps ?? []
  const matchedStepIDs = options.matchedStepIDs ?? null

  if (steps.length > 0) {
    const grouped = resolveEvalStepTree(steps)
    const turns: PhaseTurnDescriptor[] = []
    for (let i = 0; i < grouped.length; i++) {
      const node = grouped[i]!
      const code = classifyTurnNodeCode(node)
      const isError = code === 'E'
      let isMatchedError = isError
      if (isError && matchedStepIDs !== null) {
        isMatchedError =
          matchedStepIDs.has(node.step.id) ||
          node.turnSteps.some(child => matchedStepIDs.has(child.id))
      }
      turns.push({
        index: i,
        code,
        isError,
        isMatchedError,
        node,
      })
    }
    if (
      options.hasErrorFallback &&
      turns.length > 0 &&
      !turns.some(t => t.isError)
    ) {
      const lastIdx = turns.length - 1
      const last = turns[lastIdx]!
      turns[lastIdx] = {
        ...last,
        code: 'E',
        isError: true,
        isMatchedError: matchedStepIDs === null,
      }
    }
    return turns
  }

  const rawMask = options.turnMask?.trim() ?? ''
  const unhydratedOrders = options.unhydratedErrorOrders ?? []
  const matchedErrorOrders = options.matchedErrorOrders ?? null

  if (rawMask.length > 0) {
    const targetTotal = Math.max(
      rawMask.length,
      Math.trunc(options.turnCount ?? 0)
    )
    const codes: TurnMaskCode[] = []
    for (let i = 0; i < rawMask.length; i++) {
      codes.push(normalizeMaskChar(rawMask[i]!))
    }
    while (codes.length < targetTotal) {
      codes.push('t')
    }

    const maskErrorIndices: number[] = []
    for (let i = 0; i < codes.length; i++) {
      if (codes[i] === 'E') maskErrorIndices.push(i)
    }

    if (maskErrorIndices.length === 0) {
      for (const rawOrder of unhydratedOrders) {
        if (!Number.isFinite(rawOrder)) continue
        const clamped = Math.max(
          0,
          Math.min(codes.length - 1, Math.trunc(rawOrder))
        )
        codes[clamped] = 'E'
      }
      for (let i = 0; i < codes.length; i++) {
        if (codes[i] === 'E') maskErrorIndices.push(i)
      }
      if (
        maskErrorIndices.length === 0 &&
        options.hasErrorFallback &&
        codes.length > 0
      ) {
        codes[codes.length - 1] = 'E'
        maskErrorIndices.push(codes.length - 1)
      }
    }

    const errorSet = new Set(maskErrorIndices)
    const matchedErrorTurnIndices = new Set<number>()
    if (matchedErrorOrders === null) {
      for (const idx of maskErrorIndices) matchedErrorTurnIndices.add(idx)
    } else if (
      matchedErrorOrders.size > 0 &&
      unhydratedOrders.length > 0 &&
      matchedErrorOrders.size >= unhydratedOrders.length
    ) {
      for (const idx of maskErrorIndices) matchedErrorTurnIndices.add(idx)
    } else if (matchedErrorOrders.size > 0 && maskErrorIndices.length > 0) {
      const canMatchDirect =
        unhydratedOrders.length > 0 &&
        unhydratedOrders.every(order => errorSet.has(Math.trunc(order)))
      if (canMatchDirect) {
        for (const idx of maskErrorIndices) {
          if (matchedErrorOrders.has(idx)) matchedErrorTurnIndices.add(idx)
        }
      } else {
        const rawStepTotal = Math.max(
          codes.length,
          Math.trunc(options.stepCount ?? codes.length)
        )
        for (const matchedOrder of matchedErrorOrders) {
          const mapped = mapApproxOrderToNearestIndex(
            matchedOrder,
            rawStepTotal,
            codes.length,
            maskErrorIndices
          )
          if (mapped !== null) matchedErrorTurnIndices.add(mapped)
        }
      }
    }

    const turns: PhaseTurnDescriptor[] = []
    for (let i = 0; i < codes.length; i++) {
      const code = codes[i]!
      const isError = code === 'E'
      turns.push({
        index: i,
        code,
        isError,
        isMatchedError: isError && matchedErrorTurnIndices.has(i),
        node: null,
      })
    }
    return turns
  }

  const totalTurns = Math.max(
    0,
    Math.trunc(options.turnCount ?? options.stepCount ?? 0)
  )
  if (totalTurns === 0) return []

  const errorOrders = new Set<number>()
  for (const rawOrder of unhydratedOrders) {
    if (!Number.isFinite(rawOrder)) continue
    errorOrders.add(Math.max(0, Math.min(totalTurns - 1, Math.trunc(rawOrder))))
  }
  if (errorOrders.size === 0 && options.hasErrorFallback) {
    errorOrders.add(totalTurns - 1)
  }

  const turns: PhaseTurnDescriptor[] = []
  for (let i = 0; i < totalTurns; i++) {
    const isError = errorOrders.has(i)
    const isMatchedError =
      isError && (matchedErrorOrders === null || matchedErrorOrders.has(i))
    turns.push({
      index: i,
      code: isError ? 'E' : 't',
      isError,
      isMatchedError,
      node: null,
    })
  }
  return turns
}

function classifyInitialRunKind(code: TurnMaskCode): EvalPhaseCapsuleKind {
  return code === 'E' ? 'error' : 'tool'
}

function buildInitialPhaseRuns(
  turns: readonly PhaseTurnDescriptor[]
): MutablePhaseRun[] {
  const runs: MutablePhaseRun[] = []
  for (const turn of turns) {
    const kind = classifyInitialRunKind(turn.code)
    const prev = runs[runs.length - 1]
    if (kind === 'tool' && prev && prev.kind === 'tool') {
      prev.endIndex = turn.index + 1
      continue
    }
    runs.push({
      kind,
      startIndex: turn.index,
      endIndex: turn.index + 1,
      errorIndices: turn.isError ? [turn.index] : [],
      matchedErrorCount: turn.isError && turn.isMatchedError ? 1 : 0,
    })
  }
  return runs
}

function mergePhaseRunSlice(
  left: MutablePhaseRun,
  right: MutablePhaseRun,
  kind: EvalPhaseCapsuleKind
): MutablePhaseRun {
  return {
    kind,
    startIndex: left.startIndex,
    endIndex: right.endIndex,
    errorIndices: [...left.errorIndices, ...right.errorIndices],
    matchedErrorCount: left.matchedErrorCount + right.matchedErrorCount,
  }
}

function coalesceAdjacentToolRuns(runs: MutablePhaseRun[]): boolean {
  let merged = false
  for (let i = 0; i < runs.length - 1; i++) {
    if (runs[i]!.kind === 'tool' && runs[i + 1]!.kind === 'tool') {
      runs.splice(i, 2, mergePhaseRunSlice(runs[i]!, runs[i + 1]!, 'tool'))
      merged = true
      i = Math.max(-1, i - 1)
    }
  }
  return merged
}

function coalescePhaseRunsToLimit(
  runs: MutablePhaseRun[],
  maxCount: number
): void {
  while (runs.length > maxCount) {
    if (coalesceAdjacentToolRuns(runs) && runs.length <= maxCount) break

    // Combine adjacent error slices (shortest span first).
    let bestErrIdx = -1
    let bestErrSpan = Infinity
    for (let i = 0; i < runs.length - 1; i++) {
      if (runs[i]!.kind === 'error' && runs[i + 1]!.kind === 'error') {
        const span = runs[i + 1]!.endIndex - runs[i]!.startIndex
        if (span < bestErrSpan) {
          bestErrSpan = span
          bestErrIdx = i
        }
      }
    }
    if (bestErrIdx >= 0) {
      runs.splice(
        bestErrIdx,
        2,
        mergePhaseRunSlice(runs[bestErrIdx]!, runs[bestErrIdx + 1]!, 'error')
      )
      continue
    }

    // Finally merge the shortest adjacent pair.
    let bestIdx = 0
    let bestSpan = Infinity
    for (let i = 0; i < runs.length - 1; i++) {
      const span = runs[i + 1]!.endIndex - runs[i]!.startIndex
      if (span < bestSpan) {
        bestSpan = span
        bestIdx = i
      }
    }
    const left = runs[bestIdx]!
    const right = runs[bestIdx + 1]!
    const hasErr = left.errorIndices.length > 0 || right.errorIndices.length > 0
    runs.splice(
      bestIdx,
      2,
      mergePhaseRunSlice(left, right, hasErr ? 'error' : 'tool')
    )
  }
}

function truncateTooltipSnippet(raw: string, maxLen = 64): string {
  const cleaned = cleanSingleLine(raw)
  if (cleaned.length <= maxLen) return cleaned
  return `${cleaned.slice(0, maxLen - 1)}…`
}

function formatCapsuleToolSummary(
  turns: readonly PhaseTurnDescriptor[],
  startIndex: number,
  endIndex: number
): string {
  const names: string[] = []
  const counts = new Map<string, number>()

  for (let i = startIndex; i < endIndex; i++) {
    const node = turns[i]?.node
    if (!node) continue
    const toolSteps: EvalStep[] = []
    for (const child of node.turnSteps) {
      if (isToolStepKind(child.kind)) toolSteps.push(child)
    }
    if (toolSteps.length === 0 && node.turnSteps.length > 0) {
      for (const child of node.turnSteps) toolSteps.push(child)
    } else if (toolSteps.length === 0 && isToolStepKind(node.step.kind)) {
      toolSteps.push(node.step)
    }
    for (const st of toolSteps) {
      const name = stepDisplayName(st)
      const prev = counts.get(name)
      if (prev === undefined) {
        names.push(name)
        counts.set(name, 1)
      } else {
        counts.set(name, prev + 1)
      }
    }
  }

  if (names.length === 0) return ''
  const shown = names.slice(0, 3)
  const parts: string[] = []
  for (const name of shown) {
    parts.push(`${counts.get(name)!} ${name}`)
  }
  if (names.length > 3) {
    parts.push(`+${names.length - 3} more`)
  }
  return parts.join(', ')
}

function findPrimaryFailedStep(node: EvalStepTreeNode): EvalStep {
  for (const child of node.turnSteps) {
    if (isToolStepKind(child.kind) && isEvalStepFailed(child)) {
      return child
    }
  }
  for (const child of node.turnSteps) {
    if (isEvalStepFailed(child)) {
      return child
    }
  }
  return node.step
}

function buildPhaseCapsuleTooltip(
  run: MutablePhaseRun,
  turns: readonly PhaseTurnDescriptor[]
): string {
  const sliceLen = run.endIndex - run.startIndex
  const rangePrefix =
    sliceLen === 1
      ? `Turn ${run.startIndex + 1}`
      : `Turns ${run.startIndex + 1} to ${run.endIndex}`

  if (run.kind === 'error') {
    if (sliceLen === 1) {
      const node = turns[run.startIndex]?.node
      if (!node) return `${rangePrefix} · Failed turn`
      const failedStep = findPrimaryFailedStep(node)
      if (!isEvalStepFailed(failedStep)) {
        return `${rangePrefix} · Failed turn`
      }
      const errMsg = failedStep.errorMessage
        ? truncateTooltipSnippet(failedStep.errorMessage)
        : ''
      if (isToolStepKind(failedStep.kind)) {
        const toolName = failedStep.name?.trim() ?? ''
        if (toolName && errMsg) {
          return `${rangePrefix} · Failed ${toolName} (${errMsg})`
        }
        if (toolName) {
          return `${rangePrefix} · Failed tool call (${toolName})`
        }
        if (errMsg) {
          return `${rangePrefix} · Failed tool call (${errMsg})`
        }
        return `${rangePrefix} · Failed tool call`
      }
      const label = stepDisplayName(failedStep)
      return `${rangePrefix} · Failed ${label}${errMsg ? ` (${errMsg})` : ''}`
    }

    const failCount = run.errorIndices.length
    const firstErrIdx = run.errorIndices[0]
    const firstNode =
      firstErrIdx !== undefined ? turns[firstErrIdx]?.node : null
    const firstFailedStep = firstNode ? findPrimaryFailedStep(firstNode) : null
    const errMsg =
      firstFailedStep &&
      isEvalStepFailed(firstFailedStep) &&
      firstFailedStep.errorMessage
        ? truncateTooltipSnippet(firstFailedStep.errorMessage)
        : ''
    return `${rangePrefix} · ${failCount} failed ${failCount === 1 ? 'turn' : 'turns'}${errMsg ? ` (${errMsg})` : ''}`
  }

  const toolSummary = formatCapsuleToolSummary(
    turns,
    run.startIndex,
    run.endIndex
  )
  const noun = sliceLen === 1 ? '1 turn' : `${sliceLen} turns`
  return toolSummary
    ? `${rangePrefix} · ${noun} (${toolSummary})`
    : `${rangePrefix} · ${noun}`
}

type TurnErrorRange = {
  readonly start: number
  readonly end: number
  readonly dimmed: boolean
}

function collectTurnErrorRanges(
  turns: readonly PhaseTurnDescriptor[],
  startIndex: number,
  endIndex: number
): TurnErrorRange[] {
  if (endIndex <= startIndex) return []
  const ranges: TurnErrorRange[] = []
  for (let i = startIndex; i < endIndex; i++) {
    const turn = turns[i]
    if (!turn?.isError) continue
    const matched = turn.isMatchedError
    let j = i + 1
    while (
      j < endIndex &&
      turns[j]?.isError &&
      turns[j]?.isMatchedError === matched
    ) {
      j++
    }
    ranges.push({
      start: i - startIndex,
      end: j - startIndex,
      dimmed: !matched,
    })
    i = j - 1
  }
  return ranges
}

export function resolvePrimaryFailedChildStepID(
  steps: readonly EvalStep[],
  targetTurnStepID: string
): string | null {
  const group = resolveTurnGroupForStep(steps, targetTurnStepID)
  if (!group || group.turnSteps.length === 0) return null
  for (const child of group.turnSteps) {
    if (isToolStepKind(child.kind) && isEvalStepFailed(child)) {
      return child.id
    }
  }
  for (const child of group.turnSteps) {
    if (isEvalStepFailed(child)) {
      return child.id
    }
  }
  return null
}

export function findFirstFailedResultAndTurn(
  results: readonly Pick<
    EvalResult,
    'id' | 'steps' | 'hasError' | 'hasToolError' | 'turnMask'
  >[]
): { readonly resultID: string; readonly turnIndex: number } | null {
  for (const res of results) {
    if (res.steps.length > 0) {
      const nodes = resolveEvalStepTree(res.steps)
      const failedIdx = nodes.findIndex(
        node =>
          isEvalStepFailed(node.step) || node.turnSteps.some(isEvalStepFailed)
      )
      if (failedIdx >= 0) {
        return { resultID: res.id, turnIndex: failedIdx }
      }
      continue
    }
    const mask = res.turnMask?.trim() ?? ''
    if (mask.length > 0) {
      const errIdx = mask.indexOf('E')
      if (errIdx >= 0) {
        return { resultID: res.id, turnIndex: errIdx }
      }
    }
    if (res.hasError || res.hasToolError) {
      return { resultID: res.id, turnIndex: 0 }
    }
  }
  return null
}

function collectTurnErrorTicks(
  turns: readonly PhaseTurnDescriptor[],
  startIndex: number,
  endIndex: number,
  resultID?: string
): StepsErrorTick[] {
  const total = endIndex - startIndex
  if (total <= 0) return []
  const ranges = collectTurnErrorRanges(turns, startIndex, endIndex)
  const ticks: StepsErrorTick[] = []
  for (const range of ranges) {
    const baseTick = {
      offsetPercent: (range.start / total) * 100,
      widthPercent: ((range.end - range.start) / total) * 100,
      dimmed: range.dimmed,
      turnIndex: startIndex + range.start,
    }
    ticks.push(resultID !== undefined ? { ...baseTick, resultID } : baseTick)
  }
  return ticks
}

export function buildPhaseErrorTicks(
  options: BuildPhaseCapsulesOptions
): StepsErrorTick[] {
  const turns = buildPhaseTurnDescriptors(options)
  if (turns.length === 0) return []
  return collectTurnErrorTicks(turns, 0, turns.length, options.resultID)
}

export function buildCombinedErrorTicks(
  parts: readonly CombinedErrorTickPart[]
): StepsErrorTick[] {
  let totalWeight = 0
  for (const part of parts) {
    if (Number.isFinite(part.weight) && part.weight > 0) {
      totalWeight += part.weight
    }
  }
  if (totalWeight <= 0) return []

  const ticks: StepsErrorTick[] = []
  let weightOffset = 0
  for (const part of parts) {
    if (!Number.isFinite(part.weight) || part.weight <= 0) continue
    const turns = buildPhaseTurnDescriptors(part.options)
    const turnTotal = turns.length
    const resultID = part.resultID ?? part.options.resultID
    if (turnTotal > 0) {
      for (const range of collectTurnErrorRanges(turns, 0, turnTotal)) {
        const startWeight =
          weightOffset + (range.start / turnTotal) * part.weight
        const spanWeight = ((range.end - range.start) / turnTotal) * part.weight
        const baseTick = {
          offsetPercent: (startWeight / totalWeight) * 100,
          widthPercent: (spanWeight / totalWeight) * 100,
          dimmed: range.dimmed,
          turnIndex: range.start,
        }
        ticks.push(
          resultID !== undefined ? { ...baseTick, resultID } : baseTick
        )
      }
    }
    weightOffset += part.weight
  }
  return ticks
}

export function buildPhaseCapsules(
  options: BuildPhaseCapsulesOptions
): EvalPhaseCapsule[] {
  const turns = buildPhaseTurnDescriptors(options)
  if (turns.length === 0) return []

  const runs = buildInitialPhaseRuns(turns)
  coalescePhaseRunsToLimit(runs, MAX_PHASE_CAPSULES)

  const selectedIndex = options.selectedIndex ?? null
  const capsules: EvalPhaseCapsule[] = []
  for (let i = 0; i < runs.length; i++) {
    const run = runs[i]!
    const hasError = run.errorIndices.length > 0
    const dimError = hasError && run.matchedErrorCount === 0
    const selected =
      selectedIndex !== null &&
      selectedIndex >= run.startIndex &&
      selectedIndex < run.endIndex
    const turnCount = run.endIndex - run.startIndex
    const hasMixedError = hasError && run.errorIndices.length < turnCount
    const baseCapsule: EvalPhaseCapsule = {
      slotIndex: i,
      kind: run.kind,
      startIndex: run.startIndex,
      endIndex: run.endIndex,
      turnCount,
      errorIndices: run.errorIndices,
      hasError,
      dimError,
      selected,
      tooltip: buildPhaseCapsuleTooltip(run, turns),
    }
    capsules.push(
      hasMixedError
        ? {
            ...baseCapsule,
            errorTicks: collectTurnErrorTicks(
              turns,
              run.startIndex,
              run.endIndex
            ),
          }
        : baseCapsule
    )
  }
  return capsules
}

const STEPS_NICE_MULTIPLIERS = [1, 2, 5] as const
const MAX_STEPS_AXIS_TICKS = 100

export function computeStepsRulerAxis(
  maxSteps: number,
  targetTickCount = 2
): StepsRulerAxis {
  if (!Number.isFinite(maxSteps) || maxSteps <= 0) {
    return {
      layoutDurationNs: 0n,
      unit: '',
      intervalNs: 1n,
      ticks: [],
    }
  }
  const extent = Math.max(1, Math.ceil(maxSteps))
  const count = Math.max(
    1,
    Number.isFinite(targetTickCount) ? Math.floor(targetTickCount) : 2
  )
  const rawInterval = Math.max(extent / count, 1)
  const magnitude = 10 ** Math.floor(Math.log10(rawInterval))
  const candidates = [
    magnitude,
    ...STEPS_NICE_MULTIPLIERS.flatMap(m => [m * magnitude, m * magnitude * 10]),
  ]
  const best = candidates.reduce((acc, cand) =>
    Math.abs(rawInterval - cand) < Math.abs(rawInterval - acc) ? cand : acc
  )
  const interval = Math.max(1, Math.round(best))

  const ticks: StepsRulerTick[] = []
  const extentBig = BigInt(extent)
  for (
    let value = 0;
    value <= extent && ticks.length < MAX_STEPS_AXIS_TICKS;
    value += interval
  ) {
    ticks.push({
      value,
      offsetPercent: Number((BigInt(value) * 10000n) / extentBig) / 100,
      label: value.toLocaleString(),
    })
  }
  return {
    layoutDurationNs: extentBig,
    unit: '',
    intervalNs: BigInt(interval),
    ticks,
  }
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

const ERROR_TICK_HIT_PAD_X = 3
const ERROR_TICK_HIT_PAD_Y = 6

export function resolveClickedErrorTickIndex(
  event: MouseEvent,
  buttonEl: HTMLElement
): number {
  const direct =
    event.target instanceof Element
      ? event.target.closest<HTMLElement>('[data-error-tick-index]')
      : null
  if (direct) {
    return Number.parseInt(direct.dataset.errorTickIndex ?? '', 10)
  }
  if (event.clientX === 0 && event.clientY === 0) {
    return Number.NaN
  }
  let bestIndex = Number.NaN
  let bestDist = Infinity
  for (const el of buttonEl.querySelectorAll<HTMLElement>(
    '[data-error-tick-index]'
  )) {
    const rect = el.getBoundingClientRect()
    if (rect.width <= 0 || rect.height <= 0) continue
    if (
      event.clientY < rect.top - ERROR_TICK_HIT_PAD_Y ||
      event.clientY > rect.bottom + ERROR_TICK_HIT_PAD_Y ||
      event.clientX < rect.left - ERROR_TICK_HIT_PAD_X ||
      event.clientX > rect.right + ERROR_TICK_HIT_PAD_X
    ) {
      continue
    }
    const dist = Math.abs(event.clientX - (rect.left + rect.right) / 2)
    if (dist < bestDist) {
      bestDist = dist
      bestIndex = Number.parseInt(el.dataset.errorTickIndex ?? '', 10)
    }
  }
  return bestIndex
}
