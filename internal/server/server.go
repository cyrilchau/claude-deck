package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"claude-deck/internal/config"
	"claude-deck/internal/events"
	"claude-deck/internal/jira"
	"claude-deck/internal/keychain"
	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
)

//go:embed all:dist
var distFS embed.FS

// JiraFactory builds a client with fresh Keychain credentials; it returns keychain.ErrNotFound when no token is stored.
type JiraFactory func(ctx context.Context) (*jira.Client, error)

type Server struct {
	Config  *config.Config
	Store   *store.Store
	Bus     *events.Bus
	Jira    JiraFactory
	Tmux    tmux.Tmux
	Version string
	Log     *slog.Logger
	// Notify overrides the macOS notifier used by /hook (tests).
	Notify func(msg, title string)
	// Shutdown cancels the serve context; nil disables POST /api/shutdown.
	Shutdown func()
	// Claude overrides the claude binary for headless calls (tests); empty looks it up on PATH.
	Claude string

	autoMu      sync.Mutex
	autoChecked map[string]time.Time // last Done lookup per card, for auto-cleanup
	bg          sync.WaitGroup       // post-launch watchers (tests wait on it)
}

type registrar func(s *Server, mux *http.ServeMux)

var registrars []registrar

// register is called from init() in routes_<area>.go files.
func register(r registrar) { registrars = append(registrars, r) }

// errNoJiraURL means config.json has no jira.baseUrl yet; checked before the Keychain is read.
var errNoJiraURL = errors.New("jira.baseUrl is not set in config.json")

func KeychainJira(cfg *config.Config) JiraFactory {
	return func(ctx context.Context) (*jira.Client, error) {
		if cfg.Jira.BaseURL == "" {
			return nil, errNoJiraURL
		}
		email, err := keychain.Account(ctx, cfg.Jira.KeychainService)
		if err != nil {
			return nil, err
		}
		token, err := keychain.Token(ctx, cfg.Jira.KeychainService)
		if err != nil {
			return nil, err
		}
		return jira.New(cfg.Jira.BaseURL, email, token), nil
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, r := range registrars {
		r(s, mux)
	}
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	mux.Handle("GET /", spaHandler())
	return guard(s.Config.Port, mux)
}

// guard enforces the Host allow-list (DNS rebinding) and the X-Deck header on non-GET requests (CSRF).
func guard(port int, next http.Handler) http.Handler {
	allowed := map[string]bool{
		fmt.Sprintf("localhost:%d", port): true,
		fmt.Sprintf("127.0.0.1:%d", port): true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			writeError(w, http.StatusForbidden, "forbidden host")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-Deck") == "" {
			writeError(w, http.StatusForbidden, "missing X-Deck header")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func spaHandler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}
	files := http.FileServerFS(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" && p != ".gitkeep" {
			if st, err := fs.Stat(sub, p); err == nil && !st.IsDir() {
				files.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "UI not built: run make build", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(index)
	})
}

// Run serves until ctx is cancelled, then shuts down gracefully.
func (s *Server) Run(ctx context.Context) error {
	addr := fmt.Sprintf("127.0.0.1:%d", s.Config.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	s.Log.Info("listening", "url", fmt.Sprintf("http://localhost:%d", s.Config.Port))
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}

// Background loop timing; vars so tests can shorten them.
var (
	reconcileEvery = 30 * time.Second
	cleanupFirst   = time.Minute
	cleanupEvery   = 6 * time.Hour
)

// RunBackground reconciles sessions with tmux and auto-cleans Done cards until ctx is cancelled.
func (s *Server) RunBackground(ctx context.Context) {
	reconcile := time.NewTicker(reconcileEvery)
	defer reconcile.Stop()
	cleanup := time.NewTimer(cleanupFirst)
	defer cleanup.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-reconcile.C:
			if err := s.Reconcile(ctx); err != nil && ctx.Err() == nil {
				s.Log.Error("reconcile sessions", "err", err)
			}
		case <-cleanup.C:
			s.AutoCleanup(ctx)
			cleanup.Reset(cleanupEvery)
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
