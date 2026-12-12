// Only the pure helpers are covered here; navigate, readRoute, navigateCurrentRoute,
// navigateToItem, navigateToSignal, and subscribeToRoute need window/history and are
// deferred to a later DOM-testing stint.
import { describe, expect, it } from 'vitest'
import {
  buildSearch,
  mergeItemQuery,
  parseRoute,
  sessionSwitchHref,
  signalHref,
  signalIdFromPath,
  withoutParams,
  withQueryPatch,
} from './router'
import {
  EVENT_PARAM,
  SIGNAL_ITEM_QUERY_PARAMS,
  SPAN_PARAM,
} from './query-params'

describe('parseRoute', () => {
  it('parses an absolute href into path and query', () => {
    expect(parseRoute('http://example.com/traces/abc?span=1')).toEqual({
      path: '/traces/abc',
      query: { span: '1' },
    })
  })

  it('parses a relative href into path and query', () => {
    expect(parseRoute('/traces/abc?span=1')).toEqual({
      path: '/traces/abc',
      query: { span: '1' },
    })
  })

  it('parses a path with multiple query params', () => {
    expect(parseRoute('/metrics?agg=rate&dp=dp-1')).toEqual({
      path: '/metrics',
      query: { agg: 'rate', dp: 'dp-1' },
    })
  })

  it('parses a path with no query into an empty query object', () => {
    expect(parseRoute('/traces')).toEqual({ path: '/traces', query: {} })
  })
})

describe('buildSearch', () => {
  it('builds a search string from a query object', () => {
    expect(buildSearch({ a: '1', b: '2' })).toBe('?a=1&b=2')
  })

  it('omits empty string values', () => {
    expect(buildSearch({ a: '1', b: '' })).toBe('?a=1')
  })

  it('omits null values', () => {
    expect(buildSearch({ a: '1', b: null })).toBe('?a=1')
  })

  it('omits undefined values', () => {
    expect(buildSearch({ a: '1', b: undefined })).toBe('?a=1')
  })

  it('returns an empty string, not "?", when the result is empty', () => {
    expect(buildSearch({})).toBe('')
    expect(buildSearch({ a: '' })).toBe('')
  })
})

describe('parseRoute and buildSearch round-trip', () => {
  it('recovers the original path and query', () => {
    const path = '/traces/abc'
    const query = { span: '1', agg: 'rate' }
    expect(parseRoute(path + buildSearch(query))).toEqual({ path, query })
  })
})

describe('withQueryPatch', () => {
  it('adds a new key', () => {
    expect(withQueryPatch({ a: '1' }, { b: '2' })).toEqual({ a: '1', b: '2' })
  })

  it('overwrites an existing key', () => {
    expect(withQueryPatch({ a: '1' }, { a: '2' })).toEqual({ a: '2' })
  })

  it('clears a key when patched with null', () => {
    expect(withQueryPatch({ a: '1', b: '2' }, { a: null })).toEqual({
      b: '2',
    })
  })

  it('clears a key when patched with undefined', () => {
    expect(withQueryPatch({ a: '1', b: '2' }, { a: undefined })).toEqual({
      b: '2',
    })
  })

  it('does not mutate the input query object', () => {
    const query = { a: '1' }
    withQueryPatch(query, { a: '2', b: '3' })
    expect(query).toEqual({ a: '1' })
  })
})

describe('mergeItemQuery', () => {
  it('strips stale item-scoped params and applies a span patch', () => {
    const merged = mergeItemQuery(
      {
        start: '0',
        end: '1',
        span: 'old-span',
        event: '3',
        agg: 'rate',
      },
      { [SPAN_PARAM]: 'new-span' }
    )
    expect(merged).toEqual({
      start: '0',
      end: '1',
      [SPAN_PARAM]: 'new-span',
    })
  })

  it('preserves the time window when no patch is given', () => {
    expect(
      mergeItemQuery({ start: '0', end: '1', span: 'x', dp: '1' })
    ).toEqual({ start: '0', end: '1' })
  })

  it('applies span and event together', () => {
    expect(
      buildSearch(
        mergeItemQuery(
          { start: '0' },
          {
            [SPAN_PARAM]: 'abc',
            [EVENT_PARAM]: '2',
          }
        )
      )
    ).toBe('?start=0&span=abc&event=2')
  })

  it('strips all signal item query params', () => {
    const stripped = withoutParams(
      {
        start: '0',
        span: '1',
        event: '2',
        agg: 'rate',
        htab: 'heatmap',
        hscope: 'window',
        dp: 'dp-1',
        visible: 'series-1,series-2',
      },
      SIGNAL_ITEM_QUERY_PARAMS
    )
    expect(stripped).toEqual({ start: '0' })
  })
})

describe('signalHref', () => {
  it('preserves route-wide query state and strips item-scoped state', () => {
    expect(
      signalHref('metrics', {
        start: '10',
        end: '20',
        span: 'span-1',
        event: '2',
      })
    ).toBe('/metrics?start=10&end=20')
  })
})

describe('withoutParams', () => {
  it('drops the listed keys', () => {
    expect(withoutParams({ a: '1', b: '2', c: '3' }, ['a', 'c'])).toEqual({
      b: '2',
    })
  })

  it('leaves the query unchanged when no listed keys are present', () => {
    expect(withoutParams({ a: '1' }, ['b'])).toEqual({ a: '1' })
  })

  it('does not mutate the input query object', () => {
    const query = { a: '1', b: '2' }
    withoutParams(query, ['a'])
    expect(query).toEqual({ a: '1', b: '2' })
  })
})

describe('signalIdFromPath', () => {
  it('extracts the id from a signal item path', () => {
    expect(signalIdFromPath('traces', '/traces/abc')).toBe('abc')
  })

  it('decodes a URL-encoded id', () => {
    const id = 'abc def/123'
    const path = `/traces/${encodeURIComponent(id)}`
    expect(signalIdFromPath('traces', path)).toBe(id)
  })

  it('returns null for the bare list path', () => {
    expect(signalIdFromPath('traces', '/traces')).toBeNull()
  })

  it('returns null for a different signal path', () => {
    expect(signalIdFromPath('traces', '/metrics/abc')).toBeNull()
  })

  it('returns null for the bare list path with a trailing slash', () => {
    expect(signalIdFromPath('traces', '/traces/')).toBeNull()
  })

  it('takes only the first path segment after the signal prefix', () => {
    expect(signalIdFromPath('traces', '/traces/abc/extra')).toBe('abc')
  })

  it('returns null instead of throwing URIError on malformed percent-encoding', () => {
    expect(signalIdFromPath('traces', '/traces/%')).toBeNull()
    expect(signalIdFromPath('logs', '/logs/%E0%A4%A')).toBeNull()
    expect(signalIdFromPath('metrics', '/metrics/%ZZ')).toBeNull()
  })
})

describe('sessionSwitchHref', () => {
  it('strips detail segments and item-scoped params while preserving time and search', () => {
    expect(
      sessionSwitchHref(
        parseRoute(
          '/traces/abc?start=10&end=20&q=err&span=s1&event=0&log=l1&focus=1'
        )
      )
    ).toBe('/traces?start=10&end=20&q=err')
    expect(
      sessionSwitchHref(parseRoute('/traces?q=err&span=s1&series=x'))
    ).toBe('/traces?q=err')
    expect(
      sessionSwitchHref(parseRoute('/logs/log-1?time=all&q=foo&log=l1'))
    ).toBe('/logs?time=all&q=foo')
    expect(
      sessionSwitchHref(
        parseRoute(
          '/metrics/m-1?start=10&end=20&agg=rate&htab=heatmap&hscope=window&dp=d1&series=s1&visible=s1'
        )
      )
    ).toBe('/metrics?start=10&end=20')
  })

  it('strips eval item params including legacy aliases while preserving list params', () => {
    expect(
      sessionSwitchHref(
        parseRoute(
          '/evals?experiment=e1&result=r1&row=experiment/e1&esort=name&edir=asc'
        )
      )
    ).toBe('/evals?esort=name&edir=asc')
    expect(
      sessionSwitchHref(
        parseRoute('/evals/subpath?run=legacy1&rep=legacy2&preview=examples')
      )
    ).toBe('/evals?preview=examples')
  })

  it('strips eval item params including compare when building signal links', () => {
    expect(
      signalHref('traces', {
        start: '10',
        end: '20',
        compare: 'r2,r3',
        experiment: 'e1',
      })
    ).toBe('/traces?start=10&end=20')
  })

  it('normalizes home and unknown routes', () => {
    expect(
      sessionSwitchHref(parseRoute('/?q=checkout&time=all&span=stale'))
    ).toBe('/?q=checkout&time=all')
    expect(sessionSwitchHref(parseRoute('/'))).toBe('/')
    expect(sessionSwitchHref(parseRoute('/unknown?start=1&end=2&row=r1'))).toBe(
      '/?start=1&end=2'
    )
  })
})
