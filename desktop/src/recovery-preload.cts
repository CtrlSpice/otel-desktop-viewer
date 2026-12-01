import { contextBridge, ipcRenderer, type IpcRendererEvent } from 'electron'
import type { RecoveryState, StartupPorts } from './recovery-settings.js'

const IPC_PREFIX_RE = /^Error invoking remote method '[^']+': (?:Error: )?/

function isPlainObject(value: unknown): value is object {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isStartupPorts(value: unknown): value is StartupPorts {
  if (
    !isPlainObject(value) ||
    !('browserPort' in value) ||
    !('httpPort' in value) ||
    !('grpcPort' in value)
  ) {
    return false
  }
  return (
    typeof value.browserPort === 'number' &&
    typeof value.httpPort === 'number' &&
    typeof value.grpcPort === 'number'
  )
}

function isRecoveryState(value: unknown): value is RecoveryState {
  if (
    !isPlainObject(value) ||
    !('error' in value) ||
    !('ports' in value) ||
    !('hasCliPortFlags' in value)
  ) {
    return false
  }
  return (
    typeof value.error === 'string' &&
    typeof value.hasCliPortFlags === 'boolean' &&
    isStartupPorts(value.ports)
  )
}

function cleanIpcError(err: Error): Error {
  return new Error(err.message.replace(IPC_PREFIX_RE, ''))
}

async function invokeVoid(
  channel: string,
  payload?: StartupPorts
): Promise<void> {
  try {
    if (payload === undefined) {
      await ipcRenderer.invoke(channel)
    } else {
      await ipcRenderer.invoke(channel, payload)
    }
  } catch (err) {
    throw err instanceof Error ? cleanIpcError(err) : new Error(String(err))
  }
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
  retry: (): Promise<void> => invokeVoid('otel-recovery:retry'),
  saveAndRetry: (ports: StartupPorts): Promise<void> =>
    invokeVoid('otel-recovery:save-and-retry', ports),
  quit: (): Promise<void> => invokeVoid('otel-recovery:quit'),
  onStateUpdate: (listener: (state: RecoveryState) => void): (() => void) => {
    const handler = (_event: IpcRendererEvent, ...args: unknown[]): void => {
      if (isRecoveryState(args[0])) {
        listener(args[0])
      }
    }
    ipcRenderer.on('otel-recovery:state', handler)
    return (): void => {
      ipcRenderer.removeListener('otel-recovery:state', handler)
    }
  },
})
