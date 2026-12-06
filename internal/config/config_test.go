package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/controltower127/controltower127/internal/config"
)

func TestDefaultsAreLoopback(t *testing.T) {
	cfg, path, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Bind != "127.0.0.1:8787" {
		t.Fatalf("bind = %q", cfg.Bind)
	}
	if !cfg.Transport["local_web"].Enabled {
		t.Fatal("local_web must default to on")
	}
	if cfg.Transport["lan_app"].Enabled || cfg.Transport["telegram"].Enabled {
		t.Fatal("lan_app/telegram must default to off")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("loading a missing config should not create one")
	}
}

func TestValidateBind(t *testing.T) {
	ok := []string{"127.0.0.1:8787", "localhost:8787", "[::1]:8787", "127.0.0.1:0"}
	for _, a := range ok {
		if err := config.ValidateBind(a, false); err != nil {
			t.Errorf("%s refused: %v", a, err)
		}
	}
	if err := config.ValidateBind("0.0.0.0:8787", false); err == nil {
		t.Error("0.0.0.0 accepted without --i-know")
	}
	if err := config.ValidateBind("192.168.0.10:8787", false); err == nil {
		t.Error("LAN address accepted without --i-know")
	}
	if err := config.ValidateBind("0.0.0.0:8787", true); err != nil {
		t.Errorf("explicit --i-know refused: %v", err)
	}
	for _, bad := range []string{"", "127.0.0.1", "not-an-ip:80", ":8787"} {
		if err := config.ValidateBind(bad, false); err == nil && bad != ":8787" {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.DeviceName = "gate-pc"
	if err := config.Save(dir, cfg); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("config.toml is not owner-only: %v", info.Mode())
	}
	got, _, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.DeviceName != "gate-pc" || got.Bind != cfg.Bind {
		t.Fatalf("round trip lost fields: %+v", got)
	}
}

func TestIsLoopback(t *testing.T) {
	for _, a := range []string{"127.0.0.1:1", "[::1]:1", "localhost:1"} {
		if !config.IsLoopback(a) {
			t.Errorf("%s not loopback", a)
		}
	}
	for _, a := range []string{"0.0.0.0:1", "10.0.0.2:1"} {
		if config.IsLoopback(a) {
			t.Errorf("%s reported loopback", a)
		}
	}
}
