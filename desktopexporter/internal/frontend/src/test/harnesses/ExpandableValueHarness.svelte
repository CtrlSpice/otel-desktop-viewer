<script lang="ts">
  // ExpandableValue takes its key as a snippet, which render() cannot pass
  // directly. This stands in for a field component.
  import ExpandableValue from '@/components/shared/Detail/ExpandableValue.svelte'
  import MarkdownText from '@/components/shared/MarkdownText.svelte'
  import type { AttributeValue } from '@/types/api-types'

  let {
    value,
    identity,
    blockClamp = false,
    renderMarkdown = false,
  }: {
    value: string
    identity?: AttributeValue | string
    blockClamp?: boolean
    renderMarkdown?: boolean
  } = $props()
</script>

{#snippet keyLabel()}
  <span class="detail-cell__key">field:</span>
{/snippet}

{#if renderMarkdown}
  <ExpandableValue {keyLabel} {value} {identity} {blockClamp}>
    <MarkdownText text={value} />
  </ExpandableValue>
{:else}
  <ExpandableValue {keyLabel} {value} {identity} {blockClamp} />
{/if}
