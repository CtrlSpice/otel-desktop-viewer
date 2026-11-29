// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import SettingsButton from './SettingsButton.svelte'
import { telemetryAPI } from '@/services/telemetry-service'
import { renderWithContexts } from '@/test/render-helpers'
import type {
  DatabaseList,
  SettingsSnapshot,
  SettingsValues,
} from '@/types/api-types'

const DEFAULTS: SettingsValues = {
  host: 'localhost',
  httpPort: 4318,
  grpcPort: 4317,
  browserPort: 8000,
  openBrowser: true,
  dbMaxSize: '2GB',
  selfTelemetryEndpoint: '',
}

const initialSnapshot: SettingsSnapshot = {
  effective: { ...DEFAULTS, browserPort: 9090 },
  saved: {},
  defaults: { ...DEFAULTS },
  sources: {
    host: 'default',
    httpPort: 'default',
    grpcPort: 'default',
    browserPort: 'flag',
    openBrowser: 'default',
    dbMaxSize: 'default',
    selfTelemetryEndpoint: 'default',
  },
  restartRequired: false,
  restartRequiredFields: [],
}

const managedInitial: DatabaseList = {
  managed: true,
  active: 'current.duckdb',
  databases: [
    {
      name: 'current.duckdb',
      sizeBytes: 12000,
      modifiedAt: '2026-11-26T18:00:00Z',
      active: true,
    },
    {
      name: 'checkout.duckdb',
      sizeBytes: 24500,
      modifiedAt: '2026-11-26T17:00:00Z',
      active: false,
    },
  ],
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('SettingsButton', () => {
  it('stays hidden when both /api/settings and managed sessions are unavailable', async () => {
    vi.spyOn(telemetryAPI, 'getSettings').mockRejectedValue(
      new Error('Settings management is not available')
    )
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })
    renderWithContexts(SettingsButton)
    await waitFor(() => expect(telemetryAPI.getSettings).toHaveBeenCalled())
    expect(
      screen.queryByRole('button', { name: /^Settings/ })
    ).not.toBeInTheDocument()
  })

  it('opens startup settings without tabs when unmanaged, discloses help on demand, validates, and saves', async () => {
    const user = userEvent.setup()
    const savedSnapshot: SettingsSnapshot = {
      effective: { ...DEFAULTS, browserPort: 9090 },
      saved: { browserPort: 8085, dbMaxSize: '512MB' },
      defaults: { ...DEFAULTS },
      sources: initialSnapshot.sources,
      restartRequired: true,
      restartRequiredFields: ['browserPort', 'dbMaxSize'],
    }
    const resetSnapshot: SettingsSnapshot = {
      effective: { ...DEFAULTS, browserPort: 9090 },
      saved: {},
      defaults: { ...DEFAULTS },
      sources: initialSnapshot.sources,
      restartRequired: false,
      restartRequiredFields: [],
    }

    vi.spyOn(telemetryAPI, 'getSettings')
      .mockResolvedValueOnce(initialSnapshot)
      .mockResolvedValueOnce(initialSnapshot)
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })
    const updateSpy = vi
      .spyOn(telemetryAPI, 'updateSettings')
      .mockResolvedValueOnce(savedSnapshot)
      .mockResolvedValueOnce(resetSnapshot)

    renderWithContexts(SettingsButton)
    const trigger = await screen.findByRole('button', { name: 'Settings' })
    await user.click(trigger)

    expect(screen.getByRole('dialog', { name: 'Settings' })).toBeInTheDocument()
    expect(screen.queryByRole('tab')).not.toBeInTheDocument()

    // Help and state lines are hidden at rest until their ? button is opened.
    const flagNoteText = 'Overridden by CLI flag (using 9090).'
    expect(screen.getByText(flagNoteText)).not.toBeVisible()
    expect(
      screen.queryByLabelText('Collector endpoint')
    ).not.toBeInTheDocument()

    const browserHelpBtn = screen.getByRole('button', {
      name: 'About Browser UI port, running value differs',
    })
    await user.click(browserHelpBtn)
    expect(browserHelpBtn).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText(flagNoteText)).toBeVisible()
    expect(screen.getByText('Serves the web UI and viewer API.')).toBeVisible()

    // Escape closes the open note without closing the dialog.
    await user.keyboard('{Escape}')
    expect(browserHelpBtn).toHaveAttribute('aria-expanded', 'false')
    expect(screen.getByText(flagNoteText)).not.toBeVisible()
    expect(screen.getByRole('dialog', { name: 'Settings' })).toBeInTheDocument()

    const browserPortInput = screen.getByLabelText('Browser UI port')
    const applyButton = screen.getByRole('button', { name: 'Apply' })
    expect(applyButton).toBeDisabled()

    // Colliding port triggers inline error and disables Apply without hitting backend.
    await user.clear(browserPortInput)
    await user.type(browserPortInput, '4318')
    expect(
      screen.getByText('Already used by Browser UI port.')
    ).toBeInTheDocument()
    expect(applyButton).toBeDisabled()
    expect(updateSpy).not.toHaveBeenCalled()

    await user.clear(browserPortInput)
    await user.type(browserPortInput, '8085')

    const sizeInput = screen.getByLabelText('Storage limit')
    const unitSelect = screen.getByLabelText('Unit')
    await user.clear(sizeInput)
    await user.type(sizeInput, '512')
    await user.selectOptions(unitSelect, 'MB')

    expect(applyButton).toBeEnabled()
    await user.click(applyButton)

    await waitFor(() =>
      expect(updateSpy).toHaveBeenNthCalledWith(
        1,
        { browserPort: 8085, dbMaxSize: '512MB' },
        expect.any(AbortSignal)
      )
    )
    expect(
      screen.getByText('Settings saved. Restart the viewer to apply changes.')
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Settings (restart required)' })
    ).toBeInTheDocument()

    // Resetting back to defaults and applying clears restartRequired.
    await user.click(screen.getByRole('button', { name: 'Reset' }))
    await user.click(screen.getByRole('button', { name: 'Apply' }))

    await waitFor(() =>
      expect(updateSpy).toHaveBeenNthCalledWith(2, {}, expect.any(AbortSignal))
    )
    expect(screen.getByRole('button', { name: 'Settings' })).toBeInTheDocument()
  })

  it('toggles Collector endpoint field from Viewer telemetry checkbox and preserves Tab order into ?', async () => {
    const user = userEvent.setup()
    vi.spyOn(telemetryAPI, 'getSettings').mockResolvedValue(initialSnapshot)
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue(managedInitial)

    renderWithContexts(SettingsButton)
    await user.click(await screen.findByRole('button', { name: 'Settings' }))

    // Both Databases and Startup tabs exist when managed sessions and settings are available.
    expect(screen.getByRole('tab', { name: 'Databases' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(
      screen.queryByRole('button', { name: 'Apply' })
    ).not.toBeInTheDocument()

    await user.click(screen.getByRole('tab', { name: 'Startup' }))
    expect(screen.getByRole('button', { name: 'Apply' })).toBeInTheDocument()

    const hostInput = screen.getByLabelText('Host')
    hostInput.focus()
    await user.tab()
    expect(screen.getByRole('button', { name: 'About Host' })).toHaveFocus()

    const telemetryCheckbox = screen.getByRole('checkbox', {
      name: 'Viewer telemetry',
    })
    expect(telemetryCheckbox).not.toBeChecked()
    await user.click(telemetryCheckbox)
    expect(telemetryCheckbox).toBeChecked()
    const endpointInput = screen.getByLabelText('Collector endpoint')
    expect(endpointInput).toBeInTheDocument()
    expect(endpointInput).not.toHaveAttribute('placeholder')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Apply' })).toBeDisabled()

    await user.click(endpointInput)
    await user.tab()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Enter a host:port (like localhost:4327) or http(s) URL.'
    )
  })

  it('surfaces save errors cleanly and aborts in-flight requests on unmount', async () => {
    const user = userEvent.setup()
    let saveSignal: AbortSignal | undefined
    vi.spyOn(telemetryAPI, 'getSettings').mockResolvedValue(initialSnapshot)
    vi.spyOn(telemetryAPI, 'updateSettings')
      .mockRejectedValueOnce(new Error('Could not persist settings'))
      .mockImplementationOnce((_payload, signal) => {
        saveSignal = signal
        return new Promise(() => {})
      })

    const { unmount } = renderWithContexts(SettingsButton)
    await user.click(await screen.findByRole('button', { name: 'Settings' }))

    const hostInput = screen.getByLabelText('Host')
    await user.clear(hostInput)
    await user.type(hostInput, '127.0.0.1')
    await user.click(screen.getByRole('button', { name: 'Apply' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not persist settings'
    )

    await user.click(screen.getByRole('button', { name: 'Apply' }))
    expect(saveSignal).toBeDefined()
    expect(saveSignal?.aborted).toBe(false)
    unmount()
    expect(saveSignal?.aborted).toBe(true)
  })

  it('preserves early user edits when refresh finishes and aborts on close', async () => {
    const user = userEvent.setup()
    let resolveRefresh!: (snap: SettingsSnapshot) => void
    let refreshSignal: AbortSignal | undefined

    vi.spyOn(telemetryAPI, 'getSettings')
      .mockResolvedValueOnce(initialSnapshot)
      .mockImplementationOnce(signal => {
        refreshSignal = signal
        return new Promise(resolve => {
          resolveRefresh = resolve
        })
      })
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })

    renderWithContexts(SettingsButton)
    const trigger = await screen.findByRole('button', { name: 'Settings' })
    await user.click(trigger)

    const hostInput = screen.getByLabelText('Host')
    await user.clear(hostInput)
    await user.type(hostInput, '127.0.0.1')

    resolveRefresh({ ...initialSnapshot })
    await waitFor(() => expect(hostInput).toHaveValue('127.0.0.1'))

    // Reopen and close while refresh is still pending aborts its signal.
    const dialog = screen.getByRole('dialog', {
      name: 'Settings',
    }) as HTMLDialogElement
    dialog.close()
    vi.spyOn(telemetryAPI, 'getSettings').mockImplementationOnce(signal => {
      refreshSignal = signal
      return new Promise(() => {})
    })
    await user.click(trigger)
    expect(refreshSignal?.aborted).toBe(false)
    dialog.close()
    expect(refreshSignal?.aborted).toBe(true)
  })

  it('switches and creates managed sessions inside Settings and shows reopen errors', async () => {
    const user = userEvent.setup()
    vi.spyOn(telemetryAPI, 'getSettings').mockRejectedValue(
      new Error('Settings management is not available')
    )
    const listSpy = vi
      .spyOn(telemetryAPI, 'listDatabases')
      .mockResolvedValueOnce(managedInitial)
      .mockResolvedValueOnce(managedInitial)
      .mockRejectedValueOnce(new Error('session dir unavailable'))
    const openSpy = vi.spyOn(telemetryAPI, 'openDatabase').mockResolvedValue({
      managed: true,
      active: 'checkout.duckdb',
      databases: [
        { ...managedInitial.databases[1]!, active: true },
        { ...managedInitial.databases[0]!, active: false },
      ],
    })
    const createSpy = vi.spyOn(telemetryAPI, 'newDatabase').mockResolvedValue({
      managed: true,
      active: 'incident.duckdb',
      databases: [
        {
          name: 'incident.duckdb',
          sizeBytes: 4096,
          modifiedAt: '2026-11-26T18:05:00Z',
          active: true,
        },
        { ...managedInitial.databases[1]!, active: false },
      ],
    })

    renderWithContexts(SettingsButton)
    const trigger = await screen.findByRole('button', { name: 'Settings' })
    await user.click(trigger)

    expect(
      screen.queryByRole('button', { name: 'Apply' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Reset' })
    ).not.toBeInTheDocument()
    await user.click(await screen.findByRole('button', { name: /checkout/ }))
    await waitFor(() =>
      expect(openSpy).toHaveBeenCalledWith(
        'checkout.duckdb',
        expect.any(AbortSignal)
      )
    )
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    await user.click(trigger)
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(3))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'session dir unavailable'
    )

    await user.type(
      screen.getByRole('textbox', { name: 'New database name' }),
      'incident'
    )
    await user.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() =>
      expect(createSpy).toHaveBeenCalledWith(
        'incident',
        expect.any(AbortSignal)
      )
    )
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})
