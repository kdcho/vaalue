package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// QueryCache persists browser-hash -> server-canonical-ID mappings on disk so
// restarts don't re-POST /api/trade/search for searches
// whose canonical ID is already known.
type QueryCache struct {
	path string

	mu      sync.RWMutex
	entries map[string]string
}

// LoadQueryCache reads an existing JSON cache from path, or starts an empty
// cache if the file does not exist (or cannot be decoded).
func LoadQueryCache(path string) *QueryCache {
	qc := &QueryCache{
		path:    path,
		entries: make(map[string]string),
	}
	if path == "" {
		return qc
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return qc
	}
	var m map[string]string
	if json.Unmarshal(data, &m) == nil && m != nil {
		qc.entries = m
	}
	return qc
}

func cacheKey(ref SearchRef) string {
	return ref.Realm + "\x00" + ref.League + "\x00" + ref.Hash
}

// Get returns the cached canonical query ID for ref, if present.
func (qc *QueryCache) Get(ref SearchRef) (string, bool) {
	if qc == nil {
		return "", false
	}
	qc.mu.RLock()
	id, ok := qc.entries[cacheKey(ref)]
	qc.mu.RUnlock()
	return id, ok && id != ""
}

// Set stores a canonical query ID for ref and flushes the cache to disk.
func (qc *QueryCache) Set(ref SearchRef, canonicalID string) {
	if qc == nil || canonicalID == "" {
		return
	}
	qc.mu.Lock()
	qc.entries[cacheKey(ref)] = canonicalID
	qc.saveLocked()
	qc.mu.Unlock()
}

// Delete removes any cached canonical ID for ref and flushes the cache.
func (qc *QueryCache) Delete(ref SearchRef) {
	if qc == nil {
		return
	}
	qc.mu.Lock()
	k := cacheKey(ref)
	if _, ok := qc.entries[k]; ok {
		delete(qc.entries, k)
		qc.saveLocked()
	}
	qc.mu.Unlock()
}

func (qc *QueryCache) saveLocked() {
	if qc.path == "" {
		return
	}
	data, err := json.MarshalIndent(qc.entries, "", "  ")
	if err != nil {
		return
	}
	dir := filepath.Dir(qc.path)
	tmp, err := os.CreateTemp(dir, "query_cache_*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	_ = os.Rename(tmpPath, qc.path)
}
