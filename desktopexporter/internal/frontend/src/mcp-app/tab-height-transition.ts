export type HeightTransitionController = {
  /** Animate immediately from prevHeight to the target element's natural height. */
  animateNow: (element: HTMLElement | null, prevHeight: number) => void
  /** Hold prevHeight as min-height while async content loads, then settle cleanly. */
  holdUntilSettled: (
    container: HTMLElement | null,
    target: HTMLElement | null,
    prevHeight: number
  ) => void
  /** Cancel any in-flight animation, timer, or observer and release inline styles. */
  reset: () => void
}

const TRANSITION_DURATION_MS = 180
const TRANSITION_EASING = 'cubic-bezier(0.22, 1, 0.36, 1)'
const TRANSITION_FALLBACK_MS = 220
const ASYNC_SETTLE_MAX_MS = 350
const HEIGHT_EPSILON_PX = 2

function prefersReducedMotion(): boolean {
  if (!('matchMedia' in globalThis)) return false
  return globalThis.matchMedia('(prefers-reduced-motion: reduce)').matches
}

function clearInlineHeightStyles(el: HTMLElement | null) {
  if (!el) return
  el.style.height = ''
  el.style.minHeight = ''
  el.style.transition = ''
  el.style.overflow = ''
}

export function createHeightTransitionController(): HeightTransitionController {
  let generation = 0
  let activeEl: HTMLElement | null = null
  let fallbackTimer: ReturnType<typeof setTimeout> | null = null
  let maxTimer: ReturnType<typeof setTimeout> | null = null
  let rafId: number | null = null
  let rafId2: number | null = null
  let observer: ResizeObserver | null = null
  let transitionEndHandler: ((event: TransitionEvent) => void) | null = null

  function clearTimersAndObservers() {
    if (fallbackTimer !== null) {
      clearTimeout(fallbackTimer)
      fallbackTimer = null
    }
    if (maxTimer !== null) {
      clearTimeout(maxTimer)
      maxTimer = null
    }
    if (rafId !== null && 'cancelAnimationFrame' in globalThis) {
      globalThis.cancelAnimationFrame(rafId)
      rafId = null
    }
    if (rafId2 !== null && 'cancelAnimationFrame' in globalThis) {
      globalThis.cancelAnimationFrame(rafId2)
      rafId2 = null
    }
    if (observer !== null) {
      observer.disconnect()
      observer = null
    }
    if (activeEl && transitionEndHandler) {
      activeEl.removeEventListener('transitionend', transitionEndHandler)
      transitionEndHandler = null
    }
  }

  function reset() {
    generation += 1
    clearTimersAndObservers()
    clearInlineHeightStyles(activeEl)
    activeEl = null
  }

  function runTransition(
    el: HTMLElement,
    fromHeight: number,
    toHeight: number,
    myGen: number
  ) {
    if (myGen !== generation) return
    clearTimersAndObservers()
    el.style.minHeight = ''
    if (
      fromHeight <= 0 ||
      toHeight <= 0 ||
      Math.abs(fromHeight - toHeight) <= HEIGHT_EPSILON_PX ||
      prefersReducedMotion() ||
      !('requestAnimationFrame' in globalThis)
    ) {
      clearInlineHeightStyles(el)
      activeEl = null
      return
    }

    activeEl = el
    el.style.overflow = 'hidden'
    el.style.transition = 'none'
    el.style.height = `${fromHeight}px`
    // Force layout so the browser registers the starting height before transitioning.
    void el.getBoundingClientRect().height

    const finish = () => {
      if (myGen !== generation) return
      clearTimersAndObservers()
      clearInlineHeightStyles(el)
      activeEl = null
    }

    transitionEndHandler = (event: TransitionEvent) => {
      if (event.target === el && event.propertyName === 'height') {
        finish()
      }
    }
    el.addEventListener('transitionend', transitionEndHandler)
    fallbackTimer = setTimeout(finish, TRANSITION_FALLBACK_MS)

    rafId = globalThis.requestAnimationFrame(() => {
      rafId = null
      if (myGen !== generation) return
      el.style.transition = `height ${TRANSITION_DURATION_MS}ms ${TRANSITION_EASING}`
      el.style.height = `${toHeight}px`
    })
  }

  function animateNow(el: HTMLElement | null, prevHeight: number) {
    reset()
    if (!el || prevHeight <= 0) return
    const myGen = generation
    const nextHeight = Math.round(el.getBoundingClientRect().height)
    runTransition(el, prevHeight, nextHeight, myGen)
  }

  function holdUntilSettled(
    container: HTMLElement | null,
    target: HTMLElement | null,
    prevHeight: number
  ) {
    reset()
    if (!container || prevHeight <= 0) return
    const myGen = generation
    activeEl = container
    container.style.minHeight = `${prevHeight}px`

    const settle = () => {
      if (myGen !== generation) return
      clearTimersAndObservers()
      container.style.minHeight = ''
      const nextHeight = Math.round(
        (target ?? container).getBoundingClientRect().height
      )
      runTransition(container, prevHeight, nextHeight, myGen)
    }

    maxTimer = setTimeout(settle, ASYNC_SETTLE_MAX_MS)

    if (!target) return
    const initialTargetHeight = Math.round(
      target.getBoundingClientRect().height
    )
    let sawResize = false
    let lastHeight = initialTargetHeight

    const scheduleStableCheck = () => {
      if (rafId !== null && 'cancelAnimationFrame' in globalThis) {
        globalThis.cancelAnimationFrame(rafId)
        rafId = null
      }
      if (rafId2 !== null && 'cancelAnimationFrame' in globalThis) {
        globalThis.cancelAnimationFrame(rafId2)
        rafId2 = null
      }
      if (!('requestAnimationFrame' in globalThis)) {
        settle()
        return
      }
      const checkedHeight = Math.round(target.getBoundingClientRect().height)
      rafId = globalThis.requestAnimationFrame(() => {
        rafId = null
        if (myGen !== generation) return
        const h1 = Math.round(target.getBoundingClientRect().height)
        if (Math.abs(h1 - checkedHeight) > HEIGHT_EPSILON_PX) {
          scheduleStableCheck()
          return
        }
        rafId2 = globalThis.requestAnimationFrame(() => {
          rafId2 = null
          if (myGen !== generation) return
          const h2 = Math.round(target.getBoundingClientRect().height)
          if (Math.abs(h2 - h1) <= HEIGHT_EPSILON_PX) {
            settle()
          } else {
            scheduleStableCheck()
          }
        })
      })
    }

    if ('ResizeObserver' in globalThis) {
      const ro = new globalThis.ResizeObserver(() => {
        if (myGen !== generation) return
        const current = Math.round(target.getBoundingClientRect().height)
        if (Math.abs(current - lastHeight) > HEIGHT_EPSILON_PX) {
          sawResize = true
          lastHeight = current
          scheduleStableCheck()
        }
      })
      ro.observe(target)
      observer = ro
    }

    if (!sawResize && initialTargetHeight > 0) {
      // Wait for an async change up to ASYNC_SETTLE_MAX_MS, unless already tall enough.
      if (initialTargetHeight >= Math.round(prevHeight * 0.8)) {
        scheduleStableCheck()
      }
    }
  }

  return { animateNow, holdUntilSettled, reset }
}
