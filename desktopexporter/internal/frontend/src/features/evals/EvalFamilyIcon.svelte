<script module lang="ts">
  import type { IconSvgElement } from '@hugeicons/svelte'
  import {
    AmazonIcon,
    ChatGptIcon,
    ClaudeIcon,
    DeepseekIcon,
    GoogleGeminiIcon,
    KimiAiIcon,
    MetaIcon,
    MicrosoftIcon,
    MistralIcon,
    PerplexityAiIcon,
    QwenIcon,
    TwitterIcon,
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
        return TwitterIcon
      case 'kimi':
        return KimiAiIcon
      case 'perplexity':
      case 'sonar':
        return PerplexityAiIcon
      case 'nova':
        return AmazonIcon
      case 'phi':
        return MicrosoftIcon
      default:
        return null
    }
  }

  function resolveFamilyIcon(
    model?: string | null,
    family?: string | null
  ): IconSvgElement | null {
    const key = (
      family?.trim() ||
      resolveEvalModelFamily(model) ||
      ''
    ).toLowerCase()
    return familyIconFor(key)
  }

  export function hasEvalFamilyIcon(
    model?: string | null,
    family?: string | null
  ): boolean {
    return resolveFamilyIcon(model, family) !== null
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

  const icon = $derived(resolveFamilyIcon(model, family))
  const iconClass = $derived(
    ['shrink-0', color ? '' : 'text-subtle', className]
      .filter(Boolean)
      .join(' ')
  )
  const fallbackClass = $derived(
    ['eval-dot', dotClass].filter(Boolean).join(' ')
  )
</script>

{#if icon}
  <!-- Re-mount when the icon glyph changes so Hugeicons does not keep stale SVG nodes. -->
  {#key icon}
    <HugeiconsIcon
      {icon}
      {size}
      {strokeWidth}
      {color}
      class={iconClass}
      aria-hidden="true"
    />
  {/key}
{:else if fallbackDot}
  <span class={fallbackClass} style:background-color={color} aria-hidden="true"
  ></span>
{/if}

<style lang="postcss">
  @reference "../../app.css";

  .eval-dot {
    @apply size-2 shrink-0 rounded-full;
  }
</style>
