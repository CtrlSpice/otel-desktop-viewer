export type PopoverAnchor = 'inward' | 'outward' | 'below-end'

const POSITIONED_CLASS = 'anchor-popover--positioned'
const VIEWPORT_MARGIN_PX = 8

function rootFontSizePx(): number {
  return parseFloat(getComputedStyle(document.documentElement).fontSize) || 16
}

function inwardGapPx(): number {
  return rootFontSizePx() * 0.5
}

function outwardGapPx(): number {
  return rootFontSizePx() * 1.5
}

export function createPopoverID(prefix: string): string {
  return `${prefix}-${Math.random().toString(36).slice(2, 8)}`
}

function clampBelowPopover(
  rect: DOMRect,
  popover: HTMLElement,
  gap: number,
  align: 'start' | 'end'
): void {
  popover.style.top = `${rect.bottom + gap}px`
  if (align === 'end') {
    popover.style.left = 'auto'
    popover.style.right = `${window.innerWidth - rect.right}px`
  } else {
    popover.style.left = `${rect.left}px`
    popover.style.right = 'auto'
  }
  popover.style.maxHeight = ''

  let popRect = popover.getBoundingClientRect()
  const viewportMaxHeight = window.innerHeight - VIEWPORT_MARGIN_PX * 2
  if (popRect.height > viewportMaxHeight) {
    popover.style.maxHeight = `${viewportMaxHeight}px`
    popRect = popover.getBoundingClientRect()
  }

  if (
    popRect.width > 0 &&
    (popRect.left < VIEWPORT_MARGIN_PX ||
      popRect.right > window.innerWidth - VIEWPORT_MARGIN_PX)
  ) {
    const maxLeft = window.innerWidth - VIEWPORT_MARGIN_PX - popRect.width
    popover.style.right = 'auto'
    popover.style.left = `${Math.max(VIEWPORT_MARGIN_PX, Math.min(popRect.left, maxLeft))}px`
  }

  if (
    popRect.height > 0 &&
    popRect.bottom > window.innerHeight - VIEWPORT_MARGIN_PX
  ) {
    const above = rect.top - gap - popRect.height
    if (above >= VIEWPORT_MARGIN_PX) {
      popover.style.top = `${above}px`
    } else {
      const belowTop = rect.bottom + gap
      const spaceBelow = Math.max(
        0,
        window.innerHeight - VIEWPORT_MARGIN_PX - belowTop
      )
      const spaceAbove = Math.max(0, rect.top - gap - VIEWPORT_MARGIN_PX)
      if (spaceBelow >= spaceAbove && spaceBelow > 0) {
        popover.style.top = `${belowTop}px`
        popover.style.maxHeight = `${spaceBelow}px`
      } else if (spaceAbove > 0) {
        popover.style.top = `${VIEWPORT_MARGIN_PX}px`
        popover.style.maxHeight = `${spaceAbove}px`
      } else {
        popover.style.top = `${VIEWPORT_MARGIN_PX}px`
      }
    }
  }
}

/** Fixed position at the requested trigger anchor. */
export function positionAnchorPopover(
  trigger: HTMLElement,
  popover: HTMLElement,
  anchor: PopoverAnchor
): void {
  const rect = trigger.getBoundingClientRect()
  popover.style.position = 'fixed'
  popover.style.inset = 'auto'
  popover.style.bottom = 'auto'
  popover.style.transform = 'none'

  if (anchor === 'outward') {
    popover.style.top = `${rect.top}px`
    popover.style.left = `${rect.right + outwardGapPx()}px`
    popover.style.right = 'auto'
  } else {
    clampBelowPopover(
      rect,
      popover,
      inwardGapPx(),
      anchor === 'below-end' ? 'end' : 'start'
    )
  }
}

/** Toggle listeners + resize/scroll reposition while open. Returns cleanup. */
export function setupAnchorPopover(options: {
  popover: HTMLDivElement
  trigger: HTMLElement
  anchor: PopoverAnchor
  onOpenChange: (open: boolean) => void
}): () => void {
  const { popover, trigger, anchor, onOpenChange } = options

  let stopReposition: (() => void) | null = null
  let positionRaf: number | null = null

  const applyPosition = () => {
    positionAnchorPopover(trigger, popover, anchor)
    popover.classList.add(POSITIONED_CLASS)
  }

  const schedulePosition = () => {
    if (positionRaf !== null) cancelAnimationFrame(positionRaf)
    positionRaf = requestAnimationFrame(() => {
      positionRaf = null
      applyPosition()
    })
  }

  const startReposition = () => {
    const reposition = (e: Event) => {
      const target = e.target
      if (target instanceof Node && popover.contains(target)) return
      schedulePosition()
    }
    const onResize = () => schedulePosition()
    window.addEventListener('resize', onResize)
    window.addEventListener('scroll', reposition, true)
    stopReposition = () => {
      window.removeEventListener('resize', onResize)
      window.removeEventListener('scroll', reposition, true)
    }
  }

  const handleBeforeToggle = (e: ToggleEvent) => {
    if (e.newState === 'open') {
      popover.classList.remove(POSITIONED_CLASS)
    }
  }

  const handleToggle = (e: ToggleEvent) => {
    const open = e.newState === 'open'
    onOpenChange(open)
    if (open) {
      schedulePosition()
      startReposition()
    } else {
      if (positionRaf !== null) {
        cancelAnimationFrame(positionRaf)
        positionRaf = null
      }
      popover.classList.remove(POSITIONED_CLASS)
      stopReposition?.()
      stopReposition = null
    }
  }

  popover.addEventListener('beforetoggle', handleBeforeToggle)
  popover.addEventListener('toggle', handleToggle)

  return () => {
    if (positionRaf !== null) cancelAnimationFrame(positionRaf)
    stopReposition?.()
    popover.removeEventListener('beforetoggle', handleBeforeToggle)
    popover.removeEventListener('toggle', handleToggle)
    popover.classList.remove(POSITIONED_CLASS)
  }
}
