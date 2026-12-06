// Package tail follows an append-only transcript without ever writing to it.
//
// Semantics that matter (IMPLEMENTATION_PLAN §11.2):
//   - a partial line at the end is kept until its newline arrives, so a record
//     split across two reads is never lost and never seen twice;
//   - a shorter file, or a different file at the same path, resets to offset 0
//     and the caller starts a fresh snapshot (rotation, compaction, truncation);
//   - a single line longer than MaxLine is dropped instead of growing memory:
//     a log line that large is not a record we can use.
package tail

import (
	"bytes"
	"io"
	"os"
)

// MaxLine bounds one JSONL record. 4 MB is far above any real transcript line
// and far below a runaway append.
const MaxLine = 4 << 20

// Result is one read: the complete lines available now, plus what happened.
type Result struct {
	Lines   [][]byte
	Reset   bool // file shrank or was replaced; caller must start a new snapshot
	Rotated bool // Reset for the inode-change reason
	Dropped int  // lines discarded for exceeding MaxLine
}

// Tail is an offset into one file.
type Tail struct {
	path    string
	off     int64
	partial []byte
	info    os.FileInfo
}

// Open stats the path and positions the tail at the end of the file, so the
// bridge shows what happens next rather than replaying old history as new.
func Open(path string) (*Tail, error) { return OpenWindow(path, 0) }

// OpenWindow positions the tail at most window bytes before the end: enough of
// the recent transcript to know what the session is doing, bounded so a huge
// log does not turn one poll into a full read. A window that starts mid-line
// yields one garbage line, which the reducers skip.
func OpenWindow(path string, window int64) (*Tail, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	off := st.Size()
	if window > 0 {
		if off > window {
			off -= window
		} else {
			off = 0
		}
	}
	return &Tail{path: path, off: off, info: st}, nil
}

// OpenFromStart positions the tail at offset 0 (used by tests and by a caller
// that wants the retained history on first sight).
func OpenFromStart(path string) (*Tail, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	return &Tail{path: path, info: st}, nil
}

// Path returns the followed file.
func (t *Tail) Path() string { return t.path }

// Read returns every complete line appended since the last call.
func (t *Tail) Read() (Result, error) {
	var res Result
	f, err := os.Open(t.path) // read-only, always
	if err != nil {
		return res, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return res, err
	}
	if t.info != nil && !os.SameFile(t.info, st) {
		res.Reset, res.Rotated = true, true
		t.off, t.partial = 0, nil
	}
	if st.Size() < t.off {
		res.Reset = true
		t.off, t.partial = 0, nil
	}
	t.info = st
	if st.Size() == t.off {
		return res, nil
	}
	if _, err := f.Seek(t.off, io.SeekStart); err != nil {
		return res, err
	}

	buf := make([]byte, 64<<10)
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			t.off += int64(n)
			chunk := buf[:n]
			for {
				i := bytes.IndexByte(chunk, '\n')
				if i < 0 {
					t.partial = append(t.partial, chunk...)
					break
				}
				line := append(t.partial, chunk[:i]...)
				t.partial = nil
				// A trailing CR (Windows CRLF) belongs to the separator.
				line = bytes.TrimSuffix(line, []byte{'\r'})
				t.appendLine(&res, line)
				chunk = chunk[i+1:]
			}
			if len(t.partial) > MaxLine {
				t.partial = nil
				res.Dropped++
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return res, rerr
		}
	}
	return res, nil
}

func (t *Tail) appendLine(res *Result, line []byte) {
	if len(line) == 0 {
		return
	}
	// Copy: the read buffer is reused.
	res.Lines = append(res.Lines, append([]byte(nil), line...))
}
