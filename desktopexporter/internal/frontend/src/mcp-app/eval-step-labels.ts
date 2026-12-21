import type { EvalStepChartBar } from '@/features/evals/Detail/eval-step-chart'
import {
  MODEL_WRAPPER_TOKENS,
  tokenizeModelIdentifier,
} from '@/features/evals/eval-format'
import { isModelStepKind } from '@/features/evals/eval-steps'

export function hasBalancedParens(value: string): boolean {
  let depth = 0
  for (let i = 0; i < value.length; i += 1) {
    const ch = value[i]
    if (ch === '(') depth += 1
    else if (ch === ')') {
      depth -= 1
      if (depth < 0) return false
    }
  }
  return depth === 0
}

export function buildConciseRunLabels(
  runs: readonly { readonly id: string; readonly name: string }[]
): Map<string, string> {
  const out = new Map<string, string>()
  for (const run of runs) {
    out.set(run.id, run.name)
  }
  if (runs.length <= 1) return out

  const originalUnique = new Set(runs.map(r => r.name)).size
  if (originalUnique <= 1) return out

  let maxLen = 0
  for (const run of runs) {
    if (run.name.length > maxLen) maxLen = run.name.length
  }
  if (maxLen <= 28) return out

  const tokenized = runs.map(run => run.name.split(/([-_/\s]+)/))
  let prefixCount = 0
  const firstTokens = tokenized[0]!
  while (prefixCount + 2 < firstTokens.length) {
    const word = firstTokens[prefixCount]
    const sep = firstTokens[prefixCount + 1]
    if (
      tokenized.every(
        parts =>
          parts.length > prefixCount + 2 &&
          parts[prefixCount] === word &&
          parts[prefixCount + 1] === sep
      )
    ) {
      prefixCount += 2
    } else {
      break
    }
  }

  let suffixCount = 0
  while (true) {
    const candidateOk = tokenized.every(
      parts => parts.length - prefixCount - (suffixCount + 2) >= 1
    )
    if (!candidateOk) break
    const refWord = firstTokens[firstTokens.length - 1 - suffixCount]
    const refSep = firstTokens[firstTokens.length - 2 - suffixCount]
    if (
      tokenized.every(
        parts =>
          parts[parts.length - 1 - suffixCount] === refWord &&
          parts[parts.length - 2 - suffixCount] === refSep
      )
    ) {
      suffixCount += 2
    } else {
      break
    }
  }

  if (prefixCount === 0 && suffixCount === 0) return out

  const candidates: string[] = []
  let savedChars = 0
  for (let i = 0; i < runs.length; i += 1) {
    const parts = tokenized[i]!
    const trimmed = parts
      .slice(prefixCount, parts.length - suffixCount)
      .join('')
      .trim()
    if (trimmed.length < 2 || !hasBalancedParens(trimmed)) return out
    savedChars = Math.max(savedChars, runs[i]!.name.length - trimmed.length)
    candidates.push(trimmed)
  }
  if (savedChars < 4) return out

  const trimmedUnique = new Set(candidates).size
  if (trimmedUnique < originalUnique) return out

  for (let i = 0; i < runs.length; i += 1) {
    out.set(runs[i]!.id, candidates[i]!)
  }
  return out
}

export function stripProviderPrefix(value: string): string {
  const trimmed = value.trim()
  const slash = trimmed.indexOf('/')
  return slash > 0 && slash < trimmed.length - 1
    ? trimmed.slice(slash + 1).trim()
    : trimmed
}

export function conciseStepToken(bar: EvalStepChartBar): string | null {
  const rawName = bar.stepName.trim()
  if (!rawName) return null
  if (!isModelStepKind(bar.kind)) return rawName
  const rawLower = rawName.toLowerCase()
  if (rawLower === 'model') return null

  const rawStrippedLower = stripProviderPrefix(rawName).toLowerCase()
  for (const candidate of [bar.model, bar.modelLabel]) {
    const cand = candidate?.trim() ?? ''
    if (!cand) continue
    const candLower = cand.toLowerCase()
    const candStrippedLower = stripProviderPrefix(cand).toLowerCase()
    if (
      rawLower === candLower ||
      rawStrippedLower === candLower ||
      rawLower === candStrippedLower ||
      rawStrippedLower === candStrippedLower
    ) {
      return null
    }
  }

  const stepTokens = tokenizeModelIdentifier(rawStrippedLower)
  const nonWrapperTokens = stepTokens.filter(
    token => !MODEL_WRAPPER_TOKENS.has(token)
  )
  const coreTokens = nonWrapperTokens.length > 0 ? nonWrapperTokens : stepTokens
  const runNameTokens = new Set(tokenizeModelIdentifier(bar.rawName))
  if (
    coreTokens.length > 0 &&
    coreTokens.every(token => runNameTokens.has(token))
  ) {
    return null
  }

  return rawName
}
