<script lang="ts">
  import { untrack, type Snippet } from 'svelte'
  import type { AttributeValue } from '@/types/api-types'
  import ExpandableValue from './ExpandableValue.svelte'
  import Identifier from '../Identifier.svelte'
  import AttributeValueView from './AttributeValue.svelte'
  import ConflictMarker from './ConflictMarker.svelte'
  import ValueCopyButton from '../ValueCopyButton.svelte'
  import JsonEditor from '../Code/JsonEditor.svelte'
  import NativeValue from './NativeValue.svelte'
  import ShellValue from '../Code/ShellValue.svelte'
  import {
    valuePresentation,
    valuePresentationKey,
  } from '@/state/value-presentation.svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    HelpCircleIcon,
    UnfoldLessIcon,
    UnfoldMoreIcon,
  } from '@hugeicons/core-free-icons'
  import { floatingTooltip } from '../utils/floating-tooltip'
  import {
    attributeValueCopy,
    hasFoldableJsonChildren,
    structuredValueText,
  } from './detail-value'

  let {
    fieldName,
    fieldType,
    fieldValue = '',
    typedValue,
    jsonText,
    value,
    copyValue,
    loadText,
    sourceKey,
    valueLabel,
    valueTone,
    valueColor,
    timestampLabel,
    qualifier,
    origin,
    labelTooltip,
    multiline = false,
    hidden = false,
    nested = false,
    showType = true,
    clampStructured = false,
    defectLabel,
    colspan = 1,
    identifier = false,
    fieldKind = 'field',
    fieldSource,
  }: {
    fieldName: string
    fieldType: string
    fieldValue?: string
    typedValue?: AttributeValue
    /** Already-formatted JSON for an explicitly structured source value. */
    jsonText?: string
    value?: Snippet
    copyValue?: string
    loadText?: (signal: AbortSignal) => Promise<string>
    /** Identity owning the displayed field and its exact on-demand source. */
    sourceKey?: unknown
    valueLabel?: string
    valueTone?: 'error'
    valueColor?: string
    timestampLabel?: string
    /** Subtle source context shown as `field · qualifier · type`. */
    qualifier?: string
    origin?: string
    labelTooltip?: string
    multiline?: boolean
    hidden?: boolean
    nested?: boolean
    showType?: boolean
    clampStructured?: boolean
    defectLabel?: string
    colspan?: number
    identifier?: boolean
    fieldKind?: 'field' | 'attribute'
    fieldSource?: string
  } = $props()

  const copyLoader = $derived.by(() => {
    const exact = copyValue
    const native = typedValue
    const text = fieldValue
    return (
      loadText ??
      (async () => exact ?? (native ? attributeValueCopy(native) : text))
    )
  })
  const nativeContainer = $derived(
    !value &&
      !valueLabel &&
      timestampLabel === undefined &&
      !identifier &&
      !jsonText &&
      (typedValue?.kind === 'map' || typedValue?.kind === 'array')
      ? typedValue
      : undefined
  )
  let structuredText = $derived(
    jsonText ??
      (!value && !valueLabel && timestampLabel === undefined && !identifier
        ? nativeContainer
          ? undefined
          : typedValue
            ? structuredValueText(typedValue)
            : fieldType === 'string'
              ? structuredValueText({ kind: 'string', value: fieldValue })
              : undefined
        : undefined)
  )
  let editor = $state<{ collapseAll: () => void; expandAll: () => void }>()
  const presentationKey = $derived(
    valuePresentationKey(fieldSource ?? origin ?? 'field', fieldKind, fieldName)
  )
  const shellText = $derived(
    !value &&
      !identifier &&
      timestampLabel === undefined &&
      !valueLabel &&
      !jsonText
      ? typedValue?.kind === 'string'
        ? typedValue.value
        : !typedValue && fieldType === 'string'
          ? fieldValue
          : undefined
      : undefined
  )
  const showShell = $derived(
    shellText !== undefined && valuePresentation.isShell(presentationKey)
  )

  const canFoldStructured = $derived(
    (nativeContainer !== undefined || structuredText !== undefined) &&
      !showShell &&
      hasFoldableJsonChildren(nativeContainer ?? typedValue, structuredText)
  )

  const structuredContentID = $props.id()
  const structuredResetKey = $derived(
    sourceKey ?? typedValue ?? jsonText ?? fieldValue
  )
  let structuredExpanded = $state(false)
  let structuredClipped = $state(false)
  let structuredWrapEl = $state<HTMLElement | null>(null)

  $effect(() => {
    void structuredResetKey
    structuredExpanded = false
  })

  $effect(() => {
    void structuredResetKey
    const active =
      clampStructured &&
      !showShell &&
      (nativeContainer !== undefined || structuredText !== undefined)
    if (!active) {
      structuredClipped = false
      return
    }
    const node = structuredWrapEl
    if (!node) return
    const measure = () => {
      if (untrack(() => structuredExpanded)) return
      structuredClipped = node.scrollHeight > 84
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(node)
    const mutations = new MutationObserver(measure)
    mutations.observe(node, {
      childList: true,
      subtree: true,
      characterData: true,
    })
    return () => {
      ro.disconnect()
      mutations.disconnect()
    }
  })
</script>

{#snippet header()}
  <div class="detail-property__header">
    {#if defectLabel}<ConflictMarker label={defectLabel} />{/if}
    <div class="detail-property__heading">
      <span class="detail-property__key">
        {fieldName}{#if qualifier}<span class="text-subtle">{' · '}</span><span
            class="detail-property__qualifier"
          >
            {qualifier}
          </span>{/if}{#if showType}<span class="text-subtle">
            {' · '}
          </span><span class="detail-property__type">{fieldType}</span>{/if}
      </span>
      {#if origin}<span class="text-subtle">{' · '}</span><span
          class="detail-property__origin"
        >
          {origin}
        </span>{/if}
      {#if labelTooltip}
        <button
          type="button"
          class="detail-property__help"
          aria-label={`Explain ${fieldName}`}
          use:floatingTooltip={labelTooltip}
        >
          <HugeiconsIcon icon={HelpCircleIcon} size={12} strokeWidth={1.6} />
        </button>
      {/if}
    </div>
    {#if canFoldStructured}
      <div
        class="detail-property__folding"
        role="group"
        aria-label={`JSON folding for ${fieldName}`}
      >
        <button
          type="button"
          class="header-icon-button tooltip tooltip-left"
          aria-label={`Collapse all ${fieldName} JSON`}
          data-tip="Collapse all"
          onclick={() => editor?.collapseAll()}
        >
          <HugeiconsIcon
            icon={UnfoldLessIcon}
            size={16}
            strokeWidth={1.5}
            aria-hidden="true"
          />
        </button>
        <button
          type="button"
          class="header-icon-button tooltip tooltip-left"
          aria-label={`Expand all ${fieldName} JSON`}
          data-tip="Expand all"
          onclick={() => {
            if (clampStructured) structuredExpanded = true
            editor?.expandAll()
          }}
        >
          <HugeiconsIcon
            icon={UnfoldMoreIcon}
            size={16}
            strokeWidth={1.5}
            aria-hidden="true"
          />
        </button>
      </div>
    {/if}
    <ValueCopyButton
      loadText={copyLoader}
      sourceKey={sourceKey ?? typedValue ?? copyValue ?? fieldValue}
      label={origin ? `${fieldName} (${origin})` : fieldName}
      contextual
    />
  </div>
{/snippet}

{#snippet structuredBody()}
  {#if nativeContainer}
    <NativeValue value={nativeContainer} label={fieldName} bind:this={editor} />
  {:else if structuredText !== undefined}
    <JsonEditor
      text={structuredText}
      label={`JSON value of ${fieldName}`}
      defaultOpenDepth={1}
      bind:this={editor}
    />
  {/if}
{/snippet}

{#if !hidden}
  <tr
    class="detail-property"
    class:detail-property--error-value={valueTone === 'error'}
    class:table-row--nested={nested}
    style:--detail-property-value-color={valueColor}
    data-field={fieldName}
    data-field-source={origin}
    data-field-kind={fieldKind}
  >
    <td class="detail-property__cell" {colspan}>
      <div
        class="detail-property__card item-state"
        role="group"
        aria-label={fieldName}
      >
        {@render header()}
        <div class="detail-property__body">
          {#if valueTone === 'error'}
            <span class="detail-property__error-dot" aria-hidden="true"></span>
          {/if}
          {#if showShell && shellText !== undefined}
            <ShellValue text={shellText} label={fieldName} />
          {:else if nativeContainer || structuredText !== undefined}
            {#if clampStructured}
              <div class="detail-pair">
                <div
                  id={structuredContentID}
                  bind:this={structuredWrapEl}
                  class:detail-property__structured--clamped={!structuredExpanded &&
                    structuredClipped}
                >
                  {@render structuredBody()}
                </div>
                {#if structuredClipped}
                  <div class="detail-pair__disclosure">
                    <button
                      type="button"
                      class="detail-pair__toggle"
                      onclick={() => (structuredExpanded = !structuredExpanded)}
                      aria-controls={structuredContentID}
                      aria-expanded={structuredExpanded}
                    >
                      {structuredExpanded ? 'Show less' : 'Show more'}
                    </button>
                  </div>
                {/if}
              </div>
            {:else}
              {@render structuredBody()}
            {/if}
          {:else}
            <ExpandableValue
              value={fieldValue}
              identity={typedValue ?? copyValue ?? fieldValue}
            >
              {#if timestampLabel !== undefined}
                <div class="detail-property__value" title={fieldValue}>
                  {#if value}{@render value()}{:else}{timestampLabel}{/if}
                </div>
                {#if /^[+-]?\d+(?:\.\d+)?$/.test(fieldValue.trim()) && fieldValue !== timestampLabel}
                  <div class="detail-property__raw-timestamp">{fieldValue}</div>
                {/if}
              {:else if identifier && !value}
                <div class="detail-property__value">
                  <Identifier value={fieldValue} />
                </div>
              {:else if !value && !valueLabel && !typedValue && fieldType === 'string'}
                <AttributeValueView
                  value={{ kind: 'string', value: fieldValue }}
                  path={fieldName}
                />
              {:else if value || typedValue || multiline || valueLabel}
                <div class="detail-property__value">
                  {#if value}{@render value()}
                  {:else if typedValue}<AttributeValueView
                      value={typedValue}
                      path={fieldName}
                    />
                  {:else}{fieldValue}{#if valueLabel}<span
                        class="detail-property__annotation"
                        class:detail-property__annotation--enum={fieldType ===
                          'enum'}
                      >
                        {fieldType === 'enum' ? ` (${valueLabel})` : valueLabel}
                      </span>{/if}{/if}
                </div>
              {:else}
                <div class="detail-property__value">{fieldValue}</div>
              {/if}
            </ExpandableValue>
          {/if}
        </div>
      </div>
    </td>
  </tr>
{/if}

<style lang="postcss">
  @reference "../../../app.css";
  .detail-property__cell {
    @apply p-0 pb-1 align-top text-sm;
    max-width: 0;
  }

  .detail-property {
    scroll-margin-block: 3rem 0.5rem;
  }

  :global(.detail-property--revealed) .detail-property__card {
    --item-idle-bg: var(--color-highlight-low);
  }
  .detail-property__card {
    --json-editor-background: transparent;
    @apply min-w-0 rounded-xl py-2;
    padding-inline: var(--pane-inline-inset);
  }
  .detail-property__header {
    @apply flex min-h-5 min-w-0 items-center gap-2;
  }
  .detail-property__header > :global(.value-copy) {
    @apply ml-auto size-5 shrink-0 self-start;
  }
  .detail-property__folding {
    @apply ml-auto flex shrink-0 self-start gap-1;
  }
  .detail-property__folding > :global(.header-icon-button) {
    @apply size-5;
  }
  .detail-property__folding + :global(.value-copy) {
    margin-left: -0.25rem;
  }
  @media (hover: hover) and (pointer: fine) {
    .detail-property__folding {
      opacity: 0;
    }
    .detail-property__card:hover .detail-property__folding,
    .detail-property__card:focus-within .detail-property__folding {
      opacity: 1;
    }
  }
  .detail-property__heading {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .detail-property__help {
    @apply ml-1 inline-flex size-3.5 cursor-help items-center justify-center rounded-full align-middle transition-colors;
    color: var(--color-subtle);
    opacity: 0.72;
  }
  .detail-property__help:hover,
  .detail-property__help:focus-visible {
    color: var(--color-base-content);
    opacity: 1;
  }
  .detail-property__key {
    @apply min-w-0 font-sans text-xs;
    color: var(--color-primary);
    overflow-wrap: anywhere;
  }
  .detail-property__origin,
  .detail-property__type {
    color: var(--color-subtle);
  }
  .detail-property__qualifier {
    color: var(--color-subtle);
  }
  .detail-property__body {
    @apply min-w-0 pt-0.5;
  }
  .detail-property--error-value .detail-property__body {
    display: grid;
    grid-template-columns: 0.5rem minmax(0, 1fr);
    column-gap: 0.5rem;
  }
  .detail-property__error-dot {
    @apply size-2 rounded-full bg-error;
    margin-top: calc((1lh - 0.5rem) / 2);
  }
  .detail-property--error-value .detail-property__annotation {
    color: inherit;
  }
  .detail-property__value,
  :global(.detail-property .detail-property__value) {
    @apply min-w-0 font-sans text-base;
    color: var(--detail-property-value-color, var(--color-base-content));
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .detail-property__annotation {
    @apply ml-2 text-xs;
    color: var(--color-subtle);
  }
  .detail-property__annotation--enum {
    @apply ml-0;
  }
  .detail-property__raw-timestamp {
    @apply min-w-0 font-sans text-xs;
    color: var(--color-base-content);
    overflow-wrap: anywhere;
  }

  .detail-pair {
    @apply flex min-w-0 flex-col items-stretch gap-0.5;
  }

  .detail-property__structured--clamped {
    max-height: 4.25rem;
    overflow: hidden;
  }

  .detail-pair__disclosure {
    @apply flex items-baseline gap-1;
    white-space: normal;
    color: var(--color-subtle);
  }

  .detail-pair__toggle {
    @apply shrink-0 cursor-pointer text-xs underline decoration-dotted underline-offset-2;
    color: var(--color-subtle);
  }

  .detail-pair__toggle:hover {
    @apply text-base-content;
  }
</style>
