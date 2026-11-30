package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"claude-deck/internal/config"
	"claude-deck/internal/workspace"
)

const (
	defaultBranchTemplate = "feature/<KEY>-<slug>"
	maxSuggestions        = 20
)

// suggestRoot is scanned for workspace suggestions besides the parents of configured workspaces; var for tests.
var suggestRoot = "~/Documents/GHN-projects/workspace"

var workspaceIDRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/workspaces/preview", s.handlePreviewWorkspace)
		mux.HandleFunc("GET /api/workspaces/suggestions", s.handleWorkspaceSuggestions)
		mux.HandleFunc("POST /api/workspaces", s.handleAddWorkspace)
		mux.HandleFunc("PATCH /api/workspaces/{id}", s.handlePatchWorkspace)
		mux.HandleFunc("DELETE /api/workspaces/{id}", s.handleDeleteWorkspace)
	})
}

// workspacePath expands ~ and requires an absolute path.
func workspacePath(p string) (string, error) {
	p = config.ExpandHome(strings.TrimSpace(p))
	if p == "" {
		return "", errors.New("path is required")
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("path must be absolute")
	}
	return filepath.Clean(p), nil
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// suggestID derives an id from the dir name: lower-case, `-workspace` dropped, [a-z0-9-] only, made unique.
func suggestID(path string, taken func(string) bool) string {
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(path)), "-workspace")
	id := workspace.Slug(base)
	if id == "" {
		id = "workspace"
	}
	if !taken(id) {
		return id
	}
	for n := 2; ; n++ {
		if c := fmt.Sprintf("%s-%d", id, n); !taken(c) {
			return c
		}
	}
}

func idTaken(wss []config.Workspace) func(string) bool {
	return func(id string) bool {
		for _, ws := range wss {
			if ws.ID == id {
				return true
			}
		}
		return false
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return false
	}
	return true
}

func (s *Server) handlePreviewWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	path, err := workspacePath(body.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	out := map[string]any{
		"path": path, "exists": false, "isDir": false,
		"suggestedId": suggestID(path, idTaken(s.Config.WorkspaceList())), "repos": []workspace.Repo{},
	}
	st, err := os.Stat(path)
	if err == nil {
		out["exists"], out["isDir"] = true, st.IsDir()
		if st.IsDir() {
			repos, err := workspace.Discover(r.Context(), path)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			out["repos"] = repos
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type workspaceSuggestion struct {
	Path        string `json:"path"`
	SuggestedID string `json:"suggestedId"`
	RepoCount   int    `json:"repoCount"`
}

func (s *Server) handleWorkspaceSuggestions(w http.ResponseWriter, r *http.Request) {
	wss := s.Config.WorkspaceList()
	configured := map[string]bool{}
	parents := map[string]bool{}
	for _, ws := range wss {
		configured[realPath(ws.Path)] = true
		parents[filepath.Dir(ws.Path)] = true
	}
	parents[config.ExpandHome(suggestRoot)] = true
	dirs := make([]string, 0, len(parents))
	for p := range parents {
		dirs = append(dirs, p)
	}
	sort.Strings(dirs)
	seen := map[string]bool{}
	out := []workspaceSuggestion{}
	for _, parent := range dirs {
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if len(out) >= maxSuggestions {
				break
			}
			full := filepath.Join(parent, e.Name())
			real := realPath(full)
			if strings.HasPrefix(e.Name(), ".") || configured[real] || seen[real] {
				continue
			}
			if st, err := os.Stat(full); err != nil || !st.IsDir() {
				continue
			}
			seen[real] = true
			n, err := workspace.Count(r.Context(), full)
			if err != nil || n == 0 {
				continue
			}
			out = append(out, workspaceSuggestion{Path: full, SuggestedID: suggestID(full, idTaken(wss)), RepoCount: n})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": out})
}

func validTemplate(t string) error {
	if !strings.Contains(t, "<KEY>") {
		return errors.New("branch template must contain <KEY>")
	}
	return nil
}

// httpError carries a status out of a config update callback.
type httpError struct {
	status int
	msg    string
}

func (e *httpError) Error() string { return e.msg }

func writeUpdateError(w http.ResponseWriter, err error) {
	var he *httpError
	if errors.As(err, &he) {
		writeError(w, he.status, he.msg)
		return
	}
	writeError(w, http.StatusInternalServerError, "save config: "+err.Error())
}

func (s *Server) configChanged(path string) {
	if path != "" {
		workspace.Forget(path)
	}
	s.publish("config", map[string]string{})
}

func (s *Server) handleAddWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path           string `json:"path"`
		ID             string `json:"id"`
		BranchTemplate string `json:"branchTemplate"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	path, err := workspacePath(body.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		writeError(w, http.StatusBadRequest, path+" is not an existing directory")
		return
	}
	id := strings.TrimSpace(body.ID)
	if id != "" && !workspaceIDRe.MatchString(id) {
		writeError(w, http.StatusBadRequest, "id may only contain a-z, 0-9 and single dashes")
		return
	}
	tmpl := strings.TrimSpace(body.BranchTemplate)
	if tmpl == "" {
		tmpl = defaultBranchTemplate
	}
	if err := validTemplate(tmpl); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	real := realPath(path)
	var added config.Workspace
	err = s.Config.UpdateWorkspaces(func(wss []config.Workspace) ([]config.Workspace, error) {
		for _, ws := range wss {
			if realPath(ws.Path) == real {
				return nil, &httpError{http.StatusConflict, "already configured as workspace " + ws.ID}
			}
		}
		wsID := id
		if wsID == "" {
			wsID = suggestID(path, idTaken(wss))
		} else if idTaken(wss)(wsID) {
			return nil, &httpError{http.StatusConflict, "workspace id " + wsID + " is taken"}
		}
		added = config.Workspace{ID: wsID, Path: path, BranchTemplate: tmpl}
		return append(wss, added), nil
	})
	if err != nil {
		writeUpdateError(w, err)
		return
	}
	s.configChanged(path)
	v := viewWorkspace(r.Context(), added)
	out := map[string]any{"workspace": v}
	if len(v.Repos) == 0 {
		out["warning"] = "No git repos found"
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handlePatchWorkspace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		BranchTemplate string `json:"branchTemplate"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	tmpl := strings.TrimSpace(body.BranchTemplate)
	if err := validTemplate(tmpl); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var updated config.Workspace
	err := s.Config.UpdateWorkspaces(func(wss []config.Workspace) ([]config.Workspace, error) {
		for i := range wss {
			if wss[i].ID == id {
				wss[i].BranchTemplate = tmpl
				updated = wss[i]
				return wss, nil
			}
		}
		return nil, &httpError{http.StatusNotFound, "unknown workspace " + id}
	})
	if err != nil {
		writeUpdateError(w, err)
		return
	}
	s.configChanged("")
	writeJSON(w, http.StatusOK, map[string]any{"workspace": viewWorkspace(r.Context(), updated)})
}

func (s *Server) handleDeleteWorkspace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	open, err := s.Store.OpenSessions(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	live := 0
	for _, sess := range open {
		if sess.WorkspaceID == id {
			live++
		}
	}
	if live > 0 {
		writeError(w, http.StatusConflict, fmt.Sprintf("%d live session(s) use workspace %s; stop them first", live, id))
		return
	}
	var removed string
	err = s.Config.UpdateWorkspaces(func(wss []config.Workspace) ([]config.Workspace, error) {
		for i, ws := range wss {
			if ws.ID == id {
				removed = ws.Path
				return append(wss[:i], wss[i+1:]...), nil
			}
		}
		return nil, &httpError{http.StatusNotFound, "unknown workspace " + id}
	})
	if err != nil {
		writeUpdateError(w, err)
		return
	}
	s.configChanged(removed)
	w.WriteHeader(http.StatusNoContent)
}
