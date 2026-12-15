<script module lang="ts">
  export type CompareDetailRunOption = {
    readonly id: string
    readonly label: string
    readonly color: string
    readonly isBase: boolean
    readonly disabled?: boolean
  }
</script>

<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { ArrowDown01Icon } from '@hugeicons/core-free-icons'
  import '../eval-steps.css'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import {
    createPopoverID,
    setupAnchorPopover,
  } from '@/components/shared/utils/anchor-popover'

  type Props =
    | {
        mode: 'compare'
        activeTargetRunID: string
        options: readonly CompareDetailRunOption[]
        onSelectTargetRun?: (targetRunID: string) => void
      }
    | {
        mode: 'detail'
        activeRunID: string
        options: readonly CompareDetailRunOption[]
        onSelectRun?: (runID: string) => void
      }

  let props: Props = $props()

  const popoverID = createPopoverID('eval-detail-run-picker')
  let trigger = $state<HTMLButtonElement>()
  let popover = $state<HTMLDivElement>()
  let open = $state(false)

  let targetOptions = $derived(props.options.filter(option => !option.isBase))
  let showInteractivePicker = $derived(
    props.mode === 'detail' || targetOptions.length >= 2
  )
  let activeOption = $derived.by(() => {
    if (props.mode === 'compare') {
      return (
        targetOptions.find(option => option.id === props.activeTargetRunID) ??
        targetOptions[0] ??
        null
      )
    }
    return (
      props.options.find(option => option.id === props.activeRunID) ??
      props.options[0] ??
      null
    )
  })

  $effect(() => {
    if (!showInteractivePicker || !trigger || !popover) return
    const currentPopover = popover
    const cleanupAnchor = setupAnchorPopover({
      trigger,
      popover: currentPopover,
      anchor: 'inward',
      onOpenChange: value => {
        open = value
        if (value) {
          currentPopover
            .querySelector<HTMLButtonElement>(
              '[aria-pressed="true"], [aria-checked="true"]'
            )
            ?.focus({ preventScroll: true })
        }
      },
    })
    return () => {
      cleanupAnchor()
    }
  })

  function close() {
    popover?.hidePopover()
    trigger?.focus({ preventScroll: true })
  }

  function toggleMenu(event: MouseEvent) {
    event.preventDefault()
    popover?.togglePopover()
  }
</script>

{#if activeOption && props.options.length >= 2 && (props.mode === 'detail' || targetOptions.length >= 1)}
  {#if props.mode === 'compare' && targetOptions.length === 1}
    <span class="eval-detail-run-picker__static">
      <span class="shrink-0 text-subtle">vs</span>
      <span
        class="eval-detail-run-picker__dot"
        style:background-color={activeOption.color}
        aria-hidden="true"
      ></span>
      <span class="eval-detail-run-picker__name">{activeOption.label}</span>
    </span>
  {:else}
    <button
      bind:this={trigger}
      type="button"
      class="eval-detail-run-picker__trigger"
      aria-label={props.mode === 'compare'
        ? `Compared model ${activeOption.label}`
        : `Selected model ${activeOption.label}`}
      aria-expanded={open}
      aria-controls={popoverID}
      onclick={toggleMenu}
    >
      {#if props.mode === 'compare'}
        <span class="shrink-0 text-subtle">vs</span>
      {/if}
      <span
        class="eval-detail-run-picker__dot"
        style:background-color={activeOption.color}
        aria-hidden="true"
      ></span>
      <span class="eval-detail-run-picker__name">{activeOption.label}</span>
      {#if props.mode === 'detail' && activeOption.isBase}
        <span class="shrink-0 text-subtle">· base</span>
      {/if}
      <HugeiconsIcon
        icon={ArrowDown01Icon}
        size={13}
        strokeWidth={1.75}
        class="popover-indicator shrink-0 {open
          ? 'popover-indicator--open'
          : ''}"
        aria-hidden="true"
      />
    </button>

    <div
      bind:this={popover}
      id={popoverID}
      popover="auto"
      role="group"
      aria-label={props.mode === 'compare'
        ? 'Comparison model options'
        : 'Model detail options'}
      class="anchor-popover anchor-popover--anchored filter-popover eval-detail-run-picker__popover"
    >
      <div class="eval-detail-run-picker__menu">
        <div class="filter-options eval-detail-run-picker__options">
          {#if props.mode === 'compare'}
            {@const selectTarget = props.onSelectTargetRun}
            {#each targetOptions as target (target.id)}
              <FilterOption
                label={`vs ${target.label}`}
                selected={target.id === activeOption.id}
                onclick={() => {
                  selectTarget?.(target.id)
                  close()
                }}
              >
                <span class="shrink-0 text-subtle">vs</span>
                <span
                  class="eval-detail-run-picker__dot"
                  style:background-color={target.color}
                  aria-hidden="true"
                ></span>
                <span class="min-w-0 flex-1 truncate">{target.label}</span>
              </FilterOption>
            {/each}
          {:else}
            {@const selectRunHandler = props.onSelectRun}
            {#each props.options as runOption (runOption.id)}
              <FilterOption
                label={runOption.isBase
                  ? `${runOption.label} · base`
                  : runOption.label}
                selected={runOption.id === activeOption.id}
                disabled={Boolean(runOption.disabled)}
                onclick={() => {
                  if (runOption.id !== activeOption.id) {
                    selectRunHandler?.(runOption.id)
                  }
                  close()
                }}
              >
                <span
                  class="eval-detail-run-picker__dot"
                  style:background-color={runOption.color}
                  aria-hidden="true"
                ></span>
                <span class="min-w-0 flex-1 truncate">{runOption.label}</span>
                {#if runOption.isBase}
                  <span class="shrink-0 text-xs text-subtle">· base</span>
                {/if}
              </FilterOption>
            {/each}
          {/if}
        </div>
      </div>
    </div>
  {/if}
{/if}
