// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/svelte'
import StickyAncestorRow from './StickyAncestorRow.svelte'
import { spanNode } from '@/test/fixtures/waterfall-fixtures'
import { renderWithContexts } from '@/test/render-helpers'
import { waterfallTimeAxis } from './WaterfallTimeAxisHeader.svelte'
import type { WaterfallRowData } from './waterfall-layout'

function makeStickyRow(withEvent = false): WaterfallRowData {
  const node = spanNode('root', null, 0)
  node.spanData.name = 'POST /orders'
  node.spanData.startTime = 0n
  node.spanData.endTime = 1_000_000n
  return {
    spanNode: node,
    color: '#8899aa',
    isError: false,
    offsetPercent: 0,
    widthPercent: 100,
    tree: {
      childrenCount: 2,
      isLastChild: false,
      ancestorHasNextSibling: [],
    },
    records: withEvent
      ? [
          {
            kind: 'event',
            id: 'event:root:0',
            timestamp: 500_000n,
            eventIndex: 0,
            event: {
              name: 'cache.hit',
              timestamp: 500_000n,
              attributes: [],
              droppedAttributesCount: 0,
            },
          },
        ]
      : [],
  }
}

describe('StickyAncestorRow', () => {
  it('invokes onSelect when clicking the pinned ancestor row', async () => {
    const onSelect = vi.fn()
    renderWithContexts(StickyAncestorRow, {
      row: makeStickyRow(),
      selected: false,
      spanColWidth: 200,
      optionalColumns: [],
      timeAxis: waterfallTimeAxis(1_000_000n, 4),
      timelineWidth: 400,
      traceStart: 0n,
      traceEnd: 1_000_000n,
      onSelect,
      onSelectTimelineRecord: vi.fn(),
    })

    await fireEvent.click(
      screen.getByRole('button', {
        name: 'Go to ancestor POST /orders, level 1',
      })
    )
    expect(onSelect).toHaveBeenCalledOnce()
  })

  it('renders pinned ancestor timeline markers outside the row button and forwards record selection', async () => {
    const onSelect = vi.fn()
    const onSelectTimelineRecord = vi.fn()
    renderWithContexts(StickyAncestorRow, {
      row: makeStickyRow(true),
      selected: false,
      spanColWidth: 200,
      optionalColumns: [],
      timeAxis: waterfallTimeAxis(1_000_000n, 4),
      timelineWidth: 400,
      traceStart: 0n,
      traceEnd: 1_000_000n,
      onSelect,
      onSelectTimelineRecord,
    })

    const markerButton = screen.getByRole('button', {
      name: 'Select 1 event',
    })
    expect(markerButton.closest('.sticky-ancestor-row')).toBeNull()
    expect(markerButton.closest('[data-sticky-span="root"]')).not.toBeNull()

    await fireEvent.mouseEnter(markerButton)
    await fireEvent.click(screen.getByRole('button', { name: /cache\.hit/ }))
    expect(onSelectTimelineRecord).toHaveBeenCalledWith(
      expect.objectContaining({ kind: 'event', id: 'event:root:0' })
    )
    expect(onSelect).not.toHaveBeenCalled()
  })

  it('hides the downward stem when showStem is false', async () => {
    const view = renderWithContexts(StickyAncestorRow, {
      row: makeStickyRow(),
      selected: false,
      spanColWidth: 200,
      optionalColumns: [],
      timeAxis: waterfallTimeAxis(1_000_000n, 4),
      timelineWidth: 400,
      traceStart: 0n,
      traceEnd: 1_000_000n,
      onSelect: vi.fn(),
      onSelectTimelineRecord: vi.fn(),
    })

    expect(view.container.querySelector('.gutter__stem')).not.toBeNull()

    await view.rerender({
      componentProps: {
        row: makeStickyRow(),
        selected: false,
        spanColWidth: 200,
        optionalColumns: [],
        timeAxis: waterfallTimeAxis(1_000_000n, 4),
        timelineWidth: 400,
        traceStart: 0n,
        traceEnd: 1_000_000n,
        showStem: false,
        onSelect: vi.fn(),
        onSelectTimelineRecord: vi.fn(),
      },
    })
    expect(view.container.querySelector('.gutter__stem')).toBeNull()
  })
})
