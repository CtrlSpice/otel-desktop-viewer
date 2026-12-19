# Home

## Pixel Lulu

The retained pixel Lulu artwork uses the canonical `64x64` telescope sprite from
[CtrlSpice/lulu](https://github.com/CtrlSpice/lulu/tree/main/studio/otel-desktop-viewer)
(`CtrlSpice/lulu/studio/otel-desktop-viewer`), dedicated to the public domain
under [CC0 1.0](https://creativecommons.org/publicdomain/zero/1.0/).
`assets/images/lulu-telescope-frame-a-64.png` and
`assets/images/lulu-telescope-frame-b-64.png` retain the two source frames.
`Lulu.svelte` renders both frames inside an inline SVG using the trimmed `58:45`
`viewBox` (`viewBox="3 11 58 45"`) with `image-rendering: pixelated`, alternating
at `1.5 fps` (`670ms` per frame over a `1340ms` `steps(1, end)` CSS loop). Under
`prefers-reduced-motion: reduce`, the animation stops so Frame A stays visible
and Frame B stays hidden. Day/Night and season changes never reverse or recolour
Lulu.
Lulu Axol'Otel was created for OTel Desktop Viewer. The original painting is by
[Chelsey Bateson](https://cbatesonart.artstation.com/). It is a separate artwork
and is not covered by the pixel sprite's CC0 dedication.

## Discovery layout

Home opens with its left Services drawer visible by default and a collapsible
Overview shelf toggled from the navigation bar using the shared overview
preference (`odv.overviewOpen`).

Inside the Overview card, Pixel Lulu (`76px` by `59px`) sits beside the
`OTel Desktop Viewer` heading, with the fixed subtitle “We have OpenTelemetry at
home” aligned to Lulu's left edge underneath. Beside it, the shared
`OverviewBubbleChart` renders a beeswarm timeline of service buckets with a
clickable service legend (plain click isolates or restores, Cmd/Ctrl toggles
additively), horizontal drag-to-zoom range selection, coral error rings, and
hover/focus tooltips showing trace, metric datapoint, log, and error counts.

The left sidebar lists `Services [N]` using `ServiceCard` rows (colour dot and
picker, counts, last-seen date, error badge, pagination) above collapsible
`Ingestion issues`. When telemetry is present, the compact file import dropzone
renders inside the Overview card (or in the sidebar when Overview is collapsed).

When the database is empty with no active search, the Overview band renders a
full-lane hero card with Pixel Lulu (`116px` by `90px`), `OTel Desktop Viewer`,
and `We have OpenTelemetry at home`. When there are also no ingestion issues (and
no `#ingestion-issues` hash), Home hides the empty sidebar, `Service map`
header, and Details pane so `HomeEmptyState` fills the main pane directly with
HTTP and gRPC environment variable tabs, four stacked starter prompt cards, and
the flat featured file import dropzone. If ingestion issues exist on an empty
store, the sidebar and `Service map` frame return while keeping strictly one
`ImportFiles` instance mounted on Home at any time.

The main pane renders a deterministic layered DAG service map with compact
service pills, cubic Bezier edges, a `Left to right` / `Top to bottom`
orientation switcher (`odv.serviceMapOrientation`), persisted pointer drag
offsets for connected nodes (`odv.serviceMapOffsets`), `Fit view` (preserves
offsets), `Reset` (clears offsets and refits), and a `Standalone [N]` shelf for
unconnected services. Hovering or filtering a service spotlights it across the
Overview chart, Services list, and Service map together.

After a successful refresh or search/time-range change, service inspection
follows the same identity when it is still present. Connection inspection
returns to its source service (or the first available service if the source is
absent). Reopen a connection from the refreshed map to inspect its current
totals and records.

The right-hand Details pane shows matching records with shared Traces, Metrics,
and Logs tabs and known matching-record counts. Selecting a service updates the
matching records, and record cards navigate to their native signal workspace.
