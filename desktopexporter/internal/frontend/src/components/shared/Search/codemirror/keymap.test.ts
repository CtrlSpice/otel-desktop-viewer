// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import {
  acceptCompletion,
  autocompletion,
  completionStatus,
  selectedCompletion,
  startCompletion,
} from '@codemirror/autocomplete'
import { defaultKeymap } from '@codemirror/commands'
import { EditorState } from '@codemirror/state'
import { EditorView, keymap, type KeyBinding } from '@codemirror/view'
import { createQueryKeymap } from './keymap'

/** Test the real CodeMirror keymap contract without DOM layout. */

function bindings(onSubmit = () => {}): readonly KeyBinding[] {
  const state = EditorState.create({
    extensions: [createQueryKeymap(onSubmit)],
  })
  return state.facet(keymap).flat()
}

function findBinding(view: EditorView, key: string): KeyBinding | undefined {
  return view.state
    .facet(keymap)
    .flat()
    .find(binding => binding.key === key)
}

async function openCompletion(view: EditorView) {
  expect(startCompletion(view)).toBe(true)
  await vi.waitFor(() => {
    expect(completionStatus(view.state)).toBe('active')
  })
}

describe('query keymap', () => {
  it('binds Tab, navigation, Enter, Escape, and platform completion triggers', () => {
    const all = bindings()
    const tabBindings = all.filter(b => b.key === 'Tab')
    expect(tabBindings).toHaveLength(1)
    expect(tabBindings[0].run).toBe(acceptCompletion)

    for (const key of [
      'ArrowDown',
      'ArrowUp',
      'PageDown',
      'PageUp',
      'Ctrl-Space',
      'Enter',
      'Escape',
    ]) {
      expect(all.filter(b => b.key === key)).toHaveLength(1)
    }

    for (const macKey of ['Alt-`', 'Alt-i']) {
      const macBindings = all.filter(b => b.mac === macKey)
      expect(macBindings).toHaveLength(1)
      expect(macBindings[0].run).toBe(startCompletion)
    }
  })

  it('accepts completion on Tab when open and returns false when closed', async () => {
    const view = new EditorView({
      doc: 'na',
      selection: { anchor: 2 },
      extensions: [
        autocompletion({
          defaultKeymap: false,
          interactionDelay: 0,
          override: [
            () => ({
              from: 0,
              options: [
                { label: 'name', apply: 'name ' },
                { label: 'namespace', apply: 'namespace ' },
              ],
            }),
          ],
        }),
        createQueryKeymap(() => {}),
      ],
    })
    try {
      const tab = findBinding(view, 'Tab')
      expect(tab?.run).toBeDefined()
      if (!tab?.run) throw new Error('Expected a Tab binding')

      expect(completionStatus(view.state)).toBeNull()
      expect(tab.run(view)).toBe(false)
      expect(view.state.doc.toString()).toBe('na')

      await openCompletion(view)
      expect(tab.run(view)).toBe(true)
      expect(completionStatus(view.state)).toBeNull()
      expect(view.state.doc.toString()).toBe('name ')
    } finally {
      view.destroy()
    }
  })

  it('navigates completion options with Arrow and Page keys and falls through when closed', async () => {
    const view = new EditorView({
      doc: 'n',
      extensions: [
        autocompletion({
          defaultKeymap: false,
          interactionDelay: 0,
          override: [
            () => ({
              from: 0,
              options: [
                { label: 'name', apply: 'name ' },
                { label: 'namespace', apply: 'namespace ' },
                { label: 'node', apply: 'node ' },
              ],
            }),
          ],
        }),
        createQueryKeymap(() => {}),
      ],
    })
    try {
      const down = findBinding(view, 'ArrowDown')
      const up = findBinding(view, 'ArrowUp')
      const pageDown = findBinding(view, 'PageDown')
      const pageUp = findBinding(view, 'PageUp')
      if (!down?.run || !up?.run || !pageDown?.run || !pageUp?.run) {
        throw new Error('Expected completion navigation bindings')
      }

      expect(down.run(view)).toBe(false)

      await openCompletion(view)
      expect(selectedCompletion(view.state)?.label).toBe('name')

      expect(down.run(view)).toBe(true)
      expect(selectedCompletion(view.state)?.label).toBe('namespace')

      expect(up.run(view)).toBe(true)
      expect(selectedCompletion(view.state)?.label).toBe('name')

      const tooltip = view.dom.querySelector('.cm-tooltip-autocomplete')
      const item = tooltip?.querySelector('li')
      if (tooltip && item) {
        Object.defineProperty(tooltip, 'offsetHeight', { value: 90 })
        Object.defineProperty(item, 'offsetHeight', { value: 30 })
      }

      expect(pageDown.run(view)).toBe(true)
      expect(selectedCompletion(view.state)?.label).toBe('node')

      expect(pageUp.run(view)).toBe(true)
      expect(selectedCompletion(view.state)?.label).toBe('name')
    } finally {
      view.destroy()
    }
  })

  it('routes Enter to close active completions and always call onSubmit without accepting', async () => {
    const onSubmit = vi.fn()
    const view = new EditorView({
      doc: 'na',
      extensions: [
        autocompletion({
          defaultKeymap: false,
          override: [
            () => ({
              from: 0,
              options: [{ label: 'name', apply: 'name ' }],
            }),
          ],
        }),
        createQueryKeymap(onSubmit),
      ],
    })
    try {
      await openCompletion(view)
      const enter = findBinding(view, 'Enter')
      expect(enter?.run).toBeDefined()
      if (!enter?.run) throw new Error('Expected an Enter binding')
      expect(enter.run(view)).toBe(true)
      expect(completionStatus(view.state)).toBeNull()
      expect(view.state.doc.toString()).toBe('na')
      expect(onSubmit).toHaveBeenCalledOnce()
    } finally {
      view.destroy()
    }
  })

  it('takes Prec.highest precedence over defaultKeymap so Enter submits without inserting a newline', () => {
    const onSubmit = vi.fn()
    const view = new EditorView({
      doc: 'name = "checkout"',
      selection: { anchor: 4 },
      extensions: [
        // Register defaultKeymap first to prove Prec.highest wins on Enter.
        keymap.of(defaultKeymap),
        createQueryKeymap(onSubmit),
      ],
    })
    try {
      const event = new KeyboardEvent('keydown', {
        key: 'Enter',
        bubbles: true,
        cancelable: true,
      })
      view.contentDOM.dispatchEvent(event)
      expect(event.defaultPrevented).toBe(true)
      expect(onSubmit).toHaveBeenCalledOnce()
      expect(view.state.doc.lines).toBe(1)
      expect(view.state.doc.toString()).toBe('name = "checkout"')
    } finally {
      view.destroy()
    }
  })

  it('closes an open completion on Escape without blurring', async () => {
    const view = new EditorView({
      doc: 'na',
      extensions: [
        autocompletion({
          defaultKeymap: false,
          override: [
            () => ({
              from: 0,
              options: [{ label: 'name', apply: 'name ' }],
            }),
          ],
        }),
        createQueryKeymap(() => {}),
      ],
    })
    try {
      const blur = vi.spyOn(view.contentDOM, 'blur')
      await openCompletion(view)
      const escape = findBinding(view, 'Escape')
      expect(escape?.run).toBeDefined()
      if (!escape?.run) throw new Error('Expected an Escape binding')
      expect(escape.run(view)).toBe(true)
      expect(completionStatus(view.state)).toBeNull()
      expect(blur).not.toHaveBeenCalled()
    } finally {
      view.destroy()
    }
  })

  it('cancels a pending completion on Escape without blurring', () => {
    let releaseQuery: (() => void) | undefined
    const view = new EditorView({
      doc: 'na',
      extensions: [
        autocompletion({
          defaultKeymap: false,
          override: [
            () =>
              new Promise(resolve => {
                releaseQuery = () => resolve(null)
              }),
          ],
        }),
        createQueryKeymap(() => {}),
      ],
    })
    try {
      const blur = vi.spyOn(view.contentDOM, 'blur')
      expect(startCompletion(view)).toBe(true)
      expect(completionStatus(view.state)).toBe('pending')

      const escape = findBinding(view, 'Escape')
      expect(escape?.run).toBeDefined()
      if (!escape?.run) throw new Error('Expected an Escape binding')
      expect(escape.run(view)).toBe(true)
      expect(completionStatus(view.state)).toBeNull()
      expect(blur).not.toHaveBeenCalled()
      releaseQuery?.()
    } finally {
      view.destroy()
    }
  })

  it('blurs the editor on Escape when no completion is open', () => {
    const view = new EditorView({
      extensions: [createQueryKeymap(() => {})],
    })
    try {
      const blur = vi.spyOn(view.contentDOM, 'blur')
      const escape = findBinding(view, 'Escape')
      expect(escape?.run).toBeDefined()
      if (!escape?.run) throw new Error('Expected an Escape binding')
      expect(escape.run(view)).toBe(true)
      expect(blur).toHaveBeenCalledOnce()
    } finally {
      view.destroy()
    }
  })
})
