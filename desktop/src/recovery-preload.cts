import { contextBridge, ipcRenderer, type IpcRendererEvent } from 'electron'
import type { RecoveryState, StartupPorts } from './recovery-settings.js'

const IPC_PREFIX_RE = /^Error invoking remote method '[^']+': (?:Error: )?/

function cleanIpcError(err: Error): Error {
  return new Error(err.message.replace(IPC_PREFIX_RE, ''))
}

function isRecoveryState(value: unknown): value is RecoveryState {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) {
    return false
  }
  const error = Object.getOwnPropertyDescriptor(value, 'error')?.value
  const ports = Object.getOwnPropertyDescriptor(value, 'ports')?.value
  const hasCliPortFlags = Object.getOwnPropertyDescriptor(
    value,
    'hasCliPortFlags'
  )?.value
  if (
    typeof error !== 'string' ||
    typeof hasCliPortFlags !== 'boolean' ||
    typeof ports !== 'object' ||
    ports === null ||
    Array.isArray(ports)
  ) {
    return false
  }
  const browserPort = Object.getOwnPropertyDescriptor(
    ports,
    'browserPort'
  )?.value
  const httpPort = Object.getOwnPropertyDescriptor(ports, 'httpPort')?.value
  const grpcPort = Object.getOwnPropertyDescriptor(ports, 'grpcPort')?.value
  return (
    typeof browserPort === 'number' &&
    typeof httpPort === 'number' &&
    typeof grpcPort === 'number'
  )
}

contextBridge.exposeInMainWorld('otelRecovery', {
  getState: async (): Promise<RecoveryState> => {
    try {
      const result: unknown = await ipcRenderer.invoke(
        'otel-recovery:get-state'
      )
      if (!isRecoveryState(result)) {
        throw new Error('Invalid recovery state received from main process.')
      }
      return result
    } catch (err) {
      throw err instanceof Error ? cleanIpcError(err) : new Error(String(err))
    }
  },
  retry: async (): Promise<void> => {
    try {
      await ipcRenderer.invoke('otel-recovery:retry')
    } catch (err) {
      throw err instanceof Error ? cleanIpcError(err) : new Error(String(err))
    }
  },
  saveAndRetry: async (ports: StartupPorts): Promise<void> => {
    try {
      await ipcRenderer.invoke('otel-recovery:save-and-retry', ports)
    } catch (err) {
      throw err instanceof Error ? cleanIpcError(err) : new Error(String(err))
    }
  },
  quit: async (): Promise<void> => {
    await ipcRenderer.invoke('otel-recovery:quit')
  },
  onStateUpdate: (listener: (state: RecoveryState) => void): (() => void) => {
    const handler = (_event: IpcRendererEvent, ...args: unknown[]): void => {
      const first = args[0]
      if (isRecoveryState(first)) {
        listener(first)
      }
    }
    ipcRenderer.on('otel-recovery:state', handler)
    return (): void => {
      ipcRenderer.removeListener('otel-recovery:state', handler)
    }
  },
})
