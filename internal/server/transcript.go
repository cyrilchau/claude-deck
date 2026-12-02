package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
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

const (
	tailBytes    = 1 << 20 // read window at the end of a transcript
	tailMessages = 6
	tailChars    = 4000 // a longer message keeps its end
)

type tailMessage struct {
	Role string `json:"role"` // user | assistant
	Text string `json:"text"`
}

// readTail returns the last n user and assistant text messages found in the final tailBytes of a transcript.
func readTail(path string, n int) ([]tailMessage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	off := max(fi.Size()-tailBytes, 0)
	buf := make([]byte, fi.Size()-off)
	if _, err := f.ReadAt(buf, off); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if off > 0 {
		_, buf, _ = bytes.Cut(buf, []byte{'\n'})
	}
	out := []tailMessage{}
	for line := range bytes.SplitSeq(buf, []byte{'\n'}) {
		if m, ok := tailLine(line); ok {
			out = append(out, m)
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out, nil
}

// tailLine keeps the text a person typed or read: no tool calls or results, thinking, meta lines, subagents or slash commands.
func tailLine(line []byte) (tailMessage, bool) {
	var l struct {
		Type             string `json:"type"`
		IsMeta           bool   `json:"isMeta"`
		IsSidechain      bool   `json:"isSidechain"`
		IsCompactSummary bool   `json:"isCompactSummary"`
		Message          struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &l) != nil || (l.Type != "user" && l.Type != "assistant") || l.IsMeta || l.IsSidechain || l.IsCompactSummary {
		return tailMessage{}, false
	}
	var text string
	if json.Unmarshal(l.Message.Content, &text) != nil {
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(l.Message.Content, &blocks) != nil {
			return tailMessage{}, false
		}
		var parts []string
		for _, b := range blocks {
			if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
				parts = append(parts, b.Text)
			}
		}
		text = strings.Join(parts, "\n\n")
	}
	text = strings.TrimSpace(text)
	if text == "" || strings.HasPrefix(text, "<command-") || strings.HasPrefix(text, "<local-command-") {
		return tailMessage{}, false
	}
	if r := []rune(text); len(r) > tailChars {
		text = "…" + string(r[len(r)-tailChars:])
	}
	return tailMessage{Role: l.Type, Text: text}, true
}
