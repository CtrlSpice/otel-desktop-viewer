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

const api = window.otelRecovery
const errorBox = document.getElementById('error-box')
const cliNote = document.getElementById('cli-note')
const formEl = document.getElementById('recovery-form')
const form = formEl instanceof HTMLFormElement ? formEl : null
const browserPortEl = document.getElementById('browser-port')
const browserPortInput =
  browserPortEl instanceof HTMLInputElement ? browserPortEl : null
const httpPortEl = document.getElementById('http-port')
const httpPortInput = httpPortEl instanceof HTMLInputElement ? httpPortEl : null
const grpcPortEl = document.getElementById('grpc-port')
const grpcPortInput = grpcPortEl instanceof HTMLInputElement ? grpcPortEl : null
const retryEl = document.getElementById('retry-btn')
const retryBtn = retryEl instanceof HTMLButtonElement ? retryEl : null
const saveRetryEl = document.getElementById('save-retry-btn')
const saveRetryBtn =
  saveRetryEl instanceof HTMLButtonElement ? saveRetryEl : null
const quitEl = document.getElementById('quit-btn')
const quitBtn = quitEl instanceof HTMLButtonElement ? quitEl : null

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
    setBusy(true)
    const ports: StartupPorts = {
      browserPort: Number(browserPortInput?.value ?? ''),
      httpPort: Number(httpPortInput?.value ?? ''),
      grpcPort: Number(grpcPortInput?.value ?? ''),
    }
    void api
      .saveAndRetry(ports)
      .catch(err => {
        setError(err instanceof Error ? err.message : String(err))
      })
      .finally(() => {
        setBusy(false)
      })
  })

  retryBtn?.addEventListener('click', () => {
    setBusy(true)
    void api
      .retry()
      .catch(err => {
        setError(err instanceof Error ? err.message : String(err))
      })
      .finally(() => {
        setBusy(false)
      })
  })

  quitBtn?.addEventListener('click', () => {
    void api.quit()
  })
}
