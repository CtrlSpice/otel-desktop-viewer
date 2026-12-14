/** Ask before changing stored telemetry, including records hidden by filters. */
export function confirmDeleteAll(
  signal: 'trace' | 'metric' | 'log' | 'eval'
): boolean {
  const target = signal === 'eval' ? 'eval runs' : `${signal}s`
  return window.confirm(
    `Are you sure you want to delete ALL stored ${target}, including those outside the current filters?\n\nThis cannot be undone.`
  )
}
