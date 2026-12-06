package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/controltower127/controltower127/internal/bridge"
	"github.com/controltower127/controltower127/internal/config"
	"github.com/controltower127/controltower127/internal/transport/disclosure"
)

func fixtures(t *testing.T) string {
	p, err := filepath.Abs(filepath.Join("..", "..", "fixtures"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func newServer(t *testing.T) (*httptest.Server, *bridge.Bridge) {
	t.Helper()
	cfg := config.Default()
	cfg.Bind = "127.0.0.1:0"
	cfg.DeviceName = "test-pc"
	b, err := bridge.New(cfg, bridge.Options{StateDir: t.TempDir(), Roots: bridge.RootsFor(fixtures(t))})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(b.Srv.Handler())
	t.Cleanup(func() { ts.Close(); b.Close() })
	return ts, b
}

func TestIndexRendersDisclosuresVerbatim(t *testing.T) {
	ts, _ := newServer(t)
	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	body := sb.String()
	for _, s := range []string{disclosure.LocalWeb.KO, disclosure.LANApp.KO, disclosure.Telegram.KO} {
		if strings.Count(body, s) != 1 {
			t.Fatalf("disclosure missing or duplicated: %q", s)
		}
	}
}

func TestWriteNeedsTokenAndAck(t *testing.T) {
	ts, b := newServer(t)

	resp, err := http.Post(ts.URL+"/api/transports/lan_app/enable", "application/json", strings.NewReader(`{"disclosure_version":1}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("tokenless write = %d", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/transports/lan_app/enable", strings.NewReader(`{}`))
	req.Header.Set("X-CT127-Token", b.Srv.Token())
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]any
	json.NewDecoder(resp.Body).Decode(&body)
	if resp.StatusCode != http.StatusConflict || body["code"] != "disclosure_required" {
		t.Fatalf("no-ack enable = %d %v", resp.StatusCode, body["code"])
	}
}

func TestLocalWebDisableRefused(t *testing.T) {
	ts, b := newServer(t)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/transports/local_web/disable", nil)
	req.Header.Set("X-CT127-Token", b.Srv.Token())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]any
	json.NewDecoder(resp.Body).Decode(&body)
	if resp.StatusCode != http.StatusConflict || body["code"] != "default_transport_required" {
		t.Fatalf("got %d %v", resp.StatusCode, body["code"])
	}
}

func TestNonLoopbackRequestRefused(t *testing.T) {
	_, b := newServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/sessions", nil)
	req.RemoteAddr = "203.0.113.9:5555"
	rec := httptest.NewRecorder()
	b.Srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("off-host request = %d", rec.Code)
	}
}

func TestWSHelloAndFrames(t *testing.T) {
	ts, b := newServer(t)
	b.Reg.Tick()
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws?since_seq=0"
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(websocket.StatusNormalClosure, "")
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &f); err != nil || f.Type != "hello" {
		t.Fatalf("first frame = %s (%v)", data, err)
	}
}

func TestHealthSaysLoopback(t *testing.T) {
	ts, b := newServer(t)
	b.Srv.SetAddr("127.0.0.1:8787")
	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]any
	json.NewDecoder(resp.Body).Decode(&body)
	if body["loopback_only"] != true {
		t.Fatalf("health = %v", body)
	}
}
