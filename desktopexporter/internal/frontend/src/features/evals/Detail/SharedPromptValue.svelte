<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { ArrowRight01Icon } from '@hugeicons/core-free-icons'
  import AttributeValueView from '@/components/shared/Detail/AttributeValue.svelte'
  import ExpandableValue from '@/components/shared/Detail/ExpandableValue.svelte'

  type Props = {
    prefix: string
    body: string
    path: string
    resetKey?: unknown
  }

  let { prefix, body, path, resetKey }: Props = $props()

  let open = $state(false)
  let prevResetKey = untrack(() => resetKey)
  let prevPrefix = untrack(() => prefix)
  let prevBody = untrack(() => body)

  $effect.pre(() => {
    if (
      resetKey !== prevResetKey ||
      prefix !== prevPrefix ||
      body !== prevBody
    ) {
      prevResetKey = resetKey
      prevPrefix = prefix
      prevBody = body
      open = false
    }
  })
</script>

<div class="shared-prompt">
  <button
    type="button"
    class="shared-prompt__toggle"
    aria-expanded={open}
    onclick={() => (open = !open)}
  >
    <HugeiconsIcon
      icon={ArrowRight01Icon}
      size={12}
      strokeWidth={1.75}
      class={open
        ? 'shared-prompt__caret shared-prompt__caret--open'
        : 'shared-prompt__caret'}
      aria-hidden="true"
    />
    <span>Shared prompt context</span>
  </button>
  {#if open}
    <div class="shared-prompt__prefix">
      <AttributeValueView
        value={{ kind: 'string', value: prefix }}
        path={`${path}-shared-prefix`}
        markdown={true}
      />
    </div>
  {/if}
  <ExpandableValue value={body} identity={body} blockClamp={true}>
    <AttributeValueView
      value={{ kind: 'string', value: body }}
      {path}
      markdown={true}
    />
  </ExpandableValue>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .shared-prompt {
    @apply flex w-full min-w-0 flex-col items-start gap-1.5;
  }

  .shared-prompt__toggle {
    @apply inline-flex items-center gap-1 rounded-full border-0 bg-transparent text-xs font-normal transition-colors;
    margin-left: -0.5rem;
    padding: 0.125rem 0.5rem;
    color: var(--color-subtle);
    cursor: pointer;
  }

  .shared-prompt__toggle:hover,
  .shared-prompt__toggle:focus-visible {
    background: var(--item-hover-bg);
    color: var(--color-base-content);
  }

  .shared-prompt__toggle:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: 1px;
  }

  .shared-prompt :global(.shared-prompt__caret) {
    transition: transform var(--motion-disclosure-duration, 150ms) ease-out;
  }

  .shared-prompt :global(.shared-prompt__caret--open) {
    transform: rotate(90deg);
  }

  .shared-prompt__prefix {
    @apply w-full min-w-0 pb-1.5;
    border-bottom: 1px solid
      color-mix(in oklab, var(--color-base-content) 10%, transparent);
  }
</style>
