// Package agy observes Google Antigravity CLI (`agy`) — the terminal build, which
// is the primary Antigravity path (v0.3.2). The GUI app is watched through the
// same transcript shape but can only be *instructed* by the robot hand in M3.
//
// Locations (public adapter documentation, E1 — see REFERENCE_ANALYSIS §3.4):
//
//	~/.gemini/antigravity-cli/brain/<conversation>/.system_generated/logs/transcript.jsonl
//	~/.gemini/antigravity-cli/history.jsonl   {display,timestamp,workspace,conversationId}
//
// The transcript is rewritten when the CLI compacts it, so it can shrink as well
// as grow; tail.Tail resets on that and the reducer starts a fresh snapshot.
// The working directory is not in the transcript; history.jsonl supplies it, so
// no SQLite reader is needed to show a project name.
package agy

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/controltower127/controltower127/internal/adapter"
)

const Agent = "agy"

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Agent() string { return Agent }

func (a *Adapter) Note() string {
	return "Antigravity CLI (agy) — transcript tail; launch it through the tower to type into it (M1)."
}

func (a *Adapter) Capabilities(o adapter.Ownership) adapter.Capability {
	if o == adapter.Owned {
		return adapter.Capability{Observe: true, Instruct: true, Stop: true}
	}
	return adapter.Capability{Observe: true}
}

func (a *Adapter) Discover(root string) ([]adapter.Candidate, error) {
	workspaces := readHistory(filepath.Join(root, "history.jsonl"))
	brain := filepath.Join(root, "brain")
	entries, err := os.ReadDir(brain)
	if err != nil {
		return nil, err
	}
	var out []adapter.Candidate
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		id := e.Name()
		logs := filepath.Join(brain, id, ".system_generated", "logs")
		path := largerOf(filepath.Join(logs, "transcript.jsonl"), filepath.Join(logs, "transcript_full.jsonl"))
		if path == "" {
			continue
		}
		st, serr := os.Stat(path)
		if serr != nil {
			continue
		}
		out = append(out, adapter.Candidate{
			Agent: Agent, Path: path, Cwd: workspaces[id], ModTime: st.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// largerOf returns whichever candidate exists and is larger: neither transcript
// is reliably complete, so the bigger one preserves more.
func largerOf(a, b string) string {
	sa, ea := os.Stat(a)
	sb, eb := os.Stat(b)
	switch {
	case ea == nil && eb == nil:
		if sb.Size() > sa.Size() {
			return b
		}
		return a
	case ea == nil:
		return a
	case eb == nil:
		return b
	}
	return ""
}

type historyRow struct {
	Workspace      string `json:"workspace"`
	ConversationID string `json:"conversationId"`
}

func readHistory(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var r historyRow
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		if r.ConversationID != "" && r.Workspace != "" {
			out[r.ConversationID] = r.Workspace
		}
	}
	return out
}

type step struct {
	StepType  string          `json:"step_type"`
	Type      string          `json:"type"`
	Content   json.RawMessage `json:"content"`
	Text      string          `json:"text"`
	CreatedAt string          `json:"created_at"`
	Timestamp string          `json:"timestamp"`
	ToolCalls []struct {
		Name     string          `json:"name"`
		Args     json.RawMessage `json:"args"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

func (s step) kind() string {
	k := s.StepType
	if k == "" {
		k = s.Type
	}
	return strings.ToUpper(k)
}

func (s step) time() time.Time {
	for _, v := range []string{s.CreatedAt, s.Timestamp} {
		if v == "" {
			continue
		}
		if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
			return t
		}
	}
	return time.Time{}
}

// text returns the step's human text: content (string or {"text":…}) or text.
func (s step) text() string {
	var str string
	if json.Unmarshal(s.Content, &str) == nil && str != "" {
		return str
	}
	var obj struct{ Text string }
	if json.Unmarshal(s.Content, &obj) == nil && obj.Text != "" {
		return obj.Text
	}
	return s.Text
}

func (a *Adapter) Reduce(prev adapter.Snapshot, lines [][]byte) ([]adapter.Update, adapter.Snapshot) {
	if prev.State == "" {
		prev.State = adapter.StateStarting
	}
	var ups []adapter.Update
	for _, raw := range lines {
		var s step
		if json.Unmarshal(raw, &s) != nil {
			continue
		}
		ts := s.time()
		switch s.kind() {
		case "USER_INPUT":
			prev.Turns++
			prev.State, prev.Detail = adapter.StateWorking, "prompt"
			prev.Since = ts
			if prev.Title == "" {
				prev.Title = adapter.Truncate(strings.TrimSpace(firstLine(s.text())), 60)
			}
			ups = append(ups, adapter.Update{Kind: adapter.KindState, State: prev.State, Detail: prev.Detail})

		case "PLANNER_RESPONSE":
			if len(s.ToolCalls) > 0 {
				last := ""
				for _, tc := range s.ToolCalls {
					name := tc.Name
					args := tc.Args
					if name == "" {
						name = tc.Function.Name
						args = []byte(tc.Function.Arguments)
					}
					prev.Pending++
					last = name
					ups = append(ups, adapter.Update{Kind: adapter.KindTool, Tool: name, Phase: "start", OK: true,
						Sig: adapter.Sig(name, args)})
				}
				prev.State, prev.Detail = adapter.StateWorking, adapter.Detail(last)
				prev.Since = ts
				ups = append(ups, adapter.Update{Kind: adapter.KindState, State: prev.State, Detail: prev.Detail})
			} else if t := strings.TrimSpace(s.text()); t != "" {
				prev.LastText = adapter.Truncate(t, 200)
				// No completion signal exists for this adapter yet, so a reply
				// with no tool call ends the turn as waiting_input, never done.
				prev.State, prev.Detail = adapter.StateWaitingInput, "turn ended"
				prev.Since = ts
				ups = append(ups,
					adapter.Update{Kind: adapter.KindOutput, Chunk: prev.LastText},
					adapter.Update{Kind: adapter.KindState, State: prev.State, Detail: prev.Detail})
			}

		case "TOOL_RESULT", "TOOL_CALL_RESULT", "PLANNER_TOOL_RESULT":
			if prev.Pending > 0 {
				prev.Pending--
			}
			ups = append(ups, adapter.Update{Kind: adapter.KindTool, Tool: "tool", Phase: "end", OK: true})

		case "ERROR":
			prev.Detail = "error"
			ups = append(ups, adapter.Update{Kind: adapter.KindState, State: prev.State, Detail: prev.Detail})
		}
	}
	return ups, prev
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
