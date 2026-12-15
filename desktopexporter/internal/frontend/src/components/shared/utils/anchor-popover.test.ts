// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { positionAnchorPopover } from './anchor-popover'

function rect(values: Partial<DOMRect>): DOMRect {
  return {
    x: 0,
    y: 0,
    width: 0,
    height: 0,
    top: 0,
    right: 0,
    bottom: 0,
    left: 0,
    toJSON: () => ({}),
    ...values,
  }
}

describe('positionAnchorPopover', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('aligns a below-end popover with its trigger', () => {
    vi.stubGlobal('innerWidth', 1024)
    vi.stubGlobal('innerHeight', 768)
    const trigger = document.createElement('button')
    const popover = document.createElement('div')
    vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(
      rect({ top: 20, right: 960, bottom: 52 })
    )
    vi.spyOn(popover, 'getBoundingClientRect').mockReturnValue(
      rect({ left: 416, right: 960, width: 544, height: 634, bottom: 694 })
    )

    positionAnchorPopover(trigger, popover, 'below-end')

    expect(popover.style.top).toBe('60px')
    expect(popover.style.left).toBe('auto')
    expect(popover.style.right).toBe('64px')
    expect(popover.style.transform).toBe('none')
  })

  it('clamps a below-end popover inside the right viewport edge', () => {
    vi.stubGlobal('innerWidth', 390)
    const trigger = document.createElement('button')
    const popover = document.createElement('div')
    vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(
      rect({ right: 399, bottom: 95 })
    )
    vi.spyOn(popover, 'getBoundingClientRect').mockReturnValue(
      rect({ left: 33, right: 399, width: 366 })
    )

    positionAnchorPopover(trigger, popover, 'below-end')

    expect(popover.style.left).toBe('16px')
    expect(popover.style.right).toBe('auto')
  })

  it('flips a component-capped below-end popover without enlarging it', () => {
    vi.stubGlobal('innerHeight', 500)
    const trigger = document.createElement('button')
    const popover = document.createElement('div')
    popover.style.maxHeight = '484px'
    vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(
      rect({ top: 400, right: 200, bottom: 420 })
    )
    vi.spyOn(popover, 'getBoundingClientRect').mockImplementation(() => {
      expect(popover.style.maxHeight).toBe('')
      return rect({ height: 180, bottom: 608 })
    })

    positionAnchorPopover(trigger, popover, 'below-end')

    expect(popover.style.maxHeight).toBe('')
    expect(popover.style.top).toBe('212px')
  })

  it('caps and remeasures a below-end popover taller than the viewport', () => {
    vi.stubGlobal('innerHeight', 500)
    const trigger = document.createElement('button')
    const popover = document.createElement('div')
    vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(
      rect({ top: 450, right: 200, bottom: 470 })
    )
    const getPopoverRect = vi
      .spyOn(popover, 'getBoundingClientRect')
      .mockReturnValueOnce(rect({ height: 600, bottom: 1078 }))
      .mockReturnValueOnce(rect({ height: 300, bottom: 778 }))

    positionAnchorPopover(trigger, popover, 'below-end')

    expect(popover.style.maxHeight).toBe('484px')
    expect(popover.style.top).toBe('142px')
    expect(getPopoverRect).toHaveBeenCalledTimes(2)
  })

  it('aligns an inward popover flush-left and clamps horizontal and vertical viewport overflow', () => {
    vi.stubGlobal('innerWidth', 1024)
    vi.stubGlobal('innerHeight', 500)
    const trigger = document.createElement('button')
    const popover = document.createElement('div')
    vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(
      rect({ left: 24, right: 44, top: 60, bottom: 80 })
    )
    vi.spyOn(popover, 'getBoundingClientRect').mockReturnValue(
      rect({ left: 24, right: 280, width: 256, height: 220, bottom: 308 })
    )

    positionAnchorPopover(trigger, popover, 'inward')

    expect(popover.style.top).toBe('88px')
    expect(popover.style.left).toBe('24px')
    expect(popover.style.right).toBe('auto')

    vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(
      rect({ left: 900, right: 920, top: 410, bottom: 430 })
    )
    vi.spyOn(popover, 'getBoundingClientRect').mockReturnValue(
      rect({ left: 900, right: 1156, width: 256, height: 220, bottom: 658 })
    )

    positionAnchorPopover(trigger, popover, 'inward')

    expect(popover.style.left).toBe('760px')
    expect(popover.style.right).toBe('auto')
    expect(popover.style.top).toBe('182px')
  })

  it('caps a tall below-end popover below the trigger when more room exists below than above', () => {
    vi.stubGlobal('innerWidth', 1280)
    vi.stubGlobal('innerHeight', 720)
    const trigger = document.createElement('button')
    const popover = document.createElement('div')
    vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(
      rect({ top: 270, right: 600, bottom: 298 })
    )
    vi.spyOn(popover, 'getBoundingClientRect').mockReturnValue(
      rect({ left: 248, right: 600, width: 352, height: 460, bottom: 766 })
    )

    positionAnchorPopover(trigger, popover, 'below-end')

    expect(popover.style.top).toBe('306px')
    expect(popover.style.maxHeight).toBe('406px')
  })

  it('caps a tall below-end popover above the trigger when more room exists above than below', () => {
    vi.stubGlobal('innerWidth', 1280)
    vi.stubGlobal('innerHeight', 720)
    const trigger = document.createElement('button')
    const popover = document.createElement('div')
    vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(
      rect({ top: 450, right: 600, bottom: 470 })
    )
    vi.spyOn(popover, 'getBoundingClientRect').mockReturnValue(
      rect({ left: 248, right: 600, width: 352, height: 460, bottom: 938 })
    )

    positionAnchorPopover(trigger, popover, 'below-end')

    expect(popover.style.top).toBe('8px')
    expect(popover.style.maxHeight).toBe('434px')
  })
})
