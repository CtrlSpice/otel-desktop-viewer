<script lang="ts">
  import DetailStack from '@/components/shared/Detail/DetailStack.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
</script>

{#snippet result()}<DetailBubble label="Result">
    <p class="p-3 text-subtle">Select a run or test case to view details</p>
  </DetailBubble>{/snippet}
<DetailStack
  label="Evaluation details"
  storageKey="eval-detail-section-sizes"
  sections={[{ id: 'result', content: result }]}
/>
