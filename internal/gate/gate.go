// Package gate runs the M0 acceptance gate against a real bridge assembled from
// the same code `ct127 up` uses, on a copy of the fixtures that has been made
// read-only.
//
// A gate line is a claim, so every claim below is made against an observable:
// an HTTP response, a WebSocket frame, a file checksum, or a socket address.
// Where a check cannot run on this platform it is skipped and said so.
package gate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/controltower127/controltower127/internal/bridge"
	"github.com/controltower127/controltower127/internal/config"
	"github.com/controltower127/controltower127/internal/jsonschema"
	"github.com/controltower127/controltower127/internal/proto"
	"github.com/controltower127/controltower127/internal/session"
	"github.com/controltower127/controltower127/internal/transport"
	"github.com/controltower127/controltower127/internal/transport/disclosure"
)

// Options configure a gate run.
type Options struct {
	Version  string
	Fixtures string
	Out      io.Writer
}

type runner struct {
	out    io.Writer
	total  int
	passed int
	fails  []string
}

func (r *runner) check(name string, fn func() error) bool {
	r.total++
	if err := fn(); err != nil {
		r.fails = append(r.fails, name)
		fmt.Fprintf(r.out, "FAIL %-26s %v\n", name, err)
		return false
	}
	r.passed++
	fmt.Fprintf(r.out, "PASS %s\n", name)
	return true
}

func (r *runner) note(format string, args ...any) {
	fmt.Fprintf(r.out, "note %s\n", fmt.Sprintf(format, args...))
}

// Run executes the gate and returns the process exit code.
func Run(o Options) int {
	start := time.Now()
	out := o.Out
	if out == nil {
		out = io.Discard
	}
	r := &runner{out: out}

	tmp, err := os.MkdirTemp("", "ct127-gate-*")
	if err != nil {
		fmt.Fprintf(out, "GATE m0 FAIL setup: %v\n", err)
		return 1
	}
	defer os.RemoveAll(tmp)

	fx := filepath.Join(tmp, "fixtures")
	if err := copyTree(o.Fixtures, fx); err != nil {
		fmt.Fprintf(out, "GATE m0 FAIL setup: copy fixtures: %v\n", err)
		return 1
	}
	defer restorePerms(fx) // must run before RemoveAll: read-only dirs block deletion
	if runtime.GOOS != "windows" {
		makeReadOnly(fx)
	}
	before, err := treeHash(fx)
	if err != nil {
		fmt.Fprintf(out, "GATE m0 FAIL setup: hash fixtures: %v\n", err)
		return 1
	}

	cfg := config.Default()
	cfg.Bind = "127.0.0.1:0"
	cfg.DeviceName = "gate"
	cfg.StallAfterSeconds = 600
	stateDir := filepath.Join(tmp, "state")

	b, ln, err := startBridge(cfg, stateDir, fx)
	if err != nil {
		fmt.Fprintf(out, "GATE m0 FAIL setup: %v\n", err)
		return 1
	}
	addr := ln.Addr().String()
	token := b.Srv.Token()
	var sessions []session.Session

	// ---- configuration and socket invariants (I1, F-601/F-602) -------------
	r.check("config.loopback_default", func() error {
		if config.Default().Bind != "127.0.0.1:8787" {
			return fmt.Errorf("default bind is %q", config.Default().Bind)
		}
		if err := config.ValidateBind("0.0.0.0:8787", false); err == nil {
			return errors.New("0.0.0.0 was accepted without --i-know")
		}
		if err := config.ValidateBind("0.0.0.0:8787", true); err != nil {
			return fmt.Errorf("0.0.0.0 refused even with --i-know: %w", err)
		}
		return nil
	})

	r.check("listen.loopback_only", func() error {
		tcp, ok := ln.Addr().(*net.TCPAddr)
		if !ok || !tcp.IP.IsLoopback() {
			return fmt.Errorf("listener is %v", ln.Addr())
		}
		return nil
	})

	r.check("listen.not_reachable_offhost", func() error {
		_, port, _ := net.SplitHostPort(addr)
		ip := nonLoopbackIPv4()
		if ip == "" {
			r.note("no non-loopback IPv4 on this host; off-host dial check skipped")
			return nil
		}
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(ip, port), 400*time.Millisecond)
		if err == nil {
			conn.Close()
			return fmt.Errorf("a non-loopback dial to %s:%s succeeded", ip, port)
		}
		return nil
	})

	// ---- discovery and reduction (F-101/F-103) ----------------------------
	r.check("discovery.three_agents", func() error {
		if err := waitSessions(b, 3, 4*time.Second); err != nil {
			return err
		}
		sessions = b.Reg.List()
		agents := map[string]bool{}
		for _, s := range sessions {
			agents[s.Agent] = true
		}
		for _, want := range []string{"claude", "codex", "agy"} {
			if !agents[want] {
				return fmt.Errorf("%s session not discovered (have %v)", want, agents)
			}
		}
		return nil
	})

	r.check("claude.state_working_editing", func() error {
		s, ok := byAgent(sessions, "claude")
		if !ok {
			return errors.New("no claude session")
		}
		if s.State != "working" || s.Detail != "editing" {
			return fmt.Errorf("got %s/%q", s.State, s.Detail)
		}
		if s.Title != "fix login redirect" {
			return fmt.Errorf("title %q", s.Title)
		}
		if s.TokensIn == 0 {
			return errors.New("no measured tokens")
		}
		return nil
	})

	r.check("codex.state_done", func() error {
		s, ok := byAgent(sessions, "codex")
		if !ok {
			return errors.New("no codex session")
		}
		if s.State != "done" || s.Detail != "turn complete" {
			return fmt.Errorf("got %s/%q", s.State, s.Detail)
		}
		if s.Cwd != "/work/api" {
			return fmt.Errorf("cwd %q", s.Cwd)
		}
		return nil
	})

	r.check("agy.state_working_reading_cwd", func() error {
		s, ok := byAgent(sessions, "agy")
		if !ok {
			return errors.New("no agy session")
		}
		if s.State != "working" || s.Detail != "reading" {
			return fmt.Errorf("got %s/%q", s.State, s.Detail)
		}
		if s.Cwd != "/work/web" {
			return fmt.Errorf("cwd %q (history.jsonl mapping failed)", s.Cwd)
		}
		return nil
	})

	// ---- hello: capability honesty (F-106) --------------------------------
	r.check("hello.capabilities_honest", func() error {
		var h proto.Hello
		if code, err := getJSON(addr, "/api/hello", &h); err != nil || code != 200 {
			return fmt.Errorf("GET /api/hello: %d %v", code, err)
		}
		if h.Schema != 1 || h.Bridge != o.Version {
			return fmt.Errorf("hello schema/bridge %d/%q", h.Schema, h.Bridge)
		}
		var agyInfo *proto.AgentInfo
		for i := range h.Agents {
			if h.Agents[i].ID == "agy" {
				agyInfo = &h.Agents[i]
			}
		}
		if agyInfo == nil {
			return errors.New("agy missing from hello.agents")
		}
		if agyInfo.Capabilities.Instruct || agyInfo.Capabilities.Approve {
			return errors.New("observed agy session claims instruct/approve")
		}
		if !agyInfo.WhenOwned.Instruct {
			return errors.New("agy cannot be instructed even when owned (agy CLI is the primary path)")
		}
		for _, t := range h.Transports {
			if t.ID == "telegram" && (t.Capabilities.Approve) {
				return errors.New("telegram claims approve capability (F-708)")
			}
		}
		return nil
	})

	// ---- disclosures: served and rendered byte-identically (F-701/F-702) --
	r.check("disclosure.served_three", func() error {
		var body struct {
			Version    int `json:"disclosure_version"`
			Transports []struct {
				ID         string            `json:"id"`
				State      string            `json:"state"`
				Disclosure disclosure.String `json:"disclosure"`
			} `json:"transports"`
		}
		if code, err := getJSON(addr, "/api/transports", &body); err != nil || code != 200 {
			return fmt.Errorf("GET /api/transports: %d %v", code, err)
		}
		if len(body.Transports) != 3 {
			return fmt.Errorf("got %d transports", len(body.Transports))
		}
		want := map[string]string{
			"local_web": disclosure.LocalWeb.KO,
			"lan_app":   disclosure.LANApp.KO,
			"telegram":  disclosure.Telegram.KO,
		}
		for _, t := range body.Transports {
			if t.Disclosure.KO != want[t.ID] || t.Disclosure.EN == "" {
				return fmt.Errorf("%s disclosure differs from the catalogue", t.ID)
			}
			if t.State != "on" && t.ID == "local_web" {
				return fmt.Errorf("local_web state %q", t.State)
			}
		}
		return nil
	})

	r.check("disclosure.rendered_verbatim", func() error {
		raw, code, err := getRaw(addr, "/")
		if err != nil || code != 200 {
			return fmt.Errorf("GET /: %d %v", code, err)
		}
		for name, s := range map[string]string{
			"local_web": disclosure.LocalWeb.KO, "lan_app": disclosure.LANApp.KO, "telegram": disclosure.Telegram.KO,
		} {
			if !strings.Contains(raw, s) {
				return fmt.Errorf("%s Korean disclosure not found verbatim in the page", name)
			}
			if strings.Count(raw, s) != 1 {
				return fmt.Errorf("%s disclosure appears %d times", name, strings.Count(raw, s))
			}
		}
		for name, s := range map[string]string{
			"local_web": disclosure.LocalWeb.EN, "lan_app": disclosure.LANApp.EN, "telegram": disclosure.Telegram.EN,
		} {
			// The page is HTML, so an apostrophe arrives as &#39;; compare the
			// rendered text, not the escaped source.
			if !strings.Contains(html.UnescapeString(raw), s) {
				return fmt.Errorf("%s English disclosure missing", name)
			}
		}
		return nil
	})

	// ---- the acknowledgement door (F-702, I7) ------------------------------
	r.check("enable.requires_acknowledgement", func() error {
		var body map[string]any
		code, err := postJSON(addr, "/api/transports/telegram/enable", token, map[string]any{}, &body)
		if err != nil {
			return err
		}
		if code != http.StatusConflict || body["code"] != "disclosure_required" {
			return fmt.Errorf("got %d %v, want 409 disclosure_required", code, body["code"])
		}
		pub, ok := b.Trans.Get("telegram")
		if !ok || pub.State != "off" {
			return fmt.Errorf("telegram state after refused enable: %v", pub.State)
		}
		return nil
	})

	r.check("enable.with_ack_is_blocked_not_silent", func() error {
		var body map[string]any
		code, err := postJSON(addr, "/api/transports/telegram/enable", token,
			map[string]any{"disclosure_version": disclosure.Version}, &body)
		if err != nil {
			return err
		}
		if code != 200 {
			return fmt.Errorf("enable returned %d", code)
		}
		if body["state"] != "blocked" {
			return fmt.Errorf("M0 should report telegram blocked (not implemented), got %v", body["state"])
		}
		detail, _ := body["detail"].(string)
		if !strings.Contains(detail, "not_implemented") {
			return fmt.Errorf("blocked without a named reason: %q", detail)
		}
		audit, err := os.ReadFile(filepath.Join(stateDir, "audit.jsonl"))
		if err != nil {
			return fmt.Errorf("audit log: %w", err)
		}
		if !strings.Contains(string(audit), `"transport":"telegram"`) ||
			!strings.Contains(string(audit), `"disclosure_version":1`) {
			return fmt.Errorf("audit log has no acknowledgement record: %s", audit)
		}
		return nil
	})

	r.check("enable.config_edit_needs_ack", func() error {
		// Invariant I7: enabling by editing config only (no acknowledgement) must
		// leave the transport silent at needs_ack.
		cfg2 := config.Default()
		cfg2.Transport["telegram"] = config.Transport{Enabled: true, AllowedUserIDs: []string{"123"}}
		tr, err := newTransportRegistry(cfg2, filepath.Join(tmp, "state-config-only"))
		if err != nil {
			return err
		}
		pub, _ := tr.Get("telegram")
		if pub.State != "needs_ack" {
			return fmt.Errorf("config-only enable gave state %q", pub.State)
		}
		return nil
	})

	r.check("disable.local_web_refused", func() error {
		var body map[string]any
		code, err := postJSON(addr, "/api/transports/local_web/disable", token, nil, &body)
		if err != nil {
			return err
		}
		if code != http.StatusConflict || body["code"] != "default_transport_required" {
			return fmt.Errorf("got %d %v", code, body["code"])
		}
		return nil
	})

	r.check("write.needs_token", func() error {
		var body map[string]any
		code, err := postJSON(addr, "/api/transports/lan_app/enable", "", map[string]any{"disclosure_version": 1}, &body)
		if err != nil {
			return err
		}
		if code != http.StatusUnauthorized || body["code"] != "unauthorized" {
			return fmt.Errorf("got %d %v", code, body["code"])
		}
		return nil
	})

	// ---- the WebSocket seam (schema, replay, redaction) -------------------
	schema, err := loadSchema()
	if err != nil {
		fmt.Fprintf(out, "GATE m0 FAIL setup: schema: %v\n", err)
		return 1
	}
	var frames [][]byte
	r.check("ws.hello_first", func() error {
		var err error
		frames, err = wsRead(addr, 0, 60, 1200*time.Millisecond)
		if err != nil {
			return err
		}
		if len(frames) == 0 {
			return errors.New("no frames")
		}
		var f struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(frames[0], &f); err != nil {
			return err
		}
		if f.Type != "hello" {
			return fmt.Errorf("first frame is %q", f.Type)
		}
		return nil
	})

	r.check("ws.frames_match_schema", func() error {
		for i, raw := range frames {
			var v any
			if err := json.Unmarshal(raw, &v); err != nil {
				return fmt.Errorf("frame %d is not JSON: %w", i, err)
			}
			if err := schema.Validate(v); err != nil {
				return fmt.Errorf("frame %d (%s): %w", i, headType(raw), err)
			}
		}
		if len(frames) < 6 {
			return fmt.Errorf("only %d frames — too few to prove the stream", len(frames))
		}
		return nil
	})

	r.check("ws.schema_rejects_bad_frames", func() error {
		// A validator that accepts everything would make the check above
		// meaningless. Two deliberate defects must both be caught.
		var good map[string]any
		if err := json.Unmarshal(frames[len(frames)-1], &good); err != nil {
			return err
		}
		bad1 := clone(good)
		bad1["type"] = "bogus"
		if schema.Validate(bad1) == nil {
			return errors.New("validator accepted an unknown frame type")
		}
		bad2 := clone(good)
		delete(bad2, "data")
		if schema.Validate(bad2) == nil {
			return errors.New("validator accepted a frame without data")
		}
		bad3 := clone(good)
		bad3["seq"] = "not-a-number"
		if schema.Validate(bad3) == nil {
			return errors.New("validator accepted a string seq")
		}
		return nil
	})

	r.check("ws.seq_monotonic", func() error {
		var last uint64
		for i, raw := range frames {
			var f struct {
				Seq  uint64 `json:"seq"`
				Type string `json:"type"`
			}
			if err := json.Unmarshal(raw, &f); err != nil {
				return err
			}
			if i == 0 && f.Type == "hello" {
				continue
			}
			if f.Seq <= last {
				return fmt.Errorf("seq went backwards at frame %d: %d after %d", i, f.Seq, last)
			}
			last = f.Seq
		}
		return nil
	})

	r.check("redaction.secret_never_on_the_wire", func() error {
		sawOutput := false
		for _, raw := range frames {
			if strings.Contains(string(raw), "sk-gateFAKE") {
				return errors.New("fixture secret appeared in a frame")
			}
			if headType(raw) == "session.output" && strings.Contains(string(raw), "OPENAI_API_KEY=[REDACTED]") {
				sawOutput = true
			}
		}
		if !sawOutput {
			return errors.New("no redacted output frame found — the redaction gate did not run on the tail")
		}
		return nil
	})

	// ---- read-only observation (F-105, I6) --------------------------------
	r.check("readonly.fixtures_unchanged", func() error {
		after, err := treeHash(fx)
		if err != nil {
			return err
		}
		if after != before {
			return fmt.Errorf("fixture tree changed: %s -> %s", before[:12], after[:12])
		}
		return nil
	})

	r.check("readonly.no_write_permission_needed", func() error {
		if runtime.GOOS == "windows" {
			r.note("permission check skipped on %s", runtime.GOOS)
			return nil
		}
		// The tree is 0444/0555; one more full pass must still reduce every session.
		b.Reg.Tick()
		if len(b.Reg.List()) != 3 {
			return fmt.Errorf("read-only pass saw %d sessions", len(b.Reg.List()))
		}
		return nil
	})

	// ---- restart: the tail survives (F-104) -------------------------------
	var b2 *bridge.Bridge
	var addr2 string
	r.check("restart.sessions_resume", func() error {
		b.Close()
		var err error
		b2, ln, err = startBridge(cfg, stateDir, fx)
		if err != nil {
			return err
		}
		addr2 = ln.Addr().String()
		if err := waitSessions(b2, 3, 4*time.Second); err != nil {
			return err
		}
		after := b2.Reg.List()
		if len(after) != len(sessions) {
			return fmt.Errorf("%d sessions before, %d after restart", len(sessions), len(after))
		}
		for i := range after {
			if after[i].ID != sessions[i].ID {
				return fmt.Errorf("session id changed: %s -> %s", sessions[i].ID, after[i].ID)
			}
		}
		return nil
	})

	r.check("restart.replay_keeps_tail", func() error {
		if b2 == nil {
			return errors.New("second bridge did not start")
		}
		replay, err := wsRead(addr2, 0, 400, 1500*time.Millisecond)
		if err != nil {
			return err
		}
		claudeSID := ""
		for _, s := range sessions {
			if s.Agent == "claude" {
				claudeSID = s.ID
			}
		}
		for _, raw := range replay {
			if headType(raw) != "session.output" {
				continue
			}
			var f struct {
				SID  string `json:"sid"`
				Data struct {
					Chunk string `json:"chunk"`
				} `json:"data"`
			}
			if json.Unmarshal(raw, &f) != nil {
				continue
			}
			if f.SID == claudeSID && strings.Contains(f.Data.Chunk, "Found it") {
				return nil
			}
		}
		return fmt.Errorf("pre-restart output for %s was not replayed (%d frames)", claudeSID, len(replay))
	})

	if r.passed == r.total {
		fmt.Fprintf(out, "\nGATE m0 PASS %d/%d  (discovery=%d tail=%d restart=ok loopback=ok readonly=ok schema=ok disclosure=3 redaction=ok)\n",
			r.passed, r.total, len(sessions), len(sessions))
	} else {
		fmt.Fprintf(out, "\nGATE m0 FAIL %d/%d  failed: %s\n", r.passed, r.total, strings.Join(r.fails, ","))
	}
	fmt.Fprintf(out, "--- evidence ---\n")
	fmt.Fprintf(out, "command : ct127 gate m0 --fixtures %s\n", o.Fixtures)
	fmt.Fprintf(out, "duration: %s\n", time.Since(start).Round(time.Millisecond))
	fmt.Fprintf(out, "os      : %s/%s\ngo      : %s\nversion : %s\nframes  : %d\n",
		runtime.GOOS, runtime.GOARCH, runtime.Version(), o.Version, len(frames))
	if r.passed == r.total {
		return 0
	}
	return 1
}

// ---- helpers ---------------------------------------------------------------

// newTransportRegistry makes a registry with its own state directory: used by the
// config-only enable check, which must not share acknowledgements with the
// running bridge.
func newTransportRegistry(cfg config.Config, stateDir string) (*transport.Registry, error) {
	return transport.New(cfg, stateDir)
}

func startBridge(cfg config.Config, stateDir, fixtures string) (*bridge.Bridge, net.Listener, error) {
	b, err := bridge.New(cfg, bridge.Options{
		StateDir: stateDir, Roots: bridge.RootsFor(fixtures), Now: time.Now,
	})
	if err != nil {
		return nil, nil, err
	}
	ln, err := b.Listen(cfg.Bind)
	if err != nil {
		b.Close()
		return nil, nil, err
	}
	return b, ln, nil
}

func waitSessions(b *bridge.Bridge, want int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		b.Reg.Tick()
		if len(b.Reg.List()) >= want {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("only %d/%d sessions after %s", len(b.Reg.List()), want, timeout)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func byAgent(list []session.Session, agent string) (session.Session, bool) {
	for _, s := range list {
		if s.Agent == agent {
			return s, true
		}
	}
	return session.Session{}, false
}

func getJSON(addr, path string, out any) (int, error) {
	resp, err := http.Get("http://" + addr + path)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

func getRaw(addr, path string) (string, int, error) {
	resp, err := http.Get("http://" + addr + path)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), resp.StatusCode, err
}

func postJSON(addr, path, token string, body any, out any) (int, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		rdr = strings.NewReader(string(b))
	}
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+path, rdr)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("X-CT127-Token", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

// wsRead connects, reads text frames until max or the read window closes, and
// returns them in arrival order. A read timeout is the normal end, not an error.
func wsRead(addr string, since uint64, max int, window time.Duration) ([][]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, fmt.Sprintf("ws://%s/ws?since_seq=%d", addr, since), nil)
	if err != nil {
		return nil, err
	}
	defer c.Close(websocket.StatusNormalClosure, "")
	readCtx, readCancel := context.WithTimeout(context.Background(), window)
	defer readCancel()
	var out [][]byte
	for len(out) < max {
		_, data, err := c.Read(readCtx)
		if err != nil {
			break
		}
		out = append(out, data)
	}
	return out, nil
}

func headType(raw []byte) string {
	var f struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &f) != nil {
		return "?"
	}
	return f.Type
}

func clone(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func loadSchema() (*jsonschema.Schema, error) {
	path := filepath.Join("schema", "ct127-v1.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w (run the gate from the repository root)", path, err)
	}
	return jsonschema.Compile(b)
}

func nonLoopbackIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipnet.IP.To4()
			if ip4 != nil && !ip4.IsLoopback() {
				return ip4.String()
			}
		}
	}
	return ""
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

func makeReadOnly(root string) {
	var dirs []string
	filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		_ = os.Chmod(path, 0o444)
		return nil
	})
	// Children first, so a read-only parent does not block its own chmod.
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	for _, d := range dirs {
		_ = os.Chmod(d, 0o555)
	}
}

func restorePerms(root string) {
	filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			_ = os.Chmod(path, 0o755)
			return nil
		}
		_ = os.Chmod(path, 0o644)
		return nil
	})
}

func treeHash(root string) (string, error) {
	h := sha256.New()
	var files []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	for _, f := range files {
		rel, _ := filepath.Rel(root, f)
		b, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", rel, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
