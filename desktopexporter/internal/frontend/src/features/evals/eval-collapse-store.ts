import { SvelteMap } from 'svelte/reactivity'

export type EvalTreeCollapseState = {
  readonly openCaseID: string | null
  readonly openInnerKeys: ReadonlySet<string>
}

/**
 * Session-scoped collapse state keyed by run or compare scope. Module scope
 * preserves active case and drill-down nodes across remounts, and bounded LRU
 * eviction caps memory use.
 */
const MAX_TRACKED_SCOPES = 32

const stateByScope = new SvelteMap<string, EvalTreeCollapseState>()

export function singleRunCollapseScope(runID: string): string {
  return `single:${runID}`
}

export function compareCollapseScope(
  baseRunID: string,
  targetIDs: readonly string[]
): string {
  return `compare:${baseRunID}:${targetIDs.join(',')}`
}

export function getEvalCollapseState(
  scope: string
): EvalTreeCollapseState | undefined {
  return stateByScope.get(scope)
}

export function setEvalCollapseState(
  scope: string,
  next: EvalTreeCollapseState
): void {
  const snapshot: EvalTreeCollapseState = {
    openCaseID: next.openCaseID,
    openInnerKeys: new Set(next.openInnerKeys),
  }
  if (stateByScope.has(scope)) {
    stateByScope.delete(scope)
  } else {
    while (stateByScope.size >= MAX_TRACKED_SCOPES) {
      const oldest = stateByScope.keys().next().value
      if (oldest === undefined) break
      stateByScope.delete(oldest)
    }
  }
  stateByScope.set(scope, snapshot)
}

/** Tests share module state, so each test starts from an empty store. */
export function resetEvalCollapseStoreForTests(): void {
  stateByScope.clear()
}
