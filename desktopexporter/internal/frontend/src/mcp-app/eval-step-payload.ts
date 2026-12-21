import type { EvalStep } from '@/types/eval-types'
import { decodeEvalStepDetailBase64 } from './decode-arrow'
import type { EvalStepInspectResult } from './types'

export function stepNeedsPayloadFetch(step: EvalStep): boolean {
  return (
    !step.payloadsLoaded &&
    step.input === null &&
    step.output === null &&
    step.extras === null
  )
}

export async function fetchEvalStepPayload(
  runId: string,
  stepId: string,
  onInspectEvalStep: (
    runId: string,
    stepId: string
  ) => Promise<EvalStepInspectResult | null>,
  onFetchArrowFrame?: (handleId: string) => Promise<string>
): Promise<EvalStep | null> {
  const result = await onInspectEvalStep(runId, stepId)
  if (!result) return null
  let frameBase64 = result.stepFrame ?? ''
  if (
    !frameBase64 &&
    result.encoding === 'arrow-handle' &&
    result.stepHandleId &&
    onFetchArrowFrame
  ) {
    frameBase64 = await onFetchArrowFrame(result.stepHandleId)
  }
  if (!frameBase64) return null
  return decodeEvalStepDetailBase64(frameBase64).step
}
