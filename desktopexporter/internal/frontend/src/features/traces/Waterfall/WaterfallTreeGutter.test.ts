// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { render } from '@testing-library/svelte'
import WaterfallTreeGutter from '@/components/shared/Tree/TreeGutter.svelte'

describe('WaterfallTreeGutter dots', () => {
  it('marks only the missing parent link and preserves known child stems', async () => {
    const tree = {
      childrenCount: 1,
      ancestorHasNextSibling: [true],
      isLastChild: true,
      brokenParent: true,
    }
    const { container, rerender } = render(WaterfallTreeGutter, {
      depth: 1,
      tree,
      subtreeCollapsed: false,
    })
    expect(container.querySelectorAll('.tree-connector--broken')).toHaveLength(
      1
    )
    expect(
      container.querySelector('.tree-connector--broken .seg__arm--elbow')
    ).not.toBeNull()
    expect(
      container.querySelector('.tree-connector--broken .gutter__stem')
    ).toBeNull()
    await rerender({ depth: 0, tree: { ...tree, ancestorHasNextSibling: [] } })
    expect(
      container.querySelector('.tree-connector--broken .seg--incoming')
    ).not.toBeNull()
    await rerender({ tree: { ...tree, brokenParent: false } })
    expect(container.querySelector('.tree-connector--broken')).toBeNull()
  })

  it('renders a leaf without a caret or number', () => {
    const { container } = render(WaterfallTreeGutter, {
      depth: 0,
      tree: {
        childrenCount: 0,
        ancestorHasNextSibling: [],
        isLastChild: false,
      },
      color: 'var(--color-primary)',
      subtreeCollapsed: false,
    })
    expect(container.querySelector('.gutter__dot--leaf')).toBeEmptyDOMElement()
    expect(container.querySelector('button')).toBeNull()
    expect(container.querySelector('.gutter')).toHaveAttribute(
      'aria-hidden',
      'true'
    )
    expect(container.querySelector('svg')).toBeNull()
  })

  it('keeps parent connectors decorative, nests the count inside the hub dot, and removes the stem when collapsed', async () => {
    const { container, rerender } = render(WaterfallTreeGutter, {
      depth: 2,
      tree: {
        childrenCount: 2,
        ancestorHasNextSibling: [true, true],
        isLastChild: false,
      },
      color: 'var(--color-primary)',
      subtreeCollapsed: false,
    })
    const hubDot = container.querySelector('.gutter__dot--hub')
    expect(hubDot).not.toBeNull()
    expect(
      hubDot?.querySelector('.tree-child-count')?.textContent?.trim()
    ).toBe('2')
    expect(container.querySelector('.gutter__count')).toBeNull()
    expect(container.querySelector('svg')).toBeNull()
    expect(container.querySelector('button')).toBeNull()
    expect(container.querySelector('.gutter__stem')).not.toBeNull()
    await rerender({ subtreeCollapsed: true })
    expect(container.querySelector('.gutter__stem')).toBeNull()
  })
})
