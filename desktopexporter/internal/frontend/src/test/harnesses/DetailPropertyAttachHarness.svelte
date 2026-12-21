<script lang="ts">
  import type { ComponentProps } from 'svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import {
    setDetailPropertyAttachContext,
    type DetailPropertyAttachPayload,
  } from '@/components/shared/Detail/detail-property-attach-context'

  type Props = ComponentProps<typeof DetailProperty> & {
    onToggleAttach?: (payload: DetailPropertyAttachPayload) => void
  }

  let { onToggleAttach, ...fieldProps }: Props = $props()
  let attachedKeys = $state<ReadonlySet<string>>(new Set())

  const keyFor = (payload: DetailPropertyAttachPayload) =>
    `${payload.origin ?? ''}:${payload.fieldName}:${payload.valueText}`

  setDetailPropertyAttachContext({
    canAttach: true,
    isAttached: payload => attachedKeys.has(keyFor(payload)),
    toggleAttach: payload => {
      onToggleAttach?.(payload)
      const next = new Set(attachedKeys)
      const key = keyFor(payload)
      if (next.has(key)) next.delete(key)
      else next.add(key)
      attachedKeys = next
    },
  })
</script>

<table>
  <tbody>
    <DetailProperty {...fieldProps} />
  </tbody>
</table>
