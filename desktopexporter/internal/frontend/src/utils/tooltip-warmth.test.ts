// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import {
  createTooltipWarmth,
  initTooltipWarmth,
  TOOLTIP_WARM_GRACE_MS,
} from './tooltip-warmth'

describe('createTooltipWarmth', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('is not instant on the first enter', () => {
    const setInstant = vi.fn()
    const { enter } = createTooltipWarmth(setInstant)
    enter()
    expect(setInstant).toHaveBeenCalledWith(false)
  })

  it('is instant on a second enter while still warm', () => {
    const setInstant = vi.fn()
    const { enter, leave } = createTooltipWarmth(setInstant)
    enter()
    leave()
    enter()
    expect(setInstant).toHaveBeenLastCalledWith(true)
  })

  it('cools back down after the grace period with nothing hovered', () => {
    const setInstant = vi.fn()
    const { enter, leave } = createTooltipWarmth(setInstant)
    enter()
    leave()
    vi.advanceTimersByTime(TOOLTIP_WARM_GRACE_MS)
    setInstant.mockClear()

    enter()
    expect(setInstant).toHaveBeenCalledWith(false)
  })

  it('stays warm if re-entered before the grace period elapses', () => {
    const setInstant = vi.fn()
    const { enter, leave } = createTooltipWarmth(setInstant)
    enter()
    leave()
    vi.advanceTimersByTime(TOOLTIP_WARM_GRACE_MS - 1)
    setInstant.mockClear()

    enter()
    expect(setInstant).toHaveBeenCalledWith(true)
  })

  it('does not start cooling while a second trigger is still active', () => {
    const setInstant = vi.fn()
    const { enter, leave } = createTooltipWarmth(setInstant)
    enter() // A
    enter() // B, while A still active
    leave() // A leaves, B still active
    vi.advanceTimersByTime(TOOLTIP_WARM_GRACE_MS)
    setInstant.mockClear()

    enter() // re-enter A: should still be warm, since B never left
    expect(setInstant).toHaveBeenCalledWith(true)
  })

  it('never lets the active count go negative on an unmatched leave', () => {
    const setInstant = vi.fn()
    const { enter, leave } = createTooltipWarmth(setInstant)
    leave()
    leave()
    enter()
    expect(setInstant).toHaveBeenCalledWith(false)
  })

  it('destroy clears the pending cool-down timer', () => {
    const setInstant = vi.fn()
    const { enter, leave, destroy } = createTooltipWarmth(setInstant)
    enter()
    leave()
    destroy()
    vi.advanceTimersByTime(TOOLTIP_WARM_GRACE_MS)
    setInstant.mockClear()

    enter()
    // destroy only stops the pending timer, it doesn't force a cool-down
    expect(setInstant).toHaveBeenCalledWith(true)
  })

  it('reset immediately cools the next tooltip without losing active counts', () => {
    const setInstant = vi.fn()
    const { enter, leave, reset } = createTooltipWarmth(setInstant)
    enter()
    reset()
    expect(setInstant).toHaveBeenLastCalledWith(false)

    leave()
    enter()
    expect(setInstant).toHaveBeenLastCalledWith(false)
  })
})

describe('initTooltipWarmth', () => {
  let root: HTMLElement
  let target: HTMLElement
  let cleanup: () => void

  beforeEach(() => {
    vi.useFakeTimers()
    root = document.createElement('div')
    root.innerHTML = `
      <button class="tooltip" data-tip="Home" id="a"></button>
      <button class="tooltip" data-tip="Settings" id="b"></button>
      <button id="plain"></button>
    `
    document.body.appendChild(root)
    target = document.createElement('div')
    cleanup = initTooltipWarmth(root, target)
  })

  afterEach(() => {
    cleanup()
    root.remove()
    vi.useRealTimers()
  })

  function pointerOver(el: Node, relatedTarget: EventTarget | null = null) {
    const view = el.ownerDocument?.defaultView ?? window
    el.dispatchEvent(
      new view.MouseEvent('pointerover', { bubbles: true, relatedTarget })
    )
  }
  function pointerOut(el: Node, relatedTarget: EventTarget | null = null) {
    const view = el.ownerDocument?.defaultView ?? window
    el.dispatchEvent(
      new view.MouseEvent('pointerout', { bubbles: true, relatedTarget })
    )
  }

  function focusIn(el: Element) {
    el.dispatchEvent(new FocusEvent('focusin', { bubbles: true }))
  }
  function focusOut(el: Element) {
    el.dispatchEvent(new FocusEvent('focusout', { bubbles: true }))
  }

  it('sets the instant delay only on a second, still-warm trigger', () => {
    const a = root.querySelector('#a')!
    const b = root.querySelector('#b')!

    pointerOver(a)
    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('')

    pointerOut(a)
    pointerOver(b)
    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('0s')
  })

  it('ignores pointer events outside any tooltip trigger', () => {
    pointerOver(root.querySelector('#plain')!)
    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('')
  })

  it('handles delegated pointer events from a tooltip text node', () => {
    const a = root.querySelector('#a')!
    const text = a.appendChild(document.createTextNode('Home'))
    const b = root.querySelector('#b')!

    pointerOver(text)
    pointerOut(text)
    pointerOver(b)

    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('0s')
  })

  it('keeps the tooltip active while the pointer moves within it', () => {
    const a = root.querySelector('#a')!
    const child = a.appendChild(document.createElement('span'))
    const b = root.querySelector('#b')!

    pointerOver(child)
    pointerOut(child, a)
    vi.advanceTimersByTime(TOOLTIP_WARM_GRACE_MS)
    pointerOver(b)

    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('0s')
  })

  it('uses the delegated document realm for event and target checks', () => {
    const iframe = document.body.appendChild(document.createElement('iframe'))
    const iframeDocument = iframe.contentDocument!
    iframeDocument.body.innerHTML = `
      <button class="tooltip" data-tip="Home" id="frame-a">Home</button>
      <button class="tooltip" data-tip="Settings" id="frame-b"></button>
    `
    const iframeCleanup = initTooltipWarmth(
      iframeDocument,
      iframeDocument.documentElement
    )

    try {
      const a = iframeDocument.querySelector('#frame-a')!
      const text = a.firstChild!
      const b = iframeDocument.querySelector('#frame-b')!
      pointerOver(text)
      pointerOut(text)
      pointerOver(b)

      expect(
        iframeDocument.documentElement.style.getPropertyValue(
          '--tooltip-show-delay'
        )
      ).toBe('0s')
    } finally {
      iframeCleanup()
      iframe.remove()
    }
  })

  it('restores the delay after the grace period with nothing hovered', () => {
    const a = root.querySelector('#a')!
    pointerOver(a)
    pointerOut(a)
    vi.advanceTimersByTime(TOOLTIP_WARM_GRACE_MS)
    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('')
  })

  it('suppresses a focused tooltip on Escape and resets warmth', () => {
    const a = root.querySelector('#a')!
    const b = root.querySelector('#b')!
    pointerOver(a)
    pointerOut(a)
    focusIn(b)
    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('0s')

    b.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })
    )
    expect(b).toHaveAttribute('data-tooltip-suppressed')
    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('')

    focusOut(b)
    focusIn(a)
    expect(a).not.toHaveAttribute('data-tooltip-suppressed')
    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('')
  })

  it('keeps an escaped tooltip suppressed until pointer and focus both leave', () => {
    const a = root.querySelector('#a')!
    pointerOver(a)
    focusIn(a)
    a.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })
    )

    focusOut(a)
    expect(a).toHaveAttribute('data-tooltip-suppressed')
    pointerOut(a)
    expect(a).not.toHaveAttribute('data-tooltip-suppressed')
  })

  it('drops active state for a tooltip removed before its leave events', () => {
    const a = root.querySelector('#a')!
    const b = root.querySelector('#b')!
    pointerOver(a)
    focusIn(a)
    a.remove()

    pointerOver(b)
    focusIn(b)
    pointerOut(b)
    focusOut(b)
    vi.advanceTimersByTime(TOOLTIP_WARM_GRACE_MS)

    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('')
  })

  it('cleanup removes listeners and any instant override', () => {
    const a = root.querySelector('#a')!
    const b = root.querySelector('#b')!
    pointerOver(a)
    pointerOut(a)
    pointerOver(b)
    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('0s')

    cleanup()
    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('')
    expect(b).not.toHaveAttribute('data-tooltip-suppressed')

    pointerOut(b)
    vi.advanceTimersByTime(TOOLTIP_WARM_GRACE_MS)
    pointerOver(a)
    expect(target.style.getPropertyValue('--tooltip-show-delay')).toBe('')
  })

  it('does not position dialog body tooltips using an ancestor pane-header, while positioning nested dialog header tabs', () => {
    const outerHeader = document.createElement('div')
    outerHeader.className = 'pane-header'
    outerHeader.innerHTML = `
      <dialog open>
        <div class="pane-header">
          <button class="tooltip" data-tip="Tab" id="tab-btn"></button>
        </div>
        <div class="settings-dialog__body">
          <button class="tooltip" data-tip="Apply" id="body-btn"></button>
        </div>
      </dialog>
    `
    root.appendChild(outerHeader)
    const tabBtn = outerHeader.querySelector<HTMLElement>('#tab-btn')!
    const bodyBtn = outerHeader.querySelector<HTMLElement>('#body-btn')!

    const getComputedSpy = vi
      .spyOn(window, 'getComputedStyle')
      .mockImplementation((el: Element, pseudo?: string | null) => {
        if (pseudo === '::before') {
          return {
            width: '48px',
            borderLeftWidth: '0px',
          } as CSSStyleDeclaration
        }
        return { width: '0px', borderLeftWidth: '0px' } as CSSStyleDeclaration
      })

    try {
      pointerOver(bodyBtn)
      expect(bodyBtn.style.getPropertyValue('--tooltip-offset-x')).toBe('')
      pointerOut(bodyBtn)

      pointerOver(tabBtn)
      expect(tabBtn.style.getPropertyValue('--tooltip-offset-x')).not.toBe('')
    } finally {
      getComputedSpy.mockRestore()
      outerHeader.remove()
    }
  })
})
