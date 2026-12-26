// Package texttokens provides deterministic lowercase compound and alphanumeric
// token extraction, 256-bit byte trigram signatures, and exact token-bag
// matching shared across the search index, migration 030, and native DuckDB UDFs.
package texttokens

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	pv "github.com/apache/arrow-go/v18/parquet/variant"
)

// MaxTokenBytes caps each indexed token on a UTF-8 rune boundary.
const MaxTokenBytes = 256

const (
	clsDelim uint8 = iota
	clsSep         // _ . : / ? = & % # @ + ~ -
	clsPlain       // 0-9 a-z A-Z
)

var asciiClass = func() [256]uint8 {
	var t [256]uint8
	for c := '0'; c <= '9'; c++ {
		t[c] = clsPlain
	}
	for c := 'a'; c <= 'z'; c++ {
		t[c] = clsPlain
	}
	for c := 'A'; c <= 'Z'; c++ {
		t[c] = clsPlain
	}
	for _, c := range "_.:/?=&%#@+~-" {
		t[c] = clsSep
	}
	return t
}()

type wordSpan struct {
	start int
	end   int
}

func isUnicodePlain(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

// TokenMeta holds scalar token metadata stored in search_tokens.
type TokenMeta struct {
	Token string
	Hash  uint64
	Len   uint32
	Sig0  uint64
	Sig1  uint64
	Sig2  uint64
	Sig3  uint64
}

// SplitWords splits value on token delimiter boundaries into non-empty words.
func SplitWords(value string) []string {
	var words []string
	i := 0
	n := len(value)
	for i < n {
		for i < n {
			b := value[i]
			if b < utf8.RuneSelf {
				if asciiClass[b] != clsDelim {
					break
				}
				i++
				continue
			}
			r, size := utf8.DecodeRuneInString(value[i:])
			if isUnicodePlain(r) {
				break
			}
			i += size
		}
		if i >= n {
			break
		}
		start := i
		for i < n {
			b := value[i]
			if b < utf8.RuneSelf {
				if asciiClass[b] == clsDelim {
					break
				}
				i++
				continue
			}
			r, size := utf8.DecodeRuneInString(value[i:])
			if !isUnicodePlain(r) {
				break
			}
			i += size
		}
		words = append(words, value[start:i])
	}
	if words == nil {
		return []string{}
	}
	return words
}

func capTokenBytes(tok string, limit int) string {
	if len(tok) <= limit {
		return tok
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(tok[cut]) {
		cut--
	}
	return tok[:cut]
}

// ExtractTokens returns distinct lowercase compound and alphanumeric tokens in text.
func ExtractTokens(text string) []string {
	if text == "" {
		return nil
	}
	return AppendExtractedTokens(nil, map[string]struct{}{}, text)
}

// AppendExtractedTokens appends distinct lowercase compound and alphanumeric tokens
// from text into dst, using caller-owned seen for deduplication across entries.
func AppendExtractedTokens(dst []string, seen map[string]struct{}, text string) []string {
	if text == "" {
		return dst
	}
	firstUpper := -1
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c >= utf8.RuneSelf {
			return appendExtractedTokensUTF8(dst, seen, strings.ToLower(text))
		}
		if c >= 'A' && c <= 'Z' && firstUpper < 0 {
			firstUpper = i
		}
	}
	if firstUpper < 0 {
		return appendExtractedTokensLowerASCII(dst, seen, text)
	}
	if len(text) <= MaxTokenBytes {
		var buf [MaxTokenBytes]byte
		copy(buf[:firstUpper], text[:firstUpper])
		for i := firstUpper; i < len(text); i++ {
			c := text[i]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			buf[i] = c
		}
		return appendExtractedTokensLowerASCIIBuf(dst, seen, text, buf[:len(text)])
	}
	var b strings.Builder
	b.Grow(len(text))
	b.WriteString(text[:firstUpper])
	for i := firstUpper; i < len(text); i++ {
		c := text[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return appendExtractedTokensLowerASCII(dst, seen, b.String())
}

func appendExtractedTokensLowerASCII(dst []string, seen map[string]struct{}, s string) []string {
	var mixedBuf [16]wordSpan
	mixedCount := 0
	overflowStart := -1
	lastMixedEnd := 0

	n := len(s)
	i := 0
	for i < n {
		for i < n && asciiClass[s[i]] == clsDelim {
			i++
		}
		if i >= n {
			break
		}
		start := i
		hasSep := false
		hasPlain := false
		for i < n {
			cls := asciiClass[s[i]]
			if cls == clsDelim {
				break
			}
			if cls == clsSep {
				hasSep = true
			} else {
				hasPlain = true
			}
			i++
		}
		end := i
		tokEnd := end
		if tokEnd-start > MaxTokenBytes {
			tokEnd = start + MaxTokenBytes
		}
		tok := s[start:tokEnd]
		if _, ok := seen[tok]; !ok {
			seen[tok] = struct{}{}
			dst = append(dst, tok)
		}
		if hasSep && hasPlain {
			if mixedCount < len(mixedBuf) {
				mixedBuf[mixedCount] = wordSpan{start: start, end: end}
				mixedCount++
			} else if overflowStart < 0 {
				overflowStart = start
			}
			lastMixedEnd = end
		}
	}

	if mixedCount == 0 {
		return dst
	}

	for m := 0; m < mixedCount; m++ {
		dst = appendPlainTokensLowerASCII(dst, seen, s, mixedBuf[m].start, mixedBuf[m].end)
	}
	if overflowStart >= 0 {
		dst = appendPlainTokensLowerASCII(dst, seen, s, overflowStart, lastMixedEnd)
	}
	return dst
}

func appendPlainTokensLowerASCII(dst []string, seen map[string]struct{}, s string, start, end int) []string {
	i := start
	for i < end {
		for i < end && asciiClass[s[i]] != clsPlain {
			i++
		}
		if i >= end {
			break
		}
		pStart := i
		for i < end && asciiClass[s[i]] == clsPlain {
			i++
		}
		pEnd := i
		if pEnd-pStart > MaxTokenBytes {
			pEnd = pStart + MaxTokenBytes
		}
		tok := s[pStart:pEnd]
		if _, ok := seen[tok]; !ok {
			seen[tok] = struct{}{}
			dst = append(dst, tok)
		}
	}
	return dst
}

func appendExtractedTokensLowerASCIIBuf(dst []string, seen map[string]struct{}, orig string, buf []byte) []string {
	var mixedBuf [16]wordSpan
	mixedCount := 0
	overflowStart := -1
	lastMixedEnd := 0
	var lowerStr string

	n := len(buf)
	i := 0
	for i < n {
		for i < n && asciiClass[buf[i]] == clsDelim {
			i++
		}
		if i >= n {
			break
		}
		start := i
		hasSep := false
		hasPlain := false
		for i < n {
			cls := asciiClass[buf[i]]
			if cls == clsDelim {
				break
			}
			if cls == clsSep {
				hasSep = true
			} else {
				hasPlain = true
			}
			i++
		}
		end := i
		dst, lowerStr = appendASCIIBufToken(dst, seen, orig, buf, lowerStr, start, end)
		if hasSep && hasPlain {
			if mixedCount < len(mixedBuf) {
				mixedBuf[mixedCount] = wordSpan{start: start, end: end}
				mixedCount++
			} else if overflowStart < 0 {
				overflowStart = start
			}
			lastMixedEnd = end
		}
	}

	if mixedCount == 0 {
		return dst
	}

	for m := 0; m < mixedCount; m++ {
		dst, lowerStr = appendPlainTokensLowerASCIIBuf(dst, seen, orig, buf, lowerStr, mixedBuf[m].start, mixedBuf[m].end)
	}
	if overflowStart >= 0 {
		dst, _ = appendPlainTokensLowerASCIIBuf(dst, seen, orig, buf, lowerStr, overflowStart, lastMixedEnd)
	}
	return dst
}

func appendPlainTokensLowerASCIIBuf(dst []string, seen map[string]struct{}, orig string, buf []byte, lowerStr string, start, end int) ([]string, string) {
	i := start
	for i < end {
		for i < end && asciiClass[buf[i]] != clsPlain {
			i++
		}
		if i >= end {
			break
		}
		pStart := i
		for i < end && asciiClass[buf[i]] == clsPlain {
			i++
		}
		dst, lowerStr = appendASCIIBufToken(dst, seen, orig, buf, lowerStr, pStart, i)
	}
	return dst, lowerStr
}

func appendASCIIBufToken(dst []string, seen map[string]struct{}, orig string, buf []byte, lowerStr string, start, end int) ([]string, string) {
	if _, ok := seen[string(buf[start:end])]; ok {
		return dst, lowerStr
	}
	var tok string
	if string(buf[start:end]) == orig[start:end] {
		tok = orig[start:end]
	} else {
		if lowerStr == "" {
			lowerStr = string(buf)
		}
		tok = lowerStr[start:end]
	}
	seen[tok] = struct{}{}
	return append(dst, tok), lowerStr
}

func appendExtractedTokensUTF8(dst []string, seen map[string]struct{}, lower string) []string {
	var mixedBuf [16]wordSpan
	mixedCount := 0
	overflowStart := -1
	lastMixedEnd := 0

	n := len(lower)
	i := 0
	for i < n {
		for i < n {
			b := lower[i]
			if b < utf8.RuneSelf {
				if asciiClass[b] != clsDelim {
					break
				}
				i++
				continue
			}
			r, size := utf8.DecodeRuneInString(lower[i:])
			if isUnicodePlain(r) {
				break
			}
			i += size
		}
		if i >= n {
			break
		}
		start := i
		hasSep := false
		hasPlain := false
		for i < n {
			b := lower[i]
			if b < utf8.RuneSelf {
				cls := asciiClass[b]
				if cls == clsDelim {
					break
				}
				if cls == clsSep {
					hasSep = true
				} else {
					hasPlain = true
				}
				i++
				continue
			}
			r, size := utf8.DecodeRuneInString(lower[i:])
			if !isUnicodePlain(r) {
				break
			}
			hasPlain = true
			i += size
		}
		end := i
		tok := capTokenBytes(lower[start:end], MaxTokenBytes)
		if tok != "" {
			if _, ok := seen[tok]; !ok {
				seen[tok] = struct{}{}
				dst = append(dst, tok)
			}
		}
		if hasSep && hasPlain {
			if mixedCount < len(mixedBuf) {
				mixedBuf[mixedCount] = wordSpan{start: start, end: end}
				mixedCount++
			} else if overflowStart < 0 {
				overflowStart = start
			}
			lastMixedEnd = end
		}
	}

	if mixedCount == 0 {
		return dst
	}

	for m := 0; m < mixedCount; m++ {
		dst = appendPlainTokensUTF8(dst, seen, lower, mixedBuf[m].start, mixedBuf[m].end)
	}
	if overflowStart >= 0 {
		dst = appendPlainTokensUTF8(dst, seen, lower, overflowStart, lastMixedEnd)
	}
	return dst
}

func appendPlainTokensUTF8(dst []string, seen map[string]struct{}, lower string, start, end int) []string {
	i := start
	for i < end {
		for i < end {
			b := lower[i]
			if b < utf8.RuneSelf {
				if asciiClass[b] == clsPlain {
					break
				}
				i++
				continue
			}
			r, size := utf8.DecodeRuneInString(lower[i:end])
			if isUnicodePlain(r) {
				break
			}
			i += size
		}
		if i >= end {
			break
		}
		pStart := i
		for i < end {
			b := lower[i]
			if b < utf8.RuneSelf {
				if asciiClass[b] != clsPlain {
					break
				}
				i++
				continue
			}
			r, size := utf8.DecodeRuneInString(lower[i:end])
			if !isUnicodePlain(r) {
				break
			}
			i += size
		}
		tok := capTokenBytes(lower[pStart:i], MaxTokenBytes)
		if tok != "" {
			if _, ok := seen[tok]; !ok {
				seen[tok] = struct{}{}
				dst = append(dst, tok)
			}
		}
	}
	return dst
}

// SignatureMask computes the 256-bit byte trigram signature for lowerTerm.
func SignatureMask(lowerTerm string) [4]uint64 {
	var sigs [4]uint64
	if len(lowerTerm) < 3 {
		return sigs
	}
	b0 := uint32(lowerTerm[0])
	b1 := uint32(lowerTerm[1])
	for i := 2; i < len(lowerTerm); i++ {
		b2 := uint32(lowerTerm[i])
		h1 := ((b0*31+b1)*31 + b2) & 255
		h2 := ((b0*131+b1)*131 + b2) & 255
		sigs[h1>>6] |= uint64(1) << (h1 & 63)
		sigs[h2>>6] |= uint64(1) << (h2 & 63)
		b0, b1 = b1, b2
	}
	return sigs
}

// TokenHash returns the 64-bit MD5 prefix hash stored in search_tokens.token_hash.
func TokenHash(lowerToken string) uint64 {
	var sum [md5.Size]byte
	if len(lowerToken) <= MaxTokenBytes {
		var buf [MaxTokenBytes]byte
		n := copy(buf[:], lowerToken)
		sum = md5.Sum(buf[:n])
	} else {
		sum = md5.Sum([]byte(lowerToken))
	}
	return binary.BigEndian.Uint64(sum[:8])
}

// ComputeTokenMeta computes hash, UTF-8 byte length, and 256-bit trigram signatures.
func ComputeTokenMeta(lowerToken string) TokenMeta {
	sigs := SignatureMask(lowerToken)
	return TokenMeta{
		Token: lowerToken,
		Hash:  TokenHash(lowerToken),
		Len:   uint32(len(lowerToken)),
		Sig0:  sigs[0],
		Sig1:  sigs[1],
		Sig2:  sigs[2],
		Sig3:  sigs[3],
	}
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

// AppendVariantValueTokens appends extracted tokens from a Parquet VARIANT value
// following the same key and leaf-scalar rules as catalogue ingestion.
func AppendVariantValueTokens(dst []string, seen map[string]struct{}, v pv.Value, includeRoot bool) ([]string, error) {
	switch x := v.Value().(type) {
	case nil:
		if includeRoot {
			dst = AppendExtractedTokens(dst, seen, "null")
		}
	case string:
		dst = AppendExtractedTokens(dst, seen, x)
	case bool:
		dst = AppendExtractedTokens(dst, seen, strconv.FormatBool(x))
	case int8:
		dst = AppendExtractedTokens(dst, seen, strconv.FormatInt(int64(x), 10))
	case int16:
		dst = AppendExtractedTokens(dst, seen, strconv.FormatInt(int64(x), 10))
	case int32:
		dst = AppendExtractedTokens(dst, seen, strconv.FormatInt(int64(x), 10))
	case int64:
		dst = AppendExtractedTokens(dst, seen, strconv.FormatInt(x, 10))
	case float64:
		dst = AppendExtractedTokens(dst, seen, strconv.FormatFloat(x, 'g', -1, 64))
	case []byte:
		dst = AppendExtractedTokens(dst, seen, base64.StdEncoding.EncodeToString(x))
	case pv.ArrayValue:
		for i := uint32(0); i < x.Len(); i++ {
			child, err := x.Value(i)
			if err != nil {
				return dst, err
			}
			var cErr error
			dst, cErr = AppendVariantValueTokens(dst, seen, child, true)
			if cErr != nil {
				return dst, cErr
			}
		}
	case pv.ObjectValue:
		for key, field := range x.Values() {
			if key != "" {
				dst = AppendExtractedTokens(dst, seen, key)
			}
			var fErr error
			dst, fErr = AppendVariantValueTokens(dst, seen, field, true)
			if fErr != nil {
				return dst, fErr
			}
		}
	default:
		return dst, fmt.Errorf("unsupported catalogue native type %v", v.Type())
	}
	return dst, nil
}

// MatchesWord reports whether a token in tokens matches lowerWord under the
// index contract (<3 bytes requires exact match, while >=3 bytes allows substring).
func MatchesWord(tokens []string, lowerWord string) bool {
	if lowerWord == "" {
		return false
	}
	if len(lowerWord) < 3 {
		for _, tok := range tokens {
			if tok == lowerWord {
				return true
			}
		}
		return false
	}
	for _, tok := range tokens {
		if strings.Contains(tok, lowerWord) {
			return true
		}
	}
	return false
}

// MatchTermsMask evaluates each term (slice of lowercase query words) against
// tokens and returns a 64-bit mask of matching terms. Term i is satisfied iff
// every word in terms[i] matches at least one token in tokens.
func MatchTermsMask(tokens []string, terms [][]string) uint64 {
	var mask uint64
	limit := min(len(terms), 64)
	for i := range limit {
		words := terms[i]
		if len(words) == 0 {
			continue
		}
		matched := true
		for _, w := range words {
			if !MatchesWord(tokens, w) {
				matched = false
				break
			}
		}
		if matched {
			mask |= uint64(1) << uint(i)
		}
	}
	return mask
}

type compiledTerm struct {
	wordBits uint64
	wordIdxs []int
	empty    bool
}

// CompiledTerms stores deduplicated lowercase query words and per-term bit
// mappings for streaming, allocation-free evaluation against text and VARIANT
// payloads.
type CompiledTerms struct {
	words       []string
	wordBytes   [][]byte
	allWordMask uint64
	terms       []compiledTerm
	wide        bool
	empty       bool
}

// CompileTerms precompiles terms (up to 64 entries) for repeated streaming
// evaluation by TermMatchState.
func CompileTerms(terms [][]string) *CompiledTerms {
	limit := min(len(terms), 64)
	ct := &CompiledTerms{
		terms: make([]compiledTerm, limit),
	}
	wordIdx := make(map[string]int, limit)
	hasActiveTerm := false

	for i := range limit {
		raw := terms[i]
		if len(raw) == 0 {
			ct.terms[i].empty = true
			continue
		}
		invalid := false
		for _, w := range raw {
			if w == "" {
				invalid = true
				break
			}
		}
		if invalid {
			ct.terms[i].empty = true
			continue
		}
		hasActiveTerm = true
		idxs := make([]int, 0, len(raw))
		for _, w := range raw {
			idx, ok := wordIdx[w]
			if !ok {
				idx = len(ct.words)
				wordIdx[w] = idx
				ct.words = append(ct.words, w)
				ct.wordBytes = append(ct.wordBytes, []byte(w))
			}
			idxs = append(idxs, idx)
		}
		ct.terms[i].wordIdxs = idxs
	}

	if !hasActiveTerm || len(ct.words) == 0 {
		ct.empty = true
		return ct
	}

	if len(ct.words) <= 64 {
		if len(ct.words) == 64 {
			ct.allWordMask = ^uint64(0)
		} else {
			ct.allWordMask = (uint64(1) << uint(len(ct.words))) - 1
		}
		for i := range ct.terms {
			if ct.terms[i].empty {
				continue
			}
			var bitsMask uint64
			for _, idx := range ct.terms[i].wordIdxs {
				bitsMask |= uint64(1) << uint(idx)
			}
			ct.terms[i].wordBits = bitsMask
		}
	} else {
		ct.wide = true
	}

	return ct
}

// Empty reports whether no term in ct can ever match.
func (ct *CompiledTerms) Empty() bool {
	return ct == nil || ct.empty
}

// TermMatchState holds reusable per-row matching state for streaming token
// evaluation without allocating intermediate token slices or hash maps.
type TermMatchState struct {
	ct      *CompiledTerms
	matched uint64
	wide    []bool
	rem     int
	buf     [MaxTokenBytes]byte
}

// Reset prepares s to match a new row against ct.
func (s *TermMatchState) Reset(ct *CompiledTerms) {
	s.ct = ct
	s.matched = 0
	if ct == nil || ct.empty {
		s.rem = 0
		return
	}
	s.rem = len(ct.words)
	if ct.wide {
		if cap(s.wide) < len(ct.words) {
			s.wide = make([]bool, len(ct.words))
		} else {
			s.wide = s.wide[:len(ct.words)]
			clear(s.wide)
		}
	}
}

// Done reports whether every query word across all terms has matched.
func (s *TermMatchState) Done() bool {
	return s.rem == 0
}

// Mask returns the 64-bit term match bitmask identical to MatchTermsMask.
func (s *TermMatchState) Mask() uint64 {
	if s.ct == nil || s.ct.empty {
		return 0
	}
	var out uint64
	if !s.ct.wide {
		m := s.matched
		for i, term := range s.ct.terms {
			if !term.empty && (m&term.wordBits) == term.wordBits {
				out |= uint64(1) << uint(i)
			}
		}
		return out
	}
	for i, term := range s.ct.terms {
		if term.empty {
			continue
		}
		ok := true
		for _, idx := range term.wordIdxs {
			if !s.wide[idx] {
				ok = false
				break
			}
		}
		if ok {
			out |= uint64(1) << uint(i)
		}
	}
	return out
}

func (s *TermMatchState) matchTokenBytes(tok []byte) {
	if len(tok) == 0 || s.rem == 0 {
		return
	}
	ct := s.ct
	if !ct.wide {
		remMask := ct.allWordMask &^ s.matched
		for remMask != 0 {
			idx := bits.TrailingZeros64(remMask)
			remMask &^= uint64(1) << uint(idx)
			w := ct.wordBytes[idx]
			var hit bool
			if len(w) < 3 {
				hit = bytes.Equal(tok, w)
			} else {
				hit = bytes.Contains(tok, w)
			}
			if hit {
				s.matched |= uint64(1) << uint(idx)
				s.rem--
			}
		}
		return
	}
	for idx, w := range ct.wordBytes {
		if s.wide[idx] {
			continue
		}
		var hit bool
		if len(w) < 3 {
			hit = bytes.Equal(tok, w)
		} else {
			hit = bytes.Contains(tok, w)
		}
		if hit {
			s.wide[idx] = true
			s.rem--
			if s.rem == 0 {
				return
			}
		}
	}
}

func (s *TermMatchState) matchTokenString(tok string) {
	if len(tok) == 0 || s.rem == 0 {
		return
	}
	ct := s.ct
	if !ct.wide {
		remMask := ct.allWordMask &^ s.matched
		for remMask != 0 {
			idx := bits.TrailingZeros64(remMask)
			remMask &^= uint64(1) << uint(idx)
			w := ct.words[idx]
			var hit bool
			if len(w) < 3 {
				hit = tok == w
			} else {
				hit = strings.Contains(tok, w)
			}
			if hit {
				s.matched |= uint64(1) << uint(idx)
				s.rem--
			}
		}
		return
	}
	for idx, w := range ct.words {
		if s.wide[idx] {
			continue
		}
		var hit bool
		if len(w) < 3 {
			hit = tok == w
		} else {
			hit = strings.Contains(tok, w)
		}
		if hit {
			s.wide[idx] = true
			s.rem--
			if s.rem == 0 {
				return
			}
		}
	}
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func isUnicodePlainRune(r rune) bool {
	if r < utf8.RuneSelf {
		return asciiClass[r] == clsPlain
	}
	return isUnicodePlain(r)
}

func isUnicodeCompoundRune(r rune) bool {
	if r < utf8.RuneSelf {
		return asciiClass[r] != clsDelim
	}
	return isUnicodePlain(r)
}

func (s *TermMatchState) copyLowerASCII(text string, start, end int) []byte {
	n := min(end-start, MaxTokenBytes)
	dst := s.buf[:n]
	for k := 0; k < n; k++ {
		c := text[start+k]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		dst[k] = c
	}
	return dst
}

func (s *TermMatchState) copyLowerASCIIBytes(data []byte, start, end int) []byte {
	n := min(end-start, MaxTokenBytes)
	dst := s.buf[:n]
	for k := 0; k < n; k++ {
		c := data[start+k]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		dst[k] = c
	}
	return dst
}

// MatchText streams extracted compound and alphanumeric tokens from text into s,
// matching the exact semantics of AppendExtractedTokens + MatchTermsMask.
func (s *TermMatchState) MatchText(text string) {
	if text == "" || s.rem == 0 {
		return
	}
	if isASCIIString(text) {
		i := 0
		n := len(text)
		for i < n {
			for i < n && asciiClass[text[i]] == clsDelim {
				i++
			}
			if i >= n {
				break
			}
			start := i
			hasPunct := false
			for i < n && asciiClass[text[i]] != clsDelim {
				if asciiClass[text[i]] != clsPlain {
					hasPunct = true
				}
				i++
			}
			s.matchTokenBytes(s.copyLowerASCII(text, start, i))
			if s.rem == 0 {
				return
			}
			if hasPunct {
				j := start
				for j < i {
					for j < i && asciiClass[text[j]] != clsPlain {
						j++
					}
					if j >= i {
						break
					}
					pStart := j
					for j < i && asciiClass[text[j]] == clsPlain {
						j++
					}
					s.matchTokenBytes(s.copyLowerASCII(text, pStart, j))
					if s.rem == 0 {
						return
					}
				}
			}
		}
		return
	}

	lower := strings.ToLower(text)
	i := 0
	n := len(lower)
	for i < n {
		r, sz := utf8.DecodeRuneInString(lower[i:])
		if !isUnicodeCompoundRune(r) {
			i += sz
			continue
		}
		start := i
		hasPunct := false
		for i < n {
			r, sz = utf8.DecodeRuneInString(lower[i:])
			if !isUnicodeCompoundRune(r) {
				break
			}
			if !isUnicodePlainRune(r) {
				hasPunct = true
			}
			i += sz
		}
		tok := capTokenBytes(lower[start:i], MaxTokenBytes)
		s.matchTokenString(tok)
		if s.rem == 0 {
			return
		}
		if hasPunct {
			j := start
			for j < i {
				r, sz = utf8.DecodeRuneInString(lower[j:])
				if !isUnicodePlainRune(r) {
					j += sz
					continue
				}
				pStart := j
				for j < i {
					r, sz = utf8.DecodeRuneInString(lower[j:])
					if !isUnicodePlainRune(r) {
						break
					}
					j += sz
				}
				ptok := capTokenBytes(lower[pStart:j], MaxTokenBytes)
				s.matchTokenString(ptok)
				if s.rem == 0 {
					return
				}
			}
		}
	}
}

func (s *TermMatchState) matchASCIIBytes(data []byte) {
	if len(data) == 0 || s.rem == 0 {
		return
	}
	i := 0
	n := len(data)
	for i < n {
		for i < n && asciiClass[data[i]] == clsDelim {
			i++
		}
		if i >= n {
			break
		}
		start := i
		hasPunct := false
		for i < n && asciiClass[data[i]] != clsDelim {
			if asciiClass[data[i]] != clsPlain {
				hasPunct = true
			}
			i++
		}
		s.matchTokenBytes(s.copyLowerASCIIBytes(data, start, i))
		if s.rem == 0 {
			return
		}
		if hasPunct {
			j := start
			for j < i {
				for j < i && asciiClass[data[j]] != clsPlain {
					j++
				}
				if j >= i {
					break
				}
				pStart := j
				for j < i && asciiClass[data[j]] == clsPlain {
					j++
				}
				s.matchTokenBytes(s.copyLowerASCIIBytes(data, pStart, j))
				if s.rem == 0 {
					return
				}
			}
		}
	}
}

// MatchVariantValue streams tokens from a Parquet VARIANT value into s,
// matching the exact semantics of AppendVariantValueTokens + MatchTermsMask
// while stopping early once all query words have matched.
func (s *TermMatchState) MatchVariantValue(v pv.Value, includeRoot bool) error {
	if s.rem == 0 {
		return nil
	}
	switch x := v.Value().(type) {
	case nil:
		if includeRoot {
			s.matchTokenBytes([]byte("null"))
		}
	case string:
		s.MatchText(x)
	case bool:
		if x {
			s.matchTokenBytes([]byte("true"))
		} else {
			s.matchTokenBytes([]byte("false"))
		}
	case int8:
		var numBuf [24]byte
		s.matchASCIIBytes(strconv.AppendInt(numBuf[:0], int64(x), 10))
	case int16:
		var numBuf [24]byte
		s.matchASCIIBytes(strconv.AppendInt(numBuf[:0], int64(x), 10))
	case int32:
		var numBuf [24]byte
		s.matchASCIIBytes(strconv.AppendInt(numBuf[:0], int64(x), 10))
	case int64:
		var numBuf [24]byte
		s.matchASCIIBytes(strconv.AppendInt(numBuf[:0], x, 10))
	case float64:
		var numBuf [32]byte
		s.matchASCIIBytes(strconv.AppendFloat(numBuf[:0], x, 'g', -1, 64))
	case []byte:
		s.MatchText(base64.StdEncoding.EncodeToString(x))
	case pv.ArrayValue:
		for i := uint32(0); i < x.Len() && s.rem > 0; i++ {
			child, err := x.Value(i)
			if err != nil {
				return err
			}
			if err := s.MatchVariantValue(child, true); err != nil {
				return err
			}
		}
	case pv.ObjectValue:
		for key, field := range x.Values() {
			if key != "" {
				s.MatchText(key)
				if s.rem == 0 {
					return nil
				}
			}
			if err := s.MatchVariantValue(field, true); err != nil {
				return err
			}
			if s.rem == 0 {
				return nil
			}
		}
	default:
		return fmt.Errorf("unsupported catalogue native type %v", v.Type())
	}
	return nil
}
