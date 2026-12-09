<script module lang="ts">
  import type { EvalStep } from '@/types/eval-types'

  export type EvalStepsBubbleGroup = {
    readonly runID: string
    readonly caseID: string
    readonly compareCaseID?: string
    readonly resultID?: string | null
    readonly groupKey: string
    readonly name: string
    readonly modelLabel: string | null
    readonly isBase: boolean
    readonly color: string
    readonly allowColorPick: boolean
    readonly stepCount: number
    readonly errorCount: number
    readonly steps: readonly EvalStep[]
    readonly stepOffset?: number
  }
</script>

<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import ExpandableValue from '@/components/shared/Detail/ExpandableValue.svelte'
  import GraphColorPicker from '@/components/shared/Visuals/GraphColorPicker.svelte'
  import { escapeForSelector } from '@/components/shared/Tables/table-keyboard-nav'
  import { formatDuration } from '@/utils/time'
  import type { EvalStepDetail } from '@/types/eval-types'
  import { EVAL_COLOR_SCOPE } from '../eval-compare'
  import StepsBarcode from '../StepsBarcode.svelte'
  import {
    isEvalStepFailed,
    stepBodyText,
    stepDisplayName,
    type EvalBarcodeSlot,
    type EvalStepJumpRequest,
  } from '../eval-steps'

  type VisibleStepEntry = {
    readonly localIndex: number
    readonly displayIndex: number
    readonly step: EvalStep
  }

  type SelectedBubbleStep = {
    readonly groupKey: string
    readonly stepIndex: number
  }

  type Props = {
    groups: readonly EvalStepsBubbleGroup[]
    resetKey?: string | number | object | null
    jumpRequest?: EvalStepJumpRequest | null
    hydratedStepPayloads?: ReadonlyMap<string, EvalStepDetail>
    onRequestStepDetail?: (runID: string, stepID: string) => void
    onSelectedStepChange?: (step: SelectedBubbleStep | null) => void
    onJumpApplied?: (jump: EvalStepJumpRequest) => void
  }

  let {
    groups,
    resetKey = null,
    jumpRequest = null,
    hydratedStepPayloads,
    onRequestStepDetail,
    onSelectedStepChange,
    onJumpApplied,
  }: Props = $props()

  let rootEl = $state<HTMLDivElement | null>(null)
  let userFilterMode = $state<'auto' | 'failed' | 'all'>('auto')
  let selectedGroupKey = $state<string | null>(null)
  let selectedLocalIndex = $state<number | null>(null)
  let forceOpenNonce = $state(0)
  let pendingJump = $state.raw<EvalStepJumpRequest | null>(null)
  let lastResetKey = $state<string | number | object | null | undefined>(
    undefined
  )
  let lastSeenJumpNonce = 0
  let userToggledGroups = false
  let initializedStepsState = false
  let lastHasSteps = false

  const expandedGroupKeys = new SvelteSet<string>()

  let showBarcodes = $derived(
    groups.length > 0 && groups.every(g => (g.stepOffset ?? 0) === 0)
  )

  let maxStepsAcrossGroups = $derived.by(() => {
    let max = 1
    for (const g of groups) {
      const count = Math.max(g.stepCount, g.steps.length)
      if (count > max) max = count
    }
    return max
  })

  let totalStepCount = $derived.by(() => {
    let sum = 0
    for (const g of groups) {
      sum += Math.max(g.stepCount, g.steps.length)
    }
    return sum
  })

  let totalErrorSteps = $derived.by(() => {
    let sum = 0
    for (const g of groups) {
      if (g.steps.length > 0) {
        for (const st of g.steps) {
          if (isEvalStepFailed(st)) sum++
        }
      } else {
        sum += g.errorCount
      }
    }
    return sum
  })

  let effectiveMode = $derived<'failed' | 'all'>(
    totalErrorSteps === 0
      ? 'all'
      : userFilterMode === 'auto'
        ? 'failed'
        : userFilterMode
  )

  function groupErrorCount(group: EvalStepsBubbleGroup): number {
    if (group.steps.length === 0) return group.errorCount
    let count = 0
    for (const st of group.steps) {
      if (isEvalStepFailed(st)) count++
    }
    return count
  }

  function resolveStep(group: EvalStepsBubbleGroup, step: EvalStep): EvalStep {
    const detail = hydratedStepPayloads?.get(
      `${encodeURIComponent(group.runID)}:${encodeURIComponent(step.id)}`
    )
    if (!detail) return step
    return detail.step
  }

  function buildVisibleEntries(
    group: EvalStepsBubbleGroup,
    mode: 'failed' | 'all'
  ): VisibleStepEntry[] {
    const offset = group.stepOffset ?? 0
    const entries: VisibleStepEntry[] = []
    for (let i = 0; i < group.steps.length; i++) {
      const step = resolveStep(group, group.steps[i]!)
      if (mode === 'failed' && !isEvalStepFailed(step)) continue
      entries.push({
        localIndex: i,
        displayIndex: offset + i,
        step,
      })
    }
    return entries
  }

  function ensureDefaultExpandedGroup() {
    if (groups.length === 0) return
    if (groups.length === 1) {
      if (groups[0]!.steps.length > 0) {
        expandedGroupKeys.add(groups[0]!.groupKey)
      }
      return
    }
    for (const g of groups) {
      if (groupErrorCount(g) > 0 && g.steps.length > 0) {
        expandedGroupKeys.add(g.groupKey)
        return
      }
    }
    for (const g of groups) {
      if (g.steps.length > 0) {
        expandedGroupKeys.add(g.groupKey)
        return
      }
    }
  }

  $effect.pre(() => {
    const hasLoadedSteps = groups.some(g => g.steps.length > 0)
    const hasAnySteps = totalStepCount > 0
    if (!initializedStepsState) {
      initializedStepsState = true
      lastHasSteps = hasAnySteps
    } else {
      if (hasAnySteps && !lastHasSteps) {
        forceOpenNonce++
      }
      lastHasSteps = hasAnySteps
    }
    if (resetKey !== lastResetKey) {
      lastResetKey = resetKey
      pendingJump = null
      userFilterMode = 'auto'
      selectedGroupKey = null
      selectedLocalIndex = null
      userToggledGroups = false
      expandedGroupKeys.clear()
      untrack(() => {
        onSelectedStepChange?.(null)
        if (hasLoadedSteps) ensureDefaultExpandedGroup()
      })
    } else if (
      hasLoadedSteps &&
      !userToggledGroups &&
      expandedGroupKeys.size === 0
    ) {
      untrack(() => ensureDefaultExpandedGroup())
    }
  })

  function findGroupForJump(
    jump: EvalStepJumpRequest
  ): EvalStepsBubbleGroup | undefined {
    const matchingCase = groups.filter(
      g => g.caseID === jump.caseID || g.compareCaseID === jump.caseID
    )
    if (matchingCase.length === 0) return undefined
    const runMatches = matchingCase.filter(g => g.runID === jump.runID)
    if (runMatches.length === 0) return undefined
    if (jump.resultID) {
      const exactResultMatch = runMatches.find(
        g => g.resultID === jump.resultID
      )
      if (exactResultMatch) return exactResultMatch
      if (runMatches.length > 1) return undefined
    }
    return runMatches[0]
  }

  async function activateStepInGroup(
    group: EvalStepsBubbleGroup,
    localIndex: number
  ) {
    if (group.steps.length === 0) return
    const clampedIdx = Math.max(0, Math.min(group.steps.length - 1, localIndex))
    const rawStep = group.steps[clampedIdx]!
    const resolved = resolveStep(group, rawStep)
    if (!isEvalStepFailed(resolved) && effectiveMode !== 'all') {
      userFilterMode = 'all'
    }
    userToggledGroups = true
    expandedGroupKeys.add(group.groupKey)
    selectedGroupKey = group.groupKey
    selectedLocalIndex = clampedIdx
    onSelectedStepChange?.({ groupKey: group.groupKey, stepIndex: clampedIdx })
    if (
      !resolved.errorMessage?.trim() &&
      resolved.input === null &&
      resolved.output === null
    ) {
      onRequestStepDetail?.(group.runID, resolved.id)
    }
    await tick()
    const key = `${group.groupKey}:${clampedIdx}`
    const rowEl = rootEl?.querySelector<HTMLElement>(
      `[data-step-row-key="${escapeForSelector(key)}"]`
    )
    rowEl?.scrollIntoView?.({ block: 'nearest', behavior: 'smooth' })
  }

  $effect(() => {
    const incoming = jumpRequest
    if (!incoming || incoming.nonce === lastSeenJumpNonce) return
    lastSeenJumpNonce = incoming.nonce
    const currentGroups = groups
    if (
      currentGroups.length > 0 &&
      !currentGroups.some(
        g => g.caseID === incoming.caseID || g.compareCaseID === incoming.caseID
      )
    ) {
      return
    }
    untrack(() => {
      pendingJump = incoming
    })
  })

  $effect(() => {
    const jump = pendingJump
    if (!jump) return
    const group = findGroupForJump(jump)
    if (!group || group.steps.length === 0) return
    const end = Math.min(
      group.steps.length,
      Math.max(jump.startIndex + 1, jump.endIndex)
    )
    let targetIdx = Math.max(
      0,
      Math.min(group.steps.length - 1, jump.startIndex)
    )
    for (let i = targetIdx; i < end; i++) {
      if (isEvalStepFailed(group.steps[i]!)) {
        targetIdx = i
        break
      }
    }
    untrack(() => {
      pendingJump = null
      const detailsEl = rootEl?.querySelector(
        'details.detail-bubble__disclosure'
      )
      if (detailsEl && !detailsEl.hasAttribute('open')) {
        forceOpenNonce++
      }
      void activateStepInGroup(group, targetIdx)
      onJumpApplied?.(jump)
    })
  })

  function toggleGroupExpanded(groupKey: string) {
    userToggledGroups = true
    if (expandedGroupKeys.has(groupKey)) {
      expandedGroupKeys.delete(groupKey)
    } else {
      expandedGroupKeys.add(groupKey)
    }
  }

  function handleRightBarcodeSlot(
    group: EvalStepsBubbleGroup,
    slot: EvalBarcodeSlot
  ) {
    const targetIdx =
      slot.errorIndices.length > 0 ? slot.errorIndices[0]! : slot.startIndex
    void activateStepInGroup(group, targetIdx)
  }
</script>

<div bind:this={rootEl} class="eval-steps-bubble">
  {#key forceOpenNonce}
    <DetailBubble
      label="Steps"
      initialOpen={totalStepCount > 0}
      disabled={totalStepCount === 0}
    >
      {#snippet action()}
        {#if totalErrorSteps > 0}
          <div class="steps-filter-tabs" role="group" aria-label="Step filter">
            <button
              type="button"
              class="steps-filter-tab"
              aria-pressed={effectiveMode === 'failed'}
              onclick={() => {
                userFilterMode = 'failed'
              }}
            >
              Failed [{totalErrorSteps}]
            </button>
            <button
              type="button"
              class="steps-filter-tab"
              aria-pressed={effectiveMode === 'all'}
              onclick={() => {
                userFilterMode = 'all'
              }}
            >
              All
            </button>
          </div>
        {/if}
      {/snippet}

      <div class="steps-groups">
        {#each groups as group (group.groupKey)}
          {@const displayCount = Math.max(group.stepCount, group.steps.length)}
          {@const errCount = groupErrorCount(group)}
          {@const visibleEntries = buildVisibleEntries(group, effectiveMode)}
          {@const canExpandRows =
            groups.length > 1 && visibleEntries.length > 0}
          {@const rowsOpen =
            groups.length === 1
              ? visibleEntries.length > 0
              : expandedGroupKeys.has(group.groupKey) &&
                visibleEntries.length > 0}
          <div class="steps-run-group" style:--run-color={group.color}>
            <div class="steps-run-group__header">
              <div class="steps-run-group__head">
                {#if group.allowColorPick}
                  <GraphColorPicker
                    scope={EVAL_COLOR_SCOPE}
                    identity={group.runID}
                    label={`Colour for ${group.name}`}
                    color={group.color}
                    compact
                  />
                {:else}
                  <span
                    class="eval-dot"
                    style:background-color={group.color}
                    aria-hidden="true"
                  ></span>
                {/if}
                {#if canExpandRows}
                  <button
                    type="button"
                    class="steps-run-group__head-toggle"
                    aria-expanded={rowsOpen}
                    onclick={() => toggleGroupExpanded(group.groupKey)}
                  >
                    <span class="min-w-0 truncate">{group.name}</span>
                    {#if group.isBase}
                      <span class="shrink-0 text-secondary">· base</span>
                    {/if}
                  </button>
                {:else}
                  <span class="steps-run-group__name">
                    <span class="min-w-0 truncate">{group.name}</span>
                    {#if group.isBase}
                      <span class="shrink-0 text-secondary">· base</span>
                    {/if}
                  </span>
                {/if}
                <span class="steps-run-group__count">[{displayCount}]</span>
              </div>
              {#if group.modelLabel || errCount > 0}
                <div class="steps-run-group__sub">
                  {#if group.modelLabel}
                    <span class="min-w-0 truncate">{group.modelLabel}</span>
                  {:else}
                    <span></span>
                  {/if}
                  {#if errCount > 0}
                    <span class="steps-run-group__err">{errCount} failed</span>
                  {/if}
                </div>
              {/if}
            </div>

            {#if showBarcodes && displayCount > 0}
              <StepsBarcode
                variant="right"
                stepCount={displayCount}
                maxSteps={maxStepsAcrossGroups}
                steps={group.steps}
                runColor={group.color}
                selectedIndex={selectedGroupKey === group.groupKey
                  ? selectedLocalIndex
                  : null}
                onSelectSlot={slot => handleRightBarcodeSlot(group, slot)}
              />
            {/if}

            {#if rowsOpen}
              <div class="steps-run-group__rows">
                {#each visibleEntries as entry (`${group.groupKey}:s:${encodeURIComponent(entry.step.id)}`)}
                  {@const isFailed = isEvalStepFailed(entry.step)}
                  {@const isSelected =
                    selectedGroupKey === group.groupKey &&
                    selectedLocalIndex === entry.localIndex}
                  {@const body = stepBodyText(entry.step)}
                  <div
                    class="step-row"
                    class:step-row--selected={isSelected}
                    data-step-row-key={`${group.groupKey}:${entry.localIndex}`}
                  >
                    <button
                      type="button"
                      class="step-row__main"
                      aria-pressed={isSelected}
                      onclick={() =>
                        void activateStepInGroup(group, entry.localIndex)}
                    >
                      {#if isFailed}
                        <span
                          class="eval-dot eval-dot--fail"
                          role="img"
                          aria-label="Step error"
                        ></span>
                      {:else}
                        <span
                          class="eval-dot"
                          style:background-color={group.color}
                          aria-hidden="true"
                        ></span>
                      {/if}
                      <span class="step-row__name">
                        <span class="step-row__order">
                          Step {entry.displayIndex + 1} ·{' '}
                        </span>
                        <span>{stepDisplayName(entry.step)}</span>
                      </span>
                      {#if effectiveMode === 'all' && entry.step.kind}
                        <span class="step-row__kind">{entry.step.kind}</span>
                      {/if}
                      {#if entry.step.duration !== null}
                        <span class="step-row__duration">
                          {formatDuration(entry.step.duration)}
                        </span>
                      {/if}
                    </button>
                    {#if body}
                      <div class="step-row__body">
                        <ExpandableValue
                          value={body.text}
                          identity={`${group.groupKey}:${encodeURIComponent(entry.step.id)}:${body.text}`}
                          valueClass={body.mono
                            ? 'font-mono text-xs whitespace-pre-wrap'
                            : 'text-xs whitespace-pre-wrap'}
                        />
                      </div>
                    {/if}
                  </div>
                {/each}
              </div>
            {/if}
          </div>
        {/each}
      </div>
    </DetailBubble>
  {/key}
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-steps-bubble {
    @apply min-w-0;
  }

  .steps-filter-tabs {
    @apply inline-flex items-center gap-1;
  }

  .steps-filter-tab {
    @apply inline-flex h-6 min-h-6 cursor-pointer items-center justify-center rounded-md border-0 px-2 text-xs font-normal tabular-nums whitespace-nowrap;
    color: var(--color-subtle);
  }

  .steps-filter-tab:hover {
    background: var(--item-hover-bg);
    color: var(--color-base-content);
  }

  .steps-filter-tab[aria-pressed='true'] {
    background: var(--color-highlight-med);
    color: var(--color-base-content);
  }

  .steps-groups {
    @apply flex flex-col gap-1 pt-0.5 pb-1;
  }

  .steps-run-group {
    @apply flex flex-col gap-0.5 rounded-xl py-1.5;
    padding-inline: var(--pane-inline-inset);
  }

  .steps-run-group__header {
    @apply flex flex-col gap-0.5;
  }

  .steps-run-group__head {
    @apply flex min-w-0 items-center text-sm text-base-content;
    gap: 0.5rem;
  }

  .steps-run-group__head :global(.series-colour-edit--compact) {
    margin-left: -0.5rem;
    margin-right: -0.5rem;
  }

  .steps-run-group__name,
  .steps-run-group__head-toggle {
    @apply inline-flex min-w-0 flex-1 items-center gap-1.5 text-left text-sm text-base-content;
  }

  .steps-run-group__head-toggle {
    @apply cursor-pointer rounded-md border-0 bg-transparent px-1 py-0.5;
    margin-left: -0.25rem;
  }

  .steps-run-group__head-toggle:hover {
    background: var(--item-hover-bg);
  }

  .steps-run-group__count {
    @apply ml-auto shrink-0 text-xs tabular-nums;
    color: var(--color-subtle);
  }

  .steps-run-group__sub {
    @apply flex min-w-0 items-center justify-between gap-2 text-xs;
    padding-left: 1rem;
    color: var(--color-subtle);
  }

  .steps-run-group__err {
    @apply shrink-0 tabular-nums;
    color: var(--color-error);
  }

  .steps-run-group__rows {
    @apply mt-1 flex flex-col gap-0.5;
  }

  .step-row {
    @apply flex flex-col gap-0.5 rounded-lg px-2 py-1;
    margin-inline: -0.5rem;
    transition: background-color var(--motion-feedback-duration)
      var(--motion-settle-easing);
  }

  .step-row:hover {
    background: var(--item-hover-bg);
  }

  .step-row--selected {
    background: var(--color-highlight-med);
  }

  .step-row__main {
    @apply flex w-full min-w-0 cursor-pointer items-center gap-2 border-0 bg-transparent p-0 text-left text-xs;
  }

  .step-row__name {
    @apply min-w-0 truncate text-base-content;
  }

  .step-row__order {
    color: var(--color-subtle);
  }

  .step-row__kind {
    @apply shrink-0 text-xs;
    color: var(--color-subtle);
  }

  .step-row__duration {
    @apply ml-auto shrink-0 tabular-nums;
    color: var(--color-subtle);
  }

  .step-row__body {
    padding-left: 1rem;
  }

  .step-row__body :global(.detail-pair__value) {
    color: var(--color-subtle);
    line-height: 1.4;
  }

  .eval-dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .eval-dot--fail {
    background-color: var(--color-error);
  }
</style>
