<script module lang="ts">
  import type { IconSvgElement } from '@hugeicons/svelte'
  import {
    ChatGptIcon,
    ClaudeIcon,
    DeepseekIcon,
    GoogleGeminiIcon,
    GrokIcon,
    MetaIcon,
    MistralIcon,
    QwenIcon,
  } from '@hugeicons/core-free-icons'
  import { resolveEvalModelFamily } from './eval-compare'

  function familyIconFor(key: string): IconSvgElement | null {
    switch (key) {
      case 'claude':
        return ClaudeIcon
      case 'gpt':
      case 'codex':
      case 'o1':
      case 'o3':
      case 'o4':
        return ChatGptIcon
      case 'gemini':
      case 'gemma':
        return GoogleGeminiIcon
      case 'qwen':
        return QwenIcon
      case 'deepseek':
        return DeepseekIcon
      case 'llama':
        return MetaIcon
      case 'mistral':
        return MistralIcon
      case 'grok':
        return GrokIcon
      default:
        return null
    }
  }

  export function hasEvalFamilyIcon(
    model?: string | null,
    family?: string | null
  ): boolean {
    const key = (
      family?.trim() ||
      resolveEvalModelFamily(model) ||
      ''
    ).toLowerCase()
    return familyIconFor(key) !== null
  }
</script>

<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'

  type Props = {
    model?: string | null
    family?: string | null
    color?: string
    fallbackDot?: boolean
    dotClass?: string
    size?: number
    strokeWidth?: number
    class?: string
  }

  let {
    model = null,
    family = null,
    color,
    fallbackDot = false,
    dotClass = '',
    size = 13,
    strokeWidth = 1.6,
    class: className = '',
  }: Props = $props()

  const icon = $derived.by((): IconSvgElement | null => {
    const key = (
      family?.trim() ||
      resolveEvalModelFamily(model) ||
      ''
    ).toLowerCase()
    return familyIconFor(key)
  })
</script>

{#if icon}
  {#key icon}
    <HugeiconsIcon
      {icon}
      {size}
      {strokeWidth}
      {color}
      class="shrink-0 {color ? '' : 'text-subtle'} {className}"
      aria-hidden="true"
    />
  {/key}
{:else if fallbackDot}
  <span
    class="eval-dot shrink-0 {dotClass}"
    style:background-color={color}
    aria-hidden="true"
  ></span>
{/if}
