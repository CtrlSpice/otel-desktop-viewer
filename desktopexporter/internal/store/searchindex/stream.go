package searchindex

import (
	"context"
	"database/sql/driver"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowbridge"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"strings"
)

// Batch-local dictionaries are populated as native records are encoded. Only
// unique dictionary rows and compact integer associations survive each Add.
// Go-owned slices allow an abandoned ingestion attempt to release everything
// without requiring native Arrow allocations to outlive the write call.
type streamCatalogue struct {
	owners, paths, values       [][]string
	links                       [][3]uint32
	ownerIDs, pathIDs, valueIDs map[string]uint32
	tokens                      *tokenStage
}

func intern(rows *[][]string, ids map[string]uint32, key string, row func() []string) uint32 {
	if id, ok := ids[key]; ok {
		return id
	}
	id := uint32(len(*rows))
	ids[key] = id
	*rows = append(*rows, row())
	return id
}

func (b *Batch) addStream(o Object) {
	if b.stream == nil {
		b.stream = &streamCatalogue{
			ownerIDs: map[string]uint32{},
			pathIDs:  map[string]uint32{},
			valueIDs: map[string]uint32{},
			tokens:   newTokenStage(),
		}
	}
	c := b.stream
	if _, ok := c.ownerIDs[o.Ref]; ok {
		return
	}
	ownerID := uint32(len(c.owners))
	c.ownerIDs[o.Ref] = ownerID
	identities := make([]string, 0, len(o.Entries))
	seen := map[[2]uint32]bool{}
	for _, e := range o.Entries {
		path := jsonText(e.Path)
		pkey := digest(o.Owner, path, e.Kind)
		vkey := entryValueIdentity(e)
		identities = append(identities, pkey+vkey)
		if !e.Attribute {
			continue
		}
		pi := intern(&c.paths, c.pathIDs, pkey, func() []string {
			return entryPathColumns(o.Owner, path, e)
		})
		vi := intern(&c.values, c.valueIDs, vkey, func() []string {
			return entryValueColumns(e)
		})
		pair := [2]uint32{pi, vi}
		if !seen[pair] {
			c.links = append(c.links, [3]uint32{ownerID, pi, vi})
			seen[pair] = true
		}
	}
	if b.streamErr != nil {
		return
	}
	if err := c.tokens.addObjectTokens(o); err != nil {
		b.streamErr = err
		return
	}
	fingerprint := ownerFingerprint(o, identities)
	c.owners = append(c.owners, []string{o.Ref, o.Signal, o.Owner, o.RootKey, o.RecordKey, o.ParentRef, o.ResourceRef, o.ScopeRef, fingerprint})
}

func dictionaryColumns(names []string, rows [][]string) *array.RecordBuilder {
	fields := make([]arrow.Field, len(names)+1)
	for i, name := range names {
		fields[i] = arrow.Field{Name: name, Type: arrow.BinaryTypes.String}
	}
	fields[len(names)] = arrow.Field{Name: "local_id", Type: arrow.PrimitiveTypes.Uint32}
	b := array.NewRecordBuilder(arrowbridge.Allocator(), arrow.NewSchema(fields, nil))
	for id, row := range rows {
		for i, v := range row {
			b.Field(i).(*array.StringBuilder).Append(v)
		}
		b.Field(len(names)).(*array.Uint32Builder).Append(uint32(id))
	}
	return b
}

func streamRegister(ctx context.Context, conn driver.Conn, name string, b *array.RecordBuilder) (func(), error) {
	record := b.NewRecordBatch()
	defer record.Release()
	fields := make([]string, record.NumCols())
	for i, f := range record.Schema().Fields() {
		kind := "varchar"
		if f.Type.ID() == arrow.UINT32 {
			kind = "uinteger"
		}
		if f.Type.ID() == arrow.BINARY {
			kind = "blob"
		}
		fields[i] = f.Name + " " + kind
	}
	exec := connection{conn}
	if _, err := exec.ExecContext(ctx, "create temp table "+name+"("+strings.Join(fields, ",")+")"); err != nil {
		return nil, err
	}
	if err := arrowbridge.Insert(ctx, conn, "insert into "+name+" select * from appended_data", record); err != nil {
		return nil, err
	}
	return func() { _, _ = exec.ExecContext(ctx, "drop table "+name) }, nil
}

func (b *Batch) writeStream(ctx context.Context, conn driver.Conn) error {
	if b.streamErr != nil {
		err := b.streamErr
		b.stream = nil
		b.contexts = nil
		b.streamErr = nil
		return err
	}
	c := b.stream
	if c == nil {
		return nil
	}
	defer func() { b.stream = nil; b.contexts = nil }()

	exec := connection{conn}
	dropAll := func() {
		for _, tbl := range []string{"stream_added_owners", "stream_new_refs"} {
			_, _ = exec.ExecContext(ctx, "drop table if exists "+tbl)
		}
	}
	dropAll()
	defer dropAll()

	owners := dictionaryColumns([]string{"ref", "signal", "owner", "root_key", "record_key", "parent_ref", "resource_ref", "scope_ref", "fingerprint"}, c.owners)
	defer owners.Release()
	releaseOwners, err := streamRegister(ctx, conn, "stream_owners", owners)
	if err != nil {
		return err
	}
	defer releaseOwners()

	for _, stmt := range []string{
		`create or replace temp table stream_new_refs as
		 select i.ref, i.local_id
		 from stream_owners i
		 where not exists (select 1 from search_owners o where o.ref = i.ref)`,
		`insert into search_owners(ref,signal,owner,root_key,record_key,parent_ref,resource_ref,scope_ref,fingerprint)
		 select i.ref,i.signal,i.owner,i.root_key,i.record_key,nullif(i.parent_ref,''),nullif(i.resource_ref,''),nullif(i.scope_ref,''),i.fingerprint
		 from stream_owners i
		 join stream_new_refs nr using(ref)
		 on conflict(ref) do nothing`,
		`create or replace temp table stream_added_owners as
		 select o.id, o.signal, o.owner, o.record_key, nr.local_id
		 from search_owners o
		 join stream_new_refs nr using(ref)`,
	} {
		if _, err := exec.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}

	if len(c.links) > 0 {
		paths := dictionaryColumns([]string{"identity", "owner", "path", "kind", "key", "key_text", "attribute_scope", "is_attribute"}, c.paths)
		defer paths.Release()
		values := dictionaryColumns([]string{"identity", "kind", "value"}, c.values)
		defer values.Release()
		links := array.NewRecordBuilder(arrowbridge.Allocator(), arrow.NewSchema([]arrow.Field{{Name: "owner_id", Type: arrow.PrimitiveTypes.Uint32}, {Name: "path_id", Type: arrow.PrimitiveTypes.Uint32}, {Name: "value_id", Type: arrow.PrimitiveTypes.Uint32}}, nil))
		defer links.Release()
		for _, link := range c.links {
			for i, v := range link {
				links.Field(i).(*array.Uint32Builder).Append(v)
			}
		}
		for i, columns := range []*array.RecordBuilder{paths, values, links} {
			release, err := streamRegister(ctx, conn, []string{"stream_paths", "stream_values", "stream_links"}[i], columns)
			if err != nil {
				return err
			}
			defer release()
		}
		if _, err := exec.ExecContext(ctx, `with
		 added_paths as materialized(insert into search_paths(identity,owner,path,kind,key,key_text,attribute_scope,is_attribute)
		 select identity,owner,path::json,kind,key,key_text,attribute_scope,is_attribute::boolean from stream_paths i where not exists(select 1 from search_paths p where p.identity=i.identity) returning id),
		 path_ids as materialized(select p.id,i.local_id from search_paths p join stream_paths i using(identity) cross join(select count(*) n from added_paths) done where done.n>=0),
		 added_values as materialized(insert into search_values(identity,kind,value)
		 select identity,kind,value from stream_values i where not exists(select 1 from search_values v where v.identity=i.identity) returning id),
		 value_ids as materialized(select v.id,i.local_id from search_values v join stream_values i using(identity) cross join(select count(*) n from added_values) done where done.n>=0)
		 insert into search_postings select o.id,p.id,v.id from stream_links l
		 join stream_added_owners o on o.local_id=l.owner_id
		 join path_ids p on p.local_id=l.path_id join value_ids v on v.local_id=l.value_id`); err != nil {
			return err
		}
	}

	return c.tokens.write(ctx, exec, "stream_added_owners", true)
}
