import '@testing-library/jest-dom/vitest'
import { afterEach } from 'vitest'
import { TestEventSource } from './event-source'

if (typeof window !== 'undefined' && typeof EventSource === 'undefined') {
  Object.defineProperty(globalThis, 'EventSource', {
    configurable: true,
    writable: true,
    value: TestEventSource,
  })
}

// Node >= 22 ships an experimental global `localStorage` that is present but
// non-functional unless the process is started with --localstorage-file. It
// shadows jsdom's working implementation in DOM test environments, so replace
// it with a real in-memory Storage whenever the global one is broken.
function createMemoryStorage(): Storage {
  const store = new Map<string, string>()
  return {
    get length() {
      return store.size
    },
    clear: () => {
      store.clear()
    },
    getItem: (key: string) => store.get(key) ?? null,
    key: (index: number) => [...store.keys()][index] ?? null,
    removeItem: (key: string) => {
      store.delete(key)
    },
    setItem: (key: string, value: string) => {
      store.set(String(key), String(value))
    },
  }
}

// Node's experimental global implements some of Storage and not the rest, so
// probing a single method is not enough -- it has getItem but no clear, which
// only surfaced when a test tried to reset between cases. Guard behind window
// and document so Node's experimental localStorage getter is never touched in
// non-DOM workers.
if (typeof window !== 'undefined' && typeof document !== 'undefined') {
  const storageIsBroken =
    typeof localStorage === 'undefined' ||
    typeof localStorage.getItem !== 'function' ||
    typeof localStorage.clear !== 'function' ||
    typeof localStorage.key !== 'function'

  if (storageIsBroken) {
    Object.defineProperty(globalThis, 'localStorage', {
      value: createMemoryStorage(),
      configurable: true,
      writable: true,
    })
  }
}

// jsdom implements neither matchMedia (theme restoration's dark-scheme check) nor
// ResizeObserver (bits-ui, charts); both get inert stand-ins.
if (typeof window !== 'undefined' && typeof window.matchMedia !== 'function') {
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    writable: true,
    value: (query: string): MediaQueryList =>
      ({
        matches: false,
        media: query,
        onchange: null,
        addEventListener: () => {},
        removeEventListener: () => {},
        addListener: () => {},
        removeListener: () => {},
        dispatchEvent: () => false,
      }) satisfies MediaQueryList,
  })
}

if (
  typeof window !== 'undefined' &&
  typeof globalThis.ResizeObserver === 'undefined'
) {
  class ResizeObserverStub implements ResizeObserver {
    observe(_target: Element, _options?: ResizeObserverOptions) {}
    unobserve(_target: Element) {}
    disconnect() {}
  }
  globalThis.ResizeObserver = ResizeObserverStub
}

// jsdom omits scrolling methods used by the virtual list and selection
// helpers. Inert defaults let those components settle; tests that observe
// scrolling replace these methods with local spies.
if (
  typeof Element !== 'undefined' &&
  typeof Element.prototype.scrollTo !== 'function'
) {
  Element.prototype.scrollTo = () => {}
}

if (
  typeof Element !== 'undefined' &&
  typeof Element.prototype.scrollIntoView !== 'function'
) {
  Element.prototype.scrollIntoView = () => {}
}

// jsdom lacks the Web Animations API that Svelte transitions use. This only
// supplies Svelte's observed contract, completing on the next microtask.
if (
  typeof Element !== 'undefined' &&
  typeof Element.prototype.animate !== 'function'
) {
  Object.defineProperty(Element.prototype, 'animate', {
    configurable: true,
    writable: true,
    value: () => {
      let cancelled = false
      let onfinish: (() => void) | null = null
      const animation = {
        currentTime: 0,
        effect: null,
        get onfinish() {
          return onfinish
        },
        set onfinish(callback: (() => void) | null) {
          onfinish = callback
        },
        cancel: () => {
          cancelled = true
        },
      }
      queueMicrotask(() => {
        if (!cancelled) animation.onfinish?.()
      })
      return animation
    },
  })
}

// jsdom ships the popover UA stylesheet but not the popover JS API. This
// polyfill keeps real semantics: the `popover` attribute is never touched (it
// declares popover-ness, it is not open state). Open state lives in a WeakSet,
// visibility is forced with inline display (jsdom's UA sheet hides [popover]
// and can never match :popover-open), and beforetoggle/toggle events carry
// spec-shaped newState/oldState.
if (
  typeof HTMLElement !== 'undefined' &&
  typeof HTMLElement.prototype.showPopover !== 'function'
) {
  const openPopovers = new WeakSet<HTMLElement>()

  class ToggleEventPolyfill extends Event {
    readonly newState: string
    readonly oldState: string
    constructor(type: string, init: { newState: string; oldState: string }) {
      super(type)
      this.newState = init.newState
      this.oldState = init.oldState
    }
  }

  const setPopoverOpen = (el: HTMLElement, open: boolean): void => {
    const oldState = openPopovers.has(el) ? 'open' : 'closed'
    const newState = open ? 'open' : 'closed'
    if (oldState === newState) return
    el.dispatchEvent(
      new ToggleEventPolyfill('beforetoggle', { newState, oldState })
    )
    if (open) {
      openPopovers.add(el)
      el.style.display = 'block'
    } else {
      openPopovers.delete(el)
      el.style.removeProperty('display')
    }
    el.dispatchEvent(new ToggleEventPolyfill('toggle', { newState, oldState }))
  }

  HTMLElement.prototype.showPopover = function () {
    setPopoverOpen(this, true)
  }
  HTMLElement.prototype.hidePopover = function () {
    setPopoverOpen(this, false)
  }
  HTMLElement.prototype.togglePopover = function (
    this: HTMLElement,
    force?: boolean
  ) {
    const open = force ?? !openPopovers.has(this)
    setPopoverOpen(this, open)
    return open
  }

  // Declarative invokers (button popovertarget=...) are part of the same
  // missing API. Default action is toggle, per spec. Light dismiss is NOT
  // implemented; close popovers explicitly in tests when it matters.
  document.addEventListener('click', event => {
    const target = event.target
    if (!(target instanceof Element)) return
    const invoker = target.closest('button[popovertarget]')
    if (!(invoker instanceof HTMLButtonElement) || invoker.disabled) return
    const id = invoker.getAttribute('popovertarget')
    const popover = id ? document.getElementById(id) : null
    if (!(popover instanceof HTMLElement) || !popover.hasAttribute('popover')) {
      return
    }
    const action = invoker.getAttribute('popovertargetaction') ?? 'toggle'
    if (action === 'show') popover.showPopover()
    else if (action === 'hide') popover.hidePopover()
    else popover.togglePopover()
  })
}

// jsdom omits HTMLDialogElement modal/close methods used by dialog components.
if (
  typeof HTMLDialogElement !== 'undefined' &&
  typeof HTMLDialogElement.prototype.showModal !== 'function'
) {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    if (!this.open) return
    this.open = false
    this.dispatchEvent(new Event('close'))
  }
}

// time-context persists selections to localStorage; clear between tests so
// component tests stay order-independent.
afterEach(() => {
  if (
    typeof window !== 'undefined' &&
    typeof document !== 'undefined' &&
    typeof localStorage !== 'undefined' &&
    typeof localStorage.clear === 'function'
  ) {
    localStorage.clear()
  }
})
