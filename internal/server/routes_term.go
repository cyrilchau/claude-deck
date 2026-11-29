package server

import (
	"net/http"

	"claude-deck/internal/term"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.Handle("GET /ws/term/{key}", term.Handler{Tmux: s.Tmux, Log: s.Log})
	})
}
