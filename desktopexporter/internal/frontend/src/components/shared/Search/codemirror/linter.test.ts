// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import {
  autocompletion,
  closeCompletion,
  completionStatus,
  startCompletion,
} from '@codemirror/autocomplete'
import { diagnosticCount, forceLinting } from '@codemirror/lint'
import { EditorView } from '@codemirror/view'
import { getFieldsBySignal } from '@/constants/fields'
import { createQueryLinter, isCompletionPopupOpen } from './linter'
import { queryLanguageSupport } from './query-language'

async function flushLint(view: EditorView): Promise<void> {
  forceLinting(view)
  await new Promise(resolve => setTimeout(resolve, 0))
}

async function waitForStatus(
  view: EditorView,
  expected: 'active' | 'pending' | null
): Promise<void> {
  const deadline = Date.now() + 500
  while (completionStatus(view.state) !== expected && Date.now() < deadline) {
    await new Promise(resolve => setTimeout(resolve, 10))
  }
}

describe('createQueryLinter completion suppression', () => {
  it('suppresses and restores diagnostics on completion toggle without doc changes', async () => {
    const fields = getFieldsBySignal('traces')
    const doc = 'name ='
    const view = new EditorView({
      doc,
      extensions: [
        queryLanguageSupport(),
        autocompletion({
          override: [
            context => ({
              from: context.pos,
              options: [{ label: 'checkout', type: 'text' }],
              filter: false,
            }),
          ],
          activateOnTyping: false,
        }),
        createQueryLinter(() => fields, 'traces'),
      ],
    })
    try {
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBeGreaterThan(0)

      expect(startCompletion(view)).toBe(true)
      await waitForStatus(view, 'active')
      expect(completionStatus(view.state)).toBe('active')
      expect(view.state.doc.toString()).toBe(doc)
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBe(0)

      expect(closeCompletion(view)).toBe(true)
      expect(completionStatus(view.state)).toBeNull()
      expect(view.state.doc.toString()).toBe(doc)
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBeGreaterThan(0)
    } finally {
      view.destroy()
    }
  })

  it('does not clear diagnostics during async pending-to-null completion queries', async () => {
    const fields = getFieldsBySignal('traces')
    let releaseQuery!: () => void
    const view = new EditorView({
      doc: 'duration =',
      extensions: [
        queryLanguageSupport(),
        autocompletion({
          override: [
            () =>
              new Promise(resolve => {
                releaseQuery = () => resolve(null)
              }),
          ],
          activateOnTyping: true,
        }),
        createQueryLinter(() => fields, 'traces'),
      ],
    })
    try {
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBeGreaterThan(0)

      // Typing triggers an async pending completion that resolves to null.
      view.dispatch({
        changes: { from: view.state.doc.length, insert: ' ' },
        userEvent: 'input.type',
      })
      await new Promise(resolve => setTimeout(resolve, 120))
      expect(completionStatus(view.state)).toBe('pending')
      // Pending status must not prematurely clear diagnostics.
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBeGreaterThan(0)

      releaseQuery()
      await new Promise(resolve => setTimeout(resolve, 20))
      expect(completionStatus(view.state)).toBeNull()
      expect(diagnosticCount(view.state)).toBeGreaterThan(0)
    } finally {
      view.destroy()
    }
  })

  it('keeps diagnostics suppressed across active-to-pending-to-active re-queries', async () => {
    const fields = getFieldsBySignal('traces')
    let releaseSecond!: () => void
    let markSecondStarted!: () => void
    const secondStarted = new Promise<void>(resolve => {
      markSecondStarted = resolve
    })
    let calls = 0
    const view = new EditorView({
      doc: 'name = ',
      extensions: [
        queryLanguageSupport(),
        autocompletion({
          override: [
            context => {
              calls++
              if (calls === 1) {
                return {
                  from: context.pos,
                  options: [{ label: 'checkout', type: 'text' }],
                  filter: false,
                }
              }
              markSecondStarted()
              return new Promise(resolve => {
                releaseSecond = () =>
                  resolve({
                    from: context.pos,
                    options: [{ label: 'checkout', type: 'text' }],
                    filter: false,
                  })
              })
            },
          ],
          activateOnTyping: true,
          activateOnTypingDelay: 0,
        }),
        createQueryLinter(() => fields, 'traces'),
      ],
    })
    try {
      expect(startCompletion(view)).toBe(true)
      await waitForStatus(view, 'active')
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBe(0)

      // Typing while the popup is open re-queries asynchronously (active -> pending).
      view.dispatch({
        changes: { from: view.state.doc.length, insert: 'c' },
        userEvent: 'input.type',
      })
      await secondStarted
      expect(completionStatus(view.state)).toBe('pending')
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBe(0)

      releaseSecond()
      await waitForStatus(view, 'active')
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBe(0)
    } finally {
      view.destroy()
    }
  })

  it('clears completionPopupOpen and resumes linting on active-to-pending-to-null', async () => {
    const fields = getFieldsBySignal('traces')
    let releaseSecond!: () => void
    let markSecondStarted!: () => void
    const secondStarted = new Promise<void>(resolve => {
      markSecondStarted = resolve
    })
    let calls = 0
    const view = new EditorView({
      doc: 'name = "',
      extensions: [
        queryLanguageSupport(),
        autocompletion({
          override: [
            context => {
              calls++
              if (calls === 1) {
                return {
                  from: context.pos,
                  options: [{ label: 'checkout', type: 'text' }],
                  filter: false,
                }
              }
              markSecondStarted()
              return new Promise(resolve => {
                releaseSecond = () => resolve(null)
              })
            },
          ],
          activateOnTyping: true,
          activateOnTypingDelay: 0,
        }),
        createQueryLinter(() => fields, 'traces'),
      ],
    })
    try {
      expect(startCompletion(view)).toBe(true)
      await waitForStatus(view, 'active')
      expect(isCompletionPopupOpen(view.state)).toBe(true)
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBe(0)

      // Typing inside an unclosed string keeps the query invalid while re-querying.
      view.dispatch({
        changes: { from: view.state.doc.length, insert: 'z' },
        userEvent: 'input.type',
      })
      await secondStarted
      expect(completionStatus(view.state)).toBe('pending')
      expect(isCompletionPopupOpen(view.state)).toBe(true)
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBe(0)

      releaseSecond()
      await waitForStatus(view, null)
      expect(completionStatus(view.state)).toBeNull()
      expect(isCompletionPopupOpen(view.state)).toBe(false)
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBeGreaterThan(0)
    } finally {
      view.destroy()
    }
  })

  it('clears completionPopupOpen and resumes linting when closing while pending after active', async () => {
    const fields = getFieldsBySignal('traces')
    let releaseSecond: (() => void) | undefined
    let markSecondStarted!: () => void
    const secondStarted = new Promise<void>(resolve => {
      markSecondStarted = resolve
    })
    let calls = 0
    const view = new EditorView({
      doc: 'name = "',
      extensions: [
        queryLanguageSupport(),
        autocompletion({
          override: [
            context => {
              calls++
              if (calls === 1) {
                return {
                  from: context.pos,
                  options: [{ label: 'checkout', type: 'text' }],
                  filter: false,
                }
              }
              markSecondStarted()
              return new Promise(resolve => {
                releaseSecond = () => resolve(null)
              })
            },
          ],
          activateOnTyping: true,
          activateOnTypingDelay: 0,
        }),
        createQueryLinter(() => fields, 'traces'),
      ],
    })
    try {
      expect(startCompletion(view)).toBe(true)
      await waitForStatus(view, 'active')
      expect(isCompletionPopupOpen(view.state)).toBe(true)
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBe(0)

      view.dispatch({
        changes: { from: view.state.doc.length, insert: 'z' },
        userEvent: 'input.type',
      })
      await secondStarted
      expect(completionStatus(view.state)).toBe('pending')
      expect(isCompletionPopupOpen(view.state)).toBe(true)

      expect(closeCompletion(view)).toBe(true)
      expect(completionStatus(view.state)).toBeNull()
      expect(isCompletionPopupOpen(view.state)).toBe(false)
      await flushLint(view)
      expect(diagnosticCount(view.state)).toBeGreaterThan(0)
      releaseSecond?.()
    } finally {
      view.destroy()
    }
  })
})
