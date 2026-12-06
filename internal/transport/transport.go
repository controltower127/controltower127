// Package transport is the registry behind the three doors of v0.3: local_web,
// lan_app and telegram. A transport is a client of ct127/v1, not a second
// product; adding one touches this package and the disclosure catalogue only
// (IMPLEMENTATION_PLAN §8.1).
//
// The only door is Enable with an acknowledgement that matches the current
// disclosure version. Editing config.toml alone leaves the transport at
// needs_ack and it stays silent (invariant I7).
package transport

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/controltower127/controltower127/internal/adapter"
	"github.com/controltower127/controltower127/internal/config"
	"github.com/controltower127/controltower127/internal/transport/disclosure"
)

// State is the transport state reported in hello.transports.
type State string

const (
	StateOff      State = "off"
	StateOn       State = "on"
	StateNeedsAck State = "needs_ack"
	StateBlocked  State = "blocked"
	StateError    State = "error"
)

var (
	ErrUnknownTransport   = errors.New("unknown_transport")
	ErrDisclosureRequired = errors.New("disclosure_required")
	ErrDefaultTransport   = errors.New("default_transport_required")
)

// Public is one transport as served by hello.transports and /api/transports.
type Public struct {
	ID                string                 `json:"id"`
	State             State                  `json:"state"`
	Detail            string                 `json:"detail,omitempty"`
	DisclosureVersion int                    `json:"disclosure_version"`
	Disclosure        disclosure.String      `json:"disclosure"`
	Guide             []disclosure.GuideStep `json:"guide"`
	Capabilities      adapter.Capability     `json:"capabilities"`
	Implemented       bool                   `json:"implemented"`
}

type item struct {
	id         string
	ceiling    adapter.Capability
	disclosure disclosure.String
	guide      []disclosure.GuideStep
	impl       bool
	enabled    bool
	acked      int
	detail     string
}

// Registry owns the three doors and their persisted acknowledgements.
type Registry struct {
	mu      sync.Mutex
	order   []string
	items   map[string]*item
	home    string
	auditAt func() time.Time
}

type persisted struct {
	Acked   map[string]int  `json:"acked"`
	Enabled map[string]bool `json:"enabled"`
}

// New builds the registry for this config and loads acknowledgements from
// <stateDir>/transports.json.
func New(cfg config.Config, stateDir string) (*Registry, error) {
	r := &Registry{
		order:   []string{"local_web", "lan_app", "telegram"},
		items:   map[string]*item{},
		home:    stateDir,
		auditAt: func() time.Time { return time.Now().UTC() },
	}
	r.items["local_web"] = &item{
		id: "local_web", disclosure: disclosure.LocalWeb, guide: disclosure.LocalWebGuide,
		// The local page is the recovery path: it may watch, instruct and approve.
		ceiling: adapter.Capability{Observe: true, Instruct: true, Approve: true, Stop: true},
		impl:    true,
	}
	r.items["lan_app"] = &item{
		id: "lan_app", disclosure: disclosure.LANApp, guide: disclosure.LANAppGuide,
		ceiling: adapter.Capability{Observe: true, Instruct: true, Approve: true, Stop: true},
	}
	r.items["telegram"] = &item{
		id: "telegram", disclosure: disclosure.Telegram, guide: disclosure.TelegramGuide,
		// A chat may watch and instruct; it may never approve (F-708).
		ceiling: adapter.Capability{Observe: true, Instruct: true},
	}
	for _, id := range r.order {
		r.items[id].enabled = cfg.Transport[id].Enabled
	}
	if p, err := r.load(); err == nil {
		for id, v := range p.Acked {
			if it, ok := r.items[id]; ok {
				it.acked = v
			}
		}
		for id, on := range p.Enabled {
			if it, ok := r.items[id]; ok {
				it.enabled = on
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return r, nil
}

func (r *Registry) path() string { return filepath.Join(r.home, "transports.json") }

func (r *Registry) load() (persisted, error) {
	var p persisted
	b, err := os.ReadFile(r.path())
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(b, &p)
	return p, err
}

func (r *Registry) saveLocked() error {
	p := persisted{Acked: map[string]int{}, Enabled: map[string]bool{}}
	for id, it := range r.items {
		p.Acked[id] = it.acked
		p.Enabled[id] = it.enabled
	}
	if err := os.MkdirAll(r.home, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(r.path(), b, 0o600)
}

// audit appends one control action. Payloads never enter this file (PRD §8).
func (r *Registry) audit(transportID, action string, version int) {
	if r.home == "" {
		return
	}
	row := map[string]any{
		"at":                 r.auditAt().Format(time.RFC3339),
		"transport":          transportID,
		"action":             action,
		"disclosure_version": version,
	}
	b, err := json.Marshal(row)
	if err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(r.home, "audit.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

// stateLocked derives the visible state from config, acknowledgement and the
// build's actual support for the transport.
func (r *Registry) stateLocked(it *item) (State, string) {
	if it.id == "local_web" {
		if !it.enabled {
			return StateOn, "forced: local web is the recovery path"
		}
		return StateOn, ""
	}
	if !it.enabled {
		return StateOff, ""
	}
	if it.acked != it.disclosure.Version {
		return StateNeedsAck, "acknowledge the current disclosure to enable"
	}
	if !it.impl {
		return StateBlocked, fmt.Sprintf("not_implemented: this build is M0 (registry + disclosure); %s lands in a later milestone", it.id)
	}
	return StateOn, ""
}

func (r *Registry) publicLocked(it *item) Public {
	st, detail := r.stateLocked(it)
	return Public{
		ID: it.id, State: st, Detail: detail,
		DisclosureVersion: it.disclosure.Version,
		Disclosure:        it.disclosure,
		Guide:             it.guide,
		Capabilities:      it.ceiling,
		Implemented:       it.impl,
	}
}

// Snapshot returns the three transports in a fixed order.
func (r *Registry) Snapshot() []Public {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Public, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.publicLocked(r.items[id]))
	}
	return out
}

// Get returns one transport.
func (r *Registry) Get(id string) (Public, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	it, ok := r.items[id]
	if !ok {
		return Public{}, false
	}
	return r.publicLocked(it), true
}

// Enable is the only door: the acknowledgement must name the version the UI
// just displayed.
func (r *Registry) Enable(id string, ackVersion int) (Public, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	it, ok := r.items[id]
	if !ok {
		return Public{}, ErrUnknownTransport
	}
	if ackVersion != it.disclosure.Version {
		return r.publicLocked(it), ErrDisclosureRequired
	}
	it.enabled = true
	it.acked = it.disclosure.Version
	if err := r.saveLocked(); err != nil {
		return r.publicLocked(it), err
	}
	r.audit(id, "enable", it.disclosure.Version)
	return r.publicLocked(it), nil
}

// Disable turns a transport off. The local web cannot be disabled (F-701).
func (r *Registry) Disable(id string) (Public, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	it, ok := r.items[id]
	if !ok {
		return Public{}, ErrUnknownTransport
	}
	if id == "local_web" {
		return r.publicLocked(it), ErrDefaultTransport
	}
	it.enabled = false
	if err := r.saveLocked(); err != nil {
		return r.publicLocked(it), err
	}
	r.audit(id, "disable", it.disclosure.Version)
	return r.publicLocked(it), nil
}
