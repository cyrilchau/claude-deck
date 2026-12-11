package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"claude-deck/internal/composer"
	"claude-deck/internal/store"
	"claude-deck/internal/tmux"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/chats", s.handleCreateChat)
		mux.HandleFunc("PATCH /api/chats/{key}", s.handleRenameChat)
		mux.HandleFunc("DELETE /api/chats/{key}", s.handleDeleteChat)
	})
}

const maxChatName = 255

func validChatName(name string) bool {
	return name != "" && len(name) <= maxChatName && !strings.ContainsAny(name, "\r\n\x00")
}

// defaultChatName stands in for a chat created without a name until Claude Code titles the conversation.
func defaultChatName(workspaceID string, n int) string {
	return fmt.Sprintf("%s chat %d", workspaceID, n)
}

// unnamedChat reports whether a chat card still carries its stand-in name.
func unnamedChat(key, workspaceID, summary string) bool {
	num, ok := strings.CutPrefix(key, "CHAT-")
	n, err := strconv.Atoi(num)
	return ok && err == nil && summary == defaultChatName(workspaceID, n)
}

func (s *Server) handleCreateChat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkspaceID    string `json:"workspaceId"`
		AccountID      string `json:"accountId"`
		Name           string `json:"name"`
		Message        string `json:"message"`
		PermissionMode string `json:"permissionMode"`
		Model          string `json:"model"`
		Effort         string `json:"effort"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	ws, ok := s.workspace(body.WorkspaceID)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown workspace "+body.WorkspaceID)
		return
	}
	if body.AccountID == "" {
		body.AccountID = s.Config.DefaultAccount
	}
	if _, ok := s.account(body.AccountID); !ok {
		writeError(w, http.StatusBadRequest, "unknown account "+body.AccountID)
		return
	}
	if !composer.ValidPermissionMode(body.PermissionMode) {
		writeError(w, http.StatusBadRequest, "invalid permission mode "+body.PermissionMode)
		return
	}
	if !composer.ValidModel(body.Model) {
		writeError(w, http.StatusBadRequest, "invalid model "+body.Model)
		return
	}
	if !composer.ValidEffort(body.Effort) {
		writeError(w, http.StatusBadRequest, "invalid effort "+body.Effort)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name != "" && !validChatName(name) {
		writeError(w, http.StatusBadRequest, "name must be one line, at most 255 characters")
		return
	}
	ctx := r.Context()
	card, err := s.Store.CreateChatCard(ctx, func(n int) string {
		if name != "" {
			return name
		}
		return defaultChatName(ws.ID, n)
	}, store.CardSettings{AccountID: body.AccountID, WorkspaceID: ws.ID, ExtraInfo: strings.TrimSpace(body.Message),
		PermissionMode: body.PermissionMode, Model: body.Model, Effort: body.Effort})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	id, status, err := s.execute(ctx, card.Key, false)
	if err != nil {
		if derr := s.Store.DeleteLocalCard(ctx, card.Key); derr != nil {
			s.Log.Error("drop chat card", "key", card.Key, "err", derr)
		}
		writeError(w, status, err.Error())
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

// chatKey validates the path key and requires an existing local card.
func (s *Server) chatKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key, ok := cardKey(w, r)
	if !ok {
		return "", false
	}
	if !store.IsLocalKey(key) {
		writeError(w, http.StatusBadRequest, key+" is not a chat")
		return "", false
	}
	return key, true
}

func (s *Server) handleRenameChat(w http.ResponseWriter, r *http.Request) {
	key, ok := s.chatKey(w, r)
	if !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	name := strings.TrimSpace(body.Name)
	if !validChatName(name) {
		writeError(w, http.StatusBadRequest, "name is required, one line, at most 255 characters")
		return
	}
	ctx := r.Context()
	if err := s.Store.RenameCard(ctx, key, name); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "chat not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	card, err := s.Store.GetCard(ctx, key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store: "+err.Error())
		return
	}
	s.publish("card", map[string]string{"key": key})
	writeJSON(w, http.StatusOK, map[string]any{"card": card})
}

func (s *Server) handleDeleteChat(w http.ResponseWriter, r *http.Request) {
	key, ok := s.chatKey(w, r)
	if !ok {
		return
	}
	status, err := s.deleteChat(r.Context(), key)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	s.publish("card", map[string]string{"key": key})
	w.WriteHeader(http.StatusNoContent)
}

// deleteChat stops the chat's claude if it still runs; Claude's own transcripts are left alone.
func (s *Server) deleteChat(ctx context.Context, key string) (int, error) {
	launchMu.Lock()
	defer launchMu.Unlock()
	if _, err := s.Store.GetCard(ctx, key); errors.Is(err, store.ErrNotFound) {
		return http.StatusNotFound, errors.New("chat not found")
	} else if err != nil {
		return http.StatusInternalServerError, err
	}
	name := tmux.SessionName(key)
	st, err := s.Tmux.State(ctx, name)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	if st != tmux.Missing {
		if err := s.Tmux.Kill(ctx, name); err != nil {
			return http.StatusInternalServerError, err
		}
	}
	if err := s.Store.DeleteLocalCard(ctx, key); errors.Is(err, store.ErrNotFound) {
		return http.StatusNotFound, errors.New("chat not found")
	} else if err != nil {
		return http.StatusInternalServerError, err
	}
	return 0, nil
}
