<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { LogData } from '@/types/api-types'
  import { LogIcon } from '@/icons'
  import ExportButton from '@/components/shared/Detail/ExportButton.svelte'
  import ErrorNotice from '@/components/shared/ErrorNotice.svelte'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import { readOTLPText } from '@/services/files/export-service'
  import DetailStack from '@/components/shared/Detail/DetailStack.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import DetailViews from '@/components/shared/Detail/DetailViews.svelte'
  import DetailViewTabs, {
    type DetailViewMode,
  } from '@/components/shared/Detail/DetailViewTabs.svelte'
  import ScrollToTopButton from '@/components/shared/ScrollToTopButton.svelte'
  import LogField from '@/components/shared/Detail/DetailProperty.svelte'
  import AttributeRows from '@/components/shared/Detail/AttributeRows.svelte'
  import AssociatedTrace from '@/components/shared/Detail/AssociatedTrace.svelte'
  import { severityLabel as buildSeverityLabel } from '@/features/logs/log-severity'
  import LogSeverity from './LogSeverity.svelte'
  import { formatTimestamp } from '@/utils/time'
  import { getTimeContext } from '@/contexts/time-context.svelte'
  import {
    revealDetailField,
    type DetailFieldTarget,
  } from '@/components/shared/Detail/reveal-detail-field'

  type Props = {
    log: LogData | undefined
    footer?: Snippet
    fieldTarget?: DetailFieldTarget
    detailView?: DetailViewMode
    loading?: boolean
    error?: string
  }

  let {
    log,
    footer,
    fieldTarget,
    detailView = $bindable<DetailViewMode>('fields'),
    loading = false,
    error = '',
  }: Props = $props()
  const detailViewID = $props.id()
  let rawLog = $state.raw<LogData>()
  $effect.pre(() => {
    if (!log) rawLog = undefined
  })
  const actionLog = $derived(detailView === 'raw' ? (rawLog ?? log) : log)
  const exportURL = $derived(
    log ? `/export/logs/${encodeURIComponent(log.logRef)}` : ''
  )
  const loadLogJSON = $derived.by(() => {
    const id = actionLog?.logRef
    return id
      ? (signal: AbortSignal) => readOTLPText('log', id, signal)
      : undefined
  })
  let resolvedTarget = $derived(
    fieldTarget?.source === 'log' &&
      fieldTarget.kind === 'field' &&
      fieldTarget.key === 'timestamp' &&
      log
      ? {
          ...fieldTarget,
          key: log.timestamp === 0n ? 'observedTimeUnixNano' : 'timeUnixNano',
        }
      : fieldTarget
  )

  let timeContext = getTimeContext()
  let scrollEl = $state<HTMLDivElement | null>(null)
  let scrolled = $state(false)

  function scrollToTop() {
    scrollEl?.scrollTo({
      top: 0,
      behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches
        ? 'auto'
        : 'smooth',
    })
  }

  $effect(() => {
    const scroll = scrollEl
    if (!scroll) {
      scrolled = false
      return
    }
    const update = () => {
      scrolled = scroll.scrollTop > 1
    }
    update()
    scroll.addEventListener('scroll', update)
    return () => scroll.removeEventListener('scroll', update)
  })

  let severityLabel = $derived(
    log ? buildSeverityLabel(log.severityText, log.severityNumber) : ''
  )
</script>

{#snippet logIcon()}<LogIcon
    class="size-4 shrink-0 text-subtle"
    aria-hidden="true"
  />{/snippet}

{#snippet logActions()}
  <DetailViewTabs id={detailViewID} bind:view={detailView} />
  {#if actionLog}
    <div class="header-icon-controls" role="group" aria-label="Log actions">
      <ValueCopyButton
        label="log"
        tooltip="Copy log"
        loadText={loadLogJSON}
        sourceKey={actionLog}
      />
      <ExportButton
        signal="log"
        id={actionLog.logRef}
        tooltipPlacement="left"
      />
    </div>
  {/if}
{/snippet}

{#snippet logSection()}
  <DetailBubble label="Log" icon={logIcon} action={logActions} contained>
    {#if error}<ErrorNotice
        message={`Error: ${error}`}
        class="mt-[var(--layout-gap)] shrink-0"
      />{/if}
    {#if log}
      {#if actionLog?.traceId}
        <div class="log-detail-panel__trace">
          <AssociatedTrace
            traceId={actionLog.traceId}
            spanId={actionLog.spanId}
          />
        </div>
      {/if}
      <div class="log-detail-panel__body">
        <div class="log-detail-panel__scroll" bind:this={scrollEl}>
          <DetailViews
            id={detailViewID}
            showTabs={false}
            bind:view={detailView}
            record={log}
            refreshKey={log}
            bind:displayedRecord={rawLog}
            wholeURL={exportURL}
            scopes={[
              {
                id: 'log',
                label: 'Log',
                url: exportURL,
              },
            ]}
            reveal={resolvedTarget}
          >
            <table
              class="detail-fields w-full"
              aria-label="Log fields"
              data-field-source="log"
            >
              <tbody>
                <LogField
                  fieldName="timeUnixNano"
                  fieldType="fixed64"
                  fieldValue={log.timestamp.toString()}
                  timestampLabel={formatTimestamp(
                    log.timestamp,
                    timeContext.tz,
                    'milliseconds'
                  )}
                />
                <LogField
                  fieldName="observedTimeUnixNano"
                  fieldType="fixed64"
                  fieldValue={log.observedTimestamp.toString()}
                  timestampLabel={formatTimestamp(
                    log.observedTimestamp,
                    timeContext.tz,
                    'milliseconds'
                  )}
                />
                <LogField
                  fieldName="severityText"
                  fieldType="string"
                  fieldValue={log.severityText}
                >
                  {#snippet value()}<LogSeverity
                      number={log.severityNumber}
                      text={log.severityText}
                    >
                      {log.severityText === '' ? '""' : log.severityText}
                    </LogSeverity>{/snippet}
                </LogField>
                <LogField
                  fieldName="severityNumber"
                  fieldType="enum"
                  fieldValue={String(log.severityNumber)}
                >
                  {#snippet value()}<LogSeverity
                      number={log.severityNumber}
                      text={log.severityText}
                    >
                      {log.severityNumber} ({severityLabel})
                    </LogSeverity>{/snippet}
                </LogField>
                {#if log.spanId && !log.traceId}
                  <LogField
                    identifier
                    fieldName="spanId"
                    fieldType="bytes"
                    fieldValue={log.spanId}
                  />
                {/if}
                {#if log.body}
                  <LogField
                    fieldName="body"
                    fieldSource="log"
                    fieldType={log.body.kind}
                    typedValue={log.body}
                  />
                {/if}
                <LogField
                  fieldName="eventName"
                  fieldType="string"
                  fieldValue={log.eventName}
                />
                <LogField
                  fieldName="flags"
                  fieldType="uint32"
                  fieldValue={String(log.flags)}
                />
                <LogField
                  fieldName="droppedAttributesCount"
                  fieldType="uint32"
                  fieldValue={String(log.droppedAttributesCount)}
                />
                <AttributeRows attributes={log.attributes} owner="log" />
                <AttributeRows
                  attributes={log.resource.attributes}
                  owner="resource"
                  origin="resource"
                />
                <LogField
                  fieldName="droppedAttributesCount"
                  origin="resource"
                  fieldType="uint32"
                  fieldValue={String(log.resource.droppedAttributesCount)}
                />
                {#if log.resourceSchemaUrl !== undefined}
                  <LogField
                    fieldName="schemaUrl"
                    origin="resource"
                    fieldType="string"
                    fieldValue={log.resourceSchemaUrl}
                  />
                {/if}
                <LogField
                  fieldName="name"
                  origin="scope"
                  fieldType="string"
                  fieldValue={log.scope.name}
                />
                <LogField
                  fieldName="version"
                  origin="scope"
                  fieldType="string"
                  fieldValue={log.scope.version}
                />
                {#if log.scopeSchemaUrl !== undefined}
                  <LogField
                    fieldName="schemaUrl"
                    origin="scope"
                    fieldType="string"
                    fieldValue={log.scopeSchemaUrl}
                  />
                {/if}
                <AttributeRows
                  attributes={log.scope.attributes}
                  owner="scope"
                  origin="scope"
                />
                <LogField
                  fieldName="droppedAttributesCount"
                  origin="scope"
                  fieldType="uint32"
                  fieldValue={String(log.scope.droppedAttributesCount)}
                />
              </tbody>
            </table>
          </DetailViews>
        </div>
        <ScrollToTopButton
          visible={scrolled}
          label="Scroll log to top"
          onclick={scrollToTop}
        />
      </div>
    {:else if !loading && !error}<p class="p-3 text-subtle">
        Select a log to view details
      </p>{/if}
  </DetailBubble>
{/snippet}

<div
  class="log-detail-panel"
  data-field-source="log"
  use:revealDetailField={resolvedTarget}
>
  <DetailStack
    label="Log details"
    storageKey="log-detail-section-sizes"
    sections={[{ id: 'log', content: logSection }]}
  />

  {#if log && footer}
    {@render footer()}
  {/if}
</div>

<style lang="postcss">
  @reference "../../app.css";

  .log-detail-panel {
    @apply flex h-full min-h-0 min-w-0 flex-col overflow-hidden;
  }

  .log-detail-panel__scroll {
    @apply min-h-0 flex-1 overflow-y-auto;
    scrollbar-width: thin;
  }

  .log-detail-panel__trace {
    @apply shrink-0;
    padding-top: calc(var(--header-gap) / 2);
  }

  .log-detail-panel__body {
    @apply relative flex min-h-0 flex-1 flex-col;
  }
</style>
