package searchindex

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowbridge"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/util"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
)

type Entry struct {
	Text           string
	NativeIdentity string
	Path           []any
	Path0          string
	Path1          string
	PathLen        uint8
	Kind           string
	Container      bool
	Attribute      bool
	KeyText        string
}
type Object struct {
	// NewOwner is set only for rows selected by a successful native append
	// attempt. Shared contexts are immutable; descriptors and Evals are not.
	NewOwner                                                                 bool
	Ref, Signal, Owner, RootKey, RecordKey, ParentRef, ResourceRef, ScopeRef string
	Entries                                                                  []Entry
}

const (
	digestStackLimit           = 512
	maxEncodedStringSliceBytes = 64 << 20
)

var (
	emptyDigest       = digestRaw("empty")
	missingDigest     = digestRaw("missing")
	emptyStringDigest = digestRaw("string", "")
	trueBoolDigest    = digestRaw("bool", "true")
	falseBoolDigest   = digestRaw("bool", "false")

	// EmptyDigest is the canonical digest for a null/empty Variant value.
	EmptyDigest = emptyDigest
)

// BoolDigest returns the precomputed canonical digest for a boolean value.
func BoolDigest(b bool) string {
	if b {
		return trueBoolDigest
	}
	return falseBoolDigest
}

// DoubleDigest returns the canonical digest for v, matching
// digest("double", strconv.FormatUint(math.Float64bits(util.CanonicalDouble(v)), 16))
// without heap-allocating the intermediate hex string.
func DoubleDigest(v float64) string {
	bits := math.Float64bits(util.CanonicalDouble(v))
	var hexBuf [20]byte
	val := strconv.AppendUint(hexBuf[:0], bits, 16)
	// Length-prefixed ["double", hex] is at most 8+6+8+16 = 38 bytes.
	var buf [64]byte
	off := 0
	binary.LittleEndian.PutUint64(buf[off:off+8], uint64(len("double")))
	off += 8
	off += copy(buf[off:], "double")
	binary.LittleEndian.PutUint64(buf[off:off+8], uint64(len(val)))
	off += 8
	off += copy(buf[off:], val)
	sum := sha256.Sum256(buf[:off])
	var out [sha256.Size * 2]byte
	hex.Encode(out[:], sum[:])
	return string(out[:])
}

// Digest returns the length-prefixed SHA-256 hex digest of parts.
func Digest(parts ...string) string { return digest(parts...) }

// IsRootDocument reports whether segment names a top-level document column.
func IsRootDocument(segment string) bool { return isRootDocument(segment) }

type digestScratch struct {
	h    hash.Hash
	sum  [sha256.Size]byte
	buf  [512]byte
	used int
}

var digestPool = sync.Pool{
	New: func() any {
		return &digestScratch{h: sha256.New()}
	},
}

func (s *digestScratch) reset() {
	s.h.Reset()
	s.used = 0
}

func (s *digestScratch) flush() {
	if s.used > 0 {
		_, _ = s.h.Write(s.buf[:s.used])
		s.used = 0
	}
}

func (s *digestScratch) writeUint64(v uint64) {
	if len(s.buf)-s.used < 8 {
		s.flush()
	}
	binary.LittleEndian.PutUint64(s.buf[s.used:s.used+8], v)
	s.used += 8
}

func (s *digestScratch) writeString(str string) {
	for len(str) > 0 {
		if s.used == len(s.buf) {
			s.flush()
		}
		n := copy(s.buf[s.used:], str)
		s.used += n
		str = str[n:]
	}
}

func (s *digestScratch) writeLenPrefixed(part string) {
	s.writeUint64(uint64(len(part)))
	s.writeString(part)
}

func (s *digestScratch) sumHex() string {
	s.flush()
	s.h.Sum(s.sum[:0])
	var hexBuf [sha256.Size * 2]byte
	hex.Encode(hexBuf[:], s.sum[:])
	return string(hexBuf[:])
}

func digestRaw(parts ...string) string {
	fitsStack := len(parts) <= digestStackLimit/8
	if fitsStack {
		total := len(parts) * 8
		for _, part := range parts {
			if len(part) > digestStackLimit-total {
				fitsStack = false
				break
			}
			total += len(part)
		}
	}
	if fitsStack {
		var buf [digestStackLimit]byte
		off := 0
		for _, part := range parts {
			binary.LittleEndian.PutUint64(buf[off:off+8], uint64(len(part)))
			off += 8
			off += copy(buf[off:], part)
		}
		sum := sha256.Sum256(buf[:off])
		var hexBuf [sha256.Size * 2]byte
		hex.Encode(hexBuf[:], sum[:])
		return string(hexBuf[:])
	}
	s := digestPool.Get().(*digestScratch)
	s.reset()
	for _, part := range parts {
		s.writeLenPrefixed(part)
	}
	out := s.sumHex()
	digestPool.Put(s)
	return out
}

func digest(parts ...string) string {
	switch len(parts) {
	case 1:
		switch parts[0] {
		case "empty":
			return emptyDigest
		case "missing":
			return missingDigest
		}
	case 2:
		if parts[0] == "string" && parts[1] == "" {
			return emptyStringDigest
		}
		if parts[0] == "bool" {
			switch parts[1] {
			case "true":
				return trueBoolDigest
			case "false":
				return falseBoolDigest
			}
		}
	}
	return digestRaw(parts...)
}

func isJSONSafeASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x20 || b >= 0x7f || b == '"' || b == '\\' || b == '<' || b == '>' || b == '&' {
			return false
		}
	}
	return true
}

func jsonText1(s0 string) string {
	if isJSONSafeASCII(s0) && len(s0) <= maxEncodedStringSliceBytes-4 {
		total := len(s0) + 4
		if total <= 128 {
			var buf [128]byte
			buf[0] = '['
			buf[1] = '"'
			n := 2 + copy(buf[2:], s0)
			buf[n] = '"'
			buf[n+1] = ']'
			return string(buf[:n+2])
		}
		if total >= 0 && total <= maxEncodedStringSliceBytes {
			buf := make([]byte, total)
			buf[0] = '['
			buf[1] = '"'
			n := 2 + copy(buf[2:], s0)
			buf[n] = '"'
			buf[n+1] = ']'
			return string(buf)
		}
	}
	b, _ := json.Marshal([]any{s0})
	return string(b)
}

func jsonText2(s0, s1 string) string {
	if isJSONSafeASCII(s0) && isJSONSafeASCII(s1) &&
		len(s0) <= maxEncodedStringSliceBytes-7 &&
		len(s1) <= maxEncodedStringSliceBytes-7-len(s0) {
		total := len(s0) + len(s1) + 7
		if total <= 256 {
			var buf [256]byte
			buf[0] = '['
			buf[1] = '"'
			n := 2 + copy(buf[2:], s0)
			buf[n] = '"'
			buf[n+1] = ','
			buf[n+2] = '"'
			n += 3
			n += copy(buf[n:], s1)
			buf[n] = '"'
			buf[n+1] = ']'
			return string(buf[:n+2])
		}
		if total >= 0 && total <= maxEncodedStringSliceBytes {
			buf := make([]byte, total)
			buf[0] = '['
			buf[1] = '"'
			n := 2 + copy(buf[2:], s0)
			buf[n] = '"'
			buf[n+1] = ','
			buf[n+2] = '"'
			n += 3
			n += copy(buf[n:], s1)
			buf[n] = '"'
			buf[n+1] = ']'
			return string(buf)
		}
	}
	b, _ := json.Marshal([]any{s0, s1})
	return string(b)
}

func fillJSONStringSlice(dst []byte, slice []any) int {
	off := 0
	dst[off] = '['
	off++
	for i, elem := range slice {
		if i > 0 {
			dst[off] = ','
			off++
		}
		dst[off] = '"'
		off++
		off += copy(dst[off:], elem.(string))
		dst[off] = '"'
		off++
	}
	dst[off] = ']'
	off++
	return off
}

func encodeStringSlice(slice []any) (string, bool) {
	return encodeStringSliceWithCap(slice, maxEncodedStringSliceBytes)
}

func encodeStringSliceWithCap(slice []any, maxBytes int) (string, bool) {
	if maxBytes <= 0 || maxBytes > maxEncodedStringSliceBytes {
		maxBytes = maxEncodedStringSliceBytes
	}
	// Every element requires at least 3 bytes (quotes plus comma or closing
	// bracket), plus the opening bracket, so len(slice) > maxBytes/3 can never fit.
	if len(slice) == 0 || len(slice) > maxBytes/3 {
		return "", false
	}
	total := len(slice) + 1 // '[' + ']' + (len(slice)-1) commas
	for _, elem := range slice {
		s, ok := elem.(string)
		if !ok || !isJSONSafeASCII(s) {
			return "", false
		}
		if len(s) > maxBytes-2 || total > maxBytes-len(s)-2 {
			return "", false
		}
		total += len(s) + 2
	}
	if total < 0 || total > maxEncodedStringSliceBytes {
		return "", false
	}
	if total <= 256 {
		var buf [256]byte
		n := fillJSONStringSlice(buf[:], slice)
		return string(buf[:n]), true
	}
	buf := make([]byte, total)
	n := fillJSONStringSlice(buf, slice)
	return string(buf[:n]), true
}

func jsonText(v any) string {
	if slice, ok := v.([]any); ok {
		if slice == nil {
			return "null"
		}
		switch len(slice) {
		case 0:
			return "[]"
		case 1:
			if s0, ok := slice[0].(string); ok {
				return jsonText1(s0)
			}
		case 2:
			if s0, ok0 := slice[0].(string); ok0 {
				if s1, ok1 := slice[1].(string); ok1 {
					return jsonText2(s0, s1)
				}
			}
		default:
			if encoded, ok := encodeStringSlice(slice); ok {
				return encoded
			}
		}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

type pathKey1 struct {
	owner, p0, kind string
}

type pathKey2 struct {
	owner, p0, p1, kind string
}

type pathMemoEntry struct {
	path     string
	pkey     string
	localID  uint32
	hasLocal bool
}

type pathMemo struct {
	m1 map[pathKey1]pathMemoEntry
	m2 map[pathKey2]pathMemoEntry
}

func (m *pathMemo) resolve1(owner, p0, kind string) (path, pkey string) {
	k := pathKey1{owner: owner, p0: p0, kind: kind}
	if hit, ok := m.m1[k]; ok {
		return hit.path, hit.pkey
	}
	path = jsonText1(p0)
	pkey = digest(owner, path, kind)
	if m.m1 == nil {
		m.m1 = map[pathKey1]pathMemoEntry{}
	}
	m.m1[k] = pathMemoEntry{path: path, pkey: pkey}
	return path, pkey
}

func (m *pathMemo) resolve2(owner, p0, p1, kind string) (path, pkey string) {
	k := pathKey2{owner: owner, p0: p0, p1: p1, kind: kind}
	if hit, ok := m.m2[k]; ok {
		return hit.path, hit.pkey
	}
	path = jsonText2(p0, p1)
	pkey = digest(owner, path, kind)
	if m.m2 == nil {
		m.m2 = map[pathKey2]pathMemoEntry{}
	}
	m.m2[k] = pathMemoEntry{path: path, pkey: pkey}
	return path, pkey
}

func (m *pathMemo) resolve(owner string, e Entry) (path, pkey string) {
	switch e.PathLen {
	case 1:
		return m.resolve1(owner, e.Path0, e.Kind)
	case 2:
		return m.resolve2(owner, e.Path0, e.Path1, e.Kind)
	}
	switch len(e.Path) {
	case 1:
		if p0, ok := e.Path[0].(string); ok {
			return m.resolve1(owner, p0, e.Kind)
		}
	case 2:
		if p0, ok0 := e.Path[0].(string); ok0 {
			if p1, ok1 := e.Path[1].(string); ok1 {
				return m.resolve2(owner, p0, p1, e.Kind)
			}
		}
	}
	path = jsonText(e.Path)
	pkey = digest(owner, path, e.Kind)
	return path, pkey
}

func ownerFingerprintPairs(o Object, identities [][2]string) string {
	// Every identities[i][0] is a 64-byte hex SHA-256 digest, so sorting by
	// (pair[0], pair[1]) is identical to sorting pair[0]+pair[1].
	slices.SortFunc(identities, func(a, b [2]string) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	})
	var joinedLen uint64
	for _, pair := range identities {
		joinedLen += uint64(len(pair[0])) + uint64(len(pair[1]))
	}
	headerParts := [7]string{o.Signal, o.Owner, o.RootKey, o.RecordKey, o.ParentRef, o.ResourceRef, o.ScopeRef}
	total := uint64(8 * 8)
	fitsStack := joinedLen <= digestStackLimit-total
	if fitsStack {
		total += joinedLen
		for _, part := range headerParts {
			if uint64(len(part)) > digestStackLimit-total {
				fitsStack = false
				break
			}
			total += uint64(len(part))
		}
	}
	if fitsStack {
		var buf [digestStackLimit]byte
		off := 0
		for _, part := range headerParts {
			binary.LittleEndian.PutUint64(buf[off:off+8], uint64(len(part)))
			off += 8
			off += copy(buf[off:], part)
		}
		binary.LittleEndian.PutUint64(buf[off:off+8], joinedLen)
		off += 8
		for _, pair := range identities {
			off += copy(buf[off:], pair[0])
			off += copy(buf[off:], pair[1])
		}
		sum := sha256.Sum256(buf[:off])
		var hexBuf [sha256.Size * 2]byte
		hex.Encode(hexBuf[:], sum[:])
		return string(hexBuf[:])
	}
	s := digestPool.Get().(*digestScratch)
	s.reset()
	for _, part := range headerParts {
		s.writeLenPrefixed(part)
	}
	s.writeUint64(joinedLen)
	for _, pair := range identities {
		s.writeString(pair[0])
		s.writeString(pair[1])
	}
	out := s.sumHex()
	digestPool.Put(s)
	return out
}

func entryValueIdentity(e Entry) string {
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
	return digest(e.Kind, e.Text)
}

type ownerRow [9]string
type pathRow [8]string
type valueRow [3]string

func buildValueRow(vkey string, e Entry) valueRow {
	value := ""
	if !e.Container {
		value = e.Text
	}
	return valueRow{vkey, e.Kind, value}
}

func entryValueColumnsWithKey(vkey string, e Entry) []string {
	r := buildValueRow(vkey, e)
	return []string{r[0], r[1], r[2]}
}

func buildPathRow(pkey, owner, path string, e Entry) pathRow {
	key := e.KeyText
	scope := owner
	switch e.PathLen {
	case 1:
		key = e.Path0
		if owner == "metric" && e.Path0 == "metadata" {
			scope = "metadata"
		}
	case 2:
		if isRootDocument(e.Path0) {
			key = path
		} else {
			key = e.Path1
		}
		if owner == "metric" && e.Path0 == "metadata" {
			scope = "metadata"
		}
	default:
		if len(e.Path) > 1 {
			relative := e.Path[1:]
			if isRootDocument(e.Path[0]) {
				relative = e.Path
			}
			if len(relative) == 1 {
				if s, ok := relative[0].(string); ok {
					key = s
				} else {
					key = jsonText(relative)
				}
			} else {
				key = jsonText(relative)
			}
		} else if len(e.Path) > 0 {
			if s, ok := e.Path[0].(string); ok {
				key = s
			} else {
				key = fmt.Sprint(e.Path[0])
			}
		}
		if owner == "metric" && len(e.Path) > 0 && e.Path[0] == "metadata" {
			scope = "metadata"
		}
	}
	isAttr := "false"
	if e.Attribute {
		isAttr = "true"
	}
	return pathRow{pkey, owner, path, e.Kind, key, e.KeyText, scope, isAttr}
}

func entryPathColumnsWithKey(pkey, owner, path string, e Entry) []string {
	r := buildPathRow(pkey, owner, path, e)
	return []string{r[0], r[1], r[2], r[3], r[4], r[5], r[6], r[7]}
}

// Fingerprint returns the deterministic SHA-256 digest stored in search_owners
// for o and its entries.
func (o Object) Fingerprint() string {
	var stackIDs [16][2]string
	var identities [][2]string
	if len(o.Entries) <= len(stackIDs) {
		identities = stackIDs[:0]
	} else {
		identities = make([][2]string, 0, len(o.Entries))
	}
	for _, e := range o.Entries {
		var path string
		switch e.PathLen {
		case 1:
			path = jsonText1(e.Path0)
		case 2:
			path = jsonText2(e.Path0, e.Path1)
		default:
			path = jsonText(e.Path)
		}
		pkey := digest(o.Owner, path, e.Kind)
		identities = append(identities, [2]string{pkey, entryValueIdentity(e)})
	}
	return ownerFingerprintPairs(o, identities)
}

// AddStringField appends a depth-1 string field entry (or int64 for severityNumber)
// without allocating a path slice or string pointer.
func (o *Object) AddStringField(name, value string) {
	kind := "string"
	if name == "severityNumber" {
		kind = "int64"
	}
	o.Entries = append(o.Entries, Entry{Path0: name, PathLen: 1, Kind: kind, Text: value})
}

func (o *Object) AddStrings(raw any) error {
	if raw == nil {
		return nil
	}
	fields, ok := raw.(map[string]any)
	if !ok {
		return fmt.Errorf("native catalogue fields: unexpected %T", raw)
	}
	if len(fields) == 0 {
		return nil
	}
	var stackKeys [16]string
	var keys []string
	if len(fields) <= len(stackKeys) {
		keys = stackKeys[:0]
	} else {
		keys = make([]string, 0, len(fields))
	}
	nonNil := 0
	for k, v := range fields {
		keys = append(keys, k)
		if v != nil {
			nonNil++
		}
	}
	if nonNil == 0 {
		return nil
	}
	slices.Sort(keys)
	o.Entries = slices.Grow(o.Entries, nonNil)
	for _, key := range keys {
		if fields[key] != nil {
			value, ok := fields[key].(string)
			if !ok {
				return fmt.Errorf("native catalogue field %s: unexpected %T", key, fields[key])
			}
			o.AddStringField(key, value)
		}
	}
	return nil
}

// Write is called in the native mutation transaction. New telemetry owners use
// the append-only fast path without scanning existing owners. Mutable owners use
// per-operation temporary staging, not retained cached results.
func Write(ctx context.Context, exec Executor, objects []Object) error {
	if len(objects) == 0 {
		return nil
	}
	unique := make(map[string]Object, len(objects))
	for _, o := range objects {
		unique[o.Ref] = o
	}
	objects = objects[:0]
	for _, o := range unique {
		objects = append(objects, o)
	}
	var refs, signals, owners, roots, records, parents, resources, scopes, fingerprints []string
	var linkRefs, linkPaths, linkValues []string
	appendOnly := true
	paths := map[string][]string{}
	values := map[string][]string{}
	var pm pathMemo
	var identities [][2]string
	tokens := newTokenStage()
	for _, o := range objects {
		immutableContext := o.Signal == "" && (o.Owner == "resource" || o.Owner == "scope")
		if !o.NewOwner && !immutableContext {
			appendOnly = false
		}
		identities = identities[:0]
		for _, e := range o.Entries {
			path, pkey := pm.resolve(o.Owner, e)
			vkey := entryValueIdentity(e)
			identities = append(identities, [2]string{pkey, vkey})
			if !e.Attribute {
				continue
			}
			if _, exists := paths[pkey]; !exists {
				paths[pkey] = entryPathColumnsWithKey(pkey, o.Owner, path, e)
			}
			if _, exists := values[vkey]; !exists {
				values[vkey] = entryValueColumnsWithKey(vkey, e)
			}
			linkRefs = append(linkRefs, o.Ref)
			linkPaths = append(linkPaths, pkey)
			linkValues = append(linkValues, vkey)
		}
		if err := tokens.addObjectTokens(o); err != nil {
			return err
		}
		refs = append(refs, o.Ref)
		signals = append(signals, o.Signal)
		owners = append(owners, o.Owner)
		roots = append(roots, o.RootKey)
		records = append(records, o.RecordKey)
		parents = append(parents, o.ParentRef)
		resources = append(resources, o.ResourceRef)
		scopes = append(scopes, o.ScopeRef)
		fingerprints = append(fingerprints, ownerFingerprintPairs(o, identities))
	}
	ownerCols := [][]string{refs, signals, owners, roots, records, parents, resources, scopes, fingerprints}
	if appendOnly {
		return writeNewOwners(ctx, exec, ownerCols, paths, values, linkRefs, linkPaths, linkValues, tokens)
	}

	dropAll := func() {
		for _, tbl := range []string{
			"search_write_cand_pairs",
			"search_write_added_owners",
			"search_incoming_owners",
			"search_write_incoming_raw",
		} {
			_, _ = exec.ExecContext(ctx, "drop table if exists "+tbl)
		}
	}
	dropAll()
	defer dropAll()

	if err := stageOwnersTable(ctx, exec, "search_write_incoming_raw", ownerCols); err != nil {
		return err
	}
	run := func(q string, args ...any) error { _, err := exec.ExecContext(ctx, q, args...); return err }
	if err := run(`create or replace temp table search_incoming_owners as
	 select i.*, old.id as old_owner_id
	 from search_write_incoming_raw i
	 left join search_owners old using(ref)
	 where old.ref is null or old.fingerprint<>i.fingerprint`); err != nil {
		return err
	}
	if err := run(`create or replace temp table search_write_cand_pairs as
	 select distinct p.path_id, p.value_id
	 from search_postings p
	 join search_incoming_owners i on i.old_owner_id = p.owner_id
	 where i.old_owner_id is not null`); err != nil {
		return err
	}
	deletedPostings, err := exec.ExecContext(ctx, `delete from search_postings where owner_id in(select old_owner_id from search_incoming_owners where old_owner_id is not null)`)
	if err != nil {
		return err
	}
	oldCount, err := deletedPostings.RowsAffected()
	if err != nil {
		return err
	}
	if err := run(`insert into search_owners(ref,signal,owner,root_key,record_key,parent_ref,resource_ref,scope_ref,fingerprint)
	 select ref,signal,owner,root_key,record_key,nullif(parent_ref,''),nullif(resource_ref,''),nullif(scope_ref,''),fingerprint from search_incoming_owners
	 on conflict(ref) do update set signal=excluded.signal,owner=excluded.owner,root_key=excluded.root_key,record_key=excluded.record_key,parent_ref=excluded.parent_ref,resource_ref=excluded.resource_ref,scope_ref=excluded.scope_ref,fingerprint=excluded.fingerprint`); err != nil {
		return err
	}
	if err := run(`create or replace temp table search_write_added_owners as
	 select o.id, o.ref, o.signal, o.owner, o.record_key, i.local_id
	 from search_owners o
	 join search_incoming_owners i using(ref)`); err != nil {
		return err
	}
	if err := writeAttributePostings(ctx, exec, "search_write_added_owners", paths, values, linkRefs, linkPaths, linkValues); err != nil {
		return err
	}
	if err := tokens.write(ctx, exec, "search_write_added_owners", false); err != nil {
		return err
	}
	if oldCount > 0 {
		if err := pruneCandidatePathsAndValues(ctx, exec, "search_write_cand_pairs"); err != nil {
			return err
		}
	}
	return nil
}

func stageOwnersTable(ctx context.Context, exec Executor, tableName string, ownerCols [][]string) error {
	if _, err := exec.ExecContext(ctx, `create or replace temp table `+tableName+`(
		ref varchar not null,
		signal varchar not null,
		owner varchar not null,
		root_key varchar not null,
		record_key varchar not null,
		parent_ref varchar not null,
		resource_ref varchar not null,
		scope_ref varchar not null,
		fingerprint varchar not null,
		local_id uinteger not null
	)`); err != nil {
		return err
	}
	total := len(ownerCols[0])
	if total == 0 {
		return nil
	}
	names := []string{"ref", "signal", "owner", "root_key", "record_key", "parent_ref", "resource_ref", "scope_ref", "fingerprint"}
	if c, ok := exec.(connection); ok {
		fields := make([]arrow.Field, len(names)+1)
		for i, name := range names {
			fields[i] = arrow.Field{Name: name, Type: arrow.BinaryTypes.String}
		}
		fields[len(names)] = arrow.Field{Name: "local_id", Type: arrow.PrimitiveTypes.Uint32}
		schema := arrow.NewSchema(fields, nil)
		for start := 0; start < total; start += tokenChunkSize {
			end := min(start+tokenChunkSize, total)
			b := array.NewRecordBuilder(arrowbridge.Allocator(), schema)
			b.Reserve(end - start)
			for colIdx := range names {
				sb := b.Field(colIdx).(*array.StringBuilder)
				for row := start; row < end; row++ {
					sb.Append(ownerCols[colIdx][row])
				}
			}
			lb := b.Field(len(names)).(*array.Uint32Builder)
			for row := start; row < end; row++ {
				lb.Append(uint32(row))
			}
			rec := b.NewRecordBatch()
			err := arrowbridge.Insert(ctx, c.Conn, "insert into "+tableName+" select * from appended_data", rec)
			rec.Release()
			b.Release()
			if err != nil {
				return err
			}
		}
		return nil
	}
	for start := 0; start < total; start += tokenChunkSize {
		end := min(start+tokenChunkSize, total)
		localIDs := make([]uint32, end-start)
		for row := start; row < end; row++ {
			localIDs[row-start] = uint32(row)
		}
		args := make([]any, 0, len(ownerCols)+1)
		for colIdx := range ownerCols {
			args = append(args, ownerCols[colIdx][start:end])
		}
		args = append(args, localIDs)
		if _, err := exec.ExecContext(ctx, `insert into `+tableName+`
			select unnest(?::varchar[]), unnest(?::varchar[]), unnest(?::varchar[]),
			       unnest(?::varchar[]), unnest(?::varchar[]), unnest(?::varchar[]),
			       unnest(?::varchar[]), unnest(?::varchar[]), unnest(?::varchar[]), unnest(?::uinteger[])`,
			args...); err != nil {
			return err
		}
	}
	return nil
}

func writeAttributePostings(ctx context.Context, exec Executor, ownerTable string, paths, values map[string][]string, linkRefs, linkPaths, linkValues []string) error {
	if len(linkRefs) == 0 {
		return nil
	}
	var pi, po, pp, pk, pkey, pt, ps, pa []string
	for _, p := range paths {
		pi = append(pi, p[0])
		po = append(po, p[1])
		pp = append(pp, p[2])
		pk = append(pk, p[3])
		pkey = append(pkey, p[4])
		pt = append(pt, p[5])
		ps = append(ps, p[6])
		pa = append(pa, p[7])
	}
	for start := 0; start < len(pi); start += tokenChunkSize {
		end := min(start+tokenChunkSize, len(pi))
		if _, err := exec.ExecContext(ctx, `insert into search_paths(identity,owner,path,kind,key,key_text,attribute_scope,is_attribute)
			select i.* from (select unnest(?::varchar[]) identity,unnest(?::varchar[]) owner,unnest(?::varchar[])::json path,
			unnest(?::varchar[]) kind,unnest(?::varchar[]) key,unnest(?::varchar[]) key_text,unnest(?::varchar[]) attribute_scope,unnest(?::varchar[])::boolean is_attribute) i
			where not exists(select 1 from search_paths old where old.identity=i.identity)`,
			pi[start:end], po[start:end], pp[start:end], pk[start:end], pkey[start:end], pt[start:end], ps[start:end], pa[start:end]); err != nil {
			return err
		}
	}
	var vi, vk, vv []string
	for _, v := range values {
		vi = append(vi, v[0])
		vk = append(vk, v[1])
		vv = append(vv, v[2])
	}
	for start := 0; start < len(vi); start += tokenChunkSize {
		end := min(start+tokenChunkSize, len(vi))
		if _, err := exec.ExecContext(ctx, `insert into search_values(identity,kind,value)
			select i.* from(select unnest(?::varchar[]) identity,unnest(?::varchar[]) kind,unnest(?::varchar[]) value) i
			where not exists(select 1 from search_values old where old.identity=i.identity)`,
			vi[start:end], vk[start:end], vv[start:end]); err != nil {
			return err
		}
	}
	for start := 0; start < len(linkRefs); start += tokenChunkSize {
		end := min(start+tokenChunkSize, len(linkRefs))
		if _, err := exec.ExecContext(ctx, `insert into search_postings
			select distinct o.id,p.id,v.id from(select unnest(?::varchar[]) ref,unnest(?::varchar[]) path,unnest(?::varchar[]) value) i
			join `+ownerTable+` o using(ref)
			join search_paths p on p.identity=i.path join search_values v on v.identity=i.value`,
			linkRefs[start:end], linkPaths[start:end], linkValues[start:end]); err != nil {
			return err
		}
	}
	return nil
}
