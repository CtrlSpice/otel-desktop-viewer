import type { RecoveryState, StartupPorts } from './recovery-settings.js'

type OtelRecoveryApi = {
  getState: () => Promise<RecoveryState>
  retry: () => Promise<void>
  saveAndRetry: (ports: StartupPorts) => Promise<void>
  quit: () => Promise<void>
  onStateUpdate: (listener: (state: RecoveryState) => void) => () => void
}

declare global {
  interface Window {
    otelRecovery?: OtelRecoveryApi
  }
}

function getElement<T extends Element>(
  id: string,
  ctor: new () => T
): T | null {
  const el = document.getElementById(id)
  return el instanceof ctor ? el : null
}

const api = window.otelRecovery
const errorBox = document.getElementById('error-box')
const cliNote = document.getElementById('cli-note')
const form = getElement('recovery-form', HTMLFormElement)
const browserPortInput = getElement('browser-port', HTMLInputElement)
const httpPortInput = getElement('http-port', HTMLInputElement)
const grpcPortInput = getElement('grpc-port', HTMLInputElement)
const retryBtn = getElement('retry-btn', HTMLButtonElement)
const saveRetryBtn = getElement('save-retry-btn', HTMLButtonElement)
const quitBtn = getElement('quit-btn', HTMLButtonElement)

function setBusy(busy: boolean): void {
  if (retryBtn) retryBtn.disabled = busy
  if (saveRetryBtn) saveRetryBtn.disabled = busy
  if (browserPortInput) browserPortInput.disabled = busy
  if (httpPortInput) httpPortInput.disabled = busy
  if (grpcPortInput) grpcPortInput.disabled = busy
}

function setError(message: string): void {
  if (errorBox) {
    errorBox.textContent = message
  }
}

function applyState(state: RecoveryState): void {
  setError(state.error)
  if (browserPortInput) {
    browserPortInput.value = String(state.ports.browserPort)
  }
  if (httpPortInput) {
    httpPortInput.value = String(state.ports.httpPort)
  }
  if (grpcPortInput) {
    grpcPortInput.value = String(state.ports.grpcPort)
  }
  if (cliNote) {
    cliNote.classList.toggle('hidden', !state.hasCliPortFlags)
  }
}

function runAction(task: () => Promise<void>): void {
  setBusy(true)
  void task()
    .catch(err => {
      setError(err instanceof Error ? err.message : String(err))
    })
    .finally(() => {
      setBusy(false)
    })
}

if (!api) {
  setError('Recovery bridge unavailable.')
} else {
  api.onStateUpdate(state => {
    applyState(state)
    setBusy(false)
  })

  void api
    .getState()
    .then(applyState)
    .catch(err => {
      setError(err instanceof Error ? err.message : String(err))
    })

  form?.addEventListener('submit', event => {
    event.preventDefault()
    const ports: StartupPorts = {
      browserPort: Number(browserPortInput?.value ?? ''),
      httpPort: Number(httpPortInput?.value ?? ''),
      grpcPort: Number(grpcPortInput?.value ?? ''),
    }
    runAction(() => api.saveAndRetry(ports))
  })

  retryBtn?.addEventListener('click', () => {
    runAction(() => api.retry())
  })

  quitBtn?.addEventListener('click', () => {
    void api.quit()
  })
}
