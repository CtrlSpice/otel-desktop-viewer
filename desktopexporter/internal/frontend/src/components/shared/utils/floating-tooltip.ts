import type { Action } from 'svelte/action'

const TOOLTIP_ID = 'madoromi-floating-tooltip'

let tooltipEl: HTMLDivElement | null = null
let activeTarget: HTMLElement | null = null
let previousDescribedBy: string | null = null
let listenersAttached = false

function ensureTooltipElement(): HTMLDivElement | null {
  if (typeof document === 'undefined') return null
  if (tooltipEl && tooltipEl.isConnected) return tooltipEl
  const el = document.createElement('div')
  el.id = TOOLTIP_ID
  el.className = 'madoromi-tooltip'
  el.setAttribute('popover', 'manual')
  el.setAttribute('role', 'tooltip')
  el.setAttribute('data-open', 'false')
  el.setAttribute('aria-hidden', 'true')
  document.body.append(el)
  tooltipEl = el
  if (!listenersAttached) {
    listenersAttached = true
    document.addEventListener('scroll', hideFloatingTooltip, true)
    document.addEventListener('keydown', handleGlobalKeydown)
    if (typeof window !== 'undefined') {
      window.addEventListener('resize', handleViewportResize)
    }
  }
  return el
}

function handleGlobalKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    hideFloatingTooltip()
  }
}

function positionFloatingTooltip(
  target: HTMLElement,
  el: HTMLDivElement
): void {
  const rect = target.getBoundingClientRect()
  const tipRect = el.getBoundingClientRect()
  const vw = typeof window !== 'undefined' ? window.innerWidth : 1024
  let left = rect.left + rect.width / 2 - tipRect.width / 2
  left = Math.max(8, Math.min(vw - tipRect.width - 8, left))
  let top = rect.top - tipRect.height - 6
  if (top < 8) top = rect.bottom + 6
  el.style.left = `${Math.round(left)}px`
  el.style.top = `${Math.round(top)}px`
}

function handleViewportResize(): void {
  if (!activeTarget || !tooltipEl || !activeTarget.isConnected) {
    hideFloatingTooltip()
    return
  }
  positionFloatingTooltip(activeTarget, tooltipEl)
}

function restoreDescribedBy(target: HTMLElement): void {
  if (previousDescribedBy === null) {
    target.removeAttribute('aria-describedby')
  } else {
    target.setAttribute('aria-describedby', previousDescribedBy)
  }
  previousDescribedBy = null
}

export function hideFloatingTooltip(): void {
  if (activeTarget) {
    restoreDescribedBy(activeTarget)
    activeTarget = null
  }
  if (!tooltipEl) return
  tooltipEl.setAttribute('data-open', 'false')
  tooltipEl.setAttribute('aria-hidden', 'true')
  try {
    tooltipEl.hidePopover?.()
  } catch {
    // Ignore when popover is already closed or unsupported (e.g. JSDOM).
  }
}

function showFloatingTooltip(target: HTMLElement, text: string): void {
  const trimmed = text.trim()
  if (!trimmed) {
    hideFloatingTooltip()
    return
  }
  const el = ensureTooltipElement()
  if (!el) return
  if (activeTarget && activeTarget !== target) {
    restoreDescribedBy(activeTarget)
  }
  if (activeTarget !== target) {
    previousDescribedBy = target.getAttribute('aria-describedby')
    const merged = previousDescribedBy
      ? `${previousDescribedBy} ${TOOLTIP_ID}`
      : TOOLTIP_ID
    target.setAttribute('aria-describedby', merged)
    activeTarget = target
  }
  el.textContent = trimmed
  el.setAttribute('data-open', 'true')
  el.setAttribute('aria-hidden', 'false')
  try {
    el.hidePopover?.()
    el.showPopover?.()
  } catch {
    // Ignore when Popover API is unsupported (e.g. JSDOM).
  }
  positionFloatingTooltip(target, el)
}

export const floatingTooltip: Action<HTMLElement, string | null | undefined> = (
  node,
  initialText
) => {
  let currentText = initialText ?? ''

  const show = () => {
    if (currentText.trim()) {
      showFloatingTooltip(node, currentText)
    }
  }
  const handleFocusIn = (event: FocusEvent) => {
    const target = event.target
    if (
      target instanceof Element &&
      target !== node &&
      target.closest('button, a, input, select, textarea, [tabindex]') !== node
    ) {
      return
    }
    show()
  }
  const hide = () => {
    if (activeTarget === node) {
      hideFloatingTooltip()
    }
  }

  node.addEventListener('pointerenter', show)
  node.addEventListener('pointerleave', hide)
  node.addEventListener('focusin', handleFocusIn)
  node.addEventListener('focusout', hide)

  return {
    update(nextText) {
      currentText = nextText ?? ''
      if (activeTarget === node) {
        if (currentText.trim()) showFloatingTooltip(node, currentText)
        else hideFloatingTooltip()
      }
    },
    destroy() {
      hide()
      node.removeEventListener('pointerenter', show)
      node.removeEventListener('pointerleave', hide)
      node.removeEventListener('focusin', handleFocusIn)
      node.removeEventListener('focusout', hide)
    },
  }
}
