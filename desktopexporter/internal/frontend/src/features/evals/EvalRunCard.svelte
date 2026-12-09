<script lang="ts">
  import Checkbox from '@/components/shared/Checkbox.svelte'
  import SignalCard from '@/components/shared/Cards/SignalCard.svelte'
  import SignalDate from '@/components/shared/Cards/SignalDate.svelte'
  import GraphColorPicker from '@/components/shared/Visuals/GraphColorPicker.svelte'
  import type { EvalRunSummary } from '@/types/eval-types'
  import { formatDurationParts } from '@/utils/time'
  import {
    evalCardBadgeText,
    evalCardDatasetLine,
    evalCardDot,
    evalRunDisplayName,
  } from './eval-format'
  import { EVAL_COLOR_SCOPE, defaultEvalRunColor } from './eval-compare'
  import { themeSignal } from '@/state/theme.svelte'
  import './eval-steps.css'

  type Props = {
    run: EvalRunSummary
    displayName?: string
    selected?: boolean
    compareMode?: boolean
    isBase?: boolean
    comparable?: boolean
    checked?: boolean
    runColor?: string
    matchingCaseCount?: number
    onclick?: (id: string) => void
    onToggleCompare?: (id: string) => void
  }

  let {
    run,
    displayName,
    selected = false,
    compareMode = false,
    isBase = false,
    comparable = true,
    checked = false,
    runColor,
    matchingCaseCount,
    onclick,
    onToggleCompare,
  }: Props = $props()

  let dot = $derived(evalCardDot(run))
  let resolvedName = $derived(displayName ?? evalRunDisplayName(run))
  let badgeText = $derived(evalCardBadgeText(run))
  let datasetLine = $derived(evalCardDatasetLine(run))
  let sourceLabel = $derived(run.source.trim())
  let durationParts = $derived(
    run.duration !== null ? formatDurationParts(run.duration) : null
  )
  let nonComparable = $derived(compareMode && !isBase && !comparable)
  let effectiveColor = $derived(
    runColor ?? defaultEvalRunColor(run.id, themeSignal.value)
  )
  let resolvedSelected = $derived(compareMode ? checked : selected)

  function handleCardClick(id: string) {
    if (compareMode) {
      if (isBase || !comparable) return
      onToggleCompare?.(id)
      return
    }
    onclick?.(id)
  }
</script>

{#snippet durationSummary()}
  {#if durationParts}
    <span class="flex shrink-0 items-center gap-1">
      <span>Duration:</span>
      <span class="text-base-content">{durationParts.value}</span>
      <span class="text-base-content">{durationParts.unit}</span>
    </span>
  {/if}
{/snippet}

{#snippet cardAction()}
  <div
    class="eval-run-card__action"
    class:eval-run-card__action--picker-only={!compareMode}
  >
    {#if compareMode}
      <span
        class="eval-run-card__checkbox"
        title={isBase
          ? 'Active base run'
          : nonComparable
            ? 'No shared test cases'
            : `Compare ${resolvedName}`}
      >
        <Checkbox
          label={isBase
            ? `${resolvedName} (base run)`
            : nonComparable
              ? `${resolvedName} (no shared test cases)`
              : `Compare ${resolvedName}`}
          checked={isBase || checked}
          disabled={isBase || nonComparable}
          onchange={() => {
            if (!isBase && comparable) onToggleCompare?.(run.id)
          }}
        />
      </span>
    {/if}
    {#if !nonComparable}
      <GraphColorPicker
        scope={EVAL_COLOR_SCOPE}
        identity={run.id}
        label={`Colour for ${resolvedName}`}
        color={effectiveColor}
        compact
        tooltipPosition="right"
      />
    {/if}
  </div>
{/snippet}

{#snippet titleWithBase()}
  <span class="eval-run-card__title-wrap">
    <span class="min-w-0 truncate">{resolvedName}</span>
    {#if compareMode && isBase}
      <span class="shrink-0 text-secondary">· base</span>
    {/if}
  </span>
{/snippet}

{#snippet nonComparableCue()}
  <span class="eval-run-card__cue">No shared test cases</span>
{/snippet}

{#snippet matchingSummary()}
  <span class="text-subtle">
    [{matchingCaseCount?.toLocaleString()} matching {matchingCaseCount === 1
      ? 'case'
      : 'cases'}]
  </span>
{/snippet}

<div
  class="eval-run-card"
  class:eval-run-card--dimmed={nonComparable}
  data-run-id={run.id}
>
  <SignalCard
    id={run.id}
    selected={resolvedSelected}
    disabled={nonComparable}
    title={resolvedName}
    titleContent={compareMode && isBase ? titleWithBase : undefined}
    action={cardAction}
    meta={nonComparable
      ? nonComparableCue
      : matchingCaseCount !== undefined
        ? matchingSummary
        : undefined}
    dateEnd={durationParts ? durationSummary : undefined}
    onclick={handleCardClick}
  >
    {#snippet badge()}
      <span class="inline-flex items-center gap-2 pl-2">
        {#if dot !== 'none'}
          <span class="eval-card-dot eval-card-dot--{dot}" aria-hidden="true"
          ></span>
        {/if}
        <span class="badge-count">{badgeText}</span>
      </span>
    {/snippet}

    {#snippet subtitleContent()}
      <div
        class="eval-run-card__subtitle"
        class:eval-run-card__subtitle--with-source={Boolean(sourceLabel)}
      >
        <span class="min-w-0 truncate text-subtle" title={datasetLine}>
          {datasetLine}
        </span>
        {#if sourceLabel}
          <span class="shrink-0 text-secondary">{sourceLabel}</span>
        {/if}
      </div>
    {/snippet}

    {#snippet date()}
      {#if run.startTime !== null}
        <SignalDate label="Start" timestamp={run.startTime} />
      {:else}
        <SignalDate label="Recorded" timestamp={run.observedTimestamp} />
      {/if}
    {/snippet}
  </SignalCard>
</div>

<style lang="postcss">
  @reference "../../app.css";

  .eval-run-card {
    @apply min-w-0;
  }

  .eval-run-card--dimmed :global(.signal-row__title),
  .eval-run-card--dimmed :global(.text-base-content),
  .eval-run-card--dimmed :global(.text-secondary) {
    color: var(--color-subtle);
  }

  .eval-run-card--dimmed .eval-card-dot {
    opacity: 0.55;
  }

  .eval-run-card__action {
    @apply flex items-center gap-2 pr-1;
  }

  .eval-run-card__action--picker-only {
    margin-left: -0.25rem;
  }

  .eval-run-card__checkbox {
    @apply inline-flex size-6 items-center justify-center;
    margin-left: -0.25rem;
  }

  .eval-run-card__title-wrap {
    @apply inline-flex min-w-0 max-w-full items-center gap-1.5;
  }

  .eval-run-card__cue {
    @apply text-xs font-normal;
    color: var(--color-subtle);
  }

  .eval-run-card__subtitle {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-items: center;
    @apply min-w-0 text-sm;
    min-height: var(--signal-card-row-h);
    gap: var(--header-gap);
  }

  .eval-run-card__subtitle--with-source {
    grid-template-columns: minmax(0, 1fr) auto;
  }

  .eval-card-dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .eval-card-dot--pass {
    background-color: var(--eval-pass-color);
  }

  .eval-card-dot--fail {
    background-color: var(--color-error);
  }
</style>
