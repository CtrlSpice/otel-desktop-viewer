// @vitest-environment jsdom
import { createRawSnippet } from 'svelte'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import HomeEmptyState from './HomeEmptyState.svelte'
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
  it('loads live OTLP ports, interpolates prompts, and copies values', async () => {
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

    await waitFor(() => {
      expect(screen.getByText('http://localhost:54318')).toBeInTheDocument()
      expect(screen.getByText('http://localhost:54317')).toBeInTheDocument()
    })

    expect(receivedVariants).toEqual(['featured'])
    expect(screen.getByTestId('featured-import')).toBeInTheDocument()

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
      screen.getByRole('button', { name: 'Copy OTLP HTTP endpoint' })
    )
    expect(copyText).toHaveBeenLastCalledWith('http://localhost:54318')

    await userEvent.click(
      screen.getByRole('button', { name: 'Copy OTLP gRPC endpoint' })
    )
    expect(copyText).toHaveBeenLastCalledWith('http://localhost:54317')

    await userEvent.click(
      screen.getByRole('button', { name: 'Copy OTLP env variables' })
    )
    expect(copyText).toHaveBeenLastCalledWith(
      'export OTEL_EXPORTER_OTLP_ENDPOINT="http://localhost:54318"\nexport OTEL_EXPORTER_OTLP_PROTOCOL="http/protobuf"'
    )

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
    expect(screen.getByText('http://localhost:4318')).toBeInTheDocument()
    expect(screen.getByText('http://localhost:4317')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).toBeNull()
  })
})
