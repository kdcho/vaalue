// Package sysutil provides lightweight OS & I/O helpers that keep hot snipe
// goroutines free from disk-I/O stalls and CPU starvation.
package sysutil

import (
	"io"
	"sync"
)

// AsyncWriter wraps an io.Writer with a non-blocking buffered channel and a
// dedicated background writer goroutine, so log.Printf calls on snipe hot paths
// never block on Windows WriteFile syscalls or antivirus real-time scans.
type AsyncWriter struct {
	dst    io.Writer
	ch     chan []byte
	done   chan struct{}
	mu     sync.Mutex
	closed bool
}

// NewAsyncWriter starts a background writer draining up to bufSize queued log
// entries into dst. Call Close on shutdown to flush remaining entries.
func NewAsyncWriter(dst io.Writer, bufSize int) *AsyncWriter {
	if bufSize <= 0 {
		bufSize = 1024
	}
	w := &AsyncWriter{
		dst:  dst,
		ch:   make(chan []byte, bufSize),
		done: make(chan struct{}),
	}
	go w.loop()
	return w
}

func (w *AsyncWriter) loop() {
	defer close(w.done)
	for b := range w.ch {
		_, _ = w.dst.Write(b)
	}
}

// Write copies p and enqueues it without blocking. If the buffer is full (e.g.
// disk completely stalled), the line is dropped rather than stalling a snipe.
func (w *AsyncWriter) Write(p []byte) (int, error) {
	cp := make([]byte, len(p))
	copy(cp, p)

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return len(p), nil
	}
	select {
	case w.ch <- cp:
	default:
	}
	w.mu.Unlock()
	return len(p), nil
}

// Close flushes all queued log entries to the underlying writer.
func (w *AsyncWriter) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	close(w.ch)
	w.mu.Unlock()
	<-w.done
	return nil
}
