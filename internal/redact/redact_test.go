package redact_test

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/controltower127/controltower127/internal/redact"
)

func TestKnownPatterns(t *testing.T) {
	cases := []struct{ in, secret string }{
		{"OPENAI_API_KEY=sk-abcdefghijklmnop1234", "sk-abcdefghijklmnop1234"},
		{"Authorization: Bearer abcdef0123456789", "abcdef0123456789"},
		{`{"api_key":"topsecretvalue"}`, "topsecretvalue"},
		{`{"cookie":"session=abc"}`, "session=abc"},
		{"ghp_abcdefghijklmnopqrstuvwxyz0123", "ghp_abcdefghijklmnopqrstuvwxyz0123"},
		{"-----BEGIN RSA PRIVATE KEY-----\nMIIE\n-----END RSA PRIVATE KEY-----", "MIIE"},
	}
	for _, c := range cases {
		out := redact.String(c.in)
		if strings.Contains(out, c.secret) {
			t.Fatalf("%q leaked through: %q", c.secret, out)
		}
	}
}

func TestPlainTextSurvives(t *testing.T) {
	in := "Editing src/login.ts — token budget is fine"
	if got := redact.String(in); got != in {
		t.Fatalf("ordinary text changed: %q", got)
	}
}

// TestPropertySecretNeverSurvives generates arbitrary credentials in the shapes
// a real log uses and asserts none of their bytes reach the redacted form.
func TestPropertySecretNeverSurvives(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v := rapid.StringMatching(`[A-Za-z0-9]{16,32}`).Draw(t, "secret")
		for _, tmpl := range []string{
			"OPENAI_API_KEY=%s",
			"Authorization: Bearer %s",
			`{"api_key":"%s"}`,
			`{"text":"PASSWORD=%s"}`,
		} {
			in := strings.Replace(tmpl, "%s", v, 1)
			out := redact.String(in)
			if strings.Contains(out, v) {
				t.Fatalf("%q survived redaction in %q → %q", v, in, out)
			}
		}
	})
}
