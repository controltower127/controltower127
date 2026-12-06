package bus_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/controltower127/controltower127/internal/bus"
)

func TestSequenceAndReplay(t *testing.T) {
	b := bus.New(16)
	for i := 0; i < 3; i++ {
		b.Publish("hello", "", map[string]int{"i": i})
	}
	frames, ok := b.Since(0)
	if !ok || len(frames) != 3 {
		t.Fatalf("since(0) = %d frames ok=%v", len(frames), ok)
	}
	frames, ok = b.Since(2)
	if !ok || len(frames) != 1 || frames[0].Seq != 3 {
		t.Fatalf("since(2) = %+v ok=%v", frames, ok)
	}
	if _, ok := b.Since(99); ok {
		t.Fatal("since(future) accepted")
	}
	for i := 1; i < len(frames); i++ {
		if frames[i].Seq <= frames[i-1].Seq {
			t.Fatal("seq not monotonic")
		}
	}
}

func TestRingOverflowNeedsResync(t *testing.T) {
	b := bus.New(3)
	for i := 0; i < 6; i++ {
		b.Publish("hello", "", map[string]int{"i": i})
	}
	if _, ok := b.Since(0); ok {
		t.Fatal("since(0) should be outside a 3-frame ring after 6 publishes")
	}
	if frames, ok := b.Since(4); !ok || len(frames) != 2 {
		t.Fatalf("since(4) = %d ok=%v", len(frames), ok)
	}
}

func TestRestartReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bus.jsonl")
	b, err := bus.Open(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	b.Publish("session.output", "claude:abcdef", map[string]string{"chunk": "hello"})
	b.Publish("session.state", "claude:abcdef", map[string]string{"state": "working"})
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	b2, err := bus.Open(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer b2.Close()
	if b2.LastSeq() != 2 {
		t.Fatalf("last seq after restart = %d", b2.LastSeq())
	}
	frames, ok := b2.Since(0)
	if !ok || len(frames) != 2 {
		t.Fatalf("replay = %d ok=%v", len(frames), ok)
	}
	if !strings.Contains(string(frames[0].Raw), `"chunk":"hello"`) {
		t.Fatalf("tail lost: %s", frames[0].Raw)
	}
}

func TestDamagedLastLineStillOpens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bus.jsonl")
	good := `{"v":1,"seq":1,"ts":"2026-12-06T00:00:00.000Z","type":"hello","data":{}}`
	if err := os.WriteFile(path, []byte(good+"\n{\"v\":1,\"seq\":2"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := bus.Open(path, 0)
	if err != nil {
		t.Fatalf("half-written frame blocked startup: %v", err)
	}
	defer b.Close()
	if b.LastSeq() != 1 {
		t.Fatalf("last seq = %d", b.LastSeq())
	}
}

func TestRedactionRunsBeforeStorage(t *testing.T) {
	b := bus.New(8)
	fr := b.Publish("session.output", "claude:abcdef", map[string]string{"chunk": "OPENAI_API_KEY=sk-live-0123456789abcdef"})
	if strings.Contains(string(fr.Raw), "sk-live-0123456789abcdef") {
		t.Fatalf("secret stored in the frame: %s", fr.Raw)
	}
	if !strings.Contains(string(fr.Raw), "[REDACTED]") {
		t.Fatalf("nothing was redacted: %s", fr.Raw)
	}
}

func TestCancelThenPublishDoesNotPanic(t *testing.T) {
	b := bus.New(8)
	ch, cancel := b.Subscribe()
	cancel()
	cancel() // idempotent
	b.Publish("hello", "", map[string]string{"x": "1"})
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("canceled subscription still delivered")
		}
	default:
	}
}
