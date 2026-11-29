export type DesktopMenuAction = 'open-settings' | 'import-otlp'

export type DesktopBridge = {
  restartServer: () => Promise<void>
  onMenuAction?: (listener: (action: DesktopMenuAction) => void) => () => void
}

declare global {
  interface Window {
    otelDesktop?: DesktopBridge
  }
}

export function getDesktopBridge(): DesktopBridge | null {
  return globalThis.window?.otelDesktop ?? null
}
