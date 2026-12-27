package ingest

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/searchindex"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/duckdb/duckdb-go/v2"
	"go.opentelemetry.io/collector/pdata/pcommon"
)

// PreparedResource holds a resource encoded once for both DuckDB appending and
// searchindex registration.
type PreparedResource struct {
	ID                     duckdb.UUID
	PayloadID              duckdb.UUID
	SchemaURL              string
	Attributes             []byte
	DroppedAttributesCount uint32
	ServiceName            string
	SearchContext          searchindex.ResourceContext
	appenderMap            map[string]any
}

// AppenderMap returns a cached map shaped for the DuckDB otel_resource appender.
func (r *PreparedResource) AppenderMap() map[string]any {
	if r.appenderMap == nil {
		r.appenderMap = map[string]any{
			"id":                       r.ID,
			"payload_id":               r.PayloadID,
			"schema_url":               r.SchemaURL,
			"attributes":               r.Attributes,
			"dropped_attributes_count": r.DroppedAttributesCount,
		}
	}
	return r.appenderMap
}

// PreparedScope holds an instrumentation scope encoded once for both DuckDB
// appending and searchindex registration.
type PreparedScope struct {
	ID                     duckdb.UUID
	Name                   string
	Version                string
	SchemaURL              string
	Attributes             []byte
	DroppedAttributesCount uint32
	SearchContext          searchindex.ScopeContext
	appenderMap            map[string]any
}

// AppenderMap returns a cached map shaped for the DuckDB otel_scope appender.
func (s *PreparedScope) AppenderMap() map[string]any {
	if s.appenderMap == nil {
		s.appenderMap = map[string]any{
			"id":                       s.ID,
			"name":                     s.Name,
			"version":                  s.Version,
			"schema_url":               s.SchemaURL,
			"attributes":               s.Attributes,
			"dropped_attributes_count": s.DroppedAttributesCount,
		}
	}
	return s.appenderMap
}

// EncodeAttributes encodes attributes to Parquet Variant v1 bytes and appends
// searchindex entries to dst in a single pass.
func EncodeAttributes(root string, attributes pcommon.Map, dst []searchindex.Entry) ([]byte, []searchindex.Entry, error) {
	if attributes.Len() == 0 {
		if searchindex.IsRootDocument(root) {
			dst = append(dst, searchindex.Entry{
				Path0:          root,
				PathLen:        1,
				Kind:           "map",
				NativeIdentity: searchindex.Digest("map"),
				Container:      true,
			})
		}
		return emptyObjectVariant(), dst, nil
	}
	enc := getVariantEncoder()
	defer putVariantEncoder(enc)
	enc.pathStack = append(enc.pathStack, root)
	_, out, err := enc.appendMapSearch(attributes, 1, root, "", false, false, false, nil, dst)
	if err != nil {
		return nil, nil, err
	}
	raw, err := enc.finish()
	if err != nil {
		return nil, nil, err
	}
	return raw, out, nil
}

// EncodeValue encodes value to Parquet Variant v1 bytes and appends searchindex
// entries to dst in a single pass.
func EncodeValue(root string, value pcommon.Value, dst []searchindex.Entry) ([]byte, []searchindex.Entry, error) {
	enc := getVariantEncoder()
	defer putVariantEncoder(enc)
	enc.pathStack = append(enc.pathStack, root)
	_, out, err := enc.appendValueSearch(value, 1, root, "", false, searchindex.IsRootDocument(root), dst)
	if err != nil {
		return nil, nil, err
	}
	raw, err := enc.finish()
	if err != nil {
		return nil, nil, err
	}
	return raw, out, nil
}

// EncodeResource validates schemaURL and encodes resource attributes, content
// identities, service.name, and searchindex entries in a single pass.
func EncodeResource(resource pcommon.Resource, schemaURL string) (PreparedResource, error) {
	if !utf8.ValidString(schemaURL) {
		return PreparedResource{}, fmt.Errorf("%w in resource schema URL", ErrInvalidUTF8)
	}
	dropped := resource.DroppedAttributesCount()
	attrs := resource.Attributes()
	if attrs.Len() == 0 {
		raw := emptyObjectVariant()
		payloadID := ResourcePayloadID(nil, dropped)
		id := ResourceID(payloadID, schemaURL)
		return PreparedResource{
			ID:                     id,
			PayloadID:              payloadID,
			SchemaURL:              schemaURL,
			Attributes:             raw,
			DroppedAttributesCount: dropped,
			SearchContext: searchindex.ResourceContext{
				ID:         id,
				SchemaURL:  schemaURL,
				Attributes: raw,
			},
		}, nil
	}

	enc := getVariantEncoder()
	defer putVariantEncoder(enc)
	enc.pathStack = append(enc.pathStack, "attributes")
	var serviceName string
	_, entries, err := enc.appendMapSearch(attrs, 1, "attributes", "", false, false, true, &serviceName, nil)
	if err != nil {
		return PreparedResource{}, err
	}
	raw, err := enc.finish()
	if err != nil {
		return PreparedResource{}, err
	}
	sort.Slice(enc.attrIDs, func(i, j int) bool { return uuidLess(enc.attrIDs[i], enc.attrIDs[j]) })
	payloadID := ResourcePayloadID(enc.attrIDs, dropped)
	id := ResourceID(payloadID, schemaURL)
	return PreparedResource{
		ID:                     id,
		PayloadID:              payloadID,
		SchemaURL:              schemaURL,
		Attributes:             raw,
		DroppedAttributesCount: dropped,
		ServiceName:            serviceName,
		SearchContext: searchindex.ResourceContext{
			ID:         id,
			SchemaURL:  schemaURL,
			Attributes: raw,
			Entries:    entries,
		},
	}, nil
}

// EncodeScope validates scope strings and encodes scope attributes, content
// identity, and searchindex entries in a single pass.
func EncodeScope(scope pcommon.InstrumentationScope, schemaURL string) (PreparedScope, error) {
	name := scope.Name()
	version := scope.Version()
	if !utf8.ValidString(name) {
		return PreparedScope{}, fmt.Errorf("%w in scope name", ErrInvalidUTF8)
	}
	if !utf8.ValidString(version) {
		return PreparedScope{}, fmt.Errorf("%w in scope version", ErrInvalidUTF8)
	}
	if !utf8.ValidString(schemaURL) {
		return PreparedScope{}, fmt.Errorf("%w in scope schema URL", ErrInvalidUTF8)
	}
	dropped := scope.DroppedAttributesCount()
	attrs := scope.Attributes()
	if attrs.Len() == 0 {
		raw := emptyObjectVariant()
		id := ScopeID(name, version, schemaURL, nil, dropped)
		return PreparedScope{
			ID:                     id,
			Name:                   name,
			Version:                version,
			SchemaURL:              schemaURL,
			Attributes:             raw,
			DroppedAttributesCount: dropped,
			SearchContext: searchindex.ScopeContext{
				ID:        id,
				Name:      name,
				Version:   version,
				SchemaURL: schemaURL,
			},
		}, nil
	}

	enc := getVariantEncoder()
	defer putVariantEncoder(enc)
	enc.pathStack = append(enc.pathStack, "attributes")
	_, entries, err := enc.appendMapSearch(attrs, 1, "attributes", "", false, false, true, nil, nil)
	if err != nil {
		return PreparedScope{}, err
	}
	raw, err := enc.finish()
	if err != nil {
		return PreparedScope{}, err
	}
	sort.Slice(enc.attrIDs, func(i, j int) bool { return uuidLess(enc.attrIDs[i], enc.attrIDs[j]) })
	id := ScopeID(name, version, schemaURL, enc.attrIDs, dropped)
	return PreparedScope{
		ID:                     id,
		Name:                   name,
		Version:                version,
		SchemaURL:              schemaURL,
		Attributes:             raw,
		DroppedAttributesCount: dropped,
		SearchContext: searchindex.ScopeContext{
			ID:        id,
			Name:      name,
			Version:   version,
			SchemaURL: schemaURL,
			Entries:   entries,
		},
	}, nil
}

// EncodeDatapointAttributes encodes datapoint attributes to Variant v1 bytes,
// appends searchindex entries to dst, and returns the sorted comma-joined
// AttributeID key in a single pass.
func EncodeDatapointAttributes(attributes pcommon.Map, dst []searchindex.Entry) (raw []byte, attrKey string, entries []searchindex.Entry, err error) {
	if attributes.Len() == 0 {
		return emptyObjectVariant(), "", dst, nil
	}
	enc := getVariantEncoder()
	defer putVariantEncoder(enc)
	enc.pathStack = append(enc.pathStack, "attributes")
	_, out, err := enc.appendMapSearch(attributes, 1, "attributes", "", false, false, true, nil, dst)
	if err != nil {
		return nil, "", nil, err
	}
	raw, err = enc.finish()
	if err != nil {
		return nil, "", nil, err
	}
	sort.Slice(enc.attrIDs, func(i, j int) bool { return uuidLess(enc.attrIDs[i], enc.attrIDs[j]) })
	return raw, formatUUIDList(enc.attrIDs), out, nil
}

func formatUUIDList(ids []duckdb.UUID) string {
	if len(ids) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(ids)*37 - 1)
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(FormatUUID(id))
	}
	return b.String()
}

func (e *variantEncoder) makeEntry(root string, depth int, kind, text, identity, key string, container bool) searchindex.Entry {
	entry := searchindex.Entry{
		Text:           text,
		NativeIdentity: identity,
		Kind:           kind,
		Container:      container,
		Attribute:      depth > 1,
		KeyText:        key,
	}
	switch depth {
	case 1:
		entry.Path0 = root
		entry.PathLen = 1
	case 2:
		if p1, ok := e.pathStack[1].(string); ok {
			entry.Path0 = root
			entry.Path1 = p1
			entry.PathLen = 2
			return entry
		}
		path := make([]any, 2)
		copy(path, e.pathStack[:2])
		entry.Path = path
	default:
		path := make([]any, depth)
		copy(path, e.pathStack[:depth])
		entry.Path = path
	}
	return entry
}

func (e *variantEncoder) appendMapSearch(
	attributes pcommon.Map,
	depth int,
	root, key string,
	includeRoot, needID, collectTop bool,
	serviceName *string,
	dst []searchindex.Entry,
) (string, []searchindex.Entry, error) {
	isRootDoc := depth == 1 && searchindex.IsRootDocument(root)
	emitSelf := depth > 1 || includeRoot || isRootDoc
	selfNeedID := needID || emitSelf

	start := len(e.buf)
	entryBase, entryEnd := e.pushSortedMapEntries(attributes)
	fieldBase := len(e.fields)
	e.fields = slices.Grow(e.fields, entryEnd-entryBase)
	if collectTop {
		e.attrIDs = slices.Grow(e.attrIDs, entryEnd-entryBase)
	}

	var digestBase int
	if selfNeedID {
		digestBase = len(e.digestBuf)
		e.digestBuf = append(e.digestBuf, "map")
	}

	out := dst
	var maxID uint32
	for i := entryBase; i < entryEnd; i++ {
		item := e.entries[i]
		id, err := e.addKey(item.key)
		if err != nil {
			return "", nil, err
		}
		if id > maxID {
			maxID = id
		}
		e.fields = append(e.fields, variantFieldEntry{id: id, offset: len(e.buf) - start})

		if serviceName != nil && item.key == "service.name" {
			*serviceName = item.value.AsString()
		}
		if collectTop {
			encoded, err := util.EncodeValue(item.value)
			if err != nil {
				return "", nil, err
			}
			e.attrIDs = append(e.attrIDs, AttributeID(item.key, string(encoded)))
		}

		e.pathStack = append(e.pathStack, item.key)
		childID, nextOut, err := e.appendValueSearch(item.value, depth+1, root, item.key, false, selfNeedID, out)
		e.pathStack[len(e.pathStack)-1] = nil
		e.pathStack = e.pathStack[:len(e.pathStack)-1]
		if err != nil {
			return "", nil, err
		}
		out = nextOut
		if selfNeedID {
			e.digestBuf = append(e.digestBuf, item.key, childID)
		}
	}
	clear(e.entries[entryBase:entryEnd])
	e.entries = e.entries[:entryBase]
	e.finishObject(start, fieldBase, maxID)

	var identity string
	if selfNeedID {
		identity = searchindex.Digest(e.digestBuf[digestBase:]...)
		clear(e.digestBuf[digestBase:])
		e.digestBuf = e.digestBuf[:digestBase]
	}
	if emitSelf {
		out = append(out, e.makeEntry(root, depth, "map", "", identity, key, true))
	}
	return identity, out, nil
}

func (e *variantEncoder) appendSliceSearch(
	slice pcommon.Slice,
	depth int,
	root, key string,
	includeRoot, needID bool,
	dst []searchindex.Entry,
) (string, []searchindex.Entry, error) {
	isRootDoc := depth == 1 && searchindex.IsRootDocument(root)
	emitSelf := depth > 1 || includeRoot || isRootDoc
	selfNeedID := needID || emitSelf

	start := len(e.buf)
	offBase := len(e.offsets)
	e.offsets = slices.Grow(e.offsets, slice.Len())

	var digestBase int
	if selfNeedID {
		digestBase = len(e.digestBuf)
		e.digestBuf = append(e.digestBuf, "array")
	}

	out := dst
	var idx uint32
	for _, child := range slice.All() {
		e.offsets = append(e.offsets, len(e.buf)-start)
		e.pathStack = append(e.pathStack, idx)
		childID, nextOut, err := e.appendValueSearch(child, depth+1, root, "", false, selfNeedID, out)
		e.pathStack[len(e.pathStack)-1] = nil
		e.pathStack = e.pathStack[:len(e.pathStack)-1]
		if err != nil {
			return "", nil, err
		}
		out = nextOut
		if selfNeedID {
			e.digestBuf = append(e.digestBuf, childID)
		}
		idx++
	}
	e.finishArray(start, offBase)

	var identity string
	if selfNeedID {
		identity = searchindex.Digest(e.digestBuf[digestBase:]...)
		clear(e.digestBuf[digestBase:])
		e.digestBuf = e.digestBuf[:digestBase]
	}
	if emitSelf {
		out = append(out, e.makeEntry(root, depth, "array", "", identity, key, true))
	}
	return identity, out, nil
}

func (e *variantEncoder) appendValueSearch(
	v pcommon.Value,
	depth int,
	root, key string,
	includeRoot, needID bool,
	dst []searchindex.Entry,
) (string, []searchindex.Entry, error) {
	emitSelf := depth > 1 || includeRoot || (depth == 1 && searchindex.IsRootDocument(root))
	var kind, text, identity string

	switch v.Type() {
	case pcommon.ValueTypeEmpty:
		e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveNull))
		kind = "empty"
		text = "null"
		identity = searchindex.EmptyDigest
	case pcommon.ValueTypeStr:
		s := v.Str()
		if !utf8.ValidString(s) {
			return "", nil, fmt.Errorf("%w in string value", ErrInvalidUTF8)
		}
		if len(s) <= variantMaxShortString {
			e.buf = append(e.buf, variantShortStringHeader(len(s)))
			e.buf = append(e.buf, s...)
		} else {
			e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveString))
			e.buf = binary.LittleEndian.AppendUint32(e.buf, uint32(len(s)))
			e.buf = append(e.buf, s...)
		}
		kind = "string"
		text = s
		if needID {
			identity = searchindex.Digest("string", s)
		}
	case pcommon.ValueTypeInt:
		n := v.Int()
		switch {
		case n >= math.MinInt8 && n <= math.MaxInt8:
			e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveInt8), byte(int8(n)))
		case n >= math.MinInt16 && n <= math.MaxInt16:
			e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveInt16))
			e.buf = binary.LittleEndian.AppendUint16(e.buf, uint16(int16(n)))
		case n >= math.MinInt32 && n <= math.MaxInt32:
			e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveInt32))
			e.buf = binary.LittleEndian.AppendUint32(e.buf, uint32(int32(n)))
		default:
			e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveInt64))
			e.buf = binary.LittleEndian.AppendUint64(e.buf, uint64(n))
		}
		kind = "int64"
		text = strconv.FormatInt(n, 10)
		if needID {
			identity = searchindex.Digest("int64", text)
		}
	case pcommon.ValueTypeDouble:
		x := v.Double()
		e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveDouble))
		e.buf = binary.LittleEndian.AppendUint64(e.buf, math.Float64bits(x))
		kind = "double"
		text = strconv.FormatFloat(x, 'g', -1, 64)
		identity = searchindex.DoubleDigest(x)
	case pcommon.ValueTypeBool:
		b := v.Bool()
		if b {
			e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveBoolTrue))
			text = "true"
		} else {
			e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveBoolFalse))
			text = "false"
		}
		kind = "bool"
		identity = searchindex.BoolDigest(b)
	case pcommon.ValueTypeBytes:
		raw := v.Bytes().AsRaw()
		e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveBinary))
		e.buf = binary.LittleEndian.AppendUint32(e.buf, uint32(len(raw)))
		e.buf = append(e.buf, raw...)
		kind = "bytes"
		text = base64.StdEncoding.EncodeToString(raw)
		if needID {
			identity = searchindex.Digest("bytes", text)
		}
	case pcommon.ValueTypeMap:
		return e.appendMapSearch(v.Map(), depth, root, key, includeRoot, needID, false, nil, dst)
	case pcommon.ValueTypeSlice:
		return e.appendSliceSearch(v.Slice(), depth, root, key, includeRoot, needID, dst)
	default:
		return "", nil, fmt.Errorf("unsupported OpenTelemetry value kind %d", v.Type())
	}

	if emitSelf {
		dst = append(dst, e.makeEntry(root, depth, kind, text, identity, key, false))
	}
	return identity, dst, nil
}
