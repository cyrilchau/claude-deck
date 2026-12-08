package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	"claude-deck/internal/jira"
	"claude-deck/internal/store"
)

// Payload holds the Claude Code hook input fields the deck reads.
type Payload struct {
	SessionID        string          `json:"session_id"`
	Event            string          `json:"hook_event_name"`
	Message          string          `json:"message"`
	NotificationType string          `json:"notification_type"`
	Source           string          `json:"source"`
	Reason           string          `json:"reason"`
	Cwd              string          `json:"cwd"`
	TranscriptPath   string          `json:"transcript_path"`
	ToolName         string          `json:"tool_name"`
	ToolInput        json.RawMessage `json:"tool_input"`
	PermissionMode   string          `json:"permission_mode"`
}

// TurnDetail is the waiting detail after Claude finishes a turn and sits at an empty prompt.
const TurnDetail = "Your turn"

// Next returns the status and detail an event moves a session to; ok is false when the event leaves it alone.
func Next(cur string, p Payload) (status, detail string, ok bool) {
	if cur == "done" {
		return "", "", false
	}
	switch p.Event {
	case "SessionStart":
		switch p.Source {
		case "resume", "clear":
			// The deck resumes without a prompt and /clear is typed at one, so claude sits at an empty prompt.
			return "waiting", TurnDetail, true
		case "compact":
			// Compaction runs mid-turn or at the prompt via /compact; either way the status already holds.
			return "", "", false
		}
		return "running", "", true
	case "UserPromptSubmit", "PostToolUse":
		return "running", "", true
	case "Notification":
		if p.NotificationType == "auth_success" {
			return "", "", false
		}
		return "waiting", p.Message, true
	case "Stop":
		return "waiting", TurnDetail, true
	case "SessionEnd":
		// /clear and /resume end the old session id but the same claude keeps running in the card's tmux session.
		if p.Reason == "clear" || p.Reason == "resume" {
			return "", "", false
		}
		return "done", "", true
	}
	return "", "", false
}

const (
	maxBody    = 8 << 20
	maxStored  = 64 << 10
	maxPlan    = 200 << 10
	notifyWait = 10 * time.Second
)

// Handler serves POST /hook.
type Handler struct {
	Store   *store.Store
	Publish func(typ string, data any)
	// Notify is called (async) on a transition into waiting; nil disables notifications.
	Notify func(msg, title string)
	Log    *slog.Logger
	// ChatTitle renames a still unnamed chat after Claude's own title; it reports whether the name changed.
	ChatTitle func(ctx context.Context, sess *store.Session) bool

	mu sync.Mutex
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	var p Payload
	if err := json.Unmarshal(body, &p); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	ctx := r.Context()
	sess, err := h.match(ctx, p, r.Header.Get("X-Deck"))
	if err != nil {
		h.Log.Error("hook: match session", "err", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if sess == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	stored := body
	if len(stored) > maxStored {
		stored = stored[:maxStored]
	}
	if err := h.Store.InsertHookEvent(ctx, p.SessionID, p.Event, string(stored)); err != nil {
		h.Log.Error("hook: store event", "err", err)
	}
	planChanged, err := h.trackPlan(ctx, sess, p)
	if err != nil {
		h.Log.Error("hook: plan", "session", sess.ID, "err", err)
	}
	modeChanged, err := h.trackMode(ctx, sess, p)
	if err != nil {
		h.Log.Error("hook: mode", "session", sess.ID, "err", err)
	}
	titled := h.ChatTitle != nil && (p.Event == "Stop" || p.Event == "Notification") && h.ChatTitle(ctx, sess)
	if err := h.apply(ctx, sess, p, planChanged || modeChanged || titled); err != nil {
		h.Log.Error("hook: apply", "session", sess.ID, "err", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// match finds the session by id or alias; an unknown id only attaches to the X-Deck card's latest open
// session through a resume/clear SessionStart, which records the id as an alias.
func (h *Handler) match(ctx context.Context, p Payload, card string) (*store.Session, error) {
	if p.SessionID != "" {
		sess, err := h.Store.GetSession(ctx, p.SessionID)
		if !errors.Is(err, store.ErrNotFound) {
			return sess, err
		}
		sess, err = h.Store.SessionByAlias(ctx, p.SessionID)
		if !errors.Is(err, store.ErrNotFound) {
			return sess, err
		}
	}
	if p.Event != "SessionStart" || (p.Source != "resume" && p.Source != "clear") || !jira.ValidKey(card) {
		return nil, nil
	}
	sess, err := h.Store.LatestOpenSession(ctx, card)
	if err != nil || sess == nil || p.SessionID == "" {
		return sess, err
	}
	if err := h.Store.AddSessionAlias(ctx, p.SessionID, sess.ID); err != nil {
		return nil, err
	}
	return sess, nil
}

// trackPlan keeps the plan ExitPlanMode submits and clears its pending flag once Claude moves on
// (the approval dialog blocks every tool and prompt until it is answered); it reports a change.
func (h *Handler) trackPlan(ctx context.Context, sess *store.Session, p Payload) (bool, error) {
	if p.Event == "PreToolUse" && p.ToolName == "ExitPlanMode" {
		var in struct {
			Plan string `json:"plan"`
		}
		if json.Unmarshal(p.ToolInput, &in) != nil || strings.TrimSpace(in.Plan) == "" {
			return false, nil
		}
		if len(in.Plan) > maxPlan {
			in.Plan = strings.ToValidUTF8(in.Plan[:maxPlan], "")
		}
		return true, h.Store.SetSessionPlan(ctx, sess.ID, in.Plan)
	}
	switch p.Event {
	case "PostToolUse", "UserPromptSubmit", "Stop", "SessionEnd":
		if sess.PlanPending {
			return true, h.Store.ClearPlanPending(ctx, sess.ID)
		}
	}
	return false, nil
}

// trackMode keeps the session's permission mode in step with Claude's (Shift+Tab, plan approval); it reports a change.
func (h *Handler) trackMode(ctx context.Context, sess *store.Session, p Payload) (bool, error) {
	if p.PermissionMode == "" || p.PermissionMode == sess.PermissionMode {
		return false, nil
	}
	return true, h.Store.SetSessionMode(ctx, sess.ID, p.PermissionMode)
}

func (h *Handler) apply(ctx context.Context, sess *store.Session, p Payload, changed bool) error {
	status, detail, ok := Next(sess.Status, p)
	if !ok || (status == sess.Status && detail == sess.Detail) {
		if err := h.Store.TouchSession(ctx, sess.ID); err != nil || !changed {
			return err
		}
		_, err := h.publish(ctx, sess.ID)
		return err
	}
	if err := h.Store.SetSessionStatus(ctx, sess.ID, status, detail); err != nil {
		return err
	}
	updated, err := h.publish(ctx, sess.ID)
	if err != nil {
		return err
	}
	// A prompt right after a resume or /clear is the user's own doing, not news.
	if status == "waiting" && sess.Status != "waiting" && p.Event != "SessionStart" && h.Notify != nil {
		title := updated.CardKey + " · " + updated.Summary
		if updated.Summary == "" {
			title = updated.CardKey + " · claude-deck"
		}
		go h.Notify(detail, title)
	}
	return nil
}

func (h *Handler) publish(ctx context.Context, id string) (*store.Session, error) {
	updated, err := h.Store.GetSession(ctx, id)
	if err != nil {
		return nil, err
	}
	if h.Publish != nil {
		h.Publish("session", updated)
	}
	return updated, nil
}

// Osascript shows a macOS notification; text goes in as argv, never into the script.
func Osascript(msg, title string) {
	ctx, cancel := context.WithTimeout(context.Background(), notifyWait)
	defer cancel()
	_ = exec.CommandContext(ctx, "osascript",
		"-e", "on run argv",
		"-e", "display notification (item 1 of argv) with title (item 2 of argv)",
		"-e", "end run",
		msg, title).Run()
}
