import { readFileSync } from 'node:fs'
import path from 'node:path'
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
      '[a-\\d]',
      '[a-\\p{Han}]',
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

  it('rejects nested repeat products above 1000 while allowing products up to 1000', () => {
    for (const valid of [
      '(a{100}){10}',
      '(a{1,}){1000}',
      '(a{0,10}){100}b',
      '(a{100}b{100}){10}',
      '((a{500})){0}b',
    ]) {
      expect(validateGoRe2Pattern(valid), valid).toEqual({ ok: true })
    }

    for (const invalid of [
      '(a{100}){11}',
      '(a{32}){32}',
      '(a{2,}){501}',
      '(a{0,500}){3}b',
      '(a{100}b{100}){11}',
      '((a{100})+){11}',
      '((a{0,}){500}){3}b',
    ]) {
      expect(validateGoRe2Pattern(invalid), invalid).toEqual({
        ok: false,
        kind: 'syntax',
      })
    }
  })

  it('restricts literal backslash escapes to ASCII non-alphanumeric characters', () => {
    expect(validateGoRe2Pattern('\\_')).toEqual({ ok: true })

    for (const invalid of ['\\é', '\\π', '\\😀', '[\\é]']) {
      expect(validateGoRe2Pattern(invalid).ok, invalid).toBe(false)
    }
  })

  it('restricts single-letter \\pX and \\PX folding to ASCII letters', () => {
    expect(validateGoRe2Pattern('\\pl')).toEqual({ ok: true })
    expect(validateGoRe2Pattern('\\pſ').ok).toBe(false)
    expect(validateGoRe2Pattern('\\Pſ').ok).toBe(false)
  })

  it('rejects quantifiers directly after empty \\Q\\E', () => {
    for (const invalid of ['\\Q\\E+a', '\\Q\\E*a', '\\Q\\E?a', '\\Q\\E{2}a']) {
      expect(validateGoRe2Pattern(invalid), invalid).toEqual({
        ok: false,
        kind: 'syntax',
      })
    }
  })

  it('parses leading-zero repeat bounds as literal braces matching Go', () => {
    for (const valid of [
      '{01}a',
      'a{00}',
      'a*{01}',
      '(?:a){0,02}',
      'a{01,2}',
    ]) {
      expect(validateGoRe2Pattern(valid), valid).toEqual({ ok: true })
    }
  })

  it('accepts class escapes before a hyphen inside character classes while rejecting range endpoints that are classes', () => {
    for (const valid of [
      '[\\d-a]',
      '[\\w-_]',
      '[\\p{L}-_]',
      '[\\p{Han}-z]',
      '[\\d-a-z]',
    ]) {
      expect(validateGoRe2Pattern(valid), valid).toEqual({ ok: true })
    }

    for (const invalid of ['[a-\\d]', '[a-\\w]', '[a-\\p{L}]', '[\\d-z-a]']) {
      expect(validateGoRe2Pattern(invalid).ok, invalid).toBe(false)
    }
  })

  it('only marks \\Q...\\E with trailing optional quantifiers as empty-match when at most 1 code point is quoted', () => {
    for (const valid of [
      '\\Qab\\E?',
      '\\Qab\\E*',
      '\\Qab\\E{0,}',
      '\\Q😀a\\E?',
    ]) {
      expect(validateGoRe2Pattern(valid), valid).toEqual({ ok: true })
    }

    for (const empty of ['\\Qa\\E?', '\\Q😀\\E?', '\\Q\\E', '(\\Qab\\E)?']) {
      expect(validateGoRe2Pattern(empty), empty).toEqual({
        ok: false,
        kind: 'empty-match',
      })
    }
  })

  it('stays identical to desktop/src/re2-pattern.ts', () => {
    const frontendFile = path.resolve(import.meta.dirname, 're2-pattern.ts')
    const desktopFile = path.resolve(
      import.meta.dirname,
      '../../../../../../../desktop/src/re2-pattern.ts'
    )
    expect(readFileSync(frontendFile, 'utf8').replace(/\r\n/g, '\n')).toBe(
      readFileSync(desktopFile, 'utf8').replace(/\r\n/g, '\n')
    )
  })
})
