package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"claude-deck/internal/composer"
	"claude-deck/internal/config"
	"claude-deck/internal/debug"
	"claude-deck/internal/jira"
	"claude-deck/internal/store"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/debugs", s.handleCreateDebug)
		mux.HandleFunc("GET /api/debugs/{key}/report", s.handleDebugReport)
		mux.HandleFunc("GET /api/debug/patterns", s.handleListPatterns)
		mux.HandleFunc("GET /api/debug/patterns/{cluster}/{slug}", s.handleGetPattern)
		mux.HandleFunc("PUT /api/debug/patterns/{cluster}/{slug}", s.handlePutPattern)
		mux.HandleFunc("DELETE /api/debug/patterns/{cluster}/{slug}", s.handleDeletePattern)
	})
}

// errDebugSetup marks a debug launch that cannot run until the user fixes config or debug.env.
var errDebugSetup = errors.New("debug setup")

// debugProfile reads debug.env and returns the stripped credentials of the cluster/env profile.
func (s *Server) debugProfile(cluster, env string) (map[string]string, error) {
	vars, err := debug.ReadEnvFile(s.Config.Debug.EnvFile)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errDebugSetup, err)
	}
	secrets, err := debug.Profile(vars, cluster, env)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errDebugSetup, err)
	}
	if len(secrets) == 0 {
		return nil, fmt.Errorf("%w: %s has no %s* variables", errDebugSetup, s.Config.Debug.EnvFile, debug.ProfilePrefix(cluster, env))
	}
	return secrets, nil
}

func (s *Server) debugService(card *store.Card) (config.DebugService, error) {
	svc, ok := s.Config.FindDebugService(card.DebugService)
	if !ok {
		return svc, fmt.Errorf("%w: debug service %q is not in config.json", errDebugSetup, card.DebugService)
	}
	return svc, nil
}

// composeDebug fills c for a debug card: prompt, argv with the debug dir, session env and credentials.
func (s *Server) composeDebug(card *store.Card, c *composed, sessionID string) error {
	svc, err := s.debugService(card)
	if err != nil {
		return err
	}
	secrets, err := s.debugProfile(svc.Cluster, card.DebugEnv)
	if err != nil {
		return err
	}
	cs := card.Settings()
	c.cwd = c.ws.Path
	c.prompt = debug.Prompt(debug.Input{
		Service: svc.ID, Cluster: svc.Cluster, Env: card.DebugEnv, Description: cs.ExtraInfo, Vars: debug.Names(secrets),
	})
	message := c.prompt
	if skill := strings.TrimSpace(s.Config.Debug.Skill); skill != "" {
		message = skill + " " + c.prompt
	}
	c.argv = composer.DebugArgs(sessionID, card.Summary, message, cs.PermissionMode, cs.Model, cs.Effort, c.ws.Path,
		debug.Dir(s.Config.DataDir))
	c.command = composer.DisplayCommand(c.account.ConfigDir, c.argv)
	c.env = debug.SessionEnv(s.Config.DataDir, card.Key, svc.ID, svc.Cluster, card.DebugEnv)
	c.secrets = secrets
	return s.ensureDebugDirs()
}

type debugLaunch struct {
	argv         []string
	env, secrets map[string]string
}

// debugResume rebuilds a debug session's argv and credentials for claude --resume.
func (s *Server) debugResume(ctx context.Context, sess *store.Session, conversation, wsPath, mode, model, effort string) (*debugLaunch, error) {
	card, err := s.Store.GetCard(ctx, sess.CardKey)
	if err != nil {
		return nil, err
	}
	svc, err := s.debugService(card)
	if err != nil {
		return nil, err
	}
	secrets, err := s.debugProfile(svc.Cluster, card.DebugEnv)
	if err != nil {
		return nil, err
	}
	if err := s.ensureDebugDirs(); err != nil {
		return nil, err
	}
	return &debugLaunch{
		argv:    composer.DebugResumeArgs(conversation, card.Summary, wsPath, mode, model, effort, debug.Dir(s.Config.DataDir)),
		env:     debug.SessionEnv(s.Config.DataDir, card.Key, svc.ID, svc.Cluster, card.DebugEnv),
		secrets: secrets,
	}, nil
}

func (s *Server) ensureDebugDirs() error {
	for _, d := range []string{debug.PatternsDir(s.Config.DataDir), debug.ReportsDir(s.Config.DataDir)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	return nil
}

const maxDebugName = 120

// debugName is the card title: service, env and the first line of the description (or the ticket).
func debugName(service, env, ticket, description string) string {
	head := ticket
	if line, _, _ := strings.Cut(strings.TrimSpace(description), "\n"); line != "" {
		if head != "" {
			head += " "
		}
		head += strings.TrimSpace(line)
	}
	name := service + " " + env
	if head != "" {
		name += ": " + head
	}
	for len(name) > maxDebugName {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

func (s *Server) handleCreateDebug(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Service        string `json:"service"`
		Env            string `json:"env"`
		AccountID      string `json:"accountId"`
		WorkspaceID    string `json:"workspaceId"`
		Description    string `json:"description"`
		Ticket         string `json:"ticket"`
		PermissionMode string `json:"permissionMode"`
		Model          string `json:"model"`
		Effort         string `json:"effort"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	svc, ok := s.Config.FindDebugService(body.Service)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown debug service "+body.Service)
		return
	}
	if !debug.ValidEnv(body.Env) {
		writeError(w, http.StatusBadRequest, "env must be test or prod")
		return
	}
	if body.WorkspaceID == "" {
		body.WorkspaceID = svc.Workspace
	}
	ws, ok := s.workspace(body.WorkspaceID)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown workspace "+body.WorkspaceID)
		return
	}
	if body.AccountID == "" {
		body.AccountID = s.Config.DefaultAccount
	}
	acct, ok := s.account(body.AccountID)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown account "+body.AccountID)
		return
	}
	if !composer.ValidPermissionMode(body.PermissionMode) || !composer.ValidModel(body.Model) || !composer.ValidEffort(body.Effort) {
		writeError(w, http.StatusBadRequest, "invalid permission mode, model or effort")
		return
	}
	description := strings.TrimSpace(body.Description)
	if description == "" {
		writeError(w, http.StatusBadRequest, "describe the bug")
		return
	}
	ticket := strings.TrimSpace(body.Ticket)
	if ticket != "" {
		if !jira.ValidKey(ticket) || store.IsLocalKey(ticket) {
			writeError(w, http.StatusBadRequest, "invalid ticket key")
			return
		}
		if base := s.Config.Jira.BaseURL; base != "" {
			description = "Ticket: " + base + "/browse/" + ticket + "\n" + description
		} else {
			description = "Ticket: " + ticket + "\n" + description
		}
	}
	// Checked before a card exists, so a missing profile leaves nothing behind.
	if _, err := s.debugProfile(svc.Cluster, body.Env); err != nil {
		writeError(w, http.StatusConflict, strings.TrimPrefix(err.Error(), errDebugSetup.Error()+": "))
		return
	}
	ctx := r.Context()
	card, err := s.Store.CreateDebugCard(ctx, func(int) string { return debugName(svc.ID, body.Env, ticket, body.Description) },
		store.CardSettings{AccountID: acct.ID, WorkspaceID: ws.ID, ExtraInfo: description,
			PermissionMode: body.PermissionMode, Model: body.Model, Effort: body.Effort}, svc.ID, body.Env)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	id, status, err := s.execute(ctx, card.Key, false)
	if err != nil {
		if derr := s.Store.DeleteLocalCard(ctx, card.Key); derr != nil {
			s.Log.Error("drop debug card", "key", card.Key, "err", derr)
		}
		writeError(w, status, strings.TrimPrefix(err.Error(), errDebugSetup.Error()+": "))
		return
	}
	sess, err := s.Store.GetSession(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	s.publish("session", sess)
	writeJSON(w, http.StatusOK, map[string]any{"card": card, "session": sess})
}

// debugConfigView is the debug part of GET /api/config: services, and each profile's variable names (never values).
type debugConfigView struct {
	Services []config.DebugService `json:"services"`
	Envs     []string              `json:"envs"`
	EnvFile  string                `json:"envFile"`
	// Profiles maps "<cluster>/<env>" to its variable names after the prefix is stripped.
	Profiles map[string][]string `json:"profiles"`
	Error    string              `json:"error,omitempty"`
}

func (s *Server) debugView() debugConfigView {
	v := debugConfigView{Services: s.Config.Debug.Services, Envs: debug.Envs, EnvFile: s.Config.Debug.EnvFile, Profiles: map[string][]string{}}
	if v.Services == nil {
		v.Services = []config.DebugService{}
	}
	if len(v.Services) == 0 {
		return v
	}
	vars, err := debug.ReadEnvFile(s.Config.Debug.EnvFile)
	if err != nil {
		v.Error = err.Error()
		return v
	}
	for _, c := range s.Config.DebugClusters() {
		for _, e := range debug.Envs {
			p, err := debug.Profile(vars, c, e)
			if err != nil {
				v.Error = err.Error()
				continue
			}
			v.Profiles[c+"/"+e] = debug.Names(p)
		}
	}
	return v
}

func (s *Server) handleDebugReport(w http.ResponseWriter, r *http.Request) {
	key, ok := cardKey(w, r)
	if !ok {
		return
	}
	if !store.IsDebugKey(key) {
		writeError(w, http.StatusBadRequest, key+" is not a debug session")
		return
	}
	path := debug.ReportFile(s.Config.DataDir, key)
	resp := map[string]any{"key": key, "path": path, "exists": false, "markdown": ""}
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp["exists"], resp["markdown"], resp["modifiedAt"] = true, string(b), fi.ModTime().UTC().Format(time.RFC3339)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListPatterns(w http.ResponseWriter, r *http.Request) {
	clusters := s.Config.DebugClusters()
	ps, err := debug.ListPatterns(s.Config.DataDir, clusters)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if clusters == nil {
		clusters = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"patterns": ps, "clusters": clusters})
}

// patternPath validates the path's cluster (a configured one) and slug.
func (s *Server) patternPath(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	cluster, slug := r.PathValue("cluster"), r.PathValue("slug")
	if !slices.Contains(s.Config.DebugClusters(), cluster) {
		writeError(w, http.StatusBadRequest, "unknown cluster "+cluster)
		return "", "", false
	}
	if !debug.ValidSlug(slug) {
		writeError(w, http.StatusBadRequest, "invalid slug")
		return "", "", false
	}
	return cluster, slug, true
}

func (s *Server) handleGetPattern(w http.ResponseWriter, r *http.Request) {
	cluster, slug, ok := s.patternPath(w, r)
	if !ok {
		return
	}
	b, err := os.ReadFile(debug.PatternFile(s.Config.DataDir, cluster, slug))
	if errors.Is(err, fs.ErrNotExist) {
		writeError(w, http.StatusNotFound, "pattern not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	p := debug.ParseFrontmatter(string(b))
	p.Cluster, p.Slug = cluster, slug
	writeJSON(w, http.StatusOK, map[string]any{"pattern": p, "markdown": string(b)})
}

func (s *Server) handlePutPattern(w http.ResponseWriter, r *http.Request) {
	cluster, slug, ok := s.patternPath(w, r)
	if !ok {
		return
	}
	var body struct {
		Markdown string `json:"markdown"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, debug.MaxPattern+4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if strings.TrimSpace(body.Markdown) == "" || len(body.Markdown) > debug.MaxPattern {
		writeError(w, http.StatusBadRequest, "markdown is required, at most 256 KB")
		return
	}
	if err := debug.WritePattern(s.Config.DataDir, s.Config.DebugClusters(), cluster, slug, body.Markdown); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	p := debug.ParseFrontmatter(body.Markdown)
	p.Cluster, p.Slug = cluster, slug
	writeJSON(w, http.StatusOK, map[string]any{"pattern": p, "markdown": body.Markdown})
}

func (s *Server) handleDeletePattern(w http.ResponseWriter, r *http.Request) {
	cluster, slug, ok := s.patternPath(w, r)
	if !ok {
		return
	}
	err := debug.DeletePattern(s.Config.DataDir, s.Config.DebugClusters(), cluster, slug)
	if errors.Is(err, fs.ErrNotExist) {
		writeError(w, http.StatusNotFound, "pattern not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
