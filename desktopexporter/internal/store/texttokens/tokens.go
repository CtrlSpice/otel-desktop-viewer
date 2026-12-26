// Package texttokens provides deterministic lowercase compound and alphanumeric
// token extraction, 256-bit byte trigram signatures, and exact token-bag
// matching shared across the search index, migration 030, and native DuckDB UDFs.
package texttokens

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"fmt"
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
