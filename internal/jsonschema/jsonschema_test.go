package jsonschema_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/controltower127/controltower127/internal/jsonschema"
)

func load(t *testing.T) *jsonschema.Schema {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "schema", "ct127-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := jsonschema.Compile(b)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func decode(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

const goodHello = `{"v":1,"seq":12,"ts":"2026-12-06T07:12:03.441Z","type":"hello","data":{
 "bridge":"0.3.2","schema":1,"device":{"name":"pc"},"demo":false,
 "agents":[{"id":"claude","capabilities":{"observe":true,"instruct":false,"approve":false,"stop":false},
            "when_owned":{"observe":true,"instruct":true,"approve":true,"stop":true},"note":"x"}],
 "transports":[{"id":"local_web","state":"on","capabilities":{"observe":true,"instruct":true,"approve":true,"stop":true},"disclosure_version":1}]}}`

const goodState = `{"v":1,"seq":13,"ts":"2026-12-06T07:12:03.441Z","type":"session.state","sid":"claude:8f3c2a",
 "data":{"state":"working","detail":"editing","since":"2026-12-06T07:04:10Z"}}`

func TestValidFrames(t *testing.T) {
	s := load(t)
	for _, doc := range []string{goodHello, goodState} {
		if err := s.Validate(decode(t, doc)); err != nil {
			t.Fatalf("valid frame rejected: %v\n%s", err, doc)
		}
	}
}

func TestInvalidFrames(t *testing.T) {
	s := load(t)
	cases := map[string]string{
		"unknown type":       `{"v":1,"seq":1,"ts":"2026-12-06T07:12:03.441Z","type":"bogus","data":{}}`,
		"missing data":       `{"v":1,"seq":1,"ts":"2026-12-06T07:12:03.441Z","type":"hello"}`,
		"wrong schema":       strings.Replace(goodHello, `"schema":1`, `"schema":2`, 1),
		"bad state word":     strings.Replace(goodState, `"working"`, `"busy"`, 1),
		"bad sid":            strings.Replace(goodState, `"claude:8f3c2a"`, `"claude:XYZ"`, 1),
		"string seq":         `{"v":1,"seq":"1","ts":"2026-12-06T07:12:03.441Z","type":"hello","data":{}}`,
		"missing capability": strings.Replace(goodHello, `,"stop":false`, ``, 1),
		"extra property":     strings.Replace(goodState, `"detail":"editing"`, `"detail":"editing","x":1`, 1),
		"bad ts":             strings.Replace(goodState, `"2026-12-06T07:12:03.441Z"`, `"yesterday"`, 1),
		"bad tool phase":     `{"v":1,"seq":2,"ts":"2026-12-06T07:12:03.441Z","type":"session.tool","sid":"agy:abcdef","data":{"tool":"read_file","phase":"begin","ok":true,"sig":"deadbeef"}}`,
		"negative tokens":    `{"v":1,"seq":2,"ts":"2026-12-06T07:12:03.441Z","type":"usage","sid":"agy:abcdef","data":{"tokens_in":-1,"tokens_out":0,"cache_read":0,"source":"measured"}}`,
	}
	for name, doc := range cases {
		if err := s.Validate(decode(t, doc)); err == nil {
			t.Errorf("%s: invalid frame accepted", name)
		}
	}
}

func TestUnresolvableRefFailsCompile(t *testing.T) {
	if _, err := jsonschema.Compile([]byte(`{"$ref":"#/$defs/missing"}`)); err == nil {
		t.Fatal("compile accepted a dangling $ref")
	}
}

// TestPropertyFramesFromTheBridgeValidate generates state frames in the shapes
// the registry emits and asserts the published schema accepts every one. A
// schema that only accepts the happy path is not a contract.
func TestPropertyFramesFromTheBridgeValidate(t *testing.T) {
	s := load(t)
	states := []string{"starting", "working", "waiting_input", "waiting_approval", "done", "stalled", "stopped", "unknown"}
	details := []string{"", "editing", "reading", "running", "turn ended", "quiet"}
	rapid.Check(t, func(t *rapid.T) {
		frame := map[string]any{
			"v": 1, "seq": rapid.Uint64Range(0, 1<<40).Draw(t, "seq"),
			"ts": "2026-12-06T07:12:03.441Z", "type": "session.state", "sid": "claude:abcdef",
			"data": map[string]any{
				"state":  rapid.SampledFrom(states).Draw(t, "state"),
				"detail": rapid.SampledFrom(details).Draw(t, "detail"),
				"since":  rapid.SampledFrom([]string{"2026-12-06T07:04:10Z", "2026-12-06T07:04:10.123Z"}).Draw(t, "since"),
			},
		}
		raw, err := json.Marshal(frame)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		if err := s.Validate(v); err != nil {
			t.Fatalf("bridge-shaped frame rejected: %v\n%s", err, raw)
		}
	})
}

func TestTypeUnion(t *testing.T) {
	s, err := jsonschema.Compile([]byte(`{"type":["string","null"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(nil); err != nil {
		t.Fatalf("null rejected: %v", err)
	}
	if err := s.Validate(1.0); err == nil {
		t.Fatal("number accepted")
	}
}
