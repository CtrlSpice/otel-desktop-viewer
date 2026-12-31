import {
  type Completion,
  type CompletionContext,
  type CompletionResult,
} from '@codemirror/autocomplete'
import { syntaxTree } from '@codemirror/language'
import type { SyntaxNode } from '@lezer/common'
import {
  usesFieldToken,
  type FieldDefinition,
  type SearchSignal,
} from '@/search/model'
import {
  FieldName as FieldTerm,
  KeywordOperator,
  Operator as OperatorTerm,
} from './query.parser.terms'
import {
  attributeFieldIdentity,
  attributeMetadata,
  formatAttributeFieldReference,
  parseAttributeFieldReference,
  storedKindForField,
  type AttributeField,
} from '../attribute-field-reference'
import {
  filterAndRankValues,
  findAncestor,
  findComparisonValueContext,
  formatCompletionValue,
  isInOpenString,
  type ComparisonValueContext,
} from './value-context'

const FIELD_DISPLAY_CAP = 64

function getOperatorNode(comparison: SyntaxNode): SyntaxNode | null {
  return (
    comparison.getChild(OperatorTerm) ?? comparison.getChild(KeywordOperator)
  )
}

/** Heuristic: raw hex matching a trace or span id suggests field = value. */
function idPatternCompletions(
  context: CompletionContext
): CompletionResult | null {
  const word = context.matchBefore(/[a-fA-F0-9]+/)
  if (!word || word.from === word.to) return null
  const hex = word.text
  if (hex.length !== 16 && hex.length !== 32) return null
  if (!/^[a-fA-F0-9]+$/.test(hex)) return null

  const fields =
    hex.length === 32 ? ['traceId', 'link.traceId'] : ['spanId', 'link.spanId']

  const options: Completion[] = fields.map(field => ({
    label: `${field} = ${hex}`,
    type: 'text',
    apply: `${field} = ${hex}`,
  }))

  return {
    from: word.from,
    to: word.to,
    options,
    filter: false,
  }
}

export function createQueryCompletionSource(
  getFields: () => FieldDefinition[],
  signal?: SearchSignal
) {
  return function queryCompletionSource(
    context: CompletionContext
  ): CompletionResult | null {
    const selection = context.state.selection.main
    const selectedAttribute =
      !selection.empty && context.explicit
        ? parseAttributeFieldReference(
            context.state.sliceDoc(selection.from, selection.to),
            signal
          )
        : null
    if (selectedAttribute) {
      const selectedId = attributeFieldIdentity(selectedAttribute)
      const choices: FieldDefinition[] = []
      let hasSelected = false
      for (const field of getFields()) {
        if (usesFieldToken(field) && field.name === selectedAttribute.name) {
          choices.push(field)
          if (attributeFieldIdentity(field) === selectedId) hasSelected = true
        }
      }
      if (!hasSelected) choices.push(selectedAttribute)
      const result = fieldCompletions(
        context,
        choices,
        selection.from,
        selection.to,
        false,
        ''
      )
      return result ? { ...result, filter: false, validFor: undefined } : null
    }

    const node = syntaxTree(context.state).resolveInner(context.pos, -1)
    const comparison = findAncestor(node, 'Comparison')

    if (comparison) {
      const field = comparison.getChild(FieldTerm)
      const opNode = getOperatorNode(comparison)

      if (field && context.pos <= field.to) {
        const prefix = context.state.sliceDoc(field.from, context.pos)
        return fieldCompletions(
          context,
          getFields(),
          field.from,
          field.to,
          !opNode,
          prefix
        )
      }
    }

    const valueCtx = findComparisonValueContext(context, getFields(), signal)
    if (
      valueCtx &&
      valueCtx.field.enumValues &&
      valueCtx.field.enumValues.length > 0
    ) {
      return enumValueCompletions(valueCtx)
    }

    if (comparison) return null

    if (isInOpenString(context.state.sliceDoc(0, context.pos))) return null

    const idHit = idPatternCompletions(context)
    if (idHit) return idHit

    const word = context.matchBefore(/[\w.]+/)
    if (word) {
      const before = context.state.sliceDoc(0, word.from).trim()
      if (
        before === '' ||
        before.endsWith('(') ||
        /(?:^|[\s(])(?:AND|OR|WHERE)$/i.test(before)
      ) {
        return fieldCompletions(
          context,
          getFields(),
          word.from,
          undefined,
          true,
          word.text
        )
      }
      return null
    }

    if (context.explicit) {
      const before = context.state
        .sliceDoc(0, context.pos)
        .replace(/[(\s]+$/, '')
      if (before === '' || /(?:^|[\s(])(?:AND|OR|WHERE)$/i.test(before)) {
        return fieldCompletions(
          context,
          getFields(),
          context.pos,
          undefined,
          true,
          ''
        )
      }
    }

    return null
  }
}

function compareText(left: string, right: string): number {
  return left < right ? -1 : left > right ? 1 : 0
}

function compareAttributeFields(left: AttributeField, right: AttributeField) {
  return (
    compareText(left.name, right.name) ||
    compareText(left.owner, right.owner) ||
    compareText(JSON.stringify(left.path), JSON.stringify(right.path)) ||
    compareText(storedKindForField(left), storedKindForField(right))
  )
}

function isNestedField(field: FieldDefinition): boolean {
  return (
    usesFieldToken(field) && (field.path.length > 2 || field.path[0] === 'body')
  )
}

function matchesFieldPrefix(field: FieldDefinition, prefix: string): boolean {
  if (prefix === '') return true
  const needle = prefix.toLowerCase()
  if (field.name.toLowerCase().startsWith(needle)) return true
  if (isNestedField(field)) {
    const displayPath =
      field.path[0] === 'body' ? field.path : field.path.slice(1)
    const first = String(displayPath[0] ?? '').toLowerCase()
    if (first.startsWith(needle)) return true
    const joined = displayPath.map(String).join('.').toLowerCase()
    if (joined.startsWith(needle)) return true
  }
  return false
}

function isSecondaryNativeField(field: FieldDefinition): boolean {
  return (
    !usesFieldToken(field) &&
    (field.name.includes('.') ||
      field.name.toLowerCase().startsWith('dropped') ||
      field.name === 'serviceIdentity')
  )
}

function compareFields(
  left: FieldDefinition,
  right: FieldDefinition,
  prefix: string
): number {
  const leftIsAttr = usesFieldToken(left)
  const rightIsAttr = usesFieldToken(right)
  const leftNested = isNestedField(left)
  const rightNested = isNestedField(right)

  if (prefix === '') {
    if (leftIsAttr !== rightIsAttr) return leftIsAttr ? 1 : -1
    if (!leftIsAttr) {
      const leftSecondary = isSecondaryNativeField(left)
      const rightSecondary = isSecondaryNativeField(right)
      if (leftSecondary !== rightSecondary) return leftSecondary ? 1 : -1
      if (left.name.length !== right.name.length) {
        return left.name.length - right.name.length
      }
      return compareText(left.name.toLowerCase(), right.name.toLowerCase())
    }
    if (leftNested !== rightNested) return leftNested ? 1 : -1
    return (
      compareText(left.name.toLowerCase(), right.name.toLowerCase()) ||
      compareAttributeFields(left, right)
    )
  }

  const needle = prefix.toLowerCase()
  const leftExact = left.name.toLowerCase() === needle
  const rightExact = right.name.toLowerCase() === needle
  if (leftExact !== rightExact) return leftExact ? -1 : 1
  if (leftNested !== rightNested) return leftNested ? 1 : -1
  if (left.name.length !== right.name.length) {
    return left.name.length - right.name.length
  }
  if (leftIsAttr !== rightIsAttr) return leftIsAttr ? 1 : -1
  return (
    compareText(left.name.toLowerCase(), right.name.toLowerCase()) ||
    compareAttributeFields(left, right)
  )
}

function formatNativeFieldMetadata(field: FieldDefinition): string {
  const ownerLabel =
    field.owner === ''
      ? 'Any owner'
      : field.owner === 'scope'
        ? 'Scope'
        : field.owner[0].toUpperCase() + field.owner.slice(1)
  const typeLabel =
    field.type === 'int64'
      ? 'Integer'
      : field.type === 'float64'
        ? 'Float'
        : field.type[0].toUpperCase() + field.type.slice(1)
  return `${ownerLabel} · ${typeLabel}`
}

function fieldCompletions(
  context: CompletionContext,
  fields: FieldDefinition[],
  from: number | undefined,
  to: number | undefined,
  appendSpace: boolean,
  prefix: string
): CompletionResult | null {
  const nativeFields: FieldDefinition[] = []
  const attributes = new Map<string, AttributeField>()
  for (const field of fields) {
    if (usesFieldToken(field)) {
      attributes.set(attributeFieldIdentity(field), field)
    } else {
      nativeFields.push(field)
    }
  }

  const matched: FieldDefinition[] = []
  for (const field of nativeFields) {
    if (matchesFieldPrefix(field, prefix)) matched.push(field)
  }
  for (const field of attributes.values()) {
    if (matchesFieldPrefix(field, prefix)) matched.push(field)
  }

  if (matched.length === 0) return null

  matched.sort((left, right) => compareFields(left, right, prefix))

  const limit = Math.min(matched.length, FIELD_DISPLAY_CAP)
  const options: Completion[] = []
  for (let i = 0; i < limit; i++) {
    const field = matched[i]
    const attribute = usesFieldToken(field) ? field : null
    options.push({
      label: field.name === '' ? '""' : field.name,
      type: 'property',
      detail: attribute
        ? attributeMetadata(attribute)
        : formatNativeFieldMetadata(field),
      apply: `${attribute ? formatAttributeFieldReference(attribute) : field.name}${appendSpace ? ' ' : ''}`,
    })
  }

  const result: CompletionResult = {
    from: from ?? context.pos,
    options,
    filter: false,
  }
  if (to !== undefined) result.to = to
  return result
}

function enumValueCompletions(
  valueCtx: ComparisonValueContext
): CompletionResult | null {
  const values = valueCtx.field.enumValues
  if (!values || values.length === 0) return null

  const ranked = filterAndRankValues(values, valueCtx.typed)
  if (ranked.length === 0) return null

  const options: Completion[] = []
  for (const value of ranked) {
    options.push({
      label: value,
      type: 'enum',
      apply: formatCompletionValue(
        value,
        valueCtx.openQuote,
        valueCtx.autoClosed
      ),
    })
  }

  return {
    from: valueCtx.from,
    options,
    filter: false,
  }
}
