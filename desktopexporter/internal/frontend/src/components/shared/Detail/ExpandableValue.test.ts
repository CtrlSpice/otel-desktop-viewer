// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { tick } from 'svelte'
import { render, screen } from '@testing-library/svelte'
import ExpandableValueHarness from '@/test/harnesses/ExpandableValueHarness.svelte'
import type { AttributeValue } from '@/types/api-types'

/**
 * jsdom reports every layout measurement as 0, so "is this clipped" cannot be
 * observed here -- that part is verified in a real browser. What these cover is
 * everything around the measurement: that the control appears only when
 * something is hidden, that toggling changes the clamp, and that expansion does
 * not survive a change of value.
 */
function setClipped(clipped: boolean) {
  const style = document.createElement('div').style
  style.lineHeight = '21px'
  vi.spyOn(window, 'getComputedStyle').mockReturnValue(style)
  Object.defineProperty(HTMLElement.prototype, 'scrollHeight', {
    configurable: true,
    get() {
      return clipped ? 100 : 0
    },
  })
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
    configurable: true,
    get() {
      return 0
    },
  })
}

describe('ExpandableValue', () => {
  it('offers no control when nothing is hidden', async () => {
    setClipped(false)
    render(ExpandableValueHarness, { value: 'short' })
    await tick()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('offers the control only when something is hidden', async () => {
    setClipped(true)
    render(ExpandableValueHarness, { value: 'a'.repeat(500) })
    await tick()
    expect(
      screen.getByRole('button', { name: 'Show more' })
    ).toBeInTheDocument()
  })

  it('toggles the clamp and the label', async () => {
    setClipped(true)
    const { container } = render(ExpandableValueHarness, {
      value: 'a'.repeat(500),
    })
    await tick()
    const clamped = () =>
      !!container.querySelector('.detail-pair__value--clamped')

    expect(clamped()).toBe(true)
    screen.getByRole('button', { name: 'Show more' }).click()
    await tick()
    expect(clamped()).toBe(false)
    screen.getByRole('button', { name: 'Show less' }).click()
    await tick()
    expect(clamped()).toBe(true)
  })

  it('keeps expanded when a refresh supplies a new object with the same content', async () => {
    setClipped(true)
    const value = 'a'.repeat(500)
    const identity = (): AttributeValue => ({ kind: 'string', value })
    const { container, rerender } = render(ExpandableValueHarness, {
      value,
      identity: identity(),
    })
    await tick()
    const clamped = () =>
      !!container.querySelector('.detail-pair__value--clamped')

    screen.getByRole('button', { name: 'Show more' }).click()
    await tick()
    expect(clamped()).toBe(false)

    await rerender({ value, identity: identity() })
    await tick()
    expect(clamped()).toBe(false)

    await rerender({
      value,
      identity: { kind: 'string', value: 'b'.repeat(500) },
    })
    await tick()
    expect(clamped()).toBe(true)

    screen.getByRole('button', { name: 'Show more' }).click()
    await tick()
    expect(clamped()).toBe(false)

    await rerender({
      value,
      identity: { kind: 'int64', value: 1n },
    })
    await tick()
    expect(clamped()).toBe(true)

    screen.getByRole('button', { name: 'Show more' }).click()
    await tick()
    expect(clamped()).toBe(false)

    await rerender({
      value,
      identity: { kind: 'int64', value: 1n },
    })
    await tick()
    expect(clamped()).toBe(false)

    await rerender({
      value,
      identity: { kind: 'int64', value: 2n },
    })
    await tick()
    expect(clamped()).toBe(true)
  })

  it('distinguishes plain strings, scalar kinds, double edges, and nested containers', async () => {
    setClipped(true)
    const value = 'a'.repeat(500)
    const { container, rerender } = render(ExpandableValueHarness, {
      value,
      identity: value,
    })
    await tick()
    const clamped = () =>
      !!container.querySelector('.detail-pair__value--clamped')
    const expand = async () => {
      expect(clamped()).toBe(true)
      screen.getByRole('button', { name: 'Show more' }).click()
      await tick()
      expect(clamped()).toBe(false)
    }

    const transitions: AttributeValue[] = [
      { kind: 'string', value },
      { kind: 'string', value: '1' },
      { kind: 'int64', value: 1n },
      { kind: 'double', value: 1 },
      { kind: 'bytes', value: '1' },
      { kind: 'double', value: Number.NaN },
      { kind: 'double', value: -0 },
      { kind: 'double', value: 0 },
      { kind: 'double', value: Number.POSITIVE_INFINITY },
      { kind: 'double', value: Number.NEGATIVE_INFINITY },
      { kind: 'array', value: [{ kind: 'int64', value: 1n }] },
      { kind: 'array', value: [{ kind: 'double', value: 1 }] },
      { kind: 'array', value: [{ kind: 'string', value: 'NaN' }] },
      { kind: 'array', value: [{ kind: 'double', value: Number.NaN }] },
      {
        kind: 'map',
        value: [{ key: 'n', value: { kind: 'int64', value: 1n } }],
      },
      {
        kind: 'map',
        value: [{ key: 'n', value: { kind: 'double', value: 1 } }],
      },
    ]

    for (const next of transitions) {
      await expand()
      await rerender({ value, identity: next })
      await tick()
      expect(clamped()).toBe(true)
    }
  })

  it('tracks lazy containers by object identity without materialising value', async () => {
    setClipped(true)
    const value = 'a'.repeat(500)
    const makeLazyArray = (): AttributeValue => ({
      kind: 'array',
      childCount: 1000,
      childAt: () => ({ kind: 'int64', value: 1n }),
      get value(): AttributeValue[] {
        throw new Error('lazy array value must not be accessed')
      },
    })
    const lazyOne = makeLazyArray()
    const lazyTwo = makeLazyArray()

    const { container, rerender } = render(ExpandableValueHarness, {
      value,
      identity: lazyOne,
    })
    await tick()
    const clamped = () =>
      !!container.querySelector('.detail-pair__value--clamped')

    screen.getByRole('button', { name: 'Show more' }).click()
    await tick()
    expect(clamped()).toBe(false)

    await rerender({ value, identity: lazyOne })
    await tick()
    expect(clamped()).toBe(false)

    await rerender({ value, identity: lazyTwo })
    await tick()
    expect(clamped()).toBe(true)
  })

  // Clicking between spans should not leave a field open from the previous one:
  // the same field on the next span is a different question.
  it('collapses again when the value changes', async () => {
    setClipped(true)
    const { container, rerender } = render(ExpandableValueHarness, {
      value: 'a'.repeat(500),
    })
    await tick()
    screen.getByRole('button', { name: 'Show more' }).click()
    await tick()
    expect(container.querySelector('.detail-pair__value--clamped')).toBeNull()

    await rerender({ value: 'b'.repeat(500) })
    await tick()
    expect(
      container.querySelector('.detail-pair__value--clamped')
    ).not.toBeNull()
  })

  it('uses max-height block clamping for multi-block markdown when blockClamp is true', async () => {
    setClipped(true)
    const markdown = [
      '# Findings',
      '',
      'First paragraph summarizing issue.',
      '',
      '- Span timeout in checkout',
      '- Connection pool saturated',
    ].join('\n')
    const { container, rerender } = render(ExpandableValueHarness, {
      value: markdown,
      blockClamp: true,
      renderMarkdown: true,
    })
    await tick()

    expect(container.querySelector('.detail-pair__value--clamped')).toBeNull()
    expect(
      container.querySelector('.detail-pair__value--clamped-block')
    ).not.toBeNull()
    expect(container.querySelector('.markdown-text ul')).not.toBeNull()

    const showMore = screen.getByRole('button', { name: 'Show more' })
    expect(showMore).toHaveAttribute('aria-expanded', 'false')
    showMore.click()
    await tick()

    expect(
      container.querySelector('.detail-pair__value--clamped-block')
    ).toBeNull()
    expect(screen.getByRole('button', { name: 'Show less' })).toHaveAttribute(
      'aria-expanded',
      'true'
    )

    await rerender({
      value: `${markdown}\n\n- Extra point`,
      blockClamp: true,
      renderMarkdown: true,
    })
    await tick()
    expect(
      container.querySelector('.detail-pair__value--clamped-block')
    ).not.toBeNull()
  })

  it('falls back to font-size scaling when computed lineHeight is normal', async () => {
    const style = document.createElement('div').style
    style.lineHeight = 'normal'
    style.fontSize = '14px'
    const getComputedStyleSpy = vi
      .spyOn(window, 'getComputedStyle')
      .mockReturnValue(style)
    const scrollHeightSpy = vi
      .spyOn(HTMLElement.prototype, 'scrollHeight', 'get')
      .mockReturnValue(60)
    try {
      // 14 * 1.5 = 21px -> threshold is 21 * 3 + 1 = 64px, so 60px stays unclipped.
      render(ExpandableValueHarness, {
        value: 'Short multi-block paragraph',
        blockClamp: true,
        renderMarkdown: true,
      })
      await tick()
      expect(screen.queryByRole('button')).not.toBeInTheDocument()
    } finally {
      getComputedStyleSpy.mockRestore()
      scrollHeightSpy.mockRestore()
    }
  })
})
