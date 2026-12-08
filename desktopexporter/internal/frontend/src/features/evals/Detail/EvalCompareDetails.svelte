<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    Download01Icon,
    GitCompareIcon,
    PaintBucketIcon,
  } from '@hugeicons/core-free-icons'
  import PaneHeader from '@/components/shared/Layout/PaneHeader.svelte'
  import IconButton from '@/components/shared/IconButton.svelte'
  import Identifier from '@/components/shared/Identifier.svelte'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import AttributeValueView from '@/components/shared/Detail/AttributeValue.svelte'
  import GraphColorPicker from '@/components/shared/Visuals/GraphColorPicker.svelte'
  import {
    attributeValueCopy,
    structuredValueText,
  } from '@/components/shared/Detail/detail-value'
  import { createRead } from '@/services/reads'
  import { isPlainLeftClick, itemHref, navigateToItem } from '@/route'
  import { detailPanel } from '@/state/detail-panel.svelte'
  import { themeSignal } from '@/state/theme.svelte'
  import {
    evalRunDisplayName,
    evalRunDisplayNames,
    evalRunModelQualifier,
    formatCompareRunTitle,
  } from '../eval-format'
  import {
    EVAL_COLOR_SCOPE,
    defaultEvalRunColor,
    evalComparisonDownloadFilename,
    formatCostDelta,
    formatCountDelta,
    formatDurationDelta,
    formatTokenDelta,
    serializeEvalComparisonJSON,
    type EvalCompareCaseEntry,
    type EvalCompareModel,
    type EvalCompareRow,
    type EvalDeltaBadge,
  } from '../eval-compare'

  type CompareDetailState = {
    readonly model: EvalCompareModel
    readonly row: EvalCompareRow
  }

  type Props = {
    model: EvalCompareModel | null
    row: EvalCompareRow | null
    runColors: ReadonlyMap<string, string>
    loading?: boolean
    error?: string | null
    showRunBackdrops?: boolean
  }

  let {
    model,
    row,
    runColors,
    loading = false,
    error = null,
    showRunBackdrops = $bindable(true),
  }: Props = $props()

  // Retain the last valid compared case across refreshes so Copy and Download
  // always serialize the comparison currently shown in the pane.
  let displayedState = $state.raw<CompareDetailState | null>(
    untrack(() => (model && row ? { model, row } : null))
  )

  $effect.pre(() => {
    if (model && row) {
      displayedState = { model, row }
    } else if (!loading) {
      displayedState = null
    }
  })

  const downloadRead = createRead<void>({
    group: null,
    errorMessage: 'Download failed',
  })

  $effect(() => {
    void displayedState
    downloadRead.clear()
  })

  function colorForRun(runID: string): string {
    return runColors.get(runID) ?? defaultEvalRunColor(runID, themeSignal.value)
  }

  const loadComparisonJSON = $derived.by(() => {
    const current = displayedState
    return current
      ? async (signal: AbortSignal) => {
          signal.throwIfAborted()
          return serializeEvalComparisonJSON(current.model, current.row)
        }
      : undefined
  })

  async function downloadComparison() {
    const current = displayedState
    if (!current || downloadRead.pending) return
    await downloadRead.load(async signal => {
      signal.throwIfAborted()
      const text = serializeEvalComparisonJSON(current.model, current.row)
      signal.throwIfAborted()
      if (displayedState !== current) return
      const blob = new Blob([text], { type: 'application/json' })
      const objectURL = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = objectURL
      anchor.download = evalComparisonDownloadFilename(current.row)
      try {
        document.body.append(anchor)
        anchor.click()
      } finally {
        anchor.remove()
        setTimeout(() => URL.revokeObjectURL(objectURL), 1000)
      }
    })
  }

  let runDisplayNames = $derived(
    displayedState
      ? evalRunDisplayNames(displayedState.model.runs)
      : new Map<string, string>()
  )

  function labelForRun(run: {
    readonly id: string
    readonly name: string
    readonly model: string | null
  }): string {
    return runDisplayNames.get(run.id) ?? evalRunDisplayName(run)
  }

  let erroredRuns = $derived.by(() => {
    const current = displayedState
    if (!current) return []
    const out: {
      readonly runID: string
      readonly name: string
      readonly modelLabel: string | null
      readonly isBase: boolean
      readonly messages: readonly string[]
    }[] = []
    for (const run of current.model.runs) {
      const entry = current.row.entriesByRunID.get(run.id)
      if (!entry || entry.errorMessages.length === 0) continue
      out.push({
        runID: run.id,
        name: labelForRun(run),
        modelLabel: evalRunModelQualifier(run),
        isBase: run.id === current.model.baseRun.id,
        messages: entry.errorMessages,
      })
    }
    return out
  })

  let outputEntries = $derived.by(() => {
    const current = displayedState
    if (!current) return []
    const out: {
      readonly runID: string
      readonly name: string
      readonly modelLabel: string | null
      readonly isBase: boolean
      readonly entry: EvalCompareCaseEntry
    }[] = []
    for (const run of current.model.runs) {
      const entry = current.row.entriesByRunID.get(run.id)
      if (!entry || entry.outputs.length === 0) continue
      out.push({
        runID: run.id,
        name: labelForRun(run),
        modelLabel: evalRunModelQualifier(run),
        isBase: run.id === current.model.baseRun.id,
        entry,
      })
    }
    return out
  })

  const loadAllOutputsText = $derived.by(() => {
    const entries = outputEntries
    if (entries.length === 0) return undefined
    return async (signal: AbortSignal) => {
      signal.throwIfAborted()
      return entries
        .map(item => {
          const text = item.entry.outputs
            .map(o =>
              o.qualifier
                ? `${o.qualifier}: ${attributeValueCopy(o.value)}`
                : attributeValueCopy(o.value)
            )
            .join('\n')
          return `${item.name}: ${text}`
        })
        .join('\n\n')
    }
  })

  let stepGroups = $derived.by(() => {
    const current = displayedState
    if (!current) return []
    const groups: {
      readonly runID: string
      readonly name: string
      readonly modelLabel: string | null
      readonly isBase: boolean
      readonly entry: EvalCompareCaseEntry
    }[] = []
    for (const run of current.model.runs) {
      const entry = current.row.entriesByRunID.get(run.id)
      if (!entry || entry.steps.length === 0) continue
      groups.push({
        runID: run.id,
        name: labelForRun(run),
        modelLabel: evalRunModelQualifier(run),
        isBase: run.id === current.model.baseRun.id,
        entry,
      })
    }
    return groups
  })

  let totalStepsCount = $derived(
    stepGroups.reduce((sum, g) => sum + g.entry.steps.length, 0)
  )

  let totalStepErrorsCount = $derived(
    stepGroups.reduce((sum, g) => sum + g.entry.stepErrorCount, 0)
  )

  type MetricComparisonRow = {
    readonly runID: string
    readonly label: string
    readonly isBase: boolean
    readonly valueText: string
    readonly delta: EvalDeltaBadge | null
  }

  type MetricComparisonGroup = {
    readonly key: string
    readonly rows: readonly MetricComparisonRow[]
  }

  let metadataMetricGroups = $derived.by<MetricComparisonGroup[]>(() => {
    const current = displayedState
    if (!current) return []
    const { model: m, row: r } = current
    const baseEntry = r.entriesByRunID.get(m.baseRun.id) ?? null

    const buildRows = (
      pickValue: (entry: EvalCompareCaseEntry) => string | null,
      computeDelta: (
        base: EvalCompareCaseEntry,
        target: EvalCompareCaseEntry
      ) => EvalDeltaBadge | null
    ): MetricComparisonRow[] => {
      const rows: MetricComparisonRow[] = []
      for (const run of m.runs) {
        const entry = r.entriesByRunID.get(run.id)
        if (!entry) continue
        const val = pickValue(entry)
        if (!val) continue
        const isBase = run.id === m.baseRun.id
        rows.push({
          runID: run.id,
          label: labelForRun(run),
          isBase,
          valueText: val,
          delta: !isBase && baseEntry ? computeDelta(baseEntry, entry) : null,
        })
      }
      return rows
    }

    const groups: MetricComparisonGroup[] = []

    const durationRows = buildRows(
      e => e.durationText || null,
      (b, t) => formatDurationDelta(b.duration, t.duration)
    )
    if (durationRows.length > 0) {
      groups.push({ key: 'duration', rows: durationRows })
    }

    const toolRows = buildRows(
      e =>
        e.toolCallCount > 0 || e.hasToolError ? String(e.toolCallCount) : null,
      (b, t) => formatCountDelta(b.toolCallCount, t.toolCallCount)
    )
    if (toolRows.length > 0) {
      groups.push({ key: 'Tool calls', rows: toolRows })
    }

    const tokenRows = buildRows(
      e => e.totalTokensText,
      (b, t) => formatTokenDelta(b.totalTokens, t.totalTokens)
    )
    if (tokenRows.length > 0) {
      groups.push({ key: 'total_tokens', rows: tokenRows })
    }

    const costRows = buildRows(
      e => e.costText,
      (b, t) =>
        formatCostDelta(
          b.cost,
          b.costCurrency,
          t.cost,
          t.costCurrency,
          m.currencyMode
        )
    )
    if (costRows.length > 0) {
      groups.push({ key: 'cost', rows: costRows })
    }

    return groups
  })

  let traceIDRows = $derived.by(() => {
    const current = displayedState
    if (!current) return []
    const out: {
      readonly runID: string
      readonly label: string
      readonly modelLabel: string | null
      readonly isBase: boolean
      readonly traceID: string
      readonly origin: 'experiment' | null
    }[] = []
    for (const run of current.model.runs) {
      const entry = current.row.entriesByRunID.get(run.id)
      const resultTraceID = entry?.traceID ?? null
      const experimentTraceID = !resultTraceID
        ? (run.traceID?.trim() ?? null)
        : null
      const traceID = resultTraceID ?? experimentTraceID
      if (!traceID) continue
      out.push({
        runID: run.id,
        label: labelForRun(run),
        modelLabel: evalRunModelQualifier(run),
        isBase: run.id === current.model.baseRun.id,
        traceID,
        origin: resultTraceID ? null : 'experiment',
      })
    }
    return out
  })

  function openTrace(event: MouseEvent, traceID: string) {
    if (!isPlainLeftClick(event)) return
    event.preventDefault()
    detailPanel.reveal()
    navigateToItem('traces', traceID, 'push')
  }
</script>

{#snippet renderCompareRunLabel(
  name: string,
  modelLabel: string | null,
  isBase: boolean,
  className: string,
  modelClass: string = 'text-subtle',
  prefix: string | null = null
)}
  <span
    class={className}
    title={formatCompareRunTitle(name, modelLabel, isBase, prefix)}
  >
    {#if prefix}<span class="shrink-0 {modelClass}">{prefix} ·</span>{/if}<span
      class="min-w-0 truncate"
    >
      {name}
    </span>{#if modelLabel}<span class="shrink-0 {modelClass}">
        · {modelLabel}
      </span>{/if}{#if isBase}<span class="shrink-0 text-secondary">
        · base
      </span>{/if}
  </span>
{/snippet}

<div
  class="eval-compare-details"
  class:eval-compare-details--plain={!showRunBackdrops}
>
  {#if !displayedState}
    <PaneHeader
      pill
      mode="title"
      title="Details"
      ariaLabel="Evaluation comparison details"
    />
    {#if error}
      <p class="eval-compare-details__empty text-error" role="alert">
        {error}
      </p>
    {:else}
      <p class="eval-compare-details__empty">
        Select a test case to compare run details
      </p>
    {/if}
  {:else}
    {@const active = displayedState}
    <PaneHeader
      pill
      mode="title"
      title={active.row.name}
      ariaLabel="Evaluation comparison details"
    >
      {#snippet leading()}
        <HugeiconsIcon
          icon={GitCompareIcon}
          size={16}
          strokeWidth={1.5}
          aria-hidden="true"
        />
      {/snippet}

      {#snippet metaRight()}
        <div
          class="header-icon-controls"
          role="group"
          aria-label="Comparison detail actions"
        >
          <button
            type="button"
            class="header-icon-button item-state tooltip tooltip-left"
            class:text-primary={showRunBackdrops}
            aria-pressed={showRunBackdrops}
            aria-label={showRunBackdrops
              ? 'Hide run colour backdrops'
              : 'Show run colour backdrops'}
            data-tip={showRunBackdrops
              ? 'Hide run colour backdrops'
              : 'Show run colour backdrops'}
            onclick={() => {
              showRunBackdrops = !showRunBackdrops
            }}
          >
            <HugeiconsIcon
              icon={PaintBucketIcon}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          </button>
          <ValueCopyButton
            label="comparison"
            tooltip="Copy comparison JSON"
            loadText={loadComparisonJSON}
            sourceKey={active}
          />
          <IconButton
            label="Download comparison"
            tooltip="Download comparison JSON"
            aria-busy={downloadRead.pending}
            aria-disabled={downloadRead.pending}
            disabled={!displayedState}
            onclick={() => void downloadComparison()}
          >
            <HugeiconsIcon
              icon={Download01Icon}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          </IconButton>
        </div>
      {/snippet}
    </PaneHeader>

    {#if downloadRead.error}
      <p class="px-4 pt-2 text-xs text-error" role="alert">
        {downloadRead.error}
      </p>
    {/if}

    <div class="eval-compare-details__scroll">
      {#if active.model.graders.length > 0}
        <div class="eval-compare-details__section">
          {#each active.model.graders as graderName (graderName)}
            <div
              class="detail-property__group"
              role="group"
              aria-label={`${graderName} comparison`}
            >
              <div class="detail-property__header">
                <div class="detail-property__heading">
                  <span class="detail-property__key">{graderName}</span>
                </div>
              </div>
              <div class="compare-grade-list">
                {#each active.model.runs as run (run.id)}
                  {@const entry = active.row.entriesByRunID.get(run.id)}
                  {@const isBase = run.id === active.model.baseRun.id}
                  {@const runLabel = labelForRun(run)}
                  {@const modelLabel = evalRunModelQualifier(run)}
                  {@const cell = entry?.graderCells.get(graderName)}
                  {@const explanation =
                    entry?.graderExplanations.get(graderName) ?? null}
                  {@const delta = entry?.graderDeltas.get(graderName) ?? null}
                  <div
                    class="compare-grade-item"
                    style:--run-color={colorForRun(run.id)}
                  >
                    <div class="compare-grade-head">
                      <GraphColorPicker
                        scope={EVAL_COLOR_SCOPE}
                        identity={run.id}
                        label={`Colour for ${runLabel}`}
                        color={colorForRun(run.id)}
                        compact
                      />
                      {@render renderCompareRunLabel(
                        runLabel,
                        modelLabel,
                        isBase,
                        'compare-run-name'
                      )}
                      <span class="compare-verdict">
                        {#if !entry || !cell || (!cell.valueText && !cell.qualifier)}
                          <span class="text-xs text-muted">
                            {entry ? 'No grade' : 'Not in run'}
                          </span>
                        {:else}
                          {#if !isBase && delta}
                            <span class="delta-badge delta-badge--{delta.tone}">
                              {delta.text}
                            </span>
                          {/if}
                          <span class="compare-verdict__score">
                            {#if cell.dot !== 'none'}
                              <span
                                class="eval-dot eval-dot--{cell.dot}"
                                aria-hidden="true"
                              ></span>
                            {/if}
                            <span>
                              {cell.valueText}{#if cell.qualifier}{cell.valueText
                                  ? ` ${cell.qualifier}`
                                  : cell.qualifier}{/if}
                            </span>
                          </span>
                        {/if}
                      </span>
                    </div>
                    {#if explanation}
                      <p class="grade-explanation">{explanation}</p>
                    {/if}
                  </div>
                {/each}
              </div>
            </div>
          {/each}
        </div>
      {/if}

      {#if erroredRuns.length > 0}
        <div
          class="detail-property__group"
          role="group"
          aria-label="error_message"
        >
          <div class="detail-property__header">
            <div class="detail-property__heading">
              <span class="detail-property__key">error_message</span>
            </div>
          </div>
          <div class="compare-error-list">
            {#each erroredRuns as errRun (errRun.runID)}
              <div
                class="compare-error-row"
                style:--run-color={colorForRun(errRun.runID)}
              >
                <div class="compare-error-row__head">
                  <GraphColorPicker
                    scope={EVAL_COLOR_SCOPE}
                    identity={errRun.runID}
                    label={`Colour for ${errRun.name}`}
                    color={colorForRun(errRun.runID)}
                    compact
                  />
                  {@render renderCompareRunLabel(
                    errRun.name,
                    errRun.modelLabel,
                    errRun.isBase,
                    'compare-error-row__name'
                  )}
                  <div class="compare-error-row__copy">
                    <ValueCopyButton
                      label={`${errRun.name} error_message`}
                      tooltip="Copy error_message"
                      text={errRun.messages.join('\n')}
                      sourceKey={`${errRun.runID}:${active.row.caseID}:error`}
                      contextual
                    />
                  </div>
                </div>
                {#each errRun.messages as msg, idx (`${errRun.runID}-${idx}`)}
                  <div class="compare-error-row__body">
                    <span class="compare-error-row__dot" aria-hidden="true"
                    ></span>
                    <span class="compare-error-row__msg">{msg}</span>
                  </div>
                {/each}
              </div>
            {/each}
          </div>
        </div>
      {/if}

      {#if outputEntries.length > 0}
        <div
          class="detail-property__group"
          role="group"
          aria-label="output comparison"
        >
          <div class="detail-property__header">
            <div class="detail-property__heading">
              <span class="detail-property__key">output</span>
            </div>
            <ValueCopyButton
              label="compared outputs"
              tooltip="Copy compared outputs"
              loadText={loadAllOutputsText}
              sourceKey={active}
            />
          </div>
          <div class="stacked-outputs">
            {#each outputEntries as item (item.runID)}
              {@const singleText = item.entry.outputs
                .map(o =>
                  o.qualifier
                    ? `${o.qualifier}: ${attributeValueCopy(o.value)}`
                    : attributeValueCopy(o.value)
                )
                .join('\n')}
              <div
                class="stacked-output-card"
                style:--run-color={colorForRun(item.runID)}
              >
                <div class="stacked-output-card__head">
                  <GraphColorPicker
                    scope={EVAL_COLOR_SCOPE}
                    identity={item.runID}
                    label={`Colour for ${item.name}`}
                    color={colorForRun(item.runID)}
                    compact
                  />
                  {@render renderCompareRunLabel(
                    item.name,
                    item.modelLabel,
                    item.isBase,
                    'stacked-output-card__name'
                  )}
                  <div class="stacked-output-card__copy">
                    <ValueCopyButton
                      label={`${item.name} output`}
                      tooltip="Copy output"
                      text={singleText}
                      sourceKey={`${item.runID}:${active.row.caseID}`}
                      contextual
                    />
                  </div>
                </div>
                <div class="stacked-output-card__body">
                  {#each item.entry.outputs as outItem (outItem.id)}
                    {#if outItem.qualifier}
                      <div class="text-xs text-subtle">{outItem.qualifier}</div>
                    {/if}
                    <AttributeValueView
                      value={outItem.value}
                      path={`output-${item.runID}-${outItem.id}`}
                    />
                  {/each}
                </div>
              </div>
            {/each}
          </div>
        </div>
      {/if}

      {#if active.row.target}
        <div class="eval-compare-details__section">
          <table class="detail-fields w-full" aria-label="Test case target">
            <tbody>
              <DetailProperty
                fieldName="target"
                fieldType={active.row.target.kind}
                typedValue={active.row.target}
                jsonText={structuredValueText(active.row.target)}
                sourceKey={active}
              />
            </tbody>
          </table>
        </div>
      {/if}

      <div class="eval-compare-details__bubble">
        <DetailBubble
          label="Steps"
          initialOpen={false}
          disabled={totalStepsCount === 0}
        >
          {#snippet trailing()}
            {#if totalStepErrorsCount > 0}
              <span class="badge-count inline-flex items-center gap-1.5">
                <span class="eval-dot eval-dot--fail" aria-hidden="true"></span>
                <span>[{totalStepErrorsCount} err]</span>
              </span>
            {/if}
          {/snippet}

          <div class="steps-groups">
            {#each stepGroups as group (group.runID)}
              <div class="steps-run-group">
                <div class="steps-run-group__head">
                  <GraphColorPicker
                    scope={EVAL_COLOR_SCOPE}
                    identity={group.runID}
                    label={`Colour for ${group.name}`}
                    color={colorForRun(group.runID)}
                    compact
                  />
                  {@render renderCompareRunLabel(
                    group.name,
                    group.modelLabel,
                    group.isBase,
                    'steps-run-group__name'
                  )}
                  <span class="steps-run-group__count">
                    [{group.entry.steps.length}]
                  </span>
                </div>
                <div class="steps-run-group__rows">
                  {#each group.entry.steps as step (step.id)}
                    <div class="step-row">
                      <div class="step-row__main">
                        {#if step.hasError}
                          <span
                            class="eval-dot eval-dot--fail"
                            aria-label="Step error"
                          ></span>
                        {/if}
                        {#if step.repeatLabel}
                          <span class="step-row__kind">{step.repeatLabel}</span>
                        {/if}
                        <span class="step-row__name">{step.name}</span>
                        {#if step.kind}
                          <span class="step-row__kind">{step.kind}</span>
                        {/if}
                        {#if step.durationText}
                          <span class="step-row__duration">
                            {step.durationText}
                          </span>
                        {/if}
                      </div>
                      {#if step.errorMessage}
                        <div class="step-row__error">{step.errorMessage}</div>
                      {/if}
                    </div>
                  {/each}
                </div>
              </div>
            {/each}
          </div>
        </DetailBubble>
      </div>

      <div class="eval-compare-details__bubble">
        <DetailBubble
          label="Metadata"
          disabled={metadataMetricGroups.length === 0 &&
            traceIDRows.length === 0}
        >
          <div class="compare-metadata-fields">
            {#each metadataMetricGroups as group (group.key)}
              <div
                class="detail-property__card item-state"
                role="group"
                aria-label={group.key}
              >
                <div class="detail-property__header">
                  <div class="detail-property__heading">
                    <span class="detail-property__key">{group.key}</span>
                  </div>
                </div>
                <div class="detail-property__body">
                  <div class="metric-runs-list">
                    {#each group.rows as mRow (mRow.runID)}
                      <div class="metric-runs-row">
                        <GraphColorPicker
                          scope={EVAL_COLOR_SCOPE}
                          identity={mRow.runID}
                          label={`Colour for ${mRow.label}`}
                          color={colorForRun(mRow.runID)}
                          compact
                        />
                        <span class="metric-runs-row__val">
                          {mRow.valueText}{#if mRow.isBase}<span
                              class="text-secondary"
                            >
                              {' '}· base
                            </span>{/if}
                        </span>
                        {#if !mRow.isBase && mRow.delta}
                          <span
                            class="metric-runs-row__right delta-badge delta-badge--{mRow
                              .delta.tone}"
                          >
                            {mRow.delta.text}
                          </span>
                        {/if}
                      </div>
                    {/each}
                  </div>
                </div>
              </div>
            {/each}

            {#if traceIDRows.length > 0}
              <div
                class="detail-property__card item-state"
                role="group"
                aria-label="trace_id"
              >
                <div class="detail-property__header">
                  <div class="detail-property__heading">
                    <span class="detail-property__key">trace_id</span>
                  </div>
                </div>
                <div class="detail-property__body">
                  <div class="metric-runs-list">
                    {#each traceIDRows as tRow (tRow.runID)}
                      <div class="metric-runs-row">
                        <GraphColorPicker
                          scope={EVAL_COLOR_SCOPE}
                          identity={tRow.runID}
                          label={`Colour for ${tRow.label}`}
                          color={colorForRun(tRow.runID)}
                          compact
                        />
                        <a
                          class="trace-link"
                          href={itemHref('traces', tRow.traceID)}
                          title={tRow.traceID}
                          aria-label={`Open trace ${tRow.traceID}`}
                          onclick={event => openTrace(event, tRow.traceID)}
                        >
                          <Identifier value={tRow.traceID} />
                        </a>
                        {@render renderCompareRunLabel(
                          tRow.label,
                          tRow.modelLabel,
                          tRow.isBase,
                          'metric-runs-row__right metric-runs-row__run text-subtle',
                          'text-muted',
                          tRow.origin === 'experiment' ? 'experiment' : null
                        )}
                      </div>
                    {/each}
                  </div>
                </div>
              </div>
            {/if}
          </div>
        </DetailBubble>
      </div>

      <div class="eval-compare-details__bubble">
        <DetailBubble
          label="Input"
          initialOpen={false}
          disabled={!active.row.input}
        >
          {#snippet action()}
            {#if active.row.input}
              <ValueCopyButton
                label="input"
                tooltip="Copy input"
                text={attributeValueCopy(active.row.input)}
                sourceKey={active}
              />
            {/if}
          {/snippet}
          {#if active.row.input}
            <div class="compare-input-body">
              <AttributeValueView value={active.row.input} path="input" />
            </div>
          {/if}
        </DetailBubble>
      </div>
    </div>
  {/if}
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-compare-details {
    --eval-run-tint-pct: 6%;
    @apply flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-base-100;
  }

  :global(html[data-color-scheme='light']) .eval-compare-details {
    --eval-run-tint-pct: 5%;
  }

  .eval-compare-details__empty {
    @apply p-4 text-sm;
    color: var(--color-subtle);
  }

  .eval-compare-details__scroll {
    @apply flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto pt-1 pb-4;
    scrollbar-width: thin;
  }

  .eval-compare-details__section,
  .eval-compare-details__bubble {
    @apply min-w-0;
  }

  .detail-property__group {
    @apply relative min-w-0 py-2;
    padding-inline: var(--pane-inline-inset);
  }

  .detail-property__header {
    @apply flex min-h-5 min-w-0 items-center gap-2;
  }

  .detail-property__header > :global(.value-copy) {
    @apply ml-auto size-5 shrink-0 self-start;
  }

  .detail-property__heading {
    min-width: 0;
    flex: 1;
    overflow-wrap: anywhere;
  }

  .detail-property__key {
    @apply min-w-0 font-sans text-xs;
    color: var(--color-primary);
    overflow-wrap: anywhere;
  }

  .detail-property__type {
    color: var(--color-subtle);
  }

  .compare-grade-list,
  .stacked-outputs,
  .compare-error-list {
    @apply mt-1.5 flex flex-col gap-2;
  }

  .compare-grade-item,
  .stacked-output-card,
  .compare-error-row {
    --json-editor-background: transparent;
    border-radius: var(--radius-lg);
    background: color-mix(
      in srgb,
      var(--run-color) var(--eval-run-tint-pct),
      transparent
    );
    padding: 0.625rem 0.75rem;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    transition: background-color var(--motion-feedback-duration)
      var(--motion-settle-easing);
  }

  .compare-grade-item:hover,
  .compare-grade-item:focus-within,
  .stacked-output-card:hover,
  .stacked-output-card:focus-within,
  .compare-error-row:hover,
  .compare-error-row:focus-within {
    background: color-mix(
      in srgb,
      var(--run-color) calc(var(--eval-run-tint-pct) + 4%),
      transparent
    );
  }

  .eval-compare-details--plain .compare-grade-item,
  .eval-compare-details--plain .stacked-output-card,
  .eval-compare-details--plain .compare-error-row {
    background: transparent;
  }

  .eval-compare-details--plain .compare-grade-item:hover,
  .eval-compare-details--plain .compare-grade-item:focus-within,
  .eval-compare-details--plain .stacked-output-card:hover,
  .eval-compare-details--plain .stacked-output-card:focus-within,
  .eval-compare-details--plain .compare-error-row:hover,
  .eval-compare-details--plain .compare-error-row:focus-within {
    background: var(--item-hover-bg);
  }

  .compare-grade-head {
    @apply flex min-w-0 items-center gap-1.5 tabular-nums;
  }

  .compare-run-name {
    @apply inline-flex min-w-0 items-center gap-1 text-sm text-base-content;
  }

  .compare-verdict {
    @apply ml-auto inline-flex shrink-0 items-center gap-2 text-base-content;
  }

  .compare-verdict__score {
    @apply inline-flex items-center gap-1.5 whitespace-nowrap;
  }

  .grade-explanation {
    @apply m-0 text-sm;
    color: var(--color-subtle);
    line-height: 1.45;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .delta-badge {
    @apply shrink-0 text-xs tabular-nums;
  }

  .delta-badge--neg {
    color: var(--color-error);
  }

  .delta-badge--pos {
    color: var(--color-accent);
  }

  .delta-badge--flat {
    color: var(--color-subtle);
  }

  .compare-error-row__head {
    @apply flex min-w-0 items-center gap-1.5;
  }

  .compare-error-row__name {
    @apply inline-flex min-w-0 items-center gap-1 text-sm text-base-content;
  }

  .compare-error-row__copy {
    @apply ml-auto shrink-0;
  }

  .compare-error-row__copy :global(.value-copy) {
    @apply size-6;
  }

  .compare-error-row:hover :global(.value-copy--contextual),
  .compare-error-row:focus-within :global(.value-copy--contextual) {
    opacity: 1;
    pointer-events: auto;
  }

  .compare-error-row__body {
    display: grid;
    grid-template-columns: 0.5rem minmax(0, 1fr);
    column-gap: 0.5rem;
  }

  .compare-error-row__dot {
    @apply size-2 rounded-full bg-error;
    margin-top: calc((1lh - 0.5rem) / 2);
  }

  .compare-error-row__msg {
    @apply text-sm text-base-content;
    line-height: 1.5;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .compare-input-body {
    @apply min-w-0 py-2;
    padding-inline: var(--pane-inline-inset);
  }

  .stacked-output-card__head {
    @apply flex min-w-0 items-center gap-1.5 text-xs;
    color: var(--color-subtle);
  }

  .stacked-output-card__name {
    @apply inline-flex min-w-0 items-center gap-1 text-base-content;
  }

  .stacked-output-card__copy {
    @apply ml-auto shrink-0;
  }

  .stacked-output-card__copy :global(.value-copy) {
    @apply size-6;
  }

  .stacked-output-card:hover :global(.value-copy--contextual),
  .stacked-output-card:focus-within :global(.value-copy--contextual) {
    opacity: 1;
    pointer-events: auto;
  }

  .stacked-output-card__body {
    @apply min-w-0 text-base-content;
    line-height: 1.5;
  }

  .steps-groups {
    @apply flex flex-col gap-1 pt-0.5 pb-1;
  }

  .steps-run-group {
    @apply flex flex-col gap-0.5 py-1.5;
    padding-inline: var(--pane-inline-inset);
  }

  .steps-run-group__head {
    @apply flex min-w-0 items-center gap-1.5 pb-0.5 text-xs text-base-content;
  }

  .steps-run-group__name {
    @apply inline-flex min-w-0 items-center gap-1;
  }

  .steps-run-group__count {
    @apply shrink-0 tabular-nums;
    color: var(--color-subtle);
  }

  .steps-run-group__rows {
    @apply flex flex-col gap-0.5 pl-6;
  }

  .step-row {
    @apply flex flex-col gap-0.5 rounded-lg px-2 py-1;
    transition: background-color var(--motion-feedback-duration)
      var(--motion-settle-easing);
  }

  .step-row:hover {
    background: var(--item-hover-bg);
  }

  .step-row__main {
    @apply flex min-w-0 items-center gap-1.5;
  }

  .step-row__name {
    @apply truncate text-base-content;
  }

  .step-row__kind {
    @apply shrink-0 text-xs;
    color: var(--color-muted);
  }

  .step-row__duration {
    @apply ml-auto shrink-0 tabular-nums;
    color: var(--color-subtle);
  }

  .step-row__error {
    @apply text-xs text-base-content;
    line-height: 1.4;
    padding-left: 0.875rem;
    overflow-wrap: anywhere;
  }

  .compare-metadata-fields {
    @apply flex flex-col gap-0.5 pb-1;
  }

  .detail-property__card {
    @apply relative min-w-0 rounded-xl py-2;
    padding-inline: var(--pane-inline-inset);
  }

  .detail-property__body {
    @apply min-w-0 pt-0.5;
  }

  .metric-runs-list {
    @apply flex flex-col gap-1 pt-0.5 tabular-nums;
  }

  .metric-runs-row {
    @apply flex min-h-5.5 min-w-0 items-center gap-1.5;
  }

  .metric-runs-row__val {
    @apply text-base-content;
  }

  .metric-runs-row__right {
    @apply ml-auto text-xs;
  }

  .metric-runs-row__run {
    @apply inline-flex min-w-0 items-center gap-1;
  }

  .trace-link {
    @apply shrink-0 cursor-pointer whitespace-nowrap underline underline-offset-2;
    color: var(--color-primary);
  }

  .trace-link:hover {
    opacity: 0.85;
  }

  .eval-dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .eval-dot--pass {
    background-color: var(--color-accent);
  }

  .eval-dot--warn {
    background-color: var(--color-warning);
  }

  .eval-dot--fail {
    background-color: var(--color-error);
  }
</style>
