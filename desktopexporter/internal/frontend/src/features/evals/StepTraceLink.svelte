<script lang="ts">
  import TelemetryIconLink from '@/components/shared/Detail/TelemetryIconLink.svelte'
  import type { TelemetryCheckResult } from '@/components/shared/Detail/telemetry-links'

  type Props = {
    traceId: string
    spanId?: string | null
    variant: 'icon' | 'named'
    showLogs?: boolean
    resolvedInfo?: TelemetryCheckResult | null
  }

  let {
    traceId,
    spanId = null,
    variant,
    showLogs = true,
    resolvedInfo,
  }: Props = $props()
</script>

<TelemetryIconLink {traceId} {spanId} {variant} {showLogs} {resolvedInfo} />
