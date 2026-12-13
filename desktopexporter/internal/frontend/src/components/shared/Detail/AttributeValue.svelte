<script lang="ts">
  import type { AttributeValue } from '@/types/api-types'
  import { attributeValueTokens, jsonContainerTokens } from './detail-value'
  import ValueSyntax from '../Code/ValueSyntax.svelte'
  import JsonEditor from '../Code/JsonEditor.svelte'
  import ShellValue from '../Code/ShellValue.svelte'
  import MarkdownText from '../MarkdownText.svelte'

  let {
    value,
    path,
    shell = false,
    markdown = false,
    preformatted = false,
  }: {
    value: AttributeValue
    path?: string
    shell?: boolean
    markdown?: boolean
    preformatted?: boolean
  } = $props()
  let json = $derived(
    value.kind === 'string' ? jsonContainerTokens(value.value, true) : null
  )
  let readable = $derived(
    value.kind === 'string' && value.value.length > 0 && !json
  )
  let tokens = $derived(json ?? attributeValueTokens(value, true))
  let structured = $derived(
    Boolean(json) || value.kind === 'array' || value.kind === 'map'
  )
</script>

<div
  class="attribute-value"
  class:attribute-value--text={readable && !preformatted && !markdown}
  class:attribute-value--markdown={readable && !preformatted && markdown}
  aria-label={path ? `Value of ${path}` : undefined}
>
  {#if shell && value.kind === 'string'}
    <ShellValue text={value.value} label={path ?? 'value'} />
  {:else if structured}
    <JsonEditor
      text={tokens.map(token => token.text).join('')}
      label={path ? `JSON value of ${path}` : 'JSON value'}
    />
  {:else if readable && value.kind === 'string'}
    {#if preformatted}
      <!-- Keyboard users must be able to focus and horizontally scroll wide preformatted output. -->
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <pre class="attribute-value__pre" tabindex="0"><code>{value.value}</code
        ></pre>
    {:else if markdown}
      <MarkdownText text={value.value} />
    {:else}
      {value.value}
    {/if}
  {:else}
    <pre class="attribute-value__syntax"><code
        ><ValueSyntax {tokens} highlight={false} /></code
      ></pre>
  {/if}
</div>

<style lang="postcss">
  @reference "../../../app.css";
  .attribute-value {
    @apply m-0 min-w-0 font-sans text-base;
    color: var(--detail-property-value-color, var(--color-base-content));
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    tab-size: 2;
  }
  .attribute-value--markdown {
    @apply font-sans text-sm;
    white-space: normal;
  }
  .attribute-value__syntax {
    margin: 0;
    font: inherit;
    white-space: inherit;
  }
  .attribute-value__pre {
    @apply m-0 min-w-0 font-mono text-sm;
    white-space: pre;
    overflow-wrap: normal;
    overflow-x: auto;
  }
  .attribute-value__pre:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: 2px;
    border-radius: var(--radius-sm);
  }
  .attribute-value__syntax code,
  .attribute-value__pre code {
    font: inherit;
  }
  .attribute-value--text {
    @apply font-sans text-sm;
  }
</style>
