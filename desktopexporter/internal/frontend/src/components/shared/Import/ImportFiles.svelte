<script lang="ts">
  import { FileImportIcon } from '@hugeicons/core-free-icons'
  import { HugeiconsIcon } from '@hugeicons/svelte'

  let {
    onFiles,
    variant = 'compact',
  }: {
    onFiles: (files: File[]) => void
    variant?: 'compact' | 'featured'
  } = $props()
  let input = $state<HTMLInputElement | null>(null)
  const hint = 'Drop telemetry JSON files here or anywhere on the screen.'
  const formats = ['OTLP .json / .jsonl', '.eval', '.parquet', '.sqlite']
  const acceptTypes =
    '.json,.jsonl,.eval,.parquet,.db,.sqlite,.sqlite3,application/json,application/x-ndjson'

  function chooseFiles(event: Event) {
    const field = event.currentTarget
    if (!(field instanceof HTMLInputElement)) return
    const files = Array.from(field.files ?? [])
    field.value = ''
    if (files.length > 0) onFiles(files)
  }
</script>

{#if variant === 'featured'}
  <button
    type="button"
    class="import-featured"
    aria-label={`Import files. Drop telemetry or eval files here Or click to browse from anywhere on the screen ${formats.join(' ')}`}
    onclick={() => input?.click()}
  >
    <span class="import-featured__medallion" aria-hidden="true">
      <HugeiconsIcon
        icon={FileImportIcon}
        size={20}
        strokeWidth={1.5}
        aria-hidden="true"
      />
    </span>
    <span class="import-featured__copy">
      <span class="import-featured__title">
        Drop telemetry or eval files here
      </span>
      <span class="import-featured__subtitle">
        Or click to browse from anywhere on the screen
      </span>
    </span>
    <span class="import-featured__formats">
      {#each formats as format (format)}
        <span class="import-featured__pill">{format}</span>
      {/each}
    </span>
  </button>
{:else}
  <button
    type="button"
    class="item-state flex min-h-20 w-full flex-1 cursor-pointer flex-col items-center justify-center gap-2 rounded-xl border-2 border-dotted border-(--color-highlight-high) p-3 text-center text-sm"
    aria-label={`Import files. Drop telemetry or eval files here Or click to browse from anywhere on the screen ${formats.join(' ')}`}
    onclick={() => input?.click()}
  >
    <HugeiconsIcon
      icon={FileImportIcon}
      size={20}
      strokeWidth={1.5}
      class="shrink-0 text-base-content"
      aria-hidden="true"
    />
    <span class="max-w-[32ch] text-balance text-subtle">
      {hint}
    </span>
  </button>
{/if}
<input
  bind:this={input}
  type="file"
  accept={acceptTypes}
  multiple
  hidden
  aria-label="Choose telemetry JSON files"
  onchange={chooseFiles}
/>

<style lang="postcss">
  @reference '../../../app.css';

  .import-featured {
    @apply flex min-h-44 w-full cursor-pointer flex-col items-center justify-center gap-3 rounded-2xl px-6 py-7 text-center font-sans font-normal;
    border: 1.5px dashed var(--color-highlight-high);
    background:
      radial-gradient(
        ellipse 70% 65% at 50% 0%,
        color-mix(in oklch, var(--color-primary) 7%, var(--color-base-200)),
        transparent 85%
      ),
      var(--color-base-200);
    transition:
      border-color var(--motion-feedback-duration) var(--motion-settle-easing),
      background-color var(--motion-feedback-duration)
        var(--motion-settle-easing);
  }
  @media (hover: hover) {
    .import-featured:hover {
      border-color: var(--color-primary);
      background:
        radial-gradient(
          ellipse 70% 65% at 50% 0%,
          color-mix(in oklch, var(--color-primary) 11%, var(--color-base-200)),
          transparent 85%
        ),
        var(--color-base-200);
    }
  }
  .import-featured:focus-visible {
    border-color: var(--color-primary);
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: var(--focus-ring-offset);
  }
  .import-featured__medallion {
    @apply flex size-10 shrink-0 items-center justify-center rounded-full bg-base-100 text-base-content;
  }
  .import-featured__copy {
    @apply flex flex-col items-center gap-1;
  }
  .import-featured__title {
    @apply text-sm font-normal text-base-content;
  }
  .import-featured__subtitle {
    @apply text-xs font-normal text-subtle;
  }
  .import-featured__formats {
    @apply flex flex-wrap items-center justify-center gap-1.5;
  }
  .import-featured__pill {
    @apply rounded-full bg-base-100 px-2.5 py-0.5 text-xs font-normal text-subtle;
  }
</style>
