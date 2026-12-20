<script lang="ts">
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import {
    setDetailPropertyAttachContext,
    type DetailPropertyAttachPayload,
  } from '@/components/shared/Detail/detail-property-attach-context'
  import { structuredValueText } from '@/components/shared/Detail/detail-value'
  import { isToolStepKind } from '@/features/evals/eval-steps'
  import type { AttributeValue } from '@/types/api-types'
  import type { EvalStepPayloadSection } from './McpEvalDetail.svelte'

  type Props = {
    section: EvalStepPayloadSection
    showHeading: boolean
    fallbackLabel: string
    fallbackStepKind?: string | null
    canAttach: boolean
    attachedKeys: ReadonlySet<string>
    onToggleAttach?: (key: string, label: string, text: string) => void
  }

  let {
    section,
    showHeading,
    fallbackLabel,
    fallbackStepKind = null,
    canAttach,
    attachedKeys,
    onToggleAttach,
  }: Props = $props()

  const headingLabel = $derived(section.label || fallbackLabel)
  const headingKind = $derived(section.stepKind ?? fallbackStepKind)
  const isTool = $derived(isToolStepKind(headingKind))

  const fields = $derived.by(() => {
    const out: {
      name: 'input' | 'output' | 'extras'
      value: AttributeValue
    }[] = []
    if (section.input !== null)
      out.push({ name: 'input', value: section.input })
    if (section.output !== null) {
      out.push({ name: 'output', value: section.output })
    }
    if (section.extras !== null) {
      out.push({ name: 'extras', value: section.extras })
    }
    return out
  })

  function fieldContextKey(payload: DetailPropertyAttachPayload): string {
    const scopeRun = section.runId ?? ''
    const scopeStep = section.stepId ?? section.key
    return `eval-step-field:${scopeRun}:${scopeStep}:${payload.fieldName}:${payload.valueText}`
  }

  function fieldContextLabel(payload: DetailPropertyAttachPayload): string {
    return `${headingLabel} · ${payload.fieldName}`
  }

  function fieldContextText(payload: DetailPropertyAttachPayload): string {
    const typeSuffix = payload.fieldType ? ` (${payload.fieldType})` : ''
    const lines = [
      `Eval step field: ${payload.fieldName}${typeSuffix}`,
      `Step: ${headingLabel}${headingKind ? ` (${headingKind})` : ''}`,
    ]
    const idParts: string[] = []
    if (section.runId) idParts.push(`run_id=${section.runId}`)
    if (section.stepId) idParts.push(`step_id=${section.stepId}`)
    if (idParts.length > 0) lines.push(idParts.join(' '))
    lines.push(`${payload.fieldName}=${payload.valueText}`)
    return lines.join('\n')
  }

  setDetailPropertyAttachContext({
    get canAttach() {
      return canAttach && Boolean(onToggleAttach)
    },
    isAttached: payload => attachedKeys.has(fieldContextKey(payload)),
    toggleAttach: payload => {
      onToggleAttach?.(
        fieldContextKey(payload),
        fieldContextLabel(payload),
        fieldContextText(payload)
      )
    },
  })
</script>

<tbody class="mcp-eval-payload-group">
  {#if showHeading}
    <tr class="mcp-eval-payload-group__heading-row">
      <td class="mcp-eval-payload-group__heading-cell">
        <div class="mcp-eval-payload-group__heading">
          <span class="text-base-content">{headingLabel}</span>
          {#if headingKind}
            <span class="text-subtle">· {headingKind}</span>
          {/if}
        </div>
      </td>
    </tr>
  {/if}
  {#each fields as field (`${section.key}:${field.name}`)}
    <DetailProperty
      fieldName={field.name}
      fieldType={field.value.kind}
      typedValue={field.value}
      jsonText={structuredValueText(field.value)}
      preformatted={field.name === 'output' && isTool}
      sourceKey={section.key}
    />
  {/each}
</tbody>

<style lang="postcss">
  @reference "../app.css";

  .mcp-eval-payload-group__heading-cell {
    @apply p-0 pt-2 pb-0.5 text-xs font-normal;
    padding-inline: var(--pane-inline-inset);
  }

  .mcp-eval-payload-group__heading {
    @apply flex items-baseline gap-1.5;
  }
</style>
