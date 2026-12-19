<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { TestTube01Icon } from '@hugeicons/core-free-icons'
  import DetailStack from '@/components/shared/Detail/DetailStack.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
</script>

{#snippet evalIcon()}<HugeiconsIcon
    icon={TestTube01Icon}
    size={16}
    class="shrink-0 text-subtle"
    strokeWidth={1.5}
    aria-hidden="true"
  />{/snippet}

{#snippet result()}<DetailBubble label="Result" icon={evalIcon}>
    <p class="p-3 text-subtle">Select a run or test case to view details</p>
  </DetailBubble>{/snippet}
<DetailStack
  label="Evaluation details"
  storageKey="eval-detail-section-sizes"
  sections={[{ id: 'result', content: result }]}
/>
