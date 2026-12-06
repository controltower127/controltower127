// Package httpapi serves the local web door and the ct127/v1 WebSocket.
//
// Two rules are enforced here rather than in a handler:
//   - a request from a non-loopback address is refused even if the operator
//     bound a wider interface (defence in depth for F-601);
//   - a write (enable/disable) needs the local token, so a tokenless page can
//     watch but not change anything (watch-only, PRD §8).
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/controltower127/controltower127/internal/adapter"
	"github.com/controltower127/controltower127/internal/bus"
	"github.com/controltower127/controltower127/internal/config"
	"github.com/controltower127/controltower127/internal/proto"
	"github.com/controltower127/controltower127/internal/session"
	"github.com/controltower127/controltower127/internal/transport"
)

// Server is one running local door.
type Server struct {
	Version string
	cfg     config.Config
	reg     *session.Registry
	bus     *bus.Bus
	tr      *transport.Registry
	page    *page

	token   string
	addr    string
	started time.Time

	mu       sync.Mutex
	listener net.Listener
}

// New builds a server. addr is the address it will listen on (used in /api/health
// and the page header); the token is generated here and printed by `ct127 up`.
func New(cfg config.Config, reg *session.Registry, b *bus.Bus, tr *transport.Registry, version string) (*Server, error) {
	tok := make([]byte, 16)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	return &Server{
		Version: version, cfg: cfg, reg: reg, bus: b, tr: tr,
		page:    &page{Version: version, Device: cfg.DeviceName, tmpl: mustPage()},
		token:   hex.EncodeToString(tok),
		started: time.Now(),
	}, nil
}

// Token is the local web token. It is shown at startup and in the URL the
// operator opens; it is never written into config.toml.
func (s *Server) Token() string { return s.token }

// SetAddr records the bound address for health and the page header.
func (s *Server) SetAddr(addr string) { s.addr = addr }

// Addr is the bound address.
func (s *Server) Addr() string { return s.addr }

// Start listens on addr and serves until the listener is closed.
func (s *Server) Start(addr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.listener = ln
	s.addr = ln.Addr().String()
	s.mu.Unlock()
	go func() {
		srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
		_ = srv.Serve(ln)
	}()
	return ln, nil
}

// Close stops the listener.
func (s *Server) Close() {
	s.mu.Lock()
	ln := s.listener
	s.mu.Unlock()
	if ln != nil {
		_ = ln.Close()
	}
}

// Hello is the capability table served to every client.
func (s *Server) Hello() proto.Hello {
	h := proto.Hello{
		Bridge: s.Version, Schema: 1,
		Device: proto.Device{Name: s.cfg.DeviceName},
		Demo:   false,
	}
	for _, ad := range s.reg.Adapters() {
		h.Agents = append(h.Agents, proto.AgentInfo{
			ID:           ad.Agent(),
			Capabilities: ad.Capabilities(adapter.Observed),
			WhenOwned:    ad.Capabilities(adapter.Owned),
			Note:         ad.Note(),
		})
	}
	for _, t := range s.tr.Snapshot() {
		h.Transports = append(h.Transports, proto.TransportRef{
			ID: t.ID, State: string(t.State), Capabilities: t.Capabilities,
			DisclosureVersion: t.DisclosureVersion, Detail: t.Detail,
		})
	}
	return h
}

// Handler is the whole route table.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.loopback(s.handleIndex))
	mux.HandleFunc("GET /api/hello", s.loopback(s.handleHello))
	mux.HandleFunc("GET /api/health", s.loopback(s.handleHealth))
	mux.HandleFunc("GET /api/sessions", s.loopback(s.handleSessions))
	mux.HandleFunc("GET /api/sessions/{id}", s.loopback(s.handleSession))
	mux.HandleFunc("GET /api/transports", s.loopback(s.handleTransports))
	mux.HandleFunc("POST /api/transports/{id}/enable", s.loopback(s.tokenRequired(s.handleEnable)))
	mux.HandleFunc("POST /api/transports/{id}/disable", s.loopback(s.tokenRequired(s.handleDisable)))
	mux.HandleFunc("GET /ws", s.loopback(s.handleWS))
	return mux
}

func (s *Server) loopback(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLoopback(r.RemoteAddr) {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"code": "non_loopback_request", "message": "the local web door accepts loopback clients only",
			})
			return
		}
		next(w, r)
	}
}

func (s *Server) tokenRequired(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authed(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"code": "unauthorized", "message": "this action needs the local web token (open the URL printed by ct127 up)",
			})
			return
		}
		next(w, r)
	}
}

func (s *Server) authed(r *http.Request) bool {
	given := r.Header.Get("X-CT127-Token")
	if given == "" {
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			given = strings.TrimPrefix(h, "Bearer ")
		}
	}
	if given == "" {
		given = r.URL.Query().Get("token")
	}
	return given != "" && given == s.token
}

func isLoopback(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

type pageData struct {
	Version    string
	Device     string
	Bind       string
	Token      string
	Schema     int
	Transports []transport.Public
	Agents     []proto.AgentInfo
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	hello := s.Hello()
	// The page must show the disclosure it will acknowledge. If the operator
	// opened the URL with ?token=…, that token is handed to the page so the
	// enable button works; without it the page is watch-only.
	tok := ""
	if r.URL.Query().Get("token") == s.token {
		tok = s.token
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.page.render(w, pageData{
		Version: s.Version, Device: s.cfg.DeviceName, Bind: s.addr, Token: tok,
		Schema: 1, Transports: s.tr.Snapshot(), Agents: hello.Agents,
	}); err != nil {
		http.Error(w, "render: "+err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) handleHello(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.Hello())
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "version": s.Version, "schema": 1,
		"bind": s.addr, "loopback_only": config.IsLoopback(s.addr),
		"uptime_s": int(time.Since(s.started).Seconds()),
	})
}

func (s *Server) handleSessions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"sessions": s.reg.List()})
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.reg.Get(r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"code": "session_not_found"})
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleTransports(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"disclosure_version": 1,
		"transports":         s.tr.Snapshot(),
	})
}

type ackBody struct {
	DisclosureVersion int `json:"disclosure_version"`
	AckVersion        int `json:"ack_version"`
}

func (s *Server) handleEnable(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body ackBody
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body)
	ack := body.DisclosureVersion
	if ack == 0 {
		ack = body.AckVersion
	}
	pub, err := s.tr.Enable(id, ack)
	switch {
	case errors.Is(err, transport.ErrUnknownTransport):
		writeJSON(w, http.StatusNotFound, map[string]string{"code": "unknown_transport"})
	case errors.Is(err, transport.ErrDisclosureRequired):
		writeJSON(w, http.StatusConflict, map[string]any{
			"code": "disclosure_required", "message": "show the disclosure and send its version to enable this transport",
			"disclosure": pub.Disclosure, "disclosure_version": pub.DisclosureVersion,
		})
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"code": "enable_failed", "message": err.Error()})
	default:
		writeJSON(w, http.StatusOK, pub)
	}
}

func (s *Server) handleDisable(w http.ResponseWriter, r *http.Request) {
	pub, err := s.tr.Disable(r.PathValue("id"))
	switch {
	case errors.Is(err, transport.ErrUnknownTransport):
		writeJSON(w, http.StatusNotFound, map[string]string{"code": "unknown_transport"})
	case errors.Is(err, transport.ErrDefaultTransport):
		writeJSON(w, http.StatusConflict, map[string]string{
			"code": "default_transport_required", "message": "the local web is the recovery path and cannot be disabled",
		})
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"code": "disable_failed", "message": err.Error()})
	default:
		writeJSON(w, http.StatusOK, pub)
	}
}

// handleWS sends hello, replays from since_seq, then streams live frames.
// A gap in seq is answered with a fresh replay, never a silent skip.
func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer c.Close(websocket.StatusNormalClosure, "")

	ctx := r.Context()
	c.SetReadLimit(1 << 20)

	var since uint64
	if v := r.URL.Query().Get("since_seq"); v != "" {
		fmt.Sscanf(v, "%d", &since)
	}
	hello, err := s.helloFrame(since)
	if err != nil {
		_ = c.Write(ctx, websocket.MessageText, mustJSON(map[string]any{
			"v": 1, "seq": since, "ts": nowTS(), "type": "error",
			"data": proto.Error{Code: "hello_failed", Message: err.Error()},
		}))
		return
	}
	if err := c.Write(ctx, websocket.MessageText, hello); err != nil {
		return
	}

	last := since
	if frames, ok := s.bus.Since(since); ok {
		for _, f := range frames {
			if err := writeFrame(ctx, c, f.Raw); err != nil {
				return
			}
			last = f.Seq
		}
	} else {
		_ = writeFrame(ctx, c, mustJSON(map[string]any{
			"v": 1, "seq": s.bus.LastSeq(), "ts": nowTS(), "type": "error",
			"data": proto.Error{Code: "resync_required", Message: "requested seq is outside the retained window; fetch /api/sessions"},
		}))
		last = s.bus.LastSeq()
	}

	ch, cancel := s.bus.Subscribe()
	defer cancel()
	readDone := make(chan struct{})
	go func() {
		_ = c.CloseRead(ctx)
		close(readDone)
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-readDone:
			return
		case f, ok := <-ch:
			if !ok {
				return
			}
			if f.Seq != last+1 {
				// A dropped frame: replay the missing window before continuing.
				if frames, ok := s.bus.Since(last); ok {
					for _, m := range frames {
						if err := writeFrame(ctx, c, m.Raw); err != nil {
							return
						}
						last = m.Seq
					}
					continue
				}
			}
			if err := writeFrame(ctx, c, f.Raw); err != nil {
				return
			}
			last = f.Seq
		}
	}
}

func (s *Server) helloFrame(since uint64) ([]byte, error) {
	return json.Marshal(struct {
		V    int         `json:"v"`
		Seq  uint64      `json:"seq"`
		TS   string      `json:"ts"`
		Type string      `json:"type"`
		Data proto.Hello `json:"data"`
	}{V: 1, Seq: since, TS: nowTS(), Type: "hello", Data: s.Hello()})
}

func writeFrame(ctx context.Context, c *websocket.Conn, raw []byte) error {
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.Write(wctx, websocket.MessageText, raw)
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte(`{"v":1,"seq":0,"ts":"1970-01-01T00:00:00.000Z","type":"error","data":{"code":"marshal_failed","message":"marshal"}}`)
	}
	return b
}

func nowTS() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
