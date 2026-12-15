<script module lang="ts">
  import frameA from '@/assets/images/lulu-telescope-frame-a-64.png?inline'
  import frameB from '@/assets/images/lulu-telescope-frame-b-64.png?inline'
</script>

<!-- Pixel Lulu, CC0-1.0. Source and character credits are in README.md. -->
<svg
  class="lulu"
  viewBox="3 11 58 45"
  role="img"
  aria-label="Lulu the axolotl peering through a telescope"
  xmlns="http://www.w3.org/2000/svg"
>
  <image class="lulu-frame lulu-frame-a" href={frameA} width="64" height="64" />
  <image class="lulu-frame lulu-frame-b" href={frameB} width="64" height="64" />
</svg>

<style>
  .lulu {
    display: block;
    width: 100%;
    height: 100%;
    stroke: none;
  }

  .lulu-frame {
    image-rendering: pixelated;
  }

  .lulu-frame-a {
    animation: lulu-frame-a 1340ms steps(1, end) infinite;
  }

  .lulu-frame-b {
    opacity: 0;
    animation: lulu-frame-b 1340ms steps(1, end) infinite;
  }

  @keyframes lulu-frame-a {
    0%,
    100% {
      opacity: 1;
    }
    50% {
      opacity: 0;
    }
  }

  @keyframes lulu-frame-b {
    0%,
    100% {
      opacity: 0;
    }
    50% {
      opacity: 1;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .lulu-frame-a {
      animation: none;
      opacity: 1;
    }

    .lulu-frame-b {
      animation: none;
      opacity: 0;
    }
  }
</style>
