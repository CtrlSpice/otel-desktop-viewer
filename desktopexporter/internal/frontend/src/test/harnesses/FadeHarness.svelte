<script lang="ts">
  import { fade } from 'svelte/transition'

  let visible = $state(true)
</script>

<button type="button" onclick={() => (visible = !visible)}>
  {#if visible}
    <span transition:fade={{ duration: 300 }}>Shown</span>
  {:else}
    <span transition:fade={{ duration: 300 }}>Hidden</span>
  {/if}
</button>
