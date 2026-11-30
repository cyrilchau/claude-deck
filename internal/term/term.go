package term

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"claude-deck/internal/jira"
	"claude-deck/internal/tmux"
)

// StatusNoSession is the close code sent when the card has no tmux session.
const StatusNoSession websocket.StatusCode = 4404

// devOrigins lets the Vite dev server (proxying /ws) connect, only under `make dev` (CLAUDE_DECK_DEV=1).
var devOrigins = []string{"localhost:5173", "127.0.0.1:5173"}

func originPatterns() []string {
	if os.Getenv("CLAUDE_DECK_DEV") == "1" {
		return devOrigins
	}
	return nil
}

type Handler struct {
	Tmux tmux.Tmux
	Log  *slog.Logger
}

type control struct {
	Type string `json:"type"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// sizer remembers, per tmux session, which connection last sized the window and to what.
type sizer struct {
	mu   sync.Mutex
	last map[string]sizeOwner
}

type sizeOwner struct {
	conn       *websocket.Conn
	cols, rows int
}

var windowSizes = sizer{last: map[string]sizeOwner{}}

// claim reports whether conn must resize the window; it is a no-op when conn already set this size.
func (s *sizer) claim(name string, conn *websocket.Conn, cols, rows int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	want := sizeOwner{conn, cols, rows}
	if s.last[name] == want {
		return false
	}
	s.last[name] = want
	return true
}

func (s *sizer) release(name string, conn *websocket.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last[name].conn == conn {
		delete(s.last, name)
	}
}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !jira.ValidKey(key) {
		http.Error(w, "invalid key", http.StatusBadRequest)
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: originPatterns()})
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

	defer windowSizes.release(name, c)
	cols, rows := 120, 32
	fitWindow := func() {
		if !windowSizes.claim(name, c, cols, rows) {
			return
		}
		if err := h.Tmux.ResizeWindow(ctx, name, cols, rows); err != nil {
			windowSizes.release(name, c)
			h.logf("resize-window failed", "key", key, "err", err)
		}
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
			if json.Unmarshal(data, &m) != nil {
				continue
			}
			switch {
			case m.Type == "resize" && m.Cols > 0 && m.Rows > 0 && m.Cols <= 1000 && m.Rows <= 1000:
				cols, rows = m.Cols, m.Rows
				pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
				fitWindow()
			case m.Type == "focus":
				fitWindow()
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
