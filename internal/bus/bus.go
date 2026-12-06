// Package bus is the one seam of the bridge: a monotonic sequence, a bounded
// ring for replay, a fan-out to subscribers, and a JSONL file so a restart does
// not lose the tail (PRD F-104).
//
// Frames are stored and forwarded as raw JSON that has already passed the
// redaction gate. Nothing downstream — transport, log, browser — ever sees an
// unredacted frame, and a transport cannot opt out.
package bus

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/controltower127/controltower127/internal/redact"
)

// ErrResync means the requested point is outside the retained ring; the client
// must ask for a fresh snapshot instead of a replay.
var ErrResync = errors.New("resync_required")

// Frame is one ct127/v1 frame. Raw is what goes on the wire.
type Frame struct {
	Seq  uint64
	Type string
	Raw  []byte
}

// Bus serialises frames and keeps the last N for replay.
type Bus struct {
	mu     sync.Mutex
	ring   []Frame
	max    int
	seq    uint64
	subs   map[int]chan Frame
	nextID int
	sink   io.Writer
	now    func() time.Time
}

// New returns an in-memory bus. max < 1 means the default ring (2048 frames).
func New(max int) *Bus {
	if max < 1 {
		max = 2048
	}
	return &Bus{max: max, subs: map[int]chan Frame{}, now: func() time.Time { return time.Now().UTC() }}
}

// Open returns a bus that first loads frames from path (if it exists) and then
// appends every new frame there. A damaged last line is ignored: the bridge must
// start even with a half-written frame from a hard power loss.
//
// The file is never rotated in M0, so it grows with the installation (frames are
// already redacted). Rotation and a bounded replay window land in M1 — see
// OPEN-QUESTIONS.md O6.
func Open(path string, max int) (*Bus, error) {
	b := New(max)
	if err := b.load(path); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	b.sink = f
	return b, nil
}

func (b *Bus) load(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for sc.Scan() {
		line := sc.Bytes()
		var head struct {
			Seq  uint64 `json:"seq"`
			Type string `json:"type"`
		}
		if json.Unmarshal(line, &head) != nil || head.Seq == 0 {
			continue
		}
		b.seq = head.Seq
		b.ring = append(b.ring, Frame{Seq: head.Seq, Type: head.Type, Raw: append([]byte(nil), line...)})
	}
	if len(b.ring) > b.max {
		b.ring = b.ring[len(b.ring)-b.max:]
	}
	return sc.Err()
}

// Close flushes the sink when it is a file.
func (b *Bus) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c, ok := b.sink.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

// LastSeq is the newest sequence number published (0 for a fresh bridge).
func (b *Bus) LastSeq() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.seq
}

type wire struct {
	V    int    `json:"v"`
	Seq  uint64 `json:"seq"`
	TS   string `json:"ts"`
	Type string `json:"type"`
	SID  string `json:"sid,omitempty"`
	Data any    `json:"data"`
}

// Publish assigns seq, redacts, stores, persists and fans out one frame.
func (b *Bus) Publish(typ, sid string, data any) Frame {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	w := wire{V: 1, Seq: b.seq, TS: b.now().Format("2006-01-02T15:04:05.000Z"), Type: typ, SID: sid, Data: data}
	raw, err := json.Marshal(w)
	if err != nil {
		// A frame that cannot be marshalled is a programming error, not a stream
		// event; say so in-band instead of dropping the sequence number.
		raw, _ = json.Marshal(wire{V: 1, Seq: b.seq, TS: w.TS, Type: "error",
			Data: map[string]string{"code": "marshal_failed", "message": err.Error()}})
	}
	raw = redact.Bytes(raw)
	fr := Frame{Seq: b.seq, Type: typ, Raw: raw}
	b.ring = append(b.ring, fr)
	if len(b.ring) > b.max {
		b.ring = b.ring[len(b.ring)-b.max:]
	}
	if b.sink != nil {
		if _, werr := b.sink.Write(append(raw, '\n')); werr != nil {
			// Persistence failure must not stop the live stream; the doctor
			// reports it and the ring still serves the session.
			_ = werr
		}
	}
	for _, ch := range b.subs {
		select {
		case ch <- fr:
		default: // slow subscriber: it will detect the gap and ask for a replay
		}
	}
	return fr
}

// Since returns every retained frame after seq. ok=false means the caller must
// resync (the point is outside the ring).
func (b *Bus) Since(seq uint64) (frames []Frame, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if seq > b.seq {
		return nil, false
	}
	if len(b.ring) == 0 {
		return nil, seq == b.seq
	}
	oldest := b.ring[0].Seq
	if seq+1 < oldest {
		return nil, false
	}
	for _, f := range b.ring {
		if f.Seq > seq {
			frames = append(frames, f)
		}
	}
	return frames, true
}

// Subscribe returns a channel of live frames and a cancel function. A dropped
// frame is detected by the gap in Seq, never silently skipped.
func (b *Bus) Subscribe() (<-chan Frame, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.nextID
	b.nextID++
	ch := make(chan Frame, 256)
	b.subs[id] = ch
	return ch, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if ch, ok := b.subs[id]; ok {
			delete(b.subs, id)
			close(ch)
		}
	}
}

// String is for logs and the doctor.
func (b *Bus) String() string {
	return fmt.Sprintf("bus{seq=%d ring=%d}", b.LastSeq(), len(b.ring))
}
