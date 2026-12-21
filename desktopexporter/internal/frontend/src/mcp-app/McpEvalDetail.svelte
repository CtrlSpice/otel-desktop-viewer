<script lang="ts">
  import { tick } from 'svelte'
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
    readonly title?: string
    readonly badgeText?: string | null
    readonly detailText?: string | null
    readonly model?: string | null
    readonly color: string
    readonly isBase?: boolean
    readonly selected?: boolean
    readonly valueText: string
    readonly deltaText?: string | null
    readonly deltaTone?: 'pos' | 'neg' | 'flat'
    readonly metaText?: string | null
    readonly noteText?: string | null
    readonly isError?: boolean
  }

  export type EvalComparisonFilterOption = {
    readonly id: string
    readonly label: string
    readonly hasError?: boolean
    readonly disabled?: boolean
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
    comparisonFilterLabel?: string
    comparisonFilterOptions?: readonly EvalComparisonFilterOption[]
    activeComparisonFilter?: string | null
    onSelectComparisonFilter?: (id: string) => void
    onSelectComparisonRow?: (key: string) => void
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
    comparisonFilterLabel = 'Repeat',
    comparisonFilterOptions = [],
    activeComparisonFilter = null,
    onSelectComparisonFilter,
    onSelectComparisonRow,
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

  let filterGroupEl = $state<HTMLDivElement | null>(null)

  const ariaLabel = $derived(`Selected ${label.toLowerCase()} details`)
  const isInteractiveComparison = $derived(
    comparisonRows.length > 0 && Boolean(onSelectComparisonRow)
  )
  const visiblePayloads = $derived(
    stepPayloads.filter(
      section =>
        section.input !== null ||
        section.output !== null ||
        section.extras !== null
    )
  )

  const focusableFilterId = $derived.by((): string | null => {
    const activeEnabled = comparisonFilterOptions.find(
      opt => !opt.disabled && opt.id === activeComparisonFilter
    )
    if (activeEnabled) return activeEnabled.id
    return comparisonFilterOptions.find(opt => !opt.disabled)?.id ?? null
  })

  async function handleFilterKeydown(event: KeyboardEvent) {
    if (!onSelectComparisonFilter) return
    const enabled = comparisonFilterOptions.filter(opt => !opt.disabled)
    if (enabled.length <= 1) return
    const currentIndex = enabled.findIndex(
      opt => opt.id === activeComparisonFilter
    )
    const idx = currentIndex === -1 ? 0 : currentIndex
    let nextIndex = -1
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
      nextIndex = (idx + 1) % enabled.length
    } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
      nextIndex = (idx - 1 + enabled.length) % enabled.length
    } else if (event.key === 'Home') {
      nextIndex = 0
    } else if (event.key === 'End') {
      nextIndex = enabled.length - 1
    } else {
      return
    }
    event.preventDefault()
    const next = enabled[nextIndex]
    if (!next) return
    onSelectComparisonFilter(next.id)
    await tick()
    const buttons = filterGroupEl?.querySelectorAll<HTMLButtonElement>(
      '[data-comparison-filter-id]'
    )
    if (!buttons) return
    for (const button of buttons) {
      if (button.dataset.comparisonFilterId === next.id) {
        button.focus()
        break
      }
    }
  }
</script>

{#snippet comparisonRowContent(row: EvalComparisonDetailRow)}
  <div class="mcp-eval-compare-row__main">
    <span class="mcp-eval-compare-row__identity">
      <EvalFamilyIcon
        model={row.model}
        color={row.color}
        fallbackDot
        size={14}
      />
      <span class="mcp-eval-compare-row__name" title={row.title ?? row.label}>
        {row.label}
      </span>
      {#if row.badgeText}
        <span class="mcp-eval-compare-row__badge">{row.badgeText}</span>
      {/if}
      {#if row.isBase}
        <span class="shrink-0 text-xs text-secondary">· base</span>
      {/if}
      {#if row.detailText}
        <span class="mcp-eval-compare-row__sep" aria-hidden="true">·</span>
        <span class="mcp-eval-compare-row__detail" title={row.detailText}>
          {row.detailText}
        </span>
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
          class:mcp-eval-compare-row__delta--pos={row.deltaTone === 'pos'}
          class:mcp-eval-compare-row__delta--neg={row.deltaTone === 'neg'}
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
{/snippet}

{#snippet comparisonSection()}
  {#if comparisonFilterOptions.length > 1 && onSelectComparisonFilter}
    <div class="mcp-eval-compare-filter">
      <span class="mcp-eval-compare-filter__label">
        {comparisonFilterLabel}
      </span>
      <div
        bind:this={filterGroupEl}
        class="mcp-eval-compare-filter__options"
        role="radiogroup"
        aria-label={comparisonFilterLabel}
        tabindex="-1"
        onkeydown={event => void handleFilterKeydown(event)}
      >
        {#each comparisonFilterOptions as option (option.id)}
          {@const checked = activeComparisonFilter === option.id}
          <button
            type="button"
            role="radio"
            class="mcp-eval-compare-filter__option"
            data-comparison-filter-id={option.id}
            aria-checked={checked}
            disabled={option.disabled}
            tabindex={option.id === focusableFilterId ? 0 : -1}
            onclick={() => onSelectComparisonFilter(option.id)}
          >
            <span>{option.label}</span>
            {#if option.hasError}
              <span
                class="mcp-eval-compare-filter__error-dot"
                aria-hidden="true"
              ></span>
            {/if}
          </button>
        {/each}
      </div>
    </div>
  {/if}

  {#if comparisonRows.length > 0}
    <div
      class="mcp-eval-compare-rows"
      class:mcp-eval-compare-rows--interactive={isInteractiveComparison}
      role="list"
      aria-label="Run comparison"
    >
      {#each comparisonRows as row (row.key)}
        {#if onSelectComparisonRow}
          <div class="mcp-eval-compare-item" role="listitem">
            <button
              type="button"
              class="mcp-eval-compare-row mcp-eval-compare-row--interactive"
              class:mcp-eval-compare-row--selected={row.selected}
              aria-pressed={Boolean(row.selected)}
              style="--run-color: {row.color};"
              onclick={() => onSelectComparisonRow(row.key)}
            >
              {@render comparisonRowContent(row)}
            </button>
          </div>
        {:else}
          <div
            class="mcp-eval-compare-row"
            role="listitem"
            style="--run-color: {row.color};"
          >
            {@render comparisonRowContent(row)}
          </div>
        {/if}
      {/each}
    </div>
  {/if}
{/snippet}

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
      {#if isInteractiveComparison}
        {@render comparisonSection()}
        <hr class="separator my-0.5" />
      {/if}

      <div class="mcp-eval-summary__header">
        <span class="mcp-eval-summary__title">{title}</span>
        {#if subtitle}
          <span class="mcp-eval-summary__subtitle" title={subtitle}>
            {subtitle}
          </span>
        {/if}
      </div>

      {#if errorMessage}
        <p class="mcp-eval-summary__error">{errorMessage}</p>
      {/if}

      {#if !isInteractiveComparison && comparisonRows.length > 0}
        {@render comparisonSection()}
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
    @apply min-w-0 max-w-full truncate text-sm font-normal text-subtle;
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

  .mcp-eval-compare-filter {
    @apply flex flex-wrap items-center justify-between gap-2 pb-0.5;
  }

  .mcp-eval-compare-filter__label {
    @apply text-xs font-normal text-subtle;
  }

  .mcp-eval-compare-filter__options {
    @apply inline-flex flex-wrap items-center gap-1;
  }

  .mcp-eval-compare-filter__option {
    @apply inline-flex h-6 cursor-pointer items-center gap-1 rounded-full border-0 bg-transparent px-2.5 text-xs font-normal text-base-content tabular-nums transition-colors;
  }

  .mcp-eval-compare-filter__option[aria-checked='true'] {
    background-color: var(--item-selected-bg);
    color: var(--color-primary);
  }

  .mcp-eval-compare-filter__option:disabled {
    @apply cursor-default text-muted opacity-50;
  }

  @media (hover: hover) {
    .mcp-eval-compare-filter__option:hover:not(
        :disabled,
        [aria-checked='true']
      ) {
      background-color: var(--item-hover-bg);
    }
  }

  .mcp-eval-compare-filter__option:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: var(--focus-ring-offset);
  }

  .mcp-eval-compare-filter__error-dot {
    @apply size-1.5 shrink-0 rounded-full bg-error;
  }

  .mcp-eval-compare-rows {
    @apply flex flex-col gap-1.5;
  }

  .mcp-eval-compare-rows--interactive {
    @apply gap-0.5;
  }

  .mcp-eval-compare-item {
    @apply min-w-0;
  }

  .mcp-eval-compare-row {
    @apply flex flex-col gap-0.5 px-2.5 py-1.5 text-sm font-normal;
    background: color-mix(in srgb, var(--run-color) 6%, transparent);
    border-radius: var(--radius-lg);
  }

  .mcp-eval-compare-row--interactive {
    @apply w-full cursor-pointer border-0 bg-transparent text-left font-sans transition-colors;
    min-height: 2rem;
    padding-block: 0.3125rem;
  }

  .mcp-eval-compare-row--selected {
    background-color: var(--item-selected-bg);
  }

  @media (hover: hover) {
    .mcp-eval-compare-row--interactive:hover:not(
        .mcp-eval-compare-row--selected
      ) {
      background-color: var(--item-hover-bg);
    }
  }

  .mcp-eval-compare-row--interactive:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: var(--focus-ring-offset);
  }

  .mcp-eval-compare-row__main {
    @apply flex min-w-0 flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5;
  }

  .mcp-eval-compare-row--interactive .mcp-eval-compare-row__main {
    @apply flex-nowrap items-center;
  }

  .mcp-eval-compare-row__identity {
    @apply flex min-w-0 flex-1 items-center gap-1.5;
  }

  .mcp-eval-compare-row__name {
    @apply min-w-0 truncate text-base-content;
  }

  .mcp-eval-compare-row__badge {
    @apply shrink-0 text-xs font-normal text-subtle tabular-nums;
  }

  .mcp-eval-compare-row__sep {
    @apply shrink-0 text-xs text-subtle;
  }

  .mcp-eval-compare-row__detail {
    @apply min-w-0 truncate text-xs font-normal text-subtle;
  }

  .mcp-eval-compare-row__values {
    @apply flex shrink-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 tabular-nums;
  }

  .mcp-eval-compare-row--interactive .mcp-eval-compare-row__values {
    @apply flex-nowrap whitespace-nowrap;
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
