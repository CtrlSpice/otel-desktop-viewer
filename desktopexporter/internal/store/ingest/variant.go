package ingest

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"sync"
	"unicode/utf8"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/duckdb/duckdb-go/v2"
	"go.opentelemetry.io/collector/pdata/pcommon"
)

// ErrInvalidUTF8 reports an attribute key, string value, or context string
// containing invalid UTF-8 bytes.
var ErrInvalidUTF8 = errors.New("invalid UTF-8 string")

const (
	variantVersion         uint8 = 1
	variantMaxShortString        = 0x3F
	variantMetadataMaxSize       = 128 * 1024 * 1024

	// Cap pooled scratch capacities so an unusually large or wide payload does
	// not keep oversized backing arrays or hash tables pinned in sync.Pool.
	maxPooledBufCap      = 64 << 10
	maxPooledDictKeys    = 512
	maxPooledEntries     = 512
	maxPooledFields      = 512
	maxPooledOffsets     = 1024
	maxPooledPathDepth   = 64
	maxPooledDigestParts = 1024
)

type variantMapEntry struct {
	key   string
	value pcommon.Value
}

type variantFieldEntry struct {
	id     uint32
	offset int
}

// variantEncoder encodes OpenTelemetry pdata into Parquet Variant v1 metadata
// concatenated with value bytes using reusable buffers and stack-indexed
// container scratch frames. We pool our own encoder instead of calling
// pv.Builder.Reset because arrow-go v18.9.0's Reset does not zero totalDictSize
// (which pads and eventually rejects subsequent metadata) and reallocates the
// dictionary map on every call.
type variantEncoder struct {
	buf           []byte
	dict          map[string]uint32
	dictKeys      []string
	totalDictSize int
	entries       []variantMapEntry
	fields        []variantFieldEntry
	offsets       []int
	pathStack     []any
	digestBuf     []string
	attrIDs       []duckdb.UUID
}

var variantEncoderPool = sync.Pool{
	New: func() any {
		return &variantEncoder{
			buf: make([]byte, 0, 256),
		}
	},
}

func getVariantEncoder() *variantEncoder {
	return variantEncoderPool.Get().(*variantEncoder)
}

func putVariantEncoder(enc *variantEncoder) {
	if cap(enc.buf) > maxPooledBufCap ||
		cap(enc.dictKeys) > maxPooledDictKeys ||
		cap(enc.entries) > maxPooledEntries ||
		cap(enc.fields) > maxPooledFields ||
		cap(enc.offsets) > maxPooledOffsets ||
		cap(enc.pathStack) > maxPooledPathDepth ||
		cap(enc.digestBuf) > maxPooledDigestParts ||
		cap(enc.attrIDs) > maxPooledEntries {
		return
	}
	enc.reset()
	variantEncoderPool.Put(enc)
}

func (e *variantEncoder) reset() {
	e.buf = e.buf[:0]
	clear(e.dict)
	clear(e.dictKeys)
	e.dictKeys = e.dictKeys[:0]
	e.totalDictSize = 0
	clear(e.entries)
	e.entries = e.entries[:0]
	e.fields = e.fields[:0]
	e.offsets = e.offsets[:0]
	clear(e.pathStack)
	e.pathStack = e.pathStack[:0]
	clear(e.digestBuf)
	e.digestBuf = e.digestBuf[:0]
	e.attrIDs = e.attrIDs[:0]
}

// ValueBytes encodes pdata directly as Parquet Variant metadata followed by its
// value bytes. The returned BLOB owns its storage and contains no pdata references.
// SQL decodes it into one self-contained native VARIANT, without reconstructing
// nodes or inferring scalar types from JSON.
func ValueBytes(value pcommon.Value) ([]byte, error) {
	enc := getVariantEncoder()
	defer putVariantEncoder(enc)
	if err := enc.appendValue(value); err != nil {
		return nil, err
	}
	return enc.finish()
}

func emptyObjectVariant() []byte {
	return []byte{
		variantVersion, 0, 0,
		variantObjectHeader(false, 1, 1), 0, 0,
	}
}

// AttributeBytes encodes an owner's complete map without copying it into another
// pdata value. Duplicate keys use the last received value, as identity hashing does.
func AttributeBytes(attributes pcommon.Map) ([]byte, error) {
	if attributes.Len() == 0 {
		return emptyObjectVariant(), nil
	}
	enc := getVariantEncoder()
	defer putVariantEncoder(enc)
	if err := enc.appendMap(attributes); err != nil {
		return nil, err
	}
	return enc.finish()
}

func (e *variantEncoder) addKey(key string) (uint32, error) {
	if !utf8.ValidString(key) {
		return 0, fmt.Errorf("%w in attribute key", ErrInvalidUTF8)
	}
	if e.dict == nil {
		e.dict = make(map[string]uint32, 16)
	}
	if id, ok := e.dict[key]; ok {
		return id, nil
	}
	id := uint32(len(e.dictKeys))
	e.dict[key] = id
	e.dictKeys = append(e.dictKeys, key)
	e.totalDictSize += len(key)
	return id, nil
}

func (e *variantEncoder) finish() ([]byte, error) {
	nkeys := len(e.dictKeys)
	maxSize := max(e.totalDictSize, nkeys)
	if maxSize > variantMetadataMaxSize {
		return nil, fmt.Errorf("metadata size too large: %d", maxSize)
	}
	offsetSize := variantIntSize(maxSize)
	offsetStart := 1 + int(offsetSize)
	stringStart := offsetStart + (nkeys+1)*int(offsetSize)
	metadataSize := stringStart + e.totalDictSize
	if metadataSize > variantMetadataMaxSize {
		return nil, fmt.Errorf("metadata size too large: %d", metadataSize)
	}

	// Copy metadata and value bytes into one freshly owned slice before pooling.
	out := make([]byte, metadataSize+len(e.buf))
	out[0] = variantVersion | ((offsetSize - 1) << 6)
	if nkeys > 0 && slices.IsSorted(e.dictKeys) {
		out[0] |= 1 << 4
	}
	writeVariantOffset(out[1:], nkeys, offsetSize)
	curOffset := 0
	for i, key := range e.dictKeys {
		writeVariantOffset(out[offsetStart+i*int(offsetSize):], curOffset, offsetSize)
		curOffset += copy(out[stringStart+curOffset:], key)
	}
	writeVariantOffset(out[offsetStart+nkeys*int(offsetSize):], curOffset, offsetSize)
	copy(out[metadataSize:], e.buf)
	return out, nil
}

func (e *variantEncoder) pushSortedMapEntries(attributes pcommon.Map) (int, int) {
	entryBase := len(e.entries)
	e.entries = slices.Grow(e.entries, attributes.Len())
	for key, value := range attributes.All() {
		e.entries = append(e.entries, variantMapEntry{key: key, value: value})
	}
	entries := e.entries[entryBase:]
	if len(entries) > 1 {
		strictlySorted := true
		for i := 1; i < len(entries); i++ {
			if entries[i-1].key >= entries[i].key {
				strictlySorted = false
				break
			}
		}
		if !strictlySorted {
			slices.SortStableFunc(entries, func(a, b variantMapEntry) int {
				return cmp.Compare(a.key, b.key)
			})
			write := 0
			for read := 0; read < len(entries); {
				end := read + 1
				for end < len(entries) && entries[end].key == entries[read].key {
					end++
				}
				if write != end-1 {
					entries[write] = entries[end-1]
				}
				write++
				read = end
			}
			clear(entries[write:])
			e.entries = e.entries[:entryBase+write]
		}
	}
	return entryBase, len(e.entries)
}

func (e *variantEncoder) finishObject(start, fieldBase int, maxID uint32) {
	fields := e.fields[fieldBase:]
	sz := len(fields)
	dataSize := len(e.buf) - start
	isLarge := sz > math.MaxUint8
	sizeBytes := 1
	if isLarge {
		sizeBytes = 4
	}
	idSize := variantIntSize(int(maxID))
	offsetSize := variantIntSize(dataSize)
	headerSize := 1 + sizeBytes + sz*int(idSize) + (sz+1)*int(offsetSize)

	e.buf = slices.Grow(e.buf, headerSize)
	e.buf = e.buf[:len(e.buf)+headerSize]
	copy(e.buf[start+headerSize:], e.buf[start:start+dataSize])

	e.buf[start] = variantObjectHeader(isLarge, idSize, offsetSize)
	writeVariantOffset(e.buf[start+1:], sz, uint8(sizeBytes))
	idStart := start + 1 + sizeBytes
	offsetStart := idStart + sz*int(idSize)
	for i, field := range fields {
		writeVariantOffset(e.buf[idStart+i*int(idSize):], int(field.id), idSize)
		writeVariantOffset(e.buf[offsetStart+i*int(offsetSize):], field.offset, offsetSize)
	}
	writeVariantOffset(e.buf[offsetStart+sz*int(offsetSize):], dataSize, offsetSize)
	e.fields = e.fields[:fieldBase]
}

func (e *variantEncoder) finishArray(start, offBase int) {
	offsets := e.offsets[offBase:]
	sz := len(offsets)
	dataSize := len(e.buf) - start
	isLarge := sz > math.MaxUint8
	sizeBytes := 1
	if isLarge {
		sizeBytes = 4
	}
	offsetSize := variantIntSize(dataSize)
	headerSize := 1 + sizeBytes + (sz+1)*int(offsetSize)

	e.buf = slices.Grow(e.buf, headerSize)
	e.buf = e.buf[:len(e.buf)+headerSize]
	copy(e.buf[start+headerSize:], e.buf[start:start+dataSize])

	e.buf[start] = variantArrayHeader(isLarge, offsetSize)
	writeVariantOffset(e.buf[start+1:], sz, uint8(sizeBytes))
	offsetsStart := start + 1 + sizeBytes
	for i, off := range offsets {
		writeVariantOffset(e.buf[offsetsStart+i*int(offsetSize):], off, offsetSize)
	}
	writeVariantOffset(e.buf[offsetsStart+sz*int(offsetSize):], dataSize, offsetSize)
	e.offsets = e.offsets[:offBase]
}

func (e *variantEncoder) appendMap(attributes pcommon.Map) error {
	start := len(e.buf)
	entryBase, entryEnd := e.pushSortedMapEntries(attributes)
	fieldBase := len(e.fields)
	e.fields = slices.Grow(e.fields, entryEnd-entryBase)
	var maxID uint32
	for i := entryBase; i < entryEnd; i++ {
		entry := e.entries[i]
		id, err := e.addKey(entry.key)
		if err != nil {
			return err
		}
		if id > maxID {
			maxID = id
		}
		e.fields = append(e.fields, variantFieldEntry{id: id, offset: len(e.buf) - start})
		if err := e.appendValue(entry.value); err != nil {
			return err
		}
	}
	clear(e.entries[entryBase:entryEnd])
	e.entries = e.entries[:entryBase]
	e.finishObject(start, fieldBase, maxID)
	return nil
}

func (e *variantEncoder) appendSlice(slice pcommon.Slice) error {
	start := len(e.buf)
	offBase := len(e.offsets)
	e.offsets = slices.Grow(e.offsets, slice.Len())
	for _, child := range slice.All() {
		e.offsets = append(e.offsets, len(e.buf)-start)
		if err := e.appendValue(child); err != nil {
			return err
		}
	}
	e.finishArray(start, offBase)
	return nil
}

func (e *variantEncoder) appendValue(v pcommon.Value) error {
	switch v.Type() {
	case pcommon.ValueTypeEmpty:
		e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveNull))
		return nil
	case pcommon.ValueTypeStr:
		s := v.Str()
		if !utf8.ValidString(s) {
			return fmt.Errorf("%w in string value", ErrInvalidUTF8)
		}
		if len(s) <= variantMaxShortString {
			e.buf = append(e.buf, variantShortStringHeader(len(s)))
			e.buf = append(e.buf, s...)
			return nil
		}
		e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveString))
		e.buf = binary.LittleEndian.AppendUint32(e.buf, uint32(len(s)))
		e.buf = append(e.buf, s...)
		return nil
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
		return nil
	case pcommon.ValueTypeDouble:
		e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveDouble))
		e.buf = binary.LittleEndian.AppendUint64(e.buf, math.Float64bits(v.Double()))
		return nil
	case pcommon.ValueTypeBool:
		if v.Bool() {
			e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveBoolTrue))
		} else {
			e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveBoolFalse))
		}
		return nil
	case pcommon.ValueTypeBytes:
		raw := v.Bytes().AsRaw()
		e.buf = append(e.buf, variantPrimitiveHeader(pv.PrimitiveBinary))
		e.buf = binary.LittleEndian.AppendUint32(e.buf, uint32(len(raw)))
		e.buf = append(e.buf, raw...)
		return nil
	case pcommon.ValueTypeMap:
		return e.appendMap(v.Map())
	case pcommon.ValueTypeSlice:
		return e.appendSlice(v.Slice())
	default:
		return fmt.Errorf("unsupported OpenTelemetry value kind %d", v.Type())
	}
}

func variantPrimitiveHeader(t pv.PrimitiveType) byte {
	return byte(t)<<2 | byte(pv.BasicPrimitive)
}

func variantShortStringHeader(size int) byte {
	return byte(size<<2) | byte(pv.BasicShortString)
}

func variantArrayHeader(large bool, offsetSize uint8) byte {
	var largeBit byte
	if large {
		largeBit = 1
	}
	return (largeBit << 4) | ((offsetSize - 1) << 2) | byte(pv.BasicArray)
}

func variantObjectHeader(large bool, idSize, offsetSize uint8) byte {
	var largeBit byte
	if large {
		largeBit = 1
	}
	return (largeBit << 6) | ((idSize - 1) << 4) | ((offsetSize - 1) << 2) | byte(pv.BasicObject)
}

func variantIntSize(v int) uint8 {
	switch {
	case v <= math.MaxUint8:
		return 1
	case v <= math.MaxUint16:
		return 2
	case v <= 0xFFFFFF:
		return 3
	default:
		return 4
	}
}

func writeVariantOffset(dst []byte, v int, nbytes uint8) {
	switch nbytes {
	case 1:
		dst[0] = byte(v)
	case 2:
		dst[0] = byte(v)
		dst[1] = byte(v >> 8)
	case 3:
		dst[0] = byte(v)
		dst[1] = byte(v >> 8)
		dst[2] = byte(v >> 16)
	case 4:
		dst[0] = byte(v)
		dst[1] = byte(v >> 8)
		dst[2] = byte(v >> 16)
		dst[3] = byte(v >> 24)
	}
}

// ResourceInput copies the received resource and its wrapper into one appender
// cell. The identities are grouping keys, not references to another table.
func ResourceInput(resource pcommon.Resource, schemaURL string) (map[string]any, error) {
	attributes, err := AttributeBytes(resource.Attributes())
	if err != nil {
		return nil, err
	}
	ids, err := AttributeIdentities(resource.Attributes())
	if err != nil {
		return nil, err
	}
	payloadID := ResourcePayloadID(ids, resource.DroppedAttributesCount())
	return map[string]any{
		"id": ResourceID(payloadID, schemaURL), "payload_id": payloadID,
		"schema_url": schemaURL, "attributes": attributes,
		"dropped_attributes_count": resource.DroppedAttributesCount(),
	}, nil
}

// ScopeInput copies the received instrumentation scope and its wrapper.
func ScopeInput(scope pcommon.InstrumentationScope, schemaURL string) (map[string]any, error) {
	attributes, err := AttributeBytes(scope.Attributes())
	if err != nil {
		return nil, err
	}
	ids, err := AttributeIdentities(scope.Attributes())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id":   ScopeID(scope.Name(), scope.Version(), schemaURL, ids, scope.DroppedAttributesCount()),
		"name": scope.Name(), "version": scope.Version(), "schema_url": schemaURL,
		"attributes": attributes, "dropped_attributes_count": scope.DroppedAttributesCount(),
	}, nil
}

// AttributeIdentities preserves existing content identities without constructing
// dictionary rows. These hashes are used only to derive owner and series keys.
func AttributeIdentities(attributes pcommon.Map) ([]duckdb.UUID, error) {
	latest := util.LastValues(attributes)
	ids := make([]duckdb.UUID, 0, len(latest))
	for key, value := range latest {
		encoded, err := util.EncodeValue(value)
		if err != nil {
			return nil, err
		}
		ids = append(ids, AttributeID(key, string(encoded)))
	}
	sort.Slice(ids, func(i, j int) bool { return uuidLess(ids[i], ids[j]) })
	return ids, nil
}
