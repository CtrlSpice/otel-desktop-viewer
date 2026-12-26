package nested

import (
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/ingest"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/duckdb/duckdb-go/v2"
)

// A received metric owns its descriptor and points. RootKey groups received
// records under their logical metric without replacing earlier descriptors.
func catalogueMetric(b *searchindex.Batch, metric, record duckdb.UUID, entries []searchindex.Entry, res searchindex.ResourceContext, scope searchindex.ScopeContext, name, description, unit string) {
	r, s := b.RegisterContexts(res, scope)
	key := ingest.FormatUUID(record)
	meta := make([]searchindex.Entry, len(entries), len(entries)+3)
	copy(meta, entries)
	o := searchindex.Object{
		Ref:         "metric:record:" + key,
		Signal:      "metric",
		Owner:       "metric",
		RootKey:     ingest.FormatUUID(metric),
		RecordKey:   key,
		ResourceRef: r,
		ScopeRef:    s,
		Entries:     meta,
	}
	o.AddStringField("name", name)
	o.AddStringField("description", description)
	o.AddStringField("unit", unit)
	b.Add(o)
}

func cataloguePoint(b *searchindex.Batch, metric, record, point duckdb.UUID, entries []searchindex.Entry, res searchindex.ResourceContext, scope searchindex.ScopeContext) {
	r, s := b.RegisterContexts(res, scope)
	key := ingest.FormatUUID(point)
	o := searchindex.Object{
		Ref:         "metric:datapoint:" + key,
		Signal:      "metric",
		Owner:       "datapoint",
		RootKey:     ingest.FormatUUID(metric),
		RecordKey:   key,
		ParentRef:   "metric:record:" + ingest.FormatUUID(record),
		ResourceRef: r,
		ScopeRef:    s,
		Entries:     entries,
	}
	b.Add(o)
}

func catalogueExemplar(b *searchindex.Batch, metric, point, exemplar duckdb.UUID, entries []searchindex.Entry) {
	key := ingest.FormatUUID(exemplar)
	o := searchindex.Object{
		Ref:       "metric:exemplar:" + key,
		Signal:    "metric",
		Owner:     "exemplar",
		RootKey:   ingest.FormatUUID(metric),
		RecordKey: key,
		ParentRef: "metric:datapoint:" + ingest.FormatUUID(point),
		Entries:   entries,
	}
	b.Add(o)
}
