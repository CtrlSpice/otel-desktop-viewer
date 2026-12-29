type ParsedRgbColor = {
  readonly r: number
  readonly g: number
  readonly b: number
  readonly a: number
}

function parseHexColor(raw: string): ParsedRgbColor | null {
  if (!raw.startsWith('#')) return null
  const hex = raw.slice(1)
  if (!/^[0-9a-f]+$/i.test(hex)) return null

  if (hex.length === 3 || hex.length === 4) {
    const r = Number.parseInt(hex[0]! + hex[0]!, 16)
    const g = Number.parseInt(hex[1]! + hex[1]!, 16)
    const b = Number.parseInt(hex[2]! + hex[2]!, 16)
    const a =
      hex.length === 4 ? Number.parseInt(hex[3]! + hex[3]!, 16) / 255 : 1
    return { r, g, b, a }
  }

  if (hex.length === 6 || hex.length === 8) {
    const r = Number.parseInt(hex.slice(0, 2), 16)
    const g = Number.parseInt(hex.slice(2, 4), 16)
    const b = Number.parseInt(hex.slice(4, 6), 16)
    const a = hex.length === 8 ? Number.parseInt(hex.slice(6, 8), 16) / 255 : 1
    return { r, g, b, a }
  }

  return null
}

const STRICT_NUMBER_RE = /^[+-]?(?:\d+\.?\d*|\.\d+)$/
const WCAG_LUMINANCE_MIDPOINT = Math.sqrt(1.05 * 0.05) - 0.05

function parseRgbChannel(token: string): number | null {
  const trimmed = token.trim()
  if (!trimmed) return null
  if (trimmed.endsWith('%')) {
    const numeric = trimmed.slice(0, -1).trim()
    if (!STRICT_NUMBER_RE.test(numeric)) return null
    const value = Number.parseFloat(numeric)
    if (!Number.isFinite(value)) return null
    return Math.min(255, Math.max(0, (value / 100) * 255))
  }
  if (!STRICT_NUMBER_RE.test(trimmed)) return null
  const value = Number.parseFloat(trimmed)
  if (!Number.isFinite(value)) return null
  return Math.min(255, Math.max(0, value))
}

function parseAlphaChannel(token: string): number | null {
  const trimmed = token.trim()
  if (!trimmed) return null
  if (trimmed.endsWith('%')) {
    const numeric = trimmed.slice(0, -1).trim()
    if (!STRICT_NUMBER_RE.test(numeric)) return null
    const value = Number.parseFloat(numeric)
    if (!Number.isFinite(value)) return null
    return Math.min(1, Math.max(0, value / 100))
  }
  if (!STRICT_NUMBER_RE.test(trimmed)) return null
  const value = Number.parseFloat(trimmed)
  if (!Number.isFinite(value)) return null
  return Math.min(1, Math.max(0, value))
}

function parseRgbFunction(raw: string): ParsedRgbColor | null {
  const match = raw.match(/^rgba?\(([^()]+)\)$/i)
  if (!match) return null
  const body = match[1]!.trim()

  const slashParts = body.split('/')
  if (slashParts.length > 2) return null

  const colorPart = slashParts[0]!.trim()
  const tokens = colorPart.includes(',')
    ? colorPart.split(',').map(part => part.trim())
    : colorPart.split(/\s+/).filter(Boolean)

  let alphaToken: string | null = slashParts[1]?.trim() ?? null
  if (tokens.length === 4 && alphaToken === null && colorPart.includes(',')) {
    alphaToken = tokens.pop()!
  }
  if (tokens.length !== 3) return null

  const r = parseRgbChannel(tokens[0]!)
  const g = parseRgbChannel(tokens[1]!)
  const b = parseRgbChannel(tokens[2]!)
  const a = alphaToken === null ? 1 : parseAlphaChannel(alphaToken)
  if (r === null || g === null || b === null || a === null) return null

  return { r, g, b, a }
}

function parseCssColor(raw: string): ParsedRgbColor | null {
  const trimmed = raw.trim()
  if (!trimmed) return null
  return parseHexColor(trimmed) ?? parseRgbFunction(trimmed)
}

function channelToLinear(value: number): number {
  const srgb = value / 255
  return srgb <= 0.04045 ? srgb / 12.92 : ((srgb + 0.055) / 1.055) ** 2.4
}

function relativeLuminance(color: ParsedRgbColor): number {
  return (
    0.2126 * channelToLinear(color.r) +
    0.7152 * channelToLinear(color.g) +
    0.0722 * channelToLinear(color.b)
  )
}

/**
 * Resolve the host colour scheme from explicit `theme` metadata or an opaque
 * `--color-background-primary` host CSS variable.
 */
export function resolveHostThemeMode(
  hostTheme: string | undefined,
  hostVariables?: Record<string, string | undefined>
): 'dark' | 'light' | null {
  if (hostTheme === 'dark' || hostTheme === 'light') {
    return hostTheme
  }
  const bg = hostVariables?.['--color-background-primary']
  if (bg === undefined) return null
  const parsed = parseCssColor(bg)
  if (!parsed || parsed.a < 0.5) return null
  return relativeLuminance(parsed) > WCAG_LUMINANCE_MIDPOINT ? 'light' : 'dark'
}

/**
 * Apply host style variables onto `target`, removing any previously tracked
 * variable that is absent/undefined in `nextVariables` (or clearing all when
 * `resetExisting` is true and no `nextVariables` are provided).
 */
export function syncHostStyleVariables(
  target: HTMLElement,
  appliedKeys: Set<string>,
  nextVariables: Record<string, string | undefined> | undefined,
  resetExisting: boolean
): void {
  if (nextVariables) {
    for (const key of appliedKeys) {
      const value = nextVariables[key]
      if (value === undefined || value.trim() === '') {
        target.style.removeProperty(key)
        appliedKeys.delete(key)
      }
    }
    for (const [key, value] of Object.entries(nextVariables)) {
      if (value !== undefined && value.trim() !== '') {
        target.style.setProperty(key, value)
        appliedKeys.add(key)
      }
    }
    return
  }

  if (!resetExisting) return
  for (const key of appliedKeys) {
    target.style.removeProperty(key)
  }
  appliedKeys.clear()
}
