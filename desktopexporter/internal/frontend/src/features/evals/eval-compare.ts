import type { AttributeValue } from '@/types/api-types'
import type {
  EvalCase,
  EvalResult,
  EvalRunDetail,
  EvalStep,
} from '@/types/eval-types'
import type { TreeConnectorMeta } from '@/components/shared/Tree/TreeGutter.svelte'
import type { TableColumnOption } from '@/components/shared/Tables/TableColumnsPicker.svelte'
import { tableValuePreview } from '@/components/shared/Tables/table-value-preview'
import { getSeriesPalette } from '@/themes'
import { GRAPH_SWATCHES } from '@/themes/graph-inks'
import { AUTOMATIC_COLOR_SLOTS } from '@/themes/service-ink-slots'
import {
  linearToOklab,
  srgb8ToLinear,
} from '../../../../../../third_party/madoromi/color'
import { identityColorSlot } from '@/utils/colours/color-slots'
import { graphColorOverrides } from '@/state/graph-color-overrides.svelte'
import { formatDuration } from '@/utils/time'
import {
  EVAL_METRIC_HELP,
  costColumnHeaderLabel,
  evalRunDisplayName,
  evalRunDisplayNames,
  evalRunModelQualifier,
  formatEvalCompactDuration,
  formatEvalCost,
  formatEvalPercent,
  formatEvalScore,
  formatEvalTokens,
  type EvalCurrencyMode,
  type EvalSemanticDot,
  type EvalSortDirection,
} from './eval-format'
import {
  atomicTraceRef,
  buildCombinedErrorTicks,
  collectVisibleEvalStepNodes,
  formatEvalTurnRowLabel,
  resolveTurnRowInputPreview,
  summarizeEvalTurnMetrics,
  type CombinedErrorTickPart,
  type EvalTraceRef,
  type StepsAggregateSegment,
  type VisibleEvalStepNode,
} from './eval-steps'
import {
  extractCaseStoredFacets,
  extractUniformRunFacets,
  groupSelectedStoredFacets,
  matchesLocalAnnotationFilter,
  matchesStoredFacetSelection,
  type EvalStoredFacetPair,
} from './eval-annotations'
import {
  EMPTY_TEXT_CELL,
  buildTreeConnectorMeta,
  buildTrialStepSegments,
  caseDisplayName,
  caseOutcomeDot,
  computeCaseGraderCell,
  computeEvalRunFooterTotals,
  computeResultGraderCell,
  computeResultGraderCellWithDot,
  decodeEvalKeySegment,
  extractCaseMetadataMap,
  graderHasPassRule,
  isFiniteEvalNumber,
  resultHasStepError,
  computeCasePassPowKCell,
  resultOutcomeDot,
  resultTurnCount,
  sortEvalCaseResults,
  sumCaseCost,
  sumCaseDuration,
  sumCaseTokens,
  type EvalGraderCell,
  type EvalTextCell,
  type EvalTreeColumnDef,
} from './eval-tree'
import {
  areAttributeValuesEqual,
  formatJsonObject,
  formatTokenBreakdown,
  isPresentAttributeValue,
  serializeCaseJSON,
  serializeNullableString,
  serializeOptionalAttribute,
  sumBigIntField,
  sumCaseCostWithCurrency,
  type EvalDetailSelection,
} from './Detail/eval-details'

export const EVAL_FAMILY_COLOR_SCOPE = 'eval-families'
export const EVAL_FALLBACK_RUN_COLOR_SCOPE = 'eval-runs'

const CANONICAL_FAMILY_TARGETS: readonly (readonly [string, string])[] = [
  ['claude', '#d97757'],
  ['qwen', '#7c3aed'],
  ['gpt', '#10a37f'],
  ['gemini', '#4285f4'],
  ['deepseek', '#0284c7'],
  ['llama', '#1d4ed8'],
  ['mistral', '#f97316'],
  ['gemma', '#38bdf8'],
  ['codex', '#0d9488'],
  ['minimax', '#ec4899'],
  ['kimi', '#06b6d4'],
  ['glm', '#6366f1'],
  ['nova', '#f59e0b'],
  ['command', '#fb7185'],
  ['phi', '#0ea5e9'],
  ['o3', '#2dd4bf'],
  ['o4', '#0f766e'],
  ['o1', '#14b8a6'],
]

const CANONICAL_FAMILY_TARGET_MAP = new Map<string, string>(
  CANONICAL_FAMILY_TARGETS
)

function hexToOklab(hex: string): readonly [number, number, number] {
  const r = Number.parseInt(hex.slice(1, 3), 16)
  const g = Number.parseInt(hex.slice(3, 5), 16)
  const b = Number.parseInt(hex.slice(5, 7), 16)
  return linearToOklab(srgb8ToLinear(r), srgb8ToLinear(g), srgb8ToLinear(b))
}

function findClosestSlot(
  targetLab: readonly [number, number, number],
  claimedSlots: ReadonlySet<number>,
  claimedInks: ReadonlySet<string> | null
): number | null {
  let bestSlot: number | null = null
  let bestDist = Infinity
  for (const slot of AUTOMATIC_COLOR_SLOTS) {
    if (claimedSlots.has(slot)) continue
    const swatch = GRAPH_SWATCHES[slot]
    if (!swatch) continue
    if (claimedInks && claimedInks.has(swatch.ink)) continue
    const lab = hexToOklab(swatch.color)
    const d =
      (lab[0] - targetLab[0]) ** 2 +
      (lab[1] - targetLab[1]) ** 2 +
      (lab[2] - targetLab[2]) ** 2
    if (d < bestDist) {
      bestDist = d
      bestSlot = slot
    }
  }
  return bestSlot
}

function buildCanonicalFamilySlots() {
  const slots = new Map<string, number>()
  const reserved = new Set<number>()
  const claimedInks = new Set<string>()
  for (const [familyKey, targetHex] of CANONICAL_FAMILY_TARGETS) {
    const targetLab = hexToOklab(targetHex)
    // Prefer an unclaimed ink so canonical families stay distinct, then any unclaimed slot.
    const bestSlot =
      findClosestSlot(targetLab, reserved, claimedInks) ??
      findClosestSlot(targetLab, reserved, null)
    if (bestSlot === null) continue
    slots.set(familyKey, bestSlot)
    reserved.add(bestSlot)
    const swatch = GRAPH_SWATCHES[bestSlot]
    if (swatch) claimedInks.add(swatch.ink)
  }
  return { slots, reserved }
}

const CANONICAL_FAMILY_PALETTE = buildCanonicalFamilySlots()

export function evalCanonicalFamilySlot(family: string): number | null {
  return CANONICAL_FAMILY_PALETTE.slots.get(family.trim().toLowerCase()) ?? null
}

export function nonErrorRunPalette(theme: string = ''): readonly string[] {
  const palette = getSeriesPalette(theme)
  return AUTOMATIC_COLOR_SLOTS.map(slot => palette[slot]!)
}

const KNOWN_MODEL_FAMILIES: readonly {
  readonly label: string
  readonly match: RegExp
}[] = [
  {
    label: 'Claude',
    match: /(?:^|[-_/.:])(?:claude|sonnet|opus|haiku)(?:$|[-_/.:\d])/i,
  },
  {
    label: 'GPT',
    match: /(?:^|[-_/.:])(?:gpt|chatgpt)(?:$|[-_/.:\d])/i,
  },
  {
    label: 'Gemini',
    match: /(?:^|[-_/.:])gemini(?:$|[-_/.:\d])/i,
  },
  {
    label: 'Gemma',
    match: /(?:^|[-_/.:])gemma(?:$|[-_/.:\d])/i,
  },
  {
    label: 'DeepSeek',
    match: /(?:^|[-_/.:])deepseek(?:$|[-_/.:\d])/i,
  },
  {
    label: 'Qwen',
    match: /(?:^|[-_/.:])(?:qwen|qwq|qvq)(?:$|[-_/.:\d])/i,
  },
  {
    label: 'MiniMax',
    match: /(?:^|[-_/.:])minimax(?:$|[-_/.:\d])/i,
  },
  {
    label: 'GLM',
    match: /(?:^|[-_/.:])(?:chatglm|glm)(?:$|[-_/.:\d])/i,
  },
  {
    label: 'Llama',
    match: /(?:^|[-_/.:])(?:codellama|llama)(?:$|[-_/.:\d])/i,
  },
  {
    label: 'Mistral',
    match:
      /(?:^|[-_/.:])(?:mistral|mixtral|codestral|devstral|magistral|pixtral|ministral)(?:$|[-_/.:\d])/i,
  },
  {
    label: 'Kimi',
    match: /(?:^|[-_/.:])(?:kimi|moonshot)(?:$|[-_/.:\d])/i,
  },
  {
    label: 'Grok',
    match: /(?:^|[-_/.:])grok(?:$|[-_/.:\d])/i,
  },
  {
    label: 'Codex',
    match: /(?:^|[-_/.:])codex(?:$|[-_/.:\d])/i,
  },
  {
    label: 'Nova',
    match: /(?:^|[-_/.:])nova(?:$|[-_/.:\d])/i,
  },
  {
    label: 'Command',
    match: /(?:^|[-_/.:])command(?:$|[-_/.:\d])/i,
  },
  {
    label: 'Phi',
    match: /(?:^|[-_/.:])phi(?:$|[-_/.:\d])/i,
  },
]

const HOSTING_PREFIXES = new Set([
  'openrouter',
  'bedrock',
  'vertex',
  'vertex_ai',
  'azure',
  'azure_ai',
  'together',
  'together_ai',
  'fireworks',
  'fireworks_ai',
  'groq',
  'huggingface',
  'hf',
  'ollama',
  'vllm',
  'litellm',
  'baseten',
  'replicate',
  'aws',
])

const KNOWN_PROVIDERS = new Set([
  'anthropic',
  'openai',
  'google',
  'google-genai',
  'deepseek',
  'qwen',
  'alibaba',
  'minimax',
  'minimaxai',
  'zai',
  'zhipu',
  'meta',
  'meta-llama',
  'mistralai',
  'mistral',
  'moonshot',
  'moonshotai',
  'xai',
  'x-ai',
  'cohere',
  'amazon',
  'microsoft',
  'nvidia',
])

const TRAILING_MODEL_SUFFIX =
  /(?:[-_.:](?:\d{8}|\d{4}-\d{2}-\d{2}|v\d+(?:\.\d+)*|\d+(?:\.\d+)?[bm]|fp8|fp16|bf16|int4|int8|gguf|q\d\w*|instruct|chat|it|preview|latest|exp|experimental|base|turbo|mini|nano|micro|lite|pro|max|ultra|flash|thinking|reasoning|alpha|beta|rc\d*))+$/i

function cleanUnknownModelSegment(raw: string): string {
  const withoutTag = raw.replace(/[:@].*$/, '').trim()
  const withoutRegion = withoutTag.replace(/^(?:us|eu|ap|global)\./i, '')
  const stripped = withoutRegion.replace(TRAILING_MODEL_SUFFIX, '').trim()
  return stripped || withoutRegion || withoutTag
}

/** Extracts a concise model family label for grouping and palette identity. */
export function resolveEvalModelFamily(
  model: string | null | undefined
): string | null {
  if (!model) return null
  const trimmed = model.trim()
  if (!trimmed) return null

  const normalized = trimmed.replace(/[:@].*$/, '').trim() || trimmed
  for (const family of KNOWN_MODEL_FAMILIES) {
    if (family.match.test(normalized)) {
      return family.label
    }
  }

  const segments = normalized
    .split('/')
    .map(part => part.trim())
    .filter(Boolean)
  while (
    segments.length > 1 &&
    HOSTING_PREFIXES.has(segments[0]!.toLowerCase())
  ) {
    segments.shift()
  }
  while (
    segments.length > 1 &&
    KNOWN_PROVIDERS.has(segments[0]!.toLowerCase())
  ) {
    segments.shift()
  }

  const tail = segments[segments.length - 1] ?? normalized
  const openaiReasoningMatch = /^(?:openai\.)?(o[134])(?:$|[-_.:\d])/i.exec(
    tail.replace(/^(?:us|eu|ap|global)\./i, '')
  )
  if (openaiReasoningMatch) {
    return openaiReasoningMatch[1]!.toLowerCase()
  }

  if (segments.length >= 2) {
    const provider = cleanUnknownModelSegment(segments[0]!)
    const modelStem = cleanUnknownModelSegment(tail)
    if (
      provider &&
      modelStem &&
      provider.toLowerCase() !== modelStem.toLowerCase()
    ) {
      return `${provider}/${modelStem}`
    }
    return modelStem || provider || trimmed
  }

  const cleaned = cleanUnknownModelSegment(tail)
  return cleaned || trimmed
}

export function evalFamilyColorIdentity(family: string): string {
  return `family:${family.toLowerCase()}`
}

/** Computes a stable palette hash key grouping runs by model family when known. */
export function evalRunColorIdentity(
  runID: string,
  model?: string | null
): string {
  const family = resolveEvalModelFamily(model)
  return family !== null ? evalFamilyColorIdentity(family) : runID
}

export function evalFamilyColor(family: string, theme: string = ''): string {
  const identity = evalFamilyColorIdentity(family)
  const override = graphColorOverrides.get(
    EVAL_FAMILY_COLOR_SCOPE,
    identity
  )?.color
  if (override) return override
  const canonicalSlot = evalCanonicalFamilySlot(family)
  const slot =
    canonicalSlot ??
    identityColorSlot(
      identity,
      EVAL_FAMILY_COLOR_SCOPE,
      undefined,
      CANONICAL_FAMILY_PALETTE.reserved
    )
  return getSeriesPalette(theme)[slot]!
}

export function evalRunIdentityColor(
  runID: string,
  runName: string | null | undefined,
  theme: string = ''
): string {
  const trimmed = runName?.trim() ?? ''
  const key = trimmed || runID
  const slot = identityColorSlot(key, EVAL_FALLBACK_RUN_COLOR_SCOPE)
  const automatic = getSeriesPalette(theme)[slot]!
  return (
    graphColorOverrides.get(EVAL_FALLBACK_RUN_COLOR_SCOPE, key)?.color ??
    automatic
  )
}

export function defaultEvalRunColor(
  runID: string,
  theme: string = '',
  model?: string | null
): string {
  const override = graphColorOverrides.get(
    EVAL_FALLBACK_RUN_COLOR_SCOPE,
    runID
  )?.color
  if (override) return override
  const family = resolveEvalModelFamily(model)
  const canonicalSlot = family !== null ? evalCanonicalFamilySlot(family) : null
  if (canonicalSlot !== null) {
    return getSeriesPalette(theme)[canonicalSlot]!
  }
  return evalRunIdentityColor(runID, null, theme)
}

export type EvalColorTarget = {
  readonly scope: typeof EVAL_FALLBACK_RUN_COLOR_SCOPE
  readonly identity: string
  readonly label: string
}

export function resolveEvalColorTarget(options: {
  readonly runID: string
  readonly model?: string | null
  readonly fallbackIdentityName?: string | null
  readonly displayName: string
}): EvalColorTarget {
  return {
    scope: EVAL_FALLBACK_RUN_COLOR_SCOPE,
    identity: options.runID,
    label: `Colour for ${options.displayName}`,
  }
}

export function resolveUniqueEvalRunFallbackNames(
  runIDs: readonly string[],
  namesByRunID?: ReadonlyMap<string, string | null>
): Map<string, string | null> {
  const nameCounts = new Map<string, number>()

  if (namesByRunID) {
    for (const runID of runIDs) {
      const trimmed = namesByRunID.get(runID)?.trim() ?? ''
      if (trimmed) {
        nameCounts.set(trimmed, (nameCounts.get(trimmed) ?? 0) + 1)
      }
    }
  }

  const resolved = new Map<string, string | null>()
  for (const runID of runIDs) {
    const trimmed = namesByRunID?.get(runID)?.trim() ?? ''
    resolved.set(
      runID,
      trimmed && nameCounts.get(trimmed) === 1 ? trimmed : null
    )
  }

  return resolved
}

export function assignEvalRunColors(
  runIDs: readonly string[],
  theme: string = '',
  modelsByRunID?: ReadonlyMap<string, string | null>,
  _namesByRunID?: ReadonlyMap<string, string | null>
): Map<string, string> {
  const palette = getSeriesPalette(theme)
  const colors = new Map<string, string>()
  const claimedSlots = new Set<number>()
  const claimedInks = new Set<string>()
  const swatchSlotByHex = new Map<string, number>()
  for (const slot of AUTOMATIC_COLOR_SLOTS) {
    const swatch = GRAPH_SWATCHES[slot]
    if (swatch) swatchSlotByHex.set(swatch.color.toLowerCase(), slot)
  }

  // Respect explicit per-run overrides first and reserve matching palette slots.
  for (const runID of runIDs) {
    const override = graphColorOverrides.get(
      EVAL_FALLBACK_RUN_COLOR_SCOPE,
      runID
    )?.color
    if (!override) continue
    colors.set(runID, override)
    const matchedSlot = swatchSlotByHex.get(override.toLowerCase())
    if (matchedSlot !== undefined) {
      claimedSlots.add(matchedSlot)
      const swatch = GRAPH_SWATCHES[matchedSlot]
      if (swatch) claimedInks.add(swatch.ink)
    }
  }

  // First pass: give the first run of each canonical family (in runIDs order)
  // its closest unused swatch without shifting sibling runs when an override is set.
  const seenCanonicalFamilies = new Set<string>()
  const canonicalFirstRunIDs = new Set<string>()
  for (const runID of runIDs) {
    const family = resolveEvalModelFamily(modelsByRunID?.get(runID))
    if (family === null) continue
    const familyKey = family.toLowerCase()
    const targetHex = CANONICAL_FAMILY_TARGET_MAP.get(familyKey)
    if (!targetHex || seenCanonicalFamilies.has(familyKey)) continue
    seenCanonicalFamilies.add(familyKey)
    canonicalFirstRunIDs.add(runID)
    if (colors.has(runID)) continue
    const defaultCanonicalSlot = evalCanonicalFamilySlot(familyKey)
    const slot =
      defaultCanonicalSlot !== null && !claimedSlots.has(defaultCanonicalSlot)
        ? defaultCanonicalSlot
        : (findClosestSlot(hexToOklab(targetHex), claimedSlots, claimedInks) ??
          findClosestSlot(hexToOklab(targetHex), claimedSlots, null))
    if (slot === null) continue
    claimedSlots.add(slot)
    const swatch = GRAPH_SWATCHES[slot]
    if (swatch) claimedInks.add(swatch.ink)
    colors.set(runID, palette[slot]!)
  }

  // Second pass: assign remaining runs distinct unused swatches in palette order,
  // still consuming the slot for overridden runs so neighbours never shift colour.
  let paletteIndex = 0
  let wrapIndex = 0
  for (const runID of runIDs) {
    if (canonicalFirstRunIDs.has(runID)) continue
    let chosenSlot: number | null = null
    while (paletteIndex < AUTOMATIC_COLOR_SLOTS.length) {
      const candidate = AUTOMATIC_COLOR_SLOTS[paletteIndex]!
      paletteIndex += 1
      if (!claimedSlots.has(candidate)) {
        chosenSlot = candidate
        break
      }
    }
    if (chosenSlot === null) {
      chosenSlot =
        AUTOMATIC_COLOR_SLOTS[wrapIndex % AUTOMATIC_COLOR_SLOTS.length]!
      wrapIndex += 1
    }
    if (colors.has(runID)) continue
    claimedSlots.add(chosenSlot)
    colors.set(runID, palette[chosenSlot]!)
  }

  return colors
}

export type EvalDeltaTone = 'pos' | 'neg' | 'flat'

export type EvalDeltaBadge = {
  readonly text: string
  readonly tone: EvalDeltaTone
}

export type EvalCompareStepItem = {
  readonly id: string
  readonly resultID: string
  readonly step: EvalStep
  readonly name: string
  readonly kind: string
  readonly durationText: string
  readonly hasError: boolean
  readonly errorMessage: string | null
  readonly repeatLabel: string | null
}

export type EvalCompareOutputItem = {
  readonly id: string
  readonly qualifier: string | null
  readonly value: AttributeValue
}

export type EvalCompareTraceRef = {
  readonly resultID: string
  readonly qualifier: string | null
  readonly traceId: string
  readonly spanId: string | null
}

export type EvalCompareCaseEntry = {
  readonly runID: string
  readonly evalCase: EvalCase
  readonly outcome: EvalSemanticDot
  readonly primaryCell: EvalGraderCell
  readonly primaryDelta: EvalDeltaBadge | null
  readonly graderCells: Map<string, EvalGraderCell>
  readonly graderExplanations: Map<string, string | null>
  readonly graderTraceRefs: Map<string, EvalTraceRef | null>
  readonly graderDeltas: Map<string, EvalDeltaBadge | null>
  readonly errorMessages: readonly string[]
  readonly outputs: readonly EvalCompareOutputItem[]
  readonly stepCount: number
  readonly steps: readonly EvalCompareStepItem[]
  readonly stepErrorCount: number
  readonly duration: bigint | null
  readonly durationText: string
  readonly toolCallCount: number
  readonly hasToolError: boolean
  readonly totalTokens: bigint | null
  readonly inputTokens: bigint | null
  readonly outputTokens: bigint | null
  readonly totalTokensText: string | null
  readonly cost: number | null
  readonly costCurrency: string | null
  readonly costText: string | null
  readonly traceRefs: readonly EvalCompareTraceRef[]
  readonly traceId: string | null
  readonly spanId: string | null
}

export type EvalCompareRow = {
  readonly caseID: string
  readonly compareKey: string
  readonly name: string
  readonly sourceCaseID: string | null
  readonly ordinal: number
  readonly input: AttributeValue | null
  readonly target: AttributeValue | null
  readonly metadata: AttributeValue | null
  readonly entriesByRunID: Map<string, EvalCompareCaseEntry>
  readonly localTags: readonly string[]
  readonly localNote: string | null
  readonly hasRegression: boolean
  readonly regressedRunIDs: readonly string[]
  readonly evaluatedRuns: number
  readonly passedAllRuns: number
  readonly passPowK: number | null
  readonly passAt1: number | null
}

export type EvalCompareColumnGroup = EvalTreeColumnDef['group'] | 'cross-run'

export type EvalCompareColumnKind =
  EvalTreeColumnDef['kind'] | 'passPowK' | 'passAt1'

export type EvalCompareColumnDef = Omit<EvalTreeColumnDef, 'kind' | 'group'> & {
  readonly kind: EvalCompareColumnKind
  readonly group: EvalCompareColumnGroup
  readonly helpText?: string
}

export type EvalCompareRunTotals = {
  readonly runID: string
  readonly primaryCell: EvalGraderCell
  readonly primaryDelta: EvalDeltaBadge | null
  readonly durationText: string
  readonly toolsCell: EvalTextCell
  readonly tokensText: string
  readonly costText: string
}

export type EvalCompareModel = {
  readonly baseRun: EvalRunDetail
  readonly targetRuns: readonly EvalRunDetail[]
  readonly runs: readonly EvalRunDetail[]
  readonly graders: readonly string[]
  readonly primaryGraderName: string | null
  readonly currencyMode: EvalCurrencyMode
  readonly passRuleByRunID: ReadonlyMap<string, ReadonlyMap<string, boolean>>
  readonly rows: readonly EvalCompareRow[]
  readonly regressedCaseIDs: readonly string[]
  readonly totalsByRunID: Map<string, EvalCompareRunTotals>
  readonly totalCases: number
}

export type EvalCompareSort = {
  readonly key: string
  readonly direction: EvalSortDirection
}

export type EvalCompareCaseStatus = 'regressed' | 'improved' | 'unchanged'

export type EvalCompareCaseGraderCell = EvalGraderCell & {
  readonly status: EvalCompareCaseStatus
  readonly deltaValue: number | null
}

export type EvalCompareTreeRowKind = 'case' | 'run' | 'repeat' | 'step'

export type EvalCompareStepsBar = {
  readonly stepCount: number
  readonly totalSteps?: number
  readonly maxSteps: number
  readonly rulerMax?: number
  readonly segments?: readonly StepsAggregateSegment[]
  readonly steps: readonly EvalStep[]
  readonly turnCount?: number
  readonly turnMask?: string
  readonly caseID: string
  readonly evalCaseID: string
  readonly resultID: string | null
  readonly runID: string
  readonly hasError?: boolean
}

export type EvalCompareOutcomeCategory =
  'regressed' | 'improved' | 'all_failed' | 'all_passed'

export type EvalCompareOutcomeCounts = {
  readonly regressed: number
  readonly improved: number
  readonly all_failed: number
  readonly all_passed: number
}

export type EvalCompareGraderTone = 'default' | 'fail' | 'improved'

export type EvalCompareTreeRow = {
  readonly id: string
  readonly kind: EvalCompareTreeRowKind
  readonly caseID: string
  readonly runID: string | null
  readonly resultID: string | null
  readonly stepID: string | null
  readonly tooltip: string | null
  readonly qualifier: string
  readonly qualifierTone: 'default' | 'error'
  readonly depth: number
  readonly label: string
  readonly modelLabel: string | null
  readonly isBase: boolean
  readonly stepKind: string | null
  readonly inputPreview?: string | null
  readonly dot: EvalSemanticDot
  readonly customDotColor?: string
  readonly localTags?: readonly string[]
  readonly hasError: boolean
  readonly toggleKey: string | null
  readonly subtreeCollapsed: boolean
  readonly tree: TreeConnectorMeta
  readonly graderCells: ReadonlyMap<string, EvalGraderCell>
  readonly graderTones?: ReadonlyMap<string, EvalCompareGraderTone>
  readonly metaCells: ReadonlyMap<string, EvalTextCell>
  readonly stepsCell: EvalTextCell
  readonly stepsBar: EvalCompareStepsBar | null
  readonly traceRef: EvalTraceRef | null
  readonly durationCell: EvalTextCell
  readonly toolsCell: EvalTextCell
  readonly tokensCell: EvalTextCell
  readonly costCell: EvalTextCell
  readonly passPowKCell: EvalGraderCell
  readonly passAt1Cell: EvalGraderCell
}

export type EvalCompareFooterTotals = {
  readonly caseCount: number
  readonly graderCells: ReadonlyMap<string, EvalGraderCell>
  readonly passPowKText: string
  readonly passAt1Text: string
  readonly durationText: string
  readonly toolsText: string
  readonly tokensText: string
  readonly costText: string
}

export type EvalCompareSelectionResolution =
  | {
      readonly kind: 'compare'
      readonly row: EvalCompareRow
    }
  | { readonly kind: 'detail'; readonly selection: EvalDetailSelection }

const EMPTY_COMPARE_GRADER_CELL: EvalCompareCaseGraderCell = {
  dot: 'none',
  valueText: '',
  qualifier: '',
  sortRank: null,
  sortScore: null,
  status: 'unchanged',
  deltaValue: null,
}

export function formatScoreDelta(
  baseScore: number | null,
  targetScore: number | null
): EvalDeltaBadge | null {
  if (
    baseScore === null ||
    targetScore === null ||
    !Number.isFinite(baseScore) ||
    !Number.isFinite(targetScore)
  ) {
    return null
  }
  const diff = targetScore - baseScore
  if (Math.abs(diff) < 0.005) {
    return { text: '0.00', tone: 'flat' }
  }
  if (diff > 0) {
    return { text: `+${formatEvalScore(diff)}`, tone: 'pos' }
  }
  return { text: `-${formatEvalScore(Math.abs(diff))}`, tone: 'neg' }
}

export function formatDurationDelta(
  baseNs: bigint | null,
  targetNs: bigint | null
): EvalDeltaBadge | null {
  if (baseNs === null || targetNs === null) return null
  const diff = targetNs - baseNs
  if (diff === 0n) return { text: '0 ms', tone: 'flat' }
  const absText = formatEvalCompactDuration(diff < 0n ? -diff : diff)
  return diff > 0n
    ? { text: `+${absText}`, tone: 'neg' }
    : { text: `-${absText}`, tone: 'pos' }
}

export function formatCountDelta(
  baseCount: number | null,
  targetCount: number | null
): EvalDeltaBadge | null {
  if (
    baseCount === null ||
    targetCount === null ||
    !Number.isFinite(baseCount) ||
    !Number.isFinite(targetCount)
  ) {
    return null
  }
  const diff = targetCount - baseCount
  if (diff === 0) return { text: '0', tone: 'flat' }
  return diff > 0
    ? { text: `+${diff}`, tone: 'neg' }
    : { text: `-${Math.abs(diff)}`, tone: 'pos' }
}

export function formatTokenDelta(
  baseTokens: bigint | null,
  targetTokens: bigint | null
): EvalDeltaBadge | null {
  if (baseTokens === null || targetTokens === null) return null
  const diff = targetTokens - baseTokens
  if (diff === 0n) return { text: '0', tone: 'flat' }
  const absText = formatEvalTokens(diff < 0n ? -diff : diff)
  return diff > 0n
    ? { text: `+${absText}`, tone: 'neg' }
    : { text: `-${absText}`, tone: 'pos' }
}

export function formatCostDelta(
  baseCost: number | null,
  baseCurrency: string | null,
  targetCost: number | null,
  targetCurrency: string | null,
  currencyMode: EvalCurrencyMode
): EvalDeltaBadge | null {
  if (
    baseCost === null ||
    targetCost === null ||
    !Number.isFinite(baseCost) ||
    !Number.isFinite(targetCost)
  ) {
    return null
  }
  const bCurr = baseCurrency?.trim().toUpperCase() || null
  const tCurr = targetCurrency?.trim().toUpperCase() || null
  if (bCurr && tCurr && bCurr !== tCurr) return null

  const diff = targetCost - baseCost
  const effectiveCurrency = targetCurrency ?? baseCurrency
  if (Math.abs(diff) < 1e-9) {
    return {
      text: formatEvalCost(0, effectiveCurrency, currencyMode),
      tone: 'flat',
    }
  }
  const absText = formatEvalCost(
    Math.abs(diff),
    effectiveCurrency,
    currencyMode
  )
  return diff > 0
    ? { text: `+${absText}`, tone: 'neg' }
    : { text: `-${absText}`, tone: 'pos' }
}

export function resolveCompareCurrencyMode(
  runs: readonly EvalRunDetail[]
): EvalCurrencyMode {
  const seen = new Set<string>()
  const add = (raw: string | null) => {
    const trimmed = raw?.trim()
    if (trimmed) seen.add(trimmed)
  }
  for (const run of runs) {
    add(run.costCurrency)
    for (const tc of run.cases) {
      for (const res of tc.results) {
        add(res.costCurrency)
        for (const st of res.steps) {
          add(st.costCurrency)
        }
      }
    }
  }
  if (seen.size === 0) return { kind: 'none' }
  if (seen.size === 1) {
    const [currency] = seen
    return { kind: 'single', currency }
  }
  return { kind: 'mixed' }
}

function collectOrderedGraders(runs: readonly EvalRunDetail[]): string[] {
  const ordered: string[] = []
  const seen = new Set<string>()
  const add = (name: string) => {
    if (!seen.has(name)) {
      seen.add(name)
      ordered.push(name)
    }
  }
  for (const run of runs) {
    for (const name of run.graders) add(name)
    for (const tc of run.cases) {
      for (const res of tc.results) {
        for (const grade of res.grades) add(grade.name)
      }
    }
  }
  return ordered
}

function extractGraderExplanation(
  tc: EvalCase,
  graderName: string
): string | null {
  if (tc.results.length === 0) return null
  if (tc.results.length === 1) {
    return (
      tc.results[0].grades
        .find(g => g.name === graderName)
        ?.explanation?.trim() || null
    )
  }
  const lines: string[] = []
  for (let idx = 0; idx < tc.results.length; idx++) {
    const res = tc.results[idx]
    const text = res.grades
      .find(g => g.name === graderName)
      ?.explanation?.trim()
    if (text) lines.push(`Trial ${(res.repeatIndex ?? idx) + 1}: ${text}`)
  }
  return lines.length > 0 ? lines.join('\n') : null
}

function extractGraderTraceRef(
  tc: EvalCase,
  graderName: string
): EvalTraceRef | null {
  const unique = new Map<string, EvalTraceRef>()
  for (const res of tc.results) {
    const grade = res.grades.find(g => g.name === graderName)
    const ref = atomicTraceRef(grade)
    if (ref) {
      unique.set(`${ref.traceId}\0${ref.spanId ?? ''}`, ref)
    }
  }
  return unique.size === 1 ? ([...unique.values()][0] ?? null) : null
}

function collectCaseOutputs(tc: EvalCase): EvalCompareOutputItem[] {
  if (tc.results.length === 1) {
    const only = tc.results[0]
    return isPresentAttributeValue(only.output)
      ? [{ id: only.id, qualifier: null, value: only.output }]
      : []
  }
  const out: EvalCompareOutputItem[] = []
  for (let idx = 0; idx < tc.results.length; idx++) {
    const res = tc.results[idx]
    if (isPresentAttributeValue(res.output)) {
      out.push({
        id: res.id,
        qualifier: `Trial ${(res.repeatIndex ?? idx) + 1}`,
        value: res.output,
      })
    }
  }
  return out
}

function collectCaseErrors(tc: EvalCase): string[] {
  const out: string[] = []
  const single = tc.results.length === 1
  for (let idx = 0; idx < tc.results.length; idx++) {
    const res = tc.results[idx]
    const msg = res.errorMessage?.trim()
    if (msg) {
      out.push(single ? msg : `Trial ${(res.repeatIndex ?? idx) + 1}: ${msg}`)
    }
  }
  return out
}

function collectCaseSteps(tc: EvalCase) {
  const steps: EvalCompareStepItem[] = []
  let errorCount = 0
  const hasRepeats = tc.results.length > 1
  for (let rIdx = 0; rIdx < tc.results.length; rIdx++) {
    const res = tc.results[rIdx]
    const repeatLabel = hasRepeats
      ? `Trial ${(res.repeatIndex ?? rIdx) + 1}`
      : null
    for (const st of res.steps) {
      const rawKind = st.kind?.trim() ?? ''
      const rawName = st.name?.trim() ?? ''
      const name = rawName || rawKind || 'step'
      const kind = rawName && rawKind ? rawKind : ''
      const errorMessage = st.errorMessage?.trim() || null
      if (st.hasError) errorCount++
      steps.push({
        id: `${res.id}:${st.id}`,
        resultID: res.id,
        step: st,
        name,
        kind,
        durationText: st.duration !== null ? formatDuration(st.duration) : '',
        hasError: st.hasError,
        errorMessage,
        repeatLabel,
      })
    }
  }
  return { steps, errorCount }
}

function collectCaseTraceRefs(
  results: readonly EvalResult[]
): EvalCompareTraceRef[] {
  const out: EvalCompareTraceRef[] = []
  const hasRepeats = results.length > 1
  for (let idx = 0; idx < results.length; idx++) {
    const res = results[idx]!
    const ref = atomicTraceRef(res)
    if (!ref) continue
    out.push({
      resultID: res.id,
      qualifier: hasRepeats ? `Trial ${(res.repeatIndex ?? idx) + 1}` : null,
      traceId: ref.traceId,
      spanId: ref.spanId,
    })
  }
  return out
}

export function compareCaseRowID(caseID: string): string {
  return `case:${encodeURIComponent(caseID)}`
}

export function compareRunRowID(caseID: string, runID: string): string {
  return `run:${encodeURIComponent(caseID)}:${encodeURIComponent(runID)}`
}

export function compareRepeatRowID(
  caseID: string,
  runID: string,
  resultID: string
): string {
  return `${compareRunRowID(caseID, runID)}:res:${encodeURIComponent(resultID)}`
}

export function compareStepRowID(
  caseID: string,
  runID: string,
  resultID: string,
  stepID: string
): string {
  return `${compareRepeatRowID(caseID, runID, resultID)}:step:${encodeURIComponent(stepID)}`
}

export function numericCellScore(cell: EvalGraderCell): number | null {
  if (cell.valueText !== '' && isFiniteEvalNumber(cell.sortScore)) {
    return cell.sortScore
  }
  if (cell.dot === 'pass') return 1
  if (cell.dot === 'fail') return 0
  return null
}

/** Determine whether a run/repeat grader cell improved, failed/regressed, or matched Base. */
export function compareChildGraderTone(
  baseCell: EvalGraderCell | undefined,
  targetCell: EvalGraderCell | undefined,
  options: {
    readonly isBase: boolean
    readonly isPrimary: boolean
    readonly targetHasError?: boolean
  }
): EvalCompareGraderTone {
  if (options.isBase) {
    return targetCell?.dot === 'fail' ||
      (options.isPrimary && options.targetHasError)
      ? 'fail'
      : 'default'
  }
  if (!targetCell || (!targetCell.valueText && !targetCell.qualifier)) {
    return options.isPrimary && options.targetHasError ? 'fail' : 'default'
  }
  if (
    targetCell.dot === 'fail' ||
    (options.isPrimary && options.targetHasError)
  ) {
    return 'fail'
  }
  if (baseCell) {
    const baseScore = numericCellScore(baseCell)
    const targetScore = numericCellScore(targetCell)
    if (
      (baseCell.dot === 'pass' && targetCell.dot !== 'pass') ||
      (baseScore !== null &&
        targetScore !== null &&
        targetScore < baseScore - 0.005)
    ) {
      return 'fail'
    }
    if (
      (baseScore !== null &&
        targetScore !== null &&
        targetScore > baseScore + 0.005) ||
      (baseCell.dot === 'fail' &&
        (targetCell.dot === 'pass' || targetCell.dot === 'warn')) ||
      (baseCell.dot === 'warn' && targetCell.dot === 'pass')
    ) {
      return 'improved'
    }
  }
  return 'default'
}

function isEntryRegressed(
  baseEntry: EvalCompareCaseEntry,
  targetEntry: EvalCompareCaseEntry
): boolean {
  if (baseEntry.outcome === 'pass' && targetEntry.outcome !== 'pass') {
    return true
  }
  if (baseEntry.outcome !== 'fail' && targetEntry.outcome === 'fail') {
    return true
  }
  const baseScore = numericCellScore(baseEntry.primaryCell)
  const targetScore = numericCellScore(targetEntry.primaryCell)
  if (
    baseScore !== null &&
    targetScore !== null &&
    targetScore < baseScore - 1e-9
  ) {
    return true
  }
  return false
}

function isGraderCellRegressed(
  baseCell: EvalGraderCell,
  candCell: EvalGraderCell,
  baseEntry: EvalCompareCaseEntry,
  candEntry: EvalCompareCaseEntry,
  isPrimary: boolean
): boolean {
  if (isPrimary && isEntryRegressed(baseEntry, candEntry)) return true
  if (baseCell.dot === 'pass' && candCell.dot !== 'pass') {
    return true
  }
  if (baseCell.dot !== 'fail' && candCell.dot === 'fail') {
    return true
  }
  const bScore = numericCellScore(baseCell)
  const cScore = numericCellScore(candCell)
  return bScore !== null && cScore !== null && cScore < bScore - 0.005
}

function buildCaseEntry(
  run: EvalRunDetail,
  tc: EvalCase,
  graders: readonly string[],
  primaryGraderName: string | null,
  primaryHasPassRule: boolean,
  passRuleByGrader: ReadonlyMap<string, boolean>,
  baseEntry: EvalCompareCaseEntry | null,
  currencyMode: EvalCurrencyMode
): EvalCompareCaseEntry {
  const graderCells = new Map<string, EvalGraderCell>()
  const graderExplanations = new Map<string, string | null>()
  const graderTraceRefs = new Map<string, EvalTraceRef | null>()
  const graderDeltas = new Map<string, EvalDeltaBadge | null>()

  for (const graderName of graders) {
    const isPrimary = graderName === primaryGraderName
    const cell = computeCaseGraderCell(
      tc,
      graderName,
      isPrimary,
      passRuleByGrader.get(graderName) ?? false
    )
    graderCells.set(graderName, cell)
    graderExplanations.set(graderName, extractGraderExplanation(tc, graderName))
    graderTraceRefs.set(graderName, extractGraderTraceRef(tc, graderName))

    if (baseEntry) {
      const baseCell = baseEntry.graderCells.get(graderName)
      const baseNum = baseCell ? numericCellScore(baseCell) : null
      const targetNum = numericCellScore(cell)
      graderDeltas.set(graderName, formatScoreDelta(baseNum, targetNum))
    } else {
      graderDeltas.set(graderName, null)
    }
  }

  const primaryCell =
    primaryGraderName !== null
      ? (graderCells.get(primaryGraderName) ?? {
          dot: 'none',
          valueText: '',
          qualifier: '',
          sortRank: null,
          sortScore: null,
        })
      : {
          dot: 'none' as const,
          valueText: '',
          qualifier: '',
          sortRank: null,
          sortScore: null,
        }

  const primaryDelta = baseEntry
    ? formatScoreDelta(
        numericCellScore(baseEntry.primaryCell),
        numericCellScore(primaryCell)
      )
    : null

  const outcome = caseOutcomeDot(tc, primaryGraderName, primaryHasPassRule)
  const { steps, errorCount } = collectCaseSteps(tc)
  const stepCount = tc.results.reduce(
    (sum, res) => sum + resultTurnCount(res),
    0
  )
  const duration = sumBigIntField(tc.results, r => r.duration)
  const totalTokens = sumBigIntField(tc.results, r => r.totalTokens)
  const inputTokens = sumBigIntField(tc.results, r => r.inputTokens)
  const outputTokens = sumBigIntField(tc.results, r => r.outputTokens)
  const costData = sumCaseCostWithCurrency(tc.results)
  const costCurrency = costData.currency ?? run.costCurrency
  const traceRefs = collectCaseTraceRefs(tc.results)
  const primaryTraceRef = traceRefs[0] ?? null

  return {
    runID: run.id,
    evalCase: tc,
    outcome,
    primaryCell,
    primaryDelta,
    graderCells,
    graderExplanations,
    graderTraceRefs,
    graderDeltas,
    errorMessages: collectCaseErrors(tc),
    outputs: collectCaseOutputs(tc),
    stepCount,
    steps,
    stepErrorCount: errorCount,
    duration,
    durationText: duration !== null ? formatDuration(duration) : '',
    toolCallCount: tc.toolCallCount,
    hasToolError: tc.hasToolError,
    totalTokens,
    inputTokens,
    outputTokens,
    totalTokensText: formatTokenBreakdown(
      totalTokens,
      inputTokens,
      outputTokens
    ),
    cost: costData.cost,
    costCurrency,
    costText:
      costData.cost !== null
        ? formatEvalCost(costData.cost, costCurrency, currencyMode) || null
        : null,
    traceRefs,
    traceId: primaryTraceRef?.traceId ?? null,
    spanId: primaryTraceRef?.spanId ?? null,
  }
}

function sharedPresentCaseAttribute(
  entries: readonly EvalCompareCaseEntry[],
  pick: (tc: EvalCase) => AttributeValue | null
): AttributeValue | null {
  if (entries.length === 0) return null
  const first = pick(entries[0]!.evalCase)
  if (!isPresentAttributeValue(first)) return null
  for (let i = 1; i < entries.length; i++) {
    const val = pick(entries[i]!.evalCase)
    if (!isPresentAttributeValue(val) || !areAttributeValuesEqual(first, val)) {
      return null
    }
  }
  return first
}

export function compareCaseKey(
  tc: Pick<EvalCase, 'id' | 'sourceCaseID' | 'compareKey'>
): string {
  return tc.compareKey?.trim() || tc.sourceCaseID?.trim() || tc.id
}

type CompareRowCrossRunMetrics = {
  readonly evaluatedRuns: number
  readonly passedAllRuns: number
  readonly passPowK: number | null
  readonly passAt1: number | null
}

function computeCompareRowCrossRunMetrics(
  runs: readonly EvalRunDetail[],
  entriesByRunID: ReadonlyMap<string, EvalCompareCaseEntry>,
  fallbackGraderName: string | null
): CompareRowCrossRunMetrics {
  let evaluatedRuns = 0
  let passedAllRuns = 0
  let passAt1Sum = 0

  for (const run of runs) {
    const entry = entriesByRunID.get(run.id)
    if (!entry) continue
    const tc = entry.evalCase
    const results = tc.results
    if (results.length === 0) continue

    const primaryGrader =
      run.graders[0] ?? results[0]?.grades[0]?.name ?? fallbackGraderName

    let passedTrials = 0
    let failedTrials = 0
    let errorTrials = 0

    for (const result of results) {
      const statusLower = (result.status ?? '').trim().toLowerCase()
      const resultError =
        result.hasError ||
        Boolean(result.errorMessage?.trim()) ||
        statusLower === 'error' ||
        statusLower === 'errored' ||
        statusLower === 'crashed' ||
        statusLower === 'timeout'

      if (resultError) {
        errorTrials++
        continue
      }

      const matchedGrade = primaryGrader
        ? result.grades.find(g => g.name === primaryGrader)
        : result.grades[0]

      if (matchedGrade?.passed === true) {
        passedTrials++
      } else if (matchedGrade?.passed === false) {
        failedTrials++
      } else if (statusLower === 'pass' || statusLower === 'passed') {
        passedTrials++
      } else if (statusLower === 'fail' || statusLower === 'failed') {
        failedTrials++
      }
    }

    const trialCount = results.length
    if (trialCount > 0 && passedTrials + failedTrials + errorTrials > 0) {
      evaluatedRuns++
      if (passedTrials === trialCount && errorTrials === 0) {
        passedAllRuns++
      }
      passAt1Sum += passedTrials / trialCount
    }
  }

  if (evaluatedRuns === 0) {
    return {
      evaluatedRuns: 0,
      passedAllRuns: 0,
      passPowK: null,
      passAt1: null,
    }
  }

  return {
    evaluatedRuns,
    passedAllRuns,
    passPowK: passedAllRuns / evaluatedRuns,
    passAt1: passAt1Sum / evaluatedRuns,
  }
}

export function buildEvalComparison(
  baseRun: EvalRunDetail,
  targetRuns: readonly EvalRunDetail[]
): EvalCompareModel {
  const runs = [baseRun, ...targetRuns]
  const graders = collectOrderedGraders(runs)
  const primaryGraderName = graders[0] ?? null
  const currencyMode = resolveCompareCurrencyMode(runs)

  const passRuleMapByRun = new Map<string, Map<string, boolean>>()
  for (const run of runs) {
    const map = new Map<string, boolean>()
    for (const name of graders) {
      map.set(
        name,
        graderHasPassRule(run.cases, name, name === primaryGraderName)
      )
    }
    passRuleMapByRun.set(run.id, map)
  }

  const caseMapByRun = new Map<string, Map<string, EvalCase>>()
  for (const run of runs) {
    const map = new Map<string, EvalCase>()
    for (const tc of run.cases) {
      const key = compareCaseKey(tc)
      if (!map.has(key)) map.set(key, tc)
    }
    caseMapByRun.set(run.id, map)
  }

  const orderedCaseKeys: string[] = []
  const seenCaseKeys = new Set<string>()
  for (const run of runs) {
    for (const tc of run.cases) {
      const key = compareCaseKey(tc)
      if (!seenCaseKeys.has(key)) {
        seenCaseKeys.add(key)
        orderedCaseKeys.push(key)
      }
    }
  }

  const rows: EvalCompareRow[] = []
  const regressedCaseIDs: string[] = []

  for (let idx = 0; idx < orderedCaseKeys.length; idx++) {
    const compareKey = orderedCaseKeys[idx]
    let representative: EvalCase | null = null
    for (const run of runs) {
      const found = caseMapByRun.get(run.id)?.get(compareKey)
      if (found) {
        representative = found
        break
      }
    }
    if (!representative) continue

    const caseID = representative.id
    const entriesByRunID = new Map<string, EvalCompareCaseEntry>()
    const baseCase = caseMapByRun.get(baseRun.id)?.get(compareKey)
    let baseEntry: EvalCompareCaseEntry | null = null
    if (baseCase) {
      const baseRules = passRuleMapByRun.get(baseRun.id)!
      baseEntry = buildCaseEntry(
        baseRun,
        baseCase,
        graders,
        primaryGraderName,
        primaryGraderName !== null &&
          (baseRules.get(primaryGraderName) ?? false),
        baseRules,
        null,
        currencyMode
      )
      entriesByRunID.set(baseRun.id, baseEntry)
    }

    const regressedRunIDs: string[] = []
    for (const targetRun of targetRuns) {
      const targetCase = caseMapByRun.get(targetRun.id)?.get(compareKey)
      if (!targetCase) continue
      const targetRules = passRuleMapByRun.get(targetRun.id)!
      const entry = buildCaseEntry(
        targetRun,
        targetCase,
        graders,
        primaryGraderName,
        primaryGraderName !== null &&
          (targetRules.get(primaryGraderName) ?? false),
        targetRules,
        baseEntry,
        currencyMode
      )
      entriesByRunID.set(targetRun.id, entry)
      if (baseEntry && isEntryRegressed(baseEntry, entry)) {
        regressedRunIDs.push(targetRun.id)
      }
    }

    const hasRegression = regressedRunIDs.length > 0
    if (hasRegression) regressedCaseIDs.push(caseID)
    const presentEntries = [...entriesByRunID.values()]
    const crossRunMetrics = computeCompareRowCrossRunMetrics(
      runs,
      entriesByRunID,
      primaryGraderName
    )

    rows.push({
      caseID,
      compareKey,
      name: caseDisplayName(representative, idx),
      sourceCaseID: representative.sourceCaseID,
      ordinal: representative.ordinal ?? idx,
      input: sharedPresentCaseAttribute(presentEntries, tc => tc.input),
      target: sharedPresentCaseAttribute(presentEntries, tc => tc.target),
      metadata: isPresentAttributeValue(representative.metadata)
        ? representative.metadata
        : null,
      entriesByRunID,
      localTags:
        (baseCase ? baseCase.localTags : representative.localTags) ?? [],
      localNote:
        (baseCase ? baseCase.localNote : representative.localNote) ?? null,
      hasRegression,
      regressedRunIDs,
      evaluatedRuns: crossRunMetrics.evaluatedRuns,
      passedAllRuns: crossRunMetrics.passedAllRuns,
      passPowK: crossRunMetrics.passPowK,
      passAt1: crossRunMetrics.passAt1,
    })
  }

  const totalsByRunID = new Map<string, EvalCompareRunTotals>()
  const baseTotals = computeEvalRunFooterTotals(baseRun, currencyMode)
  const basePrimaryCell: EvalGraderCell =
    primaryGraderName !== null
      ? (baseTotals.graderCells[`grader:${primaryGraderName}`] ?? {
          dot: 'none',
          valueText: '',
          qualifier: '',
          sortRank: null,
          sortScore: null,
        })
      : {
          dot: 'none',
          valueText: '',
          qualifier: '',
          sortRank: null,
          sortScore: null,
        }

  totalsByRunID.set(baseRun.id, {
    runID: baseRun.id,
    primaryCell: basePrimaryCell,
    primaryDelta: null,
    durationText: baseTotals.durationText,
    toolsCell: baseTotals.toolsCell,
    tokensText: baseTotals.tokensText,
    costText: baseTotals.costText,
  })

  for (const targetRun of targetRuns) {
    const tTotals = computeEvalRunFooterTotals(targetRun, currencyMode)
    const tPrimaryCell: EvalGraderCell =
      primaryGraderName !== null
        ? (tTotals.graderCells[`grader:${primaryGraderName}`] ?? {
            dot: 'none',
            valueText: '',
            qualifier: '',
            sortRank: null,
            sortScore: null,
          })
        : {
            dot: 'none',
            valueText: '',
            qualifier: '',
            sortRank: null,
            sortScore: null,
          }
    totalsByRunID.set(targetRun.id, {
      runID: targetRun.id,
      primaryCell: tPrimaryCell,
      primaryDelta: formatScoreDelta(
        basePrimaryCell.sortScore,
        tPrimaryCell.sortScore
      ),
      durationText: tTotals.durationText,
      toolsCell: tTotals.toolsCell,
      tokensText: tTotals.tokensText,
      costText: tTotals.costText,
    })
  }

  return {
    baseRun,
    targetRuns,
    runs,
    graders,
    primaryGraderName,
    currencyMode,
    passRuleByRunID: passRuleMapByRun,
    rows,
    regressedCaseIDs,
    totalsByRunID,
    totalCases: rows.length,
  }
}

export function defaultCompareSort(): EvalCompareSort {
  return { key: 'regression', direction: 'asc' }
}

export function defaultEvalCompareTreeSort(
  model: EvalCompareModel
): EvalCompareSort {
  if (model.primaryGraderName) {
    return { key: `grader:${model.primaryGraderName}`, direction: 'asc' }
  }
  return { key: 'name', direction: 'asc' }
}

function compareGraderCells(
  left: EvalGraderCell | undefined,
  right: EvalGraderCell | undefined,
  mult: number
): number {
  const ls = left?.sortScore ?? null
  const lr = left?.sortRank ?? null
  const rs = right?.sortScore ?? null
  const rr = right?.sortRank ?? null
  if (lr === null && rr === null) return 0
  if (lr === null) return 1
  if (rr === null) return -1
  if (lr !== rr) return (lr - rr) * mult
  if (ls !== null && rs !== null && ls !== rs) return (ls - rs) * mult
  return 0
}

export function sortCompareRows(
  rows: readonly EvalCompareRow[],
  baseRunID: string,
  sort: EvalCompareSort
): EvalCompareRow[] {
  const mult = sort.direction === 'desc' ? -1 : 1
  const out = [...rows]
  out.sort((left, right) => {
    if (sort.key === 'name') {
      const cmp =
        left.name.localeCompare(right.name, undefined, { numeric: true }) * mult
      return cmp || left.ordinal - right.ordinal
    }

    if (sort.key.startsWith('run:')) {
      const runID = sort.key.slice(4)
      const le = left.entriesByRunID.get(runID)
      const re = right.entriesByRunID.get(runID)
      if (!le && !re) return left.ordinal - right.ordinal
      if (!le) return 1
      if (!re) return -1
      const cmp = compareGraderCells(le.primaryCell, re.primaryCell, mult)
      if (cmp !== 0) return cmp
      return left.ordinal - right.ordinal
    }

    if (left.hasRegression !== right.hasRegression) {
      return (left.hasRegression ? -1 : 1) * mult
    }
    const lb = left.entriesByRunID.get(baseRunID)
    const rb = right.entriesByRunID.get(baseRunID)
    const cmp = compareGraderCells(lb?.primaryCell, rb?.primaryCell, 1)
    if (cmp !== 0) return cmp
    return left.ordinal - right.ordinal
  })
  return out
}

function formatSignedScoreDelta(diff: number): string {
  if (!Number.isFinite(diff)) return ''
  if (Math.abs(diff) < 0.005) return '0.00'
  return diff > 0
    ? `+${formatEvalScore(diff)}`
    : `-${formatEvalScore(Math.abs(diff))}`
}

export function computeCompareCaseGraderCell(
  row: EvalCompareRow,
  graderName: string,
  model: EvalCompareModel
): EvalCompareCaseGraderCell {
  const isPrimary = graderName === model.primaryGraderName
  const present: {
    readonly run: EvalRunDetail
    readonly entry: EvalCompareCaseEntry
    readonly cell: EvalGraderCell
  }[] = []
  for (const run of model.runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (!entry) continue
    const cell = entry.graderCells.get(graderName)
    if (!cell || (!cell.valueText && !cell.qualifier)) continue
    present.push({ run, entry, cell })
  }

  if (present.length === 0) return EMPTY_COMPARE_GRADER_CELL
  if (present.length === 1) {
    const only = present[0].cell
    if (!only.valueText && !only.qualifier) return EMPTY_COMPARE_GRADER_CELL
    return {
      ...only,
      dot: only.dot === 'fail' ? 'fail' : 'none',
      status: 'unchanged',
      deltaValue: null,
    }
  }

  if (model.runs.length === 2 && present.length === 2) {
    const baseItem = present[0]
    const candItem = present[1]
    const bCell = baseItem.cell
    const cCell = candItem.cell
    if (
      !bCell.valueText &&
      !bCell.qualifier &&
      !cCell.valueText &&
      !cCell.qualifier
    ) {
      return EMPTY_COMPARE_GRADER_CELL
    }

    const hasNumeric =
      bCell.valueText !== '' &&
      cCell.valueText !== '' &&
      bCell.sortScore !== null &&
      cCell.sortScore !== null
    const bScore = numericCellScore(bCell)
    const cScore = numericCellScore(cCell)
    const diff = bScore !== null && cScore !== null ? cScore - bScore : null

    const regressed = isGraderCellRegressed(
      bCell,
      cCell,
      baseItem.entry,
      candItem.entry,
      isPrimary
    )
    const improved =
      !regressed &&
      ((diff !== null && diff > 0.005) ||
        (bCell.dot === 'fail' && cCell.dot !== 'fail') ||
        (bCell.dot === 'warn' && cCell.dot === 'pass'))
    const pairedDot: EvalSemanticDot =
      regressed || bCell.dot === 'fail' || cCell.dot === 'fail'
        ? 'fail'
        : 'none'

    if (regressed) {
      return {
        dot: pairedDot,
        valueText:
          hasNumeric && diff !== null ? formatSignedScoreDelta(diff) : '',
        qualifier: '(Regressed)',
        sortRank: 0,
        sortScore: diff ?? -1,
        status: 'regressed',
        deltaValue: diff,
      }
    }
    if (improved) {
      return {
        dot: pairedDot,
        valueText:
          hasNumeric && diff !== null ? formatSignedScoreDelta(diff) : '',
        qualifier: '(Improved)',
        sortRank: 1,
        sortScore: diff ?? 1,
        status: 'improved',
        deltaValue: diff,
      }
    }

    const sameVal = hasNumeric ? '0.00' : ''
    if (bCell.dot === 'pass' && cCell.dot === 'pass') {
      return {
        dot: pairedDot,
        valueText: sameVal,
        qualifier: '(Both pass)',
        sortRank: 2,
        sortScore: 0,
        status: 'unchanged',
        deltaValue: 0,
      }
    }
    if (bCell.dot === 'fail' && cCell.dot === 'fail') {
      return {
        dot: pairedDot,
        valueText: sameVal,
        qualifier: '(Both fail)',
        sortRank: 2,
        sortScore: 0,
        status: 'unchanged',
        deltaValue: 0,
      }
    }
    return {
      dot: pairedDot,
      valueText: sameVal,
      qualifier: '(Same)',
      sortRank: 2,
      sortScore: 0,
      status: 'unchanged',
      deltaValue: 0,
    }
  }

  const numericScores: number[] = []
  let passCount = 0
  let failCount = 0
  let passEvaluatedCount = 0
  let anyPassRule = false
  let hasAnyContent = false

  for (const item of present) {
    if (item.cell.valueText || item.cell.qualifier) hasAnyContent = true
    if (item.cell.valueText !== '' && isFiniteEvalNumber(item.cell.sortScore)) {
      numericScores.push(item.cell.sortScore)
    }
    if (item.cell.dot === 'pass') passCount++
    if (item.cell.dot === 'fail') failCount++
    if (
      item.cell.dot === 'pass' ||
      item.cell.dot === 'fail' ||
      item.cell.qualifier.includes('pass') ||
      item.cell.qualifier.includes('Pass') ||
      item.cell.qualifier.includes('Fail')
    ) {
      anyPassRule = true
      passEvaluatedCount++
    }
  }

  if (!hasAnyContent) return EMPTY_COMPARE_GRADER_CELL

  const count = present.length
  const allNumeric = numericScores.length === count
  const minS = numericScores.length > 0 ? Math.min(...numericScores) : null
  const maxS = numericScores.length > 0 ? Math.max(...numericScores) : null
  const scoresEqual =
    allNumeric && minS !== null && maxS !== null && maxS - minS < 0.005

  if (
    !anyPassRule &&
    scoresEqual &&
    maxS !== null &&
    passCount === 0 &&
    failCount === 0
  ) {
    return {
      dot: 'none',
      valueText: formatEvalScore(maxS),
      qualifier: '(Same)',
      sortRank: 2,
      sortScore: 0,
      status: 'unchanged',
      deltaValue: 0,
    }
  }

  const baseItem =
    present.find(item => item.run.id === model.baseRun.id) ?? null
  const candidates = baseItem
    ? present.filter(item => item.run.id !== model.baseRun.id)
    : []
  const regressedAny =
    baseItem !== null &&
    candidates.some(item =>
      isGraderCellRegressed(
        baseItem.cell,
        item.cell,
        baseItem.entry,
        item.entry,
        isPrimary
      )
    )
  const improvedAny =
    baseItem !== null &&
    !regressedAny &&
    candidates.some(item => {
      const bScore = numericCellScore(baseItem.cell)
      const cScore = numericCellScore(item.cell)
      return (
        (bScore !== null && cScore !== null && cScore > bScore + 0.005) ||
        (baseItem.cell.dot === 'fail' && item.cell.dot !== 'fail') ||
        (baseItem.cell.dot === 'warn' && item.cell.dot === 'pass')
      )
    })
  const baseNum = baseItem ? numericCellScore(baseItem.cell) : null
  const candidateDeltas: number[] = []
  if (baseNum !== null) {
    for (const cand of candidates) {
      const cNum = numericCellScore(cand.cell)
      if (cNum !== null) {
        candidateDeltas.push(cNum - baseNum)
      }
    }
  }
  const delta =
    candidateDeltas.length === 0
      ? null
      : regressedAny
        ? Math.min(...candidateDeltas)
        : Math.max(...candidateDeltas)
  const status: EvalCompareCaseStatus = regressedAny
    ? 'regressed'
    : improvedAny
      ? 'improved'
      : 'unchanged'

  if (anyPassRule) {
    const dot: EvalSemanticDot = regressedAny || failCount > 0 ? 'fail' : 'none'
    if (passEvaluatedCount < count) {
      if (allNumeric && minS !== null && maxS !== null) {
        return {
          dot,
          valueText: `${formatEvalScore(minS)} to ${formatEvalScore(maxS)}`,
          qualifier: '',
          sortRank: regressedAny || failCount > 0 ? 0 : 1,
          sortScore:
            delta ?? (regressedAny ? -1 : improvedAny ? 1 : (minS + maxS) / 2),
          status,
          deltaValue: delta,
        }
      }
      const denom = Math.max(1, passEvaluatedCount)
      const sortRank = regressedAny
        ? 0
        : passCount === denom
          ? 2
          : passCount === 0 && failCount > 0
            ? 0
            : 1
      return {
        dot,
        valueText: `${passCount}/${denom} pass`,
        qualifier: '',
        sortRank,
        sortScore:
          delta ?? (regressedAny ? -1 : improvedAny ? 1 : passCount / denom),
        status,
        deltaValue: delta,
      }
    }
    const sortRank = regressedAny
      ? 0
      : passCount === count
        ? 2
        : passCount === 0 && failCount > 0
          ? 0
          : 1
    return {
      dot,
      valueText: `${passCount}/${count} pass`,
      qualifier: '',
      sortRank,
      sortScore:
        delta ?? (regressedAny ? -1 : improvedAny ? 1 : passCount / count),
      status,
      deltaValue: delta,
    }
  }

  return {
    dot: regressedAny || failCount > 0 ? 'fail' : 'none',
    valueText:
      minS !== null && maxS !== null
        ? `${formatEvalScore(minS)} to ${formatEvalScore(maxS)}`
        : '',
    qualifier: '',
    sortRank: regressedAny ? 0 : 1,
    sortScore: delta ?? (regressedAny ? -1 : improvedAny ? 1 : 0),
    status,
    deltaValue: delta,
  }
}

export function compareCaseOutcomeCategory(
  row: EvalCompareRow,
  model: EvalCompareModel
): EvalCompareOutcomeCategory | null {
  const status = compareCaseStatus(row, model)
  if (status === 'regressed') return 'regressed'
  if (status === 'improved') return 'improved'

  const entries: EvalCompareCaseEntry[] = []
  for (const run of model.runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (entry) entries.push(entry)
  }
  if (entries.length < 2) return null

  let allPass = true
  let allFail = true
  for (const entry of entries) {
    const dot = entry.outcome
    if (dot !== 'pass') allPass = false
    if (dot !== 'fail') allFail = false
  }
  if (allPass) return 'all_passed'
  if (allFail) return 'all_failed'
  return null
}

export function countCompareOutcomes(
  model: EvalCompareModel,
  rows: readonly EvalCompareRow[] = model.rows
): EvalCompareOutcomeCounts {
  let regressed = 0
  let improved = 0
  let all_failed = 0
  let all_passed = 0
  for (const row of rows) {
    const category = compareCaseOutcomeCategory(row, model)
    if (category === 'regressed') regressed++
    else if (category === 'improved') improved++
    else if (category === 'all_failed') all_failed++
    else if (category === 'all_passed') all_passed++
  }
  return { regressed, improved, all_failed, all_passed }
}

export type EvalCompareFilterCriteria = {
  readonly outcomes: ReadonlySet<EvalCompareOutcomeCategory>
  readonly localTags: readonly string[]
  readonly hasNote: boolean
  readonly untagged: boolean
  readonly selectedStoredFacets: ReadonlySet<string>
  readonly stepErrorCompareKeys: ReadonlySet<string> | null
}

export function filterEvalCompareRows(
  model: EvalCompareModel,
  criteria: EvalCompareFilterCriteria,
  sourceRows: readonly EvalCompareRow[] = model.rows
): EvalCompareRow[] {
  const groupedStored = groupSelectedStoredFacets(criteria.selectedStoredFacets)
  const runByID = new Map<string, EvalRunDetail>()
  const uniformByRunID = new Map<string, readonly EvalStoredFacetPair[]>()
  if (groupedStored.size > 0) {
    for (const run of model.runs) {
      runByID.set(run.id, run)
      uniformByRunID.set(run.id, extractUniformRunFacets(run))
    }
  }

  const out: EvalCompareRow[] = []
  for (const row of sourceRows) {
    if (criteria.outcomes.size > 0) {
      const cat = compareCaseOutcomeCategory(row, model)
      if (cat === null || !criteria.outcomes.has(cat)) continue
    }
    if (
      !matchesLocalAnnotationFilter(row, {
        tags: criteria.localTags,
        hasNote: criteria.hasNote,
        untagged: criteria.untagged,
      })
    ) {
      continue
    }
    if (groupedStored.size > 0) {
      const combinedPairs: EvalStoredFacetPair[] = []
      for (const [runID, entry] of row.entriesByRunID.entries()) {
        const pairs = extractCaseStoredFacets(
          entry.evalCase.metadata,
          runByID.get(runID)?.metadata ?? null,
          uniformByRunID.get(runID) ?? []
        )
        for (const pair of pairs) combinedPairs.push(pair)
      }
      if (!matchesStoredFacetSelection(combinedPairs, groupedStored)) continue
    }
    if (
      criteria.stepErrorCompareKeys !== null &&
      !criteria.stepErrorCompareKeys.has(row.compareKey)
    ) {
      continue
    }
    out.push(row)
  }
  return out
}

export function compareCaseStatus(
  row: EvalCompareRow,
  model: EvalCompareModel
): EvalCompareCaseStatus {
  if (row.hasRegression) return 'regressed'
  if (model.primaryGraderName !== null) {
    return computeCompareCaseGraderCell(row, model.primaryGraderName, model)
      .status
  }
  if (row.hasRegression) return 'regressed'
  const baseEntry = row.entriesByRunID.get(model.baseRun.id)
  if (!baseEntry) return 'unchanged'
  for (const targetRun of model.targetRuns) {
    const entry = row.entriesByRunID.get(targetRun.id)
    if (!entry) continue
    if (
      (baseEntry.outcome === 'fail' &&
        (entry.outcome === 'pass' || entry.outcome === 'warn')) ||
      ((baseEntry.outcome === 'warn' || baseEntry.outcome === 'none') &&
        entry.outcome === 'pass')
    ) {
      return 'improved'
    }
  }
  return 'unchanged'
}

function rowMetadataMap(
  row: EvalCompareRow,
  runs: readonly EvalRunDetail[]
): Map<string, AttributeValue> {
  const merged = new Map<string, AttributeValue>()
  for (const [k, v] of extractCaseMetadataMap(row.metadata)) {
    merged.set(k, v)
  }
  for (const run of runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (!entry) continue
    for (const [k, v] of extractCaseMetadataMap(entry.evalCase.metadata)) {
      if (!merged.has(k)) merged.set(k, v)
    }
  }
  return merged
}

export function buildEvalCompareColumnCatalog(
  model: EvalCompareModel
): EvalCompareColumnDef[] {
  const metaCounts = new Map<string, number>()
  for (const row of model.rows) {
    const meta = rowMetadataMap(row, model.runs)
    for (const key of meta.keys()) {
      metaCounts.set(key, (metaCounts.get(key) ?? 0) + 1)
    }
  }

  const metaDefs: EvalCompareColumnDef[] = [...metaCounts.entries()]
    .sort((a, b) => a[0].localeCompare(b[0], undefined, { numeric: true }))
    .map(([key, count]) => ({
      id: `meta:${key}`,
      kind: 'metadata',
      key,
      label: key,
      pickerLabel: key,
      group: 'test case metadata',
      numeric: false,
      minWidth: 96,
      defaultWidth: 124,
      count,
    }))

  const graderDefs: EvalCompareColumnDef[] = model.graders.map(name => {
    let count = 0
    for (const row of model.rows) {
      const cell = computeCompareCaseGraderCell(row, name, model)
      if (cell.valueText || cell.qualifier) count++
    }
    return {
      id: `grader:${name}`,
      kind: 'grader',
      key: name,
      label: name,
      pickerLabel: name,
      group: 'graders',
      numeric: true,
      minWidth: 120,
      defaultWidth: 128,
      count,
    }
  })

  let passPowKCount = 0
  let passAt1Count = 0
  let stepsCount = 0
  let durationCount = 0
  let toolsCount = 0
  let tokensCount = 0
  let costCount = 0
  for (const row of model.rows) {
    if (row.passPowK !== null) passPowKCount++
    if (row.passAt1 !== null) passAt1Count++
    let hasSteps = false
    let hasDur = false
    let hasTools = false
    let hasTokens = false
    let hasCost = false
    for (const run of model.runs) {
      const entry = row.entriesByRunID.get(run.id)
      if (!entry) continue
      if (entry.stepCount > 0) hasSteps = true
      if (entry.duration !== null) hasDur = true
      if (entry.toolCallCount > 0 || entry.hasToolError) hasTools = true
      if (entry.totalTokens !== null) hasTokens = true
      if (entry.cost !== null) hasCost = true
    }
    if (hasSteps) stepsCount++
    if (hasDur) durationCount++
    if (hasTools) toolsCount++
    if (hasTokens) tokensCount++
    if (hasCost) costCount++
  }

  const crossRunDefs: EvalCompareColumnDef[] = [
    {
      id: 'passPowK',
      kind: 'passPowK',
      key: 'passPowK',
      label: 'Pass^k',
      pickerLabel: 'Pass^k',
      group: 'cross-run',
      numeric: true,
      minWidth: 112,
      defaultWidth: 124,
      count: passPowKCount,
      helpText: EVAL_METRIC_HELP.passPowK,
    },
    {
      id: 'passAt1',
      kind: 'passAt1',
      key: 'passAt1',
      label: 'Pass@1',
      pickerLabel: 'Pass@1',
      group: 'cross-run',
      numeric: true,
      minWidth: 108,
      defaultWidth: 114,
      count: passAt1Count,
      helpText: EVAL_METRIC_HELP.passAt1,
    },
  ]

  const stepsDef: EvalCompareColumnDef = {
    id: 'steps',
    kind: 'steps',
    key: 'steps',
    label: 'Steps',
    pickerLabel: 'Steps',
    group: 'run fields',
    numeric: true,
    minWidth: 220,
    defaultWidth: 260,
    count: stepsCount,
  }

  const otherRunFieldDefs: EvalCompareColumnDef[] = [
    {
      id: 'duration',
      kind: 'duration',
      key: 'duration',
      label: 'Duration',
      pickerLabel: 'Duration',
      group: 'run fields',
      numeric: true,
      minWidth: 88,
      defaultWidth: 96,
      count: durationCount,
    },
    {
      id: 'tools',
      kind: 'tools',
      key: 'tools',
      label: 'Tool calls',
      pickerLabel: 'Tool calls',
      group: 'run fields',
      numeric: true,
      minWidth: 84,
      defaultWidth: 92,
      count: toolsCount,
    },
    {
      id: 'tokens',
      kind: 'tokens',
      key: 'tokens',
      label: 'Tokens',
      pickerLabel: 'Tokens',
      group: 'run fields',
      numeric: true,
      minWidth: 74,
      defaultWidth: 84,
      count: tokensCount,
    },
    {
      id: 'cost',
      kind: 'cost',
      key: 'cost',
      label: costColumnHeaderLabel(model.currencyMode),
      pickerLabel: 'Cost',
      group: 'run fields',
      numeric: true,
      minWidth: 94,
      defaultWidth: 104,
      count: costCount,
    },
  ]

  return [
    stepsDef,
    ...graderDefs,
    ...crossRunDefs,
    ...otherRunFieldDefs,
    ...metaDefs,
  ]
}

export function compareColumnOptionsForPicker(
  catalog: readonly EvalCompareColumnDef[]
): TableColumnOption[] {
  const orderedGroups: EvalCompareColumnGroup[] = [
    'graders',
    'cross-run',
    'run fields',
    'test case metadata',
  ]
  const options: TableColumnOption[] = []
  for (const group of orderedGroups) {
    for (const col of catalog) {
      if (col.group !== group) continue
      options.push({
        id: col.id,
        label: col.pickerLabel,
        accessibleLabel: `${col.group}: ${col.pickerLabel}`,
        group: col.group,
        count: col.count,
        countTitle: `${col.count} ${col.count === 1 ? 'test case' : 'test cases'}`,
      })
    }
  }
  return options
}

function compareMetricNullableNumber(
  left: number | null,
  right: number | null,
  mult: number
): number | null {
  const l = isFiniteEvalNumber(left) ? left : null
  const r = isFiniteEvalNumber(right) ? right : null
  if (l === null && r === null) return 0
  if (l === null) return 1
  if (r === null) return -1
  if (l === r) return 0
  return (l < r ? -1 : 1) * mult
}

function compareMetricNullableBigInt(
  left: bigint | null,
  right: bigint | null,
  mult: number
): number | null {
  if (left === null && right === null) return 0
  if (left === null) return 1
  if (right === null) return -1
  if (left === right) return 0
  return (left < right ? -1 : 1) * mult
}

function sumPresentBigInt(
  row: EvalCompareRow,
  runs: readonly EvalRunDetail[],
  pick: (entry: EvalCompareCaseEntry) => bigint | null
): bigint | null {
  let total = 0n
  let any = false
  for (const run of runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (!entry) continue
    const value = pick(entry)
    if (value !== null) {
      total += value
      any = true
    }
  }
  return any ? total : null
}

function sumPresentToolCalls(
  row: EvalCompareRow,
  runs: readonly EvalRunDetail[]
): { readonly total: number; readonly hasError: boolean } | null {
  let anyTools = false
  let total = 0
  let hasError = false
  for (const run of runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (!entry) continue
    if (entry.toolCallCount > 0 || entry.hasToolError) {
      anyTools = true
    }
    if (entry.hasToolError) {
      hasError = true
    }
    total += entry.toolCallCount
  }
  return anyTools ? { total, hasError } : null
}

function sumComparableCost(
  row: EvalCompareRow,
  runs: readonly EvalRunDetail[],
  currencyMode: EvalCurrencyMode
): { readonly total: number; readonly currency: string | null } | null {
  if (currencyMode.kind === 'mixed') return null
  let expectedCurrency: string | null = null
  let total = 0
  let anyCost = false
  for (const run of runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (!entry || !isFiniteEvalNumber(entry.cost)) continue
    const curr =
      (entry.costCurrency ?? run.costCurrency)?.trim().toUpperCase() || null
    if (curr) {
      if (expectedCurrency && expectedCurrency !== curr) return null
      expectedCurrency = curr
    }
    total += entry.cost
    anyCost = true
  }
  if (!anyCost || !Number.isFinite(total)) return null
  return {
    total,
    currency:
      expectedCurrency ??
      (currencyMode.kind === 'single' ? currencyMode.currency : null),
  }
}

export function sortEvalCompareTreeCases(
  rows: readonly EvalCompareRow[],
  sort: EvalCompareSort,
  model: EvalCompareModel
): EvalCompareRow[] {
  const mult = sort.direction === 'desc' ? -1 : 1
  const out = [...rows]

  out.sort((left, right) => {
    if (sort.key === 'name') {
      const cmp =
        left.name.localeCompare(right.name, undefined, { numeric: true }) * mult
      return cmp || left.ordinal - right.ordinal
    }

    if (sort.key.startsWith('meta:')) {
      const mk = sort.key.slice(5)
      const lv = rowMetadataMap(left, model.runs).get(mk)
      const rv = rowMetadataMap(right, model.runs).get(mk)
      if (lv === undefined && rv === undefined)
        return left.ordinal - right.ordinal
      if (lv === undefined) return 1
      if (rv === undefined) return -1
      const cmp =
        tableValuePreview(lv).localeCompare(tableValuePreview(rv), undefined, {
          numeric: true,
        }) * mult
      return cmp || left.ordinal - right.ordinal
    }

    if (sort.key.startsWith('grader:')) {
      const gk = sort.key.slice(7)
      const lc = computeCompareCaseGraderCell(left, gk, model)
      const rc = computeCompareCaseGraderCell(right, gk, model)
      if (lc.sortRank === null && rc.sortRank === null) {
        return left.ordinal - right.ordinal
      }
      if (lc.sortRank === null) return 1
      if (rc.sortRank === null) return -1
      const rankDiff = (lc.sortRank - rc.sortRank) * mult
      if (rankDiff !== 0) return rankDiff
      const ld = lc.deltaValue ?? lc.sortScore ?? 0
      const rd = rc.deltaValue ?? rc.sortScore ?? 0
      if (ld !== rd) {
        return (ld - rd) * mult
      }
      return left.ordinal - right.ordinal
    }

    if (sort.key === 'passPowK') {
      const cmp = compareMetricNullableNumber(
        left.passPowK,
        right.passPowK,
        mult
      )
      if (cmp !== null && cmp !== 0) return cmp
      const tie = compareMetricNullableNumber(left.passAt1, right.passAt1, mult)
      return (tie ?? 0) || left.ordinal - right.ordinal
    }

    if (sort.key === 'passAt1') {
      const cmp = compareMetricNullableNumber(left.passAt1, right.passAt1, mult)
      if (cmp !== null && cmp !== 0) return cmp
      const tie = compareMetricNullableNumber(
        left.passPowK,
        right.passPowK,
        mult
      )
      return (tie ?? 0) || left.ordinal - right.ordinal
    }

    if (sort.key === 'steps') {
      const rowTotalSteps = (r: EvalCompareRow): number | null => {
        const total = compareRowTopLevelStepCount(r, model.runs)
        return total > 0 ? total : null
      }
      const cmp = compareMetricNullableNumber(
        rowTotalSteps(left),
        rowTotalSteps(right),
        mult
      )
      return (cmp ?? 0) || left.ordinal - right.ordinal
    }

    if (sort.key === 'duration') {
      const cmp = compareMetricNullableBigInt(
        sumPresentBigInt(left, model.runs, e => e.duration),
        sumPresentBigInt(right, model.runs, e => e.duration),
        mult
      )
      return (cmp ?? 0) || left.ordinal - right.ordinal
    }

    if (sort.key === 'tools') {
      const lMetric = sumPresentToolCalls(left, model.runs)?.total ?? null
      const rMetric = sumPresentToolCalls(right, model.runs)?.total ?? null
      const cmp = compareMetricNullableNumber(lMetric, rMetric, mult)
      return (cmp ?? 0) || left.ordinal - right.ordinal
    }

    if (sort.key === 'tokens') {
      const cmp = compareMetricNullableBigInt(
        sumPresentBigInt(left, model.runs, e => e.totalTokens),
        sumPresentBigInt(right, model.runs, e => e.totalTokens),
        mult
      )
      return (cmp ?? 0) || left.ordinal - right.ordinal
    }

    if (sort.key === 'cost') {
      const lMetric =
        sumComparableCost(left, model.runs, model.currencyMode)?.total ?? null
      const rMetric =
        sumComparableCost(right, model.runs, model.currencyMode)?.total ?? null
      const cmp = compareMetricNullableNumber(lMetric, rMetric, mult)
      return (cmp ?? 0) || left.ordinal - right.ordinal
    }

    return left.ordinal - right.ordinal
  })

  return out
}

type DraftCompareTreeRow = Omit<EvalCompareTreeRow, 'tree'> & {
  readonly directChildCount: number
}

function caseTreeNodeDot(
  row: EvalCompareRow,
  model: EvalCompareModel
): EvalSemanticDot {
  let presentCount = 0
  let passCount = 0
  for (const run of model.runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (!entry) continue
    presentCount++
    if (
      entry.outcome === 'fail' ||
      entry.primaryCell.dot === 'fail' ||
      entry.evalCase.hasError ||
      entry.hasToolError ||
      entry.stepErrorCount > 0 ||
      entry.errorMessages.length > 0 ||
      entry.evalCase.results.some(r => r.hasError)
    ) {
      return 'fail'
    }
    if (entry.outcome === 'pass') {
      passCount++
    }
  }
  if (presentCount > 0 && passCount === presentCount) {
    return 'pass'
  }
  return 'none'
}

const EMPTY_COLLAPSED_STEP_SET: ReadonlySet<string> = new Set()

const EMPTY_CROSS_RUN_CELL: EvalGraderCell = {
  dot: 'none',
  valueText: '',
  qualifier: '',
  sortRank: null,
  sortScore: null,
}

function entryHasStepError(entry: EvalCompareCaseEntry): boolean {
  return (
    entry.stepErrorCount > 0 ||
    entry.hasToolError ||
    entry.evalCase.hasError ||
    entry.evalCase.results.some(resultHasStepError)
  )
}

function buildCompareStepDraftRow(
  node: VisibleEvalStepNode,
  caseID: string,
  run: EvalRunDetail,
  resultID: string,
  repeatLabel: string | null,
  baseDepth: number,
  runColor: string,
  currencyMode: EvalCurrencyMode
): DraftCompareTreeRow {
  const {
    step,
    turnSteps,
    depth: stepDepth,
    childCount,
    subtreeCollapsed,
  } = node
  const rowID = compareStepRowID(caseID, run.id, resultID, step.id)
  const rowLabel = formatEvalTurnRowLabel(step, turnSteps)
  const metrics = summarizeEvalTurnMetrics(step, turnSteps)
  const stepCost = formatEvalCost(
    metrics.cost,
    metrics.costCurrency ?? run.costCurrency,
    currencyMode
  )
  const failed = metrics.hasError
  const qualifier = repeatLabel
    ? rowLabel.qualifier
      ? `${repeatLabel} · ${rowLabel.qualifier}`
      : repeatLabel
    : rowLabel.qualifier
  return {
    id: rowID,
    kind: 'step',
    caseID,
    runID: run.id,
    resultID,
    stepID: step.id,
    tooltip: null,
    qualifier,
    qualifierTone: 'default',
    depth: baseDepth + stepDepth,
    label: rowLabel.label,
    modelLabel: null,
    isBase: false,
    stepKind: rowLabel.iconKind,
    inputPreview: resolveTurnRowInputPreview(step, turnSteps),
    dot: failed ? 'fail' : 'none',
    customDotColor: failed ? 'var(--color-error)' : runColor,
    hasError: failed,
    toggleKey: childCount > 0 ? rowID : null,
    subtreeCollapsed,
    directChildCount: childCount,
    graderCells: new Map(),
    metaCells: new Map(),
    stepsCell: EMPTY_TEXT_CELL,
    stepsBar: null,
    traceRef: metrics.traceRef,
    durationCell: {
      text:
        metrics.duration !== null
          ? formatEvalCompactDuration(metrics.duration)
          : '',
      hasError: false,
      subtle: true,
    },
    toolsCell:
      metrics.toolCallCount > 0 || metrics.hasToolError
        ? {
            text: String(metrics.toolCallCount),
            hasError: metrics.hasToolError,
            subtle: true,
          }
        : EMPTY_TEXT_CELL,
    tokensCell: {
      text: formatEvalTokens(metrics.totalTokens),
      hasError: false,
      subtle: true,
    },
    costCell: {
      text: stepCost,
      hasError: false,
      subtle: true,
    },
    passPowKCell: EMPTY_CROSS_RUN_CELL,
    passAt1Cell: EMPTY_CROSS_RUN_CELL,
  }
}

export function compareRowTopLevelStepCount(
  row: EvalCompareRow,
  runs: readonly EvalRunDetail[]
): number {
  let totalSteps = 0
  for (const run of runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (entry) totalSteps += entry.stepCount
  }
  return totalSteps
}

/**
 * Orders sibling runs under a Compare case row by the active column while
 * pinning the base run first. Preserves input order on ties and metadata sorts.
 */
export function sortCompareCaseSiblingRuns(
  presentRuns: readonly EvalRunDetail[],
  row: EvalCompareRow,
  sort: EvalCompareSort,
  model: EvalCompareModel,
  displayNames: ReadonlyMap<string, string>
): EvalRunDetail[] {
  if (presentRuns.length <= 1 || sort.key.startsWith('meta:')) {
    return [...presentRuns]
  }
  const mult = sort.direction === 'desc' ? -1 : 1
  const indexed = presentRuns.map((run, originalIndex) => ({
    run,
    originalIndex,
  }))
  indexed.sort((left, right) => {
    const leftBase = left.run.id === model.baseRun.id
    const rightBase = right.run.id === model.baseRun.id
    if (leftBase !== rightBase) return leftBase ? -1 : 1

    const le = row.entriesByRunID.get(left.run.id)
    const re = row.entriesByRunID.get(right.run.id)
    if (!le || !re) return left.originalIndex - right.originalIndex

    if (sort.key === 'name') {
      const ln = displayNames.get(left.run.id) ?? evalRunDisplayName(left.run)
      const rn = displayNames.get(right.run.id) ?? evalRunDisplayName(right.run)
      const cmp = ln.localeCompare(rn, undefined, { numeric: true }) * mult
      return cmp || left.originalIndex - right.originalIndex
    }

    if (sort.key.startsWith('grader:')) {
      const graderName = sort.key.slice(7)
      const lc = le.graderCells.get(graderName)
      const rc = re.graderCells.get(graderName)
      const lr = lc?.sortRank ?? null
      const rr = rc?.sortRank ?? null
      if (lr === null && rr === null) {
        return left.originalIndex - right.originalIndex
      }
      if (lr === null) return 1
      if (rr === null) return -1
      const rankDiff = (lr - rr) * mult
      if (rankDiff !== 0) return rankDiff
      const scoreDiff = ((lc?.sortScore ?? 0) - (rc?.sortScore ?? 0)) * mult
      if (scoreDiff !== 0) return scoreDiff
      return left.originalIndex - right.originalIndex
    }

    if (sort.key === 'passPowK') {
      const ls = computeCasePassPowKCell(
        le.evalCase,
        model.primaryGraderName
      ).sortScore
      const rs = computeCasePassPowKCell(
        re.evalCase,
        model.primaryGraderName
      ).sortScore
      const cmp = compareMetricNullableNumber(ls, rs, mult)
      return (cmp ?? 0) || left.originalIndex - right.originalIndex
    }

    if (sort.key === 'passAt1') {
      const cmp = compareMetricNullableNumber(
        le.primaryCell.sortScore,
        re.primaryCell.sortScore,
        mult
      )
      return (cmp ?? 0) || left.originalIndex - right.originalIndex
    }

    if (sort.key === 'steps') {
      const cmp = compareMetricNullableNumber(
        le.stepCount > 0 ? le.stepCount : null,
        re.stepCount > 0 ? re.stepCount : null,
        mult
      )
      return (cmp ?? 0) || left.originalIndex - right.originalIndex
    }

    if (sort.key === 'duration') {
      const cmp = compareMetricNullableBigInt(le.duration, re.duration, mult)
      return (cmp ?? 0) || left.originalIndex - right.originalIndex
    }

    if (sort.key === 'tools') {
      const cmp = compareMetricNullableNumber(
        le.toolCallCount > 0 || le.hasToolError ? le.toolCallCount : null,
        re.toolCallCount > 0 || re.hasToolError ? re.toolCallCount : null,
        mult
      )
      return (cmp ?? 0) || left.originalIndex - right.originalIndex
    }

    if (sort.key === 'tokens') {
      const cmp = compareMetricNullableBigInt(
        le.totalTokens,
        re.totalTokens,
        mult
      )
      return (cmp ?? 0) || left.originalIndex - right.originalIndex
    }

    if (sort.key === 'cost') {
      const comparable = model.currencyMode.kind !== 'mixed'
      const cmp = compareMetricNullableNumber(
        comparable ? le.cost : null,
        comparable ? re.cost : null,
        mult
      )
      return (cmp ?? 0) || left.originalIndex - right.originalIndex
    }

    return left.originalIndex - right.originalIndex
  })
  return indexed.map(item => item.run)
}

export function buildEvalCompareTreeRows(
  model: EvalCompareModel,
  visibleCases: readonly EvalCompareRow[],
  collapsedCaseKeys: ReadonlySet<string>,
  expandedStepRunKeys: ReadonlySet<string>,
  runColors: ReadonlyMap<string, string>,
  theme: string = '',
  collapsedStepKeys: ReadonlySet<string> = EMPTY_COLLAPSED_STEP_SET,
  sort: EvalCompareSort = defaultEvalCompareTreeSort(model)
): EvalCompareTreeRow[] {
  const drafts: DraftCompareTreeRow[] = []
  let maxTopLevelSteps = 0
  for (const r of visibleCases) {
    const rowSteps = compareRowTopLevelStepCount(r, model.runs)
    if (rowSteps > maxTopLevelSteps) maxTopLevelSteps = rowSteps
  }
  const rulerMax = maxTopLevelSteps
  const displayNames = evalRunDisplayNames(model.runs)
  const baseRun = model.runs[0]

  for (const row of visibleCases) {
    const caseKey = compareCaseRowID(row.caseID)
    const presentRuns = sortCompareCaseSiblingRuns(
      model.runs.filter(run => row.entriesByRunID.has(run.id)),
      row,
      sort,
      model,
      displayNames
    )
    const directChildCount = presentRuns.length
    const isCollapsed = directChildCount > 0 && collapsedCaseKeys.has(caseKey)

    const graderCells = new Map<string, EvalGraderCell>()
    const caseGraderTones = new Map<string, EvalCompareGraderTone>()
    for (const graderName of model.graders) {
      const colID = `grader:${graderName}`
      const cell = computeCompareCaseGraderCell(row, graderName, model)
      graderCells.set(colID, cell)
      if (cell.status === 'improved') {
        caseGraderTones.set(colID, 'improved')
      } else if (cell.status === 'regressed' || cell.dot === 'fail') {
        caseGraderTones.set(colID, 'fail')
      } else {
        caseGraderTones.set(colID, 'default')
      }
    }

    const metaCells = new Map<string, EvalTextCell>()
    for (const [key, val] of rowMetadataMap(row, model.runs).entries()) {
      metaCells.set(`meta:${key}`, {
        text: tableValuePreview(val),
        hasError: false,
        subtle: true,
      })
    }

    const baseEntry = baseRun ? row.entriesByRunID.get(baseRun.id) : undefined

    const stepCounts = presentRuns.map(
      run => row.entriesByRunID.get(run.id)!.stepCount
    )
    let totalSteps = 0
    for (const sc of stepCounts) totalSteps += sc

    const totalDuration = sumPresentBigInt(
      row,
      presentRuns,
      entry => entry.duration
    )
    const totalTools = sumPresentToolCalls(row, presentRuns)
    const totalTokens = sumPresentBigInt(
      row,
      presentRuns,
      entry => entry.totalTokens
    )
    const totalCost = sumComparableCost(row, presentRuns, model.currencyMode)
    const totalTokensText =
      totalTokens !== null ? formatEvalTokens(totalTokens) : ''
    const totalCostText =
      totalCost !== null
        ? formatEvalCost(
            totalCost.total,
            totalCost.currency,
            model.currencyMode
          )
        : ''

    const caseDot = caseTreeNodeDot(row, model)
    const caseStepsHasError = presentRuns.some(run =>
      entryHasStepError(row.entriesByRunID.get(run.id)!)
    )
    const caseStepSegments: StepsAggregateSegment[] = []
    if (totalSteps > 0) {
      for (const run of presentRuns) {
        const entry = row.entriesByRunID.get(run.id)!
        if (entry.stepCount <= 0) continue
        const runLabel = displayNames.get(run.id) ?? evalRunDisplayName(run)
        const segRunColor =
          runColors.get(run.id) ?? defaultEvalRunColor(run.id, theme, run.model)
        const segHasError = entryHasStepError(entry)
        const tickParts: CombinedErrorTickPart[] = []
        for (const res of entry.evalCase.results) {
          const weight = resultTurnCount(res)
          if (weight <= 0) continue
          tickParts.push({
            weight,
            resultID: res.id,
            options: {
              turnCount: weight,
              turnMask: res.turnMask,
              stepCount: res.stepCount,
              steps: res.steps,
              hasErrorFallback: resultHasStepError(res),
              resultID: res.id,
            },
          })
        }
        caseStepSegments.push({
          id: run.id,
          stepCount: entry.stepCount,
          color: segRunColor,
          hasError: segHasError,
          errorTicks: buildCombinedErrorTicks(tickParts),
          tooltip: `${runLabel} · ${entry.stepCount} ${entry.stepCount === 1 ? 'step' : 'steps'}${segHasError ? ' (error)' : ''}`,
        })
      }
    }
    drafts.push({
      id: caseKey,
      kind: 'case',
      caseID: row.caseID,
      runID: null,
      resultID: null,
      stepID: null,
      tooltip: null,
      qualifier: '',
      qualifierTone: 'default',
      depth: 0,
      label: row.name,
      modelLabel: null,
      isBase: false,
      stepKind: null,
      inputPreview: null,
      dot: caseDot,
      customDotColor:
        caseDot === 'fail'
          ? 'var(--color-error)'
          : caseDot === 'pass'
            ? 'var(--eval-pass-color)'
            : 'var(--color-muted)',
      localTags: row.localTags,
      hasError: caseDot === 'fail',
      toggleKey: directChildCount > 0 ? caseKey : null,
      subtreeCollapsed: isCollapsed,
      directChildCount,
      graderCells,
      graderTones: caseGraderTones,
      metaCells,
      stepsCell: EMPTY_TEXT_CELL,
      stepsBar:
        totalSteps > 0 && caseStepSegments.length > 0
          ? {
              stepCount: totalSteps,
              totalSteps,
              maxSteps: rulerMax,
              rulerMax,
              segments: caseStepSegments,
              steps: [],
              caseID: row.caseID,
              evalCaseID: row.caseID,
              resultID: null,
              runID: '',
              hasError: caseStepsHasError,
            }
          : null,
      traceRef: null,
      durationCell:
        totalDuration !== null
          ? {
              text: formatEvalCompactDuration(totalDuration),
              hasError: false,
              subtle: false,
            }
          : EMPTY_TEXT_CELL,
      toolsCell:
        totalTools !== null
          ? {
              text: totalTools.total.toLocaleString(),
              hasError: totalTools.hasError,
              subtle: false,
            }
          : EMPTY_TEXT_CELL,
      tokensCell: totalTokensText
        ? { text: totalTokensText, hasError: false, subtle: false }
        : EMPTY_TEXT_CELL,
      costCell: totalCostText
        ? { text: totalCostText, hasError: false, subtle: false }
        : EMPTY_TEXT_CELL,
      passPowKCell:
        row.passPowK !== null && row.evaluatedRuns > 0
          ? {
              dot: row.passPowK === 0 ? 'fail' : 'none',
              valueText: formatEvalPercent(row.passPowK),
              qualifier: `(${row.passedAllRuns}/${row.evaluatedRuns})`,
              sortRank: null,
              sortScore: row.passPowK,
            }
          : EMPTY_CROSS_RUN_CELL,
      passAt1Cell:
        row.passAt1 !== null
          ? {
              dot: row.passAt1 === 0 ? 'fail' : 'none',
              valueText: formatEvalPercent(row.passAt1),
              qualifier: '',
              sortRank: null,
              sortScore: row.passAt1,
            }
          : EMPTY_CROSS_RUN_CELL,
    })

    if (directChildCount === 0 || isCollapsed) continue

    const baseResults = baseEntry?.evalCase.results ?? []
    const baseRunRules = baseRun
      ? model.passRuleByRunID.get(baseRun.id)
      : undefined
    const buildRepeatGraderMap = (
      res: EvalResult,
      rules: ReadonlyMap<string, boolean> | undefined
    ) => {
      const out = new Map<string, EvalGraderCell>()
      for (const graderName of model.graders) {
        const cell = computeResultGraderCellWithDot(
          res,
          graderName,
          graderName === model.primaryGraderName,
          rules?.get(graderName) ?? false
        )
        if (cell.valueText || cell.qualifier) {
          out.set(graderName, cell)
        }
      }
      return out
    }
    const baseRepeatByOrdinal = new Map<number, Map<string, EvalGraderCell>>()
    let baseSingleRepeatGraders: Map<string, EvalGraderCell> | null = null
    if (baseResults.length === 1) {
      baseSingleRepeatGraders = buildRepeatGraderMap(
        baseResults[0]!,
        baseRunRules
      )
    } else if (baseResults.length > 1) {
      for (let bIdx = 0; bIdx < baseResults.length; bIdx++) {
        const bRes = baseResults[bIdx]!
        baseRepeatByOrdinal.set(
          (bRes.repeatIndex ?? bIdx) + 1,
          buildRepeatGraderMap(bRes, baseRunRules)
        )
      }
    }

    for (const run of presentRuns) {
      const entry = row.entriesByRunID.get(run.id)!
      const runKey = compareRunRowID(row.caseID, run.id)
      const results = entry.evalCase.results
      const hasRepeats = results.length > 1
      const steps = entry.steps
      const stepCount = entry.stepCount
      const runExpandable = hasRepeats || stepCount > 0
      const runExpanded = runExpandable && expandedStepRunKeys.has(runKey)
      const runColor =
        runColors.get(run.id) ?? defaultEvalRunColor(run.id, theme, run.model)
      const isBaseRun = run.id === model.baseRun.id

      const costText = formatEvalCost(
        entry.cost,
        entry.costCurrency ?? run.costCurrency,
        model.currencyMode
      )
      const singleResultID = results.length === 1 ? results[0].id : null
      const runFailed =
        entry.outcome === 'fail' ||
        entry.primaryCell.dot === 'fail' ||
        entry.evalCase.hasError ||
        results.some(res => res.hasError)
      const runRules = model.passRuleByRunID.get(run.id)
      const primaryHasPassRule =
        model.primaryGraderName !== null &&
        (runRules?.get(model.primaryGraderName) ?? false)

      const runGraders = new Map<string, EvalGraderCell>()
      const runGraderTones = new Map<string, EvalCompareGraderTone>()
      for (const graderName of model.graders) {
        const colID = `grader:${graderName}`
        const cell = entry.graderCells.get(graderName)
        if (cell) runGraders.set(colID, cell)
        const baseCell = isBaseRun
          ? undefined
          : baseEntry?.graderCells.get(graderName)
        runGraderTones.set(
          colID,
          compareChildGraderTone(baseCell, cell, {
            isBase: isBaseRun,
            isPrimary: graderName === model.primaryGraderName,
            targetHasError: runFailed,
          })
        )
      }

      drafts.push({
        id: runKey,
        kind: 'run',
        caseID: row.caseID,
        runID: run.id,
        resultID: singleResultID,
        stepID: null,
        tooltip: null,
        qualifier: '',
        qualifierTone: 'default',
        depth: 1,
        label: displayNames.get(run.id) ?? evalRunDisplayName(run),
        modelLabel: evalRunModelQualifier(run),
        isBase: run.id === model.baseRun.id,
        stepKind: null,
        inputPreview: null,
        dot: runFailed ? 'fail' : 'none',
        customDotColor: runColor,
        hasError: runFailed,
        toggleKey: runExpandable ? runKey : null,
        subtreeCollapsed: runExpandable && !runExpanded,
        directChildCount: hasRepeats ? results.length : stepCount,
        graderCells: runGraders,
        graderTones: runGraderTones,
        metaCells: new Map(),
        stepsCell: EMPTY_TEXT_CELL,
        stepsBar: hasRepeats
          ? (() => {
              const runSegments =
                stepCount > 0 ? buildTrialStepSegments(results, runColor) : []
              return stepCount > 0 && runSegments.length > 0
                ? {
                    stepCount,
                    totalSteps: stepCount,
                    maxSteps: rulerMax,
                    rulerMax,
                    segments: runSegments,
                    steps: [],
                    caseID: row.caseID,
                    evalCaseID: entry.evalCase.id,
                    resultID: null,
                    runID: run.id,
                    hasError: entryHasStepError(entry),
                  }
                : null
            })()
          : stepCount > 0
            ? {
                stepCount,
                totalSteps: stepCount,
                maxSteps: rulerMax,
                rulerMax,
                steps: steps.map(stItem => stItem.step),
                turnCount: stepCount,
                turnMask:
                  results.length === 1 ? results[0]?.turnMask : undefined,
                caseID: row.caseID,
                evalCaseID: entry.evalCase.id,
                resultID: singleResultID,
                runID: run.id,
                hasError:
                  results.length === 1
                    ? results[0]!.hasToolError || results[0]!.hasError
                    : entry.hasToolError ||
                      entry.evalCase.hasError ||
                      results.some(res => res.hasToolError || res.hasError),
              }
            : null,
        traceRef:
          entry.traceRefs.length === 1
            ? {
                traceId: entry.traceRefs[0]!.traceId,
                spanId: entry.traceRefs[0]!.spanId,
              }
            : null,
        durationCell: {
          text:
            entry.duration !== null
              ? formatEvalCompactDuration(entry.duration)
              : '',
          hasError: false,
          subtle: true,
        },
        toolsCell:
          entry.toolCallCount > 0 || entry.hasToolError
            ? {
                text: String(entry.toolCallCount),
                hasError: entry.hasToolError,
                subtle: true,
              }
            : EMPTY_TEXT_CELL,
        tokensCell: {
          text: formatEvalTokens(entry.totalTokens),
          hasError: false,
          subtle: true,
        },
        costCell: {
          text: costText,
          hasError: false,
          subtle: true,
        },
        passPowKCell: EMPTY_CROSS_RUN_CELL,
        passAt1Cell: EMPTY_CROSS_RUN_CELL,
      })

      if (runExpanded && hasRepeats) {
        const sortedResults = sortEvalCaseResults(
          results,
          sort,
          model.primaryGraderName,
          runRules ?? new Map(),
          model.currencyMode
        )
        for (const { result: res, originalIndex: rIdx } of sortedResults) {
          const repKey = compareRepeatRowID(row.caseID, run.id, res.id)
          const repStepCount = resultTurnCount(res)
          const repExpanded =
            repStepCount > 0 && expandedStepRunKeys.has(repKey)

          const repDot = resultOutcomeDot(
            res,
            model.primaryGraderName,
            primaryHasPassRule
          )
          const repFailed = repDot === 'fail' || res.hasError
          const repOrdinal = (res.repeatIndex ?? rIdx) + 1
          const baseRepeatCells = isBaseRun
            ? undefined
            : (baseRepeatByOrdinal.get(repOrdinal) ??
              baseSingleRepeatGraders ??
              undefined)

          const repGraders = new Map<string, EvalGraderCell>()
          const repGraderTones = new Map<string, EvalCompareGraderTone>()
          for (const graderName of model.graders) {
            const colID = `grader:${graderName}`
            const hasPassRule = runRules?.get(graderName) ?? false
            const isPrimary = graderName === model.primaryGraderName
            const cell = computeResultGraderCell(
              res,
              graderName,
              isPrimary,
              hasPassRule
            )
            const cellWithDot = computeResultGraderCellWithDot(
              res,
              graderName,
              isPrimary,
              hasPassRule
            )
            if (cell.valueText || cell.qualifier) {
              repGraders.set(colID, cell)
            }
            repGraderTones.set(
              colID,
              compareChildGraderTone(
                baseRepeatCells?.get(graderName),
                cellWithDot,
                {
                  isBase: isBaseRun,
                  isPrimary,
                  targetHasError: repFailed,
                }
              )
            )
          }

          const repCostText = formatEvalCost(
            res.cost,
            res.costCurrency ?? run.costCurrency,
            model.currencyMode
          )

          drafts.push({
            id: repKey,
            kind: 'repeat',
            caseID: row.caseID,
            runID: run.id,
            resultID: res.id,
            stepID: null,
            tooltip: null,
            qualifier: '',
            qualifierTone: 'default',
            depth: 2,
            label: `Trial ${repOrdinal}`,
            modelLabel: null,
            isBase: false,
            stepKind: null,
            inputPreview: null,
            dot: repDot,
            customDotColor: undefined,
            hasError: repFailed,
            toggleKey: repStepCount > 0 ? repKey : null,
            subtreeCollapsed: repStepCount > 0 && !repExpanded,
            directChildCount: repStepCount,
            graderCells: repGraders,
            graderTones: repGraderTones,
            metaCells: new Map(),
            stepsCell: EMPTY_TEXT_CELL,
            stepsBar:
              repStepCount > 0
                ? {
                    stepCount: repStepCount,
                    totalSteps: repStepCount,
                    maxSteps: rulerMax,
                    rulerMax,
                    steps: res.steps,
                    turnCount: repStepCount,
                    turnMask: res.turnMask,
                    caseID: row.caseID,
                    evalCaseID: entry.evalCase.id,
                    resultID: res.id,
                    runID: run.id,
                    hasError: res.hasToolError || res.hasError,
                  }
                : null,
            traceRef: atomicTraceRef(res),
            durationCell: {
              text:
                res.duration !== null
                  ? formatEvalCompactDuration(res.duration)
                  : '',
              hasError: false,
              subtle: true,
            },
            toolsCell:
              res.toolCallCount > 0 || res.hasToolError
                ? {
                    text: String(res.toolCallCount),
                    hasError: res.hasToolError,
                    subtle: true,
                  }
                : EMPTY_TEXT_CELL,
            tokensCell: {
              text: formatEvalTokens(res.totalTokens),
              hasError: false,
              subtle: true,
            },
            costCell: {
              text: repCostText,
              hasError: false,
              subtle: true,
            },
            passPowKCell: EMPTY_CROSS_RUN_CELL,
            passAt1Cell: EMPTY_CROSS_RUN_CELL,
          })

          if (repExpanded && res.steps.length > 0) {
            const visibleNodes = collectVisibleEvalStepNodes(res.steps, step =>
              collapsedStepKeys.has(
                compareStepRowID(row.caseID, run.id, res.id, step.id)
              )
            )
            for (const node of visibleNodes) {
              drafts.push(
                buildCompareStepDraftRow(
                  node,
                  row.caseID,
                  run,
                  res.id,
                  null,
                  3,
                  runColor,
                  model.currencyMode
                )
              )
            }
          }
        }
      } else if (runExpanded && steps.length > 0) {
        for (let rIdx = 0; rIdx < results.length; rIdx++) {
          const res = results[rIdx]!
          const visibleNodes = collectVisibleEvalStepNodes(res.steps, step =>
            collapsedStepKeys.has(
              compareStepRowID(row.caseID, run.id, res.id, step.id)
            )
          )
          for (const node of visibleNodes) {
            drafts.push(
              buildCompareStepDraftRow(
                node,
                row.caseID,
                run,
                res.id,
                null,
                2,
                runColor,
                model.currencyMode
              )
            )
          }
        }
      }
    }
  }

  const connectors = buildTreeConnectorMeta(drafts)
  return drafts.map((draft, idx) => {
    const { directChildCount: _directChildCount, ...rest } = draft
    return {
      ...rest,
      tree: connectors[idx]!,
    }
  })
}

export function expandableCompareStepKeys(
  model: EvalCompareModel,
  visibleCases: readonly EvalCompareRow[]
): string[] {
  const keys: string[] = []
  for (const row of visibleCases) {
    for (const run of model.runs) {
      const entry = row.entriesByRunID.get(run.id)
      if (entry && (entry.stepCount > 0 || entry.evalCase.results.length > 1)) {
        keys.push(compareRunRowID(row.caseID, run.id))
      }
    }
  }
  return keys
}

export function expandableCompareCaseKeys(
  model: EvalCompareModel,
  visibleCases: readonly EvalCompareRow[]
): string[] {
  const keys: string[] = []
  for (const row of visibleCases) {
    if (model.runs.some(run => row.entriesByRunID.has(run.id))) {
      keys.push(compareCaseRowID(row.caseID))
    }
  }
  return keys
}

function formatCompactDurationRange(minD: bigint, maxD: bigint): string {
  const minStr = formatEvalCompactDuration(minD)
  const maxStr = formatEvalCompactDuration(maxD)
  if (minStr === maxStr) return minStr
  const minMatch = minStr.match(/^(.+)\s+([a-zµ]+)$/i)
  const maxMatch = maxStr.match(/^(.+)\s+([a-zµ]+)$/i)
  if (minMatch && maxMatch && minMatch[2] === maxMatch[2]) {
    return `${minMatch[1]}-${maxMatch[1]} ${minMatch[2]}`
  }
  return `${minStr} - ${maxStr}`
}

type CrossRunFooterSummary = {
  readonly passPowKText: string
  readonly passAt1Text: string
}

function computeCrossRunFooterSummary(
  visibleCases: readonly EvalCompareRow[]
): CrossRunFooterSummary {
  let passPowKSum = 0
  let passPowKCount = 0
  let passAt1Sum = 0
  let passAt1Count = 0

  for (const row of visibleCases) {
    if (row.passPowK !== null && isFiniteEvalNumber(row.passPowK)) {
      passPowKSum += row.passPowK
      passPowKCount++
    }
    if (row.passAt1 !== null && isFiniteEvalNumber(row.passAt1)) {
      passAt1Sum += row.passAt1
      passAt1Count++
    }
  }

  return {
    passPowKText:
      passPowKCount > 0 ? formatEvalPercent(passPowKSum / passPowKCount) : '',
    passAt1Text:
      passAt1Count > 0 ? formatEvalPercent(passAt1Sum / passAt1Count) : '',
  }
}

export function computeCompareFooterTotals(
  model: EvalCompareModel,
  visibleCases: readonly EvalCompareRow[]
): EvalCompareFooterTotals {
  const graderCells = new Map<string, EvalGraderCell>()
  if (visibleCases.length === 0) {
    return {
      caseCount: 0,
      graderCells,
      passPowKText: '',
      passAt1Text: '',
      durationText: '',
      toolsText: '',
      tokensText: '',
      costText: '',
    }
  }

  const crossRunFooter = computeCrossRunFooterSummary(visibleCases)

  if (model.runs.length !== 2) {
    for (const graderName of model.graders) {
      const means: number[] = []
      for (const run of model.runs) {
        let sum = 0
        let count = 0
        for (const row of visibleCases) {
          const cell = row.entriesByRunID
            .get(run.id)
            ?.graderCells.get(graderName)
          if (cell && cell.valueText !== '' && cell.sortScore !== null) {
            sum += cell.sortScore
            count++
          }
        }
        if (count > 0) means.push(sum / count)
      }
      if (means.length > 0) {
        const minM = Math.min(...means)
        const maxM = Math.max(...means)
        graderCells.set(`grader:${graderName}`, {
          dot: 'none',
          valueText: `${formatEvalScore(minM)} to ${formatEvalScore(maxM)}`,
          qualifier: '',
          sortRank: null,
          sortScore: null,
        })
      }
    }

    const runDurations: bigint[] = []
    const runTools: number[] = []
    const runTokens: bigint[] = []
    const runCosts: number[] = []
    const costCurrencies = new Set<string>()

    for (const run of model.runs) {
      let durSum = 0n
      let anyDur = false
      let toolSum = 0
      let anyTool = false
      let tokSum = 0n
      let anyTok = false
      let costSum = 0
      let anyCost = false

      for (const row of visibleCases) {
        const entry = row.entriesByRunID.get(run.id)
        if (!entry) continue
        if (entry.duration !== null) {
          durSum += entry.duration
          anyDur = true
        }
        if (entry.toolCallCount > 0 || entry.hasToolError) {
          toolSum += entry.toolCallCount
          anyTool = true
        }
        if (entry.totalTokens !== null) {
          tokSum += entry.totalTokens
          anyTok = true
        }
        if (isFiniteEvalNumber(entry.cost)) {
          costSum += entry.cost
          anyCost = true
          const cur = (entry.costCurrency ?? run.costCurrency)?.trim()
          if (cur) costCurrencies.add(cur)
        } else {
          const cur = (entry.costCurrency ?? run.costCurrency)?.trim()
          if (cur) costCurrencies.add(cur)
        }
      }

      if (anyDur) runDurations.push(durSum)
      if (anyTool) runTools.push(toolSum)
      if (anyTok) runTokens.push(tokSum)
      if (anyCost && Number.isFinite(costSum)) runCosts.push(costSum)
    }

    let durationText = ''
    if (runDurations.length > 0) {
      let minD = runDurations[0]!
      let maxD = runDurations[0]!
      for (const d of runDurations) {
        if (d < minD) minD = d
        if (d > maxD) maxD = d
      }
      durationText = formatCompactDurationRange(minD, maxD)
    }

    let toolsText = ''
    if (runTools.length > 0) {
      const minT = Math.min(...runTools)
      const maxT = Math.max(...runTools)
      toolsText = minT === maxT ? String(minT) : `${minT}-${maxT}`
    }

    let tokensText = ''
    if (runTokens.length > 0) {
      let minTok = runTokens[0]!
      let maxTok = runTokens[0]!
      for (const tok of runTokens) {
        if (tok < minTok) minTok = tok
        if (tok > maxTok) maxTok = tok
      }
      const minStr = formatEvalTokens(minTok)
      const maxStr = formatEvalTokens(maxTok)
      tokensText = minStr === maxStr ? minStr : `${minStr}-${maxStr}`
    }

    let costText = ''
    const fallbackCurrency =
      model.currencyMode.kind === 'single'
        ? model.currencyMode.currency
        : (model.baseRun.costCurrency ?? null)
    const sharedCurrency =
      costCurrencies.size === 1 ? [...costCurrencies][0]! : fallbackCurrency
    if (
      runCosts.length > 0 &&
      model.currencyMode.kind !== 'mixed' &&
      costCurrencies.size <= 1
    ) {
      const minC = Math.min(...runCosts)
      const maxC = Math.max(...runCosts)
      const minStr = formatEvalCost(minC, sharedCurrency, model.currencyMode)
      const maxStr = formatEvalCost(maxC, sharedCurrency, model.currencyMode)
      costText = minStr === maxStr ? minStr : `${minStr}-${maxStr}`
    }

    return {
      caseCount: visibleCases.length,
      graderCells,
      passPowKText: crossRunFooter.passPowKText,
      passAt1Text: crossRunFooter.passAt1Text,
      durationText,
      toolsText,
      tokensText,
      costText,
    }
  }

  const baseRun = model.runs[0]
  const candRun = model.runs[1]

  for (const graderName of model.graders) {
    let bSum = 0
    let bScoreCount = 0
    let bPass = 0
    let cSum = 0
    let cScoreCount = 0
    let cPass = 0
    const hasPassRule =
      (model.passRuleByRunID.get(baseRun.id)?.get(graderName) ?? false) ||
      (model.passRuleByRunID.get(candRun.id)?.get(graderName) ?? false)

    for (const row of visibleCases) {
      const bCell = row.entriesByRunID
        .get(baseRun.id)
        ?.graderCells.get(graderName)
      if (bCell) {
        if (bCell.valueText !== '' && bCell.sortScore !== null) {
          bSum += bCell.sortScore
          bScoreCount++
        }
        if (bCell.dot === 'pass') bPass++
      }
      const cCell = row.entriesByRunID
        .get(candRun.id)
        ?.graderCells.get(graderName)
      if (cCell) {
        if (cCell.valueText !== '' && cCell.sortScore !== null) {
          cSum += cCell.sortScore
          cScoreCount++
        }
        if (cCell.dot === 'pass') cPass++
      }
    }

    const diff =
      bScoreCount > 0 && cScoreCount > 0
        ? cSum / cScoreCount - bSum / bScoreCount
        : null

    if (diff === null && !hasPassRule) continue

    const dot: EvalSemanticDot =
      diff !== null
        ? diff > 0.005
          ? 'pass'
          : diff < -0.005
            ? 'fail'
            : cPass < bPass
              ? 'fail'
              : cPass > bPass
                ? 'pass'
                : hasPassRule &&
                    bPass === visibleCases.length &&
                    cPass === visibleCases.length
                  ? 'pass'
                  : hasPassRule && bPass === 0 && cPass === 0
                    ? 'fail'
                    : hasPassRule
                      ? 'warn'
                      : 'none'
        : cPass < bPass
          ? 'fail'
          : cPass > bPass
            ? 'pass'
            : 'warn'

    graderCells.set(`grader:${graderName}`, {
      dot,
      valueText: diff !== null ? formatSignedScoreDelta(diff) : '',
      qualifier: hasPassRule ? `[${bPass} to ${cPass} pass]` : '',
      sortRank: null,
      sortScore: diff,
    })
  }

  let durDiff = 0n
  let anyDur = false
  let toolDiff = 0
  let anyTools = false
  let tokDiff = 0n
  let anyTok = false
  let costDiff = 0
  let anyCost = false

  for (const row of visibleCases) {
    const b = row.entriesByRunID.get(baseRun.id)
    const c = row.entriesByRunID.get(candRun.id)
    if (!b || !c) continue
    if (b.duration !== null && c.duration !== null) {
      durDiff += c.duration - b.duration
      anyDur = true
    }
    if (
      b.toolCallCount > 0 ||
      b.hasToolError ||
      c.toolCallCount > 0 ||
      c.hasToolError
    ) {
      toolDiff += c.toolCallCount - b.toolCallCount
      anyTools = true
    }
    if (b.totalTokens !== null && c.totalTokens !== null) {
      tokDiff += c.totalTokens - b.totalTokens
      anyTok = true
    }
    if (
      isFiniteEvalNumber(b.cost) &&
      isFiniteEvalNumber(c.cost) &&
      model.currencyMode.kind !== 'mixed'
    ) {
      costDiff += c.cost - b.cost
      anyCost = true
    }
  }

  const singleCurrency =
    model.currencyMode.kind === 'single' ? model.currencyMode.currency : null

  return {
    caseCount: visibleCases.length,
    graderCells,
    passPowKText: crossRunFooter.passPowKText,
    passAt1Text: crossRunFooter.passAt1Text,
    durationText: anyDur ? (formatDurationDelta(0n, durDiff)?.text ?? '') : '',
    toolsText: anyTools ? (formatCountDelta(0, toolDiff)?.text ?? '') : '',
    tokensText: anyTok ? (formatTokenDelta(0n, tokDiff)?.text ?? '') : '',
    costText:
      anyCost && Number.isFinite(costDiff)
        ? (formatCostDelta(
            0,
            singleCurrency,
            costDiff,
            singleCurrency,
            model.currencyMode
          )?.text ?? '')
        : '',
  }
}

type ParsedCompareRowID =
  | { readonly kind: 'case'; readonly caseID: string }
  | { readonly kind: 'run'; readonly caseID: string; readonly runID: string }
  | {
      readonly kind: 'repeat'
      readonly caseID: string
      readonly runID: string
      readonly resultID: string
    }
  | {
      readonly kind: 'step'
      readonly caseID: string
      readonly runID: string
      readonly resultID: string
      readonly stepID: string
    }

export function parseCompareRowID(
  rowID: string | null | undefined
): ParsedCompareRowID | null {
  if (!rowID) return null
  const parts = rowID.split(':')
  if (parts[0] === 'case' && parts.length === 2) {
    const caseID = decodeEvalKeySegment(parts[1]!)
    return caseID !== null ? { kind: 'case', caseID } : null
  }
  if (parts[0] !== 'run') return null
  if (parts.length === 3) {
    const caseID = decodeEvalKeySegment(parts[1]!)
    const runID = decodeEvalKeySegment(parts[2]!)
    return caseID !== null && runID !== null
      ? { kind: 'run', caseID, runID }
      : null
  }
  if (parts.length === 5 && parts[3] === 'res') {
    const caseID = decodeEvalKeySegment(parts[1]!)
    const runID = decodeEvalKeySegment(parts[2]!)
    const resultID = decodeEvalKeySegment(parts[4]!)
    return caseID !== null && runID !== null && resultID !== null
      ? { kind: 'repeat', caseID, runID, resultID }
      : null
  }
  if (parts.length === 7 && parts[3] === 'res' && parts[5] === 'step') {
    const caseID = decodeEvalKeySegment(parts[1]!)
    const runID = decodeEvalKeySegment(parts[2]!)
    const resultID = decodeEvalKeySegment(parts[4]!)
    const stepID = decodeEvalKeySegment(parts[6]!)
    if (
      caseID === null ||
      runID === null ||
      resultID === null ||
      stepID === null
    ) {
      return null
    }
    return {
      kind: 'step',
      caseID,
      runID,
      resultID,
      stepID,
    }
  }
  return null
}

export function resolveCompareSelection(
  model: EvalCompareModel | null,
  selectedRowID: string | null
): EvalCompareSelectionResolution | null {
  if (!model || !selectedRowID) return null
  const parsed = parseCompareRowID(selectedRowID)
  if (!parsed) return null

  if (parsed.kind === 'case') {
    const row = model.rows.find(r => r.caseID === parsed.caseID)
    return row ? { kind: 'compare', row } : null
  }

  const run = model.runs.find(r => r.id === parsed.runID)
  if (!run) return null
  const row = model.rows.find(r => r.caseID === parsed.caseID)
  const caseIndex = run.cases.findIndex(c =>
    row
      ? compareCaseKey(c) === row.compareKey || c.id === parsed.caseID
      : c.id === parsed.caseID
  )
  if (caseIndex === -1) return null
  const evalCase = run.cases[caseIndex]

  if (parsed.kind === 'run') {
    return {
      kind: 'detail',
      selection: {
        kind: 'case',
        run,
        evalCase,
        caseIndex,
      },
    }
  }

  const resultIdx = evalCase.results.findIndex(r => r.id === parsed.resultID)
  const result = resultIdx >= 0 ? evalCase.results[resultIdx] : undefined
  if (!result) return null

  if (parsed.kind === 'repeat') {
    return {
      kind: 'detail',
      selection: {
        kind: 'repeat',
        run,
        evalCase,
        caseIndex,
        result,
        repeatIndex: result.repeatIndex ?? resultIdx,
      },
    }
  }

  const stepIdx = result.steps.findIndex(s => s.id === parsed.stepID)
  const step = stepIdx >= 0 ? result.steps[stepIdx] : undefined
  if (!step) return null

  return {
    kind: 'detail',
    selection: {
      kind: 'step',
      run,
      evalCase,
      caseIndex,
      result,
      repeatIndex: result.repeatIndex ?? resultIdx,
      step,
      stepIndex: stepIdx,
    },
  }
}

export function caseIDFromCompareRowID(rowID: string | null): string | null {
  return parseCompareRowID(rowID)?.caseID ?? null
}

/**
 * Pick the single non-base target run for Compare Detail from selectedRowID.
 * Selecting a non-base run, repeat, or step row picks that run. Selecting a case or Base
 * row defaults to the first regressed non-base run, or the first non-base run.
 */
export function resolveCompareTargetRunID(
  model: EvalCompareModel | null,
  selectedRowID: string | null
): string | null {
  if (!model || model.targetRuns.length === 0) return null
  const parsed = parseCompareRowID(selectedRowID)
  const caseID = parsed?.caseID ?? model.rows[0]?.caseID ?? null
  const row = caseID
    ? model.rows.find(candidate => candidate.caseID === caseID)
    : model.rows[0]
  if (
    parsed &&
    (parsed.kind === 'run' ||
      parsed.kind === 'repeat' ||
      parsed.kind === 'step') &&
    parsed.runID !== model.baseRun.id &&
    model.targetRuns.some(run => run.id === parsed.runID) &&
    (!row || row.entriesByRunID.has(parsed.runID))
  ) {
    return parsed.runID
  }
  if (row) {
    const regressedSet = new Set(row.regressedRunIDs)
    const firstRegressed = model.targetRuns.find(run =>
      regressedSet.has(run.id)
    )
    if (firstRegressed) return firstRegressed.id
    const firstPresent = model.targetRuns.find(run =>
      row.entriesByRunID.has(run.id)
    )
    if (firstPresent) return firstPresent.id
  }
  return model.targetRuns[0]?.id ?? null
}

/** Scope a compare model to Base plus at most one target run for Detail. */
export function scopeEvalCompareModel(
  model: EvalCompareModel | null,
  targetRunID: string | null
): EvalCompareModel | null {
  if (!model) return null
  if (model.targetRuns.length === 0) return model
  const chosenTarget =
    (targetRunID
      ? model.targetRuns.find(run => run.id === targetRunID)
      : undefined) ?? model.targetRuns[0]
  if (!chosenTarget) return model
  if (
    model.targetRuns.length === 1 &&
    model.targetRuns[0]?.id === chosenTarget.id
  ) {
    return model
  }
  return buildEvalComparison(model.baseRun, [chosenTarget])
}

export function serializeEvalComparisonJSON(
  model: EvalCompareModel,
  row: EvalCompareRow
): string {
  const runsJSON = model.runs.map(run => {
    const entry = row.entriesByRunID.get(run.id)
    return formatJsonObject([
      ['runID', JSON.stringify(run.id)],
      ['name', JSON.stringify(run.name)],
      ['role', JSON.stringify(run.id === model.baseRun.id ? 'base' : 'target')],
      [
        'primaryDelta',
        serializeNullableString(entry?.primaryDelta?.text ?? null),
      ],
      ['case', entry ? serializeCaseJSON(entry.evalCase) : 'null'],
    ])
  })

  const raw = formatJsonObject([
    ['caseID', JSON.stringify(row.caseID)],
    ['sourceCaseID', serializeNullableString(row.sourceCaseID)],
    ['caseName', JSON.stringify(row.name)],
    ['baseRunID', JSON.stringify(model.baseRun.id)],
    ['input', serializeOptionalAttribute(row.input)],
    ['target', serializeOptionalAttribute(row.target)],
    ['runs', `[${runsJSON.join(',')}]`],
  ])
  return JSON.stringify(JSON.parse(raw), null, 2)
}

export function evalComparisonDownloadFilename(row: EvalCompareRow): string {
  return `eval-compare-${row.caseID}.json`
}

export type EvalCompareBaseSwapResult = {
  readonly baseRunID: string
  readonly targetRunIDs: string[]
}

/** Swap nextBaseRunID into baseRunID while moving the previous base into targetRunIDs. */
export function swapCompareBase(
  baseRunID: string,
  targetRunIDs: readonly string[],
  nextBaseRunID: string
): EvalCompareBaseSwapResult {
  const idx = targetRunIDs.indexOf(nextBaseRunID)
  if (nextBaseRunID === baseRunID || idx === -1) {
    return { baseRunID, targetRunIDs: [...targetRunIDs] }
  }
  const nextTargets = [...targetRunIDs]
  nextTargets[idx] = baseRunID
  return { baseRunID: nextBaseRunID, targetRunIDs: nextTargets }
}

/** Uncheck runID from Compare, promoting the first remaining target when unchecking base. */
export function uncheckCompareRun(
  baseRunID: string,
  targetRunIDs: readonly string[],
  runID: string
): EvalCompareBaseSwapResult {
  if (runID !== baseRunID) {
    return {
      baseRunID,
      targetRunIDs: targetRunIDs.filter(id => id !== runID),
    }
  }
  if (targetRunIDs.length === 0) {
    return { baseRunID, targetRunIDs: [] }
  }
  return {
    baseRunID: targetRunIDs[0]!,
    targetRunIDs: targetRunIDs.slice(1),
  }
}

// Re-export helpers for direct unit testing or callers when inspecting tree metrics.
export { sumCaseCost, sumCaseDuration, sumCaseTokens }
