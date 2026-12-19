<script lang="ts">
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import { createRead } from '@/services/reads'
  import type { AttributeValue } from '@/types/api-types'
  import { resolveEvalTelemetryInfo } from '../eval-telemetry-links'
  import StepTraceLink from '../StepTraceLink.svelte'
  import { extractReferencedTraceIds } from './referenced-traces'

  type Props = {
    output: AttributeValue | null | undefined
    excludeTraceId?: string | null
  }

  type VerifiedTraces = {
    readonly key: string
    readonly ids: readonly string[]
  }

  let { output, excludeTraceId = null }: Props = $props()

  const candidates = $derived(extractReferencedTraceIds(output, excludeTraceId))
  const candidatesKey = $derived(candidates.join(','))
  const verifiedRead = createRead<readonly string[]>()
  let verified = $state<VerifiedTraces | null>(null)
  const visibleIds = $derived(
    verified?.key === candidatesKey ? verified.ids : []
  )

  $effect(() => {
    const ids = candidates
    const key = candidatesKey
    verified = null
    if (ids.length === 0) {
      verifiedRead.clear()
      return
    }
    void verifiedRead.load(
      async signal => {
        const settled = await Promise.allSettled(
          ids.map(async id => {
            const info = await resolveEvalTelemetryInfo(id, null, signal, true)
            return info.traceMissing ? null : id
          })
        )
        signal.throwIfAborted()
        const existing: string[] = []
        for (const entry of settled) {
          if (entry.status === 'fulfilled' && entry.value !== null) {
            existing.push(entry.value)
          }
        }
        return existing
      },
      found => {
        verified = { key, ids: found }
      }
    )
    return () => verifiedRead.cancel()
  })
</script>

{#if visibleIds.length > 0}
  <DetailProperty
    fieldName="referenced_traces"
    fieldType=""
    fieldValue=""
    showType={false}
    showCopy={false}
    clampValue={false}
  >
    {#snippet value()}
      <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
        {#each visibleIds as id (id)}
          <StepTraceLink variant="named" traceId={id} showLogs={true} />
        {/each}
      </div>
    {/snippet}
  </DetailProperty>
{/if}
