// Package adapter defines the read-only contract every agent adapter implements.
//
// An adapter never writes to an agent's files, never spawns a process, and never
// stores a prompt or a tool argument. It reads a transcript, keeps a small
// Snapshot as its memory, and returns Updates that the session registry turns
// into ct127/v1 frames.
package adapter

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"time"
)

// Ownership is the one fact that decides what may be done to a session
// (PRD F-106/F-107). A session the bridge launched is Owned; one it merely
// discovered is Observed and can never be instructed or stopped.
type Ownership string

const (
	Owned    Ownership = "owned"
	Observed Ownership = "observed"
)

// Capability is what an agent allows through the bridge. It is derived here,
// from the adapter and the ownership, and served in hello.agents — a UI never
// guesses it.
type Capability struct {
	Observe  bool `json:"observe"`
	Instruct bool `json:"instruct"`
	Approve  bool `json:"approve"`
	Stop     bool `json:"stop"`
}

// State is the PRD's state vocabulary (F-103), not a renderer's.
type State string

const (
	StateStarting        State = "starting"
	StateWorking         State = "working"
	StateWaitingInput    State = "waiting_input"
	StateWaitingApproval State = "waiting_approval"
	StateDone            State = "done"
	StateStalled         State = "stalled"
	StateStopped         State = "stopped"
	StateUnknown         State = "unknown"
)

// ValidState reports whether s is in the closed vocabulary of ct127/v1.
func ValidState(s State) bool {
	switch s {
	case StateStarting, StateWorking, StateWaitingInput, StateWaitingApproval,
		StateDone, StateStalled, StateStopped, StateUnknown:
		return true
	}
	return false
}

// Candidate is what discovery learns cheaply: a path, its mtime, and whatever
// the adapter can read from the file name or a sidecar index.
type Candidate struct {
	Agent   string
	Path    string
	Cwd     string
	Title   string
	ModTime time.Time
}

// Snapshot is the reducer's memory between reads. It stays inside the process.
type Snapshot struct {
	State       State
	Detail      string
	Since       time.Time
	Title       string
	Cwd         string
	Turns       int
	TokensIn    int64
	TokensOut   int64
	CacheRead   int64
	UsageSource string // "measured" | "estimated" | ""
	Pending     int
	LastText    string
}

// Update kinds. Kept as strings so the mapping to ct127/v1 frame types is a
// table, not a switch hidden inside each adapter.
const (
	KindState  = "state"
	KindTool   = "tool"
	KindOutput = "output"
	KindUsage  = "usage"
)

// Update is one reduced fact. Adapters only produce these; the registry decides
// what a frame looks like.
type Update struct {
	Kind        string
	State       State
	Detail      string
	Tool        string
	Phase       string // "start" | "end"
	OK          bool
	Sig         string // loop signature: 8 hex chars, arguments hashed, never stored
	Chunk       string
	TokensIn    int64
	TokensOut   int64
	CacheRead   int64
	UsageSource string
}

// Adapter is the read-only observer contract (IMPLEMENTATION_PLAN §6).
type Adapter interface {
	Agent() string
	// Capabilities is what this agent allows for the given ownership.
	Capabilities(o Ownership) Capability
	// Note is served to the UI next to disabled actions (F-106).
	Note() string
	// Discover lists candidate transcripts under one root. Cheap: stat only.
	Discover(root string) ([]Candidate, error)
	// Reduce interprets complete lines. A nil prev means "start of file".
	Reduce(prev Snapshot, lines [][]byte) ([]Update, Snapshot)
}

// SessionID is stable for the life of the file, so a bridge restart resumes the
// same session instead of inventing a new one.
func SessionID(agent, path string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(path)))
	return agent + ":" + hex.EncodeToString(sum[:])[:6]
}

// Sig is the loop signature used by the guard: sha256(tool ‖ 0x00 ‖ args)[0:8].
// Only the digest is kept; the arguments themselves are dropped here.
func Sig(tool string, args []byte) string {
	h := sha256.New()
	h.Write([]byte(tool))
	h.Write([]byte{0})
	h.Write(args)
	return hex.EncodeToString(h.Sum(nil))[:8]
}

// Detail maps a tool name to the PRD's one-word activity shown next to a state.
// Unknown tools degrade to "tool" rather than inventing a category.
func Detail(tool string) string {
	switch tool {
	case "Read", "read_file", "read", "NotebookRead", "view_file":
		return "reading"
	case "Edit", "edit_file", "str_replace_editor", "Write", "write_file", "apply_patch", "NotebookEdit":
		return "editing"
	case "Bash", "shell", "run_command", "run_terminal_cmd", "execute_command":
		return "running"
	case "Grep", "Glob", "search", "codebase_search", "grep_search", "file_search":
		return "searching"
	case "Task", "Agent", "spawn_agent":
		return "delegating"
	case "WebFetch", "WebSearch", "browser":
		return "searching"
	default:
		return "tool"
	}
}

// Truncate keeps the one-line tail bounded (F-707: ≤ 200 chars).
func Truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// Cut on a rune boundary so the tail is always valid UTF-8.
	cut := n
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut]
}
