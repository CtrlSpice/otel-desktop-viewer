import { startDrag, type DragHandle } from '../utils/drag'
import { tick } from 'svelte'
import {
  remToPx,
  resolvePanelResize,
  PANEL_CLOSE_OVERSHOOT_REM,
} from '@/state/panel-width'

export const DETAIL_STACK = Symbol('detail-stack')
export const DETAIL_SECTION = Symbol('detail-section')

type Section = {
  id: string
  label: string
  layoutKey?: string
  headerless?: boolean
  element: HTMLElement
  available: () => boolean
  expanded: () => boolean
  setExpanded: (open: boolean) => void
}

function isStoredWeights(value: unknown): value is object {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}

function isValidWeight(value: unknown, allowZero: boolean): value is number {
  return (
    typeof value === 'number' &&
    Number.isFinite(value) &&
    (allowZero ? value >= 0 : value > 0)
  )
}

function loadWeights(key: string, allowZero = false): Map<string, number> {
  try {
    const value: unknown = JSON.parse(localStorage.getItem(key) ?? 'null')
    if (!isStoredWeights(value)) return new Map()
    const entries = Object.entries(value).flatMap(
      ([name, weight]): [string, number][] =>
        isValidWeight(weight, allowZero) ? [[name, weight]] : []
    )
    if (!entries.some(([, weight]) => weight > 0)) return new Map()
    // Preserve ordinary weights and ratios of oversized saved weights
    // without allowing their sums or percentage scaling to overflow.
    const largest = entries.reduce(
      (max, [, weight]) => Math.max(max, weight),
      1
    )
    const scale = largest > Number.MAX_SAFE_INTEGER ? largest : 1
    return new Map(
      entries
        .map(([name, weight]): [string, number] => [name, weight / scale])
        .filter(([, weight]) => (allowZero ? weight >= 0 : weight > 0))
    )
  } catch {
    return new Map()
  }
}

/** Fixed-order accordion: at least one available section stays open and only
 * open neighbours exchange space. Resizing clamps at minimum sizes without
 * changing disclosure. */
export function createDetailStackState(
  storageKey: string,
  defaultWeights: Readonly<Record<string, number>> = {},
  minBodyRem = 3.5
) {
  const effectiveMinBodyRem =
    Number.isFinite(minBodyRem) && minBodyRem >= 0 ? minBodyRem : 3.5
  const allowZeroWeight = effectiveMinBodyRem === 0
  const defaults = new Map(
    Object.entries(defaultWeights).filter(([, value]) =>
      isValidWeight(value, false)
    )
  )
  let sections = $state<Section[]>([])
  let weights = $state(loadWeights(storageKey, allowZeroWeight))
  let dragging = $state<string | null>(null)
  let previewSizes = $state<Map<string, number> | null>(null)
  let drag: DragHandle | undefined
  let order: string[] = []
  let primaryAvailable: boolean | undefined

  const opened = () =>
    sections.filter(section => section.available() && section.expanded())
  const primary = () =>
    sections.find(section => section.id === order[0]) ?? sections[0]
  function preserveFocus() {
    const focused =
      document.activeElement instanceof HTMLElement &&
      sections.some(section => section.element.contains(document.activeElement))
        ? document.activeElement
        : undefined
    void tick().then(() => {
      if (focused?.isConnected && document.activeElement === document.body)
        focused.focus({ preventScroll: true })
    })
  }

  function previous(id: string) {
    const index = sections.findIndex(section => section.id === id)
    return sections
      .slice(0, index)
      .findLast(section => section.available() && section.expanded())
  }

  function next(id: string) {
    const index = sections.findIndex(section => section.id === id)
    if (index < 0) return undefined
    return sections
      .slice(index + 1)
      .find(section => section.available() && section.expanded())
  }

  function sides(id: string) {
    const open = opened()
    const boundary = open.findIndex(section => section.id === id)
    if (boundary < 0) return
    const above = open[boundary]!
    const below = open[boundary + 1]
    return below ? { above, below } : undefined
  }

  function canClose(id: string) {
    const section = sections.find(candidate => candidate.id === id)
    if (!section || section.headerless) return false
    return Boolean(previous(id) ?? next(id))
  }

  function isZeroSized(id: string): boolean {
    if (!allowZeroWeight) return false
    const section = sections.find(candidate => candidate.id === id)
    if (!section?.available() || !section.expanded()) return false
    const openSections = opened()
    if (openSections.length <= 1) return false
    const preview = previewSizes?.get(id)
    if (preview !== undefined) {
      const headerHeight =
        section.element
          .querySelector('.detail-bubble__heading')
          ?.getBoundingClientRect().height ?? 0
      return preview <= headerHeight
    }
    if (previewSizes) return false
    const total = openSections.reduce((sum, item) => sum + weight(item), 0)
    return total > 0 && weight(section) <= 0
  }

  function setOpen(id: string, open: boolean) {
    const section = sections.find(candidate => candidate.id === id)
    if (!section?.available()) return
    drag?.cancel()
    if (!open && !canClose(id)) {
      section.setExpanded(true)
      return
    }
    const restoringZeroSized = open && section.expanded() && isZeroSized(id)
    if (section.expanded() === open && !restoringZeroSized) {
      section.setExpanded(open)
      return
    }
    preserveFocus()
    if (open) {
      const current = opened().filter(item => item.id !== section.id)
      const total = current.reduce((sum, item) => sum + weight(item), 0)
      const safeTotal = total > 0 ? total : current.length
      const contentHeight = current.reduce(
        (sum, item) =>
          sum +
          Math.max(
            0,
            item.element.getBoundingClientRect().height -
              (item.element
                .querySelector('.detail-bubble__heading')
                ?.getBoundingClientRect().height ?? 0)
          ),
        0
      )
      const minimum =
        contentHeight > 0
          ? Math.min(
              1 / (current.length + 1),
              remToPx(effectiveMinBodyRem) / contentHeight
            )
          : 0
      const saved = weights.get(section.layoutKey ?? section.label)
      const remembered =
        saved !== undefined && saved > 0
          ? saved
          : (defaults.get(section.layoutKey ?? section.label) ??
            1 / (current.length + 1))
      const desired = Math.min(
        1 - minimum * current.length,
        remembered > 1 ? remembered / (safeTotal + remembered) : remembered
      )
      const updated = new Map(weights)
      for (const item of current)
        updated.set(
          item.layoutKey ?? item.label,
          total > 0 ? weight(item) / total : 1 / current.length
        )
      let remaining = desired
      const index = sections.indexOf(section)
      const donors = [
        ...current.filter(item => sections.indexOf(item) < index).reverse(),
        ...current.filter(item => sections.indexOf(item) > index),
      ]
      for (const donor of donors) {
        const key = donor.layoutKey ?? donor.label
        const transfer = Math.min(
          remaining,
          Math.max(0, updated.get(key)! - minimum)
        )
        updated.set(key, updated.get(key)! - transfer)
        remaining -= transfer
      }
      updated.set(
        section.layoutKey ?? section.label,
        current.length ? desired - remaining : 1
      )
      weights = updated
      section.setExpanded(true)
      save()
      return
    }
    const receiver = previous(id) ?? next(id)
    if (!receiver) {
      section.setExpanded(true)
      return
    }
    const openSections = opened()
    const total = openSections.reduce((sum, item) => sum + weight(item), 0)
    const updated = new Map(weights)
    for (const item of openSections)
      updated.set(
        item.layoutKey ?? item.label,
        total > 0 ? weight(item) / total : 1 / openSections.length
      )
    const receiverKey = receiver.layoutKey ?? receiver.label
    updated.set(
      receiverKey,
      updated.get(receiverKey)! +
        updated.get(section.layoutKey ?? section.label)!
    )
    weights = updated
    section.setExpanded(false)
    save()
  }

  function weight(section: Section) {
    return (
      weights.get(section.layoutKey ?? section.label) ??
      defaults.get(section.layoutKey ?? section.label) ??
      1 / Math.max(1, opened().length)
    )
  }

  function save() {
    try {
      localStorage.setItem(
        storageKey,
        JSON.stringify(Object.fromEntries(weights))
      )
    } catch {
      /* Keep session sizing when storage is unavailable. */
    }
  }

  function snapshot(id: string) {
    const groups = sides(id)
    if (!groups) return
    const { above, below } = groups
    // Only open content crosses the boundary; headers retain their order.
    const headers = new Map(
      sections.map(section => [
        section.id,
        section.element
          .querySelector('.detail-bubble__heading')
          ?.getBoundingClientRect().height ?? 0,
      ])
    )
    const initial = new Map(
      sections.map(section => {
        // Closed and inactive headers never contribute resize space.
        const height =
          section.available() && section.expanded()
            ? Math.max(
                0,
                section.element.getBoundingClientRect().height -
                  headers.get(section.id)!
              )
            : 0
        return [section.id, height] as const
      })
    )
    const total = [...initial.values()].reduce((sum, height) => sum + height, 0)
    const minimums = new Map(
      sections.map(section => {
        const cssMin = parseFloat(getComputedStyle(section.element).minHeight)
        const minBody = Number.isFinite(cssMin)
          ? cssMin - headers.get(section.id)!
          : 0
        return [section.id, Math.max(remToPx(effectiveMinBodyRem), minBody, 0)]
      })
    )
    if (total <= 0) return
    let lastDelta = 0
    const remembered = new Map(weights)
    for (const section of opened())
      remembered.set(
        section.layoutKey ?? section.label,
        initial.get(section.id)! / total
      )
    const layoutKeys = new Map(
      sections.map(section => [section.id, section.layoutKey ?? section.label])
    )

    function preview(sizes: Map<string, number>) {
      // Fixed pixel previews keep unrelated sections still during resizing.
      previewSizes = new Map(
        [...sizes].map(([sectionID, height]) => [
          sectionID,
          height + headers.get(sectionID)!,
        ])
      )
    }

    function commit(sizes: Map<string, number>, settle: boolean) {
      const updated = new Map(remembered)
      for (const section of sections) {
        if (!section.available() || !section.expanded()) continue
        const height = sizes.get(section.id) ?? 0
        // Keep the last useful size for reopening unless zero-body collapse is allowed.
        if (height > 0 || allowZeroWeight)
          updated.set(layoutKeys.get(section.id)!, height / total)
      }
      if (settle) {
        weights = updated
        previewSizes = null
      } else {
        preview(sizes)
      }
    }

    function apply(delta: number, settle = false) {
      lastDelta = delta
      const sizes = new Map(initial)
      const receiver = delta >= 0 ? above : below
      const donor = delta >= 0 ? below : above
      const height = initial.get(donor.id)!
      const resized = resolvePanelResize(
        height - Math.abs(delta),
        Math.min(minimums.get(donor.id)!, height),
        total,
        remToPx(PANEL_CLOSE_OVERSHOOT_REM)
      )
      const nextHeight = resized.size
      sizes.set(donor.id, nextHeight)
      sizes.set(receiver.id, initial.get(receiver.id)! + height - nextHeight)
      commit(sizes, settle)
    }

    return {
      total,
      apply,
      finish: () => apply(lastDelta, true),
    }
  }

  return {
    setOrder(keys: string[]) {
      order = keys
      sections = [...sections].sort(
        (a, b) => order.indexOf(a.id) - order.indexOf(b.id)
      )
    },
    setStorageKey(key: string) {
      if (key === storageKey) return
      // Finish any resize in its original layout before loading the next one.
      drag?.cancel()
      previewSizes = null
      storageKey = key
      weights = loadWeights(key, allowZeroWeight)
    },
    get dragging() {
      return dragging
    },
    register(section: Section) {
      sections = [...sections, section].sort(
        (a, b) => order.indexOf(a.id) - order.indexOf(b.id)
      )
      primaryAvailable = Boolean(primary()?.available())
      return () => {
        drag?.cancel()
        sections = sections.filter(candidate => candidate.id !== section.id)
      }
    },
    previous,
    canClose,
    isZeroSized,
    setOpen,
    ensureOpen() {
      const first = primary()
      const firstAvailable = Boolean(first?.available())
      if (
        first &&
        firstAvailable &&
        primaryAvailable === false &&
        !first.expanded()
      ) {
        first.setExpanded(true)
      }
      primaryAvailable = firstAvailable
      for (const section of sections) {
        if (section.headerless && section.available() && !section.expanded()) {
          section.setExpanded(true)
        }
      }
      if (!opened().length) {
        if (first?.available()) first.setExpanded(true)
        else sections.find(section => section.available())?.setExpanded(true)
      }
    },
    enabled: (id: string) => Boolean(sides(id)),
    flex(id: string) {
      const preview = previewSizes?.get(id)
      if (preview !== undefined) return `0 0 ${preview}px`
      const section = sections.find(candidate => candidate.id === id)
      if (!section?.expanded()) return '0 0 var(--detail-header-h)'
      const total = sections
        .filter(candidate => candidate.available() && candidate.expanded())
        .reduce((sum, candidate) => sum + weight(candidate), 0)
      if (total <= 0) {
        return `${100 / Math.max(1, opened().length)} 1 ${section.headerless ? '0px' : 'var(--detail-header-h)'}`
      }
      return `${(100 * weight(section)) / total} 1 ${section.headerless ? '0px' : 'var(--detail-header-h)'}`
    },
    start(id: string, event: PointerEvent, onDrag: () => void) {
      if (event.button !== 0) return
      drag?.cancel()
      const sizes = snapshot(id)
      if (!sizes) return
      dragging = id
      let moved = false
      drag = startDrag(event, {
        axis: 'y',
        cursor: 'grabbing',
        onMove: delta => {
          if (!moved) {
            if (Math.abs(delta) < 4) return
            moved = true
            onDrag()
          }
          sizes.apply(delta)
        },
        onEnd: () => {
          preserveFocus()
          if (moved) {
            sizes.finish()
            save()
          } else previewSizes = null
          dragging = null
          drag = undefined
        },
      })
    },
    keydown(id: string, event: KeyboardEvent) {
      if (event.key === '0') {
        event.preventDefault()
        drag?.cancel()
        weights = new Map()
        save()
        return
      }
      if (!['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return
      drag?.cancel()
      const sizes = snapshot(id)
      if (!sizes) return
      preserveFocus()
      event.preventDefault()
      const step = sizes.total * (event.shiftKey ? 0.05 : 0.01)
      sizes.apply(
        event.key === 'Home'
          ? Number.NEGATIVE_INFINITY
          : event.key === 'End'
            ? Number.POSITIVE_INFINITY
            : event.key === 'ArrowUp'
              ? -step
              : step
      )
      sizes.finish()
      save()
    },
    destroy() {
      drag?.cancel()
    },
  }
}

export type DetailStackState = ReturnType<typeof createDetailStackState>
