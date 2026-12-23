import { describe, expect, it } from 'vitest'
import { getTimezoneAbbreviations } from './timezone-abbreviations'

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

  it('returns undefined for unknown and prototype-property keys', () => {
    expect(getTimezoneAbbreviations('No/Such_Zone')).toBeUndefined()
    expect(getTimezoneAbbreviations('toString')).toBeUndefined()
    expect(getTimezoneAbbreviations('__proto__')).toBeUndefined()
  })
})
