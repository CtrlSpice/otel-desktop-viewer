<script lang="ts">
  import type { AttributeValue } from '@/types/api-types'
  import AttributeValueView from '@/components/shared/Detail/AttributeValue.svelte'
  import JsonEditor from '@/components/shared/Code/JsonEditor.svelte'
  import {
    attributeValueCopy,
    hasFoldableJsonChildren,
    structuredValueText,
  } from '@/components/shared/Detail/detail-value'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { UnfoldLessIcon, UnfoldMoreIcon } from '@hugeicons/core-free-icons'
  import { floatingTooltip } from '../floating-tooltip'
  import { compareCardSelect } from './eval-details'

  type Props = {
    runName: string
    trialLabel?: string | null
    isBase: boolean
    side?: 'base' | 'target'
    color: string
    fieldName: string
    value: AttributeValue
    sourceKey?: string
    path: string
    tone?: 'error'
    markdown?: boolean
    preformatted?: boolean
    onSelect?: () => void
  }

  let {
    runName,
    trialLabel = null,
    isBase,
    side,
    color,
    fieldName,
    value,
    sourceKey,
    path,
    tone,
    markdown = false,
    preformatted = false,
    onSelect,
  }: Props = $props()

  let structuredText = $derived(
    tone === 'error' ? undefined : structuredValueText(value)
  )
  let canFoldStructured = $derived(
    structuredText !== undefined &&
      hasFoldableJsonChildren(value, structuredText)
  )
  let editor = $state<{ collapseAll: () => void; expandAll: () => void }>()
  let copyLoader = $derived.by(() => {
    const current = value
    return async () => attributeValueCopy(current)
  })
  let resetKey = $derived(sourceKey ?? value)
</script>

<div
  class="compare-step-tinted-card"
  data-is-base={isBase ? 'true' : 'false'}
  data-compare-side={side}
  data-clickable={onSelect ? 'true' : undefined}
  style:--run-color={color}
  use:compareCardSelect={onSelect}
>
  <div class="compare-step-tinted-card__header">
    <div
      class="compare-step-tinted-card__lead"
      use:floatingTooltip={isBase ? `${runName} · base` : runName}
    >
      <span
        class="eval-dot compare-step-tinted-card__dot"
        style:background-color={color}
        aria-hidden="true"
      ></span>
      <span class="compare-step-tinted-card__name">{runName}</span>
      {#if trialLabel}
        <span class="compare-step-tinted-card__trial">{trialLabel}</span>
      {/if}
      {#if isBase}
        <span class="shrink-0 text-xs text-secondary">· base</span>
      {/if}
    </div>
    <div class="compare-step-tinted-card__aside">
      {#if canFoldStructured}
        <div
          class="compare-step-tinted-card__folding"
          role="group"
          aria-label={`JSON folding for ${runName} ${fieldName}`}
        >
          <button
            type="button"
            class="header-icon-button tooltip tooltip-left"
            aria-label={`Collapse all ${runName} ${fieldName} JSON`}
            data-tip="Collapse all"
            onclick={() => editor?.collapseAll()}
          >
            <HugeiconsIcon
              icon={UnfoldLessIcon}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          </button>
          <button
            type="button"
            class="header-icon-button tooltip tooltip-left"
            aria-label={`Expand all ${runName} ${fieldName} JSON`}
            data-tip="Expand all"
            onclick={() => editor?.expandAll()}
          >
            <HugeiconsIcon
              icon={UnfoldMoreIcon}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          </button>
        </div>
      {/if}
      <div class="compare-step-tinted-card__copy">
        <ValueCopyButton
          label={`${runName} ${fieldName}`}
          tooltip={`Copy ${fieldName}`}
          loadText={copyLoader}
          sourceKey={resetKey}
          contextual
        />
      </div>
    </div>
  </div>
  <div class="compare-step-tinted-card__body">
    {#if tone === 'error'}
      <div class="compare-step-tinted-card__error text-error">
        {attributeValueCopy(value)}
      </div>
    {:else if structuredText !== undefined}
      <JsonEditor
        bind:this={editor}
        text={structuredText}
        label={`JSON value of ${fieldName}`}
        defaultOpenDepth={1}
      />
    {:else}
      <AttributeValueView {value} {path} {markdown} {preformatted} />
    {/if}
  </div>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .compare-step-tinted-card {
    --json-editor-background: transparent;
    margin-inline: -0.625rem;
    min-width: 0;
    overflow-x: hidden;
    border-radius: var(--radius-lg);
    background: color-mix(
      in srgb,
      var(--run-color) var(--eval-run-tint-pct, 6%),
      transparent
    );
    padding: 0.5rem 0.625rem;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    transition: background-color var(--motion-feedback-duration)
      var(--motion-settle-easing);
  }

  .compare-step-tinted-card[data-clickable='true'] {
    cursor: pointer;
  }

  .compare-step-tinted-card[data-is-base='true'] {
    --eval-run-tint-pct: 3.5%;
  }

  .compare-step-tinted-card[data-is-base='false'] {
    --eval-run-tint-pct: 7.5%;
  }

  :global(html[data-color-scheme='light'])
    .compare-step-tinted-card[data-clickable='true'] {
    cursor: pointer;
  }

  .compare-step-tinted-card[data-is-base='true'] {
    --eval-run-tint-pct: 3%;
  }

  :global(html[data-color-scheme='light'])
    .compare-step-tinted-card[data-is-base='false'] {
    --eval-run-tint-pct: 6.25%;
  }

  .compare-step-tinted-card:where(:hover, :focus-within) {
    background: color-mix(
      in srgb,
      var(--run-color) calc(var(--eval-run-tint-pct, 6%) + 4%),
      transparent
    );
  }

  :global(.eval-compare-details--plain) .compare-step-tinted-card {
    background: transparent;
  }

  :global(.eval-compare-details--plain)
    .compare-step-tinted-card:where(:hover, :focus-within) {
    background: var(--item-hover-bg);
  }

  .compare-step-tinted-card__header {
    @apply flex min-w-0 w-full items-center justify-between gap-2;
    min-height: 1.25rem;
  }

  .compare-step-tinted-card__lead {
    @apply flex min-w-0 flex-1 items-center gap-1.5 text-sm;
    line-height: 1.5;
  }

  .compare-step-tinted-card__dot {
    @apply shrink-0;
  }

  .compare-step-tinted-card__name {
    @apply min-w-0 truncate text-base-content;
  }

  .compare-step-tinted-card__trial {
    @apply shrink-0 text-xs text-subtle tabular-nums;
  }

  .compare-step-tinted-card__body {
    @apply w-full min-w-0 text-sm text-base-content;
    overflow-x: clip;
    line-height: 1.5;
  }

  .compare-step-tinted-card__aside {
    @apply flex shrink-0 items-center justify-end gap-1;
  }

  .compare-step-tinted-card__folding {
    @apply flex shrink-0 items-center gap-1;
  }

  .compare-step-tinted-card__folding > :global(.header-icon-button) {
    @apply size-5;
  }

  @media (hover: hover) and (pointer: fine) {
    .compare-step-tinted-card__folding {
      opacity: 0;
    }

    .compare-step-tinted-card:hover .compare-step-tinted-card__folding,
    .compare-step-tinted-card:focus-within .compare-step-tinted-card__folding {
      opacity: 1;
    }
  }

  .compare-step-tinted-card__copy {
    @apply shrink-0;
  }

  .compare-step-tinted-card__copy :global(.value-copy) {
    @apply size-5;
  }

  .compare-step-tinted-card:hover
    > .compare-step-tinted-card__header
    > .compare-step-tinted-card__aside
    > .compare-step-tinted-card__copy
    > :global(.value-copy--contextual),
  .compare-step-tinted-card:focus-within
    > .compare-step-tinted-card__header
    > .compare-step-tinted-card__aside
    > .compare-step-tinted-card__copy
    > :global(.value-copy--contextual) {
    opacity: 1;
    pointer-events: auto;
  }

  .compare-step-tinted-card__error {
    @apply min-w-0 text-sm text-error whitespace-pre-wrap;
    color: var(--color-error);
    overflow-wrap: anywhere;
  }

  .eval-dot {
    @apply size-2 shrink-0 rounded-full;
  }
</style>
