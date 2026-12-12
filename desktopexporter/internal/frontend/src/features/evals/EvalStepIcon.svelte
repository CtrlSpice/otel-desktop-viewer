<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    CircleIcon,
    SparklesIcon,
    ViewIcon,
    Wrench01Icon,
  } from '@hugeicons/core-free-icons'
  import { normalizeEvalStepKind, stepIconLabel } from './eval-steps'

  let {
    kind,
    hasError = false,
    color,
    tintOnError = true,
  }: {
    kind: string | null | undefined
    hasError?: boolean
    color: string
    tintOnError?: boolean
  } = $props()

  let normalized = $derived(normalizeEvalStepKind(kind))
  let label = $derived(stepIconLabel(kind, hasError))
</script>

<span
  class="eval-step-node"
  role="img"
  aria-label={label}
  data-step-kind={normalized}
  style:color={hasError && tintOnError ? 'var(--color-error)' : color}
>
  {#if normalized === 'model'}
    <HugeiconsIcon
      icon={SparklesIcon}
      size={13}
      strokeWidth={1.5}
      aria-hidden="true"
    />
  {:else if normalized === 'tool'}
    <HugeiconsIcon
      icon={Wrench01Icon}
      size={13}
      strokeWidth={1.5}
      aria-hidden="true"
    />
  {:else if normalized === 'observation'}
    <HugeiconsIcon
      icon={ViewIcon}
      size={13}
      strokeWidth={1.5}
      aria-hidden="true"
    />
  {:else}
    <HugeiconsIcon
      icon={CircleIcon}
      size={13}
      strokeWidth={1.5}
      aria-hidden="true"
    />
  {/if}
</span>

<style>
  .eval-step-node {
    position: relative;
    z-index: 1;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    line-height: 0;
  }
</style>
