// Package bridge assembles the M0 bridge: config, bus, adapters, registry,
// transports and the local HTTP/WS door. `ct127 up` and the gate both build it
// here, so a green gate means the shipped assembly ran, not a test double.
package bridge

import (
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/controltower127/controltower127/internal/adapter/agy"
	"github.com/controltower127/controltower127/internal/adapter/claude"
	"github.com/controltower127/controltower127/internal/adapter/codex"
	"github.com/controltower127/controltower127/internal/bus"
	"github.com/controltower127/controltower127/internal/config"
	"github.com/controltower127/controltower127/internal/httpapi"
	"github.com/controltower127/controltower127/internal/session"
	"github.com/controltower127/controltower127/internal/transport"
)

// Version is the bridge version reported in hello.
const Version = "0.3.2"

// Options control assembly.
type Options struct {
	Home     string
	StateDir string
	Roots    map[string][]string
	Version  string
	Now      func() time.Time
}

// Bridge is a running (not yet listening) bridge.
type Bridge struct {
	Cfg   config.Config
	Bus   *bus.Bus
	Reg   *session.Registry
	Trans *transport.Registry
	Srv   *httpapi.Server
}

// RootsFor returns the folders each adapter watches. fixtures is a directory with
// claude/, codex/ and agy/ subtrees (the gate and `ct127 up --fixtures`); an
// empty fixtures value means the real agent homes.
func RootsFor(fixtures string) map[string][]string {
	if fixtures != "" {
		return map[string][]string{
			"claude": {filepath.Join(fixtures, "claude")},
			"codex":  {filepath.Join(fixtures, "codex")},
			"agy":    {filepath.Join(fixtures, "agy", "antigravity-cli")},
		}
	}
	home, _ := os.UserHomeDir()
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" && home != "" {
		codexHome = filepath.Join(home, ".codex")
	}
	roots := map[string][]string{}
	if home != "" {
		roots["claude"] = []string{filepath.Join(home, ".claude", "projects")}
		roots["agy"] = []string{filepath.Join(home, ".gemini", "antigravity-cli")}
	}
	if codexHome != "" {
		roots["codex"] = []string{filepath.Join(codexHome, "sessions")}
	}
	return roots
}

// New builds the bridge without listening.
func New(cfg config.Config, opts Options) (*Bridge, error) {
	version := opts.Version
	if version == "" {
		version = Version
	}
	if err := os.MkdirAll(opts.StateDir, 0o700); err != nil {
		return nil, err
	}
	b, err := bus.Open(filepath.Join(opts.StateDir, "bus.jsonl"), 0)
	if err != nil {
		return nil, err
	}
	stall := time.Duration(cfg.StallAfterSeconds) * time.Second
	if stall <= 0 {
		stall = 10 * time.Minute
	}
	reg := session.New(b, session.Options{Roots: opts.Roots, StallAfter: stall, Now: opts.Now})
	reg.Add(claude.New())
	reg.Add(codex.New())
	reg.Add(agy.New())

	tr, err := transport.New(cfg, opts.StateDir)
	if err != nil {
		_ = b.Close()
		return nil, err
	}
	srv, err := httpapi.New(cfg, reg, b, tr, version)
	if err != nil {
		_ = b.Close()
		return nil, err
	}
	return &Bridge{Cfg: cfg, Bus: b, Reg: reg, Trans: tr, Srv: srv}, nil
}

// Listen starts the local door on addr and returns the bound listener.
func (b *Bridge) Listen(addr string) (net.Listener, error) {
	return b.Srv.Start(addr)
}

// Close stops the door and flushes the event log.
func (b *Bridge) Close() {
	b.Srv.Close()
	_ = b.Bus.Close()
}
