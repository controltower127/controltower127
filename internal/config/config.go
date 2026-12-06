// Package config loads ~/.controltower127/config.toml and enforces the one
// rule that must never depend on the caller: the default bind is loopback, and a
// non-loopback bind needs an explicit flag (PRD F-601/F-602, I1).
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// DefaultBind is the one address the bridge listens on unless told otherwise.
const DefaultBind = "127.0.0.1:8787"

// Transport is a [transport.<id>] block. Secrets never live here (F-603).
type Transport struct {
	Enabled        bool     `toml:"enabled"`
	AllowedUserIDs []string `toml:"allowed_user_ids"`
	TokenFile      string   `toml:"token_file"`
}

// Config is the whole file.
type Config struct {
	Bind              string               `toml:"bind"`
	DeviceName        string               `toml:"device_name"`
	StallAfterSeconds int                  `toml:"stall_after_seconds"`
	Transport         map[string]Transport `toml:"transport"`
}

// Default is a fresh install: local web only, loopback only.
func Default() Config {
	return Config{
		Bind:              DefaultBind,
		DeviceName:        hostname(),
		StallAfterSeconds: 600,
		Transport: map[string]Transport{
			"local_web": {Enabled: true},
			"lan_app":   {Enabled: false},
			"telegram":  {Enabled: false, AllowedUserIDs: nil},
		},
	}
}

func hostname() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "this-pc"
	}
	return h
}

// Home returns the bridge's data directory: $CT127_HOME or ~/.controltower127.
func Home() string {
	if v := os.Getenv("CT127_HOME"); v != "" {
		return v
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ".controltower127"
	}
	return filepath.Join(h, ".controltower127")
}

// Load reads <home>/config.toml. A missing file is not an error: the defaults
// are the safe state, and `ct127 up` writes them on first run.
func Load(home string) (Config, string, error) {
	cfg := Default()
	path := filepath.Join(home, "config.toml")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return cfg, path, nil
	}
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return cfg, path, fmt.Errorf("config %s: %w", path, err)
	}
	cfg.applyDefaults()
	return cfg, path, nil
}

func (c *Config) applyDefaults() {
	if strings.TrimSpace(c.Bind) == "" {
		c.Bind = DefaultBind
	}
	if c.DeviceName == "" {
		c.DeviceName = hostname()
	}
	if c.StallAfterSeconds <= 0 {
		c.StallAfterSeconds = 600
	}
	if c.Transport == nil {
		c.Transport = Default().Transport
	}
	for _, id := range []string{"local_web", "lan_app", "telegram"} {
		if _, ok := c.Transport[id]; !ok {
			c.Transport[id] = Default().Transport[id]
		}
	}
}

// Save writes cfg with owner-only permissions. Used by `ct127 up` on first run.
func Save(home string, cfg Config) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString("# ControlTower127 config — generated on first run.\n")
	sb.WriteString("# The default bind is loopback only. Remote mode needs --i-know.\n\n")
	enc := toml.NewEncoder(&sb)
	if err := enc.Encode(cfg); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, "config.toml"), []byte(sb.String()), 0o600)
}

// IsLoopback reports whether addr is a loopback listener.
func IsLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.Trim(host, "[]")
	if host == "" || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ValidateBind refuses a non-loopback address unless the operator passed
// --i-know, and never accepts an unparsable one.
func ValidateBind(addr string, iKnow bool) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("bind_malformed: %q (want host:port)", addr)
	}
	if port == "" {
		return fmt.Errorf("bind_malformed: %q has no port", addr)
	}
	host = strings.Trim(host, "[]")
	if host == "" || host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("bind_malformed: %q is not an IP address (use 127.0.0.1 or a literal address)", addr)
	}
	if ip.IsLoopback() {
		return nil
	}
	if !iKnow {
		return fmt.Errorf("remote_bind_requires_i_know: %q is not loopback; pass --i-know and use your own tunnel", addr)
	}
	return nil
}
