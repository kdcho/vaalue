package sysutil

import (
	"bytes"
	"sync"
	"testing"
)

type syncBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func TestAsyncWriterFlushesOnClose(t *testing.T) {
	dst := &syncBuf{}
	aw := NewAsyncWriter(dst, 16)
	_, _ = aw.Write([]byte("line-1\n"))
	_, _ = aw.Write([]byte("line-2\n"))
	if err := aw.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got, want := dst.String(), "line-1\nline-2\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
