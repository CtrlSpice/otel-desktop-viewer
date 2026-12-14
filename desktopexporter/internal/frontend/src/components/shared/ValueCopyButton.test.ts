// @vitest-environment jsdom
import { existsSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import ValueCopyButton from './ValueCopyButton.svelte'
import { copyText } from '@/utils/clipboard'

vi.mock('@/utils/clipboard', () => ({ copyText: vi.fn() }))

beforeEach(() => {
  vi.mocked(copyText).mockReset().mockResolvedValue()
})

describe('ValueCopyButton', () => {
  it('still copies an immediate value without changing its text', async () => {
    render(ValueCopyButton, { text: '{"value":-0.0}', label: 'value' })
    await userEvent.click(screen.getByRole('button', { name: 'Copy value' }))
    expect(copyText).toHaveBeenCalledWith('{"value":-0.0}')
    expect(screen.getByRole('status')).toHaveTextContent('Copied value.')
  })

  it('loads only on activation and ignores repeated activation while pending', async () => {
    let finish!: (text: string) => void
    const loadText = vi.fn(
      () =>
        new Promise<string>(resolve => {
          finish = resolve
        })
    )
    render(ValueCopyButton, { loadText, label: 'metric' })
    expect(loadText).not.toHaveBeenCalled()
    const button = screen.getByRole('button', { name: 'Copy metric' })
    await userEvent.click(button)
    await userEvent.click(button)
    expect(loadText).toHaveBeenCalledTimes(1)
    expect(button).toHaveAttribute('aria-busy', 'true')
    expect(copyText).not.toHaveBeenCalled()
    finish('{"value":-0.0,"count":18446744073709551615}\n')
    await waitFor(() =>
      expect(copyText).toHaveBeenCalledWith(
        '{"value":-0.0,"count":18446744073709551615}\n'
      )
    )
    expect(button).toHaveAttribute('aria-busy', 'false')
    expect(screen.getByRole('status')).toHaveTextContent('Copied metric.')
  })

  it('reports load errors without copying and permits retry', async () => {
    const loadText = vi
      .fn()
      .mockRejectedValueOnce(new Error('not found'))
      .mockResolvedValueOnce('{}')
    render(ValueCopyButton, { loadText, label: 'metric' })
    const button = screen.getByRole('button', { name: 'Copy metric' })
    await userEvent.click(button)
    expect(copyText).not.toHaveBeenCalled()
    expect(screen.getByRole('status')).toHaveTextContent(
      'Could not copy metric.'
    )
    await userEvent.click(button)
    expect(copyText).toHaveBeenCalledWith('{}')
    expect(screen.getByRole('status')).toHaveTextContent('Copied metric.')
  })

  it('aborts a stale load when the selected source changes', async () => {
    let finish!: (text: string) => void
    const loadText = vi.fn(
      (_signal: AbortSignal) =>
        new Promise<string>(resolve => {
          finish = resolve
        })
    )
    const view = render(ValueCopyButton, { loadText, label: 'metric' })
    await userEvent.click(screen.getByRole('button', { name: 'Copy metric' }))
    const signal = loadText.mock.calls[0]![0]
    const nextLoad = vi.fn().mockResolvedValue('new metric')
    await view.rerender({ loadText: nextLoad, label: 'metric' })
    expect(signal.aborted).toBe(true)
    finish('old metric')
    await userEvent.click(screen.getByRole('button', { name: 'Copy metric' }))
    expect(copyText).toHaveBeenCalledExactlyOnceWith('new metric')
  })

  it('aborts an outstanding load on unmount', async () => {
    let finish!: (text: string) => void
    const loadText = vi.fn(
      (_signal: AbortSignal) =>
        new Promise<string>(resolve => {
          finish = resolve
        })
    )
    const view = render(ValueCopyButton, { loadText, label: 'metric' })
    await userEvent.click(screen.getByRole('button', { name: 'Copy metric' }))
    const signal = loadText.mock.calls[0]![0]
    view.unmount()
    expect(signal.aborted).toBe(true)
    finish('stale metric')
    await Promise.resolve()
    expect(copyText).not.toHaveBeenCalled()
  })

  it('scopes detail-property contextual reveal strictly to the direct header without revealing nested sub-cards', () => {
    const outerCard = document.createElement('div')
    outerCard.className = 'detail-property__card'

    const outerHeader = document.createElement('div')
    outerHeader.className = 'detail-property__header'
    outerCard.append(outerHeader)

    const outerBody = document.createElement('div')
    outerBody.className = 'detail-property__body'
    outerCard.append(outerBody)

    const nestedSubCard = document.createElement('div')
    nestedSubCard.className = 'compare-step-tinted-card'
    const nestedHeader = document.createElement('div')
    nestedHeader.className = 'compare-step-tinted-card__header'
    const nestedInput = document.createElement('button')
    nestedInput.type = 'button'
    nestedHeader.append(nestedInput)
    nestedSubCard.append(nestedHeader)
    outerBody.append(nestedSubCard)

    document.body.append(outerCard)

    const outerView = render(ValueCopyButton, {
      target: outerHeader,
      props: { text: 'outer', label: 'outer', contextual: true },
    })
    const innerView = render(ValueCopyButton, {
      target: nestedHeader,
      props: { text: 'inner', label: 'inner', contextual: true },
    })

    const outerCopy = screen.getByRole('button', { name: 'Copy outer' })
    const innerCopy = screen.getByRole('button', { name: 'Copy inner' })

    const localPath = resolve(
      process.cwd(),
      'src/components/shared/ValueCopyButton.svelte'
    )
    const fallbackPath = resolve(
      process.cwd(),
      'desktopexporter/internal/frontend/src/components/shared/ValueCopyButton.svelte'
    )
    const source = readFileSync(
      existsSync(localPath) ? localPath : fallbackPath,
      'utf8'
    )
    const styleBlock =
      source.match(/<style[^>]*>([\s\S]*?)<\/style>/)?.[1] ?? ''
    expect(styleBlock).toMatch(
      /:global\(\.detail-property__card:hover\s*>\s*\.detail-property__header\)\s*>\s*\.value-copy--contextual/
    )
    expect(styleBlock).toMatch(
      /:global\(\.detail-property__card:focus-within\s*>\s*\.detail-property__header\)\s*>\s*\.value-copy--contextual/
    )
    expect(styleBlock).not.toMatch(
      /:global\(\.detail-property__card:(?:hover|focus-within)\)\s+\.value-copy--contextual/
    )

    const revealSelector =
      '.detail-property__card:focus-within > .detail-property__header > .value-copy--contextual'

    nestedInput.focus()
    expect(outerCopy.matches(revealSelector)).toBe(true)
    expect(innerCopy.matches(revealSelector)).toBe(false)

    outerView.unmount()
    innerView.unmount()
    outerCard.remove()
  })
})
