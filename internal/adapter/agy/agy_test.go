package agy_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/controltower127/controltower127/internal/adapter"
	"github.com/controltower127/controltower127/internal/adapter/agy"
)

func fixtureLines(t *testing.T, rel string) [][]byte {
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
	a := agy.New()
	ups, snap := a.Reduce(adapter.Snapshot{}, fixtureLines(t, "agy/antigravity-cli/brain/3b7f0c2e-1a2b-4c3d-8e9f-0a1b2c3d4e5f/.system_generated/logs/transcript.jsonl"))
	if snap.State != adapter.StateWorking || snap.Detail != "reading" {
		t.Fatalf("state = %s/%q", snap.State, snap.Detail)
	}
	if snap.Title != "summarize the API surface" {
		t.Fatalf("title = %q", snap.Title)
	}
	if snap.Pending != 1 {
		t.Fatalf("pending = %d", snap.Pending)
	}
	var start bool
	for _, u := range ups {
		if u.Kind == adapter.KindTool && u.Phase == "start" && u.Tool == "read_file" && len(u.Sig) == 8 {
			start = true
		}
	}
	if !start {
		t.Fatalf("no read_file tool start in %+v", ups)
	}
}

func TestDiscoverUsesHistoryForCwd(t *testing.T) {
	root := filepath.Join("..", "..", "..", "fixtures", "agy", "antigravity-cli")
	cands, err := agy.New().Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 {
		t.Fatalf("candidates = %d", len(cands))
	}
	if cands[0].Cwd != "/work/web" {
		t.Fatalf("cwd from history.jsonl = %q", cands[0].Cwd)
	}
}

func TestEmptyFolderIsUnknownNotError(t *testing.T) {
	dir := t.TempDir()
	cands, err := agy.New().Discover(dir)
	if err == nil || len(cands) != 0 {
		t.Fatalf("missing brain/ should be a quiet empty result, got %v %v", cands, err)
	}
}

func TestReplyWithoutToolsEndsTurnAsWaitingInput(t *testing.T) {
	a := agy.New()
	_, snap := a.Reduce(adapter.Snapshot{}, [][]byte{
		[]byte(`{"step_type":"USER_INPUT","content":"hi"}`),
		[]byte(`{"step_type":"PLANNER_RESPONSE","content":"done reading"}`),
	})
	if snap.State != adapter.StateWaitingInput {
		t.Fatalf("state = %s (no completion signal exists, so never done)", snap.State)
	}
	if snap.Turns != 1 {
		t.Fatalf("turns = %d", snap.Turns)
	}
}

func TestContentAsObject(t *testing.T) {
	a := agy.New()
	_, snap := a.Reduce(adapter.Snapshot{}, [][]byte{
		[]byte(`{"type":"user_input","content":{"text":"object form"}}`),
	})
	if snap.Title != "object form" {
		t.Fatalf("title = %q", snap.Title)
	}
}
