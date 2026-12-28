package searchindex

import (
	"context"
	"database/sql/driver"

	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/duckdb/duckdb-go/v2"
	"github.com/google/uuid"
)

// ResourceContext holds a pre-encoded resource owner ready for deduplicated batch registration.
type ResourceContext struct {
	ID         duckdb.UUID
	SchemaURL  string
	Attributes []byte
	Entries    []Entry
}

// ScopeContext holds a pre-encoded instrumentation scope owner ready for deduplicated batch registration.
type ScopeContext struct {
	ID        duckdb.UUID
	Name      string
	Version   string
	SchemaURL string
	Entries   []Entry
}

// Batch contains only rows selected by one native append pass. A failed pass
// discards it; Write runs after the final appender close in that transaction.
type Batch struct {
	stream    *streamCatalogue
	streamErr error
	contexts  map[string]bool
	services  []serviceResource
}

// AddNativeDocument indexes a Variant column including its root scalar, null, or
// empty-container identity so mutable Evals owners detect root-level updates.
func (o *Object) AddNativeDocument(root string, raw []byte) error {
	return o.addNative(root, raw, true)
}

func (o *Object) addNative(root string, raw []byte, includeRoot bool) error {
	metadata, err := pv.NewMetadata(raw)
	if err != nil {
		return err
	}
	value, err := pv.NewWithMetadata(metadata, raw[metadata.SizeBytes():])
	if err != nil {
		return err
	}
	_, _, err = o.walkNativeRoot(value, []any{root}, "", includeRoot)
	return err
}

// RegisterContexts records resource and scope owners once per batch without
// mutating caller-owned Entry slices or re-parsing Variant bytes.
func (b *Batch) RegisterContexts(res ResourceContext, scope ScopeContext) (string, string) {
	if b.contexts == nil {
		b.contexts = map[string]bool{}
	}
	resKey := uuid.UUID(res.ID).String()
	resRef := "resource:" + resKey
	if !b.contexts[resRef] {
		entries := make([]Entry, len(res.Entries), len(res.Entries)+1)
		copy(entries, res.Entries)
		o := Object{Ref: resRef, Owner: "resource", RecordKey: resKey, Entries: entries}
		name, namespace := missingDigest, emptyStringDigest
		for _, entry := range res.Entries {
			var attrKey string
			if entry.PathLen == 2 && entry.Path0 == "attributes" {
				attrKey = entry.Path1
			} else if entry.PathLen == 0 && len(entry.Path) == 2 && entry.Path[0] == "attributes" {
				s, ok := entry.Path[1].(string)
				if !ok {
					continue
				}
				attrKey = s
			} else {
				continue
			}
			switch attrKey {
			case "service.name":
				name = entryValueIdentity(entry)
			case "service.namespace":
				namespace = entryValueIdentity(entry)
			}
		}
		b.services = append(b.services, serviceResource{resKey, digest(name, namespace), res.Attributes})
		o.AddStringField("schemaUrl", res.SchemaURL)
		b.addStream(o)
		b.contexts[resRef] = true
	}

	scopeKey := uuid.UUID(scope.ID).String()
	scopeRef := "scope:" + scopeKey
	if !b.contexts[scopeRef] {
		entries := make([]Entry, len(scope.Entries), len(scope.Entries)+3)
		copy(entries, scope.Entries)
		o := Object{Ref: scopeRef, Owner: "scope", RecordKey: scopeKey, Entries: entries}
		o.AddStringField("name", scope.Name)
		o.AddStringField("schemaUrl", scope.SchemaURL)
		o.AddStringField("version", scope.Version)
		b.addStream(o)
		b.contexts[scopeRef] = true
	}
	return resRef, scopeRef
}

func (b *Batch) Add(o Object) { o.NewOwner = true; b.addStream(o) }
func (b *Batch) Write(ctx context.Context, conn driver.Conn) error {
	if err := b.writeStream(ctx, conn); err != nil {
		return err
	}
	return b.writeServices(ctx, conn)
}
