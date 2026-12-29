<script module lang="ts">
  export type TreeConnectorMeta = {
    childrenCount: number
    ancestorHasNextSibling: boolean[]
    isLastChild: boolean
    /** The displayed parent link crosses missing or inconsistent ancestry. */
    brokenParent?: boolean
  }
</script>

<script lang="ts">
  import type { Snippet } from 'svelte'
  import TreeConnector from '@/components/shared/Tree/TreeConnector.svelte'
  import TreeChildCount from '@/components/shared/Tree/TreeChildCount.svelte'
  type SegmentKind = 'none' | 'passthrough' | 'tee' | 'elbow'

  type Props = {
    depth: number
    tree: TreeConnectorMeta
    /** Concrete colour (palette HCL or `--color-*` var) for the node dot.
     *  Error spans already pass
     *  `--color-error` here, so no separate `isError` branch is needed. */
    color?: string
    node?: Snippet
    subtreeCollapsed: boolean
    showStem?: boolean
  }

  let {
    depth,
    tree,
    color,
    node,
    subtreeCollapsed,
    showStem = true,
  }: Props = $props()

  let hasChildren = $derived(tree.childrenCount > 0)
  let countDigits = $derived(String(tree.childrenCount).length)
  let isWideHub = $derived(hasChildren && countDigits >= 2)
  let isRootWide = $derived(depth === 0 && isWideHub)
  let hubWidthPx = $derived(
    hasChildren
      ? countDigits <= 1
        ? 18
        : Math.ceil(countDigits * 6.5 + 10)
      : 8
  )
  let hubTailExtraPx = $derived(
    !hasChildren
      ? 0
      : isRootWide
        ? Math.max(0, hubWidthPx - 20)
        : Math.max(0, Math.ceil((hubWidthPx - 22) / 2))
  )

  /**
   * Picks the line shape for one gutter column.
   *
   * The last column (the parent) gets a connector with a horizontal arm:
   *   └ elbow  if this span is the last child
   *   ├ tee    if more siblings follow
   *
   * Every earlier column is just an ancestor's trunk:
   *   │ passthrough  if that ancestor still has siblings below
   *     none         if that ancestor's group is finished
   */
  const segmentAt = (hasNext: boolean, d: number): SegmentKind =>
    d === depth - 1
      ? tree.isLastChild
        ? 'elbow'
        : 'tee'
      : hasNext
        ? 'passthrough'
        : 'none'

  let segments = $derived(
    tree.ancestorHasNextSibling.slice(0, depth).map(segmentAt)
  )
</script>

<span
  class="gutter"
  aria-hidden={node ? undefined : true}
  style:width="calc({depth + 1} * var(--waterfall-gutter-col) + var(--waterfall-gutter-tail)
  + {hubTailExtraPx}px)"
  style:--tree-accent={color}
>
  {#each segments as kind, d}
    <span
      class="gutter__col"
      style:left="calc({d} * var(--waterfall-gutter-col))"
      style:width="var(--waterfall-gutter-col)"
    >
      {#if kind !== 'none'}
        <TreeConnector
          {kind}
          broken={d === depth - 1 && tree.brokenParent}
          targetSize={hasChildren
            ? `${hubWidthPx}px`
            : 'var(--waterfall-gutter-leaf)'}
        />
      {/if}
    </span>
  {/each}

  <span
    class="gutter__identity"
    style:left="calc({depth} * var(--waterfall-gutter-col))"
  >
    <span class="gutter__node" class:gutter__node--root-wide={isRootWide}>
      {#if depth === 0 && tree.brokenParent}
        <TreeConnector
          kind="incoming"
          broken
          targetSize={hasChildren
            ? 'var(--waterfall-gutter-hub)'
            : 'var(--waterfall-gutter-leaf)'}
        />
      {/if}
      {#if hasChildren && !subtreeCollapsed && showStem}
        <TreeConnector kind="stem" targetSize="var(--waterfall-gutter-hub)" />
      {/if}
      {#if node}{@render node()}{:else}<span
          class="gutter__dot"
          class:gutter__dot--leaf={!hasChildren}
          class:gutter__dot--hub={hasChildren}
          class:gutter__dot--hub--wide={isWideHub}
        >
          {#if hasChildren}<TreeChildCount count={tree.childrenCount} />{/if}
        </span>{/if}
    </span>
  </span>
</span>

<style lang="postcss">
  @reference "../../../app.css";
  .gutter {
    --leaf-dot-size: var(--waterfall-gutter-leaf);
    @apply relative block flex-shrink-0 self-stretch;
    min-height: var(--table-row-h);
  }

  .gutter__col {
    @apply absolute top-0 bottom-0;
  }
  .gutter__identity {
    @apply absolute inset-y-0;
    width: var(--waterfall-gutter-col);
  }

  /* ───── Decorative node slot ───── */

  .gutter__node {
    --hub-px: var(--waterfall-gutter-hub);
    @apply absolute top-0 bottom-0 left-0 z-[1] flex items-center justify-center;
    width: var(--waterfall-gutter-col);
  }

  .gutter__node--root-wide {
    justify-content: flex-start;
    padding-left: 2px;
  }

  .gutter__dot {
    @apply relative z-[1] rounded-full;
  }

  .gutter__dot--hub {
    @apply inline-flex shrink-0 items-center justify-center;
    box-sizing: border-box;
    width: max-content;
    min-width: var(--waterfall-gutter-hub);
    height: var(--waterfall-gutter-hub);
    padding-inline: 0;
    border: 1px solid var(--tree-accent);
    background-color: var(
      --tree-hub-bg,
      var(--item-state-bg, var(--color-base-100))
    );
  }

  .gutter__dot--hub--wide {
    padding-inline: 0.25rem;
  }

  .gutter__dot--leaf {
    width: var(--leaf-dot-size);
    height: var(--leaf-dot-size);
    background-color: var(--tree-accent);
  }
</style>
