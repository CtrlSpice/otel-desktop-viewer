import { render } from '@testing-library/svelte'
import type { Component, ComponentProps } from 'svelte'
import type { TimeContext } from '@/contexts/time-context.svelte'
import ContextHarness from './harnesses/ContextHarness.svelte'

/**
 * Renders a component inside route + time contexts.
 *
 * Set the URL with {@link setTestUrl} BEFORE calling this: both contexts read
 * the live URL at creation time.
 */
export function renderWithContexts<T extends Component<any>>(
  component: T,
  props?: ComponentProps<T>,
  options?: { onTimeContext?: (context: TimeContext) => void }
) {
  return render(ContextHarness, {
    props: {
      component,
      componentProps: props ?? {},
      onTimeContext: options?.onTimeContext,
    },
  })
}

/** Points the jsdom URL at `path` without adding a history entry. */
export function setTestUrl(path: string): void {
  window.history.replaceState(null, '', path)
}
