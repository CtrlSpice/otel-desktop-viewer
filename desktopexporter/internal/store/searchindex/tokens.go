package searchindex

import (
	"context"
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/arrowbridge"
	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
)

const (
	// MaxTokenBytes caps each indexed token on a UTF-8 rune boundary.
	MaxTokenBytes = 256

	tokenChunkSize = 65536

	signalCodeContext    uint8 = 0
	signalCodeSpan       uint8 = 1
	signalCodeLog        uint8 = 2
	signalCodeMetric     uint8 = 3
	signalCodeExperiment uint8 = 4
)

var plainTokenRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

// TokenMeta holds the scalar search metadata persisted in search_tokens.
type TokenMeta struct {
	Token string
	Hash  uint64
	Len   uint32
	Sig0  uint64
	Sig1  uint64
	Sig2  uint64
	Sig3  uint64
}

type tokenPostLink struct {
	ownerLocalID uint32
	signal       uint8
	ownerKind    uint8
	tokenLocalID uint32
}

type tokenStage struct {
	tokens   []TokenMeta
	tokenIDs map[string]uint32
	postings []tokenPostLink
	seen     map[string]struct{}
	buf      []string
}

func newTokenStage() *tokenStage {
	return &tokenStage{
		tokenIDs: map[string]uint32{},
		seen:     map[string]struct{}{},
	}
}

// SignalCode maps a search_owners.signal value to its search_token_postings signal code.
func SignalCode(signal string) uint8 {
	switch signal {
	case "":
		return signalCodeContext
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

// OwnerKindCode maps a search_owners.owner value to its compact owner_kind code.
func OwnerKindCode(owner string) uint8 {
	switch owner {
	case "resource":
		return ownerKindResource
	case "scope":
		return ownerKindScope
	case "span":
		return ownerKindSpan
	case "event", "link":
		return ownerKindSpanChild
	case "log":
		return ownerKindLog
	case "metric":
		return ownerKindMetric
	case "datapoint":
		return ownerKindDatapoint
	case "exemplar":
		return ownerKindExemplar
	default:
		return ownerKindExperiment
	}
}

// SignalFilterSQL returns the comma-joined utinyint codes allowed for signals.
func SignalFilterSQL(signals []string) string {
	var present [5]bool
	for _, sig := range signals {
		switch sig {
		case "span":
			present[signalCodeContext] = true
			present[signalCodeSpan] = true
		case "log":
			present[signalCodeContext] = true
			present[signalCodeLog] = true
		case "metric":
			present[signalCodeContext] = true
			present[signalCodeMetric] = true
		case "experiment":
			present[signalCodeExperiment] = true
		}
	}
	parts := make([]string, 0, 5)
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

func capTokenBytes(tok string, limit int) string {
	if len(tok) <= limit {
		return tok
	}
	cut := 0
	for i := range tok {
		if i > limit {
			break
		}
		cut = i
	}
	return tok[:cut]
}

// ExtractTokens returns distinct lowercase compound and alphanumeric tokens in text.
func ExtractTokens(text string) []string {
	return appendExtractedTokens(nil, map[string]struct{}{}, text)
}

func appendExtractedTokens(dst []string, seen map[string]struct{}, text string) []string {
	if text == "" {
		return dst
	}
	lower := strings.ToLower(text)
	add := func(tok string) {
		if tok == "" {
			return
		}
		tok = capTokenBytes(tok, MaxTokenBytes)
		if tok == "" {
			return
		}
		if _, ok := seen[tok]; ok {
			return
		}
		seen[tok] = struct{}{}
		dst = append(dst, tok)
	}
	for _, tok := range splitWords(lower) {
		add(tok)
	}
	for _, tok := range plainTokenRe.FindAllString(lower, -1) {
		add(tok)
	}
	return dst
}

// SignatureMask computes the 256-bit byte trigram signature for lowerTerm.
func SignatureMask(lowerTerm string) [4]uint64 {
	var sigs [4]uint64
	if len(lowerTerm) < 3 {
		return sigs
	}
	for i := 0; i+2 < len(lowerTerm); i++ {
		b0 := uint32(lowerTerm[i])
		b1 := uint32(lowerTerm[i+1])
		b2 := uint32(lowerTerm[i+2])
		h1 := ((b0*31+b1)*31 + b2) & 255
		h2 := ((b0*131+b1)*131 + b2) & 255
		sigs[h1>>6] |= uint64(1) << (h1 & 63)
		sigs[h2>>6] |= uint64(1) << (h2 & 63)
	}
	return sigs
}

// ComputeTokenMeta computes hash, UTF-8 byte length, and 256-bit trigram signatures.
func ComputeTokenMeta(lowerToken string) TokenMeta {
	sum := md5.Sum([]byte(lowerToken))
	sigs := SignatureMask(lowerToken)
	return TokenMeta{
		Token: lowerToken,
		Hash:  binary.BigEndian.Uint64(sum[:8]),
		Len:   uint32(len(lowerToken)),
		Sig0:  sigs[0],
		Sig1:  sigs[1],
		Sig2:  sigs[2],
		Sig3:  sigs[3],
	}
}

// TokenPredicateSQL builds a search_tokens filter predicate for word using param.
func TokenPredicateSQL(word, param string) string {
	lowerTerm := strings.ToLower(word)
	if len(lowerTerm) == 0 {
		return "false"
	}
	if len(lowerTerm) < 3 {
		meta := ComputeTokenMeta(lowerTerm)
		return fmt.Sprintf("token_len = %d and token_hash = %d::ubigint and token = lower(%s)", meta.Len, meta.Hash, param)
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
		"contains(token, lower("+param+"))",
	)
	return strings.Join(parts, " and ")
}

// IsQuotedTextQuery reports whether value is wrapped in one matching quote pair.
func IsQuotedTextQuery(value string) bool {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) <= 2 {
		return false
	}
	quote := trimmed[0]
	if (quote != '"' && quote != '\'') || trimmed[len(trimmed)-1] != quote {
		return false
	}
	for i := 1; i < len(trimmed)-1; i++ {
		if trimmed[i] == '\\' {
			i++
			continue
		}
		if trimmed[i] == quote {
			if i+1 < len(trimmed)-1 && trimmed[i+1] == quote {
				i++
				continue
			}
			return false
		}
	}
	return true
}

func (ts *tokenStage) addOwnerTokens(ownerLocalID uint32, signal, owner string, entries []Entry) {
	if len(entries) == 0 {
		return
	}
	clear(ts.seen)
	ts.buf = ts.buf[:0]
	for _, e := range entries {
		if e.KeyText != "" {
			ts.buf = appendExtractedTokens(ts.buf, ts.seen, e.KeyText)
		}
		if !e.Container && e.NativeText != nil {
			ts.buf = appendExtractedTokens(ts.buf, ts.seen, *e.NativeText)
		}
	}
	if len(ts.buf) == 0 {
		return
	}
	sigCode := SignalCode(signal)
	kindCode := OwnerKindCode(owner)
	for _, tok := range ts.buf {
		tid, ok := ts.tokenIDs[tok]
		if !ok {
			tid = uint32(len(ts.tokens))
			ts.tokenIDs[tok] = tid
			ts.tokens = append(ts.tokens, ComputeTokenMeta(tok))
		}
		ts.postings = append(ts.postings, tokenPostLink{
			ownerLocalID: ownerLocalID,
			signal:       sigCode,
			ownerKind:    kindCode,
			tokenLocalID: tid,
		})
	}
}

func (ts *tokenStage) empty() bool {
	return ts == nil || len(ts.postings) == 0
}

func (ts *tokenStage) write(ctx context.Context, exec Executor, ownerTable string) error {
	if ts.empty() {
		return nil
	}
	dropAll := func() {
		for _, tbl := range []string{"stream_token_ids", "stream_token_links", "stream_tokens"} {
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
	for _, stmt := range []string{
		`insert into search_tokens(token_hash, token_len, sig0, sig1, sig2, sig3, token)
		 select i.token_hash, i.token_len, i.sig0, i.sig1, i.sig2, i.sig3, i.token
		 from stream_tokens i
		 where not exists (
		     select 1 from search_tokens t where t.token_hash = i.token_hash and t.token = i.token
		 )`,
		`create or replace temp table stream_token_ids as
		 select st.local_id, t.id as token_id
		 from stream_tokens st
		 join search_tokens t on t.token_hash = st.token_hash and t.token = st.token`,
		`insert into search_token_postings(signal, owner_kind, owner_id, token_id)
		 select l.signal, l.owner_kind, o.id, ti.token_id
		 from stream_token_links l
		 join ` + ownerTable + ` o on o.local_id = l.owner_local_id
		 join stream_token_ids ti on ti.local_id = l.token_local_id`,
	} {
		if _, err := exec.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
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
			for i := start; i < end; i++ {
				m := ts.tokens[i]
				b.Field(0).(*array.Uint32Builder).Append(uint32(i))
				b.Field(1).(*array.Uint64Builder).Append(m.Hash)
				b.Field(2).(*array.Uint32Builder).Append(m.Len)
				b.Field(3).(*array.Uint64Builder).Append(m.Sig0)
				b.Field(4).(*array.Uint64Builder).Append(m.Sig1)
				b.Field(5).(*array.Uint64Builder).Append(m.Sig2)
				b.Field(6).(*array.Uint64Builder).Append(m.Sig3)
				b.Field(7).(*array.StringBuilder).Append(m.Token)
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
		owner_local_id uinteger not null,
		signal utinyint not null,
		owner_kind utinyint not null,
		token_local_id uinteger not null
	)`); err != nil {
		return err
	}
	if c, ok := exec.(connection); ok {
		schema := arrow.NewSchema([]arrow.Field{
			{Name: "owner_local_id", Type: arrow.PrimitiveTypes.Uint32},
			{Name: "signal", Type: arrow.PrimitiveTypes.Uint8},
			{Name: "owner_kind", Type: arrow.PrimitiveTypes.Uint8},
			{Name: "token_local_id", Type: arrow.PrimitiveTypes.Uint32},
		}, nil)
		for start := 0; start < len(ts.postings); start += tokenChunkSize {
			end := min(start+tokenChunkSize, len(ts.postings))
			b := array.NewRecordBuilder(arrowbridge.Allocator(), schema)
			b.Reserve(end - start)
			for i := start; i < end; i++ {
				p := ts.postings[i]
				b.Field(0).(*array.Uint32Builder).Append(p.ownerLocalID)
				b.Field(1).(*array.Uint8Builder).Append(p.signal)
				b.Field(2).(*array.Uint8Builder).Append(p.ownerKind)
				b.Field(3).(*array.Uint32Builder).Append(p.tokenLocalID)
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
		owners, toks := make([]uint32, n), make([]uint32, n)
		sigs, kinds := make([]int32, n), make([]int32, n)
		for i := start; i < end; i++ {
			idx := i - start
			p := ts.postings[i]
			owners[idx] = p.ownerLocalID
			sigs[idx] = int32(p.signal)
			kinds[idx] = int32(p.ownerKind)
			toks[idx] = p.tokenLocalID
		}
		if _, err := exec.ExecContext(ctx, `insert into stream_token_links
			select unnest(?::uinteger[]), unnest(?::integer[])::utinyint, unnest(?::integer[])::utinyint, unnest(?::uinteger[])`,
			owners, sigs, kinds, toks); err != nil {
			return err
		}
	}
	return nil
}
