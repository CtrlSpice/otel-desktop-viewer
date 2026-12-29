<script lang="ts">
  import type { Snippet } from 'svelte'

  type Props = {
    message?: string
    detail?: string
    tone?: 'error' | 'warning'
    /** `panel` (bg-base-200) on bg-base-100 panes; `inset` (bg-base-100) inside bg-base-200 containers; `bare` renders transparently. */
    surface?: 'panel' | 'inset' | 'bare'
    /** Default 'alert'; use 'status' for non-urgent informational warnings (e.g. partial preview). */
    role?: 'alert' | 'status'
    truncate?: boolean
    onRetry?: () => void
    retryLabel?: string
    retryAriaLabel?: string
    class?: string
    children?: Snippet
    detailContent?: Snippet
    action?: Snippet
  }

  let {
    message = '',
    detail,
    tone = 'error',
    surface = 'panel',
    role = 'alert',
    truncate = false,
    onRetry,
    retryLabel = 'Retry',
    retryAriaLabel,
    class: className = '',
    children,
    detailContent,
    action,
  }: Props = $props()

  const badgeText = $derived(tone === 'warning' ? '[warning]' : '[error]')
  const hasDetail = $derived(Boolean(detailContent || detail))
</script>

<div
  class="error-notice error-notice--{tone} error-notice--{surface} {className}"
  {role}
>
  <div
    class="error-notice__header"
    class:error-notice__header--truncate={truncate}
  >
    <p class="error-notice__title" class:truncate class:break-words={!truncate}>
      {#if children}{@render children()}{:else}{message}{/if}
    </p>
    <span class="error-notice__trailing">
      {#if !hasDetail}
        {#if action}
          {@render action()}
        {:else if onRetry}
          <button
            type="button"
            class="btn btn-ghost btn-xs shrink-0 font-normal error-notice__retry"
            aria-label={retryAriaLabel}
            onclick={onRetry}
          >
            {retryLabel}
          </button>
        {/if}
      {/if}
      <span
        class="badge-count inline-flex shrink-0 items-center gap-2 error-notice__badge"
        aria-hidden="true"
      >
        <span
          class="size-2 shrink-0 rounded-full error-notice__dot"
          class:error-notice__dot--error={tone === 'error'}
          class:error-notice__dot--warning={tone === 'warning'}
          aria-hidden="true"
        ></span>
        <span>{badgeText}</span>
      </span>
    </span>
  </div>
  {#if hasDetail}
    <p class="error-notice__detail">
      {#if detailContent}{@render detailContent()}{:else}{detail}{/if}
    </p>
    {#if action || onRetry}
      <div class="error-notice__actions">
        {#if action}
          {@render action()}
        {:else if onRetry}
          <button
            type="button"
            class="btn btn-ghost btn-xs shrink-0 font-normal error-notice__retry error-notice__retry--block"
            aria-label={retryAriaLabel}
            onclick={onRetry}
          >
            {retryLabel}
          </button>
        {/if}
      </div>
    {/if}
  {/if}
</div>

<style lang="postcss">
  @reference "../../app.css";

  :where(.error-notice) {
    @apply flex w-full min-w-0 flex-col gap-0.5 border-0 py-2.5 text-left text-sm font-normal text-base-content tabular-nums;
    padding-inline: var(--pane-inline-inset);
  }

  :where(.error-notice--panel) {
    @apply rounded-xl;
    background-color: var(--color-base-200);
  }

  :where(.error-notice--inset) {
    @apply rounded-lg;
    background-color: var(--color-base-100);
  }

  :where(.error-notice--bare) {
    background-color: transparent;
    border-radius: 0;
  }

  .error-notice__dot--error {
    background-color: var(--color-error);
  }

  .error-notice__dot--warning {
    background-color: var(--color-warning);
  }

  .error-notice__header {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    min-width: 0;
    column-gap: var(--header-gap);
    row-gap: 0.25rem;
  }

  .error-notice__header--truncate {
    flex-wrap: nowrap;
    align-items: center;
  }

  .error-notice__title {
    @apply m-0 min-w-0 flex-1 text-sm font-normal text-base-content;
    line-height: 1.5;
    flex-basis: 9rem;
  }

  .error-notice__header--truncate .error-notice__title {
    flex-basis: 0;
  }

  .error-notice__trailing {
    @apply ml-auto inline-flex max-w-full shrink-0 flex-wrap items-center justify-end;
    gap: var(--header-gap);
    min-height: 1lh;
  }

  .error-notice__badge {
    font-size: var(--text-sm);
    line-height: 1.5;
    white-space: nowrap;
  }

  .error-notice__badge:not(:first-child) {
    margin-inline-start: 0.5rem;
  }

  .error-notice__retry {
    font-weight: 400;
    margin-block: -0.34375rem;
  }

  .error-notice__retry--block {
    margin-block: 0;
    margin-inline-start: -0.5rem;
  }

  .error-notice__detail {
    @apply m-0 min-w-0 text-sm font-normal text-subtle break-words;
    line-height: 1.5;
  }

  .error-notice__actions {
    @apply flex min-w-0 flex-wrap items-center pt-1;
    gap: var(--header-gap);
  }

  :where(.error-notice) :global(a) {
    @apply shrink-0 text-sm font-normal text-subtle underline decoration-dotted underline-offset-4 hover:text-base-content;
    line-height: 1.5;
  }

  :where(.error-notice) :global(a:focus-visible) {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: var(--focus-ring-offset);
    border-radius: 2px;
  }

  :where(.error-notice) :global(.btn) {
    font-weight: 400;
  }

  :where(.error-notice__trailing) :global(.btn) {
    margin-block: -0.34375rem;
  }
</style>
