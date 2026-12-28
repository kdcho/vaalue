package pricecheck

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxHistoryEntries = 100

// HistoryEntry records one checked item for the Session Loot Tracker.
type HistoryEntry struct {
	ID             string  `json:"id"`
	CheckedAtMs    int64   `json:"checkedAtMs"`
	DisplayName    string  `json:"displayName"`
	BaseType       string  `json:"baseType"`
	Rarity         string  `json:"rarity"`
	ItemClass      string  `json:"itemClass"`
	Ilvl           int     `json:"ilvl"`
	PrimaryDisplay string  `json:"primaryDisplay"`
	EstimatedDiv   float64 `json:"estimatedDiv"`
	EstimatedChaos float64 `json:"estimatedChaos"`
	SampleCount    int     `json:"sampleCount"`
	Confidence     string  `json:"confidence"`
	RawClipboard   string  `json:"rawClipboard"`
	TradeURL       string  `json:"tradeUrl,omitempty"`
}

// HistorySummary is pushed to the UI for the Session Loot Tracker panel.
type HistorySummary struct {
	Entries         []HistoryEntry `json:"entries"`
	TotalDiv        float64        `json:"totalDiv"`
	TotalChaos      float64        `json:"totalChaos"`
	TotalItems      int            `json:"totalItems"`
}

// History persists recent price checks to disk (optional) and tracks session total value.
type History struct {
	mu      sync.Mutex
	path    string
	persist bool
	entries []HistoryEntry
}

// NewHistory creates a History store, loading any previously saved entries if path != "".
func NewHistory(path string, persist bool) *History {
	h := &History{path: path, persist: persist}
	if path != "" && persist {
		if raw, err := os.ReadFile(path); err == nil {
			var loaded []HistoryEntry
			if json.Unmarshal(raw, &loaded) == nil {
				if len(loaded) > maxHistoryEntries {
					loaded = loaded[:maxHistoryEntries]
				}
				h.entries = loaded
			}
		}
	}
	return h
}

// SetPersist toggles saving history to disk.
func (h *History) SetPersist(persist bool) {
	h.mu.Lock()
	h.persist = persist
	h.mu.Unlock()
}

// Record inserts or updates the latest check for an item (deduplicating back-to-back
// re-queries of the exact same clipboard text within the same session).
func (h *History) Record(e HistoryEntry) HistorySummary {
	h.mu.Lock()
	defer h.mu.Unlock()

	if e.ID == "" {
		e.ID = fmt.Sprintf("pc-%d", time.Now().UnixNano())
	}
	if e.CheckedAtMs == 0 {
		e.CheckedAtMs = time.Now().UnixMilli()
	}

	// Update in place if the same raw clipboard text is already among recent entries.
	replaced := false
	for i := range h.entries {
		if h.entries[i].RawClipboard == e.RawClipboard && e.RawClipboard != "" {
			e.ID = h.entries[i].ID
			h.entries = append(h.entries[:i], h.entries[i+1:]...)
			h.entries = append([]HistoryEntry{e}, h.entries...)
			replaced = true
			break
		}
	}
	if !replaced {
		h.entries = append([]HistoryEntry{e}, h.entries...)
		if len(h.entries) > maxHistoryEntries {
			h.entries = h.entries[:maxHistoryEntries]
		}
	}
	h.saveLocked()
	return h.summaryLocked()
}

// Remove deletes one entry by ID.
func (h *History) Remove(id string) HistorySummary {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, e := range h.entries {
		if e.ID == id {
			h.entries = append(h.entries[:i], h.entries[i+1:]...)
			break
		}
	}
	h.saveLocked()
	return h.summaryLocked()
}

// Clear empties the session history.
func (h *History) Clear() HistorySummary {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries = nil
	h.saveLocked()
	return h.summaryLocked()
}

// Summary returns the current history list and summed session value.
func (h *History) Summary() HistorySummary {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.summaryLocked()
}

func (h *History) summaryLocked() HistorySummary {
	cp := make([]HistoryEntry, len(h.entries))
	copy(cp, h.entries)
	var totDiv, totChaos float64
	for _, e := range cp {
		totDiv += e.EstimatedDiv
		totChaos += e.EstimatedChaos
	}
	return HistorySummary{
		Entries:    cp,
		TotalDiv:   round2(totDiv),
		TotalChaos: round1(totChaos),
		TotalItems: len(cp),
	}
}

func (h *History) saveLocked() {
	if !h.persist || h.path == "" {
		return
	}
	raw, err := json.MarshalIndent(h.entries, "", "  ")
	if err != nil {
		return
	}
	dir := filepath.Dir(h.path)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0755)
	}
	tmp := h.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err == nil {
		_ = os.Rename(tmp, h.path)
	}
}
