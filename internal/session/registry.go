// Package session keeps the registry of observed sessions: discovery, tails,
// reduced state, and the frames published to the bus.
//
// It is deliberately dull. Each poll it asks every adapter for candidates,
// reads whatever new complete lines exist, lets the adapter reduce them, and
// publishes only what changed.
package session

import (
	"sort"
	"sync"
	"time"

	"github.com/controltower127/controltower127/internal/adapter"
	"github.com/controltower127/controltower127/internal/adapter/tail"
	"github.com/controltower127/controltower127/internal/bus"
	"github.com/controltower127/controltower127/internal/proto"
)

// Session is one observed agent session. Path is intentionally not serialised:
// a full path can name a person's project or home directory, and the UI only
// needs the working directory it already shows.
type Session struct {
	ID           string             `json:"id"`
	Agent        string             `json:"agent"`
	Ownership    adapter.Ownership  `json:"ownership"`
	Capabilities adapter.Capability `json:"capabilities"`
	State        adapter.State      `json:"state"`
	Detail       string             `json:"detail"`
	Cwd          string             `json:"cwd"`
	Title        string             `json:"title"`
	Since        time.Time          `json:"since"`
	UpdatedAt    time.Time          `json:"updated_at"`
	Turns        int                `json:"turns"`
	TokensIn     int64              `json:"tokens_in"`
	TokensOut    int64              `json:"tokens_out"`
	CacheRead    int64              `json:"cache_read"`

	path string
	snap adapter.Snapshot
}

// Options configure a registry.
type Options struct {
	Roots      map[string][]string
	StallAfter time.Duration
	Now        func() time.Time
}

// Registry is the session store.
type Registry struct {
	mu       sync.Mutex
	ads      map[string]adapter.Adapter
	order    []string
	roots    map[string][]string
	bus      *bus.Bus
	stall    time.Duration
	now      func() time.Time
	sessions map[string]*Session
	tails    map[string]*tail.Tail
}

// New builds an empty registry.
func New(b *bus.Bus, opts Options) *Registry {
	r := &Registry{
		ads: map[string]adapter.Adapter{}, roots: map[string][]string{},
		bus: b, stall: opts.StallAfter, now: opts.Now,
		sessions: map[string]*Session{}, tails: map[string]*tail.Tail{},
	}
	if r.now == nil {
		r.now = time.Now
	}
	if r.stall <= 0 {
		r.stall = 10 * time.Minute
	}
	for agent, roots := range opts.Roots {
		r.roots[agent] = roots
	}
	return r
}

// Add registers an adapter and, unless roots were given explicitly, its default
// roots.
func (r *Registry) Add(a adapter.Adapter, roots ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ads[a.Agent()] = a
	r.order = append(r.order, a.Agent())
	if len(roots) > 0 {
		r.roots[a.Agent()] = roots
	}
}

// Adapters returns the adapters in registration order (for hello.agents).
func (r *Registry) Adapters() []adapter.Adapter {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]adapter.Adapter, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.ads[id])
	}
	return out
}

// List returns sessions sorted by agent then id.
func (r *Registry) List() []Session {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Session, 0, len(r.sessions))
	for _, s := range r.sessions {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Agent != out[j].Agent {
			return out[i].Agent < out[j].Agent
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Get returns one session.
func (r *Registry) Get(id string) (Session, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sessions[id]
	if !ok {
		return Session{}, false
	}
	return *s, true
}

// Tick is one discovery + read + reduce pass.
func (r *Registry) Tick() {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, agent := range r.order {
		ad := r.ads[agent]
		for _, root := range r.roots[agent] {
			cands, err := ad.Discover(root)
			if err != nil {
				continue
			}
			for _, c := range cands {
				sid := adapter.SessionID(c.Agent, c.Path)
				if _, ok := r.sessions[sid]; ok {
					continue
				}
				t, err := tail.OpenWindow(c.Path, 2<<20)
				if err != nil {
					continue
				}
				now := r.now()
				s := &Session{
					ID: sid, Agent: c.Agent, Ownership: adapter.Observed,
					Capabilities: ad.Capabilities(adapter.Observed),
					State:        adapter.StateStarting,
					Cwd:          c.Cwd, Title: c.Title, Since: now, UpdatedAt: now,
					path: c.Path,
				}
				r.sessions[sid] = s
				r.tails[sid] = t
				r.publishUpsert(s)
			}
		}
	}

	for sid, t := range r.tails {
		s, ok := r.sessions[sid]
		if !ok {
			continue
		}
		res, err := t.Read()
		if err != nil {
			continue
		}
		if res.Reset {
			s.snap = adapter.Snapshot{}
		}
		if len(res.Lines) == 0 && !res.Reset {
			continue
		}
		ad := r.ads[s.Agent]
		ups, next := ad.Reduce(s.snap, res.Lines)
		s.snap = next
		s.UpdatedAt = r.now()
		if next.Cwd != "" && next.Cwd != s.Cwd {
			s.Cwd = next.Cwd
			r.publishUpsert(s)
		}
		if next.Title != "" && next.Title != s.Title {
			s.Title = next.Title
			r.publishUpsert(s)
		}
		s.Turns = next.Turns
		s.TokensIn, s.TokensOut, s.CacheRead = next.TokensIn, next.TokensOut, next.CacheRead
		for _, u := range ups {
			r.apply(s, u)
		}
	}

	// A quiet working session is a question, not a verdict: stalled, worded by
	// the UI as "quiet for N min".
	for _, s := range r.sessions {
		if s.State == adapter.StateWorking && r.now().Sub(s.Since) > r.stall {
			s.State, s.Detail = adapter.StateStalled, "quiet"
			s.Since = r.now()
			r.publishState(s)
		}
	}
}

func (r *Registry) apply(s *Session, u adapter.Update) {
	switch u.Kind {
	case adapter.KindState:
		if u.State == "" || u.State == s.State {
			if u.Detail != "" && u.Detail != s.Detail {
				s.Detail = u.Detail
				r.publishState(s)
			}
			return
		}
		if !adapter.ValidState(u.State) {
			return
		}
		// A stopped session starts again only through a new starting state
		// (invariant: no transition out of stopped without starting).
		if s.State == adapter.StateStopped && u.State != adapter.StateStarting {
			return
		}
		s.State, s.Detail = u.State, u.Detail
		s.Since = r.now()
		r.publishState(s)
	case adapter.KindTool:
		r.bus.Publish("session.tool", s.ID, proto.Tool{Tool: u.Tool, Phase: u.Phase, OK: u.OK, Sig: u.Sig})
	case adapter.KindOutput:
		r.bus.Publish("session.output", s.ID, proto.Output{Chunk: u.Chunk, EOF: false})
	case adapter.KindUsage:
		r.bus.Publish("usage", s.ID, proto.Usage{TokensIn: u.TokensIn, TokensOut: u.TokensOut, CacheRead: u.CacheRead, Source: u.UsageSource})
	}
}

func (r *Registry) publishState(s *Session) {
	r.bus.Publish("session.state", s.ID, proto.SessionState{
		State: s.State, Detail: s.Detail, Since: s.Since.UTC().Format(time.RFC3339),
	})
}

func (r *Registry) publishUpsert(s *Session) {
	r.bus.Publish("session.upsert", s.ID, proto.SessionUpsert{
		Agent: s.Agent, State: s.State, Detail: s.Detail, Cwd: s.Cwd, Title: s.Title,
		Since: s.Since.UTC().Format(time.RFC3339), Ownership: s.Ownership, Capabilities: s.Capabilities,
	})
}
