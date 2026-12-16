<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Tick02Icon, MinusSignIcon } from '@hugeicons/core-free-icons'

  let {
    id,
    label,
    checked,
    indeterminate = false,
    disabled = false,
    describedBy,
    color,
    onclick,
    onchange,
    onkeydown,
  }: {
    id?: string
    label: string
    checked: boolean
    indeterminate?: boolean
    disabled?: boolean
    describedBy?: string
    color?: string
    onclick?: (event: MouseEvent) => void
    onchange: (checked: boolean) => void
    onkeydown?: (event: KeyboardEvent) => void
  } = $props()

  let useCustomColor = $derived(Boolean(color && !disabled))
</script>

<span
  class="selection-checkbox"
  class:selection-checkbox--disabled={disabled}
  class:selection-checkbox--colored={useCustomColor}
  style:--checkbox-accent={useCustomColor ? color : undefined}
>
  <input
    {id}
    type="checkbox"
    aria-label={label}
    aria-describedby={describedBy || undefined}
    {checked}
    {indeterminate}
    {disabled}
    {onclick}
    {onkeydown}
    onchange={event => onchange(event.currentTarget.checked)}
  />
  <span class="selection-checkbox__circle" aria-hidden="true">
    {#if checked || indeterminate}<HugeiconsIcon
        icon={indeterminate ? MinusSignIcon : Tick02Icon}
        size={12}
        strokeWidth={1.5}
      />{/if}
  </span>
</span>

<style>
  .selection-checkbox {
    position: relative;
    display: inline-grid;
    width: 1rem;
    height: 1rem;
    flex-shrink: 0;
    color: var(--color-subtle);
    border-radius: 50%;
  }
  .selection-checkbox input {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    margin: 0;
    opacity: 0;
    cursor: inherit;
  }
  .selection-checkbox__circle {
    display: grid;
    place-items: center;
    border: 1px solid var(--color-highlight-high);
    background: var(--color-input);
    border-radius: 50%;
    box-shadow: none;
    pointer-events: none;
    transition:
      transform 140ms ease,
      border-color 140ms ease,
      background-color 140ms ease,
      color 140ms ease;
  }
  .selection-checkbox--colored .selection-checkbox__circle {
    border-color: var(--checkbox-accent);
    background: color-mix(in srgb, var(--checkbox-accent) 14%, transparent);
  }
  .selection-checkbox:has(input:focus-visible) {
    outline: 2px solid var(--color-primary);
    outline-offset: 2px;
  }
  .selection-checkbox:has(input:checked, input:indeterminate)
    .selection-checkbox__circle {
    border-color: var(--color-primary);
    background: var(--color-primary);
    color: var(--color-primary-content);
  }
  .selection-checkbox--colored:has(input:checked, input:indeterminate)
    .selection-checkbox__circle {
    border-color: var(--checkbox-accent);
    background: var(--checkbox-accent);
    color: var(--color-base-100);
  }
  .selection-checkbox--disabled {
    color: var(--color-muted);
    opacity: 0.6;
  }
  @media (prefers-reduced-motion: reduce) {
    .selection-checkbox__circle {
      transition: none;
    }
  }
</style>
