// Package codex observes the OpenAI Codex CLI by tailing its rollout JSONL.
//
// Location: ${CODEX_HOME:-~/.codex}/sessions/**/*.jsonl (REFERENCE_ANALYSIS §3.2).
// Turn boundaries come from event_msg/payload.type: task_started opens a turn,
// task_complete closes it. Codex reports its work as response_item records
// (function_call / function_call_output).
package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/controltower127/controltower127/internal/adapter"
)

const Agent = "codex"

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Agent() string { return Agent }

func (a *Adapter) Note() string {
	return "Codex — rollout tail. Approvals are not exposed by the CLI; instruct/stop only on owned sessions."
}

func (a *Adapter) Capabilities(o adapter.Ownership) adapter.Capability {
	if o == adapter.Owned {
		return adapter.Capability{Observe: true, Instruct: true, Stop: true}
	}
	return adapter.Capability{Observe: true}
}

func (a *Adapter) Discover(root string) ([]adapter.Candidate, error) {
	var out []adapter.Candidate
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
			return nil
		}
		st, serr := d.Info()
		if serr != nil {
			return nil
		}
		out = append(out, adapter.Candidate{Agent: Agent, Path: path, ModTime: st.ModTime()})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, err
}

type line struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	Payload   json.RawMessage `json:"payload"`
}

type payload struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Cwd       string `json:"cwd"`
	Name      string `json:"name"`
	CallID    string `json:"call_id"`
	Arguments string `json:"arguments"`
}

func (a *Adapter) Reduce(prev adapter.Snapshot, lines [][]byte) ([]adapter.Update, adapter.Snapshot) {
	if prev.State == "" {
		prev.State = adapter.StateStarting
	}
	var ups []adapter.Update
	for _, raw := range lines {
		var l line
		if json.Unmarshal(raw, &l) != nil {
			continue
		}
		var p payload
		_ = json.Unmarshal(l.Payload, &p)
		ts := parseTime(l.Timestamp)
		if p.Cwd != "" {
			prev.Cwd = p.Cwd
		}
		switch l.Type {
		case "session_meta", "turn_context":
			// Identity only; the bridge does not read prompts from these.
		case "event_msg":
			switch p.Type {
			case "task_started", "turn_started":
				prev.Turns++
				prev.State, prev.Detail = adapter.StateWorking, "thinking"
				prev.Since = ts
				ups = append(ups, adapter.Update{Kind: adapter.KindState, State: prev.State, Detail: prev.Detail})
			case "task_complete":
				prev.State, prev.Detail = adapter.StateDone, "turn complete"
				prev.Since = ts
				ups = append(ups, adapter.Update{Kind: adapter.KindState, State: prev.State, Detail: prev.Detail})
			case "turn_aborted", "task_aborted":
				prev.State, prev.Detail = adapter.StateWaitingInput, "turn aborted"
				prev.Since = ts
				ups = append(ups, adapter.Update{Kind: adapter.KindState, State: prev.State, Detail: prev.Detail})
			}
		case "response_item":
			switch p.Type {
			case "function_call", "custom_tool_call":
				prev.Pending++
				prev.State, prev.Detail = adapter.StateWorking, adapter.Detail(p.Name)
				prev.Since = ts
				ups = append(ups,
					adapter.Update{Kind: adapter.KindTool, Tool: p.Name, Phase: "start", OK: true,
						Sig: adapter.Sig(p.Name, []byte(p.Arguments))},
					adapter.Update{Kind: adapter.KindState, State: prev.State, Detail: prev.Detail},
				)
			case "function_call_output", "custom_tool_call_output":
				if prev.Pending > 0 {
					prev.Pending--
				}
				ups = append(ups, adapter.Update{Kind: adapter.KindTool, Tool: "tool", Phase: "end", OK: true})
			case "message":
				// Assistant text; the rollout stores it as content blocks we do not
				// need for state. The one-line tail is taken from event_msg instead.
			}
		}
	}
	return ups, prev
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
