import { describe, expect, it } from 'vitest'
import { validateGoRe2Pattern } from './re2-pattern'

describe('validateGoRe2Pattern', () => {
  it('accepts Go RE2 Unicode categories, scripts, and canonical aliases', () => {
    for (const pattern of [
      '\\p{Han}',
      '\\P{Han}',
      '\\p{^Han}',
      '\\p{han}',
      '\\p{Latin}',
      '\\p{Hiragana}',
      '\\p{Old_Italic}',
      '\\p{Old-Italic}',
      '\\p{Old Italic}',
      '\\p{Common}',
      '\\p{Inherited}',
      '\\p{Any}',
      '\\p{ASCII}',
      '\\p{Assigned}',
      '\\p{LC}',
      '\\p{Decimal_Number}',
      '\\p{cntrl}',
      '\\p{digit}',
      '\\p{punct}',
      '\\pL',
      '\\pl',
      '[\\p{Han}]',
    ]) {
      expect(validateGoRe2Pattern(pattern), pattern).toEqual({ ok: true })
    }
  })

  it('rejects JS-only or malformed Unicode properties', () => {
    for (const pattern of [
      '\\p{Emoji}',
      '\\p{White_Space}',
      '\\p{ASCII_Hex_Digit}',
      '\\p{Script=Han}',
      '\\p{Hani}',
      '\\p{Unknown}',
      '\\p{}',
      '\\p{^}',
      '[\\p{Han}-z]',
    ]) {
      expect(validateGoRe2Pattern(pattern).ok, pattern).toBe(false)
    }
  })

  it('accepts Go RE2 octal escapes and rejects single-digit backreferences', () => {
    for (const valid of [
      '\\0',
      '\\01',
      '\\077',
      '\\10',
      '\\77',
      '\\100',
      '\\377',
      '[\\10]',
      '[\\10-\\20]',
    ]) {
      expect(validateGoRe2Pattern(valid), valid).toEqual({ ok: true })
    }

    for (const invalid of ['\\1', '\\7', '\\8', '\\9', '\\18', '[\\1]']) {
      expect(validateGoRe2Pattern(invalid).ok, invalid).toBe(false)
    }
  })
})
