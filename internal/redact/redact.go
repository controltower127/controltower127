// Package redact removes credentials from anything that leaves the bridge.
//
// It runs inside the bus fan-out, before any transport sees a frame
// (IMPLEMENTATION_PLAN §8.1 rule 3), so a new transport inherits it and cannot
// forget it. Tool arguments are never carried at all — only an 8-byte hash
// (adapter.Sig) — so this list is the second line, not the only one.
package redact

import "regexp"

type rule struct {
	re   *regexp.Regexp
	repl string
}

// Order matters: a private-key block is removed before its lines could be
// mistaken for key=value pairs.
var rules = []rule{
	{
		regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`),
		"[REDACTED_PRIVATE_KEY]",
	},
	{
		regexp.MustCompile(`\b(?:sk-[A-Za-z0-9_-]{16,}|gh[pousr]_[A-Za-z0-9]{20,}|xox[abprs]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{30,})`),
		"[REDACTED_TOKEN]",
	},
	{
		regexp.MustCompile(`(?i)("(?:[A-Za-z0-9_.-]*(?:api[_-]?key|apikey|token|secret|password|passwd|cookie)[A-Za-z0-9_.-]*)"\s*:\s*")[^"]*"`),
		`${1}[REDACTED]"`,
	},
	{
		regexp.MustCompile(`(?i)(authorization\s*:\s*bearer\s+)[^\s"\\]+`),
		`${1}[REDACTED]`,
	},
	{
		regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:API_KEY|TOKEN|SECRET|PASSWORD|PASSWD))\s*=\s*[^\s"&\\]+`),
		`${1}=[REDACTED]`,
	},
}

// String returns s with every registered credential pattern replaced.
func String(s string) string {
	for _, r := range rules {
		s = r.re.ReplaceAllString(s, r.repl)
	}
	return s
}

// Bytes is String for a byte slice, returning a new slice.
func Bytes(b []byte) []byte { return []byte(String(string(b))) }
