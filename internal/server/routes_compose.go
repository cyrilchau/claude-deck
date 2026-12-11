package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"

	"claude-deck/internal/composer"
	"claude-deck/internal/config"
	"claude-deck/internal/isolation"
	"claude-deck/internal/jira"
	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
	"claude-deck/internal/workspace"
)

const maxUpload = 50 << 20

// launchMu serialises the state check and start of a card's tmux session.
var launchMu sync.Mutex

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("PUT /api/cards/{key}", s.handleSaveCard)
		mux.HandleFunc("POST /api/cards/{key}/knowledge", s.handleUploadKnowledge)
		mux.HandleFunc("DELETE /api/cards/{key}/knowledge/{id}", s.handleDeleteKnowledge)
		mux.HandleFunc("GET /api/cards/{key}/preview", s.handlePreview)
		mux.HandleFunc("POST /api/cards/{key}/execute", s.handleExecute)
	})
}

func cardKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := r.PathValue("key")
	if !jira.ValidKey(key) {
		writeError(w, http.StatusBadRequest, "invalid key")
		return "", false
	}
	return key, true
}

func (s *Server) publish(typ string, data any) {
	if s.Bus != nil {
		s.Bus.Publish(typ, data)
	}
}

func (s *Server) handleSaveCard(w http.ResponseWriter, r *http.Request) {
	key, ok := cardKey(w, r)
	if !ok {
		return
	}
	var body struct {
		store.CardSettings
		Isolate *bool        `json:"isolate"` // omitted means on
		Links   []store.Link `json:"links"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	cs := body.CardSettings
	cs.Isolate = body.Isolate == nil || *body.Isolate
	if !composer.ValidPermissionMode(cs.PermissionMode) {
		writeError(w, http.StatusBadRequest, "invalid permission mode "+cs.PermissionMode)
		return
	}
	if cs.AccountID != "" {
		if _, ok := s.account(cs.AccountID); !ok {
			writeError(w, http.StatusBadRequest, "unknown account "+cs.AccountID)
			return
		}
	}
	if cs.WorkspaceID != "" {
		if _, ok := s.workspace(cs.WorkspaceID); !ok {
			writeError(w, http.StatusBadRequest, "unknown workspace "+cs.WorkspaceID)
			return
		}
	}
	links := []store.Link{}
	for _, l := range body.Links {
		l.Label, l.URL = strings.TrimSpace(l.Label), strings.TrimSpace(l.URL)
		if l.URL != "" {
			links = append(links, l)
		}
	}
	ctx := r.Context()
	if err := s.Store.SaveCardSettings(ctx, key, cs); err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	if err := s.Store.ReplaceLinks(ctx, key, links); err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	card, err := s.Store.GetCard(ctx, key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	kn, err := s.Store.ListKnowledge(ctx, key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"card": card, "settings": card.Settings(), "knowledge": kn})
}

// contextDir is where a card's knowledge files are copied inside its workspace.
func contextDir(ws config.Workspace, key string) string {
	return filepath.Join(ws.Path, "tasks", key, "context")
}

func validFileName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00")
}

func (s *Server) handleUploadKnowledge(w http.ResponseWriter, r *http.Request) {
	key, ok := cardKey(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	card, err := s.Store.GetCard(ctx, key)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "card not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	ws, ok := s.workspace(card.WorkspaceID)
	if !ok {
		writeError(w, http.StatusBadRequest, "save a workspace for the card first")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "file larger than 50 MB")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid multipart form: "+err.Error())
		return
	}
	defer r.MultipartForm.RemoveAll()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing file")
		return
	}
	defer f.Close()
	if hdr.Size > maxUpload {
		writeError(w, http.StatusRequestEntityTooLarge, "file larger than 50 MB")
		return
	}
	// FileHeader.Filename is already base-named by mime/multipart; check what the client actually sent.
	_, params, _ := mime.ParseMediaType(hdr.Header.Get("Content-Disposition"))
	if !validFileName(params["filename"]) || !validFileName(hdr.Filename) {
		writeError(w, http.StatusBadRequest, "invalid file name")
		return
	}
	dir := contextDir(ws, key)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "mkdir: "+err.Error())
		return
	}
	dst := filepath.Join(dir, hdr.Filename)
	if err := copyAtomic(dst, f); err != nil {
		writeError(w, http.StatusInternalServerError, "copy: "+err.Error())
		return
	}
	k, err := s.Store.PutKnowledgeFile(ctx, key, hdr.Filename, dst)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, k)
}

func copyAtomic(dst string, src io.Reader) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, src); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

func (s *Server) handleDeleteKnowledge(w http.ResponseWriter, r *http.Request) {
	key, ok := cardKey(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	ctx := r.Context()
	k, err := s.Store.GetKnowledge(ctx, id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && k.CardKey != key) {
		writeError(w, http.StatusNotFound, "knowledge not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	// Only files this server copied (tasks/<KEY>/context/<name>) are ever removed.
	if k.Kind == "file" && filepath.Base(filepath.Dir(k.PathOrURL)) == "context" &&
		strings.Contains(k.PathOrURL, string(filepath.Separator)+filepath.Join("tasks", key, "context")+string(filepath.Separator)) {
		if err := os.Remove(k.PathOrURL); err != nil && !errors.Is(err, os.ErrNotExist) {
			writeError(w, http.StatusInternalServerError, "remove: "+err.Error())
			return
		}
	}
	if err := s.Store.DeleteKnowledge(ctx, id); err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type composed struct {
	card      *store.Card
	mode      string
	account   config.Account
	accountOK bool
	ws        config.Workspace
	wsOK      bool
	prompt    string
	branch    string
	cwd       string
	argv      []string
	command   string
	iso       *isolation.Spec // set when the card runs in worktrees
	cardDir   string
	env       map[string]string // extra session environment, written into the launch script
	secrets   map[string]string // debug credentials, kept out of the launch script
}

var errWorkspaceRemoved = errors.New("workspace removed from claude-deck")

// compose builds the prompt and launch command from the saved settings and the card mirror.
func (s *Server) compose(ctx context.Context, key, sessionID string) (*composed, error) {
	card, err := s.Store.GetCard(ctx, key)
	if err != nil {
		return nil, err
	}
	kn, err := s.Store.ListKnowledge(ctx, key)
	if err != nil {
		return nil, err
	}
	cs := card.Settings()
	c := &composed{card: card, mode: cs.PermissionMode}
	c.account, c.accountOK = s.account(cs.AccountID)
	c.ws, c.wsOK = s.workspace(cs.WorkspaceID)
	if cs.WorkspaceID != "" && !c.wsOK {
		return nil, fmt.Errorf("%w: %s, pick another workspace", errWorkspaceRemoved, cs.WorkspaceID)
	}
	if store.IsDebugKey(key) {
		return c, s.composeDebug(card, c, sessionID)
	}
	if store.IsLocalKey(key) {
		c.cwd, c.prompt = c.ws.Path, strings.TrimSpace(cs.ExtraInfo)
		name := card.Summary
		if unnamedChat(key, cs.WorkspaceID, name) {
			name = ""
		}
		c.argv = composer.ChatArgs(sessionID, name, c.prompt, cs.PermissionMode, cs.Model, cs.Effort, c.ws.Path)
		c.command = composer.DisplayCommand(c.account.ConfigDir, c.argv)
		return c, nil
	}
	c.branch = cs.Branch
	if c.branch == "" && c.wsOK {
		c.branch = workspace.Branch(c.ws.BranchTemplate, key, card.Summary)
	}
	base := cs.BaseBranch
	if base == "" {
		base = "master"
	}
	in := composer.Input{
		Key: key, URL: card.URL, BaseBranch: base, Branch: c.branch, WorkspacePath: c.ws.Path,
		Repos: cs.Repos, ExtraInfo: cs.ExtraInfo,
	}
	for _, st := range card.Subtasks {
		in.Subtasks = append(in.Subtasks, st.Key+" "+st.Summary)
	}
	c.cwd = c.ws.Path
	if cs.Isolate && len(cs.Repos) > 0 && c.wsOK && s.Config.CardsDir != "" {
		c.iso = &isolation.Spec{
			Key: key, WorkspacePath: c.ws.Path, CardsDir: s.Config.CardsDir, Branch: c.branch, Base: base, Repos: cs.Repos,
		}
		c.cardDir = isolation.CardDir(s.Config.CardsDir, key)
		c.cwd = c.cardDir
		in.CardDir = c.cardDir
	}
	for _, k := range kn {
		switch k.Kind {
		case "file":
			in.Files = append(in.Files, filepath.Base(k.PathOrURL))
		case "link":
			in.Links = append(in.Links, composer.Link{Label: k.Label, URL: k.PathOrURL})
		}
	}
	c.prompt = composer.Prompt(in)
	skill := ""
	if c.accountOK && s.Config.UseSavvyFlow(c.account) {
		skill = composer.SavvyFlow
	}
	c.argv = composer.LaunchArgs(composer.Launch{
		SessionID: sessionID, Key: key, Summary: card.Summary, WorkspacePath: c.ws.Path, Prompt: c.prompt,
		PermissionMode: cs.PermissionMode, Skill: skill,
	})
	c.command = composer.DisplayCommand(c.account.ConfigDir, c.argv)
	return c, nil
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	key, ok := cardKey(w, r)
	if !ok {
		return
	}
	c, err := s.compose(r.Context(), key, "<session-id>")
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "card not found")
		return
	}
	if errors.Is(err, errWorkspaceRemoved) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"prompt": c.prompt, "command": c.command, "branch": c.branch, "cwd": c.cwd, "cardDir": c.cardDir,
	})
}

// launch (re)starts the card's tmux session running argv; restart kills a live one first. The caller holds launchMu.
func (s *Server) launch(ctx context.Context, key, scriptID string, acct config.Account, cwd string, argv []string, restart bool,
	extraEnv, secrets map[string]string) (string, int, error) {
	// Checked before a restart kills anything, so a denied launch leaves the running session alone.
	if err := s.Tmux.EnsureServer(ctx); err != nil {
		return "", http.StatusServiceUnavailable, err
	}
	if err := s.Tmux.ScrubEnv(ctx); err != nil {
		s.Log.Warn("tmux: scrub environment", "err", err)
	}
	if err := s.Tmux.Probe(ctx, cwd); errors.Is(err, tmux.ErrNoAccess) {
		return "", http.StatusConflict, fmt.Errorf("the tmux host cannot read %s: allow Claude Deck Tmux in System Settings › Privacy & Security › Files and Folders", cwd)
	} else if err != nil {
		return "", http.StatusInternalServerError, err
	}
	name := tmux.SessionName(key)
	st, err := s.Tmux.State(ctx, name)
	if err != nil {
		return "", http.StatusInternalServerError, err
	}
	if st == tmux.Alive && !restart {
		return "", http.StatusConflict, errors.New("a session is already running for " + key)
	}
	switch st {
	case tmux.Alive, tmux.Dead:
		if err := s.Tmux.Kill(ctx, name); err != nil {
			return "", http.StatusInternalServerError, err
		}
	}
	if err := s.Store.CloseCardSessions(ctx, key); err != nil {
		return "", http.StatusInternalServerError, err
	}
	// xterm.js sends one wheel report per notch, so fullscreen claude would scroll one line per notch.
	env := map[string]string{"CLAUDE_DECK_CARD": key, "CLAUDE_CODE_SCROLL_SPEED": "3"}
	// ~/.claude runs without CLAUDE_CONFIG_DIR: setting it moves .claude.json and asks for a new login.
	if acct.ConfigDir != "" {
		env["CLAUDE_CONFIG_DIR"] = acct.ConfigDir
	}
	maps.Copy(env, extraEnv)
	script, err := tmux.WriteScriptSecrets(s.Config.DataDir, key, scriptID, env, secrets, cwd, argv)
	if err != nil {
		return "", http.StatusInternalServerError, err
	}
	if err := s.Tmux.Start(ctx, name, cwd, script); err != nil {
		// The script never ran, so it did not delete its secrets file.
		os.Remove(strings.TrimSuffix(script, ".sh") + ".env")
		return "", http.StatusInternalServerError, err
	}
	return name, 0, nil
}

func (s *Server) handleExecute(w http.ResponseWriter, r *http.Request) {
	key, ok := cardKey(w, r)
	if !ok {
		return
	}
	var body struct {
		Restart bool `json:"restart"` // stop a running session first instead of answering 409
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	id, status, err := s.execute(r.Context(), key, body.Restart)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	jiraErr := s.startWork(r.Context(), key)
	sess, err := s.Store.GetSession(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	s.publish("session", sess)
	writeJSON(w, http.StatusOK, struct {
		*store.Session
		JiraError string `json:"jiraError,omitempty"`
	}{sess, jiraErr})
}

// startWork moves a Todo ticket to Developing once its session runs; a failure is returned for the UI, not fatal.
func (s *Server) startWork(ctx context.Context, key string) string {
	if store.IsLocalKey(key) {
		return ""
	}
	card, err := s.Store.GetCard(ctx, key)
	if err != nil || columnOf(card.Status, card.StatusCategory) != colTodo {
		return ""
	}
	if err := s.moveCard(ctx, key, "Developing"); err != nil {
		s.Log.Warn("move to developing", "key", key, "err", jiraReason(err))
		return jiraReason(err)
	}
	return ""
}

// execute composes and launches a new session for the card and records it; restart replaces a running one.
func (s *Server) execute(ctx context.Context, key string, restart bool) (string, int, error) {
	id := uuid.NewString()
	c, err := s.compose(ctx, key, id)
	if errors.Is(err, store.ErrNotFound) {
		return "", http.StatusNotFound, errors.New("card not found")
	}
	if errors.Is(err, errWorkspaceRemoved) {
		return "", http.StatusBadRequest, err
	}
	if errors.Is(err, errDebugSetup) {
		return "", http.StatusConflict, err
	}
	if err != nil {
		return "", http.StatusInternalServerError, err
	}
	if !c.accountOK {
		return "", http.StatusBadRequest, errors.New("unknown account")
	}
	if !c.wsOK {
		return "", http.StatusBadRequest, errors.New("save a workspace for the card first")
	}
	launchMu.Lock()
	defer launchMu.Unlock()
	if c.iso != nil {
		if status, err := s.prepareCard(ctx, key, *c.iso); err != nil {
			return "", status, err
		}
	}
	name, status, err := s.launch(ctx, key, id, c.account, c.cwd, c.argv, restart, c.env, c.secrets)
	if err != nil {
		return "", status, err
	}
	sess := store.Session{
		ID: id, CardKey: key, TmuxName: name, AccountID: c.account.ID, WorkspaceID: c.ws.ID, Cwd: c.cwd, Status: "starting",
		PermissionMode: c.mode,
	}
	if err := s.Store.InsertSession(ctx, sess); err != nil {
		return "", http.StatusInternalServerError, errors.New("store: " + err.Error())
	}
	if err := s.Store.InsertPrompt(ctx, key, id, c.prompt, c.command); err != nil {
		s.Log.Error("insert prompt", "key", key, "err", err)
	}
	s.watchStart(id, name)
	return id, 0, nil
}

// respondSession publishes the session's current row as an SSE event and returns it.
func (s *Server) respondSession(w http.ResponseWriter, r *http.Request, id string) {
	sess, err := s.Store.GetSession(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	s.publish("session", sess)
	writeJSON(w, http.StatusOK, sess)
}
