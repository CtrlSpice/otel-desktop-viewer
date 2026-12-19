<script lang="ts">
  import { tick } from 'svelte'
  import { createRead } from '@/services/reads'
  import type { EventData, TraceLogSummary } from '@/types/api-types'
  import LogCard from '@/features/logs/LogCard.svelte'
  import { LogIcon } from '@/icons'
  import EventsPanel from './EventsPanel.svelte'
  import { formatSignedDuration } from '@/utils/time'
  import { navigateToItem } from '@/route'
  import { telemetryAPI } from '@/services/telemetry-service'
  import { toolLogProvenance } from '@/utils/tool-event'

  type Props = {
    events: EventData[]
    logs: TraceLogSummary[]
    spanStartTime: bigint
    spanKey?: string
    selectedEventIndex?: number | null
    selectedLogRef?: string | null
  }

  let {
    events,
    logs,
    spanStartTime,
    spanKey,
    selectedEventIndex = null,
    selectedLogRef = null,
  }: Props = $props()

  let logProvenance = $state(
    new Map<string, NonNullable<ReturnType<typeof toolLogProvenance>>>()
  )
  const provenanceRead =
    createRead<Awaited<ReturnType<typeof telemetryAPI.getSpanLogs>>>()

  $effect(() => {
    logProvenance = new Map()
    if (
      !spanKey ||
      !logs.some(log =>
        ['tool.execution', 'tool.execution.start'].includes(log.eventName)
      )
    )
      return
    const [traceId, spanId] = spanKey.split('/')
    if (!traceId || !spanId) return
    void provenanceRead.load(
      signal => telemetryAPI.getSpanLogs(traceId, spanId, signal),
      records => {
        const entries = new Map<
          string,
          NonNullable<ReturnType<typeof toolLogProvenance>>
        >()
        for (const record of records) {
          if (record.traceId !== traceId || record.spanId !== spanId) continue
          const provenance = toolLogProvenance(record)
          if (provenance)
            entries.set(record.logRef, {
              ...provenance,
              description: `${provenance.description} · Event name: ${record.eventName}`,
            })
        }
        logProvenance = entries
      }
    )
    return () => provenanceRead.cancel()
  })

  $effect(() => {
    const logRef = selectedLogRef
    if (logRef === null) return
    void tick().then(() => {
      document
        .getElementById(`span-log-${logRef}`)
        ?.scrollIntoView?.({ block: 'start' })
    })
  })
</script>

<EventsPanel {events} {spanStartTime} {spanKey} {selectedEventIndex} />

{#each logs as log (log.logRef)}
  {@const provenance = logProvenance.get(log.logRef)}
  <section
    id={`span-log-${log.logRef}`}
    class="w-full"
    aria-label="Log summary"
  >
    <LogCard
      {log}
      activity={{
        name: provenance?.name || log.bodyPreview || log.eventName,
        ...provenance,
      }}
      offset={formatSignedDuration(log.timestamp - spanStartTime)}
      selected={log.logRef === selectedLogRef}
      onclick={logRef => navigateToItem('logs', logRef, 'push')}
    >
      {#snippet leadingIcon()}
        <LogIcon class="size-4 shrink-0" aria-hidden="true" />
        <span class="sr-only">{log.eventName ? 'Log event' : 'Log'}</span>
      {/snippet}
    </LogCard>
  </section>
{/each}
