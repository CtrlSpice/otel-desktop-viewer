import { Prec } from '@codemirror/state'
import { keymap } from '@codemirror/view'
import type { Command, EditorView } from '@codemirror/view'
import {
  acceptCompletion,
  closeCompletion,
  completionStatus,
  moveCompletionSelection,
  startCompletion,
} from '@codemirror/autocomplete'

/** Close any active or pending completion popup on the view. */
export function closeCompletionIfOpen(view: EditorView | null): boolean {
  if (!view || completionStatus(view.state) === null) return false
  return closeCompletion(view)
}

export function createQueryKeymap(onSubmit: () => void) {
  const submitCommand: Command = view => {
    closeCompletionIfOpen(view)
    onSubmit()
    return true
  }

  const escapeCommand: Command = view => {
    if (closeCompletionIfOpen(view)) return true
    view.contentDOM.blur()
    return true
  }

  return Prec.highest(
    keymap.of([
      { key: 'Ctrl-Space', run: startCompletion },
      { mac: 'Alt-`', run: startCompletion },
      { mac: 'Alt-i', run: startCompletion },
      // Enter always submits and dismisses any open completion menu.
      { key: 'Enter', run: submitCommand },
      // Tab accepts the highlighted completion and falls through when closed.
      { key: 'Tab', run: acceptCompletion },
      { key: 'ArrowDown', run: moveCompletionSelection(true) },
      { key: 'ArrowUp', run: moveCompletionSelection(false) },
      { key: 'PageDown', run: moveCompletionSelection(true, 'page') },
      { key: 'PageUp', run: moveCompletionSelection(false, 'page') },
      // Dismissing a completion must not also blur the editor.
      { key: 'Escape', run: escapeCommand },
    ])
  )
}
