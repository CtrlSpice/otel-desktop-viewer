package sqlfunctions

import (
	"context"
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

type boundedTokenMaskCache struct {
	mu      sync.RWMutex
	order   []string
	entries map[string]*texttokens.CompiledTerms
}

func (c *boundedTokenMaskCache) getEntry(spec string) (*texttokens.CompiledTerms, bool) {
	c.mu.RLock()
	compiled, ok := c.entries[spec]
	c.mu.RUnlock()
	return compiled, ok
}

func (c *boundedTokenMaskCache) put(spec string, compiled *texttokens.CompiledTerms) {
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
	c.entries[spec] = compiled
	c.order = append(c.order, spec)
}

func (c *boundedTokenMaskCache) len() int {
	c.mu.RLock()
	n := len(c.entries)
	c.mu.RUnlock()
	return n
}

var tokenMaskTermCache = boundedTokenMaskCache{
	entries: make(map[string]*texttokens.CompiledTerms, maxTokenMaskCacheEntries),
}

func parseTokenMaskCompiled(spec string) (*texttokens.CompiledTerms, error) {
	if len(spec) <= maxTokenMaskSpecBytes {
		if cached, ok := tokenMaskTermCache.getEntry(spec); ok {
			return cached, nil
		}
	}
	var terms [][]string
	if err := json.Unmarshal([]byte(spec), &terms); err != nil {
		return nil, fmt.Errorf("otel_token_mask invalid spec: %w", err)
	}
	compiled := texttokens.CompileTerms(terms)
	if len(spec) <= maxTokenMaskSpecBytes {
		tokenMaskTermCache.put(spec, compiled)
	}
	return compiled, nil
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
	return duckdb.ScalarFuncExecutor{
		ChunkContextExecutor: func(_ context.Context, chunk *duckdb.ChunkIteratorState) error {
			var (
				lastSpec     string
				hasLastSpec  bool
				lastCompiled *texttokens.CompiledTerms
				state        texttokens.TermMatchState
			)
			for row, err := range chunk.Rows() {
				if err != nil {
					return err
				}
				colCount := row.ColumnCount()
				if colCount < 2 {
					if err := row.SetResult(uint64(0)); err != nil {
						return err
					}
					continue
				}
				spec, ok := (*row.GetValuePtr(0)).(string)
				if !ok || spec == "" {
					if err := row.SetResult(uint64(0)); err != nil {
						return err
					}
					continue
				}
				if !hasLastSpec || spec != lastSpec {
					compiled, pErr := parseTokenMaskCompiled(spec)
					if pErr != nil {
						return pErr
					}
					lastSpec = spec
					hasLastSpec = true
					lastCompiled = compiled
				}
				if lastCompiled == nil || lastCompiled.Empty() {
					if err := row.SetResult(uint64(0)); err != nil {
						return err
					}
					continue
				}

				state.Reset(lastCompiled)
				if fields, ok := (*row.GetValuePtr(1)).(string); ok && fields != "" {
					state.MatchText(fields)
				}
				for colIdx := 2; colIdx < colCount && !state.Done(); colIdx++ {
					rawArg := *row.GetValuePtr(colIdx)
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
						return vErr
					}
					if err := state.MatchVariantValue(v, false); err != nil {
						return err
					}
				}
				if err := row.SetResult(state.Mask()); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
