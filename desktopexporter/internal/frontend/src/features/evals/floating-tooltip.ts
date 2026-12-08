import type { Action } from 'svelte/action'

let tooltipEl: HTMLDivElement | null = null
let activeTarget: HTMLElement | null = null
let listenersAttached = false

function ensureTooltipElement(): HTMLDivElement | null {
  if (typeof document === 'undefined') return null
  if (tooltipEl && tooltipEl.isConnected) return tooltipEl
  const el = document.createElement('div')
  el.className = 'madoromi-tooltip'
  el.setAttribute('role', 'tooltip')
  el.setAttribute('data-open', 'false')
  el.setAttribute('aria-hidden', 'true')
  document.body.append(el)
  tooltipEl = el
  if (!listenersAttached) {
    listenersAttached = true
    document.addEventListener('scroll', hideFloatingTooltip, true)
    document.addEventListener('keydown', handleGlobalKeydown)
  }
  return el
}

function handleGlobalKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    hideFloatingTooltip()
  }
}

export function hideFloatingTooltip(): void {
  activeTarget = null
  if (!tooltipEl) return
  tooltipEl.setAttribute('data-open', 'false')
  tooltipEl.setAttribute('aria-hidden', 'true')
}

function showFloatingTooltip(target: HTMLElement, text: string): void {
  const trimmed = text.trim()
  if (!trimmed) {
    hideFloatingTooltip()
    return
  }
  const el = ensureTooltipElement()
  if (!el) return
  activeTarget = target
  el.textContent = trimmed
  el.setAttribute('data-open', 'true')
  el.setAttribute('aria-hidden', 'false')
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
  const hide = () => {
    if (activeTarget === node) {
      hideFloatingTooltip()
    }
  }

  node.addEventListener('pointerenter', show)
  node.addEventListener('pointerleave', hide)
  node.addEventListener('focusin', show)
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
      node.removeEventListener('focusin', show)
      node.removeEventListener('focusout', hide)
    },
  }
}
