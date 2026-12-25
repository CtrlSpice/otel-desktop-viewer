import { describe, expect, it } from 'vitest'
import {
  getTimezoneAbbreviationEntries,
  getTimezoneAbbreviations,
} from './timezone-abbreviations'

describe('getTimezoneAbbreviations', () => {
  it('returns modern and historical abbreviations for named zones', () => {
    const la = getTimezoneAbbreviations('America/Los_Angeles') ?? ''
    expect(la.split(' ')).toContain('PST')
    expect(la.split(' ')).toContain('PDT')
    expect(la.split(' ')).toContain('PWT')

    const ny = getTimezoneAbbreviations('America/New_York') ?? ''
    expect(ny.split(' ')).toContain('EST')
    expect(ny.split(' ')).toContain('EDT')
  })

  it('includes shared abbreviations for ambiguous zones', () => {
    const chicago = getTimezoneAbbreviations('America/Chicago') ?? ''
    const shanghai = getTimezoneAbbreviations('Asia/Shanghai') ?? ''
    expect(chicago.split(' ')).toContain('CST')
    expect(shanghai.split(' ')).toContain('CST')
  })

  it('keeps matching abbreviations for renamed and aliased IANA zones', () => {
    const kolkata = getTimezoneAbbreviations('Asia/Kolkata')
    expect(kolkata?.split(' ')).toContain('IST')
    expect(getTimezoneAbbreviations('Asia/Calcutta')).toBe(kolkata)

    const kyiv = getTimezoneAbbreviations('Europe/Kyiv')
    expect(kyiv?.split(' ')).toContain('EET')
    expect(getTimezoneAbbreviations('Europe/Kiev')).toBe(kyiv)

    expect(getTimezoneAbbreviations('UTC')).toBe('UTC')
    expect(getTimezoneAbbreviations('Etc/UTC')).toBe('UTC')
  })

  it('returns undefined for offset-only, unknown, and prototype-property keys', () => {
    expect(getTimezoneAbbreviations('America/Sao_Paulo')).toBeUndefined()
    expect(getTimezoneAbbreviations('Asia/Dubai')).toBeUndefined()
    expect(getTimezoneAbbreviations('No/Such_Zone')).toBeUndefined()
    expect(getTimezoneAbbreviations('toString')).toBeUndefined()
    expect(getTimezoneAbbreviations('__proto__')).toBeUndefined()
  })

  it('stores only unique non-offset named abbreviations for every zone', () => {
    const entries = [...getTimezoneAbbreviationEntries()]
    expect(entries.length).toBeGreaterThan(0)
    let prevKey: string | undefined
    for (const [key, value] of entries) {
      if (prevKey !== undefined) {
        expect(prevKey < key).toBe(true)
      }
      prevKey = key
      expect(value.length).toBeGreaterThan(0)
      const tokens = value.split(' ')
      expect(new Set(tokens).size).toBe(tokens.length)
      for (const token of tokens) {
        expect(token.length).toBeGreaterThan(0)
        expect(token).not.toBe('LMT')
        expect(token).not.toMatch(/^[+-]\d/)
      }
    }
  })
})
