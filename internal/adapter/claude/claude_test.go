package claude_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/controltower127/controltower127/internal/adapter"
	"github.com/controltower127/controltower127/internal/adapter/claude"
)

func fixture(t *testing.T, rel string) [][]byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "fixtures", rel))
	if err != nil {
		t.Fatal(err)
	}
	var lines [][]byte
	start := 0
	for i, c := range b {
		if c == '\n' {
			if i > start {
				lines = append(lines, b[start:i])
			}
			start = i + 1
		}
	}
	return lines
}

func TestReduceFixture(t *testing.T) {
	a := claude.New()
	ups, snap := a.Reduce(adapter.Snapshot{}, fixture(t, "claude/projects/-work-shop/gate-session.jsonl"))

	if snap.State != adapter.StateWorking || snap.Detail != "editing" {
		t.Fatalf("state = %s/%q, want working/editing", snap.State, snap.Detail)
	}
	if snap.Title != "fix login redirect" {
		t.Fatalf("title = %q", snap.Title)
	}
	if snap.Cwd != "/work/shop" {
		t.Fatalf("cwd = %q", snap.Cwd)
	}
	if snap.TokensIn == 0 || snap.TokensOut == 0 {
		t.Fatalf("tokens = %d/%d, want measured usage", snap.TokensIn, snap.TokensOut)
	}
	if snap.Pending != 1 {
		t.Fatalf("pending tools = %d, want 1 in flight", snap.Pending)
	}
	var stateUpdates, toolStarts, outputs int
	for _, u := range ups {
		switch u.Kind {
		case adapter.KindState:
			stateUpdates++
			if !adapter.ValidState(u.State) {
				t.Fatalf("invalid state %q", u.State)
			}
		case adapter.KindTool:
			if u.Phase == "start" {
				toolStarts++
				if len(u.Sig) != 8 {
					t.Fatalf("sig %q is not 8 hex chars", u.Sig)
				}
			}
		case adapter.KindOutput:
			outputs++
		}
	}
	if stateUpdates < 2 || toolStarts != 2 || outputs == 0 {
		t.Fatalf("updates: states=%d toolStarts=%d outputs=%d", stateUpdates, toolStarts, outputs)
	}
}

func TestTurnEndIsWaitingInputNotDone(t *testing.T) {
	a := claude.New()
	lines := [][]byte{
		[]byte(`{"type":"user","timestamp":"2026-12-06T07:00:00Z","message":{"role":"user","content":"hello"}}`),
		[]byte(`{"type":"assistant","timestamp":"2026-12-06T07:00:02Z","message":{"role":"assistant","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn"}}`),
	}
	_, snap := a.Reduce(adapter.Snapshot{}, lines)
	// No Stop hook in M0, so a finished turn is "waiting for input", never "done".
	if snap.State != adapter.StateWaitingInput {
		t.Fatalf("state = %s, want waiting_input", snap.State)
	}
}

func TestGarbageLinesAreSkipped(t *testing.T) {
	a := claude.New()
	lines := [][]byte{
		{0x00, 0xff, 0xfe},
		[]byte(`{"type":"user"`),
		[]byte(`{"type":"assistant","message":{"role":"assistant","content":"plain string","stop_reason":"end_turn"}}`),
	}
	_, snap := a.Reduce(adapter.Snapshot{}, lines)
	if !adapter.ValidState(snap.State) {
		t.Fatalf("invalid state after garbage: %q", snap.State)
	}
}

func TestSidechainIgnored(t *testing.T) {
	a := claude.New()
	lines := [][]byte{
		[]byte(`{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":[{"type":"tool_use","name":"Edit","id":"t","input":{}}]}}`),
	}
	ups, snap := a.Reduce(adapter.Snapshot{}, lines)
	if len(ups) != 0 || snap.State != adapter.StateStarting {
		t.Fatalf("sidechain record changed state: %v %s", ups, snap.State)
	}
}
