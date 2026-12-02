<script lang="ts">
  import PageLayout from '@/components/shared/Layout/PageLayout.svelte'
  import { INGESTION_ISSUES_ID } from '@/components/shared/Import/IngestionIssues.svelte'
  import EvalDetailPlaceholder from '@/features/evals/Detail/EvalDetailPlaceholder.svelte'
  import type { ImportFailure } from '@/types/import-types'

  let {
    importFailure = null,
    onViewIssue,
  }: {
    importFailure?: ImportFailure | null
    onViewIssue?: (event: MouseEvent) => void
  } = $props()
</script>

<PageLayout
  mainTitle="Evals"
  items={[]}
  selectedID={null}
  drawerID="signal-drawer"
  drawerLabel="Evaluations"
  mainSurface="base"
>
  {#snippet main()}
    {#if importFailure}
      <div class="m-6 alert alert-error">
        <span>Import issue in {importFailure.fileName}.</span>
        <a class="link" href="/#{INGESTION_ISSUES_ID}" onclick={onViewIssue}>
          View issue
        </a>
      </div>
    {:else}
      <div class="p-6 text-sm text-subtle">
        <p>No evaluations imported yet.</p>
      </div>
    {/if}
  {/snippet}
  {#snippet detail()}<EvalDetailPlaceholder />{/snippet}
</PageLayout>
