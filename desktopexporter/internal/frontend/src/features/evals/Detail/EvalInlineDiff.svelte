<script module lang="ts">
  export const SPLIT_DIFF_MIN_WIDTH = 560

  export type EvalDiffRunMeta = {
    readonly name: string
    readonly isBase: boolean
    readonly color: string
    readonly trialLabel?: string | null
    readonly scoreText?: string | null
    readonly scoreTone?: 'pass' | 'warn' | 'fail' | 'none'
    readonly deltaText?: string | null
    readonly deltaTone?: 'pos' | 'neg' | 'flat'
  }
</script>

<script lang="ts">
  import type { Snippet } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import type { DiffLine, DiffMode, LineDiffResult } from './eval-diff'

  type Props = {
    mode: DiffMode
    diff: LineDiffResult | null
    baseRun: EvalDiffRunMeta
    targetRun: EvalDiffRunMeta
    mono?: boolean
    showSplitTrialLabel?: boolean
    baseCopyText?: string
    targetCopyText?: string
    copyFieldLabel?: string
    diffRegionPrefix?: string
    identicalMessage?: string
    tooLargeMessage?: string
    readContent?: Snippet
    fallbackContent?: Snippet
  }

  let {
    mode,
    diff,
    baseRun,
    targetRun,
    mono = false,
    showSplitTrialLabel = true,
    baseCopyText,
    targetCopyText,
    copyFieldLabel = 'value',
    diffRegionPrefix = '',
    identicalMessage = 'Identical to base',
    tooLargeMessage = 'Diff skipped: output too large',
    readContent,
    fallbackContent,
  }: Props = $props()

  let containerEl = $state<HTMLDivElement | null>(null)
  let containerWidth = $state(0)
  const expandedBlockIDs = new SvelteSet<string>()

  $effect.pre(() => {
    void diff
    expandedBlockIDs.clear()
  })

  $effect(() => {
    const el = containerEl
    if (!el) return
    containerWidth = el.clientWidth
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(entries => {
      const width = entries[0]?.contentRect.width ?? el.clientWidth
      containerWidth = Math.round(width)
    })
    observer.observe(el)
    return () => {
      observer.disconnect()
    }
  })

  let effectiveMode = $derived<DiffMode>(
    mode === 'read'
      ? 'read'
      : mode === 'split' && containerWidth >= SPLIT_DIFF_MIN_WIDTH
        ? 'split'
        : 'unified'
  )

  let regionPrefix = $derived(
    [
      diffRegionPrefix,
      copyFieldLabel !== 'value' ? copyFieldLabel : '',
      baseRun.trialLabel ?? '',
    ]
      .filter(Boolean)
      .join(' ')
  )
  let splitAriaLabel = $derived(
    regionPrefix ? `${regionPrefix} Split diff` : 'Split diff'
  )
  let unifiedAriaLabel = $derived(
    regionPrefix ? `${regionPrefix} Unified diff` : 'Unified diff'
  )
  let hasUnifiedScoreHeader = $derived(
    Boolean(baseRun.scoreText || targetRun.scoreText || targetRun.deltaText)
  )

  function toggleExpandBlock(id: string) {
    expandedBlockIDs.add(id)
  }

  function sigilForLine(line: DiffLine): string {
    if (line.kind === 'removed') return '-'
    if (line.kind === 'added') return '+'
    return ' '
  }

  function formatUnchangedCount(count: number): string {
    return count === 1
      ? 'Show 1 unchanged line'
      : `Show ${count} unchanged lines`
  }

  const baseCopyLoader = $derived(
    baseCopyText !== undefined ? async () => baseCopyText : undefined
  )
  const targetCopyLoader = $derived(
    targetCopyText !== undefined ? async () => targetCopyText : undefined
  )

  type SplitGridSegment =
    | {
        readonly kind: 'collapsed'
        readonly id: string
        readonly hiddenLines: readonly DiffLine[]
      }
    | {
        readonly kind: 'rows'
        readonly id: string
        readonly rows: readonly {
          readonly key: string
          readonly left: DiffLine | null
          readonly right: DiffLine | null
        }[]
      }

  const visibleSplitSegments = $derived.by((): SplitGridSegment[] => {
    if (!diff || effectiveMode !== 'split' || !mono) return []
    const out: SplitGridSegment[] = []
    let batch: {
      readonly key: string
      readonly left: DiffLine | null
      readonly right: DiffLine | null
    }[] = []
    let batchIndex = 0
    const flush = () => {
      if (batch.length === 0) return
      out.push({
        kind: 'rows',
        id: `seg-${batchIndex++}`,
        rows: batch,
      })
      batch = []
    }
    for (const row of diff.splitRows) {
      if (row.kind === 'collapsed') {
        if (expandedBlockIDs.has(row.id)) {
          for (let idx = 0; idx < row.hiddenLines.length; idx++) {
            const line = row.hiddenLines[idx]!
            batch.push({
              key: `${row.id}-${idx}`,
              left: line,
              right: line,
            })
          }
        } else {
          flush()
          out.push({
            kind: 'collapsed',
            id: row.id,
            hiddenLines: row.hiddenLines,
          })
        }
      } else {
        batch.push({
          key: row.id,
          left: row.left,
          right: row.right,
        })
      }
    }
    flush()
    return out
  })

  function syncSplitPaneScroll(side: 'base' | 'target', source: HTMLElement) {
    if (!containerEl) return
    const nextLeft = source.scrollLeft
    const panes = containerEl.querySelectorAll<HTMLElement>(
      `.eval-diff__s-pane[data-diff-side="${side}"]`
    )
    for (const pane of panes) {
      if (pane !== source && pane.scrollLeft !== nextLeft) {
        pane.scrollLeft = nextLeft
      }
    }
  }
</script>

{#snippet runHeaderMeta(run: EvalDiffRunMeta, includeTrialLabel: boolean)}
  <span
    class="eval-diff__dot"
    style:background-color={run.color}
    aria-hidden="true"
  ></span>
  {#if includeTrialLabel && run.trialLabel}
    <span class="shrink-0 text-xs text-subtle tabular-nums">
      {run.trialLabel}
    </span>
  {/if}
  <span class="min-w-0 truncate text-xs text-base-content">
    {run.name}
  </span>
  {#if run.isBase}
    <span class="shrink-0 text-xs text-secondary">· base</span>
  {/if}
  {#if run.scoreText}
    <span
      class="eval-diff__score shrink-0 text-xs tabular-nums"
      class:eval-diff__score--pass={run.scoreTone === 'pass'}
      class:eval-diff__score--warn={run.scoreTone === 'warn'}
      class:eval-diff__score--fail={run.scoreTone === 'fail'}
    >
      {run.scoreText}
    </span>
  {/if}
  {#if !run.isBase && run.deltaText}
    <span
      class="eval-diff__delta shrink-0 text-xs tabular-nums"
      class:eval-diff__delta--pos={run.deltaTone === 'pos'}
      class:eval-diff__delta--neg={run.deltaTone === 'neg'}
      class:eval-diff__delta--flat={run.deltaTone === 'flat'}
    >
      {run.deltaText}
    </span>
  {/if}
{/snippet}

{#snippet lineContent(line: DiffLine)}
  {#if line.segments.length > 0}
    <!-- prettier-ignore -->
    <span class="eval-diff__text" class:font-mono={mono} class:font-sans={!mono}>{#each line.segments as seg, idx (idx)}{#if seg.kind === 'equal'}{seg.text}{:else if seg.kind === 'removed'}<del class="eval-diff__del">{seg.text}</del>{:else}<ins class="eval-diff__ins">{seg.text}</ins>{/if}{/each}</span>
  {:else}
    <!-- prettier-ignore -->
    <span class="eval-diff__text" class:font-mono={mono} class:font-sans={!mono}>{line.text.length > 0 ? line.text : '\u00A0'}</span>
  {/if}
{/snippet}

{#snippet unifiedRow(line: DiffLine)}
  <div
    class="eval-diff__u-row"
    class:eval-diff__row--removed={line.kind === 'removed'}
    class:eval-diff__row--added={line.kind === 'added'}
    data-diff-line-kind={line.kind}
  >
    <span class="eval-diff__ln" aria-hidden="true">
      {line.baseLineNumber ?? ''}
    </span>
    <span class="eval-diff__ln" aria-hidden="true">
      {line.targetLineNumber ?? ''}
    </span>
    <span
      class="eval-diff__sigil"
      class:eval-diff__sigil--removed={line.kind === 'removed'}
      class:eval-diff__sigil--added={line.kind === 'added'}
      aria-hidden="true"
    >
      {sigilForLine(line)}
    </span>
    {@render lineContent(line)}
  </div>
{/snippet}

{#snippet splitCell(line: DiffLine | null, side: 'base' | 'target')}
  {#if line}
    <div
      class="eval-diff__s-cell"
      class:eval-diff__row--removed={side === 'base' && line.kind === 'removed'}
      class:eval-diff__row--added={side === 'target' && line.kind === 'added'}
      data-diff-line-kind={line.kind}
      data-diff-side={side}
    >
      <span class="eval-diff__ln" aria-hidden="true">
        {side === 'base'
          ? (line.baseLineNumber ?? '')
          : (line.targetLineNumber ?? '')}
      </span>
      <span
        class="eval-diff__sigil"
        class:eval-diff__sigil--removed={side === 'base' &&
          line.kind === 'removed'}
        class:eval-diff__sigil--added={side === 'target' &&
          line.kind === 'added'}
        aria-hidden="true"
      >
        {sigilForLine(line)}
      </span>
      {@render lineContent(line)}
    </div>
  {:else}
    <div
      class="eval-diff__s-cell eval-diff__s-cell--empty"
      data-diff-side={side}
      aria-hidden="true"
    >
      <span class="eval-diff__ln"></span>
      <span class="eval-diff__sigil"></span>
      <!-- prettier-ignore -->
      <span class="eval-diff__text eval-diff__text--spacer" class:font-mono={mono}>&#8203;</span>
    </div>
  {/if}
{/snippet}

<div
  bind:this={containerEl}
  class="eval-diff"
  class:eval-diff--mono={mono}
  data-diff-mode={effectiveMode}
  data-requested-diff-mode={mode}
>
  {#if effectiveMode === 'read'}
    {@render readContent?.()}
  {:else if !diff || diff.kind === 'identical'}
    <div class="eval-diff__note">{identicalMessage}</div>
  {:else if diff.kind === 'too-large'}
    <div class="eval-diff__note">{tooLargeMessage}</div>
    {#if fallbackContent}
      {@render fallbackContent()}
    {:else}
      {@render readContent?.()}
    {/if}
  {:else if effectiveMode === 'split'}
    <div class="eval-diff__surface" role="region" aria-label={splitAriaLabel}>
      <div class="eval-diff__split-head">
        <div class="eval-diff__col-head">
          {@render runHeaderMeta(baseRun, showSplitTrialLabel)}
          {#if baseCopyLoader}
            <span class="eval-diff__col-copy ml-auto shrink-0">
              <ValueCopyButton
                label={`${baseRun.name} ${copyFieldLabel}`}
                tooltip={`Copy ${copyFieldLabel}`}
                loadText={baseCopyLoader}
                sourceKey={baseCopyText}
                contextual
              />
            </span>
          {/if}
        </div>
        <div class="eval-diff__col-head">
          {@render runHeaderMeta(targetRun, showSplitTrialLabel)}
          {#if targetCopyLoader}
            <span class="eval-diff__col-copy ml-auto shrink-0">
              <ValueCopyButton
                label={`${targetRun.name} ${copyFieldLabel}`}
                tooltip={`Copy ${copyFieldLabel}`}
                loadText={targetCopyLoader}
                sourceKey={targetCopyText}
                contextual
              />
            </span>
          {/if}
        </div>
      </div>
      <div class="eval-diff__split-grid">
        {#if mono}
          {#each visibleSplitSegments as seg (seg.id)}
            {#if seg.kind === 'collapsed'}
              <button
                type="button"
                class="eval-diff__expand eval-diff__expand--full"
                onclick={() => toggleExpandBlock(seg.id)}
              >
                {formatUnchangedCount(seg.hiddenLines.length)}
              </button>
            {:else}
              <!-- Keyboard users must be able to horizontally scroll wide monospace diff panes. -->
              <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
              <div
                class="eval-diff__s-pane"
                data-diff-side="base"
                tabindex="0"
                onscroll={event =>
                  syncSplitPaneScroll('base', event.currentTarget)}
              >
                <div class="eval-diff__s-pane-inner">
                  {#each seg.rows as row (row.key)}
                    {@render splitCell(row.left, 'base')}
                  {/each}
                </div>
              </div>
              <!-- Keyboard users must be able to horizontally scroll wide monospace diff panes. -->
              <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
              <div
                class="eval-diff__s-pane"
                data-diff-side="target"
                tabindex="0"
                onscroll={event =>
                  syncSplitPaneScroll('target', event.currentTarget)}
              >
                <div class="eval-diff__s-pane-inner">
                  {#each seg.rows as row (`${row.key}-r`)}
                    {@render splitCell(row.right, 'target')}
                  {/each}
                </div>
              </div>
            {/if}
          {/each}
        {:else}
          {#each diff.splitRows as row (row.id)}
            {#if row.kind === 'collapsed'}
              {#if expandedBlockIDs.has(row.id)}
                {#each row.hiddenLines as line, idx (`${row.id}-${idx}`)}
                  {@render splitCell(line, 'base')}
                  {@render splitCell(line, 'target')}
                {/each}
              {:else}
                <button
                  type="button"
                  class="eval-diff__expand eval-diff__expand--full"
                  onclick={() => toggleExpandBlock(row.id)}
                >
                  {formatUnchangedCount(row.hiddenLines.length)}
                </button>
              {/if}
            {:else}
              {@render splitCell(row.left, 'base')}
              {@render splitCell(row.right, 'target')}
            {/if}
          {/each}
        {/if}
      </div>
    </div>
  {:else}
    <div class="eval-diff__surface" role="region" aria-label={unifiedAriaLabel}>
      {#if hasUnifiedScoreHeader}
        <div class="eval-diff__unified-head">
          <div class="eval-diff__u-run">
            {@render runHeaderMeta(baseRun, false)}
          </div>
          <div class="eval-diff__u-run">
            {@render runHeaderMeta(targetRun, false)}
          </div>
        </div>
      {/if}
      <!-- Keyboard users must be able to horizontally scroll wide monospace unified diffs. -->
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <div class="eval-diff__unified-body" tabindex={mono ? 0 : undefined}>
        <div class="eval-diff__unified-rows">
          {#each diff.items as item (item.id)}
            {#if item.kind === 'collapsed'}
              {#if expandedBlockIDs.has(item.id)}
                {#each item.hiddenLines as line, idx (`${item.id}-${idx}`)}
                  {@render unifiedRow(line)}
                {/each}
              {:else}
                <button
                  type="button"
                  class="eval-diff__expand"
                  onclick={() => toggleExpandBlock(item.id)}
                >
                  {formatUnchangedCount(item.hiddenLines.length)}
                </button>
              {/if}
            {:else}
              {@render unifiedRow(item.line)}
            {/if}
          {/each}
        </div>
      </div>
    </div>
  {/if}
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-diff {
    @apply min-w-0 font-normal text-base-content;
  }

  .eval-diff__note {
    @apply py-1 text-xs font-normal;
    color: var(--color-subtle);
    line-height: 1.5;
  }

  .eval-diff__surface {
    @apply min-w-0 overflow-hidden rounded-lg;
    background-color: color-mix(
      in oklab,
      var(--color-base-200) 45%,
      transparent
    );
  }

  .eval-diff__col-head:hover
    > .eval-diff__col-copy
    > :global(.value-copy--contextual),
  .eval-diff__col-head:focus-within
    > .eval-diff__col-copy
    > :global(.value-copy--contextual) {
    opacity: 1;
    pointer-events: auto;
  }

  .eval-diff__split-head {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    background-color: color-mix(
      in oklab,
      var(--color-base-200) 80%,
      transparent
    );
  }

  .eval-diff__col-head {
    @apply flex min-h-7 min-w-0 items-center gap-1.5 px-2.5 py-1;
  }

  .eval-diff__col-head + .eval-diff__col-head {
    border-left: 1px solid
      color-mix(in oklab, var(--color-base-300) 35%, transparent);
  }

  .eval-diff__col-head :global(.value-copy) {
    @apply size-5;
  }

  .eval-diff__dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .eval-diff__unified-head {
    @apply flex min-h-7 min-w-0 flex-wrap items-center gap-x-3 gap-y-1 px-2.5 py-1;
    background-color: color-mix(
      in oklab,
      var(--color-base-200) 80%,
      transparent
    );
  }

  .eval-diff__u-run {
    @apply inline-flex min-w-0 items-center gap-1.5;
  }

  .eval-diff__score {
    color: var(--color-base-content);
  }

  .eval-diff__score--pass {
    color: var(--color-success);
  }

  .eval-diff__score--warn {
    color: var(--color-warning);
  }

  .eval-diff__score--fail {
    color: var(--color-error);
  }

  .eval-diff__delta--pos {
    color: var(--eval-pass-color, var(--color-success));
  }

  .eval-diff__delta--neg {
    color: var(--color-error);
  }

  .eval-diff__delta--flat {
    color: var(--color-subtle);
  }

  .eval-diff__unified-body {
    @apply flex min-w-0 flex-col py-1;
  }

  .eval-diff__unified-rows {
    @apply flex min-w-0 flex-col;
  }

  .eval-diff--mono .eval-diff__unified-body {
    overflow-x: auto;
    scrollbar-width: thin;
  }

  .eval-diff__unified-body:focus-visible,
  .eval-diff__s-pane:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: -2px;
  }

  .eval-diff--mono .eval-diff__unified-rows {
    min-width: 100%;
    width: max-content;
  }

  .eval-diff__u-row {
    display: grid;
    grid-template-columns: 2.25rem 2.25rem 1rem minmax(0, 1fr);
    align-items: baseline;
    min-width: 0;
    padding: 0.0625rem 0.625rem 0.0625rem 0.25rem;
  }

  .eval-diff__split-grid {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    min-width: 0;
    padding-block: 0.125rem;
  }

  .eval-diff__s-pane {
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: thin;
  }

  .eval-diff__s-pane[data-diff-side='target'] {
    border-left: 1px solid
      color-mix(in oklab, var(--color-base-300) 35%, transparent);
  }

  .eval-diff__s-pane-inner {
    display: flex;
    flex-direction: column;
    min-width: 100%;
    width: max-content;
  }

  .eval-diff__s-cell {
    display: grid;
    grid-template-columns: 2.25rem 1rem minmax(0, 1fr);
    align-items: baseline;
    min-width: 0;
    padding: 0.0625rem 0.625rem 0.0625rem 0.25rem;
  }

  .eval-diff__s-cell[data-diff-side='target'] {
    border-left: 1px solid
      color-mix(in oklab, var(--color-base-300) 35%, transparent);
  }

  .eval-diff__s-pane .eval-diff__s-cell[data-diff-side='target'] {
    border-left: none;
  }

  .eval-diff__s-cell--empty {
    background-color: color-mix(
      in oklab,
      var(--color-base-200) 30%,
      transparent
    );
  }

  .eval-diff__row--removed {
    background-color: color-mix(in oklab, var(--color-error) 12%, transparent);
  }

  .eval-diff__row--added {
    background-color: color-mix(
      in oklab,
      var(--color-success) 12%,
      transparent
    );
  }

  .eval-diff__ln {
    @apply pr-1.5 text-right font-mono tabular-nums select-none;
    font-size: 0.75rem;
    line-height: 1.5;
    color: var(--color-subtle);
  }

  .eval-diff__sigil {
    @apply text-center font-mono select-none;
    font-size: 0.75rem;
    line-height: 1.5;
    color: var(--color-subtle);
  }

  .eval-diff__sigil--removed {
    color: var(--color-error);
  }

  .eval-diff__sigil--added {
    color: var(--color-success);
  }

  .eval-diff__text {
    @apply m-0 min-w-0 text-sm font-normal text-base-content whitespace-pre-wrap;
    line-height: 1.5;
    overflow-wrap: anywhere;
    tab-size: 2;
  }

  .eval-diff--mono .eval-diff__text {
    white-space: pre;
    overflow-wrap: normal;
  }

  .eval-diff__text--spacer {
    visibility: hidden;
    user-select: none;
  }

  .eval-diff__del,
  .eval-diff__ins {
    color: var(--color-base-content);
    border-radius: 0.1875rem;
    padding-inline: 0.0625rem;
    text-decoration: none;
    box-decoration-break: clone;
    -webkit-box-decoration-break: clone;
  }

  .eval-diff__del {
    background-color: color-mix(in oklab, var(--color-error) 26%, transparent);
  }

  .eval-diff__ins {
    background-color: color-mix(
      in oklab,
      var(--color-success) 26%,
      transparent
    );
  }

  .eval-diff__expand {
    @apply w-full cursor-pointer border-0 bg-transparent px-3 py-1 text-left font-sans text-xs font-normal;
    color: var(--color-subtle);
    background-color: color-mix(
      in oklab,
      var(--color-base-200) 60%,
      transparent
    );
    transition:
      background-color var(--motion-feedback-duration)
        var(--motion-settle-easing),
      color var(--motion-feedback-duration) var(--motion-settle-easing);
  }

  .eval-diff__expand:hover {
    background-color: var(--item-hover-bg);
    color: var(--color-base-content);
  }

  .eval-diff__expand:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: -2px;
  }

  .eval-diff__expand--full {
    grid-column: 1 / -1;
  }
</style>
