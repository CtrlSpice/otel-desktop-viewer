<script lang="ts">
  import PageLayout from '@/components/shared/Layout/PageLayout.svelte'
  import ErrorNotice from '@/components/shared/ErrorNotice.svelte'
  import LoadingStatus from '@/components/shared/LoadingStatus.svelte'
  import EvalDetailPlaceholder from '@/features/evals/Detail/EvalDetailPlaceholder.svelte'
  import type { ImportFailure } from '@/types/import-types'

  let {
    importFailure = null,
    onViewIssue,
  }: {
    importFailure?: ImportFailure | null
    onViewIssue?: (event: MouseEvent) => void
  } = $props()
  const workspace = import('./EvalsWorkspace.svelte')
</script>

{#await workspace}
  <PageLayout
    mainTitle="Evals"
    items={[]}
    selectedID={null}
    drawerID="signal-drawer"
    drawerLabel="Evals"
    mainSurface="base"
    loading
  >
    {#snippet main()}<LoadingStatus
        pending
        label="Opening Evals…"
        class="p-6 text-sm"
      />{/snippet}
    {#snippet detail()}<EvalDetailPlaceholder />{/snippet}
  </PageLayout>
{:then module}
  <module.default {importFailure} {onViewIssue} />
{:catch}
  <PageLayout
    mainTitle="Evals"
    items={[]}
    selectedID={null}
    drawerID="signal-drawer"
    drawerLabel="Evals"
    mainSurface="base"
  >
    {#snippet main()}<ErrorNotice
        message="Could not load Evals. Reload the page to try again."
        class="mt-[var(--layout-gap)] shrink-0"
      />{/snippet}
    {#snippet detail()}<EvalDetailPlaceholder />{/snippet}
  </PageLayout>
{/await}
