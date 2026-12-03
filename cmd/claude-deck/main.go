package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"claude-deck/internal/config"
	"claude-deck/internal/events"
	"claude-deck/internal/hooks"
	"claude-deck/internal/launchd"
	"claude-deck/internal/server"
	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
)

// version is set with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "serve":
		if err := serve(log); err != nil {
			log.Error("serve failed", "err", err)
			os.Exit(1)
		}
	case "version":
		fmt.Println(version)
	case "hooks":
		if err := hooksCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "claude-deck hooks:", err)
			os.Exit(1)
		}
	case "tmux-host":
		if err := tmuxHostCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "claude-deck tmux-host:", err)
			os.Exit(1)
		}
	case "open", "stop", "install", "uninstall", "status":
		if err := launchdCmd(cmd, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "claude-deck "+cmd+":", err)
			os.Exit(1)
		}
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

const usage = `usage: claude-deck <command>

  open [--no-browser]   start the deck in the background if needed and open the UI
  stop                  stop the running deck (Claude sessions keep running in tmux)
  serve                 run the server in the foreground
  version               print the version
  hooks install|uninstall [--dry-run]   status hooks in ~/.claude/settings.json and every account dir
  install [--dry-run]   autostart at login (optional): install the LaunchAgent
  uninstall [--dry-run] autostart at login (optional): remove the LaunchAgent
  status                autostart at login (optional) and whether a deck is running
  tmux-host status|stop the tmux server that runs the sessions (stop ends every session)
`

func hooksCmd(args []string) error {
	if len(args) == 0 || (args[0] != "install" && args[0] != "uninstall") {
		return fmt.Errorf("usage: claude-deck hooks install|uninstall [--dry-run] [--settings <path>] [--no-sync]")
	}
	fs := flag.NewFlagSet("hooks "+args[0], flag.ContinueOnError)
	settings := fs.String("settings", config.ExpandHome("~/.claude/settings.json"), "Claude Code settings file")
	dry := fs.Bool("dry-run", false, "print the diff and write nothing")
	noSync := fs.Bool("no-sync", false, "skip ~/.claude/bin/sync-claude-accounts.sh")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	dataDir, err := config.DataDir()
	if err != nil {
		return err
	}
	cfg, err := config.Load(dataDir)
	if err != nil {
		return err
	}
	if cfg.Home, err = os.UserHomeDir(); err != nil {
		return err
	}
	hub := config.ExpandHome(*settings)
	return hooks.Run(hooks.Options{
		Install:  args[0] == "install",
		Settings: hub,
		Accounts: accountSettings(cfg, hub),
		Sync:     config.ExpandHome("~/.claude/bin/sync-claude-accounts.sh"),
		Port:     cfg.Port,
		DryRun:   *dry,
		NoSync:   *noSync,
	}, os.Stdout, os.Stderr)
}

// accountSettings lists each existing account dir's settings.json; ~/.claude is the hub itself.
func accountSettings(cfg *config.Config, hub string) []string {
	var out []string
	for _, a := range cfg.AccountList() {
		if a.ConfigDir == "" {
			continue
		}
		if fi, err := os.Stat(a.ConfigDir); err != nil || !fi.IsDir() {
			continue
		}
		if p := filepath.Join(a.ConfigDir, "settings.json"); p != hub {
			out = append(out, p)
		}
	}
	return out
}

// deckTmux is the deck's own tmux server, hosted by Claude Deck Tmux.app so its panes keep that app's Documents access.
func deckTmux(bin, home string) tmux.Tmux {
	return tmux.Tmux{Bin: bin, Socket: tmux.DeckSocket, HostApp: filepath.Join(home, "Applications", "Claude Deck Tmux.app")}
}

func tmuxHostCmd(args []string) error {
	if len(args) != 1 || (args[0] != "status" && args[0] != "stop") {
		return errors.New("usage: claude-deck tmux-host status|stop")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	bin, _ := exec.LookPath("tmux")
	tm := deckTmux(bin, home)
	ctx := context.Background()
	pid := tm.ServerPID(ctx)
	if args[0] == "stop" {
		if pid == 0 {
			fmt.Println("tmux host: not running")
			return nil
		}
		names, err := tm.List(ctx)
		if err != nil {
			return err
		}
		if err := tm.Command(ctx, "kill-server").Run(); err != nil {
			return err
		}
		fmt.Printf("tmux host stopped; ended %d deck session(s) %v; resume them from the deck\n", len(names), names)
		return nil
	}
	if _, err := os.Stat(tm.HostApp); err != nil {
		fmt.Printf("tmux host: %s is not installed (run make install-tmux-host)\n", tm.HostApp)
	}
	if pid == 0 {
		fmt.Println("tmux host: not running (the deck opens it on the next launch)")
		return nil
	}
	names, err := tm.List(ctx)
	if err != nil {
		return err
	}
	docs := "ok"
	if err := tm.Probe(ctx, filepath.Join(home, "Documents")); err != nil {
		docs = "denied: allow Claude Deck Tmux in System Settings › Privacy & Security › Files and Folders"
	}
	fmt.Printf("tmux host: running (pid %d, socket %s), %d deck session(s)\nDocuments: %s\n", pid, tm.Socket, len(names), docs)
	return nil
}

func launchdCmd(cmd string, args []string) error {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "print what would happen and change nothing")
	noBrowser := fs.Bool("no-browser", false, "open: start the server but do not open the UI")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dataDir, err := config.DataDir()
	if err != nil {
		return err
	}
	cfg, err := config.Load(dataDir)
	if err != nil {
		return err
	}
	m, err := launchd.New(cfg.Port, os.Stdout)
	if err != nil {
		return err
	}
	ctx := context.Background()
	switch cmd {
	case "open":
		return m.Open(ctx, *noBrowser)
	case "stop":
		return m.Stop(ctx)
	case "install":
		return m.Install(ctx, *dry)
	case "uninstall":
		return m.Uninstall(ctx, *dry)
	default:
		return m.Status(ctx)
	}
}

func serve(log *slog.Logger) error {
	dataDir, err := config.DataDir()
	if err != nil {
		return err
	}
	cfg, err := config.Load(dataDir)
	if err != nil {
		return err
	}
	if cfg.Home, err = os.UserHomeDir(); err != nil {
		return err
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()

	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(sigCtx)
	defer cancel()

	// Under launchd PATH comes from the plist; resolve tmux once and exec it by absolute path.
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		log.Error("tmux not found on PATH; sessions will not start or attach", "PATH", os.Getenv("PATH"))
		tmuxBin = ""
	} else {
		log.Info("tmux", "path", tmuxBin)
	}

	tm := deckTmux(tmuxBin, cfg.Home)
	if err := tm.EnsureServer(ctx); err != nil {
		log.Error("tmux host", "err", err)
	} else if err := tm.ScrubEnv(ctx); err != nil {
		log.Warn("tmux: scrub environment", "err", err)
	}
	s := &server.Server{
		Config:   cfg,
		Tmux:     tm,
		Store:    st,
		Bus:      events.NewBus(),
		Jira:     server.KeychainJira(cfg),
		Version:  version,
		Log:      log,
		Shutdown: cancel,
	}
	log.Info("starting", "version", version, "data", dataDir)
	s.ResumeInterrupted(ctx)
	if err := s.Reconcile(ctx); err != nil {
		log.Error("reconcile sessions", "err", err)
	}
	go s.RunBackground(ctx)
	err = s.Run(ctx)
	log.Info("stopped")
	return err
}
