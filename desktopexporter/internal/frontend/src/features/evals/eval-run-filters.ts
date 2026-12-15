import type { EvalRunSummary, EvalTagFacet } from '@/types/eval-types'
import {
  collectLocalAnnotationFacets,
  hasNonEmptyLocalNote,
  type EvalLocalAnnotationFacets,
} from './eval-annotations'
import {
  compareReasoningLevels,
  extractEvalRunReasoningEffort,
} from './eval-overview'

export type EvalRunFacetCount = {
  readonly value: string
  readonly count: number
}

export type EvalRunSummaryFilterFacets = {
  readonly datasetCounts: ReadonlyMap<string, number>
  readonly models: readonly EvalRunFacetCount[]
  readonly agents: readonly EvalRunFacetCount[]
  readonly sources: readonly EvalRunFacetCount[]
  readonly reasoningEfforts: readonly EvalRunFacetCount[]
  readonly promptVariants: readonly EvalRunFacetCount[]
  readonly localTags: EvalLocalAnnotationFacets
}

export type EvalRunSummaryFilterCriteria = {
  readonly models: ReadonlySet<string>
  readonly agents: ReadonlySet<string>
  readonly sources: ReadonlySet<string>
  readonly reasoningLevels?: ReadonlySet<string>
  readonly promptVariants?: ReadonlySet<string>
  readonly localTags: ReadonlySet<string>
  readonly hasNote: boolean
}

function incrementFacetCount(
  counts: Map<string, number>,
  raw: string | null | undefined
): void {
  const trimmed = raw?.trim() ?? ''
  if (!trimmed) return
  counts.set(trimmed, (counts.get(trimmed) ?? 0) + 1)
}

function sortFacetCounts(counts: Map<string, number>): EvalRunFacetCount[] {
  const items: EvalRunFacetCount[] = []
  for (const [value, count] of counts.entries()) {
    items.push({ value, count })
  }
  items.sort((a, b) => {
    if (a.count !== b.count) return b.count - a.count
    return a.value.localeCompare(b.value, undefined, { numeric: true })
  })
  return items
}

function sortReasoningFacetCounts(
  counts: Map<string, number>
): EvalRunFacetCount[] {
  const items: EvalRunFacetCount[] = []
  for (const [value, count] of counts.entries()) {
    items.push({ value, count })
  }
  items.sort((a, b) => compareReasoningLevels(a.value, b.value))
  return items
}

export function collectEvalRunSummaryFacets(
  runs: readonly EvalRunSummary[]
): EvalRunSummaryFilterFacets {
  const datasetCounts = new Map<string, number>()
  const modelCounts = new Map<string, number>()
  const agentCounts = new Map<string, number>()
  const sourceCounts = new Map<string, number>()
  const reasoningCounts = new Map<string, number>()
  const promptCounts = new Map<string, number>()

  for (const run of runs) {
    incrementFacetCount(datasetCounts, run.dataset)
    incrementFacetCount(modelCounts, run.model)
    incrementFacetCount(agentCounts, run.agent)
    incrementFacetCount(sourceCounts, run.source)
    incrementFacetCount(reasoningCounts, extractEvalRunReasoningEffort(run))
    incrementFacetCount(promptCounts, run.promptVariant)
  }

  return {
    datasetCounts,
    models: sortFacetCounts(modelCounts),
    agents: sortFacetCounts(agentCounts),
    sources: sortFacetCounts(sourceCounts),
    reasoningEfforts: sortReasoningFacetCounts(reasoningCounts),
    promptVariants: sortFacetCounts(promptCounts),
    localTags: collectLocalAnnotationFacets(runs),
  }
}

export function mergeSelectedRunFacetCounts(
  facets: readonly EvalRunFacetCount[],
  selected: ReadonlySet<string>
): readonly EvalRunFacetCount[] {
  if (selected.size === 0) return facets
  const present = new Set<string>()
  for (const item of facets) {
    present.add(item.value)
  }
  const missing: EvalRunFacetCount[] = []
  for (const value of selected) {
    if (!present.has(value)) {
      missing.push({ value, count: 0 })
    }
  }
  if (missing.length === 0) return facets
  missing.sort((a, b) =>
    a.value.localeCompare(b.value, undefined, { numeric: true })
  )
  return [...facets, ...missing]
}

export function mergeSelectedRunTagFacets(
  facets: readonly EvalTagFacet[],
  selected: ReadonlySet<string>
): readonly EvalTagFacet[] {
  if (selected.size === 0) return facets
  const present = new Set<string>()
  for (const item of facets) {
    present.add(item.tag)
  }
  const missing: EvalTagFacet[] = []
  for (const tag of selected) {
    if (!present.has(tag)) {
      missing.push({ tag, count: 0 })
    }
  }
  if (missing.length === 0) return facets
  missing.sort((a, b) => a.tag.localeCompare(b.tag))
  return [...facets, ...missing]
}

export function hasActiveRunSummaryFilters(
  criteria: EvalRunSummaryFilterCriteria
): boolean {
  return (
    criteria.models.size > 0 ||
    criteria.agents.size > 0 ||
    criteria.sources.size > 0 ||
    (criteria.reasoningLevels?.size ?? 0) > 0 ||
    (criteria.promptVariants?.size ?? 0) > 0 ||
    criteria.localTags.size > 0 ||
    criteria.hasNote
  )
}

export function filterEvalRunSummaries(
  runs: readonly EvalRunSummary[],
  criteria: EvalRunSummaryFilterCriteria
): EvalRunSummary[] {
  if (!hasActiveRunSummaryFilters(criteria)) {
    return [...runs]
  }
  const matched: EvalRunSummary[] = []
  for (const run of runs) {
    if (criteria.models.size > 0) {
      const model = run.model?.trim() ?? ''
      if (!model || !criteria.models.has(model)) continue
    }
    if (criteria.agents.size > 0) {
      const agent = run.agent?.trim() ?? ''
      if (!agent || !criteria.agents.has(agent)) continue
    }
    if (criteria.sources.size > 0) {
      const source = run.source.trim()
      if (!source || !criteria.sources.has(source)) continue
    }
    if (criteria.reasoningLevels && criteria.reasoningLevels.size > 0) {
      const effort = extractEvalRunReasoningEffort(run)
      if (!effort || !criteria.reasoningLevels.has(effort)) continue
    }
    if (criteria.promptVariants && criteria.promptVariants.size > 0) {
      const prompt = run.promptVariant?.trim() ?? ''
      if (!prompt || !criteria.promptVariants.has(prompt)) continue
    }
    if (criteria.localTags.size > 0 || criteria.hasNote) {
      const matchesNote =
        criteria.hasNote && hasNonEmptyLocalNote(run.localNote)
      const matchesTag =
        criteria.localTags.size > 0 &&
        (run.localTags ?? []).some(raw => criteria.localTags.has(raw.trim()))
      if (!matchesNote && !matchesTag) continue
    }
    matched.push(run)
  }
  return matched
}
