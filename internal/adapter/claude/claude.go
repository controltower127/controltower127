// Package claude observes Claude Code by tailing its transcript JSONL.
//
// Location: ~/.claude/projects/<normalized-workspace>/*.jsonl (REFERENCE_ANALYSIS §3.1).
// M0 reads the transcript only; the hook side (Stop / PermissionRequest) is
// M1/M1.5, so a finished turn is reported as waiting_input, never done — the
// completion signal the PRD requires does not exist here yet.
package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/controltower127/controltower127/internal/adapter"
)

// Agent is the id used in sid, hello.agents and frames.
const Agent = "claude"

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Agent() string { return Agent }

func (a *Adapter) Note() string {
	return "Claude Code — transcript tail. Approval and Stop hooks arrive in M1.5."
}

func (a *Adapter) Capabilities(o adapter.Ownership) adapter.Capability {
	if o == adapter.Owned {
		return adapter.Capability{Observe: true, Instruct: true, Approve: true, Stop: true}
	}
	return adapter.Capability{Observe: true}
}

func (a *Adapter) Discover(root string) ([]adapter.Candidate, error) {
	var out []adapter.Candidate
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			// A vanished folder is not an error for a poller.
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

// line is the subset of a Claude transcript record this adapter reads. Prompts
// and tool arguments are decoded only to be hashed or counted; they are never
// stored in the snapshot.
type line struct {
	Type        string `json:"type"`
	Subtype     string `json:"subtype"`
	IsMeta      bool   `json:"isMeta"`
	IsSidechain bool   `json:"isSidechain"`
	Cwd         string `json:"cwd"`
	Timestamp   string `json:"timestamp"`
	Message     struct {
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		StopReason string          `json:"stop_reason"`
		Usage      *struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

type block struct {
	Type  string          `json:"type"`
	Text  string          `json:"text"`
	Name  string          `json:"name"`
	ID    string          `json:"id"`
	Input json.RawMessage `json:"input"`
}

func blocks(raw json.RawMessage) []block {
	if len(raw) == 0 {
		return nil
	}
	var asString string
	if json.Unmarshal(raw, &asString) == nil {
		return []block{{Type: "text", Text: asString}}
	}
	var bs []block
	if json.Unmarshal(raw, &bs) != nil {
		return nil
	}
	return bs
}

func (a *Adapter) Reduce(prev adapter.Snapshot, lines [][]byte) ([]adapter.Update, adapter.Snapshot) {
	if prev.State == "" {
		prev.State = adapter.StateStarting
	}
	var ups []adapter.Update
	for _, raw := range lines {
		var l line
		if err := json.Unmarshal(raw, &l); err != nil {
			continue // malformed or NUL-bearing line: skip, never panic
		}
		if l.IsSidechain || l.IsMeta || l.Type == "summary" {
			continue
		}
		ts := parseTime(l.Timestamp)
		if l.Cwd != "" {
			prev.Cwd = l.Cwd
		}
		switch l.Type {
		case "user":
			bs := blocks(l.Message.Content)
			var toolResults []string
			var text string
			for _, b := range bs {
				switch b.Type {
				case "tool_result":
					toolResults = append(toolResults, b.ID)
				case "text":
					if strings.TrimSpace(b.Text) != "" {
						text += b.Text
					}
				}
			}
			for range toolResults {
				if prev.Pending > 0 {
					prev.Pending--
				}
				ups = append(ups, adapter.Update{Kind: adapter.KindTool, Tool: "tool", Phase: "end", OK: true})
			}
			if strings.TrimSpace(text) != "" {
				prev.Turns++
				prev.State, prev.Detail = adapter.StateWorking, "prompt"
				prev.Since = ts
				if prev.Title == "" {
					prev.Title = firstLine(text, 60)
				}
				ups = append(ups, adapter.Update{Kind: adapter.KindState, State: prev.State, Detail: prev.Detail})
			}
		case "assistant":
			if l.Message.Usage != nil {
				u := l.Message.Usage
				prev.TokensIn += u.InputTokens + u.CacheCreationInputTokens
				prev.TokensOut += u.OutputTokens
				prev.CacheRead += u.CacheReadInputTokens
				prev.UsageSource = "measured"
				ups = append(ups, adapter.Update{
					Kind: adapter.KindUsage, TokensIn: prev.TokensIn, TokensOut: prev.TokensOut,
					CacheRead: prev.CacheRead, UsageSource: "measured",
				})
			}
			lastTool := ""
			for _, b := range blocks(l.Message.Content) {
				switch b.Type {
				case "text":
					if t := strings.TrimSpace(b.Text); t != "" {
						prev.LastText = adapter.Truncate(t, 200)
						ups = append(ups, adapter.Update{Kind: adapter.KindOutput, Chunk: prev.LastText})
					}
				case "tool_use":
					prev.Pending++
					lastTool = b.Name
					ups = append(ups, adapter.Update{
						Kind: adapter.KindTool, Tool: b.Name, Phase: "start", OK: true,
						Sig: adapter.Sig(b.Name, b.Input),
					})
				}
			}
			if lastTool != "" {
				prev.State, prev.Detail = adapter.StateWorking, adapter.Detail(lastTool)
				prev.Since = ts
				ups = append(ups, adapter.Update{Kind: adapter.KindState, State: prev.State, Detail: prev.Detail})
			} else if l.Message.StopReason == "end_turn" && prev.Pending == 0 && prev.State != adapter.StateWaitingInput {
				prev.State, prev.Detail = adapter.StateWaitingInput, "turn ended"
				prev.Since = ts
				ups = append(ups, adapter.Update{Kind: adapter.KindState, State: prev.State, Detail: prev.Detail})
			}
		}
	}
	return ups, prev
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	return time.Time{}
}

func firstLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return adapter.Truncate(strings.TrimSpace(s), n)
}
