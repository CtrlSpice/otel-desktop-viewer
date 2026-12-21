// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import DetailProperty from './DetailProperty.svelte'
import DetailPropertyAttachHarness from '@/test/harnesses/DetailPropertyAttachHarness.svelte'
import AttributeValue from './AttributeValue.svelte'
import { foldAll, foldedRanges } from '@codemirror/language'
import { jsonEditorView } from '@/test/json-editor-helpers'
import {
  valuePresentation,
  valuePresentationKey,
} from '@/state/value-presentation.svelte'
import * as detailValue from './detail-value'

describe('DetailProperty copy controls', () => {
  it('serializes exact native Copy only on request and uses the current value', async () => {
    const user = userEvent.setup()
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    const serialize = vi.spyOn(detailValue, 'attributeValueCopy')
    const result = render(DetailProperty, {
      fieldName: 'payload',
      fieldType: 'array',
      typedValue: {
        kind: 'array',
        value: [{ kind: 'int64', value: 9007199254740993n }],
      },
    })
    expect(serialize).not.toHaveBeenCalled()
    expect(result.container.querySelector('.cm-editor')).toBeNull()
    expect(result.container).toHaveTextContent('9007199254740993')
    await user.click(screen.getByRole('button', { name: 'Copy payload' }))
    expect(serialize).toHaveBeenCalledTimes(1)
    expect(copy).toHaveBeenLastCalledWith('[\n  9007199254740993\n]')
    await result.rerender({
      fieldName: 'payload',
      fieldType: 'array',
      typedValue: { kind: 'array', value: [{ kind: 'double', value: -0 }] },
    })
    expect(serialize).toHaveBeenCalledTimes(1)
    await user.click(screen.getByRole('button', { name: 'Copy payload' }))
    expect(serialize).toHaveBeenCalledTimes(2)
    expect(copy).toHaveBeenLastCalledWith('[\n  -0\n]')
    serialize.mockRestore()
  })

  it.each(['body', 'output', 'attributes'])(
    'formats nested runtime code in shared %s Details without changing Copy or type',
    async fieldName => {
      const user = userEvent.setup()
      const copy = vi
        .spyOn(navigator.clipboard, 'writeText')
        .mockResolvedValue()
      const inner =
        '{"event":{"location":{"workspaceID":undefined},"created":9223372036854775807}}'
      const result = render(DetailProperty, {
        fieldName,
        fieldType: 'array',
        typedValue: {
          kind: 'array',
          value: [
            { kind: 'string', value: 'event' },
            { kind: 'string', value: inner },
          ],
        },
      })
      await user.click(
        screen.getByRole('button', { name: 'Full document / Find' })
      )
      const view = jsonEditorView(result.container)
      expect(view.state.doc.toString()).toContain('"workspaceID": undefined')
      await user.click(
        screen.getByRole('button', { name: `Expand all ${fieldName} JSON` })
      )
      expect(
        result.container.querySelector('.json-runtime-literal')
      ).toHaveTextContent('undefined')
      expect(
        result.container.querySelector('.detail-property__type')
      ).toHaveTextContent('array')
      await user.click(
        screen.getByRole('button', { name: `Copy ${fieldName}` })
      )
      expect(copy).toHaveBeenCalledExactlyOnceWith(
        JSON.stringify(['event', inner], null, 2)
      )
      const document = view.state.doc.toString()
      await user.click(
        screen.getByRole('button', { name: `Collapse all ${fieldName} JSON` })
      )
      await result.rerender({ fieldName })
      expect(view.state.doc.toString()).toBe(document)
      expect(foldedRanges(view.state).size).toBeGreaterThan(0)
    }
  )

  it('opens the first JSON level and copies the entire source through header controls', async () => {
    const user = userEvent.setup()
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    const source =
      '{"outer":{"deep":{"id":9223372036854775807}},"items":[{"keep":-0}]}'
    const result = render(DetailProperty, {
      fieldName: 'Output',
      fieldType: 'string',
      fieldValue: source,
    })
    const view = jsonEditorView(result.container)
    const ranges: string[] = []
    foldedRanges(view.state).between(0, view.state.doc.length, (from, to) => {
      ranges.push(view.state.doc.sliceString(from, to).replace(/\s/g, ''))
    })
    expect(ranges).toEqual(['"deep":{"id":9223372036854775807}', '{"keep":-0}'])
    expect(screen.queryByRole('button', { name: 'Show more' })).toBeNull()
    const header = result.container.querySelector('.detail-property__header')!
    const expand = screen.getByRole('button', {
      name: 'Expand all Output JSON',
    })
    const collapse = screen.getByRole('button', {
      name: 'Collapse all Output JSON',
    })
    expect(header).toContainElement(expand)
    expect(header).toContainElement(collapse)
    await user.click(expand)
    expect(foldedRanges(view.state).size).toBe(0)
    await user.click(collapse)
    expect(foldedRanges(view.state).size).toBeGreaterThan(0)
    await user.click(screen.getByRole('button', { name: 'Copy Output' }))
    expect(copy).toHaveBeenCalledExactlyOnceWith(source)
    const editorNode = result.container.querySelector('.cm-editor')
    await result.rerender({ fieldValue: '{"next":{"child":{"value":true}}}' })
    expect(jsonEditorView(result.container)).toBe(view)
    expect(result.container.querySelector('.cm-editor')).toBe(editorNode)
    expect(foldedRanges(view.state).size).toBe(1)
    expect(view.state.doc.toString()).toContain('"value": true')
  })

  it('formats a stringified object inside a log body but copies the received array', async () => {
    const user = userEvent.setup()
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    const inner = '{"path":"/recorded/config.jsonc"}'
    const { container } = render(DetailProperty, {
      fieldName: 'body',
      fieldType: 'array',
      typedValue: {
        kind: 'array',
        value: [
          { kind: 'string', value: 'loading' },
          { kind: 'string', value: inner },
        ],
      },
    })
    await user.click(
      screen.getByRole('button', { name: 'Full document / Find' })
    )
    expect(jsonEditorView(container).state.doc.toString()).toBe(
      '[\n  "loading",\n  {\n    "path": "/recorded/config.jsonc"\n  }\n]'
    )
    await user.click(screen.getByRole('button', { name: 'Copy body' }))
    expect(copy).toHaveBeenCalledExactlyOnceWith(
      JSON.stringify(['loading', inner], null, 2)
    )
  })

  it('colours the value without changing its copy text or colouring the field header', async () => {
    const user = userEvent.setup()
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    const { container } = render(DetailProperty, {
      fieldName: 'severityText',
      fieldType: 'string',
      fieldValue: 'CUSTOM ERROR',
      valueColor: 'var(--color-error)',
    })
    expect(
      container
        .querySelector<HTMLElement>('[data-field="severityText"]')!
        .style.getPropertyValue('--detail-property-value-color')
    ).toBe('var(--color-error)')
    expect(
      container.querySelector<HTMLElement>('.detail-property__header')!.style
        .color
    ).toBe('')
    await user.click(screen.getByRole('button', { name: 'Copy severityText' }))
    expect(copy).toHaveBeenCalledWith('CUSTOM ERROR')
  })

  it('keeps key and type together, followed by contextual Copy opening left', () => {
    const { container } = render(DetailProperty, {
      fieldName: 'name',
      fieldType: 'string',
      fieldValue: 'value',
    })
    const header = container.querySelector('.detail-property__header')!
    expect(header.firstElementChild).toHaveClass('detail-property__heading')
    expect(header.firstElementChild).toHaveTextContent('name · string')
    const copy = screen.getByRole('button', { name: 'Copy name' })
    expect(copy).toHaveClass('value-copy--contextual')
    expect(copy).toHaveClass('tooltip-left')
    expect(copy).not.toHaveClass('tooltip-right')
    expect(header.querySelector(':scope > .value-copy')).toBe(copy)
    expect(header).toContainElement(copy)
    expect(
      container.querySelector('.detail-property__body')
    ).not.toContainElement(copy)
  })

  it('copies only through the explicit copy button, not the card or value', async () => {
    const user = userEvent.setup()
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    const { container } = render(DetailProperty, {
      fieldName: 'name',
      fieldType: 'string',
      fieldValue: 'whole card',
    })
    await user.click(container.querySelector('.detail-property__header')!)
    await user.click(container.querySelector('.detail-property__body')!)
    await user.click(screen.getByText('whole card'))
    expect(copy).not.toHaveBeenCalled()
    await user.click(screen.getByRole('button', { name: 'Copy name' }))
    expect(copy).toHaveBeenCalledExactlyOnceWith('whole card')
  })

  it('puts the shared hover and selection surface on a card, not the table row', () => {
    const { container } = render(DetailProperty, {
      fieldName: 'name',
      fieldType: 'string',
      fieldValue: 'example',
    })
    const row = container.querySelector('tr')!
    const card = container.querySelector('.detail-property__card')!
    expect(row).not.toHaveClass('table-row', 'item-state')
    expect(card).toHaveClass('item-state')
    expect(card.querySelector('.detail-property__header')).not.toBeNull()
    expect(card.querySelector('.detail-property__body')).not.toBeNull()
  })

  it('places readable timestamps above exact raw values, with Copy beside their key', async () => {
    const user = userEvent.setup()
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    const { container } = render(DetailProperty, {
      fieldName: 'startTimeUnixNano',
      fieldType: 'fixed64',
      fieldValue: '1700000000000000001',
      timestampLabel: '2023-11-14, 14:13:20.000 PST',
    })
    const cell = container.querySelector('.detail-property__card')!
    expect(cell.children).toHaveLength(2)
    expect(cell.children[0]).toHaveClass('detail-property__header')
    expect(cell.children[1]).toHaveClass('detail-property__body')
    const content = cell.querySelector('.detail-property__body')!
    expect(content.querySelector('.detail-property__value')).toHaveTextContent(
      '2023-11-14, 14:13:20.000 PST'
    )
    expect(
      content.querySelector('.detail-property__raw-timestamp')
    ).toHaveTextContent('1700000000000000001')
    const button = screen.getByRole('button', {
      name: 'Copy startTimeUnixNano',
    })
    expect(
      cell.querySelector('.detail-property__heading')!.nextElementSibling
    ).toBe(button)
    await user.click(button)
    expect(copy).toHaveBeenCalledWith('1700000000000000001')
  })

  it('shows an enum code and parenthesized label together but copies only the code', async () => {
    const user = userEvent.setup()
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    const { container } = render(DetailProperty, {
      fieldName: 'kind',
      fieldType: 'enum',
      fieldValue: '2',
      valueLabel: 'Server',
    })
    const value = container.querySelector('.detail-property__value')!
    expect(value).toHaveTextContent('2 (Server)')
    expect(
      value.querySelector('.detail-property__annotation')
    ).toHaveTextContent('(Server)')
    await user.click(screen.getByRole('button', { name: 'Copy kind' }))
    expect(copy).toHaveBeenCalledWith('2')
  })

  it.each([
    ['status.code', 'enum', '2'],
    ['status.message', 'string', 'received error message'],
  ])(
    'copies the error-toned %s value without changing its contents',
    async (fieldName, fieldType, fieldValue) => {
      const user = userEvent.setup()
      const copy = vi
        .spyOn(navigator.clipboard, 'writeText')
        .mockResolvedValue()
      render(DetailProperty, {
        fieldName,
        fieldType,
        fieldValue,
        valueTone: 'error',
      })
      await user.click(
        screen.getByRole('button', { name: `Copy ${fieldName}` })
      )
      expect(copy).toHaveBeenCalledWith(fieldValue)
    }
  )

  it.each(['string', 'int64', 'bool', 'map', 'empty'])(
    'keeps the %s type and provenance on the heading line',
    fieldType => {
      const { container } = render(DetailProperty, {
        fieldName: 'example',
        fieldType,
        fieldValue: 'value',
        origin: 'scope',
      })
      const key = container.querySelector('.detail-property__key')!
      const badge = container.querySelector<HTMLElement>(
        '.detail-property__type'
      )!
      expect(
        container.querySelector('.detail-property__header > .value-copy')
      ).toBe(screen.getByRole('button', { name: 'Copy example (scope)' }))
      expect(key).toHaveTextContent(`example · ${fieldType}`)
      expect(key).toContainElement(badge)
      expect(badge).toHaveTextContent(fieldType)
      expect(badge.style.color).toBe('')
      expect(badge).not.toHaveClass('badge-soft')
      expect(badge).not.toHaveClass('badge-outline')
      const origin = container.querySelector<HTMLElement>(
        '.detail-property__origin'
      )!
      expect(
        container.querySelector('.detail-property__heading')
      ).toContainElement(origin)
      expect(
        container.querySelector('.detail-property__heading')
      ).toHaveTextContent(`example · ${fieldType} · scope`)
      expect(origin).toHaveTextContent(/^scope$/)
      expect(origin).not.toHaveClass('badge-soft')
      expect(origin).not.toHaveClass('badge-outline')
      expect(
        container.querySelector('.detail-property__header')
      ).toContainElement(
        screen.getByRole('button', { name: 'Copy example (scope)' })
      )
    }
  )

  it('copies raw strings beside the key without presentation quotes', async () => {
    const user = userEvent.setup()
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    const { container } = render(DetailProperty, {
      fieldName: 'service.name',
      fieldType: 'string',
      fieldValue: 'checkout',
      origin: 'resource',
    })
    const button = screen.getByRole('button', {
      name: 'Copy service.name (resource)',
    })
    expect(button.closest('.detail-property__header')).not.toBeNull()
    expect(container.querySelector('.detail-property__body button')).toBeNull()
    await user.click(button)
    expect(copy).toHaveBeenCalledWith('checkout')
    expect(screen.getByRole('status')).toHaveTextContent(
      'Copied service.name (resource).'
    )
    expect(screen.getByText('checkout')).toBeInTheDocument()
  })

  it.each([undefined, 'resource'])(
    'keeps Copy beside the key when the type is hidden and origin is %s',
    origin => {
      const { container } = render(DetailProperty, {
        fieldName: 'name',
        fieldType: 'string',
        fieldValue: 'value',
        showType: false,
        origin,
      })
      const header = container.querySelector('.detail-property__header')!
      const copy = screen.getByRole('button', {
        name: origin ? 'Copy name (resource)' : 'Copy name',
      })
      expect(header).toContainElement(copy)
      expect(header.querySelector(':scope > .value-copy')).toBe(copy)
      expect(container.querySelector('.detail-property__type')).toBeNull()
      if (origin) {
        expect(
          container.querySelector('.detail-property__origin')
        ).toHaveTextContent(origin)
        expect(
          header.querySelector('.detail-property__heading')
        ).toContainElement(container.querySelector('.detail-property__origin'))
      } else {
        expect(container.querySelector('.detail-property__origin')).toBeNull()
      }
    }
  )

  it('copies the entire formatted structured value, with exact int64 digits', async () => {
    const user = userEvent.setup()
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    const { container } = render(DetailProperty, {
      fieldName: 'body',
      fieldType: 'map',
      typedValue: {
        kind: 'map',
        value: [
          {
            key: 'sequence',
            value: { kind: 'int64', value: 9_223_372_036_854_775_807n },
          },
          { key: 'ready', value: { kind: 'bool', value: false } },
        ],
      },
    })
    await user.click(screen.getByRole('button', { name: 'Copy body' }))
    expect(copy).toHaveBeenCalledWith(
      '{\n  "sequence": 9223372036854775807,\n  "ready": false\n}'
    )
    await user.click(
      screen.getByRole('button', { name: 'Full document / Find' })
    )
    expect(copy.mock.calls[0]![0]).toBe(
      jsonEditorView(container).state.doc.toString()
    )
  })

  it.each(['body', 'gen_ai.input.messages'])(
    'copies the complete %s even while its structure is collapsed',
    async fieldName => {
      const user = userEvent.setup()
      const copy = vi
        .spyOn(navigator.clipboard, 'writeText')
        .mockResolvedValue()
      const { container } = render(DetailProperty, {
        fieldName,
        fieldType: 'map',
        typedValue: {
          kind: 'map',
          value: [
            {
              key: 'same',
              value: { kind: 'int64', value: 9_223_372_036_854_775_807n },
            },
            { key: 'same', value: { kind: 'double', value: -0 } },
          ],
        },
      })
      await user.click(
        screen.getByRole('button', { name: `Collapse ${fieldName}` })
      )
      expect(container.querySelector('.cm-editor')).toBeNull()
      expect(
        screen.getByRole('button', { name: `Expand ${fieldName}` })
      ).toHaveAttribute('aria-expanded', 'false')
      expect(screen.getByText('9223372036854775807')).not.toBeVisible()
      expect(copy).not.toHaveBeenCalled()
      await user.click(
        screen.getByRole('button', { name: `Copy ${fieldName}` })
      )
      expect(copy).toHaveBeenCalledWith(
        '{\n  "same": 9223372036854775807,\n  "same": -0\n}'
      )
    }
  )

  it.each([false, true])(
    'renders ordinary strings as text (typed: %s) while copying exact whitespace',
    async typed => {
      const user = userEvent.setup()
      const copy = vi
        .spyOn(navigator.clipboard, 'writeText')
        .mockResolvedValue()
      const text = 'heatmap-playground\n  heatmap-design-playground'
      const { container } = render(DetailProperty, {
        fieldName: 'service.name',
        fieldType: 'string',
        ...(typed
          ? { typedValue: { kind: 'string' as const, value: text } }
          : { fieldValue: text }),
      })
      expect(
        container.querySelector('.attribute-value--text')!.textContent
      ).toContain(text)
      expect(container.querySelector('pre')).toBeNull()
      await user.click(
        screen.getByRole('button', { name: 'Copy service.name' })
      )
      expect(copy).toHaveBeenCalledWith(text)
    }
  )

  it.each([false, true])(
    'formats JSON strings but copies original source (typed: %s)',
    async typed => {
      const user = userEvent.setup()
      const copy = vi
        .spyOn(navigator.clipboard, 'writeText')
        .mockResolvedValue()
      const text = '{"id":9223372036854775807,"items":["hello",false]}'
      const { container } = render(DetailProperty, {
        fieldName: 'body',
        fieldType: 'string',
        ...(typed
          ? { typedValue: { kind: 'string' as const, value: text } }
          : { fieldValue: text }),
      })
      expect(container.querySelector('.cm-content')).toHaveTextContent(
        '9223372036854775807'
      )
      expect(jsonEditorView(container).state.doc.toString()).toContain(
        '\n  "items": [\n    "hello",'
      )
      foldAll(jsonEditorView(container))
      expect(container.querySelector('.cm-foldPlaceholder')).toHaveTextContent(
        '…'
      )
      expect(container.querySelector('.cm-content')).not.toHaveTextContent(
        '9223372036854775807'
      )
      await user.click(screen.getByRole('button', { name: 'Copy body' }))
      expect(copy).toHaveBeenCalledWith(text)
    }
  )

  it.each([
    ['traceId', 'custom-id'],
    ['value', 'c7dc4131-2ce3-4d1c-a50b-cc10592aad7c'],
    ['sequence', '9223372036854775807'],
  ])(
    'displays technical string %s without JSON wrapper quotes',
    (fieldName, fieldValue) => {
      const { container } = render(DetailProperty, {
        fieldName,
        fieldType: 'string',
        fieldValue,
      })
      expect(
        container.querySelector('.attribute-value--text')?.textContent?.trim()
      ).toBe(fieldValue)
    }
  )

  it('announces clipboard failure without falsely marking the value copied', async () => {
    const user = userEvent.setup()
    vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(
      new Error('denied')
    )
    render(DetailProperty, {
      fieldName: 'name',
      fieldType: 'string',
      fieldValue: 'hello',
    })
    const button = screen.getByRole('button', { name: 'Copy name' })
    await user.click(button)
    expect(screen.getByRole('status')).toHaveTextContent('Could not copy name.')
    expect(button).not.toHaveClass('value-copy--copied')
  })

  it('clears success feedback when the selected value changes', async () => {
    const user = userEvent.setup()
    vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    const { rerender } = render(DetailProperty, {
      fieldName: 'name',
      fieldType: 'string',
      fieldValue: 'first',
    })
    await user.click(screen.getByRole('button', { name: 'Copy name' }))
    await rerender({
      fieldName: 'name',
      fieldType: 'string',
      fieldValue: 'second',
    })
    expect(screen.getByRole('status').textContent).toBe('')
    expect(screen.getByRole('button', { name: 'Copy name' })).not.toHaveClass(
      'value-copy--copied'
    )
  })

  it('clamps long plain values by default with ExpandableValue and skips clamping when clampValue is false', async () => {
    const user = userEvent.setup()
    const style = document.createElement('div').style
    style.lineHeight = '21px'
    const getComputedStyleSpy = vi
      .spyOn(window, 'getComputedStyle')
      .mockReturnValue(style)
    const scrollHeightSpy = vi
      .spyOn(HTMLElement.prototype, 'scrollHeight', 'get')
      .mockReturnValue(220)

    try {
      const longText = 'line 1\nline 2\nline 3\nline 4\nline 5\nline 6'
      const view = render(DetailProperty, {
        fieldName: 'error_message',
        fieldType: 'string',
        fieldValue: longText,
        sourceKey: 'step-1',
      })

      const toggle = await screen.findByRole('button', { name: 'Show more' })
      expect(toggle).toHaveAttribute('aria-expanded', 'false')
      expect(
        view.container.querySelector('.detail-pair__value--clamped')
      ).not.toBeNull()

      await user.click(toggle)
      expect(screen.getByRole('button', { name: 'Show less' })).toHaveAttribute(
        'aria-expanded',
        'true'
      )
      expect(
        view.container.querySelector('.detail-pair__value--clamped')
      ).toBeNull()

      await view.rerender({
        fieldName: 'error_message',
        fieldType: 'string',
        fieldValue: longText,
        clampValue: false,
        sourceKey: 'step-2',
      })
      expect(screen.queryByRole('button', { name: 'Show more' })).toBeNull()
      expect(screen.queryByRole('button', { name: 'Show less' })).toBeNull()
      expect(
        view.container.querySelector('.detail-pair__value--clamped')
      ).toBeNull()
      expect(
        view.container.querySelector('.attribute-value--text')
      ).toHaveTextContent('line 1 line 2 line 3 line 4 line 5 line 6')
    } finally {
      getComputedStyleSpy.mockRestore()
      scrollHeightSpy.mockRestore()
    }
  })

  it('omits Collapse all and Expand all on flat 1-level JSON and renders size-5 folding controls only for nested structures', () => {
    const flatMapResult = render(DetailProperty, {
      fieldName: 'flat_map',
      fieldType: 'map',
      typedValue: {
        kind: 'map',
        value: [
          {
            key: 'query',
            value: { kind: 'string', value: 'rate(http_requests[5m])' },
          },
          { key: 'limit', value: { kind: 'int64', value: 10n } },
        ],
      },
    })
    expect(
      screen.queryByRole('group', { name: 'JSON folding for flat_map' })
    ).toBeNull()
    expect(
      screen.queryByRole('button', { name: 'Collapse all flat_map JSON' })
    ).toBeNull()
    expect(
      screen.queryByRole('button', { name: 'Expand all flat_map JSON' })
    ).toBeNull()
    flatMapResult.unmount()

    const flatStringResult = render(DetailProperty, {
      fieldName: 'flat_json',
      fieldType: 'string',
      fieldValue:
        '{"command":"kubectl logs pod/web-1","pattern":"rate(foo[5m])"}',
    })
    expect(
      screen.queryByRole('group', { name: 'JSON folding for flat_json' })
    ).toBeNull()
    flatStringResult.unmount()

    const flatArrayResult = render(DetailProperty, {
      fieldName: 'flat_array',
      fieldType: 'array',
      typedValue: {
        kind: 'array',
        value: [
          { kind: 'string', value: 'alpha' },
          { kind: 'string', value: 'beta' },
        ],
      },
    })
    expect(
      screen.queryByRole('group', { name: 'JSON folding for flat_array' })
    ).toBeNull()
    flatArrayResult.unmount()

    const nestedResult = render(DetailProperty, {
      fieldName: 'nested_json',
      fieldType: 'string',
      fieldValue: '{"outer":{"inner":1}}',
    })
    const foldGroup = screen.getByRole('group', {
      name: 'JSON folding for nested_json',
    })
    expect(foldGroup).toHaveClass('detail-property__folding')
    expect(
      screen.getByRole('button', { name: 'Collapse all nested_json JSON' })
    ).toBeVisible()
    expect(
      screen.getByRole('button', { name: 'Expand all nested_json JSON' })
    ).toBeVisible()
    nestedResult.unmount()
  })

  it('renders non-JSON markdown prose via MarkdownText with blockClamp Show more and preserves exact raw Copy', async () => {
    const user = userEvent.setup()
    const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    const style = document.createElement('div').style
    style.lineHeight = '21px'
    const getComputedStyleSpy = vi
      .spyOn(window, 'getComputedStyle')
      .mockReturnValue(style)
    const scrollHeightSpy = vi
      .spyOn(HTMLElement.prototype, 'scrollHeight', 'get')
      .mockReturnValue(220)

    const mdText = [
      '# Diagnosis',
      '',
      'Root cause identified:',
      '',
      '- **Pool exhaustion** in `checkout-api`',
      '- Downstream `503` retries',
    ].join('\n')

    try {
      const view = render(DetailProperty, {
        fieldName: 'output',
        fieldType: 'string',
        typedValue: { kind: 'string', value: mdText },
        markdown: true,
        sourceKey: 'case-1',
      })

      expect(view.container.querySelector('.markdown-text')).not.toBeNull()
      expect(
        view.container.querySelector('.markdown-text [role="heading"]')
      ).toHaveTextContent('Diagnosis')
      expect(
        view.container.querySelector('.markdown-text ul')
      ).toHaveTextContent('Pool exhaustion in checkout-api')
      expect(
        view.container.querySelector('.detail-pair__value--clamped')
      ).toBeNull()
      expect(
        view.container.querySelector('.detail-pair__value--clamped-block')
      ).not.toBeNull()

      const showMore = await screen.findByRole('button', { name: 'Show more' })
      expect(showMore).toHaveAttribute('aria-expanded', 'false')
      await user.click(showMore)
      expect(screen.getByRole('button', { name: 'Show less' })).toHaveAttribute(
        'aria-expanded',
        'true'
      )
      expect(
        view.container.querySelector('.detail-pair__value--clamped-block')
      ).toBeNull()

      await user.click(screen.getByRole('button', { name: 'Copy output' }))
      expect(copy).toHaveBeenLastCalledWith(mdText)
      view.unmount()
    } finally {
      getComputedStyleSpy.mockRestore()
      scrollHeightSpy.mockRestore()
    }
  })

  it('keeps valid JSON using JsonEditor with folding even when markdown and preformatted are true', async () => {
    const user = userEvent.setup()
    const nestedJson = '{"summary":{"nested":{"status":"ok"}}}'
    const view = render(DetailProperty, {
      fieldName: 'output',
      fieldType: 'string',
      typedValue: { kind: 'string', value: nestedJson },
      markdown: true,
      preformatted: true,
    })

    expect(view.container.querySelector('.markdown-text')).toBeNull()
    expect(view.container.querySelector('.attribute-value__pre')).toBeNull()
    const editor = jsonEditorView(view.container)
    expect(foldedRanges(editor.state).size).toBe(1)

    await user.click(
      screen.getByRole('button', { name: 'Expand all output JSON' })
    )
    expect(foldedRanges(editor.state).size).toBe(0)
    await user.click(
      screen.getByRole('button', { name: 'Collapse all output JSON' })
    )
    expect(foldedRanges(editor.state).size).toBeGreaterThan(0)
    view.unmount()
  })

  it('renders preformatted monospace pre blocks and enforces AttributeValue priority order', () => {
    const cliTable = [
      'NAME         READY   STATUS    RESTARTS',
      'checkout-0   1/1     Running   0',
      'checkout-1   0/1     Error     3',
    ].join('\n')

    const preResult = render(DetailProperty, {
      fieldName: 'output',
      fieldType: 'string',
      typedValue: { kind: 'string', value: cliTable },
      preformatted: true,
      clampValue: false,
    })
    const preEl = preResult.container.querySelector('pre.attribute-value__pre')
    expect(preEl).not.toBeNull()
    expect(preEl?.querySelector('code')?.textContent).toBe(cliTable)
    expect(preResult.container.querySelector('.markdown-text')).toBeNull()
    preResult.unmount()

    // AttributeValue priority: shell > valid JSON > preformatted > markdown > plain
    const shellAttr = render(AttributeValue, {
      value: { kind: 'string', value: '{"k":1}' },
      path: 'cmd',
      shell: true,
      markdown: true,
      preformatted: true,
    })
    expect(shellAttr.container.querySelector('.shell-value')).not.toBeNull()
    expect(
      shellAttr.container.querySelector('[aria-label="JSON value of cmd"]')
    ).toBeNull()
    expect(
      shellAttr.container.querySelector('[aria-label="Shell value of cmd"]')
    ).not.toBeNull()
    shellAttr.unmount()

    const jsonAttr = render(AttributeValue, {
      value: { kind: 'string', value: '{"k":1}' },
      path: 'out',
      markdown: true,
      preformatted: true,
    })
    expect(jsonAttr.container.querySelector('.cm-editor')).not.toBeNull()
    expect(
      jsonAttr.container.querySelector('pre.attribute-value__pre')
    ).toBeNull()
    expect(jsonAttr.container.querySelector('.markdown-text')).toBeNull()
    jsonAttr.unmount()

    const preOverMd = render(AttributeValue, {
      value: { kind: 'string', value: '# heading\ncol1   col2' },
      path: 'tool_out',
      preformatted: true,
      markdown: true,
    })
    expect(
      preOverMd.container.querySelector('pre.attribute-value__pre')
    ).not.toBeNull()
    expect(preOverMd.container.querySelector('.markdown-text')).toBeNull()
    preOverMd.unmount()

    const defaultPlain = render(AttributeValue, {
      value: { kind: 'string', value: '# literal heading' },
      path: 'plain',
    })
    expect(defaultPlain.container.querySelector('.markdown-text')).toBeNull()
    expect(
      defaultPlain.container.querySelector('pre.attribute-value__pre')
    ).toBeNull()
    expect(
      defaultPlain.container.querySelector('.attribute-value--text')
    ).toHaveTextContent('# literal heading')
    defaultPlain.unmount()

    // Verify DetailProperty shell presentation override takes precedence over markdown/preformatted
    const presKey = valuePresentationKey('eval', 'field', 'command')
    valuePresentation.setShell(presKey, true)
    try {
      const shellProp = render(DetailProperty, {
        fieldName: 'command',
        fieldSource: 'eval',
        fieldType: 'string',
        typedValue: { kind: 'string', value: 'kubectl get pods' },
        markdown: true,
        preformatted: true,
      })
      expect(shellProp.container.querySelector('.shell-value')).not.toBeNull()
      expect(
        shellProp.container.querySelector('pre.attribute-value__pre')
      ).toBeNull()
      shellProp.unmount()
    } finally {
      valuePresentation.setShell(presKey, false)
    }
  })

  it('syntax-highlights Markdown fenced code and honors table column alignments in MarkdownText', () => {
    const md = [
      '```sh',
      'otel-desktop-viewer query "with s as ( select count(*) from spans )"',
      '```',
      '',
      '| Service | Count | Status |',
      '| :--- | ---: | :---: |',
      '| checkout-api | 42 | ok |',
    ].join('\n')

    const view = render(DetailProperty, {
      fieldName: 'output',
      fieldType: 'string',
      typedValue: { kind: 'string', value: md },
      markdown: true,
    })

    const pre = view.container.querySelector('pre.markdown-text__pre')
    expect(pre).not.toBeNull()
    expect(pre?.textContent).toBe(
      'otel-desktop-viewer query "with s as ( select count(*) from spans )"'
    )
    expect(pre?.querySelectorAll('span[class]').length).toBeGreaterThan(1)

    const headers = Array.from(
      view.container.querySelectorAll<HTMLElement>('.markdown-text th')
    )
    expect(headers[0]?.style.textAlign).toBe('left')
    expect(headers[1]?.style.textAlign).toBe('right')
    expect(headers[2]?.style.textAlign).toBe('center')

    const cells = Array.from(
      view.container.querySelectorAll<HTMLElement>('.markdown-text td')
    )
    expect(cells[1]?.style.textAlign).toBe('right')
    expect(cells[2]?.style.textAlign).toBe('center')

    view.unmount()
  })

  it('supports hiding Copy button and disabling item-state hover highlight via showCopy and interactive props', () => {
    const view = render(DetailProperty, {
      fieldName: 'note',
      fieldType: 'string',
      fieldValue: '',
      showType: false,
      showCopy: false,
      interactive: false,
    })

    const card = view.container.querySelector('.detail-property__card')
    expect(card).not.toBeNull()
    expect(card).not.toHaveClass('item-state')
    expect(screen.queryByRole('button', { name: 'Copy note' })).toBeNull()
    expect(
      screen.queryByRole('button', { name: /Add note to chat/i })
    ).toBeNull()

    view.unmount()
  })

  it('omits Add to chat without attach context and toggles it next to Copy when context is provided', async () => {
    const user = userEvent.setup()
    const desktopView = render(DetailProperty, {
      fieldName: 'http.route',
      fieldType: 'string',
      fieldValue: '/checkout',
    })
    expect(
      screen.queryByRole('button', { name: 'Add http.route to chat' })
    ).toBeNull()
    desktopView.unmount()

    const onToggleAttach = vi.fn()
    const mcpView = render(DetailPropertyAttachHarness, {
      fieldName: 'http.route',
      fieldType: 'string',
      typedValue: { kind: 'string', value: '/checkout' },
      origin: 'span',
      onToggleAttach,
    })

    const header = mcpView.container.querySelector('.detail-property__header')!
    const copy = screen.getByRole('button', {
      name: 'Copy http.route (span)',
    })
    const addBtn = screen.getByRole('button', {
      name: 'Add http.route to chat',
    })
    expect(header.querySelector(':scope > .value-copy')).toBe(copy)
    expect(header.querySelector(':scope > .detail-property__attach')).toBe(
      addBtn
    )
    expect(addBtn).toHaveAttribute('aria-pressed', 'false')

    await user.click(addBtn)
    expect(onToggleAttach).toHaveBeenCalledExactlyOnceWith({
      fieldName: 'http.route',
      fieldType: 'string',
      origin: 'span',
      valueText: '/checkout',
    })
    const removeBtn = screen.getByRole('button', {
      name: 'Remove http.route from chat',
    })
    expect(removeBtn).toHaveAttribute('aria-pressed', 'true')
    expect(removeBtn).toHaveClass('detail-property__attach--active')

    await user.click(removeBtn)
    expect(
      screen.getByRole('button', { name: 'Add http.route to chat' })
    ).toHaveAttribute('aria-pressed', 'false')

    mcpView.unmount()
  })

  it.each([
    { interactive: false, showCopy: true },
    { interactive: true, showCopy: false },
  ])(
    'hides Add to chat when interactive=$interactive and showCopy=$showCopy even with attach context',
    ({ interactive, showCopy }) => {
      const view = render(DetailPropertyAttachHarness, {
        fieldName: 'http.route',
        fieldType: 'string',
        typedValue: { kind: 'string', value: '/checkout' },
        origin: 'span',
        interactive,
        showCopy,
      })
      expect(
        screen.queryByRole('button', { name: 'Add http.route to chat' })
      ).toBeNull()
      view.unmount()
    }
  )
})
