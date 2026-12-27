package searchindex

import (
	"context"
	"database/sql/driver"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowbridge"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"strings"
)

type valDigestKey struct {
	kind, value string
}

// Batch-local dictionaries are populated as native records are encoded. Only
// unique dictionary rows and compact integer associations survive each Add.
// Go-owned slices allow an abandoned ingestion attempt to release everything
// without requiring native Arrow allocations to outlive the write call.
type streamCatalogue struct {
	owners                      []ownerRow
	paths                       []pathRow
	values                      []valueRow
	links                       [][3]uint32
	ownerIDs, pathIDs, valueIDs map[string]uint32
	pathMemo                    pathMemo
	valDigestMemo               map[valDigestKey]string
	seen                        map[[2]uint32]struct{}
	identities                  [][2]string
	tokens                      *tokenStage
}

func (c *streamCatalogue) internPath(pkey, owner, path string, e Entry) uint32 {
	if id, ok := c.pathIDs[pkey]; ok {
		return id
	}
	id := uint32(len(c.paths))
	c.pathIDs[pkey] = id
	c.paths = append(c.paths, buildPathRow(pkey, owner, path, e))
	return id
}

func (c *streamCatalogue) internValue(vkey string, e Entry) uint32 {
	if id, ok := c.valueIDs[vkey]; ok {
		return id
	}
	id := uint32(len(c.values))
	c.valueIDs[vkey] = id
	c.values = append(c.values, buildValueRow(vkey, e))
	return id
}

func (c *streamCatalogue) resolveStreamPath1(owner, p0 string, e Entry) (pkey string, pathID uint32) {
	k := pathKey1{owner: owner, p0: p0, kind: e.Kind}
	entry, hit := c.pathMemo.m1[k]
	if !hit {
		path := jsonText1(p0)
		entry = pathMemoEntry{path: path, pkey: digest(owner, path, e.Kind)}
		if c.pathMemo.m1 == nil {
			c.pathMemo.m1 = map[pathKey1]pathMemoEntry{}
		}
		if e.Attribute {
			entry.localID = c.internPath(entry.pkey, owner, path, e)
			entry.hasLocal = true
		}
		c.pathMemo.m1[k] = entry
		return entry.pkey, entry.localID
	}
	if e.Attribute && !entry.hasLocal {
		entry.localID = c.internPath(entry.pkey, owner, entry.path, e)
		entry.hasLocal = true
		c.pathMemo.m1[k] = entry
	}
	return entry.pkey, entry.localID
}

func (c *streamCatalogue) resolveStreamPath2(owner, p0, p1 string, e Entry) (pkey string, pathID uint32) {
	k := pathKey2{owner: owner, p0: p0, p1: p1, kind: e.Kind}
	entry, hit := c.pathMemo.m2[k]
	if !hit {
		path := jsonText2(p0, p1)
		entry = pathMemoEntry{path: path, pkey: digest(owner, path, e.Kind)}
		if c.pathMemo.m2 == nil {
			c.pathMemo.m2 = map[pathKey2]pathMemoEntry{}
		}
		if e.Attribute {
			entry.localID = c.internPath(entry.pkey, owner, path, e)
			entry.hasLocal = true
		}
		c.pathMemo.m2[k] = entry
		return entry.pkey, entry.localID
	}
	if e.Attribute && !entry.hasLocal {
		entry.localID = c.internPath(entry.pkey, owner, entry.path, e)
		entry.hasLocal = true
		c.pathMemo.m2[k] = entry
	}
	return entry.pkey, entry.localID
}

func (c *streamCatalogue) resolveStreamPath(owner string, e Entry) (pkey string, pathID uint32) {
	switch e.PathLen {
	case 1:
		return c.resolveStreamPath1(owner, e.Path0, e)
	case 2:
		return c.resolveStreamPath2(owner, e.Path0, e.Path1, e)
	}
	switch len(e.Path) {
	case 1:
		if p0, ok := e.Path[0].(string); ok {
			return c.resolveStreamPath1(owner, p0, e)
		}
	case 2:
		if p0, ok0 := e.Path[0].(string); ok0 {
			if p1, ok1 := e.Path[1].(string); ok1 {
				return c.resolveStreamPath2(owner, p0, p1, e)
			}
		}
	}
	path := jsonText(e.Path)
	pkey = digest(owner, path, e.Kind)
	if e.Attribute {
		pathID = c.internPath(pkey, owner, path, e)
	}
	return pkey, pathID
}

func (c *streamCatalogue) resolveValueIdentity(e Entry) string {
	if e.NativeIdentity != "" {
		return e.NativeIdentity
	}
	switch e.Kind {
	case "empty":
		return emptyDigest
	case "string":
		if e.Text == "" {
			return emptyStringDigest
		}
	case "bool":
		switch e.Text {
		case "true":
			return trueBoolDigest
		case "false":
			return falseBoolDigest
		}
	}
	value := e.Text
	if len(value) <= 64 {
		k := valDigestKey{kind: e.Kind, value: value}
		if hit, ok := c.valDigestMemo[k]; ok {
			return hit
		}
		vkey := digest(e.Kind, value)
		if len(c.valDigestMemo) < 1024 {
			c.valDigestMemo[k] = vkey
		}
		return vkey
	}
	return digest(e.Kind, value)
}

func (b *Batch) addStream(o Object) {
	if b.stream == nil {
		b.stream = &streamCatalogue{
			ownerIDs:      map[string]uint32{},
			pathIDs:       map[string]uint32{},
			valueIDs:      map[string]uint32{},
			valDigestMemo: map[valDigestKey]string{},
			seen:          map[[2]uint32]struct{}{},
			tokens:        newTokenStage(),
		}
	}
	c := b.stream
	if _, ok := c.ownerIDs[o.Ref]; ok {
		return
	}
	ownerID := uint32(len(c.owners))
	c.ownerIDs[o.Ref] = ownerID
	c.identities = c.identities[:0]
	if len(c.seen) > 0 {
		clear(c.seen)
	}
	for _, e := range o.Entries {
		pkey, pi := c.resolveStreamPath(o.Owner, e)
		vkey := c.resolveValueIdentity(e)
		c.identities = append(c.identities, [2]string{pkey, vkey})
		if !e.Attribute {
			continue
		}
		vi := c.internValue(vkey, e)
		pair := [2]uint32{pi, vi}
		if _, dup := c.seen[pair]; !dup {
			c.links = append(c.links, [3]uint32{ownerID, pi, vi})
			c.seen[pair] = struct{}{}
		}
	}
	if b.streamErr != nil {
		return
	}
	if err := c.tokens.addObjectTokens(o); err != nil {
		b.streamErr = err
		return
	}
	fingerprint := ownerFingerprintPairs(o, c.identities)
	c.owners = append(c.owners, ownerRow{o.Ref, o.Signal, o.Owner, o.RootKey, o.RecordKey, o.ParentRef, o.ResourceRef, o.ScopeRef, fingerprint})
}

func ownerColumns(rows []ownerRow) *array.RecordBuilder {
	names := [9]string{"ref", "signal", "owner", "root_key", "record_key", "parent_ref", "resource_ref", "scope_ref", "fingerprint"}
	fields := make([]arrow.Field, len(names)+1)
	for i, name := range names {
		fields[i] = arrow.Field{Name: name, Type: arrow.BinaryTypes.String}
	}
	fields[len(names)] = arrow.Field{Name: "local_id", Type: arrow.PrimitiveTypes.Uint32}
	b := array.NewRecordBuilder(arrowbridge.Allocator(), arrow.NewSchema(fields, nil))
	b.Reserve(len(rows))
	var cols [9]*array.StringBuilder
	for i := range cols {
		cols[i] = b.Field(i).(*array.StringBuilder)
	}
	localID := b.Field(len(names)).(*array.Uint32Builder)
	for id, row := range rows {
		for i, v := range row {
			cols[i].Append(v)
		}
		localID.Append(uint32(id))
	}
	return b
}

func pathColumns(rows []pathRow) *array.RecordBuilder {
	names := [8]string{"identity", "owner", "path", "kind", "key", "key_text", "attribute_scope", "is_attribute"}
	fields := make([]arrow.Field, len(names)+1)
	for i, name := range names {
		fields[i] = arrow.Field{Name: name, Type: arrow.BinaryTypes.String}
	}
	fields[len(names)] = arrow.Field{Name: "local_id", Type: arrow.PrimitiveTypes.Uint32}
	b := array.NewRecordBuilder(arrowbridge.Allocator(), arrow.NewSchema(fields, nil))
	b.Reserve(len(rows))
	var cols [8]*array.StringBuilder
	for i := range cols {
		cols[i] = b.Field(i).(*array.StringBuilder)
	}
	localID := b.Field(len(names)).(*array.Uint32Builder)
	for id, row := range rows {
		for i, v := range row {
			cols[i].Append(v)
		}
		localID.Append(uint32(id))
	}
	return b
}

func valueColumns(rows []valueRow) *array.RecordBuilder {
	names := [3]string{"identity", "kind", "value"}
	fields := make([]arrow.Field, len(names)+1)
	for i, name := range names {
		fields[i] = arrow.Field{Name: name, Type: arrow.BinaryTypes.String}
	}
	fields[len(names)] = arrow.Field{Name: "local_id", Type: arrow.PrimitiveTypes.Uint32}
	b := array.NewRecordBuilder(arrowbridge.Allocator(), arrow.NewSchema(fields, nil))
	b.Reserve(len(rows))
	var cols [3]*array.StringBuilder
	for i := range cols {
		cols[i] = b.Field(i).(*array.StringBuilder)
	}
	localID := b.Field(len(names)).(*array.Uint32Builder)
	for id, row := range rows {
		for i, v := range row {
			cols[i].Append(v)
		}
		localID.Append(uint32(id))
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

	owners := ownerColumns(c.owners)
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
		paths := pathColumns(c.paths)
		defer paths.Release()
		values := valueColumns(c.values)
		defer values.Release()
		links := array.NewRecordBuilder(arrowbridge.Allocator(), arrow.NewSchema([]arrow.Field{{Name: "owner_id", Type: arrow.PrimitiveTypes.Uint32}, {Name: "path_id", Type: arrow.PrimitiveTypes.Uint32}, {Name: "value_id", Type: arrow.PrimitiveTypes.Uint32}}, nil))
		defer links.Release()
		links.Reserve(len(c.links))
		ownerCol := links.Field(0).(*array.Uint32Builder)
		pathCol := links.Field(1).(*array.Uint32Builder)
		valueCol := links.Field(2).(*array.Uint32Builder)
		for _, link := range c.links {
			ownerCol.Append(link[0])
			pathCol.Append(link[1])
			valueCol.Append(link[2])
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
