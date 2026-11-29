package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuard(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	h := guard(7777, ok)
	tests := []struct {
		name, method, host, deck string
		want                     int
	}{
		{"get localhost", "GET", "localhost:7777", "", 200},
		{"get 127", "GET", "127.0.0.1:7777", "", 200},
		{"foreign host", "GET", "evil.com", "", 403},
		{"wrong port", "GET", "localhost:8080", "", 403},
		{"host without port", "GET", "localhost", "", 403},
		{"post without header", "POST", "localhost:7777", "", 403},
		{"options without header", "OPTIONS", "localhost:7777", "", 403},
		{"post with header", "POST", "localhost:7777", "ui", 200},
		{"post foreign host with header", "POST", "evil.com:7777", "ui", 403},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/api/health", nil)
			req.Host = tc.host
			if tc.deck != "" {
				req.Header.Set("X-Deck", tc.deck)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}
