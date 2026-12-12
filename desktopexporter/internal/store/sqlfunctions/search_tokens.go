package sqlfunctions

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"

	"github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/texttokens"
	pv "github.com/apache/arrow-go/v18/parquet/variant"
	"github.com/duckdb/duckdb-go/v2"
)

const (
	maxTokenMaskCacheEntries = 256
	maxTokenMaskSpecBytes    = 16 * 1024
)

type tokenMaskUDF struct {
	config duckdb.ScalarFuncConfig
}

type goFloatTextUDF struct {
	config duckdb.ScalarFuncConfig
}

type tokenMaskScratch struct {
	seen   map[string]struct{}
	tokens []string
}

type boundedTokenMaskCache struct {
	mu      sync.Mutex
	order   []string
	entries map[string][][]string
}

func (c *boundedTokenMaskCache) get(spec string) ([][]string, bool) {
	c.mu.Lock()
	terms, ok := c.entries[spec]
	c.mu.Unlock()
	return terms, ok
}

func (c *boundedTokenMaskCache) put(spec string, terms [][]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.entries[spec]; ok {
		return
	}
	if len(c.entries) >= maxTokenMaskCacheEntries {
		evict := c.order[0]
		copy(c.order, c.order[1:])
		c.order = c.order[:len(c.order)-1]
		delete(c.entries, evict)
	}
	c.entries[spec] = terms
	c.order = append(c.order, spec)
}

func (c *boundedTokenMaskCache) len() int {
	c.mu.Lock()
	n := len(c.entries)
	c.mu.Unlock()
	return n
}

var (
	tokenMaskTermCache = boundedTokenMaskCache{
		entries: make(map[string][][]string, maxTokenMaskCacheEntries),
	}
	tokenMaskPool = sync.Pool{
		New: func() any {
			return &tokenMaskScratch{seen: make(map[string]struct{}, 64)}
		},
	}
)

func parseTokenMaskTerms(spec string) ([][]string, error) {
	if len(spec) <= maxTokenMaskSpecBytes {
		if cached, ok := tokenMaskTermCache.get(spec); ok {
			return cached, nil
		}
	}
	var terms [][]string
	if err := json.Unmarshal([]byte(spec), &terms); err != nil {
		return nil, fmt.Errorf("otel_token_mask invalid spec: %w", err)
	}
	if len(spec) <= maxTokenMaskSpecBytes {
		tokenMaskTermCache.put(spec, terms)
	}
	return terms, nil
}

func (f *goFloatTextUDF) Config() duckdb.ScalarFuncConfig { return f.config }

func (f *goFloatTextUDF) Executor() duckdb.ScalarFuncExecutor {
	return duckdb.ScalarFuncExecutor{RowExecutor: func(args []driver.Value) (any, error) {
		if len(args) == 0 || args[0] == nil {
			return nil, nil
		}
		v, ok := args[0].(float64)
		if !ok {
			return nil, fmt.Errorf("otel_go_float_text expected float64, got %T", args[0])
		}
		return strconv.FormatFloat(v, 'g', -1, 64), nil
	}}
}

func variantPartsType(blob duckdb.TypeInfo) (duckdb.TypeInfo, error) {
	meta, err := duckdb.NewStructEntry(blob, "metadata")
	if err != nil {
		return nil, err
	}
	val, err := duckdb.NewStructEntry(blob, "value")
	if err != nil {
		return nil, err
	}
	return duckdb.NewStructInfo(meta, val)
}

func (f *tokenMaskUDF) Config() duckdb.ScalarFuncConfig { return f.config }

func (f *tokenMaskUDF) Executor() duckdb.ScalarFuncExecutor {
	return duckdb.ScalarFuncExecutor{RowExecutor: func(args []driver.Value) (any, error) {
		if len(args) < 2 || args[0] == nil {
			return uint64(0), nil
		}
		spec, ok := args[0].(string)
		if !ok || spec == "" {
			return uint64(0), nil
		}
		terms, err := parseTokenMaskTerms(spec)
		if err != nil {
			return nil, err
		}
		if len(terms) == 0 {
			return uint64(0), nil
		}

		scratch := tokenMaskPool.Get().(*tokenMaskScratch)
		clear(scratch.seen)
		scratch.tokens = scratch.tokens[:0]
		defer func() {
			clear(scratch.seen)
			scratch.tokens = scratch.tokens[:0]
			tokenMaskPool.Put(scratch)
		}()

		if fields, ok := args[1].(string); ok && fields != "" {
			scratch.tokens = texttokens.AppendExtractedTokens(scratch.tokens, scratch.seen, fields)
		}

		for _, rawArg := range args[2:] {
			if rawArg == nil {
				continue
			}
			parts, ok := rawArg.(map[string]any)
			if !ok {
				continue
			}
			meta, _ := parts["metadata"].([]byte)
			val, _ := parts["value"].([]byte)
			if len(meta) == 0 && len(val) == 0 {
				continue
			}
			v, vErr := pv.New(meta, val)
			if vErr != nil {
				return nil, vErr
			}
			scratch.tokens, err = texttokens.AppendVariantValueTokens(scratch.tokens, scratch.seen, v, false)
			if err != nil {
				return nil, err
			}
		}

		return texttokens.MatchTermsMask(scratch.tokens, terms), nil
	}}
}
