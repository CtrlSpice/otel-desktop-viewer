<script module lang="ts">
  import type { AttributeValue } from '@/types/api-types'

  const lazyContainerTokens = new WeakMap<AttributeValue, number>()
  let nextLazyContainerToken = 0

  function lazyContainerToken(source: AttributeValue): number {
    const existing = lazyContainerTokens.get(source)
    if (existing !== undefined) return existing
    const token = ++nextLazyContainerToken
    lazyContainerTokens.set(source, token)
    return token
  }

  function isStringIdentity(source: AttributeValue | string): source is string {
    return typeof source === 'string'
  }

  function attributeValueIdentity(source: AttributeValue): string {
    switch (source.kind) {
      case 'empty':
        return 'attr:empty'
      case 'string':
        return `attr:string:${JSON.stringify(source.value)}`
      case 'bool':
        return `attr:bool:${source.value}`
      case 'int64':
        return `attr:int64:${source.value.toString()}`
      case 'double':
        return `attr:double:${Object.is(source.value, -0) ? '-0' : String(source.value)}`
      case 'bytes':
        return `attr:bytes:${source.value}`
      case 'array':
        if (source.childAt !== undefined || source.childCount !== undefined) {
          return `attr:array:lazy:${lazyContainerToken(source)}`
        }
        return `attr:array:[${source.value.map(attributeValueIdentity).join(',')}]`
      case 'map':
        if (source.childAt !== undefined || source.childCount !== undefined) {
          return `attr:map:lazy:${lazyContainerToken(source)}`
        }
        return `attr:map:[${source.value.map(entry => `${JSON.stringify(entry.key)}:${attributeValueIdentity(entry.value)}`).join(',')}]`
    }
  }
</script>

<script lang="ts">
  /*
   * Keep values up to three lines whole. Longer values use two native-clamped
   * lines and a separate disclosure so text selection and copying still work.
   */
  import type { Snippet } from 'svelte'

  type Props = {
    /** The key, rendered by the caller so each signal keeps its own markup. */
    keyLabel?: Snippet
    value: string
    /** Reset disclosure when rich content changes across refreshes. */
    identity?: AttributeValue | string
    /** Rich field content. The value remains its identity for expansion reset. */
    children?: Snippet
    /** Extra classes for the value (tabular-nums, font-mono, ...). */
    valueClass?: string
    /** Clamp multi-block content via max-height instead of -webkit-line-clamp. */
    blockClamp?: boolean
  }

  let {
    keyLabel,
    value,
    identity,
    children,
    valueClass = '',
    blockClamp = false,
  }: Props = $props()
  const contentID = $props.id()

  let expanded = $state(false)
  let clipped = $state(false)
  let el = $state<HTMLElement | null>(null)
  let content = $state<HTMLElement | null>(null)

  const identityKey = $derived.by(() => {
    const source = identity ?? value
    if (isStringIdentity(source)) return `text:${source}`
    return attributeValueIdentity(source)
  })

  // Clicking between spans should not leave a field open from the previous
  // one: the same field on the next span is a different question.
  $effect(() => {
    void identityKey
    expanded = false
  })

  // Measured, not guessed from length: whether three lines is enough depends
  // on the width the value ends up with, which the string cannot know. The
  // observer keeps it honest as the pane is dragged.
  $effect(() => {
    void (identity ?? value)
    const node = el
    if (!node) return
    const measure = () => {
      if (expanded) return
      const computed = getComputedStyle(node)
      const parsedLineHeight = Number.parseFloat(computed.lineHeight)
      const parsedFontSize = Number.parseFloat(computed.fontSize)
      const lineHeight = Number.isFinite(parsedLineHeight)
        ? parsedLineHeight
        : Number.isFinite(parsedFontSize)
          ? parsedFontSize * 1.5
          : 21
      clipped = node.scrollHeight > lineHeight * 3 + 1
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(node)
    const mutations = new MutationObserver(measure)
    if (content)
      mutations.observe(content, {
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

<div class="detail-pair">
  {@render keyLabel?.()}
  <div
    id={contentID}
    bind:this={el}
    class="detail-pair__value {valueClass}"
    class:detail-pair__value--clamped={!expanded && !blockClamp}
    class:detail-pair__value--clamped-block={!expanded && blockClamp && clipped}
    style:--preview-lines={clipped ? 2 : 3}
    onfocusin={() => {
      if (clipped) expanded = true
    }}
  >
    {#if children}<div class="detail-pair__content" bind:this={content}>
        {@render children()}
      </div>{:else}{value}{/if}
  </div>
  {#if clipped}
    <div class="detail-pair__disclosure">
      <button
        type="button"
        class="detail-pair__toggle"
        onclick={() => (expanded = !expanded)}
        aria-controls={contentID}
        aria-expanded={expanded}
      >
        {expanded ? 'Show less' : 'Show more'}
      </button>
    </div>
  {/if}
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .detail-pair {
    @apply flex min-w-0 flex-col items-stretch gap-0.5;
  }

  .detail-pair__value {
    @apply min-w-0 w-full text-base-content;
    overflow-wrap: anywhere;
  }

  .detail-pair__value--clamped {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: var(--preview-lines);
    overflow: hidden;
  }

  .detail-pair__value--clamped-block {
    max-height: calc(var(--preview-lines) * 1.5em + 0.75rem);
    overflow: hidden;
    mask-image: linear-gradient(
      to bottom,
      black calc(100% - 1.25rem),
      transparent
    );
  }

  .detail-pair__content {
    display: contents;
  }

  .detail-pair__disclosure {
    @apply flex items-baseline gap-1;
    white-space: normal;
    color: var(--color-subtle);
  }

  .detail-pair__toggle {
    @apply shrink-0 cursor-pointer rounded-full text-xs underline decoration-dotted underline-offset-2;
    color: var(--color-subtle);
  }

  .detail-pair__toggle:hover {
    @apply text-base-content;
  }
</style>
