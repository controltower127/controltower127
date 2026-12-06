package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/controltower127/controltower127/internal/adapter"
	"github.com/controltower127/controltower127/internal/adapter/agy"
	"github.com/controltower127/controltower127/internal/adapter/claude"
	"github.com/controltower127/controltower127/internal/adapter/codex"
	"github.com/controltower127/controltower127/internal/bus"
)

func roots(t *testing.T) map[string][]string {
	base, err := filepath.Abs(filepath.Join("..", "..", "fixtures"))
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]string{
		"claude": {filepath.Join(base, "claude")},
		"codex":  {filepath.Join(base, "codex")},
		"agy":    {filepath.Join(base, "agy", "antigravity-cli")},
	}
}

func newReg() *Registry {
	r := New(bus.New(64), Options{Roots: nil, StallAfter: time.Minute})
	return r
}

func TestTickReducesFixtures(t *testing.T) {
	r := newReg()
	r.Add(claude.New())
	r.Add(codex.New())
	r.Add(agy.New())
	for agent, rs := range roots(t) {
		r.roots[agent] = rs
	}
	r.Tick()

	list := r.List()
	if len(list) != 3 {
		t.Fatalf("got %d sessions", len(list))
	}
	want := map[string]adapter.State{"claude": adapter.StateWorking, "codex": adapter.StateDone, "agy": adapter.StateWorking}
	for _, s := range list {
		if s.State != want[s.Agent] {
			t.Errorf("%s state = %s (detail %q)", s.Agent, s.State, s.Detail)
		}
	}
}

func TestStallIsAQuestion(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	r := New(bus.New(64), Options{StallAfter: time.Minute, Now: func() time.Time { return now }})
	r.Add(claude.New())
	for agent, rs := range roots(t) {
		r.roots[agent] = rs
	}
	r.Tick() // claude ends working
	s, _ := r.Get(adapter.SessionID("claude", fixturePath(t, "claude/projects/-work-shop/gate-session.jsonl")))
	if s.State != adapter.StateWorking {
		t.Fatalf("precondition: state %s", s.State)
	}
	now = now.Add(2 * time.Minute)
	r.Tick()
	s, _ = r.Get(s.ID)
	if s.State != adapter.StateStalled {
		t.Fatalf("quiet working session = %s, want stalled", s.State)
	}
	if s.Detail != "quiet" {
		t.Fatalf("detail = %q", s.Detail)
	}
}

func fixturePath(t *testing.T, rel string) string {
	base, err := filepath.Abs(filepath.Join("..", "..", "fixtures"))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(base, rel)
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStoppedNeedsStartingToResume(t *testing.T) {
	r := New(bus.New(8), Options{})
	s := &Session{State: adapter.StateStopped}
	r.apply(s, adapter.Update{Kind: adapter.KindState, State: adapter.StateWorking, Detail: "editing"})
	if s.State != adapter.StateStopped {
		t.Fatalf("stopped → %s without starting", s.State)
	}
	r.apply(s, adapter.Update{Kind: adapter.KindState, State: adapter.StateStarting})
	r.apply(s, adapter.Update{Kind: adapter.KindState, State: adapter.StateWorking, Detail: "editing"})
	if s.State != adapter.StateWorking {
		t.Fatalf("starting → %s", s.State)
	}
}
