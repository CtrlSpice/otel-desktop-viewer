<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    BarChartHorizontalIcon,
    BiohazardIcon,
    BubbleChatAddIcon,
    BubbleChatDoneIcon,
    Cancel01Icon,
  } from '@hugeicons/core-free-icons'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import { attributeValueCopy } from '@/components/shared/Detail/detail-value'
  import Identifier from '@/components/shared/Identifier.svelte'
  import LoadingStatus from '@/components/shared/LoadingStatus.svelte'
  import SignalDate from '@/components/shared/Cards/SignalDate.svelte'
  import ServiceDot from '@/components/shared/Visuals/ServiceDot.svelte'
  import type {
    Attribute,
    SpanData,
    WaterfallSpanNode,
  } from '@/types/api-types'
  import { getServiceName } from '@/utils/resource'
  import { formatDuration, formatDurationParts } from '@/utils/time'

  type ResolvedRow =
    | {
        id: string
        kind: 'attribute'
        attribute: Attribute
        owner: 'span' | 'resource' | 'scope'
        origin?: 'resource' | 'scope'
      }
    | {
        id: string
        kind: 'scalar'
        fieldName: string
        fieldType: 'string' | 'enum' | 'bytes' | 'uint32'
        fieldValue: string
        valueLabel?: string
        origin?: 'scope'
        identifier?: boolean
        clickableSpanId?: string
      }

  type Props = {
    spanNode: WaterfallSpanNode
    span: SpanData | null
    traceStartTime: bigint
    requestedFields?: readonly string[]
    loading: boolean
    error: string
    requestKey?: string | number
    canAttachContext: boolean
    isAttached: boolean
    onSelectSpan?: (spanId: string) => void
    onToggleAttach: (key: string, label: string, text: string) => void
    onClose: () => void
  }

  let {
    spanNode,
    span,
    traceStartTime,
    requestedFields = [],
    loading,
    error,
    requestKey,
    canAttachContext,
    isAttached,
    onSelectSpan,
    onToggleAttach,
    onClose,
  }: Props = $props()

  const summarySpan = $derived(span ?? spanNode.spanData)
  const isRoot = $derived(!summarySpan.parentSpanId)
  const serviceName = $derived(getServiceName(summarySpan.resource) ?? '')
  const durationParts = $derived(
    formatDurationParts(summarySpan.endTime - summarySpan.startTime)
  )

  function resolveRequestedRows(
    target: SpanData,
    fields: readonly string[]
  ): ResolvedRow[] {
    const out: ResolvedRow[] = []
    const seen = new Set<string>()

    const pushAttrMatches = (
      attrs: readonly Attribute[],
      key: string,
      owner: 'span' | 'resource' | 'scope',
      origin?: 'resource' | 'scope'
    ): boolean => {
      const dedupeKey = `${owner}-attr:${key}`
      const matches = attrs.filter(attr => attr.key === key)
      if (matches.length === 0) return false
      if (seen.has(dedupeKey)) return true
      seen.add(dedupeKey)
      matches.forEach((attribute, index) => {
        out.push({
          id: `${dedupeKey}:${attribute.id ?? index}`,
          kind: 'attribute',
          attribute,
          owner,
          origin,
        })
      })
      return true
    }

    const pushScalar = (row: ResolvedRow) => {
      if (seen.has(row.id)) return
      seen.add(row.id)
      out.push(row)
    }

    for (const rawKey of fields) {
      const spanAttrKey = rawKey.startsWith('span.') ? rawKey.slice(5) : rawKey
      if (pushAttrMatches(target.attributes, spanAttrKey, 'span')) {
        continue
      }

      const resourceAttrKey = rawKey.startsWith('resource.')
        ? rawKey.slice(9)
        : rawKey
      if (
        pushAttrMatches(
          target.resource.attributes,
          resourceAttrKey,
          'resource',
          'resource'
        )
      ) {
        continue
      }

      if (rawKey === 'scope.name') {
        if (target.scope.name) {
          pushScalar({
            id: 'scope-field:name',
            kind: 'scalar',
            fieldName: 'name',
            fieldType: 'string',
            fieldValue: target.scope.name,
            origin: 'scope',
          })
        }
        continue
      }
      if (rawKey === 'scope.version') {
        if (target.scope.version) {
          pushScalar({
            id: 'scope-field:version',
            kind: 'scalar',
            fieldName: 'version',
            fieldType: 'string',
            fieldValue: target.scope.version,
            origin: 'scope',
          })
        }
        continue
      }
      const scopeAttrKey = rawKey.startsWith('scope.')
        ? rawKey.slice(6)
        : rawKey
      if (
        pushAttrMatches(target.scope.attributes, scopeAttrKey, 'scope', 'scope')
      ) {
        continue
      }

      switch (rawKey) {
        case 'kind':
          pushScalar({
            id: 'builtin:kind',
            kind: 'scalar',
            fieldName: 'kind',
            fieldType: 'enum',
            fieldValue: target.kindCode.toString(),
            valueLabel: target.kind,
          })
          break
        case 'traceId':
          pushScalar({
            id: 'builtin:traceId',
            kind: 'scalar',
            fieldName: 'traceId',
            fieldType: 'bytes',
            fieldValue: target.traceId,
            identifier: true,
          })
          break
        case 'spanId':
          pushScalar({
            id: 'builtin:spanId',
            kind: 'scalar',
            fieldName: 'spanId',
            fieldType: 'bytes',
            fieldValue: target.spanId,
            identifier: true,
          })
          break
        case 'parentSpanId':
          if (target.parentSpanId) {
            pushScalar({
              id: 'builtin:parentSpanId',
              kind: 'scalar',
              fieldName: 'parentSpanId',
              fieldType: 'bytes',
              fieldValue: target.parentSpanId,
              clickableSpanId: target.parentSpanId,
            })
          }
          break
        case 'traceState':
          if (target.traceState) {
            pushScalar({
              id: 'builtin:traceState',
              kind: 'scalar',
              fieldName: 'traceState',
              fieldType: 'string',
              fieldValue: target.traceState,
            })
          }
          break
        case 'flags':
          pushScalar({
            id: 'builtin:flags',
            kind: 'scalar',
            fieldName: 'flags',
            fieldType: 'uint32',
            fieldValue: target.flags.toString(),
          })
          break
      }
    }

    return out
  }

  const resolvedRows = $derived(
    span && requestedFields.length > 0
      ? resolveRequestedRows(span, requestedFields)
      : []
  )

  function handleToggleAttach() {
    const attachSpan = span ?? spanNode.spanData
    const attachService = getServiceName(attachSpan.resource) ?? ''
    const key = `span:${attachSpan.traceId}:${attachSpan.spanId}`
    const baseName = attachSpan.name.trim() || attachSpan.spanId
    const label = attachService ? `${baseName} (${attachService})` : baseName
    const durationLabel = formatDuration(
      attachSpan.endTime - attachSpan.startTime
    )
    const lines = [
      `traceId: ${attachSpan.traceId}`,
      `spanId: ${attachSpan.spanId}`,
    ]
    if (attachSpan.parentSpanId) {
      lines.push(`parentSpanId: ${attachSpan.parentSpanId}`)
    }
    lines.push(
      `name: ${attachSpan.name}`,
      `kind: ${attachSpan.kindCode} (${attachSpan.kind})`,
      `duration: ${durationLabel}`,
      `status.code: ${attachSpan.statusCodeValue} (${attachSpan.statusCode})`
    )
    if (attachSpan.statusMessage) {
      lines.push(`status.message: ${attachSpan.statusMessage}`)
    }
    if (attachService) {
      lines.push(`service.name: ${attachService}`)
    }
    if (span) {
      for (const attr of span.attributes) {
        lines.push(`${attr.key}=${attributeValueCopy(attr.value)}`)
      }
      for (const event of span.events) {
        const attrs = event.attributes
          .map(attr => `${attr.key}=${attributeValueCopy(attr.value)}`)
          .join(', ')
        lines.push(
          attrs ? `event: ${event.name} (${attrs})` : `event: ${event.name}`
        )
      }
    }
    onToggleAttach(key, label, lines.join('\n'))
  }
</script>

{#snippet spanIcon()}
  <HugeiconsIcon
    icon={BarChartHorizontalIcon}
    size={16}
    class="shrink-0 text-subtle"
    strokeWidth={1.5}
  />
{/snippet}

<section class="mcp-span-detail" aria-label="Selected span details">
  <DetailBubble label="Span" icon={spanIcon}>
    {#snippet labelSuffix()}
      {#if isRoot}
        <span class="text-secondary"> · root</span>
      {/if}
    {/snippet}
    {#snippet action()}
      <div class="header-icon-controls" role="group" aria-label="Span actions">
        <LoadingStatus
          pending={loading && requestedFields.length > 0}
          {requestKey}
          label="Loading span…"
          compact
        />
        {#if canAttachContext}
          <button
            type="button"
            class="header-icon-button mcp-attach-btn tooltip tooltip-left"
            class:mcp-attach-btn--active={isAttached}
            aria-pressed={isAttached}
            aria-label={isAttached
              ? 'Remove span from chat'
              : 'Add span to chat'}
            data-tip={isAttached ? 'Remove from chat' : 'Add to chat'}
            onclick={handleToggleAttach}
          >
            <HugeiconsIcon
              icon={BubbleChatAddIcon}
              altIcon={BubbleChatDoneIcon}
              showAlt={isAttached}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          </button>
        {/if}
        <button
          type="button"
          class="header-icon-button tooltip tooltip-left"
          aria-label="Close span details"
          data-tip="Close span details"
          onclick={onClose}
        >
          <HugeiconsIcon
            icon={Cancel01Icon}
            size={16}
            strokeWidth={1.5}
            aria-hidden="true"
          />
        </button>
      </div>
    {/snippet}

    {#if spanNode.cyclePoint}
      <div
        class="detail-view__paradox detail-view__paradox--cycle-point"
        role="alert"
      >
        <HugeiconsIcon
          icon={BiohazardIcon}
          size="1em"
          strokeWidth={1.5}
          aria-hidden="true"
        /> Cycle detected: this span's reported parent is at or below it in the recovered
        branch, so following parent IDs would loop instead of reaching the trace root.
        Check the parent assignments in the emitting service.
      </div>
    {:else if spanNode.salvaged}
      <div class="detail-view__paradox" role="alert">
        {'\u26A0'} Recovered from a broken part of this trace: a parent link forms
        a loop, so this span has no place under the root.
      </div>
    {/if}

    <div class="mcp-span-summary">
      <div class="mcp-span-summary__header">
        <div class="flex min-w-0 flex-1 flex-wrap items-center gap-x-2">
          <ServiceDot service={serviceName} />
          <span class="mcp-span-summary__name">
            {summarySpan.name.trim() || summarySpan.spanId}
          </span>
          {#if serviceName}
            <span class="text-sm text-subtle">({serviceName})</span>
          {/if}
        </div>
        <div
          class="inline-flex shrink-0 items-center gap-2 text-sm tabular-nums"
        >
          {#if summarySpan.statusCodeValue === 2}
            <span
              class="size-2 shrink-0 self-center rounded-full bg-error"
              aria-hidden="true"
            ></span>
            <span class="text-base-content">
              {summarySpan.statusCodeValue} ({summarySpan.statusCode})
            </span>
          {:else}
            <span class="text-subtle">
              {summarySpan.statusCodeValue} ({summarySpan.statusCode})
            </span>
          {/if}
        </div>
      </div>

      {#if summarySpan.statusCodeValue !== 0 && summarySpan.statusCodeValue !== 1 && summarySpan.statusMessage}
        <p
          class="mcp-span-summary__message"
          class:mcp-span-summary__message--error={summarySpan.statusCodeValue ===
            2}
        >
          {summarySpan.statusMessage}
        </p>
      {/if}

      <div class="mcp-span-summary__timing">
        <SignalDate
          label="Start"
          timestamp={summarySpan.startTime}
          relativeTo={traceStartTime}
        />
        <span class="flex shrink-0 items-center gap-1">
          <span>Duration:</span>
          <span class="text-base-content">{durationParts.value}</span>
          <span class="text-base-content">{durationParts.unit}</span>
        </span>
      </div>
    </div>

    {#if error && requestedFields.length > 0}
      <p class="px-4 pb-2 text-sm text-papaya" role="alert">{error}</p>
    {/if}

    {#if resolvedRows.length > 0}
      <table
        class="detail-fields span-fields w-full"
        aria-label="Span fields"
        data-field-source="span"
      >
        <tbody>
          {#each resolvedRows as row (row.id)}
            {#if row.kind === 'attribute'}
              <DetailProperty
                fieldName={row.attribute.key}
                fieldType={row.attribute.value.kind}
                typedValue={row.attribute.value}
                fieldKind="attribute"
                fieldSource={row.owner}
                origin={row.origin}
              />
            {:else if row.clickableSpanId}
              <DetailProperty
                fieldName={row.fieldName}
                fieldType={row.fieldType}
                fieldValue={row.fieldValue}
              >
                {#snippet value()}
                  {#if onSelectSpan && row.clickableSpanId}
                    <button
                      type="button"
                      class="detail-cell__value link link-primary"
                      onclick={() => onSelectSpan(row.clickableSpanId!)}
                    >
                      <Identifier value={row.clickableSpanId} />
                    </button>
                  {:else}
                    <Identifier value={row.fieldValue} />
                  {/if}
                {/snippet}
              </DetailProperty>
            {:else}
              <DetailProperty
                fieldName={row.fieldName}
                fieldType={row.fieldType}
                fieldValue={row.fieldValue}
                valueLabel={row.valueLabel}
                origin={row.origin}
                identifier={row.identifier}
              />
            {/if}
          {/each}
        </tbody>
      </table>
    {/if}
  </DetailBubble>
</section>

<style lang="postcss">
  @reference "../app.css";

  .mcp-span-detail {
    @apply mt-2 flex flex-col gap-2;
  }

  .mcp-span-detail :global(.detail-bubble__disclosure) {
    overflow: visible;
  }

  .mcp-span-detail :global(.detail-bubble__content) {
    min-height: 0;
    max-height: 18rem;
    overflow-y: auto;
    scrollbar-width: thin;
  }

  .mcp-span-summary {
    @apply flex flex-col gap-1 py-2.5;
    padding-inline: var(--pane-inline-inset);
  }

  .mcp-span-summary__header {
    @apply flex min-w-0 items-baseline justify-between gap-3;
  }

  .mcp-span-summary__name {
    @apply text-card-title font-normal text-base-content;
    overflow-wrap: anywhere;
  }

  .mcp-span-summary__message {
    @apply m-0 text-sm text-subtle;
    overflow-wrap: anywhere;
  }

  .mcp-span-summary__message--error {
    color: var(--color-error);
  }

  .mcp-span-summary__timing {
    @apply flex min-h-[var(--signal-card-row-h)] flex-wrap items-center justify-between gap-x-4 text-sm text-subtle tabular-nums;
  }

  .mcp-attach-btn--active {
    background-color: var(--item-selected-bg);
    color: var(--color-primary);
  }

  .detail-view__paradox {
    @apply m-2 rounded px-3 py-2 text-xs text-base-content;
    background: color-mix(in srgb, var(--color-warning) 12%, transparent);
  }

  .detail-view__paradox--cycle-point {
    @apply text-error;
    background: color-mix(in srgb, var(--color-error) 12%, transparent);
  }

  .detail-view__paradox :global(svg) {
    display: inline-block;
    vertical-align: -0.125em;
  }
</style>
