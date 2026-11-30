package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// openRunner runs `open`; tests swap it to capture the argv.
var openRunner = func(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// appRoots are searched for Visual Studio Code.app; itermApp marks iTerm as installed. Vars for tests.
var (
	appRoots = func() []string {
		roots := []string{"/Applications"}
		if home, err := os.UserHomeDir(); err == nil {
			roots = append(roots, filepath.Join(home, "Applications"))
		}
		return roots
	}
	itermApp = "/Applications/iTerm.app"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/workspaces/{id}/open", s.handleOpenWorkspace)
		mux.HandleFunc("POST /api/cards/{key}/open", s.handleOpenCard)
	})
}

type openBody struct {
	App  string `json:"app"`
	Repo string `json:"repo"`
}

func decodeOpen(w http.ResponseWriter, r *http.Request) (openBody, bool) {
	var b openBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&b); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return b, false
	}
	if b.App != "vscode" && b.App != "terminal" {
		writeError(w, http.StatusBadRequest, "app must be vscode or terminal")
		return b, false
	}
	return b, true
}

func (s *Server) handleOpenWorkspace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !workspaceIDRe.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid workspace id")
		return
	}
	b, ok := decodeOpen(w, r)
	if !ok {
		return
	}
	ws, ok := s.workspace(id)
	if !ok {
		writeError(w, http.StatusNotFound, "unknown workspace "+id)
		return
	}
	s.openIn(r.Context(), w, b.App, ws.Path)
}

func (s *Server) handleOpenCard(w http.ResponseWriter, r *http.Request) {
	card, ok := s.loadCard(w, r)
	if !ok {
		return
	}
	b, ok := decodeOpen(w, r)
	if !ok {
		return
	}
	cardDir := s.cardDirOf(card)
	ws, wsOK := s.workspace(card.Settings().WorkspaceID)
	dir := cardDir
	if b.Repo != "" {
		if !wsOK {
			writeError(w, http.StatusBadRequest, "save a workspace for the card first")
			return
		}
		p, found, err := cardRepoDir(r.Context(), ws, cardDir, b.Repo)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !found {
			writeError(w, http.StatusNotFound, "repo "+b.Repo+" is not in workspace "+ws.ID)
			return
		}
		dir = p
	} else if dir == "" {
		if !wsOK {
			writeError(w, http.StatusBadRequest, "save a workspace for the card first")
			return
		}
		dir = ws.Path
	}
	s.openIn(r.Context(), w, b.App, dir)
}

// openIn opens dir in VS Code or a terminal app; dir always comes from server state.
func (s *Server) openIn(ctx context.Context, w http.ResponseWriter, app, dir string) {
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		writeError(w, http.StatusNotFound, "directory not found: "+dir)
		return
	}
	var args []string
	switch app {
	case "vscode":
		code := findVSCode()
		if code == "" {
			writeError(w, http.StatusNotFound, "VS Code is not installed")
			return
		}
		args = []string{"-a", code, dir}
	default:
		term := "Terminal"
		if fi, err := os.Stat(itermApp); err == nil && fi.IsDir() {
			term = "iTerm"
		}
		args = []string{"-a", term, dir}
	}
	if out, err := openRunner(ctx, "open", args...); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("open: %v: %s", err, strings.TrimSpace(string(out))))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": dir})
}

func findVSCode() string {
	for _, root := range appRoots() {
		p := filepath.Join(root, "Visual Studio Code.app")
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return p
		}
	}
	return ""
}
