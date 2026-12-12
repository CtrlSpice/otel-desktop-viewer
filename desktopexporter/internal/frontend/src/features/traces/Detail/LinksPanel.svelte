<script lang="ts">
  import Identifier from '@/components/shared/Identifier.svelte'
  import UnavailableTelemetryReference from '@/components/shared/Detail/UnavailableTelemetryReference.svelte'
  import type { LinkData } from '@/types/api-types'
  import DisclosureSignalCard from '@/components/shared/Cards/DisclosureSignalCard.svelte'
  import SpanField from '@/components/shared/Detail/DetailProperty.svelte'
  import { isPlainLeftClick, itemHref, navigateToItem } from '@/route'
  import { SPAN_PARAM } from '@/route/query-params'
  import { detailPanel } from '@/state/detail-panel.svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Alert02Icon } from '@hugeicons/core-free-icons'
  import AttributeRows from '@/components/shared/Detail/AttributeRows.svelte'

  type Props = {
    links: LinkData[]
    spanKey?: string
  }

  let { links, spanKey }: Props = $props()

  function linkFieldCount(link: LinkData): number {
    let n = 3
    n += link.attributes.length
    if (link.droppedAttributesCount > 0) n++
    if (link.flags > 0) n++
    return n
  }

  function spanLabel(
    name: string,
    serviceName: string,
    fallback: string
  ): string {
    const label = name.trim() || fallback
    return serviceName.trim() ? `${label} (${serviceName})` : label
  }

  function linkLabel(link: LinkData): string {
    if (!link.summary) return link.traceId ?? 'Invalid link target'
    const { target } = link.summary
    return target
      ? spanLabel(
          target.name,
          target.serviceName,
          link.spanId ?? 'Unnamed span'
        )
      : link.spanId && link.traceId
        ? `${link.traceId} / ${link.spanId}`
        : 'Invalid link target'
  }

  function spanPatch(link: LinkData) {
    return link.spanId ? { [SPAN_PARAM]: link.spanId } : undefined
  }

  function goToLink(e: MouseEvent, link: LinkData) {
    if (!isPlainLeftClick(e)) return
    e.preventDefault()
    if (!link.traceId) return
    detailPanel.reveal()
    navigateToItem('traces', link.traceId, 'push', spanPatch(link))
  }
</script>

{#snippet invalidLinkIcon()}
  <span
    class="links-panel__warning"
    title="Invalid link target"
    aria-hidden="true"
  >
    <HugeiconsIcon icon={Alert02Icon} size="1em" strokeWidth={1.5} />
  </span>
{/snippet}

{#each links as link, index (index)}
  {@const patch = spanPatch(link)}
  {@const href = link.traceId ? itemHref('traces', link.traceId, patch) : null}
  {@const invalid = !link.traceId || !link.spanId}
  <DisclosureSignalCard
    identity={JSON.stringify([spanKey, index, link.traceId, link.spanId])}
    wrapTitle
    title={linkLabel(link)}
    description={link.summary ? undefined : (link.spanId ?? 'Missing span ID')}
    descriptionIsID={!link.summary && !!link.spanId}
  >
    {#snippet titleContent()}
      {#if !link.summary}
        {#if link.traceId}<Identifier value={link.traceId} />{:else}Invalid link
          target{/if}
      {:else if link.summary.target}
        {#if link.summary.target.name.trim()}{link.summary.target.name.trim()}
        {:else if link.spanId}<Identifier value={link.spanId} />{:else}Unnamed
          span{/if}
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
      <span class="badge-count">{linkFieldCount(link)} fields</span>
    {/snippet}
    <table
      class="detail-fields w-full"
      aria-label="Link {link.traceId ?? 'invalid target'}"
    >
      <tbody>
        <SpanField
          fieldName="traceId"
          fieldType="bytes | null"
          fieldValue={link.traceId ?? 'null'}
        >
          {#snippet value()}
            {#if href}
              <a
                class="detail-cell__value link link-primary"
                {href}
                onclick={e => goToLink(e, link)}
              >
                <Identifier value={link.traceId!} />
              </a>
            {:else}
              <span class="detail-cell__value">null</span>
            {/if}
          {/snippet}
        </SpanField>
        <SpanField
          fieldName="spanId"
          fieldType="bytes | null"
          fieldValue={link.spanId ?? 'null'}
        >
          {#snippet value()}
            {#if href && link.spanId}
              <a
                class="detail-cell__value link link-primary"
                {href}
                onclick={e => goToLink(e, link)}
              >
                <Identifier value={link.spanId} />
              </a>
            {:else}
              <span class="detail-cell__value">
                {#if link.spanId}<Identifier
                    value={link.spanId}
                  />{:else}null{/if}
              </span>
            {/if}
          {/snippet}
        </SpanField>
        <SpanField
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
          <SpanField
            fieldName="flags"
            fieldValue={link.flags.toString()}
            fieldType="uint32"
          />
        {/if}
        {#if link.droppedAttributesCount > 0}
          <SpanField
            fieldName="droppedAttributesCount"
            fieldValue={link.droppedAttributesCount.toString()}
            fieldType="uint32"
          />
        {/if}
      </tbody>
    </table>
  </DisclosureSignalCard>
{/each}

<style lang="postcss">
  @reference "../../../app.css";

  .links-panel__warning {
    @apply text-warning inline-flex flex-none text-sm;
  }
</style>
