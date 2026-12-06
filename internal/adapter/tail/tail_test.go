package tail_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/controltower127/controltower127/internal/adapter/tail"
)

func tempFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "log.jsonl")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestPropertyChunkedWritesEqualsWholeParse is the tail's central property: for
// any split of a valid log into arbitrary write boundaries, the sequence of
// complete lines seen equals the sequence from parsing the whole file.
func TestPropertyChunkedWritesEqualsWholeParse(t *testing.T) {
	dir, err := os.MkdirTemp("", "ct127-tail-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, 6).Draw(t, "n")
		var lines []string
		for i := 0; i < n; i++ {
			lines = append(lines, rapid.StringMatching(`[^\n\r]*`).Draw(t, "line"))
		}
		content := strings.Join(lines, "\n")
		if n > 0 {
			content += "\n"
		}
		split := rapid.IntRange(0, len(content)).Draw(t, "split")

		p := filepath.Join(dir, "log.jsonl")
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		tl, err := tail.OpenFromStart(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content[:split]), 0o644); err != nil {
			t.Fatal(err)
		}
		first, err := tl.Read()
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(content[split:]); err != nil {
			t.Fatal(err)
		}
		f.Close()
		second, err := tl.Read()
		if err != nil {
			t.Fatal(err)
		}

		var got []string
		for _, l := range append(first.Lines, second.Lines...) {
			got = append(got, string(l))
		}
		// Empty lines are separators, not records.
		var want []string
		for _, l := range lines {
			if l != "" {
				want = append(want, l)
			}
		}
		if len(got) != len(want) {
			t.Fatalf("chunked read gave %d lines, whole parse %d (%q)", len(got), len(want), content)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("line %d = %q, want %q", i, got[i], want[i])
			}
		}
	})
}

func TestTruncationResets(t *testing.T) {
	p := tempFile(t, "aaaa\nbbbb\n")
	tl, err := tail.OpenFromStart(p)
	if err != nil {
		t.Fatal(err)
	}
	res, _ := tl.Read()
	if len(res.Lines) != 2 || res.Reset {
		t.Fatalf("first read: %d lines reset=%v", len(res.Lines), res.Reset)
	}
	if err := os.WriteFile(p, []byte("cc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, _ = tl.Read()
	if !res.Reset {
		t.Fatal("shrunk file did not reset the tail")
	}
	if len(res.Lines) != 1 || string(res.Lines[0]) != "cc" {
		t.Fatalf("post-reset lines = %q", res.Lines)
	}
}

func TestReplacementResets(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "log.jsonl")
	if err := os.WriteFile(p, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tl, _ := tail.OpenFromStart(p)
	if _, err := tl.Read(); err != nil {
		t.Fatal(err)
	}
	// Replace the file wholesale (a log rotation), same path, larger content.
	tmp := filepath.Join(dir, "new.jsonl")
	if err := os.WriteFile(tmp, []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
	res, err := tl.Read()
	if err != nil {
		t.Fatal(err)
	}
	if !res.Reset || !res.Rotated {
		t.Fatalf("replacement not detected: %+v", res)
	}
	if len(res.Lines) != 3 {
		t.Fatalf("new file lines = %d", len(res.Lines))
	}
}

func TestGarbageNeverPanics(t *testing.T) {
	content := "\x00\xff\xfe\n{\"a\":1}\n\x00not json at all\n" + strings.Repeat("x", 10000) + "\nlast\n"
	p := tempFile(t, content)
	tl, _ := tail.OpenFromStart(p)
	res, err := tl.Read()
	if err != nil {
		t.Fatalf("garbage read error: %v", err)
	}
	if len(res.Lines) != 5 {
		t.Fatalf("lines = %d", len(res.Lines))
	}
	if string(res.Lines[4]) != "last" {
		t.Fatalf("last line lost: %q", res.Lines[4])
	}
}

func TestNoCoalescingAcrossCalls(t *testing.T) {
	p := tempFile(t, "one\ntwo\n")
	tl, _ := tail.OpenFromStart(p)
	res, _ := tl.Read()
	if len(res.Lines) != 2 {
		t.Fatalf("lines = %d", len(res.Lines))
	}
	res, _ = tl.Read()
	if len(res.Lines) != 0 {
		t.Fatalf("second read repeated %d lines", len(res.Lines))
	}
}
