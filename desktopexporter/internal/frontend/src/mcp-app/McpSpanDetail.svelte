<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    Alert02Icon,
    BarChartHorizontalIcon,
    BiohazardIcon,
    BubbleChatAddIcon,
    BubbleChatDoneIcon,
    Cancel01Icon,
    Flag01Icon,
    Link01Icon,
  } from '@hugeicons/core-free-icons'
  import DisclosureSignalCard from '@/components/shared/Cards/DisclosureSignalCard.svelte'
  import AttributeRows from '@/components/shared/Detail/AttributeRows.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import ErrorNotice from '@/components/shared/ErrorNotice.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import DetailPropertyAttachScope from '@/components/shared/Detail/DetailPropertyAttachScope.svelte'
  import {
    setDetailPropertyAttachContext,
    type DetailPropertyAttachContext,
    type DetailPropertyAttachPayload,
  } from '@/components/shared/Detail/detail-property-attach-context'
  import { attributeValueCopy } from '@/components/shared/Detail/detail-value'
  import { floatingTooltip } from '@/components/shared/utils/floating-tooltip'
  import UnavailableTelemetryReference from '@/components/shared/Detail/UnavailableTelemetryReference.svelte'
  import Identifier from '@/components/shared/Identifier.svelte'
  import LoadingStatus from '@/components/shared/LoadingStatus.svelte'
  import SignalDate from '@/components/shared/Cards/SignalDate.svelte'
  import ServiceDot from '@/components/shared/Visuals/ServiceDot.svelte'
  import EventsPanel from '@/features/traces/Detail/EventsPanel.svelte'
  import LogCard from '@/features/logs/LogCard.svelte'
  import { LogIcon } from '@/icons'
  import type {
    Attribute,
    EventData,
    LinkData,
    SpanData,
    TraceLogSummary,
    WaterfallSpanNode,
  } from '@/types/api-types'
  import { getTimeContextOptional } from '@/contexts/time-context.svelte'
  import { getServiceName } from '@/utils/resource'
  import {
    formatDuration,
    formatDurationParts,
    formatSignedDuration,
    formatTimestamp,
  } from '@/utils/time'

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
    logs?: TraceLogSummary[]
    traceStartTime: bigint
    availableSpanIds?: ReadonlySet<string>
    requestedFields?: readonly string[]
    selectedEventIndex?: number | null
    selectedLogRef?: string | null
    loading: boolean
    error: string
    requestKey?: string | number
    canAttachContext: boolean
    attachedKeys: ReadonlySet<string>
    isAttached: boolean
    onSelectSpan?: (spanId: string) => void
    onToggleAttach: (key: string, label: string, text: string) => void
    onClose: () => void
  }

  let {
    spanNode,
    span,
    logs = [],
    traceStartTime,
    availableSpanIds,
    requestedFields = [],
    selectedEventIndex = null,
    selectedLogRef = null,
    loading,
    error,
    requestKey,
    canAttachContext,
    attachedKeys,
    isAttached,
    onSelectSpan,
    onToggleAttach,
    onClose,
  }: Props = $props()

  const timeContext = getTimeContextOptional()
  const activeTimezone = $derived(timeContext?.tz ?? 'UTC')
  let expandedLogRefs = $state<ReadonlySet<string>>(new Set())

  const summarySpan = $derived(span ?? spanNode.spanData)
  const spanKey = $derived(`${summarySpan.traceId}/${summarySpan.spanId}`)
  const spanEvents = $derived(
    span
      ? span.events
      : 'links' in spanNode.spanData
        ? spanNode.spanData.events
        : []
  )
  const spanLinks = $derived(
    span
      ? span.links
      : 'links' in spanNode.spanData
        ? spanNode.spanData.links
        : []
  )
  const correlatedLogs = $derived(
    logs.filter(log => log.spanId === summarySpan.spanId)
  )
  const activityCount = $derived(spanEvents.length + correlatedLogs.length)
  const isRoot = $derived(!summarySpan.parentSpanId)
  const serviceName = $derived(getServiceName(summarySpan.resource) ?? '')
  const durationParts = $derived(
    formatDurationParts(summarySpan.endTime - summarySpan.startTime)
  )

  function fieldContextKey(payload: DetailPropertyAttachPayload): string {
    return `span-field:${summarySpan.traceId}:${summarySpan.spanId}:${payload.origin ?? ''}:${payload.fieldName}:${payload.valueText}`
  }

  function fieldContextLabel(payload: DetailPropertyAttachPayload): string {
    return `${summarySpan.name || summarySpan.spanId} · ${payload.fieldName}`
  }

  function fieldContextText(payload: DetailPropertyAttachPayload): string {
    const typeSuffix = payload.fieldType ? ` (${payload.fieldType})` : ''
    const originSuffix = payload.origin ? ` [${payload.origin}]` : ''
    const spanTitle = summarySpan.name || 'Unnamed span'
    const serviceSuffix = serviceName ? ` (${serviceName})` : ''
    return [
      `Span field: ${payload.fieldName}${typeSuffix}${originSuffix}`,
      `Span: ${spanTitle}${serviceSuffix}`,
      `trace_id=${summarySpan.traceId} span_id=${summarySpan.spanId}`,
      `${payload.fieldName}=${payload.valueText}`,
    ].join('\n')
  }

  setDetailPropertyAttachContext({
    get canAttach() {
      return canAttachContext
    },
    isAttached: payload => attachedKeys.has(fieldContextKey(payload)),
    toggleAttach: payload =>
      onToggleAttach(
        fieldContextKey(payload),
        fieldContextLabel(payload),
        fieldContextText(payload)
      ),
  })

  function fieldHeader(prefix: string, payload: DetailPropertyAttachPayload) {
    const typeSuffix = payload.fieldType ? ` (${payload.fieldType})` : ''
    const originSuffix = payload.origin ? ` [${payload.origin}]` : ''
    return `${prefix}: ${payload.fieldName}${typeSuffix}${originSuffix}`
  }

  function eventAttachContext(
    event: EventData,
    index: number
  ): DetailPropertyAttachContext {
    const keyFor = (payload: DetailPropertyAttachPayload) =>
      `event-field:${summarySpan.traceId}:${summarySpan.spanId}:${index}:${event.timestamp.toString()}:${payload.origin ?? ''}:${payload.fieldName}:${payload.valueText}`
    const eventName = event.name || `event ${index + 1}`
    return {
      get canAttach() {
        return canAttachContext
      },
      isAttached: payload => attachedKeys.has(keyFor(payload)),
      toggleAttach: payload => {
        const spanTitle = summarySpan.name || 'Unnamed span'
        const serviceSuffix = serviceName ? ` (${serviceName})` : ''
        onToggleAttach(
          keyFor(payload),
          `${eventName} · ${payload.fieldName}`,
          [
            fieldHeader('Event field', payload),
            `Event: ${eventName} (#${index + 1})`,
            `Span: ${spanTitle}${serviceSuffix}`,
            `trace_id=${summarySpan.traceId} span_id=${summarySpan.spanId}`,
            `${payload.fieldName}=${payload.valueText}`,
          ].join('\n')
        )
      },
    }
  }

  function logAttachContext(log: TraceLogSummary): DetailPropertyAttachContext {
    const keyFor = (payload: DetailPropertyAttachPayload) =>
      `log-field:${log.logRef}:${payload.origin ?? ''}:${payload.fieldName}:${payload.valueText}`
    const logTitle = log.eventName || log.serviceName || 'Log'
    return {
      get canAttach() {
        return canAttachContext
      },
      isAttached: payload => attachedKeys.has(keyFor(payload)),
      toggleAttach: payload => {
        const serviceSuffix = log.serviceName ? ` (${log.serviceName})` : ''
        onToggleAttach(
          keyFor(payload),
          `${logTitle} · ${payload.fieldName}`,
          [
            fieldHeader('Log field', payload),
            `Log: ${log.eventName || 'Log'}${serviceSuffix}`,
            `log_ref=${log.logRef} trace_id=${summarySpan.traceId} span_id=${log.spanId || summarySpan.spanId}`,
            `${payload.fieldName}=${payload.valueText}`,
          ].join('\n')
        )
      },
    }
  }

  function linkAttachContext(
    link: LinkData,
    index: number
  ): DetailPropertyAttachContext {
    const keyFor = (payload: DetailPropertyAttachPayload) =>
      `link-field:${summarySpan.traceId}:${summarySpan.spanId}:${index}:${link.traceId ?? ''}:${link.spanId ?? ''}:${payload.origin ?? ''}:${payload.fieldName}:${payload.valueText}`
    const targetLabel = linkLabel(link)
    return {
      get canAttach() {
        return canAttachContext
      },
      isAttached: payload => attachedKeys.has(keyFor(payload)),
      toggleAttach: payload => {
        const spanTitle = summarySpan.name || 'Unnamed span'
        const serviceSuffix = serviceName ? ` (${serviceName})` : ''
        onToggleAttach(
          keyFor(payload),
          `${targetLabel} · ${payload.fieldName}`,
          [
            fieldHeader('Link field', payload),
            `Link: ${targetLabel} (#${index + 1})`,
            `target_trace_id=${link.traceId ?? 'null'} target_span_id=${link.spanId ?? 'null'}`,
            `Source span: ${spanTitle}${serviceSuffix}`,
            `trace_id=${summarySpan.traceId} span_id=${summarySpan.spanId}`,
            `${payload.fieldName}=${payload.valueText}`,
          ].join('\n')
        )
      },
    }
  }

  function canSelectTargetSpan(targetSpanId: string): boolean {
    if (!onSelectSpan) return false
    return availableSpanIds ? availableSpanIds.has(targetSpanId) : true
  }

  function toggleLogExpanded(logRef: string) {
    const next = new Set(expandedLogRefs)
    if (next.has(logRef)) next.delete(logRef)
    else next.add(logRef)
    expandedLogRefs = next
  }

  $effect(() => {
    void spanKey
    expandedLogRefs = new Set()
  })

  $effect(() => {
    const logRef = selectedLogRef
    if (logRef === null) return
    untrack(() => {
      const next = new Set(expandedLogRefs)
      if (!next.has(logRef)) {
        next.add(logRef)
        expandedLogRefs = next
      }
    })
    void tick().then(() => {
      document
        .getElementById(`span-log-${logRef}`)
        ?.scrollIntoView?.({ block: 'start' })
    })
  })

  function linkFieldCount(link: LinkData): number {
    let n = 3
    n += link.attributes.length
    if (link.droppedAttributesCount > 0) n++
    if (link.flags > 0) n++
    return n
  }

  function linkLabel(link: LinkData): string {
    if (!link.summary) return link.traceId ?? 'Invalid link target'
    const { target } = link.summary
    if (target) {
      const label = target.name.trim() || link.spanId || 'Unnamed span'
      return target.serviceName.trim()
        ? `${label} (${target.serviceName})`
        : label
    }
    return link.spanId && link.traceId
      ? `${link.traceId} / ${link.spanId}`
      : 'Invalid link target'
  }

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

  function eventCardContextKey(event: EventData, index: number): string {
    return `span-event:${summarySpan.traceId}:${summarySpan.spanId}:${index}:${event.timestamp.toString()}:${event.name}`
  }

  function handleToggleAttachEvent(event: EventData, index: number) {
    const key = eventCardContextKey(event, index)
    const eventName = event.name || `event ${index + 1}`
    const spanTitle = summarySpan.name.trim() || summarySpan.spanId
    const serviceSuffix = serviceName ? ` (${serviceName})` : ''
    const label = `${spanTitle} · ${eventName}`
    const lines = [
      `Event: ${eventName} (#${index + 1})`,
      `timeUnixNano: ${event.timestamp.toString()} (${formatTimestamp(event.timestamp, activeTimezone, 'milliseconds')})`,
      `Span: ${spanTitle}${serviceSuffix}`,
      `traceId: ${summarySpan.traceId}`,
      `spanId: ${summarySpan.spanId}`,
    ]
    for (const attr of event.attributes) {
      lines.push(`${attr.key}=${attributeValueCopy(attr.value)}`)
    }
    if (event.droppedAttributesCount > 0) {
      lines.push(`droppedAttributesCount: ${event.droppedAttributesCount}`)
    }
    onToggleAttach(key, label, lines.join('\n'))
  }

  function logCardContextKey(log: TraceLogSummary): string {
    return `span-log:${log.logRef}`
  }

  function handleToggleAttachLog(log: TraceLogSummary) {
    const key = logCardContextKey(log)
    const severityDisplay = log.severityText
      ? `${log.severityNumber} (${log.severityText})`
      : String(log.severityNumber)
    const title = log.eventName.trim() || log.serviceName.trim() || 'Log'
    const label = log.severityText ? `${title} (${log.severityText})` : title
    const lines = [
      `Log: ${title}`,
      `logRef: ${log.logRef}`,
      `timeUnixNano: ${log.timestamp.toString()} (${formatTimestamp(log.timestamp, activeTimezone, 'milliseconds')})`,
      `severity: ${severityDisplay}`,
    ]
    if (log.serviceName) {
      lines.push(`service.name: ${log.serviceName}`)
    }
    if (log.eventName) {
      lines.push(`eventName: ${log.eventName}`)
    }
    if (log.bodyPreview) {
      lines.push(`bodyPreview: ${log.bodyPreview}`)
    }
    lines.push(`traceId: ${summarySpan.traceId}`)
    lines.push(`spanId: ${log.spanId || summarySpan.spanId}`)
    onToggleAttach(key, label, lines.join('\n'))
  }

  function linkCardContextKey(link: LinkData, index: number): string {
    return `span-link:${summarySpan.traceId}:${summarySpan.spanId}:${index}:${link.traceId ?? ''}:${link.spanId ?? ''}`
  }

  function handleToggleAttachLink(link: LinkData, index: number) {
    const key = linkCardContextKey(link, index)
    const targetLabel = linkLabel(link)
    const spanTitle = summarySpan.name.trim() || summarySpan.spanId
    const serviceSuffix = serviceName ? ` (${serviceName})` : ''
    const label = `Link · ${targetLabel}`
    const lines = [
      `Link (#${index + 1}): ${targetLabel}`,
      `source.span: ${spanTitle}${serviceSuffix}`,
      `source.traceId: ${summarySpan.traceId}`,
      `source.spanId: ${summarySpan.spanId}`,
      `target.traceId: ${link.traceId ?? 'null'}`,
      `target.spanId: ${link.spanId ?? 'null'}`,
    ]
    if (link.summary?.target) {
      if (link.summary.target.name.trim()) {
        lines.push(`target.name: ${link.summary.target.name.trim()}`)
      }
      if (link.summary.target.serviceName.trim()) {
        lines.push(
          `target.service.name: ${link.summary.target.serviceName.trim()}`
        )
      }
    }
    if (link.traceState) {
      lines.push(`traceState: ${link.traceState}`)
    }
    if (link.flags > 0) {
      lines.push(`flags: ${link.flags}`)
    }
    for (const attr of link.attributes) {
      lines.push(`${attr.key}=${attributeValueCopy(attr.value)}`)
    }
    if (link.droppedAttributesCount > 0) {
      lines.push(`droppedAttributesCount: ${link.droppedAttributesCount}`)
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

{#snippet eventsIcon()}
  <HugeiconsIcon
    icon={Flag01Icon}
    size={16}
    class="shrink-0 text-subtle"
    strokeWidth={1.5}
    aria-hidden="true"
  />
{/snippet}

{#snippet linksIcon()}
  <HugeiconsIcon
    icon={Link01Icon}
    size={16}
    class="shrink-0 text-subtle"
    strokeWidth={1.5}
    aria-hidden="true"
  />
{/snippet}

{#snippet cardAttachButton(
  attached: boolean,
  ariaLabel: string,
  onToggle: () => void
)}
  <button
    type="button"
    class="header-icon-button mcp-card-attach-btn"
    class:mcp-attach-btn--active={attached}
    aria-pressed={attached}
    aria-label={ariaLabel}
    use:floatingTooltip={attached ? 'Remove from chat' : 'Add to chat'}
    onclick={e => {
      e.stopPropagation()
      onToggle()
    }}
  >
    <HugeiconsIcon
      icon={BubbleChatAddIcon}
      altIcon={BubbleChatDoneIcon}
      showAlt={attached}
      size={16}
      strokeWidth={1.5}
      aria-hidden="true"
    />
  </button>
{/snippet}

{#snippet eventCardAction(event: EventData, index: number)}
  {@const eventAttached = attachedKeys.has(eventCardContextKey(event, index))}
  {@const eventName = event.name || `event ${index + 1}`}
  {@render cardAttachButton(
    eventAttached,
    eventAttached
      ? `Remove event ${eventName} from chat`
      : `Add event ${eventName} to chat`,
    () => handleToggleAttachEvent(event, index)
  )}
{/snippet}

{#snippet invalidLinkIcon()}
  <span
    class="mcp-links__warning"
    title="Invalid link target"
    aria-hidden="true"
  >
    <HugeiconsIcon icon={Alert02Icon} size="1em" strokeWidth={1.5} />
  </span>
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
          pending={loading}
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
            disabled={loading && !span}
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

    {#if error}
      <ErrorNotice message={error} class="px-4 pb-2" />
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
                  {#if row.clickableSpanId && canSelectTargetSpan(row.clickableSpanId)}
                    <button
                      type="button"
                      class="detail-cell__value link link-primary"
                      onclick={() => onSelectSpan?.(row.clickableSpanId!)}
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

  {#if activityCount > 0}
    <DetailBubble label="Events" icon={eventsIcon} count={activityCount}>
      <div class="mcp-span-subsection__list" aria-label="Span events and logs">
        <EventsPanel
          events={spanEvents}
          spanStartTime={summarySpan.startTime}
          {spanKey}
          {selectedEventIndex}
          attachContextForEvent={eventAttachContext}
          eventAction={canAttachContext ? eventCardAction : undefined}
        />
        {#each correlatedLogs as log (log.logRef)}
          {@const logExpanded = expandedLogRefs.has(log.logRef)}
          {@const logAttached = attachedKeys.has(logCardContextKey(log))}
          {#snippet logCardAction()}
            {@const logTitle =
              log.eventName.trim() || log.serviceName.trim() || 'log'}
            {@render cardAttachButton(
              logAttached,
              logAttached
                ? `Remove log ${logTitle} from chat`
                : `Add log ${logTitle} to chat`,
              () => handleToggleAttachLog(log)
            )}
          {/snippet}
          <section
            id={`span-log-${log.logRef}`}
            class="w-full"
            aria-label="Log summary"
          >
            <LogCard
              {log}
              offset={formatSignedDuration(
                log.timestamp - summarySpan.startTime
              )}
              selected={log.logRef === selectedLogRef || logExpanded}
              trailingAction={canAttachContext ? logCardAction : undefined}
              onclick={() => toggleLogExpanded(log.logRef)}
            >
              {#snippet leadingIcon()}
                <LogIcon class="size-4 shrink-0" aria-hidden="true" />
                <span class="sr-only">
                  {log.eventName ? 'Log event' : 'Log'}
                </span>
              {/snippet}
            </LogCard>
            {#if logExpanded}
              <DetailPropertyAttachScope context={logAttachContext(log)}>
                <table
                  class="detail-fields w-full"
                  aria-label="Log summary details"
                >
                  <tbody>
                    <DetailProperty
                      fieldName="timeUnixNano"
                      fieldValue={log.timestamp.toString()}
                      timestampLabel={formatTimestamp(
                        log.timestamp,
                        activeTimezone,
                        'milliseconds'
                      )}
                      fieldType="fixed64"
                    />
                    <DetailProperty
                      fieldName="severityNumber"
                      fieldValue={log.severityNumber.toString()}
                      valueLabel={log.severityText || undefined}
                      fieldType="enum"
                    />
                    {#if log.eventName}
                      <DetailProperty
                        fieldName="eventName"
                        fieldValue={log.eventName}
                        fieldType="string"
                      />
                    {/if}
                    {#if log.serviceName}
                      <DetailProperty
                        fieldName="service.name"
                        fieldValue={log.serviceName}
                        fieldType="string"
                      />
                    {/if}
                    {#if log.bodyPreview}
                      <DetailProperty
                        fieldName="bodyPreview"
                        fieldValue={log.bodyPreview}
                        fieldType={log.bodyType ?? 'string'}
                      />
                    {/if}
                    {#if log.spanId}
                      <DetailProperty
                        fieldName="spanId"
                        fieldValue={log.spanId}
                        fieldType="bytes"
                        identifier
                      />
                    {/if}
                  </tbody>
                </table>
              </DetailPropertyAttachScope>
            {/if}
          </section>
        {/each}
      </div>
    </DetailBubble>
  {/if}

  {#if spanLinks.length > 0}
    <DetailBubble label="Links" icon={linksIcon} count={spanLinks.length}>
      <div class="mcp-span-subsection__list" aria-label="Span links">
        {#each spanLinks as link, index (index)}
          {@const invalid = !link.traceId || !link.spanId}
          {@const linkAttached = attachedKeys.has(
            linkCardContextKey(link, index)
          )}
          {@const targetName = linkLabel(link)}
          {@const sameTraceSpanId =
            link.traceId === summarySpan.traceId &&
            link.spanId &&
            canSelectTargetSpan(link.spanId)
              ? link.spanId
              : null}
          {#snippet linkCardAction()}
            {@render cardAttachButton(
              linkAttached,
              linkAttached
                ? `Remove link ${targetName} from chat`
                : `Add link ${targetName} to chat`,
              () => handleToggleAttachLink(link, index)
            )}
          {/snippet}
          <DisclosureSignalCard
            identity={JSON.stringify([
              spanKey,
              index,
              link.traceId,
              link.spanId,
            ])}
            wrapTitle
            title={targetName}
            trailingAction={canAttachContext ? linkCardAction : undefined}
            description={link.summary
              ? undefined
              : (link.spanId ?? 'Missing span ID')}
            descriptionIsID={!link.summary && !!link.spanId}
          >
            {#snippet titleContent()}
              {#if !link.summary}
                {#if link.traceId}<Identifier
                    value={link.traceId}
                  />{:else}Invalid link target{/if}
              {:else if link.summary.target}
                {#if link.summary.target.name.trim()}{link.summary.target.name.trim()}
                {:else if link.spanId}<Identifier
                    value={link.spanId}
                  />{:else}Unnamed span{/if}
                {#if link.summary.target.serviceName.trim()}
                  ({link.summary.target.serviceName.trim()}){/if}
              {:else if link.spanId && link.traceId}
                <UnavailableTelemetryReference
                  traceId={link.traceId}
                  spanId={link.spanId}
                />
              {:else}Invalid link target{/if}
              <span class="text-sm text-subtle">{' · Link'}</span>
            {/snippet}
            {#snippet badge()}
              {#if invalid}{@render invalidLinkIcon()}{/if}
              <span class="badge-count tabular-nums">
                {linkFieldCount(link)} fields
              </span>
            {/snippet}
            <DetailPropertyAttachScope context={linkAttachContext(link, index)}>
              <table
                class="detail-fields w-full"
                aria-label="Link {link.traceId ?? 'invalid target'}"
              >
                <tbody>
                  <DetailProperty
                    fieldName="traceId"
                    fieldType="bytes | null"
                    fieldValue={link.traceId ?? 'null'}
                  >
                    {#snippet value()}
                      {#if sameTraceSpanId && link.traceId}
                        <button
                          type="button"
                          class="detail-cell__value link link-primary"
                          onclick={() => onSelectSpan?.(sameTraceSpanId)}
                        >
                          <Identifier value={link.traceId} />
                        </button>
                      {:else if link.traceId}
                        <Identifier value={link.traceId} />
                      {:else}
                        <span class="detail-cell__value">null</span>
                      {/if}
                    {/snippet}
                  </DetailProperty>
                  <DetailProperty
                    fieldName="spanId"
                    fieldType="bytes | null"
                    fieldValue={link.spanId ?? 'null'}
                  >
                    {#snippet value()}
                      {#if sameTraceSpanId}
                        <button
                          type="button"
                          class="detail-cell__value link link-primary"
                          onclick={() => onSelectSpan?.(sameTraceSpanId)}
                        >
                          <Identifier value={sameTraceSpanId} />
                        </button>
                      {:else if link.spanId}
                        <Identifier value={link.spanId} />
                      {:else}
                        <span class="detail-cell__value">null</span>
                      {/if}
                    {/snippet}
                  </DetailProperty>
                  <DetailProperty
                    fieldName="traceState"
                    fieldValue={link.traceState}
                    fieldType="string"
                  />
                  <AttributeRows
                    attributes={link.attributes}
                    owner={`link ${index + 1}`}
                    source="link"
                  />
                  {#if link.flags > 0}
                    <DetailProperty
                      fieldName="flags"
                      fieldValue={link.flags.toString()}
                      fieldType="uint32"
                    />
                  {/if}
                  {#if link.droppedAttributesCount > 0}
                    <DetailProperty
                      fieldName="droppedAttributesCount"
                      fieldValue={link.droppedAttributesCount.toString()}
                      fieldType="uint32"
                    />
                  {/if}
                </tbody>
              </table>
            </DetailPropertyAttachScope>
          </DisclosureSignalCard>
        {/each}
      </div>
    </DetailBubble>
  {/if}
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

  .mcp-span-subsection__list {
    @apply flex flex-col gap-1 pt-1;
  }

  .mcp-links__warning {
    @apply text-warning inline-flex flex-none text-sm;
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

  .mcp-card-attach-btn {
    @apply size-6 shrink-0;
    color: var(--color-subtle);
  }

  .mcp-card-attach-btn:hover,
  .mcp-card-attach-btn:focus-visible {
    color: var(--color-base-content);
  }

  .mcp-card-attach-btn.mcp-attach-btn--active {
    color: var(--color-primary);
  }

  .mcp-span-detail :global(.signal-row__trailing-spacer) {
    width: var(--trailing-action-w, 0px);
    margin-left: 0;
  }

  .mcp-span-detail
    :global(
      .signal-card-with-action:has(.mcp-card-attach-btn:hover)
        > .signal-row:not(:disabled)
    ) {
    background-color: var(--item-state-bg);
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
