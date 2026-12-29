// Reactive view and controller for the active theme. Appearance controls
// call `setThemeMode` or `setThemeSeason` to update `data-theme` and
// `data-color-scheme` on <html>, while consumers read `themeSignal.value`
// inside `$derived` so Svelte re-evaluates on theme changes (including live
// OS dark/light updates while in `system` mode).

import { createSubscriber } from 'svelte/reactivity'
import {
  getTheme,
  isSeason,
  isThemeMode,
  isThemeName,
  resolveThemeMode,
  themeName,
  type Season,
  type ThemeMode,
  type ThemeName,
} from '@/themes'

const MODE_STORAGE_KEY = 'theme-mode'
const SEASON_STORAGE_KEY = 'theme-season'
const LEGACY_THEME_STORAGE_KEY = 'theme'

const listeners = new Set<() => void>()

let currentMode: ThemeMode = 'system'
let currentSeason: Season = 'aki'
let watchedQuery: MediaQueryList | null = null

function readDataTheme(): string {
  if (typeof document === 'undefined') return ''
  return document.documentElement.getAttribute('data-theme') ?? ''
}

function prefersDarkScheme(): boolean {
  return (
    typeof window !== 'undefined' &&
    Boolean(window.matchMedia?.('(prefers-color-scheme: dark)').matches)
  )
}

function storageGet(key: string): string | null {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

function storageSet(key: string, value: string) {
  try {
    localStorage.setItem(key, value)
  } catch {
    // Theme controls still work when browser storage is unavailable.
  }
}

function storageRemove(key: string) {
  try {
    localStorage.removeItem(key)
  } catch {
    // Theme controls still work when browser storage is unavailable.
  }
}

function notifyListeners() {
  for (const update of listeners) {
    update()
  }
}

function currentResolvedTheme(): ThemeName {
  return themeName(
    currentSeason,
    resolveThemeMode(currentMode, prefersDarkScheme())
  )
}

function applyResolvedDOM(theme: ThemeName) {
  if (typeof document !== 'undefined') {
    document.documentElement.setAttribute('data-theme', theme)
    document.documentElement.setAttribute(
      'data-color-scheme',
      getTheme(theme).scheme
    )
  }
  notifyListeners()
}

function persistSelection(
  mode: ThemeMode,
  season: Season,
  resolved: ThemeName
) {
  storageSet(MODE_STORAGE_KEY, mode)
  storageSet(SEASON_STORAGE_KEY, season)
  if (mode === 'system') {
    storageRemove(LEGACY_THEME_STORAGE_KEY)
  } else {
    storageSet(LEGACY_THEME_STORAGE_KEY, resolved)
  }
}

function runViewTransition(update: () => void) {
  if (typeof document !== 'undefined' && document.startViewTransition) {
    try {
      const transition = document.startViewTransition(update)
      void transition?.finished?.catch(() => {})
    } catch {
      update()
    }
  } else {
    update()
  }
}

const handleMediaChange = (event: MediaQueryListEvent) => {
  if (currentMode !== 'system') return
  const next = themeName(currentSeason, event.matches ? 'dark' : 'light')
  applyResolvedDOM(next)
}

function ensureSystemThemeListener() {
  if (typeof window === 'undefined' || !window.matchMedia) return
  const query = window.matchMedia('(prefers-color-scheme: dark)')
  if (watchedQuery === query) return
  watchedQuery?.removeEventListener('change', handleMediaChange)
  watchedQuery = query
  query.addEventListener('change', handleMediaChange)
}

const subscribe = createSubscriber(update => {
  listeners.add(update)
  if (typeof document === 'undefined') {
    return () => {
      listeners.delete(update)
    }
  }
  const observer = new MutationObserver(() => update())
  observer.observe(document.documentElement, {
    attributes: true,
    attributeFilter: ['data-theme'],
  })
  return () => {
    observer.disconnect()
    listeners.delete(update)
  }
})

function setPreference(
  mode: ThemeMode,
  season: Season,
  animate = true,
  persist = true
) {
  currentMode = mode
  currentSeason = season
  const resolved = currentResolvedTheme()
  if (persist) {
    persistSelection(mode, season, resolved)
  }
  ensureSystemThemeListener()
  notifyListeners()
  if (animate && readDataTheme() !== resolved) {
    runViewTransition(() => applyResolvedDOM(currentResolvedTheme()))
  } else {
    applyResolvedDOM(resolved)
  }
}

/** Update theme mode (`system`, `light`, or `dark`) while keeping the season. */
export function setThemeMode(
  mode: ThemeMode,
  options?: { animate?: boolean; persist?: boolean }
) {
  setPreference(
    mode,
    currentSeason,
    options?.animate ?? true,
    options?.persist ?? true
  )
}

/** Update theme season while keeping the active mode (`system`, `light`, or `dark`). */
export function setThemeSeason(season: Season) {
  setPreference(currentMode, season)
}

/** Restore the saved preference (or legacy `theme` key), defaulting to System + Autumn. */
export function restoreSavedTheme(): ThemeName {
  const savedMode = storageGet(MODE_STORAGE_KEY)
  const savedSeason = storageGet(SEASON_STORAGE_KEY)
  const legacyTheme = storageGet(LEGACY_THEME_STORAGE_KEY)

  let mode: ThemeMode = 'system'
  let season: Season = isSeason(savedSeason) ? savedSeason : 'aki'

  if (isThemeMode(savedMode)) {
    mode = savedMode
    if (!isSeason(savedSeason) && isThemeName(legacyTheme)) {
      season = getTheme(legacyTheme).season
    }
  } else if (isThemeName(legacyTheme)) {
    const parsed = getTheme(legacyTheme)
    mode = parsed.scheme
    season = parsed.season
  }

  currentMode = mode
  currentSeason = season
  const resolved = currentResolvedTheme()
  ensureSystemThemeListener()
  applyResolvedDOM(resolved)
  return resolved
}

/**
 * `themeSignal.value` returns the current theme identity and
 * registers the calling reactive scope as a dependency, so it will
 * re-run when the theme changes.
 */
export const themeSignal = {
  get value(): string {
    subscribe()
    return readDataTheme()
  },
}

/** Reactive preference mode (`system`, `light`, or `dark`). */
export const themeModeSignal = {
  get value(): ThemeMode {
    subscribe()
    return currentMode
  },
}

/** Reactive preference season (`haru`, `natsu`, `aki`, or `fuyu`). */
export const themeSeasonSignal = {
  get value(): Season {
    subscribe()
    return currentSeason
  },
}
