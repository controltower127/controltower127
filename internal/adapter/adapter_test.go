package adapter_test

import (
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/controltower127/controltower127/internal/adapter"
)

func TestSigIsStableAndArgumentsAreNotStored(t *testing.T) {
	a := adapter.Sig("Edit", []byte(`{"file":"a"}`))
	b := adapter.Sig("Edit", []byte(`{"file":"a"}`))
	c := adapter.Sig("Edit", []byte(`{"file":"b"}`))
	if a != b {
		t.Fatal("sig is not deterministic")
	}
	if a == c {
		t.Fatal("different arguments produced the same sig")
	}
	if len(a) != 8 {
		t.Fatalf("sig = %q", a)
	}
	if adapter.Sig("Edit", nil) == adapter.Sig("Read", nil) {
		t.Fatal("tool name does not participate in the sig")
	}
}

func TestDetailMapping(t *testing.T) {
	cases := map[string]string{
		"Edit": "editing", "read_file": "reading", "Bash": "running", "shell": "running",
		"Grep": "searching", "Task": "delegating", "SomethingNew": "tool",
	}
	for tool, want := range cases {
		if got := adapter.Detail(tool); got != want {
			t.Errorf("Detail(%q) = %q, want %q", tool, got, want)
		}
	}
}

func TestSessionIDShape(t *testing.T) {
	id := adapter.SessionID("agy", "/home/someone/work/shop/.gemini/x.jsonl")
	if len(id) != len("agy:")+6 || id[:4] != "agy:" {
		t.Fatalf("id = %q", id)
	}
	if adapter.SessionID("agy", "/a") != adapter.SessionID("agy", "/a") {
		t.Fatal("id is not stable")
	}
}

// TestPropertyTruncateKeepsValidUTF8: a bounded tail must never cut a rune in
// half, or the phone shows a replacement character for the user's own text.
func TestPropertyTruncateKeepsValidUTF8(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.String().Draw(t, "s")
		n := rapid.IntRange(0, 40).Draw(t, "n")
		got := adapter.Truncate(s, n)
		if !utf8.ValidString(got) {
			t.Fatalf("Truncate(%q, %d) = %q is not valid UTF-8", s, n, got)
		}
		if len(got) > n && n >= 0 {
			t.Fatalf("result %q exceeds %d bytes", got, n)
		}
	})
}

func TestValidStateVocabulary(t *testing.T) {
	for _, s := range []adapter.State{"starting", "working", "waiting_input", "waiting_approval", "done", "stalled", "stopped", "unknown"} {
		if !adapter.ValidState(s) {
			t.Errorf("%s rejected", s)
		}
	}
	for _, s := range []adapter.State{"busy", "", "DONE"} {
		if adapter.ValidState(s) {
			t.Errorf("%q accepted", s)
		}
	}
}
