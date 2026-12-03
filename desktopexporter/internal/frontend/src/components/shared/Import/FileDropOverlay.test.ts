// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/svelte'
import FileDropOverlay from './FileDropOverlay.svelte'

const fileTransfer = (files: File[] = []) => ({
  types: ['Files'],
  files,
  dropEffect: 'none',
})

describe('FileDropOverlay', () => {
  it('appears only for files and remains visible across nested drag targets', async () => {
    const onFiles = vi.fn()
    render(FileDropOverlay, { onFiles })
    await fireEvent.dragEnter(window, {
      dataTransfer: { types: ['text/plain'], files: [] },
    })
    expect(screen.queryByRole('status')).toBeNull()
    await fireEvent.dragEnter(window, { dataTransfer: fileTransfer() })
    expect(screen.getByRole('status')).toHaveTextContent(
      'Drop telemetry or evaluation JSON / JSONL files to import'
    )
    await fireEvent.dragEnter(document.body, { dataTransfer: fileTransfer() })
    await fireEvent.dragLeave(document.body, { dataTransfer: fileTransfer() })
    expect(screen.getByRole('status')).toBeInTheDocument()
    await fireEvent.dragLeave(window, { dataTransfer: fileTransfer() })
    expect(screen.queryByRole('status')).toBeNull()
    expect(onFiles).not.toHaveBeenCalled()
  })

  it('prevents browser navigation and hands off the original files immediately', async () => {
    const onFiles = vi.fn()
    render(FileDropOverlay, { onFiles })
    const files = [
      new File(['{"resourceSpans":[]}'], 'trace.json'),
      new File(['{"resourceLogs":[]}\n'], 'logs.jsonl'),
    ]
    const transfer = fileTransfer(files)
    await fireEvent.dragEnter(window, { dataTransfer: transfer })
    const over = new Event('dragover', { cancelable: true })
    Object.defineProperty(over, 'dataTransfer', { value: transfer })
    await fireEvent(window, over)
    expect(over.defaultPrevented).toBe(true)
    expect(transfer.dropEffect).toBe('copy')
    const drop = new Event('drop', { cancelable: true })
    Object.defineProperty(drop, 'dataTransfer', { value: transfer })
    await fireEvent(window, drop)
    expect(drop.defaultPrevented).toBe(true)
    expect(onFiles).toHaveBeenCalledOnce()
    expect(onFiles.mock.calls[0]![0][0]).toBe(files[0])
    expect(onFiles.mock.calls[0]![0][1]).toBe(files[1])
    expect(screen.queryByRole('status')).toBeNull()
  })

  it('clears on window blur and removes its listeners on unmount', async () => {
    const onFiles = vi.fn()
    const view = render(FileDropOverlay, { onFiles })
    await fireEvent.dragEnter(window, { dataTransfer: fileTransfer() })
    await fireEvent.blur(window)
    expect(screen.queryByRole('status')).toBeNull()
    view.unmount()
    await fireEvent.drop(window, {
      dataTransfer: fileTransfer([new File(['{}'], 'file.json')]),
    })
    expect(onFiles).not.toHaveBeenCalled()
  })

  it.runIf(__EVALS_BUILT__)(
    'traverses dropped Harbor folders via webkitGetAsEntry when Evals is built',
    async () => {
      const onFiles = vi.fn()
      const onFolders = vi.fn()
      render(FileDropOverlay, { onFiles, onFolders })

      const rewardFile = new File(['1.0\n'], 'reward.txt')
      const resultFile = new File(['{"task_name":"orca-1"}'], 'result.json')

      const verifierDir = {
        isFile: false,
        isDirectory: true,
        name: 'verifier',
        createReader() {
          let read = false
          return {
            readEntries(cb: (entries: unknown[]) => void) {
              if (read) {
                cb([])
                return
              }
              read = true
              cb([
                {
                  isFile: true,
                  isDirectory: false,
                  name: 'reward.txt',
                  file: (resolve: (f: File) => void) => resolve(rewardFile),
                },
              ])
            },
          }
        },
      }

      const rootDir = {
        isFile: false,
        isDirectory: true,
        name: 'trial-orca-1',
        createReader() {
          let step = 0
          return {
            readEntries(cb: (entries: unknown[]) => void) {
              step++
              if (step === 1) {
                cb([
                  {
                    isFile: true,
                    isDirectory: false,
                    name: 'result.json',
                    file: (resolve: (f: File) => void) => resolve(resultFile),
                  },
                  verifierDir,
                ])
              } else {
                cb([])
              }
            },
          }
        },
      }

      const drop = new Event('drop', { cancelable: true })
      Object.defineProperty(drop, 'dataTransfer', {
        value: {
          types: ['Files'],
          files: [],
          items: [
            {
              kind: 'file',
              webkitGetAsEntry: () => rootDir,
            },
          ],
        },
      })
      await fireEvent(window, drop)
      await vi.waitFor(() => expect(onFolders).toHaveBeenCalledOnce())
      expect(onFolders.mock.calls[0]?.[0]).toEqual([
        {
          name: 'trial-orca-1',
          files: [
            { relativePath: 'trial-orca-1/result.json', file: resultFile },
            {
              relativePath: 'trial-orca-1/verifier/reward.txt',
              file: rewardFile,
            },
          ],
        },
      ])
    }
  )
})
