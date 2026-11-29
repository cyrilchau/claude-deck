package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"claude-deck/internal/config"
	"claude-deck/internal/events"
	"claude-deck/internal/server"
	"claude-deck/internal/store"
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
	default:
		fmt.Fprintf(os.Stderr, "usage: claude-deck [serve|version]\n")
		os.Exit(2)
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

	s := &server.Server{
		Config:  cfg,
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
	err = s.Run(ctx)
	log.Info("stopped")
	return err
}
