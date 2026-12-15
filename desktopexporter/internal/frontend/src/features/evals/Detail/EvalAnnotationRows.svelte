<script lang="ts">
  import { tick } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Add01Icon, Cancel01Icon } from '@hugeicons/core-free-icons'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import FieldErrorMessage from '@/components/shared/Detail/FieldErrorMessage.svelte'
  import {
    MAX_EVAL_NOTE_RUNES,
    MAX_EVAL_TAG_RUNES,
    evalAnnotationTargetKey,
    normalizeEvalNoteDraft,
    normalizeEvalTagDraft,
    type EvalAnnotationDraftTarget,
    type EvalTagSuggestion,
  } from '../eval-annotations'

  let {
    target,
    tags = [],
    note = null,
    tagQualifier = 'local',
    noteQualifier = 'local',
    suggestions = [],
    tagPending = false,
    notePending = false,
    tagError = null,
    noteError = null,
    noteSaved = false,
    colspan = 1,
    onAddTag,
    onRemoveTag,
    onSaveNote,
    onClearErrors,
  }: {
    target: EvalAnnotationDraftTarget
    tags?: readonly string[]
    note?: string | null
    tagQualifier?: string
    noteQualifier?: string
    suggestions?: readonly EvalTagSuggestion[]
    tagPending?: boolean
    notePending?: boolean
    tagError?: string | null
    noteError?: string | null
    noteSaved?: boolean
    colspan?: number
    onAddTag?: (
      target: EvalAnnotationDraftTarget,
      tag: string
    ) => void | Promise<boolean>
    onRemoveTag?: (
      target: EvalAnnotationDraftTarget,
      tag: string
    ) => void | Promise<boolean>
    onSaveNote?: (
      target: EvalAnnotationDraftTarget,
      note: string
    ) => void | Promise<boolean>
    onClearErrors?: (target: EvalAnnotationDraftTarget) => void
  } = $props()

  const baseID = $props.id()
  const tagErrorID = `${baseID}-tag-err`
  const noteErrorID = `${baseID}-note-err`
  const suggestionListID = `${baseID}-suggestions`

  let addingTag = $state(false)
  let tagDraft = $state('')
  let localTagError = $state<string | null>(null)
  let highlightedSuggestion = $state(-1)
  let addTagButtonEl = $state<HTMLButtonElement>()
  let tagInputEl = $state<HTMLInputElement>()
  let composerEl = $state<HTMLDivElement>()

  const targetKey = $derived(
    evalAnnotationTargetKey(
      target.scopeKind,
      target.evaluation,
      target.scopeKey
    )
  )

  let syncedTargetKey = $state('')
  let noteDraft = $state('')
  let noteDraftDirty = $state(false)
  let localNoteError = $state<string | null>(null)
  let noteInputEl = $state<HTMLTextAreaElement>()
  let noteCommitInFlight = false
  let skipNextNoteBlur = false
  let tagMutationInFlight = false

  $effect.pre(() => {
    const incomingNote = note ?? ''
    if (syncedTargetKey !== targetKey) {
      syncedTargetKey = targetKey
      noteDraft = incomingNote
      noteDraftDirty = false
      skipNextNoteBlur = false
      localNoteError = null
      addingTag = false
      tagDraft = ''
      localTagError = null
      highlightedSuggestion = -1
      return
    }
    if (!noteDraftDirty) {
      noteDraft = incomingNote
    }
  })

  const filteredSuggestions = $derived.by((): readonly EvalTagSuggestion[] => {
    if (!addingTag) return []
    const existing = new Set<string>(tags)
    const query = tagDraft.trim().toLowerCase()
    const matches: EvalTagSuggestion[] = []
    for (const item of suggestions) {
      if (existing.has(item.tag)) continue
      if (query && !item.tag.includes(query)) continue
      matches.push(item)
    }
    matches.sort((a, b) => {
      if (query) {
        const aStarts = a.tag.startsWith(query) ? 0 : 1
        const bStarts = b.tag.startsWith(query) ? 0 : 1
        if (aStarts !== bStarts) return aStarts - bStarts
      }
      if (a.count !== b.count) return b.count - a.count
      return a.tag.localeCompare(b.tag)
    })
    return matches.slice(0, 6)
  })

  const activeTagError = $derived(localTagError ?? tagError)
  const activeNoteError = $derived(localNoteError ?? noteError)
  const noteDisplayText = $derived((note ?? '').trim())

  async function openTagComposer() {
    localTagError = null
    onClearErrors?.(target)
    addingTag = true
    highlightedSuggestion = -1
    await tick()
    tagInputEl?.focus()
  }

  async function closeTagComposer(restoreFocus = false) {
    addingTag = false
    tagDraft = ''
    localTagError = null
    highlightedSuggestion = -1
    if (restoreFocus) {
      await tick()
      addTagButtonEl?.focus()
    }
  }

  async function submitTagValue(rawValue: string) {
    if (tagPending || tagMutationInFlight) return
    const parsed = normalizeEvalTagDraft(rawValue)
    if (!parsed.ok) {
      localTagError = parsed.message
      return
    }
    localTagError = null
    onClearErrors?.(target)
    if (tags.includes(parsed.tag)) {
      tagDraft = ''
      highlightedSuggestion = -1
      return
    }
    const startedTargetKey = targetKey
    const priorDraft = tagDraft
    tagDraft = ''
    highlightedSuggestion = -1
    tagMutationInFlight = true
    try {
      const ok = await onAddTag?.(target, parsed.tag)
      if (ok === false && targetKey === startedTargetKey) {
        tagDraft = priorDraft
      }
    } finally {
      tagMutationInFlight = false
    }
  }

  async function removeTagValue(tag: string) {
    if (tagPending || tagMutationInFlight) return
    localTagError = null
    onClearErrors?.(target)
    tagMutationInFlight = true
    try {
      await onRemoveTag?.(target, tag)
    } finally {
      tagMutationInFlight = false
    }
  }

  function handleTagInputKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      void closeTagComposer(true)
      return
    }
    if (event.key === 'ArrowDown' && filteredSuggestions.length > 0) {
      event.preventDefault()
      highlightedSuggestion =
        (highlightedSuggestion + 1) % filteredSuggestions.length
      return
    }
    if (event.key === 'ArrowUp' && filteredSuggestions.length > 0) {
      event.preventDefault()
      highlightedSuggestion =
        highlightedSuggestion <= 0
          ? filteredSuggestions.length - 1
          : highlightedSuggestion - 1
      return
    }
    if (event.key === 'Enter') {
      event.preventDefault()
      if (
        highlightedSuggestion >= 0 &&
        highlightedSuggestion < filteredSuggestions.length
      ) {
        void submitTagValue(filteredSuggestions[highlightedSuggestion]!.tag)
        return
      }
      void submitTagValue(tagDraft)
      return
    }
    if (event.key === 'Backspace' && tagDraft === '' && tags.length > 0) {
      event.preventDefault()
      void removeTagValue(tags[tags.length - 1]!)
    }
  }

  function handleTagComposerFocusOut(event: FocusEvent) {
    if (
      composerEl &&
      event.relatedTarget instanceof Node &&
      composerEl.contains(event.relatedTarget)
    ) {
      return
    }
    if (tagDraft.trim() === '' && !localTagError) {
      addingTag = false
      highlightedSuggestion = -1
    }
  }

  async function commitNote() {
    if (notePending || noteCommitInFlight) return
    const parsed = normalizeEvalNoteDraft(noteDraft)
    if (!parsed.ok) {
      localNoteError = parsed.message
      noteDraftDirty = true
      return
    }
    localNoteError = null
    onClearErrors?.(target)

    if (parsed.note === noteDisplayText) {
      noteDraft = parsed.note
      noteDraftDirty = false
      return
    }

    const startedTargetKey = targetKey
    noteCommitInFlight = true
    try {
      const ok = await onSaveNote?.(target, parsed.note)
      if (targetKey === startedTargetKey) {
        if (ok !== false) {
          noteDraft = parsed.note
          noteDraftDirty = false
        } else {
          noteDraftDirty = true
        }
      }
    } finally {
      noteCommitInFlight = false
    }
  }

  function handleNoteKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      skipNextNoteBlur = false
      noteDraft = note ?? ''
      noteDraftDirty = false
      localNoteError = null
      onClearErrors?.(target)
      noteInputEl?.blur()
      return
    }
    if (event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault()
      skipNextNoteBlur = true
      void commitNote()
      noteInputEl?.blur()
      queueMicrotask(() => {
        skipNextNoteBlur = false
      })
    }
  }
</script>

<DetailProperty
  fieldName="tags"
  qualifier={tagQualifier}
  fieldType="string[]"
  showType={false}
  showCopy={tags.length > 0}
  interactive={!onAddTag && !onRemoveTag}
  clampValue={false}
  fieldValue={tags.join(', ')}
  copyValue={tags.join(', ')}
  sourceKey={targetKey}
  {colspan}
>
  {#snippet value()}
    <div class="eval-annotation-tags">
      <div class="eval-annotation-tags__row">
        {#each tags as tag (tag)}
          <span class="eval-tag-token">
            <span class="eval-tag-token__label">{tag}</span>
            {#if onRemoveTag}
              <button
                type="button"
                class="eval-tag-token__remove"
                aria-label={`Remove tag ${tag}`}
                disabled={tagPending}
                onclick={() => {
                  void removeTagValue(tag)
                }}
              >
                <HugeiconsIcon
                  icon={Cancel01Icon}
                  size={12}
                  strokeWidth={1.6}
                  aria-hidden="true"
                />
              </button>
            {/if}
          </span>
        {/each}

        {#if onAddTag}
          {#if addingTag}
            <div
              class="eval-annotation-tags__composer"
              bind:this={composerEl}
              onfocusout={handleTagComposerFocusOut}
            >
              <div class="input-surface eval-tag-input-surface">
                <input
                  bind:this={tagInputEl}
                  type="text"
                  class="input-surface__input eval-tag-input"
                  aria-label="Add local tag"
                  aria-invalid={activeTagError ? 'true' : undefined}
                  aria-describedby={activeTagError ? tagErrorID : undefined}
                  aria-controls={filteredSuggestions.length > 0
                    ? suggestionListID
                    : undefined}
                  placeholder="tag name"
                  maxlength={MAX_EVAL_TAG_RUNES}
                  value={tagDraft}
                  disabled={tagPending}
                  oninput={e => {
                    tagDraft = e.currentTarget.value
                    localTagError = null
                    highlightedSuggestion = -1
                  }}
                  onkeydown={handleTagInputKeydown}
                />
              </div>
              {#if filteredSuggestions.length > 0}
                <div
                  id={suggestionListID}
                  class="eval-tag-suggestions"
                  role="listbox"
                  aria-label="Tag suggestions"
                >
                  {#each filteredSuggestions as item, idx (item.tag)}
                    <button
                      type="button"
                      role="option"
                      aria-selected={idx === highlightedSuggestion}
                      class="eval-tag-suggestions__item item-state"
                      class:eval-tag-suggestions__item--active={idx ===
                        highlightedSuggestion}
                      onmousedown={e => {
                        e.preventDefault()
                        void submitTagValue(item.tag)
                      }}
                    >
                      <span class="min-w-0 truncate">{item.tag}</span>
                      <span class="eval-tag-suggestions__count">
                        [{item.count}]
                      </span>
                    </button>
                  {/each}
                </div>
              {/if}
            </div>
          {:else}
            <button
              bind:this={addTagButtonEl}
              type="button"
              class="eval-add-tag-btn"
              onclick={openTagComposer}
            >
              <HugeiconsIcon
                icon={Add01Icon}
                size={12}
                strokeWidth={1.6}
                aria-hidden="true"
              />
              <span>add tag</span>
            </button>
          {/if}
        {:else if tags.length === 0}
          <span class="eval-annotation-empty">—</span>
        {/if}
      </div>
      {#if activeTagError}
        <FieldErrorMessage id={tagErrorID} message={activeTagError} />
      {/if}
    </div>
  {/snippet}
</DetailProperty>

<DetailProperty
  fieldName="note"
  qualifier={noteQualifier}
  fieldType="string"
  showType={false}
  showCopy={noteDisplayText.length > 0}
  interactive={!onSaveNote}
  clampValue={false}
  fieldValue={noteDisplayText}
  copyValue={noteDisplayText}
  sourceKey={targetKey}
  {colspan}
>
  {#snippet value()}
    <div class="eval-annotation-note">
      {#if onSaveNote}
        <div
          class="input-surface eval-note-surface"
          class:eval-note-surface--multiline={noteDraft.includes('\n')}
        >
          <textarea
            bind:this={noteInputEl}
            class="input-surface__input eval-note-input min-w-0 w-full"
            aria-label="Local triage note"
            aria-invalid={activeNoteError ? 'true' : undefined}
            aria-describedby={activeNoteError ? noteErrorID : undefined}
            placeholder="Add a note..."
            rows={noteDraft.includes('\n') ? 2 : 1}
            maxlength={MAX_EVAL_NOTE_RUNES}
            value={noteDraft}
            disabled={notePending}
            onfocus={() => {
              skipNextNoteBlur = false
            }}
            oninput={e => {
              skipNextNoteBlur = false
              noteDraft = e.currentTarget.value
              noteDraftDirty = true
              localNoteError = null
              onClearErrors?.(target)
            }}
            onkeydown={handleNoteKeydown}
            onblur={() => {
              if (skipNextNoteBlur) {
                skipNextNoteBlur = false
                return
              }
              if (noteDraftDirty && !notePending && !noteCommitInFlight) {
                void commitNote()
              }
            }}></textarea>
        </div>
        {#if noteSaved && !noteDraftDirty && !notePending && !activeNoteError}
          <span class="eval-note-saved" role="status">saved</span>
        {/if}
      {:else if noteDisplayText}
        <span class="whitespace-pre-wrap">{noteDisplayText}</span>
      {:else}
        <span class="eval-annotation-empty">—</span>
      {/if}
      {#if activeNoteError}
        <FieldErrorMessage id={noteErrorID} message={activeNoteError} />
      {/if}
    </div>
  {/snippet}
</DetailProperty>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-annotation-tags {
    @apply flex min-w-0 flex-col gap-1;
    overflow: visible;
    padding-top: 0.25rem;
  }

  .eval-annotation-tags__row {
    @apply flex min-w-0 flex-wrap items-center gap-1.5;
    overflow: visible;
  }

  .eval-tag-token {
    @apply inline-flex max-w-full items-center gap-1 rounded-full px-2.5 py-0.5 font-normal;
    height: 1.625rem;
    font-size: var(--text-sm);
    line-height: 1.25;
    color: var(--color-base-content);
    background: color-mix(
      in oklab,
      var(--color-highlight-low) 38%,
      transparent
    );
  }

  .eval-tag-token__label {
    @apply min-w-0 truncate;
  }

  .eval-tag-token__remove {
    @apply inline-flex size-4 shrink-0 cursor-pointer items-center justify-center rounded-full transition-opacity;
    color: var(--color-subtle);
    opacity: 0.72;
  }

  .eval-tag-token__remove:hover,
  .eval-tag-token__remove:focus-visible {
    color: var(--color-base-content);
    opacity: 1;
  }

  .eval-tag-token__remove:disabled {
    @apply cursor-default opacity-40;
  }

  .eval-annotation-tags__composer {
    @apply relative inline-flex min-w-0 flex-col;
    overflow: visible;
  }

  .eval-tag-input-surface {
    display: inline-flex;
    align-items: center;
    border-radius: 9999px;
    height: 2rem;
    min-height: 2rem;
    padding: 0 0.75rem;
  }

  .eval-tag-input {
    height: 100%;
    width: 10rem;
    max-width: 100%;
    line-height: var(--text-base--line-height);
  }

  .eval-tag-input:focus,
  .eval-tag-input:focus-visible {
    outline: none;
    box-shadow: none;
  }

  .eval-tag-suggestions {
    @apply absolute top-full left-0 z-20 mt-1 flex min-w-44 max-w-64 flex-col rounded-xl py-1;
    background: var(--color-base-200);
    border: 1px solid var(--color-border);
    box-shadow: var(--popover-shadow);
  }

  .eval-tag-suggestions__item {
    @apply flex w-full cursor-pointer items-center justify-between gap-2 px-2.5 py-1 text-left font-normal;
    font-size: var(--text-sm);
    color: var(--color-base-content);
  }

  .eval-tag-suggestions__item--active {
    background: var(--item-hover-bg);
  }

  .eval-tag-suggestions__count {
    @apply shrink-0;
    color: var(--color-subtle);
    font-variant-numeric: tabular-nums;
  }

  .eval-add-tag-btn {
    @apply inline-flex cursor-pointer items-center gap-1 rounded-full bg-transparent py-0.5 font-normal transition-colors;
    height: 1.625rem;
    padding-inline: 0.375rem;
    font-size: var(--text-sm);
    line-height: 1.25;
    color: var(--color-subtle);
  }

  .eval-add-tag-btn:first-child {
    margin-left: -0.375rem;
  }

  .eval-add-tag-btn:hover,
  .eval-add-tag-btn:focus-visible {
    color: var(--color-primary);
  }

  .eval-annotation-note {
    @apply flex min-w-0 flex-col gap-1;
    overflow: visible;
    padding-top: 0.25rem;
  }

  .eval-note-surface {
    display: flex;
    align-items: center;
    width: 100%;
    border-radius: 9999px;
    padding: 0.375rem 0.875rem;
    min-height: calc(var(--control-target-size) + 2px);
  }

  .eval-note-surface--multiline {
    align-items: flex-start;
    border-radius: 0.75rem;
    padding: 0.5rem 0.75rem;
  }

  .eval-note-input {
    height: auto;
    min-height: 1.3125rem;
    line-height: var(--text-base--line-height);
    resize: none;
    field-sizing: content;
  }

  .eval-note-input:focus,
  .eval-note-input:focus-visible {
    outline: none;
    box-shadow: none;
  }

  .eval-note-saved {
    @apply font-normal;
    font-size: var(--text-sm);
    color: var(--color-accent);
  }

  .eval-annotation-empty {
    color: var(--color-subtle);
  }
</style>
