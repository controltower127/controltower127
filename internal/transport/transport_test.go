package transport_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/controltower127/controltower127/internal/adapter"
	"github.com/controltower127/controltower127/internal/config"
	"github.com/controltower127/controltower127/internal/transport"
)

func newReg(t *testing.T) (*transport.Registry, string) {
	t.Helper()
	dir := t.TempDir()
	r, err := transport.New(config.Default(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return r, dir
}

func TestFreshInstallStates(t *testing.T) {
	r, _ := newReg(t)
	want := map[string]string{"local_web": "on", "lan_app": "off", "telegram": "off"}
	for _, p := range r.Snapshot() {
		if string(p.State) != want[p.ID] {
			t.Errorf("%s = %s, want %s", p.ID, p.State, want[p.ID])
		}
	}
}

func TestEnableRequiresCurrentDisclosure(t *testing.T) {
	r, dir := newReg(t)
	if _, err := r.Enable("telegram", 0); !errors.Is(err, transport.ErrDisclosureRequired) {
		t.Fatalf("enable without ack: %v", err)
	}
	if _, err := r.Enable("telegram", 99); !errors.Is(err, transport.ErrDisclosureRequired) {
		t.Fatalf("enable with wrong version: %v", err)
	}
	pub, _ := r.Get("telegram")
	if pub.State != transport.StateOff {
		t.Fatalf("state after refused enable = %s", pub.State)
	}
	if _, err := os.Stat(filepath.Join(dir, "audit.jsonl")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refused enable wrote an audit record")
	}
}

func TestEnableWithAckIsRecordedAndHonest(t *testing.T) {
	r, dir := newReg(t)
	pub, err := r.Enable("telegram", 1)
	if err != nil {
		t.Fatal(err)
	}
	// M0 ships the registry, not the telegram transport: it must say so rather
	// than pretend it is on.
	if pub.State != transport.StateBlocked || !strings.Contains(pub.Detail, "not_implemented") {
		t.Fatalf("state after ack = %s (%s)", pub.State, pub.Detail)
	}
	audit, err := os.ReadFile(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(audit), `"action":"enable"`) ||
		!strings.Contains(string(audit), `"disclosure_version":1`) {
		t.Fatalf("audit = %s", audit)
	}
	// The acknowledgement survives a restart of the registry.
	r2, err := transport.New(config.Default(), dir)
	if err != nil {
		t.Fatal(err)
	}
	pub2, _ := r2.Get("telegram")
	if pub2.State != transport.StateBlocked {
		t.Fatalf("after restart state = %s", pub2.State)
	}
}

func TestConfigOnlyEnableNeedsAck(t *testing.T) {
	cfg := config.Default()
	cfg.Transport["telegram"] = config.Transport{Enabled: true, AllowedUserIDs: []string{"123"}}
	r, err := transport.New(cfg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := r.Get("telegram")
	if pub.State != transport.StateNeedsAck {
		t.Fatalf("config-only enable = %s, want needs_ack (I7)", pub.State)
	}
}

func TestLocalWebCannotBeDisabled(t *testing.T) {
	r, _ := newReg(t)
	if _, err := r.Disable("local_web"); !errors.Is(err, transport.ErrDefaultTransport) {
		t.Fatalf("disable local_web: %v", err)
	}
}

func TestCapabilityCeilings(t *testing.T) {
	r, _ := newReg(t)
	tg, _ := r.Get("telegram")
	if tg.Capabilities.Approve {
		t.Fatal("telegram can approve (F-708 forbids it)")
	}
	if !tg.Capabilities.Instruct || !tg.Capabilities.Observe {
		t.Fatal("telegram should watch and instruct")
	}
	lw, _ := r.Get("local_web")
	if !lw.Capabilities.Approve {
		t.Fatal("local web should be able to approve")
	}
	for _, p := range r.Snapshot() {
		if p.Disclosure.Version != p.DisclosureVersion || p.Disclosure.KO == "" || p.Disclosure.EN == "" {
			t.Fatalf("%s disclosure is not versioned/served correctly", p.ID)
		}
		if p.ID == "local_web" {
			continue
		}
		if len(p.Guide) == 0 {
			t.Fatalf("%s has no guide", p.ID)
		}
	}
}

func TestUnknownTransport(t *testing.T) {
	r, _ := newReg(t)
	if _, err := r.Enable("slack", 1); !errors.Is(err, transport.ErrUnknownTransport) {
		t.Fatalf("unknown transport: %v", err)
	}
	_ = adapter.Capability{}
}
