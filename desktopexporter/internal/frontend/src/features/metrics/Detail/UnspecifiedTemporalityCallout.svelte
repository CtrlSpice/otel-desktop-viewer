<script lang="ts">
  type Props = {
    temporalityCode: number | null
  }

  let { temporalityCode }: Props = $props()

  const SPEC_URL =
    'https://github.com/open-telemetry/opentelemetry-proto/blob/main/opentelemetry/proto/metrics/v1/metrics.proto#L286'
</script>

<div class="temporality-error" role="alert">
  <div class="temporality-error__content">
    {#if temporalityCode === 0}
      <p class="temporality-error__title">
        Cannot chart metric with aggregationTemporality <span
          class="whitespace-nowrap"
        >
          0 (Unspecified)
        </span>
      </p>
      <p class="temporality-error__detail">
        OpenTelemetry forbids AGGREGATION_TEMPORALITY_UNSPECIFIED because
        datapoints cannot be interpreted as delta intervals or cumulative
        totals.
      </p>
      <a
        class="temporality-error__link"
        href={SPEC_URL}
        target="_blank"
        rel="noreferrer noopener"
      >
        OpenTelemetry metrics specification
      </a>
    {:else if temporalityCode === null}
      <p class="temporality-error__title">
        Cannot chart metric with missing aggregationTemporality
      </p>
      <p class="temporality-error__detail">
        Charting requires <span class="whitespace-nowrap">1 (Delta)</span> or
        <span class="whitespace-nowrap">2 (Cumulative)</span> aggregation temporality.
      </p>
    {:else}
      <p class="temporality-error__title">
        Cannot chart metric with aggregationTemporality <span
          class="whitespace-nowrap"
        >
          {temporalityCode} (Unknown)
        </span>
      </p>
      <p class="temporality-error__detail">
        Charting requires <span class="whitespace-nowrap">1 (Delta)</span> or
        <span class="whitespace-nowrap">2 (Cumulative)</span> aggregation temporality.
      </p>
    {/if}
  </div>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .temporality-error {
    @apply flex h-full w-full min-h-0 min-w-0 flex-col items-center overflow-y-auto px-6 py-4 text-center;
  }

  .temporality-error__content {
    @apply my-auto flex w-full max-w-md flex-col items-center gap-1.5;
  }

  .temporality-error__title {
    @apply m-0 max-w-full text-sm font-normal text-papaya tabular-nums text-balance;
  }

  .temporality-error__detail {
    @apply m-0 max-w-full text-xs font-normal text-subtle tabular-nums break-words text-balance;
  }

  .temporality-error__link {
    @apply text-xs font-normal text-subtle underline decoration-dotted underline-offset-4 hover:text-base-content;
  }

  .temporality-error__link:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: var(--focus-ring-offset);
    border-radius: 2px;
  }
</style>
