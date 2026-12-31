// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import {
  acceptCompletion,
  autocompletion,
  completionStatus,
  startCompletion,
} from '@codemirror/autocomplete'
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
  it('binds Tab to acceptCompletion and navigation/trigger keys', () => {
    const all = bindings()
    expect(all.filter(b => b.key === 'Tab').map(b => b.run)).toEqual([
      acceptCompletion,
    ])
    for (const key of [
      'ArrowDown',
      'ArrowUp',
      'PageDown',
      'PageUp',
      'Ctrl-Space',
    ]) {
      expect(all.filter(b => b.key === key)).toHaveLength(1)
    }
    expect(all.filter(b => b.key === 'Enter')).toHaveLength(1)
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
