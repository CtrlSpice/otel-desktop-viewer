// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createHeightTransitionController } from './tab-height-transition'

function mockElementHeight(el: HTMLElement, getHeight: () => number) {
  vi.spyOn(el, 'getBoundingClientRect').mockImplementation(() => {
    const height = getHeight()
    return {
      x: 0,
      y: 0,
      top: 0,
      left: 0,
      right: 400,
      bottom: height,
      width: 400,
      height,
      toJSON: () => ({}),
    }
  })
}

describe('createHeightTransitionController', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('locks height and overflow during holdUntilSettled and clears inline styles after reset', () => {
    vi.useFakeTimers()
    const controller = createHeightTransitionController()
    const container = document.createElement('div')
    const target = document.createElement('section')
    container.appendChild(target)

    mockElementHeight(container, () => 200)
    mockElementHeight(target, () => 420)

    controller.holdUntilSettled(container, target, 200)
    expect(container.style.height).toBe('200px')
    expect(container.style.overflow).toBe('hidden')

    controller.reset()
    expect(container.style.height).toBe('')
    expect(container.style.minHeight).toBe('')
    expect(container.style.transition).toBe('')
    expect(container.style.overflow).toBe('')
  })

  it('clears inline styles after animateNow finishes its fallback timeout', () => {
    vi.useFakeTimers()
    const rafQueue: FrameRequestCallback[] = []
    vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => {
      rafQueue.push(cb)
      return rafQueue.length
    })
    vi.stubGlobal('cancelAnimationFrame', vi.fn())

    const controller = createHeightTransitionController()
    const el = document.createElement('div')
    mockElementHeight(el, () => 320)

    controller.animateNow(el, 200)
    expect(el.style.height).toBe('200px')
    expect(el.style.overflow).toBe('hidden')

    const cb = rafQueue.shift()
    expect(cb).toBeDefined()
    cb?.(16)
    expect(el.style.height).toBe('320px')

    vi.advanceTimersByTime(300)
    expect(el.style.height).toBe('')
    expect(el.style.transition).toBe('')
    expect(el.style.overflow).toBe('')
  })
})
