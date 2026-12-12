export const SPAN_PARAM = 'span'
export const FOCUS_PARAM = 'focus'
export const EVENT_PARAM = 'event'
export const LOG_PARAM = 'log'

export const METRIC_VIEW_PARAMS = [
  'agg',
  'htab',
  'hscope',
  'dp',
  'series',
  'visible',
] as const
export type MetricViewParam = (typeof METRIC_VIEW_PARAMS)[number]

/** Query keys scoped to a selected trace or metric item (not shared across signals). */
export const SIGNAL_ITEM_QUERY_PARAMS = [
  SPAN_PARAM,
  FOCUS_PARAM,
  EVENT_PARAM,
  LOG_PARAM,
  ...METRIC_VIEW_PARAMS,
] as const

export type SignalItemQueryParam = (typeof SIGNAL_ITEM_QUERY_PARAMS)[number]

/** Query keys scoped to a selected eval experiment, compare selection, result, or row (including legacy aliases). */
export const EVAL_ITEM_QUERY_PARAMS = [
  'compare',
  'experiment',
  'result',
  'row',
  'run',
  'rep',
] as const

export type EvalItemQueryParam = (typeof EVAL_ITEM_QUERY_PARAMS)[number]
