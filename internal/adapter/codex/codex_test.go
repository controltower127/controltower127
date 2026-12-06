package codex_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/controltower127/controltower127/internal/adapter"
	"github.com/controltower127/controltower127/internal/adapter/codex"
)

func lines(t *testing.T, rel string) [][]byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "fixtures", rel))
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	for _, l := range strings.Split(string(b), "\n") {
		if l != "" {
			out = append(out, []byte(l))
		}
	}
	return out
}

func TestReduceFixture(t *testing.T) {
	a := codex.New()
	ups, snap := a.Reduce(adapter.Snapshot{}, lines(t, "codex/sessions/2026/12/06/rollout-gate.jsonl"))
	if snap.State != adapter.StateDone || snap.Detail != "turn complete" {
		t.Fatalf("state = %s/%q", snap.State, snap.Detail)
	}
	if snap.Cwd != "/work/api" {
		t.Fatalf("cwd = %q", snap.Cwd)
	}
	if snap.Turns != 1 {
		t.Fatalf("turns = %d", snap.Turns)
	}
	if snap.Pending != 0 {
		t.Fatalf("pending = %d after output", snap.Pending)
	}
	var tools int
	for _, u := range ups {
		if u.Kind == adapter.KindTool && u.Phase == "start" {
			tools++
			if u.Tool != "shell" || len(u.Sig) != 8 {
				t.Fatalf("tool update = %+v", u)
			}
		}
	}
	if tools != 1 {
		t.Fatalf("tool starts = %d", tools)
	}
}

func TestAbortedTurnIsNotDone(t *testing.T) {
	a := codex.New()
	ups, snap := a.Reduce(adapter.Snapshot{}, [][]byte{
		[]byte(`{"type":"event_msg","payload":{"type":"task_started"}}`),
		[]byte(`{"type":"event_msg","payload":{"type":"turn_aborted"}}`),
	})
	_ = ups
	if snap.State == adapter.StateDone {
		t.Fatal("aborted turn reported done")
	}
}

func TestGarbageIgnored(t *testing.T) {
	a := codex.New()
	_, snap := a.Reduce(adapter.Snapshot{}, [][]byte{{0x00}, []byte(`{"type"`)})
	if snap.State != adapter.StateStarting {
		t.Fatalf("state = %s", snap.State)
	}
}
