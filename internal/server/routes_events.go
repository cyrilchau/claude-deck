package server

import (
	"net/http"

	"claude-deck/internal/events"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.Handle("GET /api/events", events.Handler(s.Bus))
	})
}
