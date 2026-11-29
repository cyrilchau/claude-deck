package term

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"claude-deck/internal/jira"
	"claude-deck/internal/tmux"
)

// StatusNoSession is the close code sent when the card has no tmux session.
const StatusNoSession websocket.StatusCode = 4404

// devOrigins lets the Vite dev server (proxying /ws) connect; same-origin stays allowed.
var devOrigins = []string{"localhost:5173", "127.0.0.1:5173"}

type Handler struct {
	Tmux tmux.Tmux
	Log  *slog.Logger
}

type control struct {
	Type string `json:"type"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !jira.ValidKey(key) {
		http.Error(w, "invalid key", http.StatusBadRequest)
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: devOrigins})
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)

	ctx := r.Context()
	name := tmux.SessionName(key)
	if st, err := h.Tmux.State(ctx, name); err != nil || st == tmux.Missing {
		c.Close(StatusNoSession, "no tmux session for "+key)
		return
	}

	cmd := h.Tmux.AttachCommand(context.Background(), name)
	cmd.Env = attachEnv()
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 120, Rows: 32})
	if err != nil {
		h.logf("attach failed", "key", key, "err", err)
		c.Close(websocket.StatusInternalError, "attach failed")
		return
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 32<<10)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				if werr := c.Write(ctx, websocket.MessageBinary, buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				c.Close(websocket.StatusNormalClosure, "session detached")
				return
			}
		}
	}()

loop:
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			break
		}
		switch typ {
		case websocket.MessageBinary:
			if _, err := ptmx.Write(data); err != nil {
				break loop
			}
		case websocket.MessageText:
			var m control
			if json.Unmarshal(data, &m) == nil && m.Type == "resize" &&
				m.Cols > 0 && m.Rows > 0 && m.Cols <= 1000 && m.Rows <= 1000 {
				pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(m.Cols), Rows: uint16(m.Rows)})
			}
		}
	}

	// Only the attach client goes away; the tmux session keeps running.
	cmd.Process.Kill()
	cmd.Wait()
	ptmx.Close()
	<-done
}

func attachEnv() []string {
	env := []string{"TERM=xterm-256color"}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "TERM" || k == "TMUX" || k == "TMUX_PANE" {
			continue
		}
		env = append(env, kv)
	}
	return env
}

func (h Handler) logf(msg string, args ...any) {
	if h.Log != nil {
		h.Log.Error(msg, args...)
	}
}
