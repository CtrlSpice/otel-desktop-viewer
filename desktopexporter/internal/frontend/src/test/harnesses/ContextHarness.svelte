<script lang="ts">
  import { untrack, type Component } from 'svelte'
  import { createRouteContext } from '@/contexts/route-context.svelte'
  import {
    createTimeContext,
    type TimeContext,
  } from '@/contexts/time-context.svelte'
  import { createDataChanges } from '@/contexts/data-changes.svelte'

  // testing-library reserves the top-level `props` key during rerender.
  type Props = {
    component: Component<any>
    componentProps?: Record<string, unknown>
    onTimeContext?: (context: TimeContext) => void
  }
  let {
    component: TestComponent,
    componentProps = {},
    onTimeContext,
  }: Props = $props()

  createRouteContext()
  const timeContext = createTimeContext()
  untrack(() => onTimeContext?.(timeContext))
  createDataChanges()
</script>

<TestComponent {...componentProps} />
