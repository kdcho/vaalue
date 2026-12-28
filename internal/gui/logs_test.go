package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTailFileLines(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.log")
	got, err := tailFileLines(missing, 10)
	if err != nil || !strings.Contains(got, "no log entries") {
		t.Fatalf("missing log: got=%q err=%v", got, err)
	}

	p := filepath.Join(dir, "vaalue.log")
	var b strings.Builder
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	if err := os.WriteFile(p, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}

	got, err = tailFileLines(p, 5)
	if err != nil {
		t.Fatalf("tailFileLines: %v", err)
	}
	lines := strings.Split(got, "\n")
	if len(lines) != 5 || lines[0] != "line 46" || lines[4] != "line 50" {
		t.Fatalf("unexpected tail: %v", lines)
	}
}
