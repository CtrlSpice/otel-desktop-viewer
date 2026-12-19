// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import ImportFiles from './ImportFiles.svelte'

describe('ImportFiles', () => {
  it('opens the file picker from its keyboard-accessible button', async () => {
    render(ImportFiles, { onFiles: vi.fn() })
    const input = screen.getByLabelText('Choose telemetry JSON files')
    const open = vi.spyOn(input, 'click')
    const button = screen.getByRole('button', {
      name: /^Import files\./,
    })
    button.focus()
    await userEvent.keyboard('{Enter}')
    expect(open).toHaveBeenCalledOnce()
    expect(button).toHaveFocus()
  })

  it('hands off files immediately and supports choosing the same file again', async () => {
    const onFiles = vi.fn()
    render(ImportFiles, { onFiles })
    const input = screen.getByLabelText('Choose telemetry JSON files')
    const file = new File(['{"resourceMetrics":[]}'], 'metric.json')
    await fireEvent.change(input, { target: { files: [file] } })
    expect(onFiles).toHaveBeenLastCalledWith([file])
    expect(input).toHaveValue('')
    await fireEvent.change(input, { target: { files: [file] } })
    expect(onFiles).toHaveBeenCalledTimes(2)
    await fireEvent.change(input, { target: { files: [] } })
    expect(onFiles).toHaveBeenCalledTimes(2)
  })

  it('renders the featured dropzone variant with format pills and accessible controls', async () => {
    const onFiles = vi.fn()
    render(ImportFiles, { onFiles, variant: 'featured' })
    const button = screen.getByRole('button', {
      name: /^Import files\./,
    })
    expect(button).toHaveClass('import-featured')
    expect(
      screen.getByText('Drop telemetry or eval files here')
    ).toBeInTheDocument()
    expect(
      screen.getByText('Click to browse, or drop files anywhere on the screen')
    ).toBeInTheDocument()
    for (const pill of [
      'OTLP .json / .jsonl',
      '.eval',
      '.parquet',
      '.sqlite',
    ]) {
      expect(screen.getByText(pill)).toBeInTheDocument()
    }
    expect(
      button.querySelector('button, a, input, select, textarea')
    ).toBeNull()

    const input = screen.getByLabelText('Choose telemetry JSON files')
    const open = vi.spyOn(input, 'click')
    await userEvent.click(button)
    expect(open).toHaveBeenCalledOnce()

    const file = new File(['{"resourceSpans":[]}'], 'trace.json')
    await fireEvent.change(input, { target: { files: [file] } })
    expect(onFiles).toHaveBeenLastCalledWith([file])
  })
})
