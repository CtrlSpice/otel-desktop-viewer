<script lang="ts">
  import { tick } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { ChevronLeftIcon, ChevronRightIcon } from '@hugeicons/core-free-icons'

  let {
    count,
    index = null,
    previous,
    next,
    onPrevious,
    onNext,
    busy = false,
    unit = 'err',
    noun = 'error',
    showDot = true,
    positionAriaLabel,
  }: {
    count: number
    /** One-based position when the selection is an error. */
    index?: number | null
    previous: boolean
    next: boolean
    onPrevious: () => void
    onNext: () => void
    busy?: boolean
    unit?: string
    noun?: string
    showDot?: boolean
    positionAriaLabel?: string
  } = $props()
  const groupLabel = $derived(
    `${noun.slice(0, 1).toUpperCase()}${noun.slice(1)} navigation`
  )
  let controls = $state<HTMLElement>()
  let prevButton = $state<HTMLButtonElement>()
  let nextButton = $state<HTMLButtonElement>()
  $effect.pre(() => {
    if (!busy) return
    const button = document.activeElement
    if (!(button instanceof HTMLButtonElement) || !controls?.contains(button))
      return
    // Disabling a focused navigation button blurs it. Preserve focus unless
    // the user moves elsewhere while the next error is loading.
    let moved = false
    const onFocus = () => (moved = true)
    document.addEventListener('focusin', onFocus)
    return () => {
      document.removeEventListener('focusin', onFocus)
      void tick().then(() => {
        if (
          !moved &&
          button.isConnected &&
          (document.activeElement === document.body ||
            document.activeElement === button)
        ) {
          if (!button.disabled) {
            button.focus({ preventScroll: true })
          } else {
            const opposite =
              button === prevButton
                ? nextButton
                : button === nextButton
                  ? prevButton
                  : undefined
            if (opposite && !opposite.disabled) {
              opposite.focus({ preventScroll: true })
            }
          }
        }
      })
    }
  })

  $effect.pre(() => {
    if (busy) return
    if (
      !previous &&
      prevButton &&
      document.activeElement === prevButton &&
      next
    ) {
      void tick().then(() => {
        if (
          nextButton?.isConnected &&
          !nextButton.disabled &&
          (document.activeElement === document.body ||
            document.activeElement === prevButton)
        ) {
          nextButton.focus({ preventScroll: true })
        }
      })
    } else if (
      !next &&
      nextButton &&
      document.activeElement === nextButton &&
      previous
    ) {
      void tick().then(() => {
        if (
          prevButton?.isConnected &&
          !prevButton.disabled &&
          (document.activeElement === document.body ||
            document.activeElement === nextButton)
        ) {
          prevButton.focus({ preventScroll: true })
        }
      })
    }
  })
</script>

{#if count > 0}
  <span
    bind:this={controls}
    class="error-nav"
    role="group"
    aria-label={groupLabel}
  >
    <button
      bind:this={prevButton}
      type="button"
      class="error-nav__button"
      disabled={busy || !previous}
      onclick={onPrevious}
      aria-label="Previous {noun}"
      title="Previous {noun}"
    >
      <HugeiconsIcon
        icon={ChevronLeftIcon}
        size={16}
        strokeWidth={1.5}
        aria-hidden="true"
      />
    </button>
    {#if showDot}
      <span class="error-nav__dot" aria-hidden="true"></span>
    {/if}
    <span
      aria-live="polite"
      aria-label={positionAriaLabel}
      class="error-nav__position"
    >
      [{index === null ? count : `${index}/${count}`}
      {unit}]
    </span>
    <button
      bind:this={nextButton}
      type="button"
      class="error-nav__button"
      disabled={busy || !next}
      onclick={onNext}
      aria-label="Next {noun}"
      title="Next {noun}"
    >
      <HugeiconsIcon
        icon={ChevronRightIcon}
        size={16}
        strokeWidth={1.5}
        aria-hidden="true"
      />
    </button>
  </span>
{/if}

<style lang="postcss">
  @reference "../../../app.css";
  .error-nav {
    @apply inline-flex shrink-0 items-center gap-0 text-sm font-normal whitespace-nowrap tabular-nums text-base-content;
  }
  .error-nav__dot {
    @apply mr-1.5 size-2 shrink-0 rounded-full bg-error;
  }
  .error-nav__position {
    color: var(--color-subtle);
  }
  .error-nav__button {
    @apply inline-flex size-8 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0;
    color: inherit;
  }
  @media (hover: hover) {
    .error-nav__button:hover:not(:disabled) {
      background-color: var(--item-hover-bg);
    }
  }
  .error-nav__button:disabled {
    @apply cursor-default;
    color: color-mix(in oklab, currentColor 30%, transparent);
  }
  @container header (width < 34rem) {
    .error-nav__button {
      width: 1.75rem;
    }
  }
</style>
