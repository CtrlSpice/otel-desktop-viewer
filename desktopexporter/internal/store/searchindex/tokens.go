package searchindex

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowbridge"
	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/texttokens"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/google/uuid"
)

const (
	// MaxTokenBytes caps each indexed token on a UTF-8 rune boundary.
	MaxTokenBytes = texttokens.MaxTokenBytes

	tokenChunkSize = 65536

	SignalCodeResource   = signalCodeResource
	SignalCodeScope      = signalCodeScope
	SignalCodeSpan       = signalCodeSpan
	SignalCodeLog        = signalCodeLog
	SignalCodeMetric     = signalCodeMetric
	SignalCodeExperiment = signalCodeExperiment
)

const (
	signalCodeResource   uint8 = 0
	signalCodeScope      uint8 = 1
	signalCodeSpan       uint8 = 2
	signalCodeLog        uint8 = 3
	signalCodeMetric     uint8 = 4
	signalCodeExperiment uint8 = 5
)

// TokenMeta holds the scalar search metadata persisted in search_tokens.
type TokenMeta = texttokens.TokenMeta

type tokenRoot struct {
	signal   uint8
	rootID   string
	firstPos int
	firstLen int
	multi    bool
}

type extraRootKey struct {
	signal uint8
	rootID string
}

type tokenStage struct {
	tokens       []TokenMeta
	tokenIDs     map[string]uint32
	roots        []tokenRoot
	rootIDs      [6]map[string]uint32
	extraRootIDs map[extraRootKey]uint32
	postings     []uint64
	postSeen     map[uint64]struct{}
	tokenSeen    map[string]struct{}
	buf          []string
	keyTokenIDs  map[string][]uint32
	keySeen      map[string]struct{}
	keyBuf       []string
	tidSeen      map[uint32]struct{}
	tidBuf       []uint32
}

func newTokenStage() *tokenStage {
	return &tokenStage{
		tokenIDs:    map[string]uint32{},
		tokenSeen:   map[string]struct{}{},
		keyTokenIDs: map[string][]uint32{},
		keySeen:     map[string]struct{}{},
		tidSeen:     map[uint32]struct{}{},
	}
}

// PostingSignalCode maps a search_owners (signal, owner) pair to its root-grain
// search_token_postings signal code.
func PostingSignalCode(signal, owner string) uint8 {
	switch signal {
	case "":
		if owner == "scope" {
			return signalCodeScope
		}
		return signalCodeResource
	case "span":
		return signalCodeSpan
	case "log":
		return signalCodeLog
	case "metric":
		return signalCodeMetric
	default:
		return signalCodeExperiment
	}
}

func isLowerHex(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f')
}

func isCanonicalLowerUUID(s string) bool {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return false
	}
	for i := 0; i < 36; i++ {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			continue
		}
		if !isLowerHex(s[i]) {
			return false
		}
	}
	return true
}

func lowerHexByte(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9', b >= 'a' && b <= 'f':
		return b, true
	case b >= 'A' && b <= 'F':
		return b + ('a' - 'A'), true
	default:
		return 0, false
	}
}

func formatCompactUUID(raw string, dst *[36]byte) bool {
	if len(raw) != 32 {
		return false
	}
	dst[8], dst[13], dst[18], dst[23] = '-', '-', '-', '-'
	out := 0
	for i := 0; i < 32; i++ {
		if out == 8 || out == 13 || out == 18 || out == 23 {
			out++
		}
		c, ok := lowerHexByte(raw[i])
		if !ok {
			return false
		}
		dst[out] = c
		out++
	}
	return true
}

// CanonicalRootUUID extracts and normalizes the canonical hyphenated UUID string
// for a root or shared context owner from (signal, rootKey, recordKey).
func CanonicalRootUUID(signal, rootKey, recordKey string) (string, error) {
	raw := rootKey
	switch signal {
	case "":
		raw = recordKey
	case "span":
		raw, _, _ = strings.Cut(rootKey, ":")
	}
	if isCanonicalLowerUUID(raw) {
		return raw, nil
	}
	parsed, err := uuid.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("root UUID for signal=%q rootKey=%q recordKey=%q: %w", signal, rootKey, recordKey, err)
	}
	return parsed.String(), nil
}

// SignalFilterSQL returns the comma-joined utinyint codes allowed for signals.
func SignalFilterSQL(signals []string) string {
	var present [6]bool
	for _, sig := range signals {
		switch sig {
		case "span":
			present[signalCodeResource] = true
			present[signalCodeScope] = true
			present[signalCodeSpan] = true
		case "log":
			present[signalCodeResource] = true
			present[signalCodeScope] = true
			present[signalCodeLog] = true
		case "metric":
			present[signalCodeResource] = true
			present[signalCodeScope] = true
			present[signalCodeMetric] = true
		case "experiment":
			present[signalCodeExperiment] = true
		}
	}
	parts := make([]string, 0, 6)
	for code, ok := range present {
		if ok {
			parts = append(parts, fmt.Sprintf("%d::utinyint", code))
		}
	}
	if len(parts) == 0 {
		return "255::utinyint"
	}
	return strings.Join(parts, ",")
}

// DirectSignalCode returns the direct (non-context) signal code for a signal name.
func DirectSignalCode(signal string) uint8 {
	switch signal {
	case "span":
		return signalCodeSpan
	case "log":
		return signalCodeLog
	case "metric":
		return signalCodeMetric
	default:
		return signalCodeExperiment
	}
}

// ExtractTokens returns distinct lowercase compound and alphanumeric tokens in text.
func ExtractTokens(text string) []string {
	return texttokens.ExtractTokens(text)
}

// AppendExtractedTokens appends distinct lowercase compound and alphanumeric tokens
// from text into dst, using caller-owned seen for deduplication across entries.
func AppendExtractedTokens(dst []string, seen map[string]struct{}, text string) []string {
	return texttokens.AppendExtractedTokens(dst, seen, text)
}

// SignatureMask computes the 256-bit byte trigram signature for lowerTerm.
func SignatureMask(lowerTerm string) [4]uint64 {
	return texttokens.SignatureMask(lowerTerm)
}

// TokenHash returns the 64-bit MD5 prefix hash persisted in search_tokens.token_hash.
func TokenHash(lowerToken string) uint64 {
	return texttokens.TokenHash(lowerToken)
}

// ComputeTokenMeta computes hash, UTF-8 byte length, and 256-bit trigram signatures.
func ComputeTokenMeta(lowerToken string) TokenMeta {
	return texttokens.ComputeTokenMeta(lowerToken)
}

// TokenPredicateSQL builds a search_tokens filter predicate for word using param.
// Callers must bind strings.ToLower(word) as param so Go Unicode case-folding
// matches ingested tokens without depending on SQL lower().
func TokenPredicateSQL(word, param string) string {
	lowerTerm := strings.ToLower(word)
	if len(lowerTerm) == 0 {
		return "false"
	}
	if len(lowerTerm) < 3 {
		meta := ComputeTokenMeta(lowerTerm)
		return fmt.Sprintf("token_len = %d and token_hash = %d::ubigint and token = %s", meta.Len, meta.Hash, param)
	}
	sigs := SignatureMask(lowerTerm)
	parts := make([]string, 0, 6)
	for k := range sigs {
		if sigs[k] != 0 {
			m := strconv.FormatUint(sigs[k], 10)
			parts = append(parts, fmt.Sprintf("(sig%d & %s::ubigint) = %s::ubigint", k, m, m))
		}
	}
	parts = append(parts,
		fmt.Sprintf("token_len >= %d", len(lowerTerm)),
		"contains(token, "+param+")",
	)
	return strings.Join(parts, " and ")
}

// IsQuotedTextQuery reports whether value is wrapped in one matching quote pair.
func IsQuotedTextQuery(value string) bool {
	return texttokens.IsQuotedTextQuery(value)
}

func (ts *tokenStage) internToken(tok string) uint32 {
	if tid, ok := ts.tokenIDs[tok]; ok {
		return tid
	}
	tid := uint32(len(ts.tokens))
	ts.tokenIDs[tok] = tid
	ts.tokens = append(ts.tokens, ComputeTokenMeta(tok))
	return tid
}

func (ts *tokenStage) internRoot(sigCode uint8, rootID string) (uint32, bool) {
	if int(sigCode) < len(ts.rootIDs) {
		m := ts.rootIDs[sigCode]
		if m == nil {
			m = map[string]uint32{}
			ts.rootIDs[sigCode] = m
		}
		if idx, ok := m[rootID]; ok {
			return idx, true
		}
		idx := uint32(len(ts.roots))
		m[rootID] = idx
		ts.roots = append(ts.roots, tokenRoot{signal: sigCode, rootID: rootID})
		return idx, false
	}
	if ts.extraRootIDs == nil {
		ts.extraRootIDs = map[extraRootKey]uint32{}
	}
	k := extraRootKey{signal: sigCode, rootID: rootID}
	if idx, ok := ts.extraRootIDs[k]; ok {
		return idx, true
	}
	idx := uint32(len(ts.roots))
	ts.extraRootIDs[k] = idx
	ts.roots = append(ts.roots, tokenRoot{signal: sigCode, rootID: rootID})
	return idx, false
}

func (ts *tokenStage) internObjectRoot(sigCode uint8, signal, rootKey, recordKey string) (uint32, bool, error) {
	raw := rootKey
	switch signal {
	case "":
		raw = recordKey
	case "span":
		raw, _, _ = strings.Cut(rootKey, ":")
	}
	if isCanonicalLowerUUID(raw) {
		idx, existed := ts.internRoot(sigCode, raw)
		return idx, existed, nil
	}
	var uuidBuf [36]byte
	if int(sigCode) < len(ts.rootIDs) && formatCompactUUID(raw, &uuidBuf) {
		m := ts.rootIDs[sigCode]
		if m != nil {
			if idx, ok := m[string(uuidBuf[:])]; ok {
				return idx, true, nil
			}
		} else {
			m = map[string]uint32{}
			ts.rootIDs[sigCode] = m
		}
		rootID := string(uuidBuf[:])
		idx := uint32(len(ts.roots))
		m[rootID] = idx
		ts.roots = append(ts.roots, tokenRoot{signal: sigCode, rootID: rootID})
		return idx, false, nil
	}
	rootID, err := CanonicalRootUUID(signal, rootKey, recordKey)
	if err != nil {
		return 0, false, err
	}
	idx, existed := ts.internRoot(sigCode, rootID)
	return idx, existed, nil
}

func (ts *tokenStage) addUniqueTokenIDs(rootIdx uint32, existed bool, tids []uint32) {
	hi := uint64(rootIdx) << 32
	if !existed {
		start := len(ts.postings)
		ts.postings = slices.Grow(ts.postings, len(tids))
		for _, tid := range tids {
			ts.postings = append(ts.postings, hi|uint64(tid))
		}
		ts.roots[rootIdx].firstPos = start
		ts.roots[rootIdx].firstLen = len(tids)
		return
	}
	r := &ts.roots[rootIdx]
	if !r.multi {
		if ts.postSeen == nil {
			ts.postSeen = make(map[uint64]struct{}, r.firstLen*2+len(tids))
		}
		for _, packed := range ts.postings[r.firstPos : r.firstPos+r.firstLen] {
			ts.postSeen[packed] = struct{}{}
		}
		r.multi = true
	}
	for _, tid := range tids {
		packed := hi | uint64(tid)
		if _, dup := ts.postSeen[packed]; dup {
			continue
		}
		ts.postSeen[packed] = struct{}{}
		ts.postings = append(ts.postings, packed)
	}
}

func (ts *tokenStage) addUniqueTokens(sigCode uint8, rootID string, toks []string) {
	if len(toks) == 0 {
		return
	}
	rootIdx, existed := ts.internRoot(sigCode, rootID)
	hi := uint64(rootIdx) << 32
	if !existed {
		start := len(ts.postings)
		ts.postings = slices.Grow(ts.postings, len(toks))
		for _, tok := range toks {
			tid := ts.internToken(tok)
			ts.postings = append(ts.postings, hi|uint64(tid))
		}
		ts.roots[rootIdx].firstPos = start
		ts.roots[rootIdx].firstLen = len(toks)
		return
	}
	r := &ts.roots[rootIdx]
	if !r.multi {
		if ts.postSeen == nil {
			ts.postSeen = make(map[uint64]struct{}, r.firstLen*2+len(toks))
		}
		for _, packed := range ts.postings[r.firstPos : r.firstPos+r.firstLen] {
			ts.postSeen[packed] = struct{}{}
		}
		r.multi = true
	}
	for _, tok := range toks {
		tid := ts.internToken(tok)
		packed := hi | uint64(tid)
		if _, dup := ts.postSeen[packed]; dup {
			continue
		}
		ts.postSeen[packed] = struct{}{}
		ts.postings = append(ts.postings, packed)
	}
}

func (ts *tokenStage) addTokens(sigCode uint8, rootID string, toks []string) {
	if len(toks) == 0 {
		return
	}
	rootIdx, existed := ts.internRoot(sigCode, rootID)
	if !existed {
		if len(ts.tidSeen) > 0 {
			clear(ts.tidSeen)
		}
		ts.tidBuf = ts.tidBuf[:0]
		for _, tok := range toks {
			tid := ts.internToken(tok)
			if _, dup := ts.tidSeen[tid]; !dup {
				ts.tidSeen[tid] = struct{}{}
				ts.tidBuf = append(ts.tidBuf, tid)
			}
		}
		ts.addUniqueTokenIDs(rootIdx, false, ts.tidBuf)
		return
	}
	r := &ts.roots[rootIdx]
	if !r.multi {
		if ts.postSeen == nil {
			ts.postSeen = make(map[uint64]struct{}, r.firstLen*2+len(toks))
		}
		for _, packed := range ts.postings[r.firstPos : r.firstPos+r.firstLen] {
			ts.postSeen[packed] = struct{}{}
		}
		r.multi = true
	}
	hi := uint64(rootIdx) << 32
	for _, tok := range toks {
		tid := ts.internToken(tok)
		packed := hi | uint64(tid)
		if _, dup := ts.postSeen[packed]; dup {
			continue
		}
		ts.postSeen[packed] = struct{}{}
		ts.postings = append(ts.postings, packed)
	}
}

func (ts *tokenStage) addObjectTokens(o Object) error {
	if len(o.Entries) == 0 {
		return nil
	}
	if len(ts.tokenSeen) > 0 {
		clear(ts.tokenSeen)
	}
	if len(ts.tidSeen) > 0 {
		clear(ts.tidSeen)
	}
	ts.buf = ts.buf[:0]
	ts.tidBuf = ts.tidBuf[:0]
	for _, e := range o.Entries {
		if e.KeyText != "" {
			if tids, ok := ts.keyTokenIDs[e.KeyText]; ok {
				for _, tid := range tids {
					if _, dup := ts.tidSeen[tid]; !dup {
						ts.tidSeen[tid] = struct{}{}
						ts.tidBuf = append(ts.tidBuf, tid)
					}
				}
			} else if len(ts.keyTokenIDs) < 4096 && len(e.KeyText) <= 256 {
				if len(ts.keySeen) > 0 {
					clear(ts.keySeen)
				}
				ts.keyBuf = AppendExtractedTokens(ts.keyBuf[:0], ts.keySeen, e.KeyText)
				tids := make([]uint32, len(ts.keyBuf))
				for i, tok := range ts.keyBuf {
					tid := ts.internToken(tok)
					tids[i] = tid
					if _, dup := ts.tidSeen[tid]; !dup {
						ts.tidSeen[tid] = struct{}{}
						ts.tidBuf = append(ts.tidBuf, tid)
					}
				}
				ts.keyTokenIDs[e.KeyText] = tids
			} else {
				ts.buf = AppendExtractedTokens(ts.buf, ts.tokenSeen, e.KeyText)
			}
		}
		if !e.Container && e.NativeText != nil && *e.NativeText != "" {
			ts.buf = AppendExtractedTokens(ts.buf, ts.tokenSeen, *e.NativeText)
		}
	}
	for _, tok := range ts.buf {
		tid := ts.internToken(tok)
		if _, dup := ts.tidSeen[tid]; !dup {
			ts.tidSeen[tid] = struct{}{}
			ts.tidBuf = append(ts.tidBuf, tid)
		}
	}
	if len(ts.tidBuf) == 0 {
		return nil
	}
	sigCode := PostingSignalCode(o.Signal, o.Owner)
	rootIdx, existed, err := ts.internObjectRoot(sigCode, o.Signal, o.RootKey, o.RecordKey)
	if err != nil {
		return err
	}
	ts.addUniqueTokenIDs(rootIdx, existed, ts.tidBuf)
	return nil
}

// RootTokenWriter collects deduplicated root-grain tokens for a signal and
// replaces surviving roots cleanly inside a mutation transaction.
type RootTokenWriter struct {
	stage *tokenStage
}

// NewRootTokenWriter allocates a reusable collector for rebuilding root tokens.
func NewRootTokenWriter() *RootTokenWriter {
	return &RootTokenWriter{stage: newTokenStage()}
}

// AddText extracts tokens from scalar text and attaches them to (signalCode, rootID).
func (w *RootTokenWriter) AddText(signalCode uint8, rootID, text string) {
	if text == "" {
		return
	}
	if len(w.stage.tokenSeen) > 0 {
		clear(w.stage.tokenSeen)
	}
	w.stage.buf = AppendExtractedTokens(w.stage.buf[:0], w.stage.tokenSeen, text)
	if len(w.stage.buf) > 0 {
		w.stage.addUniqueTokens(signalCode, rootID, w.stage.buf)
	}
}

// AddVariant extracts tokens from a Parquet VARIANT payload and attaches them to (signalCode, rootID).
func (w *RootTokenWriter) AddVariant(signalCode uint8, rootID string, meta, val []byte, includeRoot bool) error {
	if len(meta) == 0 && len(val) == 0 {
		return nil
	}
	v, err := pv.New(meta, val)
	if err != nil {
		return err
	}
	if len(w.stage.tokenSeen) > 0 {
		clear(w.stage.tokenSeen)
	}
	w.stage.buf, err = texttokens.AppendVariantValueTokens(w.stage.buf[:0], w.stage.tokenSeen, v, includeRoot)
	if err != nil {
		return err
	}
	if len(w.stage.buf) > 0 {
		w.stage.addUniqueTokens(signalCode, rootID, w.stage.buf)
	}
	return nil
}

// ReplaceRoots removes prior postings for rootIDs under signalCode, inserts the
// collected replacement postings, and prunes any newly orphaned search_tokens.
func (w *RootTokenWriter) ReplaceRoots(ctx context.Context, exec Executor, signalCode uint8, rootIDs []string) error {
	if len(rootIDs) == 0 {
		return nil
	}
	dropAll := func() {
		for _, tbl := range []string{"search_gc_cand_tokens", "search_gc_target_roots"} {
			_, _ = exec.ExecContext(ctx, "drop table if exists "+tbl)
		}
	}
	dropAll()
	defer dropAll()

	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_target_roots as
		select distinct id from uuid_list(?)`, rootIDs); err != nil {
		return err
	}
	if _, err := exec.ExecContext(ctx, `create or replace temp table search_gc_cand_tokens as
		select distinct tp.token_id as id
		from search_token_postings tp
		where tp.signal = $1::utinyint and tp.root_id in (select id from search_gc_target_roots)`, int(signalCode)); err != nil {
		return err
	}
	if _, err := exec.ExecContext(ctx, `delete from search_token_postings
		where signal = $1::utinyint and root_id in (select id from search_gc_target_roots)`, int(signalCode)); err != nil {
		return err
	}
	if !w.stage.empty() {
		if err := w.stage.write(ctx, exec, "", false); err != nil {
			return err
		}
	}
	return pruneCandidateTokens(ctx, exec, "search_gc_cand_tokens")
}

func (ts *tokenStage) empty() bool {
	return ts == nil || len(ts.postings) == 0
}

// write persists tokens and deduplicated root-grain postings. When newContextsTable
// is non-empty, shared resource/scope postings (signals 0 and 1) are only emitted
// for newly inserted contexts so existing immutable contexts never gain duplicates
// and log ingest can skip redundant table scans when appendOnlyLogs is true.
func (ts *tokenStage) write(ctx context.Context, exec Executor, newContextsTable string, appendOnlyLogs bool) error {
	if ts.empty() {
		return nil
	}
	dropAll := func() {
		for _, tbl := range []string{"stream_existing_root_tokens", "stream_root_tokens", "stream_token_ids", "stream_token_links", "stream_tokens"} {
			_, _ = exec.ExecContext(ctx, "drop table if exists "+tbl)
		}
	}
	dropAll()
	defer dropAll()

	if err := ts.stageTokens(ctx, exec); err != nil {
		return err
	}
	if err := ts.stageTokenLinks(ctx, exec); err != nil {
		return err
	}
	if _, err := exec.ExecContext(ctx, `insert into search_tokens(token_hash, token_len, sig0, sig1, sig2, sig3, token)
		 select i.token_hash, i.token_len, i.sig0, i.sig1, i.sig2, i.sig3, i.token
		 from stream_tokens i
		 where not exists (
		     select 1 from search_tokens t where t.token_hash = i.token_hash and t.token = i.token
		 )`); err != nil {
		return err
	}
	if _, err := exec.ExecContext(ctx, `create or replace temp table stream_token_ids as
		 select st.local_id, t.id as token_id
		 from stream_tokens st
		 join search_tokens t on t.token_hash = st.token_hash and t.token = st.token`); err != nil {
		return err
	}

	contextFilter := ""
	if newContextsTable != "" {
		contextFilter = ` where l.signal not in (0::utinyint, 1::utinyint)
		    or exists (
		        select 1 from ` + newContextsTable + ` o
		        where o.signal = ''
		          and ((o.owner = 'resource' and l.signal = 0::utinyint) or (o.owner = 'scope' and l.signal = 1::utinyint))
		          and try_cast(o.record_key as uuid) = l.root_id::uuid
		    )`
	}
	if _, err := exec.ExecContext(ctx, `create or replace temp table stream_root_tokens as
		 select distinct l.signal, l.root_id::uuid as root_id, ti.token_id
		 from stream_token_links l
		 join stream_token_ids ti on ti.local_id = l.token_local_id`+contextFilter); err != nil {
		return err
	}

	existingSignalFilter := ""
	if appendOnlyLogs {
		existingSignalFilter = " where signal <> 3::utinyint"
		if newContextsTable != "" {
			existingSignalFilter = " where signal in (2::utinyint, 4::utinyint, 5::utinyint)"
		}
	}
	if _, err := exec.ExecContext(ctx, `create or replace temp table stream_existing_root_tokens as
		 select distinct p.signal, p.root_id, p.token_id
		 from search_token_postings p
		 join (select distinct signal, root_id from stream_root_tokens`+existingSignalFilter+`) r
		   on r.signal = p.signal and r.root_id = p.root_id`); err != nil {
		return err
	}

	_, err := exec.ExecContext(ctx, `insert into search_token_postings(signal, root_id, token_id)
		 select s.signal, s.root_id, s.token_id
		 from stream_root_tokens s
		 where not exists (
		     select 1 from stream_existing_root_tokens e
		     where e.signal = s.signal and e.root_id = s.root_id and e.token_id = s.token_id
		 )`)
	return err
}

func (ts *tokenStage) stageTokens(ctx context.Context, exec Executor) error {
	if _, err := exec.ExecContext(ctx, `create or replace temp table stream_tokens(
		local_id uinteger not null,
		token_hash ubigint not null,
		token_len uinteger not null,
		sig0 ubigint not null,
		sig1 ubigint not null,
		sig2 ubigint not null,
		sig3 ubigint not null,
		token varchar not null
	)`); err != nil {
		return err
	}
	if c, ok := exec.(connection); ok {
		schema := arrow.NewSchema([]arrow.Field{
			{Name: "local_id", Type: arrow.PrimitiveTypes.Uint32},
			{Name: "token_hash", Type: arrow.PrimitiveTypes.Uint64},
			{Name: "token_len", Type: arrow.PrimitiveTypes.Uint32},
			{Name: "sig0", Type: arrow.PrimitiveTypes.Uint64},
			{Name: "sig1", Type: arrow.PrimitiveTypes.Uint64},
			{Name: "sig2", Type: arrow.PrimitiveTypes.Uint64},
			{Name: "sig3", Type: arrow.PrimitiveTypes.Uint64},
			{Name: "token", Type: arrow.BinaryTypes.String},
		}, nil)
		for start := 0; start < len(ts.tokens); start += tokenChunkSize {
			end := min(start+tokenChunkSize, len(ts.tokens))
			b := array.NewRecordBuilder(arrowbridge.Allocator(), schema)
			b.Reserve(end - start)
			localCol := b.Field(0).(*array.Uint32Builder)
			hashCol := b.Field(1).(*array.Uint64Builder)
			lenCol := b.Field(2).(*array.Uint32Builder)
			sig0Col := b.Field(3).(*array.Uint64Builder)
			sig1Col := b.Field(4).(*array.Uint64Builder)
			sig2Col := b.Field(5).(*array.Uint64Builder)
			sig3Col := b.Field(6).(*array.Uint64Builder)
			tokCol := b.Field(7).(*array.StringBuilder)
			for i := start; i < end; i++ {
				m := ts.tokens[i]
				localCol.Append(uint32(i))
				hashCol.Append(m.Hash)
				lenCol.Append(m.Len)
				sig0Col.Append(m.Sig0)
				sig1Col.Append(m.Sig1)
				sig2Col.Append(m.Sig2)
				sig3Col.Append(m.Sig3)
				tokCol.Append(m.Token)
			}
			rec := b.NewRecordBatch()
			err := arrowbridge.Insert(ctx, c.Conn, "insert into stream_tokens select * from appended_data", rec)
			rec.Release()
			b.Release()
			if err != nil {
				return err
			}
		}
		return nil
	}
	for start := 0; start < len(ts.tokens); start += tokenChunkSize {
		end := min(start+tokenChunkSize, len(ts.tokens))
		n := end - start
		localIDs := make([]uint32, n)
		hashes := make([]string, n)
		lens := make([]uint32, n)
		sig0s, sig1s, sig2s, sig3s := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
		toks := make([]string, n)
		for i := start; i < end; i++ {
			idx := i - start
			m := ts.tokens[i]
			localIDs[idx] = uint32(i)
			hashes[idx] = strconv.FormatUint(m.Hash, 10)
			lens[idx] = m.Len
			sig0s[idx] = strconv.FormatUint(m.Sig0, 10)
			sig1s[idx] = strconv.FormatUint(m.Sig1, 10)
			sig2s[idx] = strconv.FormatUint(m.Sig2, 10)
			sig3s[idx] = strconv.FormatUint(m.Sig3, 10)
			toks[idx] = m.Token
		}
		if _, err := exec.ExecContext(ctx, `insert into stream_tokens
			select unnest(?::uinteger[]), unnest(?::varchar[])::ubigint, unnest(?::uinteger[]),
			       unnest(?::varchar[])::ubigint, unnest(?::varchar[])::ubigint,
			       unnest(?::varchar[])::ubigint, unnest(?::varchar[])::ubigint, unnest(?::varchar[])`,
			localIDs, hashes, lens, sig0s, sig1s, sig2s, sig3s, toks); err != nil {
			return err
		}
	}
	return nil
}

func (ts *tokenStage) stageTokenLinks(ctx context.Context, exec Executor) error {
	if _, err := exec.ExecContext(ctx, `create or replace temp table stream_token_links(
		signal utinyint not null,
		root_id varchar not null,
		token_local_id uinteger not null
	)`); err != nil {
		return err
	}
	if c, ok := exec.(connection); ok {
		schema := arrow.NewSchema([]arrow.Field{
			{Name: "signal", Type: arrow.PrimitiveTypes.Uint8},
			{Name: "root_id", Type: arrow.BinaryTypes.String},
			{Name: "token_local_id", Type: arrow.PrimitiveTypes.Uint32},
		}, nil)
		for start := 0; start < len(ts.postings); start += tokenChunkSize {
			end := min(start+tokenChunkSize, len(ts.postings))
			b := array.NewRecordBuilder(arrowbridge.Allocator(), schema)
			b.Reserve(end - start)
			sigCol := b.Field(0).(*array.Uint8Builder)
			rootCol := b.Field(1).(*array.StringBuilder)
			tokCol := b.Field(2).(*array.Uint32Builder)
			for i := start; i < end; i++ {
				packed := ts.postings[i]
				r := &ts.roots[packed>>32]
				sigCol.Append(r.signal)
				rootCol.Append(r.rootID)
				tokCol.Append(uint32(packed))
			}
			rec := b.NewRecordBatch()
			err := arrowbridge.Insert(ctx, c.Conn, "insert into stream_token_links select * from appended_data", rec)
			rec.Release()
			b.Release()
			if err != nil {
				return err
			}
		}
		return nil
	}
	for start := 0; start < len(ts.postings); start += tokenChunkSize {
		end := min(start+tokenChunkSize, len(ts.postings))
		n := end - start
		sigs := make([]int32, n)
		roots := make([]string, n)
		toks := make([]uint32, n)
		for i := start; i < end; i++ {
			idx := i - start
			packed := ts.postings[i]
			r := &ts.roots[packed>>32]
			sigs[idx] = int32(r.signal)
			roots[idx] = r.rootID
			toks[idx] = uint32(packed)
		}
		if _, err := exec.ExecContext(ctx, `insert into stream_token_links
			select unnest(?::integer[])::utinyint, unnest(?::varchar[]), unnest(?::uinteger[])`,
			sigs, roots, toks); err != nil {
			return err
		}
	}
	return nil
}
