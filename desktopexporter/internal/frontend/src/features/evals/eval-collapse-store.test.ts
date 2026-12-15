import { beforeEach, describe, expect, it } from 'vitest'
import {
  compareCollapseScope,
  getEvalCollapseState,
  resetEvalCollapseStoreForTests,
  setEvalCollapseState,
  singleRunCollapseScope,
} from './eval-collapse-store'

describe('eval-collapse-store', () => {
  beforeEach(() => {
    resetEvalCollapseStoreForTests()
  })

  it('builds distinct scope keys for single-run and compare modes', () => {
    expect(singleRunCollapseScope('run-1')).toBe('single:run-1')
    expect(compareCollapseScope('run-base', ['run-a', 'run-b'])).toBe(
      'compare:run-base:run-a,run-b'
    )
  })

  it('stores and clones openInnerKeys without aliasing caller sets', () => {
    const scope = singleRunCollapseScope('run-1')
    const inner = new Set(['case:c1:rep:r1'])
    setEvalCollapseState(scope, {
      openCaseID: 'c1',
      openInnerKeys: inner,
    })
    inner.add('case:c1:rep:r2')

    const stored = getEvalCollapseState(scope)
    expect(stored?.openCaseID).toBe('c1')
    expect([...(stored?.openInnerKeys ?? [])]).toEqual(['case:c1:rep:r1'])
  })

  it('evicts the least recently used scope beyond 32 entries and refreshes recency on write', () => {
    for (let i = 0; i < 32; i++) {
      setEvalCollapseState(singleRunCollapseScope(`run-${i}`), {
        openCaseID: `c-${i}`,
        openInnerKeys: new Set(),
      })
    }

    // Touch run-0 so run-1 becomes the least recently used entry.
    setEvalCollapseState(singleRunCollapseScope('run-0'), {
      openCaseID: 'c-0-updated',
      openInnerKeys: new Set(),
    })

    setEvalCollapseState(singleRunCollapseScope('run-32'), {
      openCaseID: 'c-32',
      openInnerKeys: new Set(),
    })

    expect(
      getEvalCollapseState(singleRunCollapseScope('run-0'))?.openCaseID
    ).toBe('c-0-updated')
    expect(
      getEvalCollapseState(singleRunCollapseScope('run-1'))
    ).toBeUndefined()
    expect(
      getEvalCollapseState(singleRunCollapseScope('run-32'))?.openCaseID
    ).toBe('c-32')
  })
})
