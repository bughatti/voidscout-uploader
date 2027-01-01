package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The log never grows past logMaxBytes: it moves to .old and a fresh file starts (2026-12-31: it had reached 40 MB).
func TestLogRotates(t *testing.T) {
	p := filepath.Join(t.TempDir(), "uploader.log")
	// an old oversized log is moved aside when the uploader starts
	if err := os.WriteFile(p, []byte(strings.Repeat("x", logMaxBytes+10)), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := openLogFile(p)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.f.Close() }()
	if st, _ := os.Stat(p); st.Size() != 0 {
		t.Fatalf("start: log is %d bytes, want a fresh file", st.Size())
	}
	if st, err := os.Stat(p + ".old"); err != nil || st.Size() != logMaxBytes+10 {
		t.Fatalf("start: .old missing or wrong size (%v)", err)
	}
	// writing past the limit starts a new file; the last line is in it
	line := []byte(strings.Repeat("y", 1023) + "\n")
	for i := 0; i < (logMaxBytes/len(line))+5; i++ {
		if _, err := w.Write(line); err != nil {
			t.Fatal(err)
		}
	}
	st, _ := os.Stat(p)
	old, _ := os.Stat(p + ".old")
	if st.Size() > logMaxBytes || old.Size() > logMaxBytes {
		t.Fatalf("sizes %d / %d, both must stay under %d", st.Size(), old.Size(), logMaxBytes)
	}
	if st.Size() == 0 {
		t.Fatal("nothing written after the rotation")
	}
}
