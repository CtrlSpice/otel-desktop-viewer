// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/svelte'
import {
  completionStatus,
  currentCompletions,
  startCompletion,
} from '@codemirror/autocomplete'
import { EditorView } from '@codemirror/view'
import SearchEditor from './SearchEditor.svelte'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'
import { telemetryAPI } from '@/services/telemetry-service'
import type { FieldDefinition } from '@/search/model'
import { createPathFieldReference } from './attribute-field-reference'
import type { AttributeMatch } from '@/services/arrow/arrow-search'

afterEach(() => vi.restoreAllMocks())

function makeAttributeMatch(
  owner: string,
  name: string,
  sampleValues: string[]
): AttributeMatch {
  return {
    name,
    attributeScope: owner,
    owner,
    path: ['attributes', name],
    type: 'string',
    matchCount: sampleValues.length,
    sampleValues: sampleValues.map(value => ({ kind: 'string', value })),
  }
}

it('does not discover fields on mount and loads them on search focus', async () => {
  const fields = vi
    .spyOn(telemetryAPI, 'getTraceAttributeDefinitions')
    .mockResolvedValue([])
  setTestUrl('/traces')
  renderWithContexts(SearchEditor, {
    signal: 'traces',
    onSearchRequest: vi.fn(),
  })
  await new Promise(resolve => setTimeout(resolve, 300))
  expect(fields).not.toHaveBeenCalled()
  await fireEvent.focus(screen.getByRole('textbox', { name: 'Search traces' }))
  await waitFor(() => expect(fields).toHaveBeenCalledTimes(1))
})

it('loads restored-query definitions immediately and does not submit a stale edited query', async () => {
  let resolve!: (fields: FieldDefinition[]) => void
  const fields = vi
    .spyOn(telemetryAPI, 'getTraceAttributeDefinitions')
    .mockImplementation(
      () =>
        new Promise(done => {
          resolve = done
        })
    )
  const submit = vi.fn()
  setTestUrl('/traces?q=' + encodeURIComponent('name = "restored"'))
  const result = renderWithContexts(SearchEditor, {
    signal: 'traces',
    onSearchRequest: submit,
  })
  await waitFor(() => expect(fields).toHaveBeenCalledTimes(1))
  expect(submit).not.toHaveBeenCalled()
  const editor = EditorView.findFromDOM(
    result.container.querySelector('.cm-editor')!
  )!
  editor.dispatch({
    changes: {
      from: 0,
      to: editor.state.doc.length,
      insert: 'name = "edited"',
    },
  })
  resolve([])
  await new Promise(resolve => setTimeout(resolve, 0))
  expect(submit).not.toHaveBeenCalled()
})

it('submits an untouched restored query after its definitions arrive', async () => {
  let resolve!: (fields: FieldDefinition[]) => void
  vi.spyOn(telemetryAPI, 'getTraceAttributeDefinitions').mockImplementation(
    () =>
      new Promise(done => {
        resolve = done
      })
  )
  const submit = vi.fn()
  setTestUrl(
    '/traces?q=' +
      encodeURIComponent(
        'span.attributes["attempt"]::BIGINT = 9007199254740993'
      )
  )
  renderWithContexts(SearchEditor, {
    signal: 'traces',
    onSearchRequest: submit,
  })
  await waitFor(() => expect(resolve).toBeDefined())
  expect(submit).not.toHaveBeenCalled()
  resolve([])
  await waitFor(() => expect(submit).toHaveBeenCalledTimes(1))
  expect(JSON.stringify(submit.mock.calls[0])).toContain('9007199254740993')
})

it('waits for attribute definitions on first trigger so owner-less attribute values complete immediately', async () => {
  const serviceNameField = createPathFieldReference(
    'resource',
    ['attributes', 'service.name'],
    'string',
    'traces'
  )!
  let resolveDefinitions!: (fields: FieldDefinition[]) => void
  vi.spyOn(telemetryAPI, 'getTraceAttributeDefinitions').mockImplementation(
    () =>
      new Promise(done => {
        resolveDefinitions = done
      })
  )
  const matches = vi
    .spyOn(telemetryAPI, 'searchAttributeMatches')
    .mockResolvedValue([
      makeAttributeMatch('resource', 'service.name', ['checkout', 'payments']),
    ])

  setTestUrl('/traces')
  const result = renderWithContexts(SearchEditor, {
    signal: 'traces',
    onSearchRequest: vi.fn(),
  })
  const editor = EditorView.findFromDOM(
    result.container.querySelector('.cm-editor')!
  )!
  const doc = 'service.name = '
  editor.dispatch({
    changes: { from: 0, to: 0, insert: doc },
    selection: { anchor: doc.length },
  })

  expect(startCompletion(editor)).toBe(true)
  await waitFor(() => expect(resolveDefinitions).toBeDefined())
  expect(matches).not.toHaveBeenCalled()

  resolveDefinitions([serviceNameField])
  await waitFor(() => expect(completionStatus(editor.state)).toBe('active'))
  expect(matches).toHaveBeenCalledTimes(1)
  expect(currentCompletions(editor.state).map(option => option.label)).toEqual([
    'checkout',
    'payments',
  ])
})

it('aborts an in-flight searchAttributeMatches RPC when the user keeps typing', async () => {
  const serviceNameField = createPathFieldReference(
    'resource',
    ['attributes', 'service.name'],
    'string',
    'traces'
  )!
  vi.spyOn(telemetryAPI, 'getTraceAttributeDefinitions').mockResolvedValue([
    serviceNameField,
  ])
  const signals: Array<AbortSignal | undefined> = []
  const matches = vi
    .spyOn(telemetryAPI, 'searchAttributeMatches')
    .mockImplementation((term, _options, abort) => {
      signals.push(abort)
      if (term === '') {
        return new Promise(() => {})
      }
      return Promise.resolve([
        makeAttributeMatch('resource', 'service.name', ['checkout']),
      ])
    })

  setTestUrl('/traces')
  const result = renderWithContexts(SearchEditor, {
    signal: 'traces',
    onSearchRequest: vi.fn(),
  })
  const editor = EditorView.findFromDOM(
    result.container.querySelector('.cm-editor')!
  )!
  const doc = 'service.name = '
  editor.dispatch({
    changes: { from: 0, to: 0, insert: doc },
    selection: { anchor: doc.length },
  })

  expect(startCompletion(editor)).toBe(true)
  await waitFor(() => expect(matches).toHaveBeenCalledTimes(1))
  expect(signals[0]?.aborted).toBe(false)

  editor.dispatch({
    changes: { from: doc.length, insert: 'c' },
    selection: { anchor: doc.length + 1 },
    userEvent: 'input.type',
  })

  await waitFor(() => expect(signals[0]?.aborted).toBe(true))
  await waitFor(() => expect(completionStatus(editor.state)).toBe('active'))
  expect(currentCompletions(editor.state).map(option => option.label)).toEqual([
    'checkout',
  ])
})

it('cancels in-flight field value, attribute value, and definition reads on unmount', async () => {
  const serviceNameField = createPathFieldReference(
    'resource',
    ['attributes', 'service.name'],
    'string',
    'traces'
  )!
  let fieldValuesSignal: AbortSignal | undefined
  let attributeValuesSignal: AbortSignal | undefined

  vi.spyOn(telemetryAPI, 'getTraceAttributeDefinitions').mockResolvedValue([
    serviceNameField,
  ])
  vi.spyOn(telemetryAPI, 'getFieldValueCompletions').mockImplementation(
    (_signal, _field, _term, _limit, abort) => {
      fieldValuesSignal = abort
      return new Promise(() => {})
    }
  )
  vi.spyOn(telemetryAPI, 'searchAttributeMatches').mockImplementation(
    (_term, _options, abort) => {
      attributeValuesSignal = abort
      return new Promise(() => {})
    }
  )

  setTestUrl('/traces')
  const firstRender = renderWithContexts(SearchEditor, {
    signal: 'traces',
    onSearchRequest: vi.fn(),
  })
  const firstEditor = EditorView.findFromDOM(
    firstRender.container.querySelector('.cm-editor')!
  )!
  const nameDoc = 'name = '
  firstEditor.dispatch({
    changes: { from: 0, to: 0, insert: nameDoc },
    selection: { anchor: nameDoc.length },
  })
  expect(startCompletion(firstEditor)).toBe(true)
  await waitFor(() => expect(fieldValuesSignal).toBeDefined())
  expect(fieldValuesSignal?.aborted).toBe(false)

  const attrDoc = 'service.name = '
  firstEditor.dispatch({
    changes: { from: 0, to: firstEditor.state.doc.length, insert: attrDoc },
    selection: { anchor: attrDoc.length },
  })
  expect(startCompletion(firstEditor)).toBe(true)
  await waitFor(() => expect(attributeValuesSignal).toBeDefined())
  expect(attributeValuesSignal?.aborted).toBe(false)

  firstRender.unmount()
  expect(fieldValuesSignal?.aborted).toBe(true)
  expect(attributeValuesSignal?.aborted).toBe(true)

  let definitionsSignal: AbortSignal | undefined
  vi.spyOn(telemetryAPI, 'getTraceAttributeDefinitions').mockImplementation(
    abort => {
      definitionsSignal = abort
      return new Promise(() => {})
    }
  )
  const secondRender = renderWithContexts(SearchEditor, {
    signal: 'traces',
    onSearchRequest: vi.fn(),
  })
  await fireEvent.focus(
    secondRender.getByRole('textbox', { name: 'Search traces' })
  )
  await waitFor(() => expect(definitionsSignal).toBeDefined())
  expect(definitionsSignal?.aborted).toBe(false)

  secondRender.unmount()
  expect(definitionsSignal?.aborted).toBe(true)
})

it('shows streamlined grammar help copy and surfaces targeted diagnostics on submit', async () => {
  vi.spyOn(telemetryAPI, 'getTraceAttributeDefinitions').mockResolvedValue([])
  const errors: Array<string | null> = []
  const submitted = vi.fn()
  setTestUrl('/traces')
  const view = renderWithContexts(SearchEditor, {
    signal: 'traces',
    onSearchRequest: submitted,
    onSearchError: err => errors.push(err),
  })

  const dialog = view.container.querySelector('dialog')!
  expect(dialog.textContent).toContain('CONTAINS')
  expect(dialog.textContent).toContain('NOT CONTAINS')
  expect(dialog.textContent).toContain('"checkout" and statusCode = Error')
  expect(dialog.textContent).not.toContain('LIKE')
  expect(dialog.textContent).not.toContain('WHERE')
  expect(dialog.textContent).not.toContain('search("checkout")')

  const editor = EditorView.findFromDOM(
    view.container.querySelector('.cm-editor')!
  )!
  const submitButton = view.getByRole('button', { name: 'Search (Enter)' })

  // Trigger definition load before testing synchronous submit validation.
  await fireEvent.focus(screen.getByRole('textbox', { name: 'Search traces' }))
  await waitFor(() =>
    expect(telemetryAPI.getTraceAttributeDefinitions).toHaveBeenCalledTimes(1)
  )

  for (const [query, expectedError] of [
    ['statusCode <> Error', 'Use != for inequality'],
    ["name LIKE 'GET %'", 'Use CONTAINS for substrings or REGEXP for patterns'],
    ['WHERE statusCode = Error', 'Omit leading WHERE in search queries'],
    [
      'search("checkout")',
      'Use a quoted string "..." directly instead of search("...")',
    ],
    [
      'EXISTS(statusCode)',
      'Use IS NOT NULL or IS NULL to check whether a field is present',
    ],
  ] as const) {
    editor.dispatch({
      changes: { from: 0, to: editor.state.doc.length, insert: query },
    })
    await fireEvent.click(submitButton)
    await waitFor(() => expect(errors.at(-1)).toBe(expectedError))
  }

  editor.dispatch({
    changes: {
      from: 0,
      to: editor.state.doc.length,
      insert: '"checkout" and statusCode = Error',
    },
  })
  await fireEvent.click(submitButton)
  await waitFor(() => expect(submitted).toHaveBeenCalledTimes(1))
  expect(errors.at(-1)).toBeNull()
})
