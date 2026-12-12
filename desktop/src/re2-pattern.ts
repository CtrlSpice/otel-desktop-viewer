export type Re2ValidationFailure =
  | { kind: 'lookaround' }
  | { kind: 'escape'; escapeChar: string }
  | { kind: 'syntax' }
  | { kind: 'empty-match' }

export type Re2ValidationResult =
  { ok: true } | ({ ok: false } & Re2ValidationFailure)

type ParseStep =
  | {
      ok: true
      zeroLength: boolean
      quantifiable: boolean
      canZeroOnOptional: boolean
      maxRepeat: number
    }
  | ({ ok: false } & Exclude<Re2ValidationFailure, { kind: 'empty-match' }>)

type CharEscapeStep =
  | { ok: true; isClass: boolean; codePoint: number }
  | { ok: false; kind: 'escape'; escapeChar: string }

const POSIX_CLASSES = new Set([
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

const SINGLE_LETTER_UNICODE_CATEGORIES = new Set([
  'C',
  'L',
  'M',
  'N',
  'P',
  'S',
  'Z',
])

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

function hasMoreThanOneCodePoint(text: string): boolean {
  if (text.length === 0) return false
  const firstCodePoint = text.codePointAt(0)!
  return (firstCodePoint > 0xffff ? 2 : 1) < text.length
}

function matchRepeatToken(
  expr: string,
  pos: number
): { length: number; min: number; max: number | null } | 'invalid' | null {
  if (expr[pos] !== '{') return null
  const slice = expr.slice(pos)
  const match = /^\{(0|[1-9]\d*)(?:,((?:0|[1-9]\d*)?))?\}/.exec(slice)
  if (!match) return null
  const minStr = match[1]!
  const maxStr = match[2]
  const min = Number(minStr)
  if (!Number.isInteger(min) || min > 1000) return 'invalid'
  if (maxStr === undefined) {
    return { length: match[0].length, min, max: min }
  }
  if (maxStr === '') {
    return { length: match[0].length, min, max: null }
  }
  const max = Number(maxStr)
  if (!Number.isInteger(max) || max > 1000 || max < min) return 'invalid'
  return { length: match[0].length, min, max }
}

/**
 * Validates a trimmed single-line regular expression against Go's RE2
 * (`regexp/syntax.Perl`) grammar and rejects expressions that can match an
 * empty string (including zero-width assertions such as `\b` or `^`).
 */
export function validateGoRe2Pattern(expr: string): Re2ValidationResult {
  let pos = 0

  function parseCharOrClassEscape(): CharEscapeStep {
    if (pos >= expr.length) {
      return { ok: false, kind: 'escape', escapeChar: '' }
    }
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
        while (pos < expr.length && isHexDigit(expr[pos]!)) {
          pos += 1
        }
        if (pos === start || pos >= expr.length || expr[pos] !== '}') {
          return { ok: false, kind: 'escape', escapeChar: 'x' }
        }
        const codePoint = Number.parseInt(expr.slice(start, pos), 16)
        pos += 1
        if (!Number.isFinite(codePoint) || codePoint > 0x10ffff) {
          return { ok: false, kind: 'escape', escapeChar: 'x' }
        }
        return { ok: true, isClass: false, codePoint }
      }
      if (
        pos + 1 >= expr.length ||
        !isHexDigit(expr[pos]!) ||
        !isHexDigit(expr[pos + 1]!)
      ) {
        return { ok: false, kind: 'escape', escapeChar: 'x' }
      }
      const codePoint = Number.parseInt(expr.slice(pos, pos + 2), 16)
      pos += 2
      return { ok: true, isClass: false, codePoint }
    }

    if (esc === 'p' || esc === 'P') {
      pos += 1
      if (pos >= expr.length) {
        return { ok: false, kind: 'escape', escapeChar: esc }
      }
      if (expr[pos] === '{') {
        pos += 1
        if (pos < expr.length && expr[pos] === '^') {
          pos += 1
        }
        const start = pos
        while (pos < expr.length && expr[pos] !== '}') {
          pos += 1
        }
        const propName = expr.slice(start, pos)
        if (
          !propName ||
          pos >= expr.length ||
          expr[pos] !== '}' ||
          !isValidGoUnicodeProperty(propName)
        ) {
          return { ok: false, kind: 'escape', escapeChar: esc }
        }
        pos += 1
        return { ok: true, isClass: true, codePoint: -1 }
      }
      const cat = expr[pos]!
      const folded = cat >= 'a' && cat <= 'z' ? cat.toUpperCase() : cat
      if (!SINGLE_LETTER_UNICODE_CATEGORIES.has(folded)) {
        return { ok: false, kind: 'escape', escapeChar: esc }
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
        return { ok: false, kind: 'escape', escapeChar: digits }
      }
      const codePoint = Number.parseInt(digits, 8)
      if (codePoint > 0x10ffff) {
        return { ok: false, kind: 'escape', escapeChar: digits }
      }
      return { ok: true, isClass: false, codePoint }
    }

    const cp = expr.codePointAt(pos)!
    if (cp < 0x80 && !isAsciiAlnum(esc)) {
      pos += 1
      return { ok: true, isClass: false, codePoint: cp }
    }

    return {
      ok: false,
      kind: 'escape',
      escapeChar: String.fromCodePoint(cp),
    }
  }

  function parseCharClass(): ParseStep {
    pos += 1 // '['
    if (pos < expr.length && expr[pos] === '^') {
      pos += 1
    }
    let first = true
    while (pos < expr.length) {
      if (!first && expr[pos] === ']') {
        pos += 1
        return {
          ok: true,
          zeroLength: false,
          quantifiable: true,
          canZeroOnOptional: true,
          maxRepeat: 1,
        }
      }
      first = false

      if (expr.startsWith('[:', pos)) {
        const closeIdx = expr.indexOf(':]', pos + 2)
        if (closeIdx !== -1) {
          let name = expr.slice(pos + 2, closeIdx)
          if (name.startsWith('^')) name = name.slice(1)
          if (!POSIX_CLASSES.has(name)) {
            return { ok: false, kind: 'syntax' }
          }
          pos = closeIdx + 2
          continue
        }
      }

      let loCodePoint = 0
      if (expr[pos] === '\\') {
        pos += 1
        const escStep = parseCharOrClassEscape()
        if (!escStep.ok) return escStep
        if (escStep.isClass) {
          continue
        }
        loCodePoint = escStep.codePoint
      } else {
        loCodePoint = expr.codePointAt(pos)!
        pos += loCodePoint > 0xffff ? 2 : 1
      }

      if (pos + 1 < expr.length && expr[pos] === '-' && expr[pos + 1] !== ']') {
        if (expr.startsWith('[:', pos + 1)) {
          return { ok: false, kind: 'syntax' }
        }
        pos += 1 // '-'
        let hiIsClass = false
        let hiCodePoint = 0
        if (expr[pos] === '\\') {
          pos += 1
          const hiEsc = parseCharOrClassEscape()
          if (!hiEsc.ok) return hiEsc
          hiIsClass = hiEsc.isClass
          hiCodePoint = hiEsc.codePoint
        } else {
          hiCodePoint = expr.codePointAt(pos)!
          pos += hiCodePoint > 0xffff ? 2 : 1
        }
        if (hiIsClass || hiCodePoint < loCodePoint) {
          return { ok: false, kind: 'syntax' }
        }
      }
    }
    return { ok: false, kind: 'syntax' }
  }

  function parseGroup(): ParseStep {
    pos += 1 // '('
    if (pos >= expr.length) {
      return { ok: false, kind: 'syntax' }
    }
    if (expr[pos] === '?') {
      pos += 1
      if (pos >= expr.length) {
        return { ok: false, kind: 'syntax' }
      }
      if (
        expr[pos] === '=' ||
        expr[pos] === '!' ||
        expr.startsWith('<=', pos) ||
        expr.startsWith('<!', pos)
      ) {
        return { ok: false, kind: 'lookaround' }
      }
      if (expr.startsWith('P<', pos) || expr[pos] === '<') {
        pos += expr[pos] === 'P' ? 2 : 1
        const closeAngle = expr.indexOf('>', pos)
        if (closeAngle <= pos) {
          return { ok: false, kind: 'syntax' }
        }
        const groupName = expr.slice(pos, closeAngle)
        if (!/^[A-Za-z0-9_]+$/.test(groupName)) {
          return { ok: false, kind: 'syntax' }
        }
        pos = closeAngle + 1
        const inner = parseAlternation(true)
        if (!inner.ok) return inner
        if (pos >= expr.length || expr[pos] !== ')') {
          return { ok: false, kind: 'syntax' }
        }
        pos += 1
        return {
          ok: true,
          zeroLength: inner.zeroLength,
          quantifiable: true,
          canZeroOnOptional: true,
          maxRepeat: inner.maxRepeat,
        }
      }

      let seenMinus = false
      let flagsBeforeMinus = 0
      let flagsAfterMinus = 0
      while (pos < expr.length && expr[pos] !== ':' && expr[pos] !== ')') {
        const flagChar = expr[pos]!
        if (flagChar === '-') {
          if (seenMinus) return { ok: false, kind: 'syntax' }
          seenMinus = true
        } else if (
          flagChar === 'i' ||
          flagChar === 'm' ||
          flagChar === 's' ||
          flagChar === 'U'
        ) {
          if (seenMinus) {
            flagsAfterMinus += 1
          } else {
            flagsBeforeMinus += 1
          }
        } else {
          return { ok: false, kind: 'syntax' }
        }
        pos += 1
      }
      if (pos >= expr.length) {
        return { ok: false, kind: 'syntax' }
      }
      if (seenMinus && flagsAfterMinus === 0) {
        return { ok: false, kind: 'syntax' }
      }
      if (expr[pos] === ')') {
        if (flagsBeforeMinus === 0 && flagsAfterMinus === 0) {
          return { ok: false, kind: 'syntax' }
        }
        pos += 1
        return {
          ok: true,
          zeroLength: true,
          quantifiable: false,
          canZeroOnOptional: false,
          maxRepeat: 1,
        }
      }
      // expr[pos] === ':'
      pos += 1
      const scoped = parseAlternation(true)
      if (!scoped.ok) return scoped
      if (pos >= expr.length || expr[pos] !== ')') {
        return { ok: false, kind: 'syntax' }
      }
      pos += 1
      return {
        ok: true,
        zeroLength: scoped.zeroLength,
        quantifiable: true,
        canZeroOnOptional: true,
        maxRepeat: scoped.maxRepeat,
      }
    }

    const inner = parseAlternation(true)
    if (!inner.ok) return inner
    if (pos >= expr.length || expr[pos] !== ')') {
      return { ok: false, kind: 'syntax' }
    }
    pos += 1
    return {
      ok: true,
      zeroLength: inner.zeroLength,
      quantifiable: true,
      canZeroOnOptional: true,
      maxRepeat: inner.maxRepeat,
    }
  }

  function parseAtom(): ParseStep {
    const ch = expr[pos]!
    if (ch === '^' || ch === '$') {
      pos += 1
      return {
        ok: true,
        zeroLength: true,
        quantifiable: true,
        canZeroOnOptional: true,
        maxRepeat: 1,
      }
    }
    if (ch === '.') {
      pos += 1
      return {
        ok: true,
        zeroLength: false,
        quantifiable: true,
        canZeroOnOptional: true,
        maxRepeat: 1,
      }
    }
    if (ch === '(') {
      return parseGroup()
    }
    if (ch === '[') {
      return parseCharClass()
    }
    if (ch === '\\') {
      pos += 1
      if (pos >= expr.length) {
        return { ok: false, kind: 'escape', escapeChar: '' }
      }
      const esc = expr[pos]!
      if (esc === 'Q') {
        pos += 1
        const endQuote = expr.indexOf('\\E', pos)
        const quoteText =
          endQuote === -1 ? expr.slice(pos) : expr.slice(pos, endQuote)
        pos = endQuote === -1 ? expr.length : endQuote + 2
        if (quoteText.length === 0) {
          return {
            ok: true,
            zeroLength: true,
            quantifiable: false,
            canZeroOnOptional: false,
            maxRepeat: 1,
          }
        }
        return {
          ok: true,
          zeroLength: false,
          quantifiable: true,
          canZeroOnOptional: !hasMoreThanOneCodePoint(quoteText),
          maxRepeat: 1,
        }
      }
      if (esc === 'A' || esc === 'z' || esc === 'b' || esc === 'B') {
        pos += 1
        return {
          ok: true,
          zeroLength: true,
          quantifiable: true,
          canZeroOnOptional: true,
          maxRepeat: 1,
        }
      }
      const step = parseCharOrClassEscape()
      if (!step.ok) return step
      return {
        ok: true,
        zeroLength: false,
        quantifiable: true,
        canZeroOnOptional: true,
        maxRepeat: 1,
      }
    }

    const cp = expr.codePointAt(pos)!
    pos += cp > 0xffff ? 2 : 1
    return {
      ok: true,
      zeroLength: false,
      quantifiable: true,
      canZeroOnOptional: true,
      maxRepeat: 1,
    }
  }

  function hasTrailingQuantifierToken(): boolean {
    if (pos >= expr.length) return false
    const next = expr[pos]!
    if (next === '*' || next === '+' || next === '?') return true
    return matchRepeatToken(expr, pos) !== null
  }

  function parseConcat(stopAtCloseParen: boolean): ParseStep {
    let zeroLength = true
    let maxRepeat = 1
    while (pos < expr.length) {
      const ch = expr[pos]!
      if (ch === '|' || (stopAtCloseParen && ch === ')')) {
        break
      }
      if (ch === ')' || ch === '*' || ch === '+' || ch === '?') {
        return { ok: false, kind: 'syntax' }
      }
      if (matchRepeatToken(expr, pos) !== null) {
        return { ok: false, kind: 'syntax' }
      }

      const atom = parseAtom()
      if (!atom.ok) return atom
      let atomZero = atom.zeroLength
      let atomRepeat = atom.maxRepeat

      if (pos < expr.length) {
        const q = expr[pos]!
        if (q === '*' || q === '?' || q === '+') {
          if (!atom.quantifiable) {
            return { ok: false, kind: 'syntax' }
          }
          pos += 1
          if ((q === '*' || q === '?') && atom.canZeroOnOptional) {
            atomZero = true
          }
          if (pos < expr.length && expr[pos] === '?') {
            pos += 1
          }
          if (hasTrailingQuantifierToken()) {
            return { ok: false, kind: 'syntax' }
          }
        } else if (q === '{') {
          const repeat = matchRepeatToken(expr, pos)
          if (repeat === 'invalid') {
            return { ok: false, kind: 'syntax' }
          }
          if (repeat !== null) {
            if (!atom.quantifiable) {
              return { ok: false, kind: 'syntax' }
            }
            const limitFactor = repeat.max === null ? repeat.min : repeat.max
            if (limitFactor === 0) {
              atomRepeat = 1
            } else {
              if (limitFactor * atom.maxRepeat > 1000) {
                return { ok: false, kind: 'syntax' }
              }
              atomRepeat = limitFactor * atom.maxRepeat
            }
            pos += repeat.length
            if (repeat.min === 0 && atom.canZeroOnOptional) {
              atomZero = true
            }
            if (pos < expr.length && expr[pos] === '?') {
              pos += 1
            }
            if (hasTrailingQuantifierToken()) {
              return { ok: false, kind: 'syntax' }
            }
          }
        }
      }

      if (!atomZero) {
        zeroLength = false
      }
      if (atomRepeat > maxRepeat) {
        maxRepeat = atomRepeat
      }
    }
    return {
      ok: true,
      zeroLength,
      quantifiable: true,
      canZeroOnOptional: true,
      maxRepeat,
    }
  }

  function parseAlternation(stopAtCloseParen: boolean): ParseStep {
    const first = parseConcat(stopAtCloseParen)
    if (!first.ok) return first
    let zeroLength = first.zeroLength
    let maxRepeat = first.maxRepeat

    while (pos < expr.length && expr[pos] === '|') {
      pos += 1
      const branch = parseConcat(stopAtCloseParen)
      if (!branch.ok) return branch
      if (branch.zeroLength) {
        zeroLength = true
      }
      if (branch.maxRepeat > maxRepeat) {
        maxRepeat = branch.maxRepeat
      }
    }
    return {
      ok: true,
      zeroLength,
      quantifiable: true,
      canZeroOnOptional: true,
      maxRepeat,
    }
  }

  const parsed = parseAlternation(false)
  if (!parsed.ok) {
    return parsed
  }
  if (pos !== expr.length) {
    return { ok: false, kind: 'syntax' }
  }
  if (parsed.zeroLength) {
    return { ok: false, kind: 'empty-match' }
  }
  return { ok: true }
}
