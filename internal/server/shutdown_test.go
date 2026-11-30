package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"claude-deck/internal/config"
)

func TestShutdownRoute(t *testing.T) {
	called := 0
	s := &Server{
		Config:   &config.Config{Port: 7777},
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Shutdown: func() { called++ },
	}
	h := s.Handler()
	do := func(deck string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/shutdown", nil)
		req.Host = "localhost:7777"
		if deck != "" {
			req.Header.Set("X-Deck", deck)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := do(""); got != http.StatusForbidden || called != 0 {
		t.Fatalf("without X-Deck: status %d, called %d", got, called)
	}
	if got := do("cli"); got != http.StatusAccepted || called != 1 {
		t.Fatalf("with X-Deck: status %d, called %d", got, called)
	}
}
