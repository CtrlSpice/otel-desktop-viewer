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

  it('opens settings modal, shows CLI flag override context, validates input, and saves updates', async () => {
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
    expect(screen.getByText('CLI flag')).toBeInTheDocument()
    expect(screen.getByText('Running: 9090')).toBeInTheDocument()

    const browserPortInput = screen.getByLabelText('Viewer HTTP port')
    const saveButton = screen.getByRole('button', { name: 'Save' })
    expect(saveButton).toBeDisabled()

    // Colliding port triggers inline error and disables save without hitting backend.
    await user.clear(browserPortInput)
    await user.type(browserPortInput, '4318')
    expect(saveButton).toBeDisabled()
    expect(updateSpy).not.toHaveBeenCalled()

    await user.clear(browserPortInput)
    await user.type(browserPortInput, '8085')
    await user.click(screen.getByRole('tab', { name: 'Storage' }))
    const maxSizeInput = screen.getByLabelText('Maximum store size')
    await user.clear(maxSizeInput)
    await user.type(maxSizeInput, '512MB')

    expect(saveButton).toBeEnabled()
    await user.click(saveButton)

    await waitFor(() =>
      expect(updateSpy).toHaveBeenNthCalledWith(
        1,
        { browserPort: 8085, dbMaxSize: '512MB' },
        expect.any(AbortSignal)
      )
    )
    expect(
      screen.getByText(
        /Restart the viewer to apply saved changes \(Viewer HTTP port, Maximum store size\)/
      )
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Settings (restart required)' })
    ).toBeInTheDocument()

    // Resetting back to defaults and saving clears restartRequired.
    await user.click(screen.getByRole('button', { name: 'Reset to defaults' }))
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() =>
      expect(updateSpy).toHaveBeenNthCalledWith(2, {}, expect.any(AbortSignal))
    )
    expect(screen.getByRole('button', { name: 'Settings' })).toBeInTheDocument()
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
    await user.click(screen.getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not persist settings'
    )

    await user.click(screen.getByRole('button', { name: 'Save' }))
    expect(saveSignal).toBeDefined()
    expect(saveSignal?.aborted).toBe(false)
    unmount()
    expect(saveSignal?.aborted).toBe(true)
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
      screen.queryByRole('button', { name: 'Save' })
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
      screen.getByRole('textbox', { name: 'New session name' }),
      'incident'
    )
    await user.click(screen.getByRole('button', { name: 'Create session' }))
    await waitFor(() =>
      expect(createSpy).toHaveBeenCalledWith(
        'incident',
        expect.any(AbortSignal)
      )
    )
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})
