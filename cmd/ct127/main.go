// Command ct127 is the whole product in one binary: the bridge (`up`), the
// local diagnostic (`doctor`), the milestone gate (`gate`) and its identity.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/controltower127/controltower127/internal/adapter/agy"
	"github.com/controltower127/controltower127/internal/adapter/claude"
	"github.com/controltower127/controltower127/internal/adapter/codex"
	"github.com/controltower127/controltower127/internal/bridge"
	"github.com/controltower127/controltower127/internal/config"
	"github.com/controltower127/controltower127/internal/gate"
	"github.com/controltower127/controltower127/internal/session"
	"github.com/controltower127/controltower127/internal/transport"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var code int
	switch os.Args[1] {
	case "up":
		code = up(os.Args[2:])
	case "doctor":
		code = doctor(os.Args[2:])
	case "gate":
		code = gateCmd(os.Args[2:])
	case "version", "--version", "-v":
		fmt.Println(bridge.Version)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "ct127: unknown command %q\n", os.Args[1])
		usage()
		code = 2
	}
	os.Exit(code)
}

func usage() {
	fmt.Fprint(os.Stderr, `ct127 — ControlTower127 bridge

  ct127 up       [--home DIR] [--bind ADDR] [--i-know] [--fixtures DIR]
  ct127 doctor   [--home DIR] [--fixtures DIR]
  ct127 gate m0  [--fixtures DIR]
  ct127 version

The default bind is 127.0.0.1:8787. A non-loopback bind is refused unless
--i-know is passed; the bridge never opens a port for you.
`)
}

func up(args []string) int {
	fs := flag.NewFlagSet("up", flag.ContinueOnError)
	home := fs.String("home", config.Home(), "data directory ($CT127_HOME)")
	bind := fs.String("bind", "", "listen address (default from config, 127.0.0.1:8787)")
	iKnow := fs.Bool("i-know", false, "allow a non-loopback bind (use your own tunnel)")
	fixtures := fs.String("fixtures", "", "observe fixture directories instead of real agent homes")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, path, err := config.Load(*home)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ct127 up:", err)
		return 1
	}
	if _, statErr := os.Stat(path); os.IsNotExist(statErr) {
		if err := config.Save(*home, cfg); err != nil {
			fmt.Fprintln(os.Stderr, "ct127 up: cannot write default config:", err)
			return 1
		}
		fmt.Printf("ct127: wrote default config %s\n", path)
	}
	addr := cfg.Bind
	if *bind != "" {
		addr = *bind
	}
	if err := config.ValidateBind(addr, *iKnow); err != nil {
		fmt.Fprintln(os.Stderr, "ct127 up:", err)
		return 1
	}

	b, err := bridge.New(cfg, bridge.Options{
		Home: *home, StateDir: filepath.Join(*home, "state"),
		Roots: bridge.RootsFor(*fixtures), Version: bridge.Version,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "ct127 up:", err)
		return 1
	}
	defer b.Close()
	ln, err := b.Listen(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ct127 up:", err)
		return 1
	}
	bound := ln.Addr().String()
	fmt.Printf("ct127 %s up\n", bridge.Version)
	fmt.Printf("  bind   %s (%s)\n", bound, loopbackWord(bound))
	fmt.Printf("  open   http://%s/?token=%s\n", bound, b.Srv.Token())
	for _, tr := range b.Trans.Snapshot() {
		fmt.Printf("  door   %-9s %s\n", tr.ID, tr.State)
	}
	fmt.Printf("  config %s\n  state  %s\n", path, filepath.Join(*home, "state"))
	fmt.Println("  ctrl-c to stop (observation never writes to an agent's files)")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	b.Reg.Tick()
	for {
		select {
		case <-ctx.Done():
			fmt.Println("\nct127: stopped")
			return 0
		case <-tick.C:
			b.Reg.Tick()
		}
	}
}

func loopbackWord(addr string) string {
	if config.IsLoopback(addr) {
		return "loopback only"
	}
	return "NON-LOOPBACK — reachable from the network"
}

func doctor(args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	home := fs.String("home", config.Home(), "data directory ($CT127_HOME)")
	fixtures := fs.String("fixtures", "", "check fixture directories instead of real agent homes")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, path, err := config.Load(*home)
	if err != nil {
		fmt.Fprintln(os.Stderr, "doctor:", err)
		return 1
	}
	fmt.Printf("ct127 %s  %s/%s  %s\n", bridge.Version, runtime.GOOS, runtime.GOARCH, runtime.Version())
	fmt.Printf("config   %s\n", path)
	fmt.Printf("bind     %s (%s)\n", cfg.Bind, loopbackWord(cfg.Bind))
	if err := config.ValidateBind(cfg.Bind, false); err != nil {
		fmt.Printf("bind     WARNING: %v\n", err)
	}
	tr, err := transport.New(cfg, filepath.Join(*home, "state"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "doctor:", err)
		return 1
	}
	for _, t := range tr.Snapshot() {
		fmt.Printf("door     %-9s %-10s %s\n", t.ID, t.State, t.Detail)
	}
	reg := session.New(nil, session.Options{Roots: bridge.RootsFor(*fixtures)})
	reg.Add(claude.New())
	reg.Add(codex.New())
	reg.Add(agy.New())
	for _, a := range reg.Adapters() {
		for _, root := range bridge.RootsFor(*fixtures)[a.Agent()] {
			cands, err := a.Discover(root)
			state := "missing"
			if err == nil {
				state = fmt.Sprintf("%d transcript(s)", len(cands))
			}
			fmt.Printf("agent    %-9s %-60s %s\n", a.Agent(), root, state)
		}
	}
	return 0
}

func gateCmd(args []string) int {
	if len(args) == 0 || args[0] != "m0" {
		fmt.Fprintln(os.Stderr, "usage: ct127 gate m0 [--fixtures DIR]")
		return 2
	}
	fs := flag.NewFlagSet("gate m0", flag.ContinueOnError)
	fixtures := fs.String("fixtures", "fixtures", "fixture root (claude/, codex/, agy/)")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	return gate.Run(gate.Options{Version: bridge.Version, Fixtures: *fixtures, Out: os.Stdout})
}
