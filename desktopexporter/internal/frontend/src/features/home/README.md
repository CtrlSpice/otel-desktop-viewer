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

Home's left pane contains Getting started, the file-drop box, Storage and
Ingestion issues. The dotted box matches the terminals' width and uses a neutral
border colour. It has a fixed 80px height, centred content and a 2px dotted
outline. Pixel Lulu and the OTel Desktop Viewer wordmark form the sidebar header.
The fixed subtitle “We have OpenTelemetry at home” appears beneath the wordmark,
aligned with its left edge, in regular 12px Subtle text with a 16px line-height.
It wraps naturally. The title and subtitle form one closely spaced
block, with 56px-wide Lulu vertically centred beside both lines and a 12px gap.
The import box sits 12px below the subtitle, followed by the borderless
panel-surface exporter and test-trace cards in the same scrollable guide. Major
groups have 16px gaps, and each instruction section groups its heading,
description and code with 8px gaps. The scrollable guide has no horizontal
padding, so the import box and setup instructions use the pane's full content
width.
Shell snippets use explicit backslash continuations and native horizontal
scrolling rather than soft wrapping. Copy retains the executable command text.
The box opens the multi-file telemetry and evaluation picker and says “Drop
telemetry JSON files here or anywhere on the screen.” File and Harbor folder
dropping work across the app.
Getting started retains its accessible section name and stays open as the primary
section of the resizable stack. The main pane contains the Service map, with each service
represented once and recorded cross-service parent/child connections drawn as
edges. Selecting a node keeps the map layout stable and shows matching records
in Details.
After a successful refresh or search/time-range change, service inspection follows
the same identity when it is still present. Connection inspection returns to its
source service (or the first available service if the source is absent). Reopen a
connection from the refreshed map to inspect its current totals and records.

The HTTP and gRPC setup snippets use the receiver ports advertised by the running
viewer. If configuration is unavailable, the guide labels the standard fallback
port explicitly. The test-trace command uses the configured HTTP receiver port.

Storage identifies DuckDB on-disk storage, current usage and configured
retention limit. The default cap is 2 GiB;
`--db-max-size 0` explicitly disables size-based retention.

Service cards use three shared card rows: service name and right-aligned Error
dot/count, then comma-separated trace, metric and log counts, then Last seen.
The lower rows align with the service name. The error total adds
error spans and error/fatal logs, with the breakdown on hover and in its accessible
label. Each service keeps a decorative assigned-colour dot before its name.
The right-hand Details pane contains matching records. Its single header row
offers shared Traces, Metrics and Logs tabs with known matching-record counts.
These tabs share the full header width evenly.
Tabs use the shared 4px choice gap. Service map view buttons use 32px targets
with the shared 2px icon-control gap.
The redundant visible Telemetry label is omitted; the section retains its
accessible name.
Choices switch immediately; arrow, Home and End keys navigate available signals.
Each signal retains independent pages and scroll positions. Telemetry remembers
its 25/50/100 page-size preference, defaulting to 25.
Selecting a service updates the matching records;
record cards still navigate to their native signal workspace.
