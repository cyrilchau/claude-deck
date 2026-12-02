package server

import (
	"net/http"

	"claude-deck/internal/hooks"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		h := &hooks.Handler{Store: s.Store, Publish: s.publish, Log: s.Log, ChatTitle: s.syncChatTitle}
		if s.Config.Notify {
			h.Notify = s.Notify
			if h.Notify == nil {
				h.Notify = hooks.Osascript
			}
		}
		mux.Handle("POST /hook", h)
	})
}
