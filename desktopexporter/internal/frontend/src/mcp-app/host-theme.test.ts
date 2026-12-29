// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { resolveHostThemeMode, syncHostStyleVariables } from './host-theme'

describe('resolveHostThemeMode', () => {
  it('prefers explicit host theme metadata', () => {
    expect(
      resolveHostThemeMode('dark', { '--color-background-primary': '#ffffff' })
    ).toBe('dark')
    expect(
      resolveHostThemeMode('light', { '--color-background-primary': '#000000' })
    ).toBe('light')
  })

  it('infers scheme from opaque hex and rgb background variables', () => {
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': '#fff',
      })
    ).toBe('light')
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': '#f4f4f6',
      })
    ).toBe('light')
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': '#181a1f',
      })
    ).toBe('dark')
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': '#0008',
      })
    ).toBe('dark')
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': '#ffffffcc',
      })
    ).toBe('light')
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': 'rgb(245, 245, 245)',
      })
    ).toBe('light')
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': 'rgba(20, 22, 26, 0.9)',
      })
    ).toBe('dark')
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': 'rgb(255 255 255 / 80%)',
      })
    ).toBe('light')
  })

  it('classifies backgrounds around the WCAG contrast-ratio luminance midpoint', () => {
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': '#9ca3af',
      })
    ).toBe('light')
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': '#b8b8b8',
      })
    ).toBe('light')
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': '#374151',
      })
    ).toBe('dark')
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': '#141926',
      })
    ).toBe('dark')
  })

  it('returns null for transparent, invalid, or missing values', () => {
    expect(resolveHostThemeMode(undefined, undefined)).toBeNull()
    expect(resolveHostThemeMode('system', {})).toBeNull()
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': 'transparent',
      })
    ).toBeNull()
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': 'rgba(255, 255, 255, 0.2)',
      })
    ).toBeNull()
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': '#11111140',
      })
    ).toBeNull()
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': 'oklch(0.9 0 0)',
      })
    ).toBeNull()
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': 'rgb(100px%, 0%, 0%)',
      })
    ).toBeNull()
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': 'rgb(255 255 255 / 80foo%)',
      })
    ).toBeNull()
    expect(
      resolveHostThemeMode(undefined, {
        '--color-background-primary': 'rgba(255, 255, 255, 50bar%)',
      })
    ).toBeNull()
  })
})

describe('syncHostStyleVariables', () => {
  it('applies defined entries and removes stale tracked keys', () => {
    const el = document.createElement('div')
    const tracked = new Set<string>()

    syncHostStyleVariables(
      el,
      tracked,
      {
        '--color-background-primary': '#181a1f',
        '--color-text-primary': '#e6e8ec',
        '--ignored': undefined,
      },
      false
    )
    expect(el.style.getPropertyValue('--color-background-primary')).toBe(
      '#181a1f'
    )
    expect(el.style.getPropertyValue('--color-text-primary')).toBe('#e6e8ec')
    expect(el.style.getPropertyValue('--ignored')).toBe('')
    expect([...tracked]).toEqual([
      '--color-background-primary',
      '--color-text-primary',
    ])

    syncHostStyleVariables(
      el,
      tracked,
      {
        '--color-background-primary': '#ffffff',
      },
      false
    )
    expect(el.style.getPropertyValue('--color-background-primary')).toBe(
      '#ffffff'
    )
    expect(el.style.getPropertyValue('--color-text-primary')).toBe('')
    expect([...tracked]).toEqual(['--color-background-primary'])
  })

  it('clears all tracked variables only when resetExisting is true and nextVariables is omitted', () => {
    const el = document.createElement('div')
    const tracked = new Set<string>()

    syncHostStyleVariables(
      el,
      tracked,
      { '--color-background-primary': '#111111' },
      false
    )
    syncHostStyleVariables(el, tracked, undefined, false)
    expect(el.style.getPropertyValue('--color-background-primary')).toBe(
      '#111111'
    )

    syncHostStyleVariables(el, tracked, undefined, true)
    expect(el.style.getPropertyValue('--color-background-primary')).toBe('')
    expect(tracked.size).toBe(0)
  })
})
