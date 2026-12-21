package mcpserver

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
)

const (
	defaultMaxInlineBytes = 700 * 1024 // Keep structuredContent safely under the 1 MiB MCP App cap.
	defaultMaxCacheItems  = 32
	defaultMaxCacheBytes  = 16 * 1024 * 1024
)

type cacheEntry struct {
	id   string
	data []byte
}

// arrowCache is a bounded FIFO spill store for Arrow frames that would
// push CallToolResult.StructuredContent past the MCP App 1 MiB cap.
type arrowCache struct {
	mu         sync.Mutex
	maxItems   int
	maxBytes   int
	totalBytes int
	order      []string
	entries    map[string]cacheEntry
}

func newArrowCache(maxItems, maxBytes int) *arrowCache {
	if maxItems <= 0 {
		maxItems = defaultMaxCacheItems
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxCacheBytes
	}
	return &arrowCache{
		maxItems: maxItems,
		maxBytes: maxBytes,
		entries:  make(map[string]cacheEntry),
	}
}

func (c *arrowCache) Put(data []byte) (string, error) {
	if len(data) > c.maxBytes {
		return "", fmt.Errorf("arrow frame size %d bytes exceeds cache limit of %d bytes", len(data), c.maxBytes)
	}
	copied := make([]byte, len(data))
	copy(copied, data)
	id := randomHandleID()

	c.mu.Lock()
	defer c.mu.Unlock()

	c.entries[id] = cacheEntry{id: id, data: copied}
	c.order = append(c.order, id)
	c.totalBytes += len(copied)
	c.evictLocked()
	return id, nil
}

func (c *arrowCache) Get(id string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[id]
	if !ok {
		return nil, false
	}
	return entry.data, true
}

func (c *arrowCache) evictLocked() {
	for len(c.order) > 0 && (len(c.entries) > c.maxItems || c.totalBytes > c.maxBytes) {
		oldest := c.order[0]
		c.order = c.order[1:]
		if entry, ok := c.entries[oldest]; ok {
			c.totalBytes -= len(entry.data)
			delete(c.entries, oldest)
		}
	}
}

func randomHandleID() string {
	var buf [12]byte
	_, _ = rand.Read(buf[:])
	return "arrow_" + hex.EncodeToString(buf[:])
}
