<script lang="ts">
  import TelemetryIconLink from '@/components/shared/Detail/TelemetryIconLink.svelte'

  type Props = {
    traceID: string
    spanID?: string | null
    variant: 'icon' | 'named'
    showLogs?: boolean
  }

  let { traceID, spanID = null, variant, showLogs = true }: Props = $props()
</script>

<TelemetryIconLink {traceID} {spanID} {variant} {showLogs} />
