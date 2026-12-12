<script lang="ts">
  import ExpandableValue from '@/components/shared/Detail/ExpandableValue.svelte'
  import type { DiffSegment } from './eval-diff'

  type Props = {
    segments: readonly DiffSegment[]
    identity?: string
    mono?: boolean
  }

  let { segments, identity, mono = false }: Props = $props()

  const plainMeasureText = $derived(segments.map(s => s.text).join(''))
  const expandIdentity = $derived(
    identity !== undefined
      ? `${identity}:${plainMeasureText}`
      : plainMeasureText
  )
  const valueClasses = $derived(
    mono
      ? 'eval-inline-diff__value font-mono'
      : 'eval-inline-diff__value font-sans'
  )
</script>

<div class="eval-inline-diff">
  <ExpandableValue
    value={plainMeasureText}
    identity={expandIdentity}
    valueClass={valueClasses}
  >
    <!-- prettier-ignore -->
    {#each segments as segment, idx (idx)}{#if segment.kind === 'equal'}{segment.text}{:else if segment.kind === 'removed'}<del class="eval-inline-diff__del">{segment.text}</del>{:else}<ins class="eval-inline-diff__ins">{segment.text}</ins>{/if}{/each}
  </ExpandableValue>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-inline-diff {
    @apply min-w-0 text-sm font-normal text-base-content;
  }

  .eval-inline-diff :global(.eval-inline-diff__value) {
    @apply m-0 min-w-0 text-sm font-normal text-base-content whitespace-pre-wrap;
    line-height: 1.5;
    overflow-wrap: anywhere;
    tab-size: 2;
  }

  .eval-inline-diff__del,
  .eval-inline-diff__ins {
    color: var(--color-base-content);
    border-radius: 0.25rem;
    padding-inline: 0.125rem;
    box-decoration-break: clone;
    -webkit-box-decoration-break: clone;
  }

  .eval-inline-diff__del {
    background-color: color-mix(in oklab, var(--color-error) 16%, transparent);
    text-decoration-line: line-through;
    text-decoration-color: color-mix(
      in oklab,
      var(--color-error) 75%,
      currentColor
    );
    text-decoration-thickness: 1.25px;
  }

  .eval-inline-diff__ins {
    background-color: color-mix(
      in oklab,
      var(--color-success) 16%,
      transparent
    );
    text-decoration-line: underline;
    text-decoration-style: solid;
    text-decoration-color: color-mix(
      in oklab,
      var(--color-success) 75%,
      currentColor
    );
    text-decoration-thickness: 1.5px;
    text-underline-offset: 2px;
  }
</style>
