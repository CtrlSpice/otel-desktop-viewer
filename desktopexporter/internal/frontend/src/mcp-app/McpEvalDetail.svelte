<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    BubbleChatAddIcon,
    BubbleChatDoneIcon,
    Cancel01Icon,
    ChartLineData02Icon,
    GitCompareIcon,
    Task01Icon,
  } from '@hugeicons/core-free-icons'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import Identifier from '@/components/shared/Identifier.svelte'
  import LoadingStatus from '@/components/shared/LoadingStatus.svelte'
  import EvalStepIcon from '@/features/evals/EvalStepIcon.svelte'
  import EvalFamilyIcon from '@/features/evals/EvalFamilyIcon.svelte'
  import type { AttributeValue } from '@/types/api-types'
  import McpEvalStepPayloadGroup from './McpEvalStepPayloadGroup.svelte'

  export type EvalStepPayloadSection = {
    readonly key: string
    readonly label?: string
    readonly stepKind?: string | null
    readonly runId?: string
    readonly stepId?: string
    readonly input: AttributeValue | null
    readonly output: AttributeValue | null
    readonly extras: AttributeValue | null
  }

  export type EvalDetailStat = {
    readonly label: string
    readonly value: string
  }

  export type EvalDetailIdentifier = {
    readonly label: string
    readonly value: string
  }

  export type EvalComparisonDetailRow = {
    readonly key: string
    readonly label: string
    readonly model?: string | null
    readonly color: string
    readonly isBase?: boolean
    readonly valueText: string
    readonly deltaText?: string | null
    readonly deltaTone?: 'pos' | 'neg' | 'flat'
    readonly metaText?: string | null
    readonly noteText?: string | null
    readonly isError?: boolean
  }

  type Props = {
    kind: 'run' | 'case' | 'repeat' | 'step'
    label: string
    labelSuffixText?: string
    stepKind?: string | null
    title: string
    subtitle?: string
    isError?: boolean
    errorMessage?: string | null
    comparisonRows?: readonly EvalComparisonDetailRow[]
    stats: readonly EvalDetailStat[]
    identifiers: readonly EvalDetailIdentifier[]
    stepPayloads?: readonly EvalStepPayloadSection[]
    loading?: boolean
    error?: string
    requestKey?: string
    canAttachContext: boolean
    attachedKeys?: ReadonlySet<string>
    isAttached: boolean
    onToggleAttach: () => void
    onToggleFieldAttach?: (key: string, label: string, text: string) => void
    onClose: () => void
  }

  let {
    kind,
    label,
    labelSuffixText,
    stepKind = null,
    title,
    subtitle,
    isError = false,
    errorMessage = null,
    comparisonRows = [],
    stats,
    identifiers,
    stepPayloads = [],
    loading = false,
    error = '',
    requestKey,
    canAttachContext,
    attachedKeys = new Set<string>(),
    isAttached,
    onToggleAttach,
    onToggleFieldAttach,
    onClose,
  }: Props = $props()

  const ariaLabel = $derived(`Selected ${label.toLowerCase()} details`)
  const visiblePayloads = $derived(
    stepPayloads.filter(
      section =>
        section.input !== null ||
        section.output !== null ||
        section.extras !== null
    )
  )
</script>

{#snippet bubbleIcon()}
  {#if kind === 'step'}
    <EvalStepIcon
      kind={stepKind}
      hasError={isError}
      color="var(--color-subtle)"
    />
  {:else if kind === 'run'}
    <HugeiconsIcon
      icon={ChartLineData02Icon}
      size={16}
      class="shrink-0 text-subtle"
      strokeWidth={1.5}
    />
  {:else if kind === 'repeat'}
    <HugeiconsIcon
      icon={GitCompareIcon}
      size={16}
      class="shrink-0 text-subtle"
      strokeWidth={1.5}
    />
  {:else}
    <HugeiconsIcon
      icon={Task01Icon}
      size={16}
      class="shrink-0 text-subtle"
      strokeWidth={1.5}
    />
  {/if}
{/snippet}

<section class="mcp-eval-detail" aria-label={ariaLabel}>
  <DetailBubble {label} icon={bubbleIcon}>
    {#snippet labelSuffix()}
      {#if labelSuffixText}
        <span class="text-subtle tabular-nums"> · {labelSuffixText}</span>
      {/if}
    {/snippet}
    {#snippet action()}
      <div
        class="header-icon-controls"
        role="group"
        aria-label="{label} actions"
      >
        <LoadingStatus
          pending={loading}
          {requestKey}
          label="Loading step details…"
          compact
        />
        {#if canAttachContext}
          <button
            type="button"
            class="header-icon-button mcp-attach-btn tooltip tooltip-left"
            class:mcp-attach-btn--active={isAttached}
            aria-pressed={isAttached}
            aria-label={isAttached
              ? `Remove ${label.toLowerCase()} from chat`
              : `Add ${label.toLowerCase()} to chat`}
            data-tip={isAttached ? 'Remove from chat' : 'Add to chat'}
            onclick={onToggleAttach}
          >
            <HugeiconsIcon
              icon={BubbleChatAddIcon}
              altIcon={BubbleChatDoneIcon}
              showAlt={isAttached}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          </button>
        {/if}
        <button
          type="button"
          class="header-icon-button tooltip tooltip-left"
          aria-label="Close selection details"
          data-tip="Close selection details"
          onclick={onClose}
        >
          <HugeiconsIcon
            icon={Cancel01Icon}
            size={16}
            strokeWidth={1.5}
            aria-hidden="true"
          />
        </button>
      </div>
    {/snippet}

    <div class="mcp-eval-summary">
      <div class="mcp-eval-summary__header">
        <span class="mcp-eval-summary__title">{title}</span>
        {#if subtitle}
          <span class="mcp-eval-summary__subtitle">{subtitle}</span>
        {/if}
      </div>

      {#if errorMessage}
        <p class="mcp-eval-summary__error">{errorMessage}</p>
      {/if}

      {#if comparisonRows.length > 0}
        <div
          class="mcp-eval-compare-rows"
          role="list"
          aria-label="Run comparison"
        >
          {#each comparisonRows as row (row.key)}
            <div
              class="mcp-eval-compare-row"
              role="listitem"
              style="--run-color: {row.color};"
            >
              <div class="mcp-eval-compare-row__main">
                <span class="mcp-eval-compare-row__identity">
                  <EvalFamilyIcon
                    model={row.model}
                    color={row.color}
                    fallbackDot
                    size={14}
                  />
                  <span class="mcp-eval-compare-row__name">{row.label}</span>
                  {#if row.isBase}
                    <span class="shrink-0 text-secondary">· base</span>
                  {/if}
                </span>
                <span class="mcp-eval-compare-row__values">
                  <span
                    class="mcp-eval-compare-row__value"
                    class:mcp-eval-compare-row__value--error={row.isError}
                  >
                    {row.valueText}
                  </span>
                  {#if row.deltaText}
                    <span
                      class="mcp-eval-compare-row__delta"
                      class:mcp-eval-compare-row__delta--pos={row.deltaTone ===
                        'pos'}
                      class:mcp-eval-compare-row__delta--neg={row.deltaTone ===
                        'neg'}
                    >
                      {row.deltaText}
                    </span>
                  {/if}
                  {#if row.metaText}
                    <span class="mcp-eval-compare-row__meta">
                      {row.metaText}
                    </span>
                  {/if}
                </span>
              </div>
              {#if row.noteText}
                <p
                  class="mcp-eval-compare-row__note"
                  class:mcp-eval-compare-row__note--error={row.isError}
                >
                  {row.noteText}
                </p>
              {/if}
            </div>
          {/each}
        </div>
      {/if}

      {#if stats.length > 0}
        <div class="mcp-eval-summary__stats">
          {#each stats as stat (`${stat.label}:${stat.value}`)}
            <span class="inline-flex items-baseline gap-1.5">
              <span class="text-subtle">{stat.label}</span>
              <span class="text-base-content">{stat.value}</span>
            </span>
          {/each}
        </div>
      {/if}

      {#if identifiers.length > 0}
        <div class="mcp-eval-summary__ids">
          {#each identifiers as item (`${item.label}:${item.value}`)}
            <span class="inline-flex items-baseline gap-1.5">
              <span class="text-subtle">{item.label}</span>
              <span class="font-mono text-xs text-base-content tabular-nums">
                <Identifier value={item.value} />
              </span>
            </span>
          {/each}
        </div>
      {/if}
    </div>

    {#if error}
      <p class="mcp-eval-detail__error" role="alert">{error}</p>
    {/if}

    {#if visiblePayloads.length > 0}
      <table class="detail-fields w-full" aria-label="Step payload fields">
        {#each visiblePayloads as section (section.key)}
          <McpEvalStepPayloadGroup
            {section}
            showHeading={visiblePayloads.length > 1}
            fallbackLabel={title}
            fallbackStepKind={stepKind}
            canAttach={canAttachContext && Boolean(onToggleFieldAttach)}
            {attachedKeys}
            onToggleAttach={onToggleFieldAttach}
          />
        {/each}
      </table>
    {/if}
  </DetailBubble>
</section>

<style lang="postcss">
  @reference "../app.css";

  .mcp-eval-detail {
    @apply mt-2 flex flex-col gap-2;
  }

  .mcp-eval-detail :global(.detail-bubble__disclosure) {
    overflow: visible;
  }

  .mcp-eval-summary {
    @apply flex flex-col gap-1.5 py-2.5 text-sm font-normal;
    padding-inline: var(--pane-inline-inset);
  }

  .mcp-eval-summary__header {
    @apply flex min-w-0 flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5;
  }

  .mcp-eval-summary__title {
    @apply text-card-title font-normal text-base-content;
    overflow-wrap: anywhere;
  }

  .mcp-eval-summary__subtitle {
    @apply shrink-0 text-sm font-normal text-subtle;
  }

  .mcp-eval-summary__error {
    @apply m-0 text-sm font-normal;
    color: var(--color-error);
    overflow-wrap: anywhere;
  }

  .mcp-eval-summary__stats {
    @apply flex flex-wrap items-baseline gap-x-5 gap-y-1 font-normal tabular-nums;
  }

  .mcp-eval-summary__ids {
    @apply flex flex-wrap items-baseline gap-x-5 gap-y-1 text-xs font-normal tabular-nums;
  }

  .mcp-eval-compare-rows {
    @apply flex flex-col gap-1.5;
  }

  .mcp-eval-compare-row {
    @apply flex flex-col gap-0.5 px-2.5 py-1.5 text-sm font-normal;
    background: color-mix(in srgb, var(--run-color) 6%, transparent);
    border-radius: var(--radius-lg);
  }

  .mcp-eval-compare-row__main {
    @apply flex min-w-0 flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5;
  }

  .mcp-eval-compare-row__identity {
    @apply flex min-w-0 items-center gap-1.5;
  }

  .mcp-eval-compare-row__name {
    @apply min-w-0 truncate text-base-content;
  }

  .mcp-eval-compare-row__values {
    @apply flex shrink-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 tabular-nums;
  }

  .mcp-eval-compare-row__value {
    @apply text-base-content;
  }

  .mcp-eval-compare-row__value--error {
    color: var(--color-error);
  }

  .mcp-eval-compare-row__delta {
    @apply text-xs;
    color: var(--color-subtle);
  }

  .mcp-eval-compare-row__delta--pos {
    color: var(--eval-pass-color, var(--color-success));
  }

  .mcp-eval-compare-row__delta--neg {
    color: var(--color-error);
  }

  .mcp-eval-compare-row__meta {
    @apply text-xs text-subtle;
  }

  .mcp-eval-compare-row__note {
    @apply m-0 truncate text-xs text-subtle;
  }

  .mcp-eval-compare-row__note--error {
    color: var(--color-error);
  }

  .mcp-eval-detail__error {
    @apply m-0 pb-2 text-sm font-normal text-papaya;
    padding-inline: var(--pane-inline-inset);
    overflow-wrap: anywhere;
  }

  .mcp-attach-btn--active {
    background-color: var(--item-selected-bg);
    color: var(--color-primary);
  }
</style>
