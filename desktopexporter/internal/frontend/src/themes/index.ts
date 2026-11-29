import definitions from './madoromi.json' with { type: 'json' }
import { GRAPH_COLORS, GRAPH_PALETTE_VERSION } from './graph-inks'

export type ThemeName = keyof typeof definitions
export const DEFAULT_THEME: ThemeName = 'madoromi-aki-yoru'
export const SEASONS = [
  { id: 'haru', name: 'Spring', japanese: 'Haru' },
  { id: 'natsu', name: 'Summer', japanese: 'Natsu' },
  { id: 'aki', name: 'Autumn', japanese: 'Aki' },
  { id: 'fuyu', name: 'Winter', japanese: 'Fuyu' },
] as const
export type Season = (typeof SEASONS)[number]['id']
export type ColorScheme = 'light' | 'dark'
export type ThemeMode = 'system' | ColorScheme

export const SERIES_PALETTE_VERSION = GRAPH_PALETTE_VERSION
export const SERIES_COLOR_COUNT = GRAPH_COLORS.length
export function themeName(season: Season, scheme: ColorScheme): ThemeName {
  return `madoromi-${season}-${scheme === 'light' ? 'hiru' : 'yoru'}`
}
export const THEMES = SEASONS.flatMap(season =>
  (['light', 'dark'] as const).map(scheme => {
    const id = themeName(season.id, scheme)
    return {
      id,
      season: season.id,
      scheme,
      ...definitions[id],
    }
  })
)
export type Theme = (typeof THEMES)[number]

const byName = new Map<string, Theme>(THEMES.map(theme => [theme.id, theme]))

export function isSeason(value: string | null | undefined): value is Season {
  return (
    value === 'haru' || value === 'natsu' || value === 'aki' || value === 'fuyu'
  )
}

export function isThemeMode(
  value: string | null | undefined
): value is ThemeMode {
  return value === 'system' || value === 'light' || value === 'dark'
}

export function isThemeName(
  value: string | null | undefined
): value is ThemeName {
  return Boolean(value && byName.has(value))
}

export function resolveThemeMode(
  mode: ThemeMode,
  prefersDark: boolean
): ColorScheme {
  if (mode === 'system') return prefersDark ? 'dark' : 'light'
  return mode
}

/** Unknown names use Autumn Night. */
export function getTheme(name: string = ''): Theme {
  return byName.get(name) ?? byName.get(DEFAULT_THEME)!
}

/** Official ink shades retain their identity across seasons and Day/Night. */
export function getSeriesPalette(_name: string = ''): readonly string[] {
  return GRAPH_COLORS
}

export function restoreTheme(
  saved: string | null,
  prefersDark: boolean
): Theme {
  if (saved && byName.has(saved)) return getTheme(saved)
  return getTheme(themeName('aki', prefersDark ? 'dark' : 'light'))
}
