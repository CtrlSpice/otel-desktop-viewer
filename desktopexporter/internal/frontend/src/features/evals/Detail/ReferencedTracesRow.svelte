<script lang="ts">
  import { untrack } from 'svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import { createRead } from '@/services/reads'
  import type { AttributeValue } from '@/types/api-types'
  import {
    resolveEvalTelemetryInfo,
    type EvalTelemetryCheckResult,
  } from '../eval-telemetry-links'
  import StepTraceLink from '../StepTraceLink.svelte'
  import { extractReferencedTraceIds } from './referenced-traces'

  type Props = {
    output: AttributeValue | null | undefined
    excludeTraceId?: string | null
    active?: boolean
  }

  type VerifiedTraceItem = {
    readonly id: string
    readonly info: EvalTelemetryCheckResult
  }

  type VerifiedTraces = {
    readonly key: string
    readonly items: readonly VerifiedTraceItem[]
  }

  let { output, excludeTraceId = null, active = true }: Props = $props()

  const candidates = $derived(extractReferencedTraceIds(output, excludeTraceId))
  const candidatesKey = $derived(candidates.join(','))
  const verifiedRead = createRead<VerifiedTraces>()
  const visibleItems = $derived(
    active && verifiedRead.data?.key === candidatesKey
      ? verifiedRead.data.items
      : []
  )

  $effect(() => {
    const isActive = active
    const key = candidatesKey
    if (!key) {
      verifiedRead.clear()
      return
    }
    if (!isActive) return
    const ids = untrack(() => candidates)
    if (untrack(() => verifiedRead.data?.key === key)) {
      return
    }
    void verifiedRead.load(async signal => {
      const settled = await Promise.allSettled(
        ids.map(async id => {
          const info = await resolveEvalTelemetryInfo(id, null, signal, true)
          return info.traceMissing ? null : { id, info }
        })
      )
      const items: VerifiedTraceItem[] = []
      for (const entry of settled) {
        if (entry.status === 'fulfilled' && entry.value !== null) {
          items.push(entry.value)
        }
      }
      return { key, items }
    })
    return () => verifiedRead.cancel()
  })
</script>

{#if visibleItems.length > 0}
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
        {#each visibleItems as entry (entry.id)}
          <StepTraceLink
            variant="named"
            traceId={entry.id}
            showLogs={true}
            resolvedInfo={entry.info}
          />
        {/each}
      </div>
    {/snippet}
  </DetailProperty>
{/if}
