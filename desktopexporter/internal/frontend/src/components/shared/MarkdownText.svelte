<script lang="ts">
  import { onMount } from 'svelte'
  import { marked, type Token } from 'marked'
  import { StyleModule } from 'style-mod'
  import { editorHighlightStyle } from './Code/editor-highlighting'
  import { markdownCodeTokens } from './Code/markdown-code-highlighting'

  let { text }: { text: string } = $props()
  const tokens = $derived(marked.lexer(text))

  onMount(() => {
    if (editorHighlightStyle.module) {
      StyleModule.mount(document, editorHighlightStyle.module)
    }
  })

  function linkTarget(value: string): string | undefined {
    try {
      const url = new URL(value)
      return ['https:', 'http:', 'mailto:'].includes(url.protocol)
        ? url.href
        : undefined
    } catch {
      return undefined
    }
  }
</script>

{#snippet content(items: Token[])}
  {#each items as token}
    {#if token.type === 'paragraph'}
      <p>{@render content(token.tokens ?? [])}</p>
    {:else if token.type === 'heading'}
      <div role="heading" aria-level={token.depth}>
        {@render content(token.tokens ?? [])}
      </div>
    {:else if token.type === 'strong'}
      <strong>{@render content(token.tokens ?? [])}</strong>
    {:else if token.type === 'em'}
      <em>{@render content(token.tokens ?? [])}</em>
    {:else if token.type === 'del'}
      <del>{@render content(token.tokens ?? [])}</del>
    {:else if token.type === 'codespan'}
      <code>{token.text}</code>
    {:else if token.type === 'code'}
      <!-- prettier-ignore -->
      <pre class="markdown-text__pre"><code>{#each markdownCodeTokens(token.text, token.lang) as codeToken, idx (idx)}{#if codeToken.classes}<span class={codeToken.classes}>{codeToken.text}</span>{:else}{codeToken.text}{/if}{/each}</code></pre>
    {:else if token.type === 'blockquote'}
      <blockquote>{@render content(token.tokens ?? [])}</blockquote>
    {:else if token.type === 'list'}
      {#if token.ordered}
        <ol start={token.start || 1}>
          {#each token.items as item}<li>
              {@render content(item.tokens)}
            </li>{/each}
        </ol>
      {:else}
        <ul>
          {#each token.items as item}<li>
              {@render content(item.tokens)}
            </li>{/each}
        </ul>
      {/if}
    {:else if token.type === 'table'}
      <div class="markdown-text__table">
        <table>
          <thead>
            <tr>
              {#each token.header as cell, colIdx}<th
                  style:text-align={token.align[colIdx] ?? undefined}
                >
                  {@render content(cell.tokens)}
                </th>{/each}
            </tr>
          </thead>
          <tbody>
            {#each token.rows as cells}<tr>
                {#each cells as cell, colIdx}<td
                    style:text-align={token.align[colIdx] ?? undefined}
                  >
                    {@render content(cell.tokens)}
                  </td>{/each}
              </tr>{/each}
          </tbody>
        </table>
      </div>
    {:else if token.type === 'link'}
      {@const href = linkTarget(token.href)}
      {#if href}<a {href} rel="noopener noreferrer">
          {@render content(token.tokens ?? [])}
        </a>
      {:else}{@render content(token.tokens ?? [])}{/if}
    {:else if token.type === 'br'}<br />
    {:else if token.type === 'hr'}<hr />
    {:else if token.type === 'text' && token.tokens}
      {@render content(token.tokens)}
    {:else if token.type !== 'space' && token.type !== 'def'}
      {'text' in token ? token.text : token.raw}
    {/if}
  {/each}
{/snippet}

<!-- Render tokens as escaped Svelte text; source HTML and images are not executed. -->
<div class="markdown-text">{@render content(tokens)}</div>

<style lang="postcss">
  @reference '../../app.css';
  .markdown-text {
    @apply min-w-0 text-sm font-normal text-base-content;
    line-height: 1.5;
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .markdown-text > :first-child {
    margin-block-start: 0;
  }
  .markdown-text > :last-child {
    margin-block-end: 0;
  }
  p,
  .markdown-text__pre,
  blockquote,
  ul,
  ol,
  .markdown-text__table {
    margin-block: 0.5rem;
  }
  [role='heading'] {
    font-weight: 400;
    color: var(--color-base-content);
    margin-block: 0.875rem 0.25rem;
  }
  [role='heading'][aria-level='1'],
  [role='heading'][aria-level='2'] {
    font-size: 0.9375rem;
    line-height: 1.4;
  }
  [role='heading'][aria-level='3'],
  [role='heading'][aria-level='4'],
  [role='heading'][aria-level='5'],
  [role='heading'][aria-level='6'] {
    font-size: 0.875rem;
    line-height: 1.45;
  }
  strong,
  th {
    font-weight: inherit;
  }
  code {
    @apply font-mono;
  }
  :not(pre) > code {
    font-size: 0.8125rem;
    line-height: 1.4;
    padding: 0.0625rem 0.3125rem;
    border-radius: 0.25rem;
    background-color: color-mix(
      in srgb,
      var(--color-highlight-low) 55%,
      transparent
    );
    color: var(--color-code-sumi);
  }
  .markdown-text__pre {
    @apply font-mono;
    border-radius: 0.5rem;
    padding: 0.625rem 0.75rem;
    background-color: color-mix(
      in oklab,
      var(--color-base-200) 60%,
      transparent
    );
    font-size: var(--text-xs);
    line-height: 1.55;
    white-space: pre-wrap;
    overflow-wrap: break-word;
    overflow-x: auto;
    tab-size: 2;
  }
  .markdown-text__pre > code {
    background: transparent;
    padding: 0;
    font-size: inherit;
    border-radius: 0;
    color: inherit;
  }
  ul {
    list-style: disc;
    padding-inline-start: 1.25rem;
  }
  ol {
    list-style: decimal;
    padding-inline-start: 1.25rem;
  }
  li + li {
    margin-block-start: 0.2rem;
  }
  blockquote {
    @apply border-l border-(--color-border) pl-3;
  }
  a {
    @apply text-secondary underline;
  }
  .markdown-text__table {
    overflow-x: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    background: transparent;
    font-size: 0.8125rem;
    line-height: 1.45;
    font-variant-numeric: tabular-nums;
  }
  thead,
  tbody,
  tr {
    background: transparent;
  }
  th,
  td {
    background: transparent;
    padding: 0.3125rem 0.625rem;
    text-align: left;
    vertical-align: top;
  }
  th:first-child,
  td:first-child {
    padding-inline-start: 0;
  }
  th:last-child,
  td:last-child {
    padding-inline-end: 0;
  }
  thead tr {
    border-bottom: 1px solid
      color-mix(in oklab, var(--color-base-content) 16%, transparent);
  }
  tbody tr + tr {
    border-top: 1px solid
      color-mix(in oklab, var(--color-base-content) 9%, transparent);
  }
  th {
    color: var(--color-subtle);
  }
</style>
