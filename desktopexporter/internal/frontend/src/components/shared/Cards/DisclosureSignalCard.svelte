<script lang="ts">
  import type { Snippet } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { ArrowRight01Icon } from '@hugeicons/core-free-icons'
  import SignalCard from './SignalCard.svelte'

  let {
    title,
    titleContent,
    subtitle,
    subtitleContent,
    leadingIcon,
    subtitleIcon,
    description,
    singleLineDescription = false,
    descriptionIsID,
    lead,
    date,
    dateEnd,
    timestamp,
    timestampUnit,
    timestampSuffix,
    badge,
    badgePlacement = 'end',
    trailingAction,
    showChevron = false,
    reveal = false,
    identity,
    wrapTitle = false,
    children,
    content,
  }: {
    title: string
    titleContent?: Snippet
    subtitle?: string
    subtitleContent?: Snippet
    leadingIcon?: Snippet
    subtitleIcon?: Snippet
    description?: string
    singleLineDescription?: boolean
    descriptionIsID?: boolean
    lead?: Snippet
    date?: Snippet
    dateEnd?: Snippet
    timestamp?: string
    timestampUnit?: string
    timestampSuffix?: string
    badge?: Snippet
    badgePlacement?: 'inline' | 'end'
    trailingAction?: Snippet
    showChevron?: boolean
    reveal?: boolean
    /** Stable record identity; a different record starts closed without remounting. */
    identity?: string
    wrapTitle?: boolean
    children?: Snippet
    content?: Snippet<[boolean]>
  } = $props()

  const contentID = $props.id()
  let open = $state(false)

  $effect(() => {
    void identity
    open = false
  })

  $effect(() => {
    void identity
    if (reveal) open = true
  })
</script>

{#snippet badgeWithChevron()}
  {@render badge?.()}
  {#if showChevron}
    <span
      class="disclosure-card__chevron"
      class:disclosure-card__chevron--open={open}
      aria-hidden="true"
    >
      <HugeiconsIcon icon={ArrowRight01Icon} size={16} strokeWidth={1.5} />
    </span>
  {/if}
{/snippet}

<div class="min-w-0 w-full">
  <SignalCard
    id={contentID}
    {title}
    {titleContent}
    {subtitle}
    {subtitleContent}
    {leadingIcon}
    {subtitleIcon}
    {wrapTitle}
    {description}
    {singleLineDescription}
    {descriptionIsID}
    {lead}
    {date}
    {dateEnd}
    {timestamp}
    {timestampUnit}
    {timestampSuffix}
    timeLayout="labeled"
    badge={badge || showChevron ? badgeWithChevron : undefined}
    {badgePlacement}
    {trailingAction}
    selected={reveal}
    expanded={open}
    controls={contentID}
    onclick={() => (open = !open)}
  />
  <div id={contentID} hidden={!open}>
    {#if content}
      {@render content(open)}
    {:else if children}
      {@render children()}
    {/if}
  </div>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .disclosure-card__chevron {
    @apply inline-flex shrink-0 items-center text-subtle;
    transition: transform var(--motion-compact-duration)
      var(--motion-settle-easing);
  }

  .disclosure-card__chevron--open {
    transform: rotate(90deg);
  }
</style>
