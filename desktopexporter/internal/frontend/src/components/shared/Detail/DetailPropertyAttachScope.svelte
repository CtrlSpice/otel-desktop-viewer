<script lang="ts">
  import type { Snippet } from 'svelte'
  import {
    setDetailPropertyAttachContext,
    type DetailPropertyAttachContext,
  } from './detail-property-attach-context'

  type Props = {
    context: DetailPropertyAttachContext
    children: Snippet
  }

  let { context, children }: Props = $props()

  setDetailPropertyAttachContext({
    get canAttach() {
      return context.canAttach
    },
    isAttached: payload => context.isAttached(payload),
    toggleAttach: payload => context.toggleAttach(payload),
  })
</script>

{@render children()}
