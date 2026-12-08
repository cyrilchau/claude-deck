package server

import (
	"bufio"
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
	"unicode/utf8"

	"claude-deck/internal/config"
	"claude-deck/internal/store"
)

const errNoConversation = "This session never started a conversation, so there is nothing to resume; start it again"

// findTranscripts returns every <configDir>/projects/*/<id>.jsonl among ids.
func findTranscripts(configDir string, ids []string) ([]string, error) {
	projects := filepath.Join(configDir, "projects")
	entries, err := os.ReadDir(projects)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		for _, id := range ids {
			if id == "" || id == "." || id == ".." || strings.ContainsRune(id, '/') {
				continue
			}
			p := filepath.Join(projects, e.Name(), id+".jsonl")
			if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
				out = append(out, p)
			}
		}
	}
	return out, nil
}

// findTranscript returns the most recently modified <configDir>/projects/*/<id>.jsonl among ids, or "" when none exists.
func findTranscript(configDir string, ids []string) (string, error) {
	paths, err := findTranscripts(configDir, ids)
	if err != nil {
		return "", err
	}
	var best string
	var bestMod time.Time
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		if best == "" || fi.ModTime().After(bestMod) {
			best, bestMod = p, fi.ModTime()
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

// sessionTranscripts finds every transcript of sess and of its aliases in the account's config dir.
func (s *Server) sessionTranscripts(ctx context.Context, sess *store.Session, acct config.Account) ([]string, error) {
	aliases, err := s.Store.SessionAliases(ctx, sess.ID)
	if err != nil {
		return nil, err
	}
	return findTranscripts(acct.Dir(s.Config.Home), append([]string{sess.ID}, aliases...))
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

// readAITitle returns the last title Claude Code generated for the conversation, flattened to one chat-name line.
func readAITitle(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	title := ""
	for {
		line, err := r.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"ai-title"`)) {
			var e struct {
				Type    string `json:"type"`
				AITitle string `json:"aiTitle"`
			}
			if json.Unmarshal(line, &e) == nil && e.Type == "ai-title" {
				if t := oneLineName(e.AITitle); t != "" {
					title = t
				}
			}
		}
		if err == io.EOF {
			return title, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// oneLineName collapses whitespace and cuts s to the chat name limit on a rune boundary.
func oneLineName(s string) string {
	t := strings.Join(strings.Fields(strings.ReplaceAll(s, "\x00", "")), " ")
	for len(t) > maxChatName {
		_, size := utf8.DecodeLastRuneInString(t)
		t = t[:len(t)-size]
	}
	return strings.TrimSpace(t)
}

// syncChatTitle renames a chat that still has its stand-in name after the title Claude Code gave the conversation.
func (s *Server) syncChatTitle(ctx context.Context, sess *store.Session) bool {
	if !unnamedChat(sess.CardKey, sess.WorkspaceID, sess.Summary) {
		return false
	}
	acct, ok := s.account(sess.AccountID)
	if !ok {
		return false
	}
	path, err := s.sessionTranscript(ctx, sess, acct)
	if err != nil || path == "" {
		if err != nil {
			s.Log.Warn("chat title: find transcript", "id", sess.ID, "err", err)
		}
		return false
	}
	title, err := readAITitle(path)
	if err != nil {
		s.Log.Warn("chat title: read transcript", "id", sess.ID, "err", err)
		return false
	}
	if title == "" {
		return false
	}
	if err := s.Store.RenameCard(ctx, sess.CardKey, title); err != nil {
		s.Log.Warn("chat title: rename", "key", sess.CardKey, "err", err)
		return false
	}
	s.publish("card", map[string]string{"key": sess.CardKey})
	return true
}
