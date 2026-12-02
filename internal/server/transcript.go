package server

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"claude-deck/internal/config"
	"claude-deck/internal/store"
)

const errNoConversation = "This session never started a conversation, so there is nothing to resume; start it again"

// findTranscript returns the most recently modified <configDir>/projects/*/<id>.jsonl among ids, or "" when none exists.
func findTranscript(configDir string, ids []string) (string, error) {
	projects := filepath.Join(configDir, "projects")
	entries, err := os.ReadDir(projects)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var best string
	var bestMod time.Time
	for _, e := range entries {
		for _, id := range ids {
			if id == "" || id == "." || id == ".." || strings.ContainsRune(id, '/') {
				continue
			}
			p := filepath.Join(projects, e.Name(), id+".jsonl")
			fi, err := os.Stat(p)
			if err != nil || !fi.Mode().IsRegular() {
				continue
			}
			if best == "" || fi.ModTime().After(bestMod) {
				best, bestMod = p, fi.ModTime()
			}
		}
	}
	return best, nil
}

// sessionTranscript finds the latest transcript of sess or of one of its aliases in the account's config dir.
func (s *Server) sessionTranscript(ctx context.Context, sess *store.Session, acct config.Account) (string, error) {
	aliases, err := s.Store.SessionAliases(ctx, sess.ID)
	if err != nil {
		return "", err
	}
	return findTranscript(acct.Dir(s.Config.Home), append([]string{sess.ID}, aliases...))
}
