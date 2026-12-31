import { completionStatus } from '@codemirror/autocomplete'
import { type Diagnostic, forceLinting, linter } from '@codemirror/lint'
import { StateField, type EditorState, type Extension } from '@codemirror/state'
import { EditorView, type ViewUpdate } from '@codemirror/view'
import { validateQuery, type ValidationError } from '../queryParser'
import type { FieldDefinition, SearchSignal } from '@/search/model'

/**
 * Tracks whether a completion popup is visibly open on screen.
 * Survives brief `active -> pending` re-queries so lint errors never flash
 * beneath an open dropdown, while staying false during initial
 * `null -> pending -> null` queries.
 */
const completionPopupOpen = StateField.define<boolean>({
  create: () => false,
  update(wasOpen, tr) {
    const status = completionStatus(tr.state)
    if (status === 'active') return true
    if (status === null) return false
    return wasOpen
  },
})

export function isCompletionPopupOpen(state: EditorState): boolean {
  return (
    state.field(completionPopupOpen, false) ??
    completionStatus(state) === 'active'
  )
}

function completionPopupToggled(update: ViewUpdate): boolean {
  return (
    isCompletionPopupOpen(update.startState) !==
    isCompletionPopupOpen(update.state)
  )
}

export function createQueryLinter(
  getFields: () => FieldDefinition[],
  signal?: SearchSignal
): Extension {
  return [
    completionPopupOpen,
    linter(
      (view: EditorView): Diagnostic[] => {
        if (isCompletionPopupOpen(view.state)) return []

        const text = view.state.doc.toString()
        if (!text.trim()) return []

        const errors: ValidationError[] = validateQuery(
          text,
          getFields(),
          signal
        )

        return errors.map(err => ({
          from: Math.min(err.from, text.length),
          to: Math.min(err.to, text.length),
          severity: 'error' as const,
          message: err.message,
        }))
      },
      {
        needsRefresh: completionPopupToggled,
      }
    ),
    EditorView.updateListener.of(update => {
      if (completionPopupToggled(update)) {
        forceLinting(update.view)
      }
    }),
  ]
}
