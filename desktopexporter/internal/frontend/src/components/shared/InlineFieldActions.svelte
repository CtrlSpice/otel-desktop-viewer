<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Cancel01Icon, Tick02Icon } from '@hugeicons/core-free-icons'

  type PreferredPlacement = 'top' | 'bottom'
  type ResolvedPlacement = PreferredPlacement | 'left'

  const REQUIRED_CLEARANCE = 38
  const MIN_VERTICAL_CLEARANCE = 34
  const CLIP_OVERFLOWS = new Set(['auto', 'scroll', 'hidden', 'clip'])

  let {
    fieldLabel,
    discardLabel,
    applyLabel,
    disabled = false,
    applyDisabled = false,
    tooltipPlacement = 'bottom',
    onDiscard,
    onApply,
    onEscape,
  }: {
    fieldLabel: string
    discardLabel?: string
    applyLabel?: string
    disabled?: boolean
    applyDisabled?: boolean
    tooltipPlacement?: PreferredPlacement
    onDiscard: () => void
    onApply: () => void
    onEscape?: (event: KeyboardEvent) => void
  } = $props()

  let discardEl = $state<HTMLButtonElement>()
  let applyEl = $state<HTMLButtonElement>()
  let discardPlacement = $state<ResolvedPlacement>(
    untrack(() => tooltipPlacement)
  )
  let applyPlacement = $state<ResolvedPlacement>(
    untrack(() => tooltipPlacement)
  )

  function resolveButtonPlacement(
    button: HTMLButtonElement | undefined,
    preferred: PreferredPlacement
  ): ResolvedPlacement {
    if (!button || typeof window === 'undefined') return preferred
    const btnRect = button.getBoundingClientRect()
    if (btnRect.width === 0 && btnRect.height === 0) return preferred

    const viewportBottom =
      document.documentElement.clientHeight || window.innerHeight
    let clipTop = 0
    let clipBottom = viewportBottom

    let parent = button.parentElement
    while (parent && parent !== document.documentElement) {
      const style = getComputedStyle(parent)
      if (
        CLIP_OVERFLOWS.has(style.overflowY) ||
        parent instanceof HTMLDialogElement
      ) {
        const rect = parent.getBoundingClientRect()
        clipTop = Math.max(clipTop, rect.top)
        clipBottom = Math.min(clipBottom, rect.bottom)
      }
      parent = parent.parentElement
    }

    const disclosure = button.closest('.detail-bubble__disclosure')
    if (disclosure) {
      const heading = disclosure.querySelector<HTMLElement>(
        ':scope > summary.detail-bubble__heading'
      )
      if (heading) {
        const headingStyle = getComputedStyle(heading)
        if (
          headingStyle.display !== 'none' &&
          headingStyle.visibility !== 'hidden'
        ) {
          const headingRect = heading.getBoundingClientRect()
          if (headingRect.height > 0 && headingRect.bottom <= btnRect.bottom) {
            clipTop = Math.max(clipTop, headingRect.bottom)
          }
        }
      }
    }

    const spaceAbove = btnRect.top - clipTop
    const spaceBelow = clipBottom - btnRect.bottom

    if (preferred === 'bottom') {
      if (spaceBelow >= REQUIRED_CLEARANCE) return 'bottom'
      if (spaceAbove >= REQUIRED_CLEARANCE) return 'top'
      if (
        spaceAbove < MIN_VERTICAL_CLEARANCE &&
        spaceBelow < MIN_VERTICAL_CLEARANCE
      ) {
        return 'left'
      }
      return spaceBelow >= spaceAbove ? 'bottom' : 'top'
    }

    if (spaceAbove >= REQUIRED_CLEARANCE) return 'top'
    if (spaceBelow >= REQUIRED_CLEARANCE) return 'bottom'
    if (
      spaceAbove < MIN_VERTICAL_CLEARANCE &&
      spaceBelow < MIN_VERTICAL_CLEARANCE
    ) {
      return 'left'
    }
    return spaceAbove >= spaceBelow ? 'top' : 'bottom'
  }

  function syncDiscardPlacement() {
    discardPlacement = resolveButtonPlacement(discardEl, tooltipPlacement)
  }

  function syncApplyPlacement() {
    applyPlacement = resolveButtonPlacement(applyEl, tooltipPlacement)
  }

  function syncAllPlacements() {
    syncDiscardPlacement()
    syncApplyPlacement()
  }

  $effect.pre(() => {
    const base = tooltipPlacement
    discardPlacement = base
    applyPlacement = base
  })

  $effect(() => {
    void tooltipPlacement
    void discardEl
    void applyEl
    syncAllPlacements()
    if (typeof window === 'undefined') return
    const handleViewportChange = () => syncAllPlacements()
    window.addEventListener('scroll', handleViewportChange, {
      capture: true,
      passive: true,
    })
    window.addEventListener('resize', handleViewportChange, { passive: true })
    return () => {
      window.removeEventListener('scroll', handleViewportChange, {
        capture: true,
      })
      window.removeEventListener('resize', handleViewportChange)
    }
  })

  function handleButtonKeydown(event: KeyboardEvent) {
    if (event.isComposing || event.key !== 'Escape') return
    onEscape?.(event)
  }
</script>

<div class="inline-field-actions">
  <button
    bind:this={discardEl}
    type="button"
    class="inline-field-action inline-field-action--discard tooltip"
    class:tooltip-top={discardPlacement === 'top'}
    class:tooltip-bottom={discardPlacement === 'bottom'}
    class:tooltip-left={discardPlacement === 'left'}
    class:tooltip-end={discardPlacement !== 'left'}
    aria-label={discardLabel ?? `Discard ${fieldLabel} changes`}
    data-tip="Discard"
    {disabled}
    onpointerenter={syncDiscardPlacement}
    onfocusin={syncDiscardPlacement}
    onclick={onDiscard}
    onkeydown={handleButtonKeydown}
  >
    <HugeiconsIcon
      icon={Cancel01Icon}
      size={16}
      strokeWidth={1.5}
      aria-hidden="true"
    />
  </button>
  <button
    bind:this={applyEl}
    type="button"
    class="inline-field-action inline-field-action--apply tooltip"
    class:tooltip-top={applyPlacement === 'top'}
    class:tooltip-bottom={applyPlacement === 'bottom'}
    class:tooltip-left={applyPlacement === 'left'}
    class:tooltip-end={applyPlacement !== 'left'}
    aria-label={applyLabel ?? `Apply ${fieldLabel}`}
    data-tip="Apply"
    disabled={disabled || applyDisabled}
    onpointerenter={syncApplyPlacement}
    onfocusin={syncApplyPlacement}
    onclick={onApply}
    onkeydown={handleButtonKeydown}
  >
    <HugeiconsIcon
      icon={Tick02Icon}
      size={16}
      strokeWidth={1.75}
      aria-hidden="true"
    />
  </button>
</div>

<style lang="postcss">
  @reference "../../app.css";

  .inline-field-actions {
    display: inline-flex;
    align-items: center;
    flex-shrink: 0;
    gap: 0.375rem;
  }

  .inline-field-action {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
    width: calc(var(--control-target-size) + 2px);
    height: calc(var(--control-target-size) + 2px);
    min-height: calc(var(--control-target-size) + 2px);
    padding: 0;
    border: 0;
    border-radius: 9999px;
    box-shadow: none;
    cursor: pointer;
    translate: none !important;
    transition:
      color var(--motion-feedback-duration) var(--motion-settle-easing),
      background-color var(--motion-feedback-duration)
        var(--motion-settle-easing);
  }

  .inline-field-action:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: var(--focus-ring-offset);
    z-index: 30;
  }

  .inline-field-action.tooltip {
    --tt-bg: var(--color-highlight-low);
    --tt-tail-off: 0.75rem;
  }

  .inline-field-action.tooltip:where(:hover, :focus-visible) {
    z-index: 30;
  }

  .inline-field-action.tooltip::before,
  .inline-field-action.tooltip::after {
    z-index: 30;
  }

  .inline-field-action--discard {
    background: transparent;
    color: var(--color-subtle);
  }

  @media (hover: hover) {
    .inline-field-action--discard:hover:not(:disabled) {
      background: var(--item-hover-bg);
      color: var(--color-base-content);
    }
  }

  .inline-field-action--discard:disabled {
    color: var(--color-muted);
    cursor: default;
    opacity: 1;
  }

  .inline-field-action--apply {
    background: var(--color-primary);
    color: var(--color-primary-content);
  }

  @media (hover: hover) {
    .inline-field-action--apply:hover:not(:disabled) {
      background: color-mix(
        in oklab,
        var(--color-primary) 86%,
        var(--color-base-content)
      );
    }
  }

  .inline-field-action--apply:disabled {
    background: var(--color-highlight-low);
    color: var(--color-muted);
    cursor: default;
    opacity: 1;
  }
</style>
