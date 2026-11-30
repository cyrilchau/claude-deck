package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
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
	case "install", "uninstall", "status":
		if err := launchdCmd(cmd, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "claude-deck "+cmd+":", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "usage: claude-deck [serve|version|hooks install|hooks uninstall|install|uninstall|status]\n")
		os.Exit(2)
	}
}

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
	return hooks.Run(hooks.Options{
		Install:  args[0] == "install",
		Settings: config.ExpandHome(*settings),
		Sync:     config.ExpandHome("~/.claude/bin/sync-claude-accounts.sh"),
		Port:     cfg.Port,
		DryRun:   *dry,
		NoSync:   *noSync,
	}, os.Stdout, os.Stderr)
}

func launchdCmd(cmd string, args []string) error {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "print what would happen and change nothing")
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
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Under launchd PATH comes from the plist; resolve tmux once and exec it by absolute path.
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		log.Error("tmux not found on PATH; sessions will not start or attach", "PATH", os.Getenv("PATH"))
		tmuxBin = ""
	} else {
		log.Info("tmux", "path", tmuxBin)
	}

	s := &server.Server{
		Config:  cfg,
		Tmux:    tmux.Tmux{Bin: tmuxBin},
		Store:   st,
		Bus:     events.NewBus(),
		Jira:    server.KeychainJira(cfg),
		Version: version,
		Log:     log,
	}
	log.Info("starting", "version", version, "data", dataDir)
	if err := s.Reconcile(ctx); err != nil {
		log.Error("reconcile sessions", "err", err)
	}
	go s.RunBackground(ctx)
	err = s.Run(ctx)
	log.Info("stopped")
	return err
}
