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

  it('sizes 1-, 2-, 3-, and 4-digit hubs cleanly without squashing or depth-0 left clipping', async () => {
    const cases = [
      {
        count: 2,
        wide: false,
        targetSize: '18px',
        extraRoot: 0,
        extraChild: 0,
      },
      {
        count: 23,
        wide: true,
        targetSize: '28px',
        extraRoot: 8,
        extraChild: 5,
      },
      {
        count: 239,
        wide: true,
        targetSize: '35px',
        extraRoot: 15,
        extraChild: 9,
      },
      {
        count: 1239,
        wide: true,
        targetSize: '42px',
        extraRoot: 22,
        extraChild: 12,
      },
    ]

    for (const tc of cases) {
      const rootRender = render(WaterfallTreeGutter, {
        depth: 0,
        tree: {
          childrenCount: tc.count,
          ancestorHasNextSibling: [],
          isLastChild: false,
        },
        color: 'var(--color-primary)',
        subtreeCollapsed: false,
      })

      const rootDot = rootRender.container.querySelector('.gutter__dot--hub')!
      expect(rootDot).not.toBeNull()
      expect(rootDot.classList.contains('gutter__dot--hub--wide')).toBe(tc.wide)
      const rootNode = rootRender.container.querySelector('.gutter__node')!
      expect(rootNode.classList.contains('gutter__node--root-wide')).toBe(
        tc.wide
      )
      expect(
        rootRender.container.querySelector('.gutter')?.getAttribute('style')
      ).toContain(`+ ${tc.extraRoot}px`)
      rootRender.unmount()

      const childRender = render(WaterfallTreeGutter, {
        depth: 1,
        tree: {
          childrenCount: tc.count,
          ancestorHasNextSibling: [true],
          isLastChild: false,
        },
        color: 'var(--color-primary)',
        subtreeCollapsed: false,
      })
      const childDot = childRender.container.querySelector('.gutter__dot--hub')!
      expect(childDot.classList.contains('gutter__dot--hub--wide')).toBe(
        tc.wide
      )
      const childNode = childRender.container.querySelector('.gutter__node')!
      expect(childNode.classList.contains('gutter__node--root-wide')).toBe(
        false
      )
      const connector = childRender.container.querySelector('.tree-connector')!
      expect(connector.getAttribute('style')).toContain(
        `--tree-target-size: ${tc.targetSize}`
      )
      expect(
        childRender.container.querySelector('.gutter')?.getAttribute('style')
      ).toContain(`+ ${tc.extraChild}px`)
      childRender.unmount()
    }
  })
})
