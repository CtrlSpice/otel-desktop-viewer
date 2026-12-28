<script lang="ts">
  import type { Snippet } from 'svelte'

  type Props = {
    message?: string
    detail?: string
    layout?: 'inline' | 'centered'
    size?: 'sm' | 'xs'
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
    layout = 'inline',
    size = 'sm',
    truncate = false,
    onRetry,
    retryLabel = 'Retry',
    retryAriaLabel,
    class: className = '',
    children,
    detailContent,
    action,
  }: Props = $props()

  const sizeClass = $derived(size === 'xs' ? 'text-xs' : 'text-sm')
  const hasDetail = $derived(Boolean(detailContent || detail))
</script>

{#if layout === 'centered'}
  <div class="error-notice error-notice--centered {className}" role="alert">
    <div class="error-notice__content">
      <p
        class="error-notice__message error-notice__message--centered {sizeClass}"
      >
        {#if children}{@render children()}{:else}{message}{/if}
      </p>
      {#if hasDetail}
        <p class="error-notice__detail">
          {#if detailContent}{@render detailContent()}{:else}{detail}{/if}
        </p>
      {/if}
      {#if action}
        {@render action()}
      {:else if onRetry}
        <button
          type="button"
          class="btn btn-ghost btn-xs shrink-0 font-normal"
          aria-label={retryAriaLabel}
          onclick={onRetry}
        >
          {retryLabel}
        </button>
      {/if}
    </div>
  </div>
{:else}
  <div
    class="error-notice error-notice--inline {sizeClass} {truncate
      ? 'flex-nowrap'
      : 'flex-wrap'} {className}"
    role="alert"
  >
    {#if hasDetail}
      <div class="error-notice__body">
        <span
          class="error-notice__message {truncate ? 'truncate' : 'break-words'}"
        >
          {#if children}{@render children()}{:else}{message}{/if}
        </span>
        <span class="error-notice__detail">
          {#if detailContent}{@render detailContent()}{:else}{detail}{/if}
        </span>
      </div>
    {:else}
      <span
        class="error-notice__message {truncate ? 'truncate' : 'break-words'}"
      >
        {#if children}{@render children()}{:else}{message}{/if}
      </span>
    {/if}
    {#if action}
      {@render action()}
    {:else if onRetry}
      <button
        type="button"
        class="btn btn-ghost btn-xs shrink-0 font-normal"
        aria-label={retryAriaLabel}
        onclick={onRetry}
      >
        {retryLabel}
      </button>
    {/if}
  </div>
{/if}

<style lang="postcss">
  @reference "../../app.css";

  :where(.error-notice--inline) {
    @apply flex min-w-0 items-center gap-2 font-normal;
  }

  :where(.error-notice--centered) {
    @apply flex h-full w-full min-h-0 min-w-0 flex-col items-center overflow-y-auto px-3 py-2 text-center;
  }

  :where(.error-notice__content) {
    @apply my-auto flex w-full max-w-md flex-col items-center gap-1;
  }

  :where(.error-notice__body) {
    @apply flex min-w-0 flex-col gap-0.5;
  }

  .error-notice__message {
    @apply m-0 min-w-0 max-w-full font-normal text-error tabular-nums;
  }

  .error-notice__message--centered {
    @apply leading-snug text-balance;
  }

  .error-notice__detail {
    @apply m-0 max-w-full text-xs leading-snug font-normal text-subtle tabular-nums break-words;
  }

  .error-notice--centered .error-notice__detail {
    @apply text-balance;
  }

  :where(.error-notice) :global(a) {
    @apply shrink-0 font-normal text-subtle underline decoration-dotted underline-offset-4 hover:text-base-content;
  }

  :where(.error-notice--centered) :global(a) {
    @apply text-xs;
  }

  :where(.error-notice) :global(a:focus-visible) {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: var(--focus-ring-offset);
    border-radius: 2px;
  }
</style>
