<script lang="ts">
  import TelemetryIconLink from '@/components/shared/Detail/TelemetryIconLink.svelte'

  type Props = {
    traceId: string
    spanId?: string | null
    variant: 'icon' | 'named'
    showLogs?: boolean
  }

  let { traceId, spanId = null, variant, showLogs = true }: Props = $props()
</script>

<TelemetryIconLink {traceId} {spanId} {variant} {showLogs} />
