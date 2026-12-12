// Package texttokens provides deterministic lowercase compound and alphanumeric
// token extraction, 256-bit byte trigram signatures, and exact token-bag
// matching shared across the search index, migration 030, and native DuckDB UDFs.
package texttokens

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	pv "github.com/apache/arrow-go/v18/parquet/variant"
)

// MaxTokenBytes caps each indexed token on a UTF-8 rune boundary.
const MaxTokenBytes = 256

var (
	splitText    = regexp.MustCompile(`[^\p{L}\p{N}_.:/?=&%#@+~-]+`)
	plainTokenRe = regexp.MustCompile(`[\p{L}\p{N}]+`)
)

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
	parts := splitText.Split(value, -1)
	words := parts[:0]
	for _, word := range parts {
		if word != "" {
			words = append(words, word)
		}
	}
	return words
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
	return AppendExtractedTokens(nil, map[string]struct{}{}, text)
}

// AppendExtractedTokens appends distinct lowercase compound and alphanumeric tokens
// from text into dst, using caller-owned seen for deduplication across entries.
func AppendExtractedTokens(dst []string, seen map[string]struct{}, text string) []string {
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
	for _, tok := range SplitWords(lower) {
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

// TokenHash returns the 64-bit MD5 prefix hash stored in search_tokens.token_hash.
func TokenHash(lowerToken string) uint64 {
	sum := md5.Sum([]byte(lowerToken))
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
