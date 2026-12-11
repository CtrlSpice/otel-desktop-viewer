<script lang="ts">
  import DetailStack from '@/components/shared/Detail/DetailStack.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import LoadingStatus from '@/components/shared/LoadingStatus.svelte'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import type {
    EvalDatasetCaseOutcome,
    EvalDatasetCaseOutcomes,
    EvalOverviewCase,
  } from '@/types/eval-types'
  import {
    formatEvalCompactDuration,
    type EvalCurrencyMode,
  } from '../eval-format'
  import {
    EVAL_OVERVIEW_METRIC_HELP,
    formatOutcomeVerdict,
    formatOverviewCost,
    formatOverviewPercent,
    overviewCaseDisplayTitle,
  } from '../eval-overview'
  import '../eval-steps.css'

  type Props = {
    selectedCaseKey: string | null
    overviewCase: EvalOverviewCase | null
    caseOutcomes: EvalDatasetCaseOutcomes | null
    loading: boolean
    error: string | null
    currencyMode: EvalCurrencyMode
    runColors: ReadonlyMap<string, string>
    runDisplayNames: ReadonlyMap<string, string>
    onInspectOutcome: (runID: string, caseID: string) => void
    onRetry?: () => void
  }

  let {
    selectedCaseKey,
    overviewCase,
    caseOutcomes,
    loading,
    error,
    currencyMode,
    runColors,
    runDisplayNames,
    onInspectOutcome,
    onRetry,
  }: Props = $props()

  let caseTitle = $derived.by(() => {
    if (caseOutcomes) return overviewCaseDisplayTitle(caseOutcomes)
    if (overviewCase) return overviewCaseDisplayTitle(overviewCase)
    return 'Case'
  })

  let sourceCaseID = $derived(
    caseOutcomes?.sourceCaseID ?? overviewCase?.sourceCaseID ?? null
  )

  let powText = $derived(
    overviewCase ? formatOverviewPercent(overviewCase.passPowK) : ''
  )
  let powLabel = $derived(
    overviewCase && overviewCase.evaluatedRunCount > 0
      ? `${overviewCase.passedAllRuns}/${overviewCase.evaluatedRunCount}`
      : undefined
  )

  let at1Text = $derived(
    overviewCase ? formatOverviewPercent(overviewCase.passAt1) : ''
  )
  let at1Label = $derived(
    overviewCase && overviewCase.totalTrials > 0
      ? `${overviewCase.passedTrials}/${overviewCase.totalTrials} trials`
      : undefined
  )

  let costText = $derived(
    overviewCase
      ? formatOverviewCost(
          overviewCase.meanCost,
          overviewCase.costCurrency,
          currencyMode
        )
      : ''
  )

  let durationText = $derived(
    overviewCase?.meanDuration !== null &&
      overviewCase?.meanDuration !== undefined
      ? formatEvalCompactDuration(overviewCase.meanDuration)
      : ''
  )

  let outcomes = $derived(caseOutcomes?.outcomes ?? [])
  let runBadgeCount = $derived(
    caseOutcomes ? outcomes.length : (overviewCase?.runCount ?? 0)
  )

  async function copyCaseJSON(): Promise<string> {
    const payload = {
      canonicalCaseKey:
        caseOutcomes?.canonicalCaseKey ??
        overviewCase?.canonicalCaseKey ??
        null,
      sourceCaseID,
      caseName: caseOutcomes?.caseName ?? overviewCase?.caseName ?? null,
      passPowK: overviewCase?.passPowK ?? null,
      passAt1: overviewCase?.passAt1 ?? null,
      passAtK: overviewCase?.passAtK ?? null,
      meanCost: overviewCase?.meanCost ?? null,
      costCurrency: overviewCase?.costCurrency ?? null,
      meanDuration:
        overviewCase?.meanDuration !== null &&
        overviewCase?.meanDuration !== undefined
          ? overviewCase.meanDuration.toString()
          : null,
      outcomes: outcomes.map(item => ({
        runID: item.runID,
        runName: item.runName,
        model: item.model,
        caseID: item.caseID,
        trialCount: item.trialCount,
        passedTrials: item.passedTrials,
        failedTrials: item.failedTrials,
        errorTrials: item.errorTrials,
        ungradedTrials: item.ungradedTrials,
        cost: item.cost,
        costCurrency: item.costCurrency,
        duration: item.duration !== null ? item.duration.toString() : null,
        firstErrorMessage: item.firstErrorMessage,
      })),
    }
    return JSON.stringify(payload, null, 2)
  }

  function outcomeLabel(item: EvalDatasetCaseOutcome): string {
    return runDisplayNames.get(item.runID) ?? item.runName
  }
</script>

<div class="eval-detail-panel">
  {#if !selectedCaseKey || (!overviewCase && !caseOutcomes && !loading && !error)}
    <p class="eval-details__empty">
      Select a test case in Hardest cases to inspect outcomes across runs.
    </p>
  {:else}
    {#snippet topActions()}
      <ValueCopyButton
        label={caseTitle}
        tooltip={`Copy ${caseTitle} JSON`}
        loadText={copyCaseJSON}
        sourceKey={selectedCaseKey}
      />
    {/snippet}

    {#snippet caseSummarySection()}
      <DetailBubble
        label={caseTitle}
        layoutKey="OverviewCase"
        action={topActions}
        initialOpen={true}
      >
        <table
          class="detail-fields w-full"
          aria-label="Test case overview fields"
        >
          <tbody>
            <DetailProperty
              fieldName="source_case_id"
              fieldType="string"
              fieldValue={sourceCaseID ?? ''}
              showType={true}
              hidden={!sourceCaseID}
              sourceKey={selectedCaseKey}
            />
            <DetailProperty
              fieldName="pass^k"
              fieldType="enum"
              showType={false}
              labelTooltip={EVAL_OVERVIEW_METRIC_HELP.passPowK}
              fieldValue={powText}
              valueLabel={powLabel}
              copyValue={powLabel ? `${powText} (${powLabel})` : powText}
              hidden={!powText}
              sourceKey={selectedCaseKey}
            />
            <DetailProperty
              fieldName="pass@1"
              fieldType="enum"
              showType={false}
              labelTooltip={EVAL_OVERVIEW_METRIC_HELP.passAt1}
              fieldValue={at1Text}
              valueLabel={at1Label}
              copyValue={at1Label ? `${at1Text} (${at1Label})` : at1Text}
              hidden={!at1Text}
              sourceKey={selectedCaseKey}
            />
            <DetailProperty
              fieldName="cost"
              fieldType="enum"
              showType={false}
              fieldValue={costText}
              valueLabel="mean"
              copyValue={`${costText} (mean)`}
              hidden={!costText}
              sourceKey={selectedCaseKey}
            />
            <DetailProperty
              fieldName="duration"
              fieldType="enum"
              showType={false}
              fieldValue={durationText}
              valueLabel="mean"
              copyValue={`${durationText} (mean)`}
              hidden={!durationText}
              sourceKey={selectedCaseKey}
            />
          </tbody>
        </table>
      </DetailBubble>
    {/snippet}

    {#snippet runsCountSuffix()}
      <span class="badge-count shrink-0 text-sm tabular-nums">
        [{runBadgeCount}]
      </span>
    {/snippet}

    {#snippet runsSection()}
      <DetailBubble
        label="Runs"
        layoutKey="OverviewRuns"
        labelSuffix={runsCountSuffix}
        initialOpen={true}
      >
        {#if error}
          <div
            class="flex items-center justify-between gap-2 px-4 py-2 text-xs text-error"
            role="alert"
          >
            <span class="min-w-0 truncate">{error}</span>
            {#if onRetry}
              <button
                type="button"
                class="btn btn-ghost btn-xs font-normal"
                onclick={onRetry}
              >
                Retry
              </button>
            {/if}
          </div>
        {/if}

        {#if loading && outcomes.length === 0}
          <div class="px-4 py-3">
            <LoadingStatus pending label="Loading outcomes across runs…" />
          </div>
        {:else if outcomes.length === 0}
          {#if !error}
            <p class="eval-details__empty">
              No run outcomes recorded for this case.
            </p>
          {/if}
        {:else}
          <div
            class="eval-overview-runs"
            role="list"
            aria-label="Per-run case outcomes"
          >
            {#each outcomes as item (item.runID)}
              {@const verdict = formatOutcomeVerdict(item)}
              {@const itemCost = formatOverviewCost(
                item.cost,
                item.costCurrency,
                currencyMode
              )}
              {@const label = outcomeLabel(item)}
              <div role="listitem">
                <button
                  type="button"
                  class="eval-overview-run-row item-state"
                  data-overview-outcome-run-id={item.runID}
                  onclick={() => onInspectOutcome(item.runID, item.caseID)}
                >
                  <div class="eval-overview-run-row__top">
                    <span class="eval-overview-run-row__run">
                      <span
                        class="eval-overview-run-color"
                        style:background={runColors.get(item.runID) ??
                          'var(--color-primary)'}
                        aria-hidden="true"
                      ></span>
                      <span class="min-w-0 truncate" title={label}>
                        {label}
                      </span>
                    </span>

                    <span class="eval-overview-run-row__meta tabular-nums">
                      <span class="eval-overview-run-row__verdict">
                        <span
                          class="eval-semantic-dot eval-semantic-dot--{verdict.dot}"
                          aria-hidden="true"
                        ></span>
                        <span>{verdict.text}</span>
                      </span>
                      {#if itemCost}
                        <span class="text-subtle">{itemCost}</span>
                      {/if}
                    </span>
                  </div>
                  {#if item.firstErrorMessage}
                    <p
                      class="eval-overview-run-row__err"
                      title={item.firstErrorMessage}
                    >
                      {item.firstErrorMessage}
                    </p>
                  {/if}
                </button>
              </div>
            {/each}
          </div>
        {/if}
      </DetailBubble>
    {/snippet}

    <DetailStack
      label="Dataset case overview"
      storageKey="eval-overview-detail-section-sizes"
      defaultWeights={{ OverviewCase: 0.5, OverviewRuns: 0.5 }}
      sections={[
        { id: 'overview-case', content: caseSummarySection },
        { id: 'overview-runs', content: runsSection },
      ]}
    />
  {/if}
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-detail-panel {
    @apply flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-base-100;
  }

  .eval-details__empty {
    @apply p-4 text-sm;
    color: var(--color-subtle);
  }

  .eval-detail-panel
    :global(
      [data-detail-section='overview-case']
        > details
        > .detail-bubble__heading
        .detail-bubble__title-row
        > .truncate
    ) {
    color: var(--color-base-content);
    flex: 0 1 auto;
    min-width: 0;
  }

  .eval-overview-runs {
    @apply flex min-w-0 flex-col gap-0.5 py-1;
  }

  .eval-overview-run-row {
    @apply flex w-full cursor-pointer flex-col gap-0.5 rounded-xl px-3 py-2 text-left text-sm text-base-content;
  }

  .eval-overview-run-row__top {
    @apply flex min-w-0 items-center justify-between gap-3;
  }

  .eval-overview-run-row__run {
    @apply flex min-w-0 items-center gap-2 text-base-content;
  }

  .eval-overview-run-color {
    @apply size-2 shrink-0 rounded-full;
  }

  .eval-overview-run-row__meta {
    @apply flex shrink-0 items-center gap-2.5 text-xs whitespace-nowrap;
  }

  .eval-overview-run-row__verdict {
    @apply inline-flex items-center gap-1.5 text-base-content;
  }

  .eval-semantic-dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .eval-semantic-dot--pass {
    background: var(--eval-pass-color);
  }

  .eval-semantic-dot--warn {
    background: var(--color-warning);
  }

  .eval-semantic-dot--fail {
    background: var(--color-error);
  }

  .eval-semantic-dot--none {
    border: 1px solid var(--color-subtle);
  }

  .eval-overview-run-row__err {
    @apply m-0 truncate pl-4 text-xs text-error;
  }
</style>
