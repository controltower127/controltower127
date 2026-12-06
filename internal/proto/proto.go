// Package proto holds the ct127/v1 payload shapes. One definition, used by the
// session registry, the HTTP API and the schema gate — a frame cannot drift from
// schema/ct127-v1.json without one of them noticing.
package proto

import "github.com/controltower127/controltower127/internal/adapter"

// Hello is the first frame of every connection.
type Hello struct {
	Bridge     string         `json:"bridge"`
	Schema     int            `json:"schema"`
	Device     Device         `json:"device"`
	Demo       bool           `json:"demo"`
	Agents     []AgentInfo    `json:"agents"`
	Transports []TransportRef `json:"transports"`
}

type Device struct {
	Name string `json:"name"`
}

// AgentInfo is the capability table the UI reads instead of guessing (F-106).
type AgentInfo struct {
	ID           string             `json:"id"`
	Capabilities adapter.Capability `json:"capabilities"`
	WhenOwned    adapter.Capability `json:"when_owned"`
	Note         string             `json:"note"`
}

type TransportRef struct {
	ID                string             `json:"id"`
	State             string             `json:"state"`
	Capabilities      adapter.Capability `json:"capabilities"`
	DisclosureVersion int                `json:"disclosure_version"`
	Detail            string             `json:"detail,omitempty"`
}

// SessionUpsert is the full record when a session appears or its identity
// (cwd, title) becomes known.
type SessionUpsert struct {
	Agent        string             `json:"agent"`
	State        adapter.State      `json:"state"`
	Detail       string             `json:"detail"`
	Cwd          string             `json:"cwd"`
	Title        string             `json:"title"`
	Since        string             `json:"since"`
	Ownership    adapter.Ownership  `json:"ownership"`
	Capabilities adapter.Capability `json:"capabilities"`
}

type SessionState struct {
	State  adapter.State `json:"state"`
	Detail string        `json:"detail"`
	Since  string        `json:"since"`
}

type Output struct {
	Chunk string `json:"chunk"`
	EOF   bool   `json:"eof"`
}

type Tool struct {
	Tool  string `json:"tool"`
	Phase string `json:"phase"`
	OK    bool   `json:"ok"`
	Sig   string `json:"sig"`
}

type Usage struct {
	TokensIn  int64  `json:"tokens_in"`
	TokensOut int64  `json:"tokens_out"`
	CacheRead int64  `json:"cache_read"`
	Source    string `json:"source"`
}

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
