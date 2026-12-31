import type {
  Completion,
  CompletionContext,
  CompletionResult,
} from '@codemirror/autocomplete'
import {
  usesFieldToken,
  type FieldDefinition,
  type SearchSignal,
} from '@/search/model'
import type { FieldValueCache } from './field-value-cache'
import {
  dedupeValues,
  filterAndRankValues,
  findComparisonValueContext,
  formatCompletionValue,
} from './value-context'

/** Completes allowlisted column values, attribute values, and `IN (...)` items. */

/** Options handed to CodeMirror per open. It renders the list eagerly, so
 *  this caps DOM size while keeping the full cached list searchable. */
const DISPLAY_CAP = 64

export function createFieldValueSource(
  cache: FieldValueCache,
  getFields: () => FieldDefinition[],
  attributeValues?: (
    field: FieldDefinition,
    term: string,
    context: CompletionContext
  ) => Promise<string[]>,
  signal?: SearchSignal
) {
  return async function fieldValueSource(
    context: CompletionContext
  ): Promise<CompletionResult | null> {
    const valueCtx = findComparisonValueContext(context, getFields(), signal)
    if (!valueCtx) return null

    const def = valueCtx.field
    if (
      def.discoverableValues !== true &&
      !(usesFieldToken(def) && attributeValues)
    ) {
      return null
    }

    let isServerFiltered = false
    let names: string[]
    try {
      if (usesFieldToken(def) && attributeValues) {
        isServerFiltered = true
        const targets = valueCtx.attributeTargets
        if (targets.length === 0) return null
        const lists = await Promise.all(
          targets.map(target =>
            attributeValues(target, valueCtx.typed, context)
          )
        )
        names = lists.flat()
      } else {
        names = await cache.values(def.name)
      }
    } catch {
      // The cache evicts failures so a later trigger can retry.
      return null
    }
    if (context.aborted) return null

    const uniqueNames = dedupeValues(names)
    if (uniqueNames.length === 0) return null

    const isTruncated = uniqueNames.length > DISPLAY_CAP
    const shouldRequery = isServerFiltered || isTruncated
    const candidates = shouldRequery
      ? filterAndRankValues(uniqueNames, valueCtx.typed)
      : uniqueNames
    if (candidates.length === 0) return null

    const limit = Math.min(candidates.length, DISPLAY_CAP)
    const options: Completion[] = []
    for (let i = 0; i < limit; i++) {
      const name = candidates[i]
      options.push({
        label: name,
        type: 'text',
        apply: formatCompletionValue(
          name,
          valueCtx.openQuote,
          valueCtx.autoClosed
        ),
      })
    }

    if (shouldRequery) {
      return {
        from: valueCtx.from,
        options,
        filter: false,
      }
    }

    return {
      from: valueCtx.from,
      options,
      // Filter locally while typing; escape-aware inside quotes (including SQL
      // doubled quotes) and stop on spaces or array punctuation outside quotes.
      validFor:
        valueCtx.openQuote === '"'
          ? /^(?:\\.|""|[^"\\])*$/
          : valueCtx.openQuote === "'"
            ? /^(?:\\.|''|[^'\\])*$/
            : /^[^"'\s,()]*$/,
    }
  }
}
