<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Tag01Icon } from '@hugeicons/core-free-icons'
  import Checkbox from '@/components/shared/Checkbox.svelte'
  import SignalCard from '@/components/shared/Cards/SignalCard.svelte'
  import SignalDate from '@/components/shared/Cards/SignalDate.svelte'
  import GraphColorPicker from '@/components/shared/Visuals/GraphColorPicker.svelte'
  import type { EvalRunSummary } from '@/types/eval-types'
  import { formatDurationParts } from '@/utils/time'
  import {
    evalCardBadgeIsError,
    evalCardBadgeText,
    evalCardBadgeTitle,
    evalCardDatasetLine,
    evalRunDisplayName,
  } from './eval-format'
  import { defaultEvalRunColor, resolveEvalColorTarget } from './eval-compare'
  import {
    hasNonEmptyLocalNote,
    runSummaryHasLocalAnnotations,
  } from './eval-annotations'
  import { MAX_COMPARE_RUNS } from './eval-overview'
  import EvalFamilyIcon from './EvalFamilyIcon.svelte'
  import { themeSignal } from '@/state/theme.svelte'
  import './eval-steps.css'

  type Props = {
    run: EvalRunSummary
    displayName?: string
    selected?: boolean
    hovered?: boolean
    compareMode?: boolean
    isBase?: boolean
    canUncheckBase?: boolean
    canSetBase?: boolean
    comparable?: boolean
    checked?: boolean
    compareLimitReached?: boolean
    runColor?: string
    fallbackIdentityName?: string | null
    matchingCaseCount?: number
    onclick?: (id: string) => void
    onStartCompare?: (runID: string) => void
    onToggleCompare?: (id: string) => void
    onSetBase?: (id: string) => void
    onpointerenter?: (id: string) => void
    onpointerleave?: (id: string) => void
  }

  let {
    run,
    displayName,
    selected = false,
    hovered = false,
    compareMode = false,
    isBase = false,
    canUncheckBase = false,
    canSetBase = true,
    comparable = true,
    checked = false,
    compareLimitReached = false,
    runColor,
    fallbackIdentityName = null,
    matchingCaseCount,
    onclick,
    onStartCompare,
    onToggleCompare,
    onSetBase,
    onpointerenter,
    onpointerleave,
  }: Props = $props()

  let badgeIsError = $derived(evalCardBadgeIsError(run))
  let resolvedName = $derived(displayName ?? evalRunDisplayName(run))
  let badgeText = $derived(evalCardBadgeText(run))
  let badgeTitle = $derived(evalCardBadgeTitle(run))
  let datasetLine = $derived(evalCardDatasetLine(run))
  let sourceLabel = $derived(run.source.trim())
  let durationParts = $derived(
    run.duration !== null ? formatDurationParts(run.duration) : null
  )
  let hasAnnotations = $derived(runSummaryHasLocalAnnotations(run))
  let annotationSummary = $derived.by(() => {
    const parts: string[] = []
    if ((run.localTags?.length ?? 0) > 0) {
      parts.push(run.localTags!.join(', '))
    } else if (hasNonEmptyLocalNote(run.localNote)) {
      parts.push('note')
    }
    if ((run.taggedCaseCount ?? 0) > 0) {
      parts.push(`[${run.taggedCaseCount!.toLocaleString()} tagged]`)
    }
    return parts.join(' ')
  })
  let nonComparable = $derived(compareMode && !isBase && !comparable)
  let compareDisabledByLimit = $derived(
    compareMode && !isBase && !checked && comparable && compareLimitReached
  )
  const compareLimitTooltip = `Compare limit reached (${MAX_COMPARE_RUNS} runs)`
  let hasMetaRow = $derived(
    nonComparable || matchingCaseCount !== undefined || hasAnnotations
  )
  let effectiveColor = $derived(
    runColor ?? defaultEvalRunColor(run.id, themeSignal.value, run.model)
  )
  let colorTarget = $derived(
    resolveEvalColorTarget({
      runID: run.id,
      model: run.model,
      fallbackIdentityName,
      displayName: resolvedName,
    })
  )
  let resolvedSelected = $derived(compareMode ? checked : selected)

  function handleCardClick(id: string) {
    if (compareMode) {
      if (
        (isBase && !canUncheckBase) ||
        nonComparable ||
        compareDisabledByLimit
      ) {
        return
      }
      onToggleCompare?.(id)
      return
    }
    onclick?.(id)
  }

  function handleModifiedCardClick(id: string, event: MouseEvent) {
    if (compareMode) {
      handleCardClick(id)
      return
    }
    if (
      !selected &&
      comparable &&
      onStartCompare &&
      (event.metaKey || event.ctrlKey || event.shiftKey)
    ) {
      onStartCompare(id)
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
          ? canUncheckBase
            ? 'Uncheck base run'
            : 'Active base run'
          : nonComparable
            ? 'No shared test cases'
            : compareDisabledByLimit
              ? compareLimitTooltip
              : `Compare ${resolvedName}`}
      >
        <Checkbox
          label={isBase
            ? `${resolvedName} (base run)`
            : nonComparable
              ? `${resolvedName} (no shared test cases)`
              : `Compare ${resolvedName}`}
          checked={isBase || checked}
          disabled={(isBase && !canUncheckBase) ||
            nonComparable ||
            compareDisabledByLimit}
          color={nonComparable || compareDisabledByLimit
            ? undefined
            : effectiveColor}
          onchange={() => {
            if (
              (!isBase || canUncheckBase) &&
              !nonComparable &&
              !compareDisabledByLimit
            ) {
              onToggleCompare?.(run.id)
            }
          }}
        />
      </span>
    {:else if !selected && comparable && onStartCompare}
      <span
        class="eval-run-card__hover-compare"
        title={`Compare ${resolvedName}`}
      >
        <span class="eval-run-card__hover-glyph" aria-hidden="true">
          <EvalFamilyIcon
            model={run.model}
            color={effectiveColor}
            fallbackDot
            size={14}
          />
        </span>
        <span class="eval-run-card__hover-checkbox">
          <Checkbox
            label={`Compare ${resolvedName}`}
            checked={false}
            color={effectiveColor}
            onclick={event => event.stopPropagation()}
            onchange={() => onStartCompare(run.id)}
          />
        </span>
      </span>
    {:else}
      <GraphColorPicker
        scope={colorTarget.scope}
        identity={colorTarget.identity}
        label={colorTarget.label}
        color={effectiveColor}
        compact
        anchor="inward"
        tooltipPosition="right"
      >
        {#snippet glyph(swatchColor)}
          <EvalFamilyIcon
            model={run.model}
            color={swatchColor}
            fallbackDot
            size={14}
          />
        {/snippet}
      </GraphColorPicker>
    {/if}
  </div>
{/snippet}

{#snippet titleWithBase()}
  <span class="eval-run-card__title-wrap">
    <span class="min-w-0 truncate">{resolvedName}</span>
    {#if compareMode && isBase}
      <span class="eval-run-card__base-tag text-secondary">· base</span>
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

{#snippet cardMeta()}
  <span class="eval-run-card__meta-row">
    {#if nonComparable}
      {@render nonComparableCue()}
    {:else if matchingCaseCount !== undefined}
      {@render matchingSummary()}
    {/if}
    {#if hasAnnotations && annotationSummary}
      <span
        class="eval-run-card__annotations"
        aria-label={`Local annotations: ${annotationSummary}`}
        title={annotationSummary}
      >
        <HugeiconsIcon
          icon={Tag01Icon}
          size={12}
          strokeWidth={1.6}
          class="shrink-0"
          aria-hidden="true"
        />
        <span class="min-w-0 truncate">{annotationSummary}</span>
      </span>
    {/if}
  </span>
{/snippet}

{#snippet setBaseAction()}
  <button
    type="button"
    class="eval-run-card__inline-action eval-run-card__set-base"
    aria-label="Set as base"
    disabled={!canSetBase}
    title={!canSetBase ? 'Loading run details…' : undefined}
    onclick={event => {
      event.stopPropagation()
      if (!canSetBase) return
      onSetBase?.(run.id)
    }}
  >
    <span aria-hidden="true">·</span>
    <span>Set as base</span>
  </button>
{/snippet}

<!-- Passive hover wrapper complements SignalCard's interactive button -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="eval-run-card"
  class:eval-run-card--dimmed={nonComparable}
  data-run-id={run.id}
  data-hovered={hovered ? 'true' : undefined}
  onpointerenter={() => onpointerenter?.(run.id)}
  onpointerleave={() => onpointerleave?.(run.id)}
>
  <SignalCard
    id={run.id}
    selected={resolvedSelected}
    disabled={nonComparable}
    title={resolvedName}
    titleContent={compareMode && isBase ? titleWithBase : undefined}
    action={cardAction}
    trailingAction={compareMode && checked && !isBase && onSetBase
      ? setBaseAction
      : undefined}
    meta={hasMetaRow ? cardMeta : undefined}
    dateEnd={durationParts ? durationSummary : undefined}
    onclick={handleCardClick}
    onModifiedClick={handleModifiedCardClick}
  >
    {#snippet badge()}
      <span
        class="badge-count pl-2"
        class:text-error={badgeIsError}
        title={badgeTitle}
      >
        {badgeText}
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

  .eval-run-card[data-hovered='true'] :global(.signal-row:not(:disabled)) {
    --item-state-bg: var(--item-hover-bg);
  }

  .eval-run-card--dimmed :global(.signal-row__title),
  .eval-run-card--dimmed :global(.text-base-content),
  .eval-run-card--dimmed :global(.text-secondary) {
    color: var(--color-subtle);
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

  .eval-run-card__hover-compare {
    @apply relative inline-grid size-6 shrink-0 items-center justify-center;
  }

  .eval-run-card__hover-glyph,
  .eval-run-card__hover-checkbox {
    grid-area: 1 / 1;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    transition:
      opacity 150ms ease-out,
      transform 150ms ease-out;
  }

  .eval-run-card__hover-glyph {
    @apply pointer-events-none shrink-0;
    opacity: 0;
    transform: scale(0.6);
  }

  @media (hover: hover) {
    .eval-run-card__hover-glyph {
      opacity: 1;
      transform: scale(1);
    }

    .eval-run-card__hover-checkbox {
      opacity: 0;
      transform: scale(0.75);
      pointer-events: none;
    }

    .eval-run-card:hover .eval-run-card__hover-glyph,
    .eval-run-card:focus-within .eval-run-card__hover-glyph {
      opacity: 0;
      transform: scale(0.6);
    }

    .eval-run-card:hover .eval-run-card__hover-checkbox,
    .eval-run-card:focus-within .eval-run-card__hover-checkbox {
      opacity: 1;
      transform: scale(1);
      pointer-events: auto;
    }
  }

  .eval-run-card__checkbox :global(.selection-checkbox__circle) {
    animation: eval-checkbox-grow 150ms ease-out;
  }

  @keyframes eval-checkbox-grow {
    from {
      transform: scale(0.5);
    }
    to {
      transform: scale(1);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .eval-run-card__checkbox :global(.selection-checkbox__circle),
    .eval-run-card__hover-glyph,
    .eval-run-card__hover-checkbox {
      animation: none;
      transition: none;
    }
  }

  .eval-run-card__title-wrap {
    @apply inline-flex min-w-0 max-w-full items-center gap-1.5;
  }

  .eval-run-card__cue {
    @apply text-xs font-normal;
    color: var(--color-subtle);
  }

  .eval-run-card__meta-row {
    @apply flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5;
  }

  .eval-run-card__annotations {
    @apply inline-flex min-w-0 items-center gap-1 text-xs font-normal;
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

  .badge-count.text-error {
    color: var(--color-error);
  }

  .eval-run-card__base-tag {
    @apply shrink-0 text-sm leading-none font-normal text-secondary;
  }

  .eval-run-card__inline-action {
    @apply inline-flex h-6 shrink-0 cursor-pointer items-center gap-1 rounded-full border-0 px-2 text-sm leading-none font-normal whitespace-nowrap;
    background: transparent;
    color: var(--color-base-content);
    transition:
      opacity 120ms ease,
      color 120ms ease,
      background-color 120ms ease;
  }

  .eval-run-card__inline-action:disabled {
    cursor: default;
  }

  .eval-run-card__inline-action:not(:disabled):hover,
  .eval-run-card__inline-action:focus-visible {
    color: var(--color-base-content);
    background: color-mix(in oklab, var(--color-base-content) 8%, transparent);
  }

  @media (hover: hover) {
    .eval-run-card__inline-action {
      opacity: 0;
      pointer-events: none;
    }

    .eval-run-card:hover .eval-run-card__inline-action,
    .eval-run-card:focus-within .eval-run-card__inline-action,
    .eval-run-card__inline-action:focus-visible {
      opacity: 1;
      pointer-events: auto;
    }

    .eval-run-card:hover .eval-run-card__inline-action:disabled,
    .eval-run-card:focus-within .eval-run-card__inline-action:disabled {
      opacity: 0.45;
    }
  }
</style>
