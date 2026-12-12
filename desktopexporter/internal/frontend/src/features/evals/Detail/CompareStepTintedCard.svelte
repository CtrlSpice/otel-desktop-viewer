<script lang="ts">
  import { untrack } from 'svelte'
  import type { AttributeValue } from '@/types/api-types'
  import AttributeValueView from '@/components/shared/Detail/AttributeValue.svelte'
  import ExpandableValue from '@/components/shared/Detail/ExpandableValue.svelte'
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

  type Props = {
    runName: string
    trialLabel?: string | null
    isBase: boolean
    color: string
    fieldName: string
    value: AttributeValue
    sourceKey?: string
    path: string
    tone?: 'error'
  }

  let {
    runName,
    trialLabel = null,
    isBase,
    color,
    fieldName,
    value,
    sourceKey,
    path,
    tone,
  }: Props = $props()

  const contentID = $props.id()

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
  let expandIdentity = $derived(sourceKey ?? value)

  let expanded = $state(false)
  let clipped = $state(false)
  let wrapEl = $state<HTMLElement | null>(null)

  $effect(() => {
    void resetKey
    expanded = false
  })

  $effect(() => {
    void resetKey
    const active = tone !== 'error' && structuredText !== undefined
    if (!active) {
      clipped = false
      return
    }
    const node = wrapEl
    if (!node) return
    const measure = () => {
      if (untrack(() => expanded)) return
      clipped = node.scrollHeight > 84
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(node)
    const mutations = new MutationObserver(measure)
    mutations.observe(node, {
      childList: true,
      subtree: true,
      characterData: true,
    })
    return () => {
      ro.disconnect()
      mutations.disconnect()
    }
  })
</script>

<div
  class="compare-step-tinted-card"
  style:--run-color={color}
  use:floatingTooltip={isBase ? `${runName} · base` : runName}
>
  <span class="compare-step-tinted-card__lead">
    <span
      class="eval-dot compare-step-tinted-card__dot"
      style:background-color={color}
      aria-hidden="true"
    ></span>
    {#if trialLabel}
      <span class="compare-step-tinted-card__trial">{trialLabel}</span>
    {/if}
  </span>
  <div class="compare-step-tinted-card__body">
    <span class="sr-only">
      {runName}{isBase ? ' (base)' : ''}:{' '}
    </span>
    {#if tone === 'error'}
      <div class="min-w-0 text-sm text-base-content">
        <ExpandableValue
          value={attributeValueCopy(value)}
          identity={expandIdentity}
          valueClass="text-sm text-base-content whitespace-pre-wrap"
        />
      </div>
    {:else if structuredText !== undefined}
      <div class="detail-pair">
        <div
          id={contentID}
          bind:this={wrapEl}
          class:compare-step-tinted-card__structured--clamped={!expanded &&
            clipped}
        >
          <JsonEditor
            bind:this={editor}
            text={structuredText}
            label={`JSON value of ${fieldName}`}
            defaultOpenDepth={1}
          />
        </div>
        {#if clipped}
          <div class="detail-pair__disclosure">
            <button
              type="button"
              class="detail-pair__toggle"
              onclick={() => (expanded = !expanded)}
              aria-controls={contentID}
              aria-expanded={expanded}
            >
              {expanded ? 'Show less' : 'Show more'}
            </button>
          </div>
        {/if}
      </div>
    {:else}
      <ExpandableValue
        value={attributeValueCopy(value)}
        identity={expandIdentity}
      >
        <AttributeValueView {value} {path} />
      </ExpandableValue>
    {/if}
  </div>
  <div class="compare-step-tinted-card__aside">
    {#if isBase}
      <span class="shrink-0 text-xs text-secondary">base</span>
    {/if}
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
          onclick={() => {
            if (clipped) expanded = true
            editor?.expandAll()
          }}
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

<style lang="postcss">
  @reference "../../../app.css";

  .compare-step-tinted-card {
    --json-editor-background: transparent;
    margin-inline: -0.625rem;
    border-radius: var(--radius-lg);
    background: color-mix(
      in srgb,
      var(--run-color) var(--eval-run-tint-pct, 6%),
      transparent
    );
    padding: 0.4375rem 0.625rem;
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    column-gap: 0.5rem;
    align-items: start;
    transition: background-color var(--motion-feedback-duration)
      var(--motion-settle-easing);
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

  .compare-step-tinted-card__lead {
    @apply flex items-center text-sm;
    gap: 0.375rem;
    line-height: 1.5;
    min-height: 1lh;
  }

  .compare-step-tinted-card__dot {
    @apply shrink-0;
  }

  .compare-step-tinted-card__trial {
    @apply shrink-0 text-xs text-subtle tabular-nums;
  }

  .compare-step-tinted-card__body {
    @apply min-w-0 text-sm text-base-content;
    line-height: 1.5;
  }

  .compare-step-tinted-card__aside {
    @apply flex shrink-0 items-center gap-1;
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

  .compare-step-tinted-card:hover :global(.value-copy--contextual),
  .compare-step-tinted-card:focus-within :global(.value-copy--contextual) {
    opacity: 1;
    pointer-events: auto;
  }

  .compare-step-tinted-card__structured--clamped {
    max-height: 4.25rem;
    overflow: hidden;
  }

  .detail-pair {
    @apply flex min-w-0 flex-col items-stretch gap-0.5;
  }

  .detail-pair__disclosure {
    @apply flex items-baseline gap-1;
    white-space: normal;
    color: var(--color-subtle);
  }

  .detail-pair__toggle {
    @apply shrink-0 cursor-pointer text-xs underline decoration-dotted underline-offset-2;
    color: var(--color-subtle);
  }

  .detail-pair__toggle:hover {
    @apply text-base-content;
  }

  .eval-dot {
    @apply size-2 shrink-0 rounded-full;
  }
</style>
