export type StartupPorts = {
  browserPort: number
  httpPort: number
  grpcPort: number
}

export type StartupPortsInput = {
  browserPort?: number
  httpPort?: number
  grpcPort?: number
}

export type RecoveryState = {
  error: string
  ports: StartupPorts
  hasCliPortFlags: boolean
}

export type RecoverySenderOptions = {
  hasWindow: boolean
  sameWebContents: boolean
  sameMainFrame: boolean
  frameUrl: string
}

type SavedSettingsFile = {
  host?: string
  browserPort?: number
  httpPort?: number
  grpcPort?: number
  openBrowser?: boolean
  dbMaxSize?: string
  dbMaxMemory?: string
  selfTelemetryEndpoint?: string
  blockedKeyPatterns?: string[]
  blockedValues?: string[]
}

export const DEFAULT_STARTUP_PORTS: Readonly<StartupPorts> = {
  browserPort: 8000,
  httpPort: 4318,
  grpcPort: 4317,
}

const PORT_MIN = 1
const PORT_MAX = 65535
const MAX_INT64 = (1n << 63n) - 1n
const MIN_DB_MAX_MEMORY_BYTES = 128n << 20n
const DB_MAX_SIZE_RE = /^(\d+)\s*(B|KB|MB|GB|TB)?$/i
const INVALID_HOST_CHARS_RE = /[?%/@#[\]\\<>"`{}|^]/

function hasWhitespaceOrControl(value: string): boolean {
  for (const ch of value) {
    const code = ch.charCodeAt(0)
    if (code <= 0x1f || (code >= 0x7f && code <= 0x9f)) {
      return true
    }
  }
  return /\s/.test(value)
}

function sizeMultiplier(unit: string): bigint {
  switch (unit) {
    case 'KB':
      return 1n << 10n
    case 'MB':
      return 1n << 20n
    case 'GB':
      return 1n << 30n
    case 'TB':
      return 1n << 40n
    default:
      return 1n
  }
}

function parsePortString(raw: string): number | null {
  const trimmed = raw.trim()
  if (!/^\d+$/.test(trimmed)) {
    return null
  }
  const value = Number(trimmed)
  if (!Number.isInteger(value) || value < PORT_MIN || value > PORT_MAX) {
    return null
  }
  return value
}

function isPlainObject(value: unknown): value is object {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isStringValue(value: unknown): value is string {
  return typeof value === 'string'
}

function isBooleanValue(value: unknown): value is boolean {
  return typeof value === 'boolean'
}

function isValidPort(value: unknown): value is number {
  return (
    typeof value === 'number' &&
    Number.isInteger(value) &&
    value >= PORT_MIN &&
    value <= PORT_MAX
  )
}

function isValidSavedHost(value: unknown): value is string {
  if (!isStringValue(value)) {
    return false
  }
  const host = value.trim()
  if (
    !host ||
    hasWhitespaceOrControl(host) ||
    INVALID_HOST_CHARS_RE.test(host)
  ) {
    return false
  }
  if (host.includes(':')) {
    try {
      const parsed = new URL(`http://[${host}]`)
      return parsed.port === ''
    } catch {
      return false
    }
  }
  return true
}

function parseSavedByteSize(value: string): bigint | null {
  const trimmed = value.trim()
  const match = DB_MAX_SIZE_RE.exec(trimmed)
  if (!match || !match[1]) {
    return null
  }
  const amount = BigInt(match[1])
  const unit = (match[2] ?? 'B').toUpperCase()
  const bytes = amount * sizeMultiplier(unit)
  return bytes <= MAX_INT64 ? bytes : null
}

function isValidSavedDbMaxSize(value: unknown): value is string {
  return isStringValue(value) && parseSavedByteSize(value) !== null
}

function isValidSavedDbMaxMemory(value: unknown): value is string {
  if (!isStringValue(value)) {
    return false
  }
  const bytes = parseSavedByteSize(value)
  return bytes !== null && bytes >= MIN_DB_MAX_MEMORY_BYTES
}

function isValidSavedSelfTelemetryEndpoint(value: unknown): value is string {
  if (!isStringValue(value)) {
    return false
  }
  const trimmed = value.trim()
  if (trimmed === '') {
    return true
  }
  if (
    hasWhitespaceOrControl(trimmed) ||
    trimmed.includes('#') ||
    trimmed.includes('%') ||
    trimmed.includes('\\')
  ) {
    return false
  }
  if (trimmed.includes('://')) {
    let parsed: URL
    try {
      parsed = new URL(trimmed)
    } catch {
      return false
    }
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
      return false
    }
    const afterScheme = trimmed.slice(trimmed.indexOf('://') + 3)
    const authority = afterScheme.split(/[/?#]/, 1)[0] ?? ''
    const rawPath = afterScheme.slice(authority.length)
    if (
      authority.includes('@') ||
      parsed.username ||
      parsed.password ||
      parsed.search ||
      parsed.hash ||
      afterScheme.includes('?') ||
      (rawPath !== '' && rawPath !== '/') ||
      (parsed.pathname !== '' && parsed.pathname !== '/') ||
      authority.endsWith(':')
    ) {
      return false
    }
    const hostname =
      parsed.hostname.startsWith('[') && parsed.hostname.endsWith(']')
        ? parsed.hostname.slice(1, -1)
        : parsed.hostname
    if (!hostname || !isValidSavedHost(hostname)) {
      return false
    }
    if (parsed.port !== '' && parsePortString(parsed.port) === null) {
      return false
    }
    return true
  }

  let hostPart = ''
  let portPart = ''
  if (trimmed.startsWith('[')) {
    const closing = trimmed.indexOf(']')
    if (closing <= 1 || trimmed[closing + 1] !== ':') {
      return false
    }
    hostPart = trimmed.slice(1, closing)
    portPart = trimmed.slice(closing + 2)
    if (!hostPart.includes(':')) {
      return false
    }
  } else {
    const colon = trimmed.indexOf(':')
    if (colon <= 0 || trimmed.indexOf(':', colon + 1) !== -1) {
      return false
    }
    hostPart = trimmed.slice(0, colon)
    portPart = trimmed.slice(colon + 1)
  }
  if (!isValidSavedHost(hostPart) || parsePortString(portPart) === null) {
    return false
  }
  try {
    new URL(`http://${trimmed}`)
    return true
  } catch {
    return false
  }
}

const MAX_SAVED_PATTERNS = 64
const MAX_SAVED_PATTERN_LENGTH = 256
const utf8PatternEncoder = new TextEncoder()

const POSIX_CLASS_NAMES = new Set([
  'alnum',
  'alpha',
  'ascii',
  'blank',
  'cntrl',
  'digit',
  'graph',
  'lower',
  'print',
  'punct',
  'space',
  'upper',
  'word',
  'xdigit',
])

const SINGLE_LETTER_UNICODE_CATS = new Set(['C', 'L', 'M', 'N', 'P', 'S', 'Z'])

// Canonical Go 1.26 RE2 unicode.Categories, unicode.CategoryAliases, unicode.Scripts,
// and special tables (Any, ASCII, Assigned), matching regexp/syntax.canonicalName.
const GO_RE2_UNICODE_CLASSES = new Set([
  'Adlam',
  'Ahom',
  'Anatolianhieroglyphs',
  'Any',
  'Arabic',
  'Armenian',
  'Ascii',
  'Assigned',
  'Avestan',
  'Balinese',
  'Bamum',
  'Bassavah',
  'Batak',
  'Bengali',
  'Bhaiksuki',
  'Bopomofo',
  'Brahmi',
  'Braille',
  'Buginese',
  'Buhid',
  'C',
  'Canadianaboriginal',
  'Carian',
  'Casedletter',
  'Caucasianalbanian',
  'Cc',
  'Cf',
  'Chakma',
  'Cham',
  'Cherokee',
  'Chorasmian',
  'Closepunctuation',
  'Cn',
  'Cntrl',
  'Co',
  'Combiningmark',
  'Common',
  'Connectorpunctuation',
  'Control',
  'Coptic',
  'Cs',
  'Cuneiform',
  'Currencysymbol',
  'Cypriot',
  'Cyprominoan',
  'Cyrillic',
  'Dashpunctuation',
  'Decimalnumber',
  'Deseret',
  'Devanagari',
  'Digit',
  'Divesakuru',
  'Dogra',
  'Duployan',
  'Egyptianhieroglyphs',
  'Elbasan',
  'Elymaic',
  'Enclosingmark',
  'Ethiopic',
  'Finalpunctuation',
  'Format',
  'Georgian',
  'Glagolitic',
  'Gothic',
  'Grantha',
  'Greek',
  'Gujarati',
  'Gunjalagondi',
  'Gurmukhi',
  'Han',
  'Hangul',
  'Hanifirohingya',
  'Hanunoo',
  'Hatran',
  'Hebrew',
  'Hiragana',
  'Imperialaramaic',
  'Inherited',
  'Initialpunctuation',
  'Inscriptionalpahlavi',
  'Inscriptionalparthian',
  'Javanese',
  'Kaithi',
  'Kannada',
  'Katakana',
  'Kawi',
  'Kayahli',
  'Kharoshthi',
  'Khitansmallscript',
  'Khmer',
  'Khojki',
  'Khudawadi',
  'L',
  'Lao',
  'Latin',
  'Lc',
  'Lepcha',
  'Letter',
  'Letternumber',
  'Limbu',
  'Lineara',
  'Linearb',
  'Lineseparator',
  'Lisu',
  'Ll',
  'Lm',
  'Lo',
  'Lowercaseletter',
  'Lt',
  'Lu',
  'Lycian',
  'Lydian',
  'M',
  'Mahajani',
  'Makasar',
  'Malayalam',
  'Mandaic',
  'Manichaean',
  'Marchen',
  'Mark',
  'Masaramgondi',
  'Mathsymbol',
  'Mc',
  'Me',
  'Medefaidrin',
  'Meeteimayek',
  'Mendekikakui',
  'Meroiticcursive',
  'Meroitichieroglyphs',
  'Miao',
  'Mn',
  'Modi',
  'Modifierletter',
  'Modifiersymbol',
  'Mongolian',
  'Mro',
  'Multani',
  'Myanmar',
  'N',
  'Nabataean',
  'Nagmundari',
  'Nandinagari',
  'Nd',
  'Newa',
  'Newtailue',
  'Nko',
  'Nl',
  'No',
  'Nonspacingmark',
  'Number',
  'Nushu',
  'Nyiakengpuachuehmong',
  'Ogham',
  'Olchiki',
  'Oldhungarian',
  'Olditalic',
  'Oldnortharabian',
  'Oldpermic',
  'Oldpersian',
  'Oldsogdian',
  'Oldsoutharabian',
  'Oldturkic',
  'Olduyghur',
  'Openpunctuation',
  'Oriya',
  'Osage',
  'Osmanya',
  'Other',
  'Otherletter',
  'Othernumber',
  'Otherpunctuation',
  'Othersymbol',
  'P',
  'Pahawhhmong',
  'Palmyrene',
  'Paragraphseparator',
  'Paucinhau',
  'Pc',
  'Pd',
  'Pe',
  'Pf',
  'Phagspa',
  'Phoenician',
  'Pi',
  'Po',
  'Privateuse',
  'Ps',
  'Psalterpahlavi',
  'Punct',
  'Punctuation',
  'Rejang',
  'Runic',
  'S',
  'Samaritan',
  'Saurashtra',
  'Sc',
  'Separator',
  'Sharada',
  'Shavian',
  'Siddham',
  'Signwriting',
  'Sinhala',
  'Sk',
  'Sm',
  'So',
  'Sogdian',
  'Sorasompeng',
  'Soyombo',
  'Spaceseparator',
  'Spacingmark',
  'Sundanese',
  'Surrogate',
  'Sylotinagri',
  'Symbol',
  'Syriac',
  'Tagalog',
  'Tagbanwa',
  'Taile',
  'Taitham',
  'Taiviet',
  'Takri',
  'Tamil',
  'Tangsa',
  'Tangut',
  'Telugu',
  'Thaana',
  'Thai',
  'Tibetan',
  'Tifinagh',
  'Tirhuta',
  'Titlecaseletter',
  'Toto',
  'Ugaritic',
  'Unassigned',
  'Uppercaseletter',
  'Vai',
  'Vithkuqi',
  'Wancho',
  'Warangciti',
  'Yezidi',
  'Yi',
  'Z',
  'Zanabazarsquare',
  'Zl',
  'Zp',
  'Zs',
])

function canonicalizeGoUnicodeName(name: string): string | null {
  if (!/^[A-Za-z_ -]+$/.test(name)) return null
  const stripped = name.replace(/[_ -]+/g, '')
  if (!stripped) return null
  return stripped[0]!.toUpperCase() + stripped.slice(1).toLowerCase()
}

function isHexDigit(ch: string): boolean {
  return (
    (ch >= '0' && ch <= '9') ||
    (ch >= 'a' && ch <= 'f') ||
    (ch >= 'A' && ch <= 'F')
  )
}

function isOctalDigit(ch: string): boolean {
  return ch >= '0' && ch <= '7'
}

function isAsciiAlnum(ch: string): boolean {
  return (
    (ch >= '0' && ch <= '9') ||
    (ch >= 'a' && ch <= 'z') ||
    (ch >= 'A' && ch <= 'Z')
  )
}

function isValidGoUnicodeProperty(name: string): boolean {
  const canonical = canonicalizeGoUnicodeName(name)
  return canonical !== null && GO_RE2_UNICODE_CLASSES.has(canonical)
}

type RepeatQuantifierMatch = {
  length: number
  min: number
}

type Re2CharEscapeStep = {
  ok: boolean
  isClass: boolean
  codePoint: number
}

type Re2AtomStep = {
  ok: boolean
  zeroLength: boolean
  quantifiable: boolean
}

type Re2BranchStep = {
  ok: boolean
  zeroLength: boolean
}

function matchRepeatQuantifier(
  expr: string,
  pos: number
): RepeatQuantifierMatch | 'invalid' | null {
  if (expr[pos] !== '{') return null
  const match = /^\{(\d+)(?:,(\d*))?\}/.exec(expr.slice(pos))
  if (!match || !match[1]) return null
  const min = Number(match[1])
  if (!Number.isInteger(min) || min > 1000) return 'invalid'
  const maxStr = match[2]
  if (maxStr !== undefined && maxStr !== '') {
    const max = Number(maxStr)
    if (!Number.isInteger(max) || max > 1000 || max < min) return 'invalid'
  }
  return { length: match[0].length, min }
}

function isValidGoRe2Pattern(expr: string): boolean {
  let pos = 0

  function parseCharOrClassEscape(): Re2CharEscapeStep {
    if (pos >= expr.length) return { ok: false, isClass: false, codePoint: 0 }
    const esc = expr[pos]!
    if (
      esc === 'd' ||
      esc === 'D' ||
      esc === 's' ||
      esc === 'S' ||
      esc === 'w' ||
      esc === 'W'
    ) {
      pos += 1
      return { ok: true, isClass: true, codePoint: -1 }
    }
    switch (esc) {
      case 'a':
        pos += 1
        return { ok: true, isClass: false, codePoint: 0x07 }
      case 'f':
        pos += 1
        return { ok: true, isClass: false, codePoint: 0x0c }
      case 'n':
        pos += 1
        return { ok: true, isClass: false, codePoint: 0x0a }
      case 'r':
        pos += 1
        return { ok: true, isClass: false, codePoint: 0x0d }
      case 't':
        pos += 1
        return { ok: true, isClass: false, codePoint: 0x09 }
      case 'v':
        pos += 1
        return { ok: true, isClass: false, codePoint: 0x0b }
    }
    if (esc === 'x') {
      pos += 1
      if (pos < expr.length && expr[pos] === '{') {
        pos += 1
        const start = pos
        while (pos < expr.length && isHexDigit(expr[pos]!)) pos += 1
        if (pos === start || pos >= expr.length || expr[pos] !== '}') {
          return { ok: false, isClass: false, codePoint: 0 }
        }
        const cp = Number.parseInt(expr.slice(start, pos), 16)
        pos += 1
        if (!Number.isFinite(cp) || cp > 0x10ffff) {
          return { ok: false, isClass: false, codePoint: 0 }
        }
        return { ok: true, isClass: false, codePoint: cp }
      }
      if (
        pos + 1 >= expr.length ||
        !isHexDigit(expr[pos]!) ||
        !isHexDigit(expr[pos + 1]!)
      ) {
        return { ok: false, isClass: false, codePoint: 0 }
      }
      const cp = Number.parseInt(expr.slice(pos, pos + 2), 16)
      pos += 2
      return { ok: true, isClass: false, codePoint: cp }
    }
    if (esc === 'p' || esc === 'P') {
      pos += 1
      if (pos >= expr.length) return { ok: false, isClass: false, codePoint: 0 }
      if (expr[pos] === '{') {
        pos += 1
        if (pos < expr.length && expr[pos] === '^') pos += 1
        const start = pos
        while (pos < expr.length && expr[pos] !== '}') pos += 1
        const name = expr.slice(start, pos)
        if (
          !name ||
          pos >= expr.length ||
          expr[pos] !== '}' ||
          !isValidGoUnicodeProperty(name)
        ) {
          return { ok: false, isClass: false, codePoint: 0 }
        }
        pos += 1
        return { ok: true, isClass: true, codePoint: -1 }
      }
      if (!SINGLE_LETTER_UNICODE_CATS.has(expr[pos]!.toUpperCase())) {
        return { ok: false, isClass: false, codePoint: 0 }
      }
      pos += 1
      return { ok: true, isClass: true, codePoint: -1 }
    }
    if (isOctalDigit(esc)) {
      const start = pos
      let count = 0
      while (pos < expr.length && count < 3 && isOctalDigit(expr[pos]!)) {
        pos += 1
        count += 1
      }
      const digits = expr.slice(start, pos)
      if (esc !== '0' && digits.length < 2) {
        return { ok: false, isClass: false, codePoint: 0 }
      }
      const cp = Number.parseInt(digits, 8)
      if (cp > 0x10ffff) return { ok: false, isClass: false, codePoint: 0 }
      return { ok: true, isClass: false, codePoint: cp }
    }
    if (!isAsciiAlnum(esc)) {
      const cp = expr.codePointAt(pos)!
      pos += cp > 0xffff ? 2 : 1
      return { ok: true, isClass: false, codePoint: cp }
    }
    return { ok: false, isClass: false, codePoint: 0 }
  }

  function parseCharClass(): Re2AtomStep {
    pos += 1
    if (pos < expr.length && expr[pos] === '^') pos += 1
    let first = true
    while (pos < expr.length) {
      if (!first && expr[pos] === ']') {
        pos += 1
        return { ok: true, zeroLength: false, quantifiable: true }
      }
      first = false
      if (expr.startsWith('[:', pos)) {
        const closeIdx = expr.indexOf(':]', pos + 2)
        if (closeIdx !== -1) {
          let name = expr.slice(pos + 2, closeIdx)
          if (name.startsWith('^')) name = name.slice(1)
          if (!POSIX_CLASS_NAMES.has(name)) {
            return { ok: false, zeroLength: false, quantifiable: false }
          }
          pos = closeIdx + 2
          continue
        }
      }
      let loIsClass = false
      let loCp = 0
      if (expr[pos] === '\\') {
        pos += 1
        const esc = parseCharOrClassEscape()
        if (!esc.ok) {
          return { ok: false, zeroLength: false, quantifiable: false }
        }
        loIsClass = esc.isClass
        loCp = esc.codePoint
      } else {
        loCp = expr.codePointAt(pos)!
        pos += loCp > 0xffff ? 2 : 1
      }
      if (pos + 1 < expr.length && expr[pos] === '-' && expr[pos + 1] !== ']') {
        if (loIsClass || expr.startsWith('[:', pos + 1)) {
          return { ok: false, zeroLength: false, quantifiable: false }
        }
        pos += 1
        let hiIsClass = false
        let hiCp = 0
        if (expr[pos] === '\\') {
          pos += 1
          const hiEsc = parseCharOrClassEscape()
          if (!hiEsc.ok) {
            return { ok: false, zeroLength: false, quantifiable: false }
          }
          hiIsClass = hiEsc.isClass
          hiCp = hiEsc.codePoint
        } else {
          hiCp = expr.codePointAt(pos)!
          pos += hiCp > 0xffff ? 2 : 1
        }
        if (hiIsClass || hiCp < loCp) {
          return { ok: false, zeroLength: false, quantifiable: false }
        }
      }
    }
    return { ok: false, zeroLength: false, quantifiable: false }
  }

  function parseGroup(): Re2AtomStep {
    pos += 1
    if (pos >= expr.length) {
      return { ok: false, zeroLength: false, quantifiable: false }
    }
    if (expr[pos] === '?') {
      pos += 1
      if (pos >= expr.length) {
        return { ok: false, zeroLength: false, quantifiable: false }
      }
      if (
        expr[pos] === '=' ||
        expr[pos] === '!' ||
        expr.startsWith('<=', pos) ||
        expr.startsWith('<!', pos)
      ) {
        return { ok: false, zeroLength: false, quantifiable: false }
      }
      if (expr.startsWith('P<', pos) || expr[pos] === '<') {
        pos += expr[pos] === 'P' ? 2 : 1
        const closeAngle = expr.indexOf('>', pos)
        if (
          closeAngle <= pos ||
          !/^[A-Za-z0-9_]+$/.test(expr.slice(pos, closeAngle))
        ) {
          return { ok: false, zeroLength: false, quantifiable: false }
        }
        pos = closeAngle + 1
        const inner = parseAlternation(true)
        if (!inner.ok || pos >= expr.length || expr[pos] !== ')') {
          return { ok: false, zeroLength: false, quantifiable: false }
        }
        pos += 1
        return { ok: true, zeroLength: inner.zeroLength, quantifiable: true }
      }
      let seenMinus = false
      let before = 0
      let after = 0
      while (pos < expr.length && expr[pos] !== ':' && expr[pos] !== ')') {
        const ch = expr[pos]!
        if (ch === '-') {
          if (seenMinus) {
            return { ok: false, zeroLength: false, quantifiable: false }
          }
          seenMinus = true
        } else if (ch === 'i' || ch === 'm' || ch === 's' || ch === 'U') {
          if (seenMinus) after += 1
          else before += 1
        } else {
          return { ok: false, zeroLength: false, quantifiable: false }
        }
        pos += 1
      }
      if (pos >= expr.length || (seenMinus && after === 0)) {
        return { ok: false, zeroLength: false, quantifiable: false }
      }
      if (expr[pos] === ')') {
        if (before === 0 && after === 0) {
          return { ok: false, zeroLength: false, quantifiable: false }
        }
        pos += 1
        return { ok: true, zeroLength: true, quantifiable: false }
      }
      pos += 1
      const scoped = parseAlternation(true)
      if (!scoped.ok || pos >= expr.length || expr[pos] !== ')') {
        return { ok: false, zeroLength: false, quantifiable: false }
      }
      pos += 1
      return { ok: true, zeroLength: scoped.zeroLength, quantifiable: true }
    }
    const inner = parseAlternation(true)
    if (!inner.ok || pos >= expr.length || expr[pos] !== ')') {
      return { ok: false, zeroLength: false, quantifiable: false }
    }
    pos += 1
    return { ok: true, zeroLength: inner.zeroLength, quantifiable: true }
  }

  function parseAtom(): Re2AtomStep {
    const ch = expr[pos]!
    if (ch === '^' || ch === '$') {
      pos += 1
      return { ok: true, zeroLength: true, quantifiable: true }
    }
    if (ch === '.') {
      pos += 1
      return { ok: true, zeroLength: false, quantifiable: true }
    }
    if (ch === '(') return parseGroup()
    if (ch === '[') return parseCharClass()
    if (ch === '\\') {
      pos += 1
      if (pos >= expr.length) {
        return { ok: false, zeroLength: false, quantifiable: false }
      }
      const esc = expr[pos]!
      if (esc === 'Q') {
        pos += 1
        const endQuote = expr.indexOf('\\E', pos)
        if (endQuote === -1) {
          const hasText = pos < expr.length
          pos = expr.length
          return { ok: true, zeroLength: !hasText, quantifiable: true }
        }
        const hasText = endQuote > pos
        pos = endQuote + 2
        return { ok: true, zeroLength: !hasText, quantifiable: true }
      }
      if (esc === 'A' || esc === 'z' || esc === 'b' || esc === 'B') {
        pos += 1
        return { ok: true, zeroLength: true, quantifiable: true }
      }
      const step = parseCharOrClassEscape()
      if (!step.ok) {
        return { ok: false, zeroLength: false, quantifiable: false }
      }
      return { ok: true, zeroLength: false, quantifiable: true }
    }
    const cp = expr.codePointAt(pos)!
    pos += cp > 0xffff ? 2 : 1
    return { ok: true, zeroLength: false, quantifiable: true }
  }

  function hasTrailingQuantifier(): boolean {
    if (pos >= expr.length) return false
    const next = expr[pos]!
    if (next === '*' || next === '+' || next === '?') return true
    return matchRepeatQuantifier(expr, pos) !== null
  }

  function parseConcat(stopAtCloseParen: boolean): Re2BranchStep {
    let zeroLength = true
    while (pos < expr.length) {
      const ch = expr[pos]!
      if (ch === '|' || (stopAtCloseParen && ch === ')')) break
      if (
        ch === ')' ||
        ch === '*' ||
        ch === '+' ||
        ch === '?' ||
        matchRepeatQuantifier(expr, pos) !== null
      ) {
        return { ok: false, zeroLength: false }
      }
      const atom = parseAtom()
      if (!atom.ok) return { ok: false, zeroLength: false }
      let atomZero = atom.zeroLength
      if (pos < expr.length) {
        const q = expr[pos]!
        if (q === '*' || q === '?' || q === '+') {
          if (!atom.quantifiable) return { ok: false, zeroLength: false }
          pos += 1
          if (q === '*' || q === '?') atomZero = true
          if (pos < expr.length && expr[pos] === '?') pos += 1
          if (hasTrailingQuantifier()) return { ok: false, zeroLength: false }
        } else if (q === '{') {
          const rep = matchRepeatQuantifier(expr, pos)
          if (rep === 'invalid') return { ok: false, zeroLength: false }
          if (rep !== null) {
            if (!atom.quantifiable) return { ok: false, zeroLength: false }
            pos += rep.length
            if (rep.min === 0) atomZero = true
            if (pos < expr.length && expr[pos] === '?') pos += 1
            if (hasTrailingQuantifier()) return { ok: false, zeroLength: false }
          }
        }
      }
      if (!atomZero) zeroLength = false
    }
    return { ok: true, zeroLength }
  }

  function parseAlternation(stopAtCloseParen: boolean): Re2BranchStep {
    const first = parseConcat(stopAtCloseParen)
    if (!first.ok) return first
    let zeroLength = first.zeroLength
    while (pos < expr.length && expr[pos] === '|') {
      pos += 1
      const branch = parseConcat(stopAtCloseParen)
      if (!branch.ok) return branch
      if (branch.zeroLength) zeroLength = true
    }
    return { ok: true, zeroLength }
  }

  const parsed = parseAlternation(false)
  return parsed.ok && pos === expr.length && !parsed.zeroLength
}

function hasControlCharacter(value: string): boolean {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i)
    if (code < 0x20 || code === 0x7f) {
      return true
    }
  }
  return false
}

function isValidSavedPattern(entry: unknown): entry is string {
  if (!isStringValue(entry) || hasControlCharacter(entry)) {
    return false
  }
  const trimmed = entry.trim()
  if (
    !trimmed ||
    utf8PatternEncoder.encode(trimmed).length > MAX_SAVED_PATTERN_LENGTH
  ) {
    return false
  }
  return isValidGoRe2Pattern(trimmed)
}

function isUnknownArray(value: unknown): value is readonly unknown[] {
  return Array.isArray(value)
}

function deduplicateSavedPatterns(entries: readonly string[]): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const entry of entries) {
    const trimmed = entry.trim()
    if (!trimmed || seen.has(trimmed)) {
      continue
    }
    seen.add(trimmed)
    out.push(trimmed)
    if (out.length >= MAX_SAVED_PATTERNS) {
      break
    }
  }
  return out
}

function parseSavedSettingsFile(rawJson: string | null): SavedSettingsFile {
  if (!rawJson) {
    return {}
  }
  try {
    const parsed: unknown = JSON.parse(rawJson)
    if (!isPlainObject(parsed)) {
      return {}
    }
    const result: SavedSettingsFile = {}
    if ('host' in parsed && isValidSavedHost(parsed.host)) {
      result.host = parsed.host.trim()
    }
    if ('browserPort' in parsed && isValidPort(parsed.browserPort)) {
      result.browserPort = parsed.browserPort
    }
    if ('httpPort' in parsed && isValidPort(parsed.httpPort)) {
      result.httpPort = parsed.httpPort
    }
    if ('grpcPort' in parsed && isValidPort(parsed.grpcPort)) {
      result.grpcPort = parsed.grpcPort
    }
    if ('openBrowser' in parsed && isBooleanValue(parsed.openBrowser)) {
      result.openBrowser = parsed.openBrowser
    }
    if ('dbMaxSize' in parsed && isValidSavedDbMaxSize(parsed.dbMaxSize)) {
      result.dbMaxSize = parsed.dbMaxSize.trim()
    }
    if (
      'dbMaxMemory' in parsed &&
      isValidSavedDbMaxMemory(parsed.dbMaxMemory)
    ) {
      result.dbMaxMemory = parsed.dbMaxMemory.trim()
    }
    if (
      'selfTelemetryEndpoint' in parsed &&
      isValidSavedSelfTelemetryEndpoint(parsed.selfTelemetryEndpoint)
    ) {
      result.selfTelemetryEndpoint = parsed.selfTelemetryEndpoint.trim()
    }
    if (
      'blockedKeyPatterns' in parsed &&
      isUnknownArray(parsed.blockedKeyPatterns)
    ) {
      const keys = deduplicateSavedPatterns(
        parsed.blockedKeyPatterns.filter(isValidSavedPattern)
      )
      if (keys.length > 0) {
        result.blockedKeyPatterns = keys
      }
    }
    if ('blockedValues' in parsed && isUnknownArray(parsed.blockedValues)) {
      const values = deduplicateSavedPatterns(
        parsed.blockedValues.filter(isValidSavedPattern)
      )
      if (values.length > 0) {
        result.blockedValues = values
      }
    }
    return result
  } catch {
    return {}
  }
}

export function parseSavedStartupPorts(rawJson: string | null): StartupPorts {
  const saved = parseSavedSettingsFile(rawJson)
  return {
    browserPort: saved.browserPort ?? DEFAULT_STARTUP_PORTS.browserPort,
    httpPort: saved.httpPort ?? DEFAULT_STARTUP_PORTS.httpPort,
    grpcPort: saved.grpcPort ?? DEFAULT_STARTUP_PORTS.grpcPort,
  }
}

export function validateStartupPorts(ports: StartupPorts): string | null {
  if (!isValidPort(ports.browserPort)) {
    return 'Browser UI port must be a whole number between 1 and 65535.'
  }
  if (!isValidPort(ports.httpPort)) {
    return 'OTLP HTTP port must be a whole number between 1 and 65535.'
  }
  if (!isValidPort(ports.grpcPort)) {
    return 'OTLP gRPC port must be a whole number between 1 and 65535.'
  }
  if (
    ports.browserPort === ports.httpPort ||
    ports.browserPort === ports.grpcPort ||
    ports.httpPort === ports.grpcPort
  ) {
    return 'Browser UI, OTLP HTTP, and OTLP gRPC ports must all be different.'
  }
  return null
}

function isStrictPortNumber(value: number | undefined): value is number {
  return (
    value !== undefined &&
    Number.isInteger(value) &&
    value >= PORT_MIN &&
    value <= PORT_MAX
  )
}

export function parseStartupPortsPayload(
  value: StartupPortsInput | null | undefined
): StartupPorts {
  if (
    !value ||
    Array.isArray(value) ||
    Object.getPrototypeOf(value) !== Object.prototype
  ) {
    throw new Error('Startup port settings must be an object.')
  }
  if (!isStrictPortNumber(value.browserPort)) {
    throw new Error(
      'Browser UI port must be a whole number between 1 and 65535.'
    )
  }
  if (!isStrictPortNumber(value.httpPort)) {
    throw new Error(
      'OTLP HTTP port must be a whole number between 1 and 65535.'
    )
  }
  if (!isStrictPortNumber(value.grpcPort)) {
    throw new Error(
      'OTLP gRPC port must be a whole number between 1 and 65535.'
    )
  }
  const ports: StartupPorts = {
    browserPort: value.browserPort,
    httpPort: value.httpPort,
    grpcPort: value.grpcPort,
  }
  const validationError = validateStartupPorts(ports)
  if (validationError) {
    throw new Error(validationError)
  }
  return ports
}

export function mergeStartupPortsIntoSettingsJson(
  rawJson: string | null,
  ports: StartupPorts
): string {
  const validationError = validateStartupPorts(ports)
  if (validationError) {
    throw new Error(validationError)
  }
  const merged: SavedSettingsFile = {
    ...parseSavedSettingsFile(rawJson),
    browserPort: ports.browserPort,
    httpPort: ports.httpPort,
    grpcPort: ports.grpcPort,
  }
  return `${JSON.stringify(merged, null, 2)}\n`
}

export type RecoverySettingsAccess = {
  read: () => Promise<Uint8Array>
  write: (bytes: Uint8Array) => Promise<void>
  isAborted?: () => boolean
}

export async function saveStartupPortsSnapshot(
  access: RecoverySettingsAccess,
  ports: StartupPorts
): Promise<boolean> {
  let existingBytes: Uint8Array | null
  try {
    existingBytes = await access.read()
  } catch (err) {
    if (err instanceof Error && 'code' in err && err.code === 'ENOENT') {
      existingBytes = null
    } else {
      throw err
    }
  }
  if (access.isAborted?.()) {
    return false
  }
  const existingText =
    existingBytes === null ? null : new TextDecoder().decode(existingBytes)
  const mergedJson = mergeStartupPortsIntoSettingsJson(existingText, ports)
  await access.write(utf8PatternEncoder.encode(mergedJson))
  return !access.isAborted?.()
}

export function hasPortCliFlag(args: ReadonlyArray<string>): boolean {
  for (const arg of args) {
    if (
      arg === '--browser-port' ||
      arg.startsWith('--browser-port=') ||
      arg === '--http' ||
      arg.startsWith('--http=') ||
      arg === '--grpc' ||
      arg.startsWith('--grpc=')
    ) {
      return true
    }
  }
  return false
}

export function isAuthorizedRecoverySender(
  options: RecoverySenderOptions
): boolean {
  if (
    !options.hasWindow ||
    !options.sameWebContents ||
    !options.sameMainFrame
  ) {
    return false
  }
  try {
    const parsed = new URL(options.frameUrl)
    return (
      parsed.protocol === 'otel-recovery:' &&
      parsed.hostname === 'app' &&
      parsed.port === '' &&
      parsed.username === '' &&
      parsed.password === '' &&
      parsed.pathname === '/recovery.html'
    )
  } catch {
    return false
  }
}
