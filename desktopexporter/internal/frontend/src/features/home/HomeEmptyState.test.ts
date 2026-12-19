// @vitest-environment jsdom
import { createRawSnippet } from 'svelte'
import { vi, afterEach, beforeEach, describe, expect, it } from 'vitest'
import { render, screen, waitFor } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import HomeEmptyState from './HomeEmptyState.svelte'
import * as dataChangesModule from '@/contexts/data-changes.svelte'
import { telemetryAPI } from '@/services/telemetry-service'
import { copyText } from '@/utils/clipboard'

vi.mock('@/utils/clipboard', () => ({ copyText: vi.fn() }))

beforeEach(() => {
  vi.mocked(copyText).mockReset().mockResolvedValue()
})

afterEach(() => {
  vi.restoreAllMocks()
})

describe('HomeEmptyState', () => {
  it('loads live OTLP ports, switches HTTP and gRPC snippets, interpolates prompts, and copies values', async () => {
    vi.spyOn(telemetryAPI, 'getImportConfig').mockResolvedValue({
      otlpHttpPort: 54318,
      otlpGrpcPort: 54317,
    })

    const receivedVariants: Array<string | undefined> = []
    const importContent = createRawSnippet<[variant?: 'compact' | 'featured']>(
      getVariant => {
        receivedVariants.push(getVariant?.())
        return {
          render: () =>
            '<div data-testid="featured-import">Dropzone slot</div>',
        }
      }
    )

    render(HomeEmptyState, { importContent })

    const region = screen.getByRole('region', { name: 'Get started' })
    expect(region).toBeInTheDocument()

    const expectedHttpEnv =
      'export OTEL_EXPORTER_OTLP_ENDPOINT="http://localhost:54318"\nexport OTEL_EXPORTER_OTLP_PROTOCOL="http/protobuf"'
    const expectedGrpcEnv =
      'export OTEL_EXPORTER_OTLP_ENDPOINT="http://localhost:54317"\nexport OTEL_EXPORTER_OTLP_PROTOCOL="grpc"'

    await waitFor(() => {
      expect(
        screen.getByRole('textbox', {
          name: 'OTLP environment variables',
        })
      ).toHaveTextContent(
        'export OTEL_EXPORTER_OTLP_ENDPOINT="http://localhost:54318"'
      )
    })

    expect(receivedVariants).toEqual(['featured'])
    expect(screen.getByTestId('featured-import')).toBeInTheDocument()

    await userEvent.click(
      screen.getByRole('button', { name: 'Copy OTLP environment variables' })
    )
    expect(copyText).toHaveBeenLastCalledWith(expectedHttpEnv)

    await userEvent.click(screen.getByRole('tab', { name: 'gRPC' }))
    await waitFor(() => {
      expect(
        screen.getByRole('textbox', {
          name: 'OTLP environment variables',
        })
      ).toHaveTextContent(
        'export OTEL_EXPORTER_OTLP_ENDPOINT="http://localhost:54317"'
      )
    })
    await userEvent.click(
      screen.getByRole('button', { name: 'Copy OTLP environment variables' })
    )
    expect(copyText).toHaveBeenLastCalledWith(expectedGrpcEnv)

    const expectedInstrumentPrompt =
      'Instrument this service with OpenTelemetry and export traces, metrics, and logs over OTLP HTTP to http://localhost:54318.'
    const expectedTestTracePrompt =
      'Send a sample multi-service trace with one failing span to http://localhost:54318/v1/traces so I can check my setup.'
    const expectedInspectPrompt =
      'Use the otel skill to summarize what telemetry is arriving in OTel Desktop Viewer and highlight any slow or failing spans.'
    const expectedEvalPrompt =
      'Run my eval suite and import the results into OTel Desktop Viewer so we can compare pass rates, cost, and failing steps.'

    expect(screen.getByText(expectedInstrumentPrompt)).toBeInTheDocument()
    expect(screen.getByText(expectedTestTracePrompt)).toBeInTheDocument()
    expect(screen.getByText(expectedInspectPrompt)).toBeInTheDocument()
    expect(screen.getByText(expectedEvalPrompt)).toBeInTheDocument()

    await userEvent.click(
      screen.getByRole('button', { name: 'Copy Instrument this repo' })
    )
    expect(copyText).toHaveBeenLastCalledWith(expectedInstrumentPrompt)

    await userEvent.click(
      screen.getByRole('button', { name: 'Copy Send a test trace' })
    )
    expect(copyText).toHaveBeenLastCalledWith(expectedTestTracePrompt)

    await userEvent.click(
      screen.getByRole('button', { name: 'Copy Inspect with OTel' })
    )
    expect(copyText).toHaveBeenLastCalledWith(expectedInspectPrompt)

    await userEvent.click(
      screen.getByRole('button', { name: 'Copy Import an eval run' })
    )
    expect(copyText).toHaveBeenLastCalledWith(expectedEvalPrompt)
  })

  it('falls back to default OTLP ports when import config fails', async () => {
    vi.spyOn(telemetryAPI, 'getImportConfig').mockRejectedValue(
      new Error('unavailable')
    )

    render(HomeEmptyState)

    await waitFor(() => {
      expect(telemetryAPI.getImportConfig).toHaveBeenCalledTimes(1)
    })
    expect(
      screen.getByRole('textbox', {
        name: 'OTLP environment variables',
      })
    ).toHaveTextContent(
      'export OTEL_EXPORTER_OTLP_ENDPOINT="http://localhost:4318"'
    )
    await userEvent.click(screen.getByRole('tab', { name: 'gRPC' }))
    expect(
      screen.getByRole('textbox', {
        name: 'OTLP environment variables',
      })
    ).toHaveTextContent(
      'export OTEL_EXPORTER_OTLP_ENDPOINT="http://localhost:4317"'
    )
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('hides the gRPC tab when import config succeeds without an OTLP gRPC port', async () => {
    vi.spyOn(telemetryAPI, 'getImportConfig').mockResolvedValue({
      otlpHttpPort: 54318,
    })

    render(HomeEmptyState)

    await waitFor(() => {
      expect(
        screen.getByRole('textbox', {
          name: 'OTLP environment variables',
        })
      ).toHaveTextContent(
        'export OTEL_EXPORTER_OTLP_ENDPOINT="http://localhost:54318"'
      )
    })
    expect(screen.getByRole('tab', { name: 'HTTP' })).toBeInTheDocument()
    expect(screen.queryByRole('tab', { name: 'gRPC' })).toBeNull()
  })

  it('reloads OTLP ports when notifySessionChanged fires without remounting', async () => {
    const sessionListeners = new Set<() => void>()
    const mockChanges = {
      live: false,
      connected: true,
      sessionKey: 0,
      setLive: vi.fn(),
      subscribe: () => () => true,
      subscribeLive: () => () => true,
      subscribeSession(listener: () => void) {
        sessionListeners.add(listener)
        return () => sessionListeners.delete(listener)
      },
      refreshViews: vi.fn(),
      notifySessionChanged() {
        for (const listener of sessionListeners) listener()
      },
    }
    vi.spyOn(dataChangesModule, 'getDataChanges').mockReturnValue(mockChanges)
    const getImportConfig = vi
      .spyOn(telemetryAPI, 'getImportConfig')
      .mockResolvedValueOnce({ otlpHttpPort: 4318, otlpGrpcPort: 4317 })
      .mockResolvedValueOnce({ otlpHttpPort: 54328, otlpGrpcPort: 54327 })

    render(HomeEmptyState)

    await waitFor(() => {
      expect(
        screen.getByRole('textbox', { name: 'OTLP environment variables' })
      ).toHaveTextContent('http://localhost:4318')
    })
    expect(
      screen.getByText(
        'Send a sample multi-service trace with one failing span to http://localhost:4318/v1/traces so I can check my setup.'
      )
    ).toBeInTheDocument()

    mockChanges.notifySessionChanged()

    await waitFor(() => {
      expect(getImportConfig).toHaveBeenCalledTimes(2)
      expect(
        screen.getByRole('textbox', { name: 'OTLP environment variables' })
      ).toHaveTextContent('http://localhost:54328')
    })
    expect(
      screen.getByText(
        'Send a sample multi-service trace with one failing span to http://localhost:54328/v1/traces so I can check my setup.'
      )
    ).toBeInTheDocument()

    await userEvent.click(screen.getByRole('tab', { name: 'gRPC' }))
    expect(
      screen.getByRole('textbox', { name: 'OTLP environment variables' })
    ).toHaveTextContent('http://localhost:54327')
  })
})
