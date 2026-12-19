<script lang="ts">
  import { onMount, type Snippet } from 'svelte'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import { createRead } from '@/services/reads'
  import { telemetryAPI } from '@/services/telemetry-service'

  const DEFAULT_HTTP_PORT = 4318
  const DEFAULT_GRPC_PORT = 4317

  let {
    importContent,
  }: {
    importContent?: Snippet<[variant?: 'compact' | 'featured']>
  } = $props()

  const configRead = createRead<{
    otlpHttpPort: number
    otlpGrpcPort?: number
  }>({ group: null })

  const httpPort = $derived(configRead.data?.otlpHttpPort ?? DEFAULT_HTTP_PORT)
  const grpcPort = $derived(configRead.data?.otlpGrpcPort ?? DEFAULT_GRPC_PORT)
  const httpEndpoint = $derived(`http://localhost:${httpPort}`)
  const grpcEndpoint = $derived(`http://localhost:${grpcPort}`)
  const envSnippet = $derived(
    `export OTEL_EXPORTER_OTLP_ENDPOINT="${httpEndpoint}"\nexport OTEL_EXPORTER_OTLP_PROTOCOL="http/protobuf"`
  )

  const prompts = $derived([
    {
      label: 'Instrument this repo',
      text: `Instrument this service with OpenTelemetry and export traces, metrics, and logs over OTLP HTTP to ${httpEndpoint}.`,
    },
    {
      label: 'Send a test trace',
      text: `Send a sample multi-service trace with one failing span to ${httpEndpoint}/v1/traces so I can check my setup.`,
    },
    {
      label: 'Inspect with OTel',
      text: 'Use the otel skill to summarize what telemetry is arriving in OTel Desktop Viewer and highlight any slow or failing spans.',
    },
    {
      label: 'Import an eval run',
      text: 'Run my eval suite and import the results into OTel Desktop Viewer so we can compare pass rates, cost, and failing steps.',
    },
  ])

  onMount(() => {
    void configRead.load(signal => telemetryAPI.getImportConfig(signal))
  })
</script>

<section class="home-empty" aria-label="Get started">
  <div class="home-empty__inner">
    <div class="home-empty__section">
      <div class="home-empty__header">
        <div class="home-empty__heading-row">
          <span class="home-empty__dot" aria-hidden="true"></span>
          <h2 class="home-empty__heading">Send telemetry</h2>
        </div>
      </div>
      <div class="home-empty__receiver">
        <div class="home-empty__chip">
          <span class="home-empty__chip-pair">
            <span class="home-empty__chip-label">OTLP HTTP</span>
            <span class="text-subtle" aria-hidden="true">·</span>
            <code class="home-empty__endpoint">{httpEndpoint}</code>
          </span>
          <ValueCopyButton
            text={httpEndpoint}
            label="OTLP HTTP endpoint"
            tooltip="Copy endpoint"
          />
        </div>
        <div class="home-empty__chip">
          <span class="home-empty__chip-pair">
            <span class="home-empty__chip-label">OTLP gRPC</span>
            <span class="text-subtle" aria-hidden="true">·</span>
            <code class="home-empty__endpoint">{grpcEndpoint}</code>
          </span>
          <ValueCopyButton
            text={grpcEndpoint}
            label="OTLP gRPC endpoint"
            tooltip="Copy endpoint"
          />
        </div>
        <div class="home-empty__chip">
          <span class="home-empty__chip-label home-empty__chip-label--action">
            Copy env
          </span>
          <ValueCopyButton
            text={envSnippet}
            label="OTLP env variables"
            tooltip="Copy env"
          />
        </div>
      </div>
    </div>

    <div class="home-empty__section">
      <div class="home-empty__header">
        <h2 class="home-empty__heading">Ask your agent</h2>
        <p class="home-empty__subtitle">
          Copy a prompt to instrument a service or inspect what arrives.
        </p>
      </div>
      <div class="home-empty__prompts">
        {#each prompts as prompt (prompt.label)}
          <div class="home-empty__prompt">
            <div class="home-empty__prompt-copy">
              <span class="home-empty__prompt-label">{prompt.label}</span>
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
    container-type: inline-size;
    padding: 1.25rem 1.5rem 1.75rem;
  }
  .home-empty__inner {
    @apply mx-auto flex w-full flex-col;
    max-width: 52rem;
    gap: 1.25rem;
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
  .home-empty__dot {
    @apply size-2 shrink-0 rounded-full bg-primary;
  }
  .home-empty__heading {
    @apply font-normal text-base-content;
    font-size: var(--text-card-title);
    line-height: var(--text-card-title--line-height);
  }
  .home-empty__subtitle {
    @apply text-sm font-normal text-subtle;
  }
  .home-empty__receiver {
    @apply flex flex-wrap items-center gap-2;
  }
  .home-empty__chip {
    @apply inline-flex min-w-0 items-center gap-2 rounded-xl bg-base-200;
    padding: 0.25rem 0.25rem 0.25rem 0.75rem;
  }
  .home-empty__chip-pair {
    @apply inline-flex min-w-0 items-center gap-1.5;
  }
  .home-empty__chip-label {
    @apply shrink-0 text-xs font-normal text-subtle;
  }
  .home-empty__chip-label--action {
    @apply text-base-content;
  }
  .home-empty__endpoint {
    @apply min-w-0 truncate font-mono text-xs font-normal text-base-content tabular-nums;
  }
  .home-empty__prompts {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 0.5rem;
  }
  @container (width >= 38rem) {
    .home-empty__prompts {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  .home-empty__prompt {
    @apply flex h-full min-w-0 items-start justify-between gap-3 rounded-xl bg-base-200;
    padding: 0.75rem 0.5rem 0.75rem 1rem;
  }
  .home-empty__prompt-copy {
    @apply flex min-w-0 flex-1 flex-col;
    gap: 0.125rem;
  }
  .home-empty__prompt-label {
    @apply text-sm font-normal text-base-content;
  }
  .home-empty__prompt-text {
    @apply text-xs font-normal text-subtle;
    text-wrap: pretty;
  }
  .home-empty__dropzone {
    @apply flex min-w-0 flex-col;
  }
</style>
