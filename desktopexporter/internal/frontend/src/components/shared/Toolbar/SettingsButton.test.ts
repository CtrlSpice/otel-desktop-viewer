// @vitest-environment jsdom
import { tick } from 'svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import SettingsButton from './SettingsButton.svelte'
import { telemetryAPI } from '@/services/telemetry-service'
import { notifyDataChanged, TestEventSource } from '@/test/event-source'
import { renderWithContexts } from '@/test/render-helpers'
import { identityColorSlot, savedColorSlots } from '@/utils/colours/color-slots'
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
  dbMaxMemory: '2GB',
  selfTelemetryEndpoint: '',
  blockedKeyPatterns: [],
  blockedValues: [],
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
    dbMaxMemory: 'default',
    selfTelemetryEndpoint: 'default',
    blockedKeyPatterns: 'default',
    blockedValues: 'default',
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

beforeEach(() => {
  delete window.otelDesktop
  document.documentElement.removeAttribute('data-theme')
  document.documentElement.removeAttribute('data-color-scheme')
  localStorage.clear()
})

afterEach(() => {
  delete window.otelDesktop
  vi.restoreAllMocks()
  document.documentElement.removeAttribute('data-theme')
  document.documentElement.removeAttribute('data-color-scheme')
  localStorage.clear()
})

describe('SettingsButton', () => {
  it('keeps Redaction, Startup, and Appearance tabs visible and shows an error state when /api/settings is unavailable', async () => {
    vi.spyOn(telemetryAPI, 'getSettings').mockRejectedValue(
      new Error('Settings management is not available')
    )
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })
    const user = userEvent.setup()
    renderWithContexts(SettingsButton)
    await waitFor(() => expect(telemetryAPI.getSettings).toHaveBeenCalled())
    const trigger = screen.getByRole('button', { name: 'Settings' })
    await user.click(trigger)

    const dialog = screen.getByRole('dialog', { name: 'Settings' })
    expect(dialog).toBeInTheDocument()
    expect(within(dialog).getByRole('tab', { name: 'Redaction' })).toBeVisible()
    expect(
      within(dialog).getByRole('tab', { name: 'Startup' })
    ).toHaveAttribute('aria-selected', 'true')
    expect(
      within(dialog).getByRole('tab', { name: 'Appearance' })
    ).toBeVisible()
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'Settings management is not available'
    )
    expect(
      within(dialog).queryByRole('button', { name: 'Apply' })
    ).not.toBeInTheDocument()

    await user.click(within(dialog).getByRole('tab', { name: 'Redaction' }))
    expect(within(dialog).getByRole('alert')).toHaveTextContent(
      'Settings management is not available'
    )

    await user.click(within(dialog).getByRole('tab', { name: 'Appearance' }))
    expect(
      within(dialog).getByRole('list', { name: 'Season' })
    ).toBeInTheDocument()
    const modeGroup = within(dialog).getByRole('radiogroup', { name: 'Mode' })
    expect(
      within(modeGroup).getByRole('radio', { name: 'System' })
    ).toHaveAttribute('aria-checked', 'true')
  })

  it('opens startup settings with Appearance tab when unmanaged, discloses help on demand, validates, and saves', async () => {
    const user = userEvent.setup()
    const savedSnapshot: SettingsSnapshot = {
      effective: { ...DEFAULTS, browserPort: 9090 },
      saved: { browserPort: 8085 },
      defaults: { ...DEFAULTS },
      sources: initialSnapshot.sources,
      restartRequired: true,
      restartRequiredFields: ['browserPort'],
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
    expect(screen.getByRole('tab', { name: 'Startup' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(screen.getByRole('tab', { name: 'Redaction' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Appearance' })).toBeInTheDocument()
    expect(
      screen.queryByRole('tab', { name: 'Databases' })
    ).not.toBeInTheDocument()

    // Live running value appears beneath the label while help text stays hidden until ? is opened.
    expect(screen.getByText('currently: 9090 (flag)')).toBeVisible()
    const helpNoteText = 'Serves the web UI and viewer API.'
    expect(screen.getByText(helpNoteText)).not.toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'About Open browser on startup' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'About Viewer telemetry' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByLabelText('Collector endpoint')
    ).not.toBeInTheDocument()

    const browserHelpBtn = screen.getByRole('button', {
      name: 'About Browser UI port',
    })
    await user.click(browserHelpBtn)
    expect(browserHelpBtn).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText(helpNoteText)).toBeVisible()

    // Escape closes the open note without closing the dialog.
    await user.keyboard('{Escape}')
    expect(browserHelpBtn).toHaveAttribute('aria-expanded', 'false')
    expect(screen.getByText(helpNoteText)).not.toBeVisible()
    expect(screen.getByRole('dialog', { name: 'Settings' })).toBeInTheDocument()

    // Clean dialog has zero Discard/Apply/Reset buttons in the DOM.
    const browserPortInput = screen.getByLabelText('Browser UI port')
    expect(
      screen.queryByRole('button', { name: /^Discard / })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /^Apply/ })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Reset' })
    ).not.toBeInTheDocument()

    // Colliding port triggers inline error on the edited row and disables only its Apply while keeping Discard enabled.
    await user.clear(browserPortInput)
    await user.type(browserPortInput, '4318')
    expect(
      screen.getByText('Already used by OTLP HTTP port.')
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Discard Browser UI port changes' })
    ).toBeEnabled()
    expect(
      screen.getByRole('button', { name: 'Apply Browser UI port' })
    ).toBeDisabled()
    expect(updateSpy).not.toHaveBeenCalled()

    // Editing back to baseline hides Discard and Apply immediately without clicking.
    await user.clear(browserPortInput)
    await user.type(browserPortInput, '8000')
    expect(
      screen.queryByRole('button', { name: 'Discard Browser UI port changes' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Apply Browser UI port' })
    ).not.toBeInTheDocument()

    // Per-field apply saves only the applied field while leaving sibling dirty fields intact.
    await user.clear(browserPortInput)
    await user.type(browserPortInput, '8085')

    const sizeInput = screen.getByLabelText('Storage limit')
    const unitSelect = screen.getByLabelText('Storage limit unit')
    await user.clear(sizeInput)
    await user.type(sizeInput, '512')
    await user.selectOptions(unitSelect, 'MB')

    const memoryInput = screen.getByLabelText('Memory limit')
    const memoryUnitSelect = screen.getByLabelText('Memory limit unit')
    await user.clear(memoryInput)
    await user.type(memoryInput, '768')
    await user.selectOptions(memoryUnitSelect, 'MB')

    const applyBrowserPort = screen.getByRole('button', {
      name: 'Apply Browser UI port',
    })
    expect(applyBrowserPort).toBeEnabled()
    await user.click(applyBrowserPort)

    await waitFor(() =>
      expect(updateSpy).toHaveBeenNthCalledWith(
        1,
        { browserPort: 8085 },
        expect.any(AbortSignal)
      )
    )
    expect(screen.getByText('Saved · restart to apply')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Settings (restart required)' })
    ).toBeInTheDocument()
    // Unapplied sibling edits remain dirty with their own inline buttons.
    expect(sizeInput).toHaveValue('512')
    expect(memoryInput).toHaveValue('768')
    expect(
      screen.getByRole('button', { name: 'Apply Storage limit' })
    ).toBeEnabled()
    expect(
      screen.getByRole('button', { name: 'Apply Memory limit' })
    ).toBeEnabled()

    // Resetting back to defaults persists immediately via onSave and clears restartRequired.
    await user.click(screen.getByRole('button', { name: 'Reset' }))

    await waitFor(() =>
      expect(updateSpy).toHaveBeenNthCalledWith(2, {}, expect.any(AbortSignal))
    )
    expect(screen.getByRole('button', { name: 'Settings' })).toBeInTheDocument()
    expect(sizeInput).toHaveValue('2')
    expect(memoryInput).toHaveValue('2')
  })

  it('toggles Collector endpoint field from Viewer telemetry checkbox and preserves Tab order into ?', async () => {
    const user = userEvent.setup()
    vi.spyOn(telemetryAPI, 'getSettings').mockResolvedValue(initialSnapshot)
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue(managedInitial)

    renderWithContexts(SettingsButton)
    await user.click(await screen.findByRole('button', { name: 'Settings' }))

    // Databases, Redaction, Startup, and Appearance tabs exist when managed sessions and settings are available.
    expect(screen.getByRole('tab', { name: 'Databases' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(screen.getByRole('tab', { name: 'Redaction' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Appearance' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Startup' })).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Apply' })
    ).not.toBeInTheDocument()

    await user.click(screen.getByRole('tab', { name: 'Startup' }))
    expect(
      screen.queryByRole('button', { name: /^Apply/ })
    ).not.toBeInTheDocument()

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
    // Collector endpoint owns the single Discard/Apply pair when enabled, with Apply disabled until valid.
    expect(
      screen.queryByRole('button', { name: 'Apply Viewer telemetry' })
    ).not.toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Discard Collector endpoint changes' })
    ).toBeEnabled()
    expect(
      screen.getByRole('button', { name: 'Apply Collector endpoint' })
    ).toBeDisabled()

    await user.click(endpointInput)
    await user.tab()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Enter a host:port (like localhost:4327) or http(s) URL.'
    )

    // Discarding Collector endpoint before saving unchecks Viewer telemetry and hides the row.
    await user.click(
      screen.getByRole('button', { name: 'Discard Collector endpoint changes' })
    )
    expect(telemetryCheckbox).not.toBeChecked()
    expect(telemetryCheckbox).toHaveFocus()
    expect(
      screen.queryByLabelText('Collector endpoint')
    ).not.toBeInTheDocument()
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
    await user.click(screen.getByRole('button', { name: 'Apply Host' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not persist settings'
    )

    await user.click(screen.getByRole('button', { name: 'Apply Host' }))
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

  it('restores theme on mount and switches Season and Mode immediately without changing graph assignments', async () => {
    vi.spyOn(telemetryAPI, 'getSettings').mockRejectedValue(
      new Error('Settings management is not available')
    )
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })
    identityColorSlot('real service', 'services')
    const assignments = savedColorSlots('services')

    const user = userEvent.setup()
    const view = renderWithContexts(SettingsButton)
    await waitFor(() => expect(telemetryAPI.getSettings).toHaveBeenCalled())

    // Defaults to System + Autumn (Autumn Day when OS prefers light) without writing storage on mount.
    expect(document.documentElement.getAttribute('data-theme')).toBe(
      'madoromi-aki-hiru'
    )
    expect(localStorage.getItem('theme-mode')).toBeNull()
    expect(localStorage.getItem('theme-season')).toBeNull()
    expect(localStorage.getItem('theme')).toBeNull()

    await user.click(screen.getByRole('button', { name: 'Settings' }))
    const dialog = screen.getByRole('dialog', { name: 'Settings' })
    await user.click(within(dialog).getByRole('tab', { name: 'Appearance' }))
    const seasonList = within(dialog).getByRole('list', { name: 'Season' })
    const modeGroup = within(dialog).getByRole('radiogroup', { name: 'Mode' })
    const systemRadio = within(modeGroup).getByRole('radio', { name: 'System' })
    const dayRadio = within(modeGroup).getByRole('radio', { name: 'Day' })
    const nightRadio = within(modeGroup).getByRole('radio', { name: 'Night' })

    expect(within(seasonList).getAllByRole('button')).toHaveLength(4)
    expect(
      within(seasonList).getByRole('button', { name: 'Autumn' })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(systemRadio).toHaveAttribute('aria-checked', 'true')

    // Arrow keys navigate Mode radiogroup and update selection without starting an unnecessary view transition.
    const transitionCallbacks: Array<() => void> = []
    const originalStartViewTransition = document.startViewTransition
    document.startViewTransition = vi.fn((cb?: () => void) => {
      if (cb) transitionCallbacks.push(cb)
      return {} as ViewTransition
    }) as typeof document.startViewTransition
    try {
      systemRadio.focus()
      await user.keyboard('{ArrowRight}')
      expect(dayRadio).toHaveFocus()
      expect(dayRadio).toHaveAttribute('aria-checked', 'true')
      expect(dayRadio).toHaveAttribute('tabindex', '0')
      expect(localStorage.getItem('theme-mode')).toBe('light')
      expect(localStorage.getItem('theme')).toBe('madoromi-aki-hiru')
      expect(transitionCallbacks).toHaveLength(0)

      // When resolved theme changes under an async view transition, aria-checked updates immediately and callback reads latest state.
      await user.keyboard('{ArrowRight}')
      expect(nightRadio).toHaveFocus()
      expect(nightRadio).toHaveAttribute('aria-checked', 'true')
      expect(transitionCallbacks).toHaveLength(1)
      transitionCallbacks.shift()?.()
      expect(document.documentElement.getAttribute('data-theme')).toBe(
        'madoromi-aki-yoru'
      )
      await user.click(dayRadio)
      transitionCallbacks.shift()?.()
    } finally {
      document.startViewTransition = originalStartViewTransition
    }

    // Switching Mode to Night keeps the dialog open and retains the season.
    await user.click(nightRadio)
    expect(dialog).toBeInTheDocument()
    expect(document.documentElement.getAttribute('data-theme')).toBe(
      'madoromi-aki-yoru'
    )
    expect(document.documentElement.getAttribute('data-color-scheme')).toBe(
      'dark'
    )
    expect(localStorage.getItem('theme-mode')).toBe('dark')
    expect(localStorage.getItem('theme')).toBe('madoromi-aki-yoru')
    expect(nightRadio).toHaveAttribute('aria-checked', 'true')

    // Switching Season keeps Night mode and leaves graph color slots intact.
    await user.click(within(seasonList).getByRole('button', { name: 'Summer' }))
    expect(dialog).toBeInTheDocument()
    expect(document.documentElement.getAttribute('data-theme')).toBe(
      'madoromi-natsu-yoru'
    )
    expect(localStorage.getItem('theme-season')).toBe('natsu')
    expect(localStorage.getItem('theme')).toBe('madoromi-natsu-yoru')
    expect(savedColorSlots('services')).toEqual(assignments)

    // Remounting restores the persisted Summer Night preference.
    view.unmount()
    const secondView = renderWithContexts(SettingsButton)
    await waitFor(() =>
      expect(telemetryAPI.getSettings).toHaveBeenCalledTimes(3)
    )
    expect(document.documentElement.getAttribute('data-theme')).toBe(
      'madoromi-natsu-yoru'
    )
    await user.click(screen.getByRole('button', { name: 'Settings' }))
    const reopened = screen.getByRole('dialog', { name: 'Settings' })
    await user.click(within(reopened).getByRole('tab', { name: 'Appearance' }))
    expect(
      within(reopened).getByRole('button', { name: 'Summer' })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(
      within(reopened).getByRole('radio', { name: 'Night' })
    ).toHaveAttribute('aria-checked', 'true')

    // Switching back to System clears legacy theme key and follows OS preference.
    await user.click(within(reopened).getByRole('radio', { name: 'System' }))
    expect(localStorage.getItem('theme-mode')).toBe('system')
    expect(localStorage.getItem('theme')).toBeNull()
    expect(document.documentElement.getAttribute('data-theme')).toBe(
      'madoromi-natsu-hiru'
    )

    // Migrates legacy `theme` storage entry when `theme-mode` is absent, and clicking Season persists both.
    secondView.unmount()
    localStorage.clear()
    localStorage.setItem('theme', 'madoromi-fuyu-yoru')
    renderWithContexts(SettingsButton)
    await waitFor(() =>
      expect(telemetryAPI.getSettings).toHaveBeenCalledTimes(5)
    )
    expect(document.documentElement.getAttribute('data-theme')).toBe(
      'madoromi-fuyu-yoru'
    )
    await user.click(screen.getByRole('button', { name: 'Settings' }))
    await user.click(screen.getByRole('tab', { name: 'Appearance' }))
    expect(screen.getByRole('radio', { name: 'Night' })).toHaveAttribute(
      'aria-checked',
      'true'
    )
    await user.click(screen.getByRole('button', { name: 'Autumn' }))
    expect(localStorage.getItem('theme-mode')).toBe('dark')
    expect(localStorage.getItem('theme-season')).toBe('aki')
  })

  it('tracks live OS scheme changes while in System mode only', async () => {
    vi.spyOn(telemetryAPI, 'getSettings').mockRejectedValue(
      new Error('Settings management is not available')
    )
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })
    let changeListener: ((event: MediaQueryListEvent) => void) | undefined
    vi.spyOn(window, 'matchMedia').mockImplementation(
      (query: string) =>
        ({
          matches: false,
          media: query,
          onchange: null,
          addEventListener: (
            _type: string,
            listener: EventListenerOrEventListenerObject
          ) => {
            changeListener = listener as (event: MediaQueryListEvent) => void
          },
          removeEventListener: () => {},
          addListener: () => {},
          removeListener: () => {},
          dispatchEvent: () => false,
        }) satisfies MediaQueryList
    )

    const user = userEvent.setup()
    renderWithContexts(SettingsButton)
    await waitFor(() => expect(telemetryAPI.getSettings).toHaveBeenCalled())
    expect(document.documentElement.getAttribute('data-theme')).toBe(
      'madoromi-aki-hiru'
    )

    changeListener?.({ matches: true } as MediaQueryListEvent)
    expect(document.documentElement.getAttribute('data-theme')).toBe(
      'madoromi-aki-yoru'
    )

    await user.click(screen.getByRole('button', { name: 'Settings' }))
    await user.click(screen.getByRole('tab', { name: 'Appearance' }))
    await user.click(screen.getByRole('radio', { name: 'Day' }))
    expect(document.documentElement.getAttribute('data-theme')).toBe(
      'madoromi-aki-hiru'
    )

    changeListener?.({ matches: true } as MediaQueryListEvent)
    expect(document.documentElement.getAttribute('data-theme')).toBe(
      'madoromi-aki-hiru'
    )
  })

  it('keeps saving when dialog stays busy, resists Escape mid-save, and keeps note open on click inside note', async () => {
    const user = userEvent.setup()
    let resolveSave!: (next: SettingsSnapshot) => void
    let saveSignal: AbortSignal | undefined
    vi.spyOn(telemetryAPI, 'getSettings').mockResolvedValue(initialSnapshot)
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })
    vi.spyOn(telemetryAPI, 'updateSettings').mockImplementationOnce(
      (_payload, signal) => {
        saveSignal = signal
        return new Promise(resolve => {
          resolveSave = resolve
        })
      }
    )

    renderWithContexts(SettingsButton)
    await user.click(await screen.findByRole('button', { name: 'Settings' }))
    const dialog = screen.getByRole('dialog', {
      name: 'Settings',
    }) as HTMLDialogElement

    // Clicking text inside an open ? disclosure note keeps the note open.
    const helpBtn = screen.getByRole('button', {
      name: 'About Browser UI port',
    })
    await user.click(helpBtn)
    const noteText = screen.getByText('Serves the web UI and viewer API.')
    expect(noteText).toBeVisible()
    await user.click(noteText)
    expect(noteText).toBeVisible()
    await user.keyboard('{Escape}')
    expect(noteText).not.toBeVisible()
    expect(dialog).toBeVisible()

    // While saving is in flight, cancel is prevented and write signal is not aborted.
    const hostInput = screen.getByLabelText('Host')
    await user.clear(hostInput)
    await user.type(hostInput, '127.0.0.1')
    await user.click(screen.getByRole('button', { name: 'Apply Host' }))
    expect(saveSignal?.aborted).toBe(false)
    await user.keyboard('{Escape}')
    expect(dialog).toBeVisible()
    expect(saveSignal?.aborted).toBe(false)

    resolveSave({
      ...initialSnapshot,
      effective: { ...DEFAULTS, browserPort: 9090, host: '127.0.0.1' },
      saved: { host: '127.0.0.1' },
      restartRequired: true,
      restartRequiredFields: ['host'],
    })
    expect(
      await screen.findByText('Saved · restart to apply')
    ).toBeInTheDocument()
  })

  it('re-fetches settings on SSE reconnect, clears restart dot and stale status, and marks restart fields', async () => {
    const user = userEvent.setup()
    const pendingSnapshot: SettingsSnapshot = {
      ...initialSnapshot,
      saved: { browserPort: 8085 },
      restartRequired: true,
      restartRequiredFields: ['browserPort'],
    }
    const restartedSnapshot: SettingsSnapshot = {
      ...initialSnapshot,
      effective: { ...DEFAULTS, browserPort: 8085 },
      saved: { browserPort: 8085 },
      restartRequired: false,
      restartRequiredFields: [],
    }
    const getSettingsSpy = vi
      .spyOn(telemetryAPI, 'getSettings')
      .mockResolvedValueOnce(pendingSnapshot)
      .mockResolvedValueOnce(pendingSnapshot)
      .mockResolvedValueOnce(restartedSnapshot)
    const listDatabasesSpy = vi
      .spyOn(telemetryAPI, 'listDatabases')
      .mockResolvedValue({
        managed: false,
        active: '',
        databases: [],
      })

    const { container } = renderWithContexts(SettingsButton)
    const pendingButton = await screen.findByRole('button', {
      name: 'Settings (restart required)',
    })
    expect(container.querySelector('.indicator-item')).toBeInTheDocument()

    // Initial SSE connect on mount does not trigger a duplicate settings fetch.
    await notifyDataChanged()
    expect(getSettingsSpy).toHaveBeenCalledTimes(1)
    expect(listDatabasesSpy).toHaveBeenCalledTimes(1)

    await user.click(pendingButton)
    const dialog = screen.getByRole('dialog', { name: 'Settings' })
    await waitFor(() => expect(getSettingsSpy).toHaveBeenCalledTimes(2))
    expect(within(dialog).getByText('Restart to apply')).toBeInTheDocument()
    expect(
      within(dialog).getByText('currently: 9090 (flag)')
    ).toBeInTheDocument()
    expect(
      within(dialog).getByRole('button', {
        name: 'About Browser UI port',
      })
    ).toBeInTheDocument()
    expect(
      within(dialog).getByRole('button', {
        name: 'About OTLP HTTP port',
      })
    ).toBeInTheDocument()

    // Disconnecting then reconnecting SSE re-fetches and clears the restart dot.
    for (const source of TestEventSource.connections) {
      source.onerror?.()
    }
    await tick()
    await notifyDataChanged()

    await waitFor(() => expect(getSettingsSpy).toHaveBeenCalledTimes(3))
    expect(listDatabasesSpy).toHaveBeenCalledTimes(3)
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Settings' })
      ).toBeInTheDocument()
    )
    expect(container.querySelector('.indicator-item')).not.toBeInTheDocument()
    expect(
      within(dialog).queryByText('Restart to apply')
    ).not.toBeInTheDocument()
  })

  it('commits single-line inputs on Enter while ignoring IME composition and prevents in-flight or reconnect GETs from clobbering a save', async () => {
    const user = userEvent.setup()
    let reopenLoadSignal: AbortSignal | undefined
    let resolveSave!: (next: SettingsSnapshot) => void
    const getSettingsSpy = vi
      .spyOn(telemetryAPI, 'getSettings')
      .mockResolvedValueOnce(initialSnapshot)
      .mockImplementationOnce(signal => {
        reopenLoadSignal = signal
        return new Promise(() => {})
      })
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })
    const updateSpy = vi
      .spyOn(telemetryAPI, 'updateSettings')
      .mockImplementationOnce(
        () =>
          new Promise(resolve => {
            resolveSave = resolve
          })
      )

    renderWithContexts(SettingsButton)
    await user.click(await screen.findByRole('button', { name: 'Settings' }))
    expect(reopenLoadSignal?.aborted).toBe(false)

    const hostInput = screen.getByLabelText('Host')
    await user.clear(hostInput)
    await user.type(hostInput, '127.0.0.1')

    // IME composition Enter must not commit prematurely.
    const composingEnter = new KeyboardEvent('keydown', {
      key: 'Enter',
      bubbles: true,
      cancelable: true,
    })
    Object.defineProperty(composingEnter, 'isComposing', { value: true })
    hostInput.dispatchEvent(composingEnter)
    expect(updateSpy).not.toHaveBeenCalled()

    await user.click(screen.getByRole('button', { name: 'Apply Host' }))

    // Starting save aborts the in-flight GET and blocks SSE reconnect refreshes until save completes.
    expect(reopenLoadSignal?.aborted).toBe(true)
    expect(updateSpy).toHaveBeenCalledWith(
      { host: '127.0.0.1' },
      expect.any(AbortSignal)
    )

    await notifyDataChanged()
    for (const source of TestEventSource.connections) {
      source.onerror?.()
    }
    await tick()
    await notifyDataChanged()
    expect(getSettingsSpy).toHaveBeenCalledTimes(2)

    resolveSave({
      ...initialSnapshot,
      saved: { host: '127.0.0.1' },
      restartRequired: true,
      restartRequiredFields: ['host'],
    })
    expect(
      await screen.findByText('Saved · restart to apply')
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Restart now' })
    ).not.toBeInTheDocument()
  })

  it('opens Settings from desktop menu action and restarts the viewer via DesktopBridge', async () => {
    const user = userEvent.setup()
    let menuListener:
      ((action: 'open-settings' | 'import-otlp') => void) | null = null
    const unsubscribe = vi.fn()
    const restartServer = vi
      .fn<() => Promise<void>>()
      .mockRejectedValueOnce(new Error('Port 9005 is already in use'))
      .mockResolvedValueOnce(undefined)

    window.otelDesktop = {
      restartServer,
      onMenuAction: listener => {
        menuListener = listener
        return unsubscribe
      },
    }

    const pendingSnapshot: SettingsSnapshot = {
      ...initialSnapshot,
      saved: { host: '127.0.0.1' },
      restartRequired: true,
      restartRequiredFields: ['host'],
    }
    const restartedSnapshot: SettingsSnapshot = {
      ...initialSnapshot,
      effective: { ...DEFAULTS, host: '127.0.0.1' },
      saved: { host: '127.0.0.1' },
      sources: {
        ...initialSnapshot.sources,
        host: 'file',
        browserPort: 'default',
      },
      restartRequired: false,
      restartRequiredFields: [],
    }

    let resolvePostRestartGet!: (snap: SettingsSnapshot) => void
    let postRestartGetSignal: AbortSignal | undefined
    const getSettingsSpy = vi
      .spyOn(telemetryAPI, 'getSettings')
      .mockResolvedValueOnce(pendingSnapshot)
      .mockResolvedValueOnce(pendingSnapshot)
      .mockImplementationOnce(signal => {
        postRestartGetSignal = signal
        return new Promise(resolve => {
          resolvePostRestartGet = resolve
        })
      })
      .mockResolvedValue(restartedSnapshot)
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })

    const view = renderWithContexts(SettingsButton)
    await screen.findByRole('button', { name: 'Settings (restart required)' })

    expect(menuListener).not.toBeNull()
    menuListener!('open-settings')

    const dialog = await screen.findByRole('dialog', { name: 'Settings' })
    expect(dialog).toBeInTheDocument()
    expect(
      within(dialog).getByRole('checkbox', { name: 'Open window on startup' })
    ).toBeVisible()
    expect(
      within(dialog).queryByLabelText('Open browser on startup')
    ).not.toBeInTheDocument()
    const restartBtn = await within(dialog).findByRole('button', {
      name: 'Restart now',
    })
    expect(restartBtn).toBeEnabled()
    expect(
      within(dialog).queryByRole('button', { name: 'Apply' })
    ).not.toBeInTheDocument()

    // Editing a field shows per-row Discard/Apply and Escape discards only that field without closing dialog.
    const hostInput = within(dialog).getByLabelText('Host')
    await user.clear(hostInput)
    await user.type(hostInput, '0.0.0.0')
    expect(
      within(dialog).getByRole('button', { name: 'Apply Host' })
    ).toBeEnabled()
    expect(
      within(dialog).getByRole('button', { name: 'Restart now' })
    ).toBeEnabled()

    await user.keyboard('{Escape}')
    expect(dialog).toBeVisible()
    expect(hostInput).toHaveValue('127.0.0.1')
    expect(
      within(dialog).queryByRole('button', { name: 'Apply Host' })
    ).not.toBeInTheDocument()
    expect(
      within(dialog).getByRole('button', { name: 'Restart now' })
    ).toBeEnabled()

    // Failed restart surfaces error and re-enables Restart now.
    await user.click(
      within(dialog).getByRole('button', { name: 'Restart now' })
    )
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'Port 9005 is already in use'
    )
    expect(
      within(dialog).getByRole('button', { name: 'Restart now' })
    ).toBeEnabled()

    // Re-triggering open-settings while dialog is open keeps the visible error intact.
    menuListener!('open-settings')
    expect(within(dialog).getByRole('alert')).toHaveTextContent(
      'Port 9005 is already in use'
    )

    // Restart keeps restarting state through post-restart GETs and resists SSE reconnect aborts.
    await user.click(
      within(dialog).getByRole('button', { name: 'Restart now' })
    )
    expect(restartServer).toHaveBeenCalledTimes(2)
    await waitFor(() => expect(getSettingsSpy).toHaveBeenCalledTimes(3))
    expect(
      within(dialog).getByRole('button', { name: 'Restarting…' })
    ).toBeDisabled()
    expect(
      within(dialog).queryByText('Restart to apply')
    ).not.toBeInTheDocument()

    for (const source of TestEventSource.connections) {
      source.onerror?.()
    }
    await tick()
    await notifyDataChanged()
    expect(postRestartGetSignal?.aborted).toBe(false)
    expect(getSettingsSpy).toHaveBeenCalledTimes(3)

    resolvePostRestartGet(restartedSnapshot)
    expect(
      await within(dialog).findByText('Viewer restarted.')
    ).toBeInTheDocument()
    expect(
      within(dialog).queryByRole('button', { name: 'Restart now' })
    ).not.toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Reset' })).toBeEnabled()

    // Subsequent SSE reconnect keeps 'Viewer restarted.' visible.
    for (const source of TestEventSource.connections) {
      source.onerror?.()
    }
    await tick()
    await notifyDataChanged()
    await waitFor(() => expect(getSettingsSpy).toHaveBeenCalledTimes(4))
    expect(within(dialog).getByText('Viewer restarted.')).toBeInTheDocument()

    view.unmount()
    expect(unsubscribe).toHaveBeenCalledTimes(1)
  })

  it('edits, validates, saves live without restart, and resets custom Redaction rules independently of Startup', async () => {
    const user = userEvent.setup()
    const startupSaved: SettingsSnapshot = {
      ...initialSnapshot,
      saved: { browserPort: 8085 },
      restartRequired: true,
      restartRequiredFields: ['browserPort'],
    }
    const keysSaved: SettingsSnapshot = {
      ...startupSaved,
      effective: {
        ...startupSaved.effective,
        blockedKeyPatterns: ['(?i)^customer_id$'],
      },
      saved: {
        browserPort: 8085,
        blockedKeyPatterns: ['(?i)^customer_id$'],
      },
      sources: {
        ...startupSaved.sources,
        blockedKeyPatterns: 'file',
      },
    }
    const redactionSaved: SettingsSnapshot = {
      ...keysSaved,
      effective: {
        ...keysSaved.effective,
        blockedValues: ['/Users/moya'],
      },
      saved: {
        browserPort: 8085,
        blockedKeyPatterns: ['(?i)^customer_id$'],
        blockedValues: ['/Users/moya'],
      },
      sources: {
        ...keysSaved.sources,
        blockedValues: 'file',
      },
    }
    const redactionReset: SettingsSnapshot = {
      ...startupSaved,
    }

    vi.spyOn(telemetryAPI, 'getSettings')
      .mockResolvedValueOnce(startupSaved)
      .mockResolvedValueOnce(startupSaved)
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })
    const updateSpy = vi
      .spyOn(telemetryAPI, 'updateSettings')
      .mockResolvedValueOnce(keysSaved)
      .mockResolvedValueOnce(redactionSaved)
      .mockResolvedValueOnce(redactionReset)

    renderWithContexts(SettingsButton)
    await user.click(
      await screen.findByRole('button', { name: 'Settings (restart required)' })
    )

    const dialog = screen.getByRole('dialog', { name: 'Settings' })
    // Unsubmitted invalid edit on Startup must not block or leak into Redaction Apply.
    const hostInput = within(dialog).getByLabelText('Host')
    await user.clear(hostInput)
    expect(
      within(dialog).getByRole('button', { name: 'Apply Host' })
    ).toBeDisabled()

    await user.click(within(dialog).getByRole('tab', { name: 'Redaction' }))

    const keysInput = within(dialog).getByLabelText('Blocked key patterns')
    const valuesInput = within(dialog).getByLabelText('Blocked value patterns')
    expect(
      within(dialog).queryByRole('button', { name: 'Reset' })
    ).not.toBeInTheDocument()

    // Invalid empty-matching regex (including word boundary) disables only that row's Apply while keeping Discard enabled.
    await user.type(valuesInput, '\\b')
    expect(
      within(dialog).getByText(/Line 1: pattern matches empty text/)
    ).toBeVisible()
    expect(
      within(dialog).getByRole('button', {
        name: 'Discard Blocked value patterns changes',
      })
    ).toBeEnabled()
    expect(
      within(dialog).getByRole('button', {
        name: 'Apply Blocked value patterns',
      })
    ).toBeDisabled()

    // Plain Enter inserts newline in multiline textarea without committing. Cmd/Ctrl+Enter commits.
    await user.clear(valuesInput)
    await user.type(valuesInput, '/Users/moya{Enter}')
    expect(valuesInput).toHaveValue('/Users/moya\n')
    expect(updateSpy).not.toHaveBeenCalled()

    await user.type(keysInput, '(?i)^customer_id$')
    await user.click(
      within(dialog).getByRole('button', {
        name: 'Apply Blocked key patterns',
      })
    )

    await waitFor(() =>
      expect(updateSpy).toHaveBeenNthCalledWith(
        1,
        {
          browserPort: 8085,
          blockedKeyPatterns: ['(?i)^customer_id$'],
        },
        expect.any(AbortSignal)
      )
    )
    // Sibling dirty Blocked value patterns keeps its unapplied draft.
    expect(valuesInput).toHaveValue('/Users/moya\n')

    // Ctrl+Enter on Blocked value patterns commits that row while keeping saved key patterns.
    valuesInput.focus()
    await user.keyboard('{Control>}{Enter}{/Control}')

    await waitFor(() =>
      expect(updateSpy).toHaveBeenNthCalledWith(
        2,
        {
          browserPort: 8085,
          blockedKeyPatterns: ['(?i)^customer_id$'],
          blockedValues: ['/Users/moya'],
        },
        expect.any(AbortSignal)
      )
    )
    expect(
      await within(dialog).findByText('Settings saved.')
    ).toBeInTheDocument()

    // Reset on Redaction clears only redaction patterns immediately while preserving saved browserPort.
    await user.click(within(dialog).getByRole('button', { name: 'Reset' }))
    await waitFor(() =>
      expect(updateSpy).toHaveBeenNthCalledWith(
        3,
        { browserPort: 8085 },
        expect.any(AbortSignal)
      )
    )
  })

  it('normalizes clean-equivalent whitespace on blur and handles Viewer telemetry uncheck inline actions', async () => {
    const user = userEvent.setup()
    const withTel: SettingsSnapshot = {
      ...initialSnapshot,
      effective: { ...DEFAULTS, selfTelemetryEndpoint: 'localhost:4327' },
      saved: { selfTelemetryEndpoint: 'localhost:4327' },
      sources: {
        ...initialSnapshot.sources,
        selfTelemetryEndpoint: 'file',
      },
    }
    const clearedTel: SettingsSnapshot = {
      ...initialSnapshot,
      effective: { ...DEFAULTS, selfTelemetryEndpoint: 'localhost:4327' },
      saved: {},
      restartRequired: true,
      restartRequiredFields: ['selfTelemetryEndpoint'],
    }
    vi.spyOn(telemetryAPI, 'getSettings').mockResolvedValue(withTel)
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })
    const updateSpy = vi
      .spyOn(telemetryAPI, 'updateSettings')
      .mockResolvedValueOnce(clearedTel)

    renderWithContexts(SettingsButton)
    await user.click(await screen.findByRole('button', { name: 'Settings' }))
    const dialog = screen.getByRole('dialog', { name: 'Settings' })

    // Stray whitespace around clean host hides buttons and normalizes on blur.
    const hostInput = within(dialog).getByLabelText('Host')
    await user.clear(hostInput)
    await user.type(hostInput, '  localhost  ')
    expect(
      within(dialog).queryByRole('button', { name: 'Apply Host' })
    ).not.toBeInTheDocument()
    await user.tab()
    expect(hostInput).toHaveValue('localhost')

    // Unchecking saved Viewer telemetry hides Collector endpoint and puts Discard/Apply on the checkbox row.
    const telCheckbox = within(dialog).getByRole('checkbox', {
      name: 'Viewer telemetry',
    })
    await user.click(telCheckbox)
    expect(
      within(dialog).queryByLabelText('Collector endpoint')
    ).not.toBeInTheDocument()
    expect(
      within(dialog).getByRole('button', {
        name: 'Discard Viewer telemetry changes',
      })
    ).toBeEnabled()
    expect(
      within(dialog).getByRole('button', { name: 'Apply Viewer telemetry' })
    ).toBeEnabled()

    // Discarding restores checked + saved endpoint without saving.
    await user.click(
      within(dialog).getByRole('button', {
        name: 'Discard Viewer telemetry changes',
      })
    )
    expect(telCheckbox).toBeChecked()
    expect(within(dialog).getByLabelText('Collector endpoint')).toHaveValue(
      'localhost:4327'
    )
    expect(updateSpy).not.toHaveBeenCalled()

    // Unchecking again and applying clears selfTelemetryEndpoint cleanly.
    await user.click(telCheckbox)
    await user.click(
      within(dialog).getByRole('button', { name: 'Apply Viewer telemetry' })
    )
    await waitFor(() =>
      expect(updateSpy).toHaveBeenCalledWith({}, expect.any(AbortSignal))
    )
  })

  it('supports inline Discard/Apply, Enter, and Escape on Open browser on startup checkbox', async () => {
    const user = userEvent.setup()
    const savedOpenBrowser: SettingsSnapshot = {
      ...initialSnapshot,
      saved: { openBrowser: false },
      restartRequired: true,
      restartRequiredFields: ['openBrowser'],
    }
    vi.spyOn(telemetryAPI, 'getSettings').mockResolvedValue(initialSnapshot)
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })
    const updateSpy = vi
      .spyOn(telemetryAPI, 'updateSettings')
      .mockResolvedValueOnce(savedOpenBrowser)

    renderWithContexts(SettingsButton)
    await user.click(await screen.findByRole('button', { name: 'Settings' }))
    const dialog = screen.getByRole('dialog', { name: 'Settings' })
    const checkbox = within(dialog).getByRole('checkbox', {
      name: 'Open browser on startup',
    })

    expect(checkbox).toBeChecked()
    await user.click(checkbox)
    expect(checkbox).not.toBeChecked()

    const discardBtn = within(dialog).getByRole('button', {
      name: 'Discard Open browser on startup changes',
    })
    expect(discardBtn).toBeEnabled()
    expect(
      within(dialog).getByRole('button', {
        name: 'Apply Open browser on startup',
      })
    ).toBeEnabled()

    // Pressing Escape on the inline Discard button discards only this field without closing Settings.
    discardBtn.focus()
    await user.keyboard('{Escape}')
    expect(dialog).toBeVisible()
    expect(checkbox).toBeChecked()
    expect(checkbox).toHaveFocus()
    expect(
      within(dialog).queryByRole('button', {
        name: 'Apply Open browser on startup',
      })
    ).not.toBeInTheDocument()

    // Toggling again and pressing Enter saves openBrowser cleanly.
    await user.click(checkbox)
    checkbox.focus()
    await user.keyboard('{Enter}')
    await waitFor(() =>
      expect(updateSpy).toHaveBeenCalledWith(
        { openBrowser: false },
        expect.any(AbortSignal)
      )
    )
    expect(
      within(dialog).queryByRole('button', {
        name: 'Apply Open browser on startup',
      })
    ).not.toBeInTheDocument()
  })

  it('toggles, discards, saves, and resets Open window on startup in desktop mode', async () => {
    const user = userEvent.setup()
    window.otelDesktop = {
      restartServer: vi.fn<() => Promise<void>>().mockResolvedValue(undefined),
      onMenuAction: () => () => {},
    }

    const savedSnapshot: SettingsSnapshot = {
      ...initialSnapshot,
      saved: { openBrowser: false },
      restartRequired: true,
      restartRequiredFields: ['openBrowser'],
    }
    const resetSnapshot: SettingsSnapshot = {
      ...initialSnapshot,
      saved: {},
      restartRequired: false,
      restartRequiredFields: [],
    }
    vi.spyOn(telemetryAPI, 'getSettings').mockResolvedValue(initialSnapshot)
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
    await user.click(await screen.findByRole('button', { name: 'Settings' }))
    const dialog = screen.getByRole('dialog', { name: 'Settings' })

    const checkbox = within(dialog).getByRole('checkbox', {
      name: 'Open window on startup',
    })
    expect(checkbox).toBeVisible()
    expect(checkbox).toBeChecked()
    expect(
      within(dialog).queryByRole('checkbox', {
        name: 'Open browser on startup',
      })
    ).not.toBeInTheDocument()
    expect(
      within(dialog).queryByRole('button', { name: 'Reset' })
    ).not.toBeInTheDocument()

    // Inline Discard reverts the desktop checkbox without saving.
    await user.click(checkbox)
    expect(checkbox).not.toBeChecked()
    await user.click(
      within(dialog).getByRole('button', {
        name: 'Discard Open window on startup changes',
      })
    )
    expect(checkbox).toBeChecked()
    expect(checkbox).toHaveFocus()
    expect(updateSpy).not.toHaveBeenCalled()

    // Inline Apply persists { openBrowser: false } and exposes Reset.
    await user.click(checkbox)
    await user.click(
      within(dialog).getByRole('button', {
        name: 'Apply Open window on startup',
      })
    )
    await waitFor(() =>
      expect(updateSpy).toHaveBeenNthCalledWith(
        1,
        { openBrowser: false },
        expect.any(AbortSignal)
      )
    )
    expect(checkbox).not.toBeChecked()

    // Reset clears openBrowser back to default in desktop mode.
    await user.click(within(dialog).getByRole('button', { name: 'Reset' }))
    await waitFor(() =>
      expect(updateSpy).toHaveBeenNthCalledWith(2, {}, expect.any(AbortSignal))
    )
    expect(checkbox).toBeChecked()
    expect(
      within(dialog).queryByRole('button', { name: 'Reset' })
    ).not.toBeInTheDocument()
  })

  it('clears stale save errors when switching tabs or discarding after a save failure', async () => {
    const user = userEvent.setup()
    vi.spyOn(telemetryAPI, 'getSettings').mockResolvedValue(initialSnapshot)
    vi.spyOn(telemetryAPI, 'listDatabases').mockResolvedValue({
      managed: false,
      active: '',
      databases: [],
    })
    vi.spyOn(telemetryAPI, 'updateSettings').mockRejectedValueOnce(
      new Error('Failed to write settings file')
    )

    renderWithContexts(SettingsButton)
    await user.click(await screen.findByRole('button', { name: 'Settings' }))
    const dialog = screen.getByRole('dialog', { name: 'Settings' })

    const hostInput = within(dialog).getByLabelText('Host')
    await user.clear(hostInput)
    await user.type(hostInput, '127.0.0.1')
    await user.click(within(dialog).getByRole('button', { name: 'Apply Host' }))

    expect(await within(dialog).findByRole('alert')).toHaveTextContent(
      'Failed to write settings file'
    )

    await user.click(within(dialog).getByRole('tab', { name: 'Redaction' }))
    expect(within(dialog).queryByRole('alert')).not.toBeInTheDocument()

    await user.click(within(dialog).getByRole('tab', { name: 'Startup' }))
    expect(within(dialog).queryByRole('alert')).not.toBeInTheDocument()
  })
})
