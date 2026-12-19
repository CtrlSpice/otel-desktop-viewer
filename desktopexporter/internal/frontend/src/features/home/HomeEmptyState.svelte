<script lang="ts">
  import { onMount, type Snippet } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    AiChat02Icon,
    BarChartHorizontalIcon,
    CodeIcon,
    CommandLineIcon,
    LiveStreaming02Icon,
    TestTube01Icon,
  } from '@hugeicons/core-free-icons'
  import ReadonlyCodePanel from '@/components/shared/Code/ReadonlyCodePanel.svelte'
  import PaneHeader, {
    paneTabID,
  } from '@/components/shared/Layout/PaneHeader.svelte'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import { getDataChanges } from '@/contexts/data-changes.svelte'
  import { createRead } from '@/services/reads'
  import { telemetryAPI } from '@/services/telemetry-service'

  const DEFAULT_HTTP_PORT = 4318
  const DEFAULT_GRPC_PORT = 4317

  type Protocol = 'http' | 'grpc'

  let {
    importContent,
  }: {
    importContent?: Snippet<[variant?: 'compact' | 'featured']>
  } = $props()

  const envPanelID = $props.id()
  let activeProtocol = $state<Protocol>('http')

  const configRead = createRead<{
    otlpHttpPort: number
    otlpGrpcPort?: number
  }>({ group: null })

  const httpPort = $derived(configRead.data?.otlpHttpPort ?? DEFAULT_HTTP_PORT)
  const grpcPort = $derived(
    configRead.data ? (configRead.data.otlpGrpcPort ?? null) : DEFAULT_GRPC_PORT
  )
  const protocolTabs = $derived([
    { id: 'http', label: 'HTTP' },
    ...(grpcPort !== null ? [{ id: 'grpc', label: 'gRPC' }] : []),
  ])
  const httpEndpoint = $derived(`http://localhost:${httpPort}`)
  const grpcEndpoint = $derived(
    grpcPort !== null ? `http://localhost:${grpcPort}` : null
  )
  const effectiveProtocol = $derived<Protocol>(
    activeProtocol === 'grpc' && grpcEndpoint !== null ? 'grpc' : 'http'
  )
  const envSnippet = $derived(
    effectiveProtocol === 'http' || grpcEndpoint === null
      ? `export OTEL_EXPORTER_OTLP_ENDPOINT="${httpEndpoint}"\nexport OTEL_EXPORTER_OTLP_PROTOCOL="http/protobuf"`
      : `export OTEL_EXPORTER_OTLP_ENDPOINT="${grpcEndpoint}"\nexport OTEL_EXPORTER_OTLP_PROTOCOL="grpc"`
  )

  const prompts = $derived([
    {
      label: 'Instrument this repo',
      icon: CodeIcon,
      text: `Instrument this service with OpenTelemetry and export traces, metrics, and logs over OTLP HTTP to ${httpEndpoint}.`,
    },
    {
      label: 'Send a test trace',
      icon: BarChartHorizontalIcon,
      text: `Send a sample multi-service trace with one failing span to ${httpEndpoint}/v1/traces so I can check my setup.`,
    },
    {
      label: 'Inspect with OTel',
      icon: CommandLineIcon,
      text: 'Use the otel skill to summarize what telemetry is arriving in OTel Desktop Viewer and highlight any slow or failing spans.',
    },
    {
      label: 'Import an eval run',
      icon: TestTube01Icon,
      text: 'Run my eval suite and import the results into OTel Desktop Viewer so we can compare pass rates, cost, and failing steps.',
    },
  ])

  const changes = getDataChanges()
  let seenInitialConnect = false
  let prevConnected = false

  function loadImportConfig() {
    void configRead.load(signal => telemetryAPI.getImportConfig(signal))
  }

  onMount(() => {
    loadImportConfig()
    const unsubscribeSession = changes?.subscribeSession(() => {
      loadImportConfig()
    })
    return () => {
      unsubscribeSession?.()
      configRead.cancel()
    }
  })

  $effect(() => {
    const connected = Boolean(changes?.connected)
    if (!connected) {
      prevConnected = false
      return
    }
    if (!prevConnected) {
      prevConnected = true
      if (!seenInitialConnect) {
        seenInitialConnect = true
        return
      }
      loadImportConfig()
    }
  })
</script>

<section class="home-empty" aria-label="Get started">
  <div class="home-empty__inner">
    <div class="home-empty__section">
      <div class="home-empty__header">
        <div class="home-empty__heading-row">
          <HugeiconsIcon
            icon={LiveStreaming02Icon}
            size={16}
            strokeWidth={1.5}
            class="shrink-0 text-subtle"
            aria-hidden="true"
          />
          <h2 class="home-empty__heading">Send telemetry</h2>
        </div>
        <p class="home-empty__subtitle">
          Set these environment variables in your terminal to send telemetry to
          this viewer.
        </p>
      </div>
      <div class="home-empty__code-card">
        <div class="home-empty__code-header">
          <PaneHeader
            mode="tabs"
            bare
            tabs={protocolTabs}
            activeID={effectiveProtocol}
            onSelect={id => {
              if (id === 'http' || (id === 'grpc' && grpcEndpoint !== null))
                activeProtocol = id
            }}
            tabPanelID={envPanelID}
            ariaLabel="OTLP protocol"
          />
          <ValueCopyButton
            text={envSnippet}
            label="OTLP environment variables"
            tooltip="Copy"
          />
        </div>
        <div
          id={envPanelID}
          role="tabpanel"
          aria-labelledby={paneTabID(envPanelID, effectiveProtocol)}
          class="home-empty__code-body"
        >
          <ReadonlyCodePanel
            code={envSnippet}
            ariaLabel="OTLP environment variables"
            bare
            wrap={false}
          />
        </div>
      </div>
    </div>

    <div class="home-empty__section">
      <div class="home-empty__header">
        <div class="home-empty__heading-row">
          <HugeiconsIcon
            icon={AiChat02Icon}
            size={16}
            strokeWidth={1.5}
            class="shrink-0 text-subtle"
            aria-hidden="true"
          />
          <h2 class="home-empty__heading">Ask your agent</h2>
        </div>
        <p class="home-empty__subtitle">
          Copy a prompt to instrument a service or inspect what arrives.
        </p>
      </div>
      <div class="home-empty__prompts">
        {#each prompts as prompt (prompt.label)}
          <div class="home-empty__prompt">
            <div class="home-empty__prompt-copy">
              <div class="home-empty__prompt-header">
                <HugeiconsIcon
                  icon={prompt.icon}
                  size={15}
                  strokeWidth={1.5}
                  class="shrink-0"
                  aria-hidden="true"
                />
                <span class="home-empty__prompt-label">{prompt.label}</span>
              </div>
              <p class="home-empty__prompt-text">{prompt.text}</p>
            </div>
            <ValueCopyButton
              text={prompt.text}
              label={prompt.label}
              tooltip="Copy prompt"
            />
          </div>
        {/each}
      </div>
    </div>

    {#if importContent}
      <div class="home-empty__dropzone">
        {@render importContent('featured')}
      </div>
    {/if}
  </div>
</section>

<style lang="postcss">
  @reference '../../app.css';

  .home-empty {
    @apply min-h-0 flex-1 overflow-y-auto;
    padding: 1.25rem 1.5rem 1.75rem;
  }
  .home-empty__inner {
    @apply mx-auto flex w-full flex-col;
    max-width: 44rem;
    gap: 1.5rem;
  }
  .home-empty__section {
    @apply flex min-w-0 flex-col;
    gap: 0.75rem;
  }
  .home-empty__header {
    @apply flex min-w-0 flex-col;
    gap: 0.25rem;
  }
  .home-empty__heading-row {
    @apply flex items-center gap-2;
  }
  .home-empty__heading {
    @apply font-normal text-base-content;
    font-size: var(--text-card-title);
    line-height: var(--text-card-title--line-height);
  }
  .home-empty__subtitle {
    @apply text-sm font-normal text-subtle;
  }
  .home-empty__code-card {
    @apply flex min-w-0 flex-col rounded-xl bg-base-200;
  }
  .home-empty__code-header {
    @apply flex min-w-0 items-center justify-between gap-2;
    padding: 0.5rem 0.5rem 0.25rem 0.75rem;
  }
  .home-empty__code-body {
    @apply min-w-0 overflow-x-auto;
    padding: 0.5rem 1rem 0.875rem;
  }
  .home-empty__code-card :global(.cm-editor) {
    background-color: transparent;
  }
  .home-empty__prompts {
    @apply flex flex-col gap-2.5;
  }
  .home-empty__prompt {
    @apply flex min-w-0 items-center justify-between gap-3 rounded-xl bg-base-200;
    padding: 0.875rem 0.75rem 0.875rem 1rem;
  }
  .home-empty__prompt-copy {
    @apply flex min-w-0 flex-1 flex-col;
    gap: 0.375rem;
  }
  .home-empty__prompt-header {
    @apply flex items-center gap-2 text-xs font-normal text-subtle;
  }
  .home-empty__prompt-label {
    @apply font-normal;
  }
  .home-empty__prompt-text {
    @apply text-sm font-normal text-base-content;
    line-height: 1.5;
    text-wrap: pretty;
  }
  .home-empty__dropzone {
    @apply flex min-w-0 flex-col;
  }
</style>
