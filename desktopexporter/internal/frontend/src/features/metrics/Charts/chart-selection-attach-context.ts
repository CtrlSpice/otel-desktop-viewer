import { getContext, setContext } from 'svelte'
import type { AggregateSummaryRow } from './aggregation'
import type { SelectionLegendRow } from './ChartSelectionLegend.svelte'

export type DockedSelectionMetaRow = {
  label: string
  valueText: string
}

export type DockedChartSelection = {
  timestamp: string
  metaRows: readonly DockedSelectionMetaRow[]
  rows: readonly SelectionLegendRow[]
  rowColumns: readonly (readonly SelectionLegendRow[])[]
  columnLabels: readonly string[]
  aggregateRows: readonly AggregateSummaryRow[]
  onClear?: () => void
}

export type ChartSelectionAttachPayload = {
  timestamp: string
  metaRows?: readonly DockedSelectionMetaRow[]
  rows: readonly { label: string; glyph?: string | null; valueText: string }[]
  aggregateRows: readonly { label: string; valueText: string }[]
}

export type ChartSelectionAttachContext = {
  readonly enabled?: boolean
  readonly docked?: boolean
  isAttached: (payload: ChartSelectionAttachPayload) => boolean
  onToggleAttach: (payload: ChartSelectionAttachPayload) => void
  onSelectionChange?: (selection: DockedChartSelection | null) => void
}

const CHART_SELECTION_ATTACH_KEY = Symbol('chart-selection-attach')

export function setChartSelectionAttachContext(
  context: ChartSelectionAttachContext
): void {
  setContext(CHART_SELECTION_ATTACH_KEY, context)
}

export function getChartSelectionAttachContext():
  ChartSelectionAttachContext | undefined {
  return getContext<ChartSelectionAttachContext | undefined>(
    CHART_SELECTION_ATTACH_KEY
  )
}
