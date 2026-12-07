package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"claude-deck/internal/jira"
	"claude-deck/internal/review"
	"claude-deck/internal/store"
)

// chatRepo is a git repo a chat edited; Rel labels its review tab.
type chatRepo struct {
	Rel string
	Dir string
}

var fileEditTools = []string{"Edit", "MultiEdit", "Write", "NotebookEdit"}

// chatRepos lists the repos holding files the chat's sessions or their subagents edited, read from their transcripts.
func (s *Server) chatRepos(ctx context.Context, key string) ([]chatRepo, error) {
	sessions, err := s.Store.CardSessions(ctx, key)
	if err != nil {
		return nil, err
	}
	files := map[string]bool{}
	for i := range sessions {
		acct, ok := s.account(sessions[i].AccountID)
		if !ok {
			continue
		}
		path, err := s.sessionTranscript(ctx, &sessions[i], acct)
		if err != nil {
			return nil, err
		}
		if path == "" {
			continue
		}
		subagents, _ := filepath.Glob(filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "*.jsonl"))
		for _, p := range append([]string{path}, subagents...) {
			if err := editedFiles(p, files); err != nil {
				return nil, err
			}
		}
	}
	tops := map[string]string{}
	var dirs []string
	for f := range files {
		parent := filepath.Dir(f)
		top, seen := tops[parent]
		if !seen {
			top = gitToplevel(ctx, parent)
			tops[parent] = top
		}
		if top != "" && !slices.Contains(dirs, top) {
			dirs = append(dirs, top)
		}
	}
	slices.Sort(dirs)
	return labelRepos(dirs), nil
}

// labelRepos names each repo by its dir name, adding the parent dir when two names collide.
func labelRepos(dirs []string) []chatRepo {
	count := map[string]int{}
	for _, d := range dirs {
		count[filepath.Base(d)]++
	}
	out := make([]chatRepo, 0, len(dirs))
	for _, d := range dirs {
		rel := filepath.Base(d)
		if count[rel] > 1 {
			rel = filepath.Base(filepath.Dir(d)) + "/" + rel
		}
		out = append(out, chatRepo{Rel: rel, Dir: d})
	}
	return out
}

// editedFiles adds the absolute paths that file-editing tool calls in a transcript wrote to.
func editedFiles(path string, files map[string]bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	rd := bufio.NewReader(f)
	for {
		line, err := rd.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"tool_use"`)) {
			for _, p := range toolUsePaths(line) {
				files[p] = true
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func toolUsePaths(line []byte) []string {
	var l struct {
		Type    string `json:"type"`
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &l) != nil || l.Type != "assistant" {
		return nil
	}
	var blocks []struct {
		Type  string `json:"type"`
		Name  string `json:"name"`
		Input struct {
			FilePath     string `json:"file_path"`
			NotebookPath string `json:"notebook_path"`
		} `json:"input"`
	}
	if json.Unmarshal(l.Message.Content, &blocks) != nil {
		return nil
	}
	var out []string
	for _, b := range blocks {
		if b.Type != "tool_use" || !slices.Contains(fileEditTools, b.Name) {
			continue
		}
		for _, p := range []string{b.Input.FilePath, b.Input.NotebookPath} {
			if p != "" && filepath.IsAbs(p) {
				out = append(out, filepath.Clean(p))
			}
		}
	}
	return out
}

// gitToplevel is the work tree holding dir, or "" when dir is gone or not in a repo.
func gitToplevel(ctx context.Context, dir string) string {
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return ""
	}
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// rootBranchOf is the base branch of the card whose card dir holds dir, else master.
func (s *Server) rootBranchOf(ctx context.Context, dir string) string {
	if s.Config.CardsDir == "" {
		return "master"
	}
	cards, err := filepath.EvalSymlinks(s.Config.CardsDir)
	if err != nil {
		return "master"
	}
	rel, err := filepath.Rel(cards, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "master"
	}
	key, _, _ := strings.Cut(rel, string(filepath.Separator))
	if !jira.ValidKey(key) || store.IsChatKey(key) {
		return "master"
	}
	card, err := s.Store.GetCard(ctx, key)
	if err != nil || card.BaseBranch == "" {
		return "master"
	}
	return card.BaseBranch
}

// chatReview diffs the branch checked out in each repo the chat edited against the root branch of the card owning it.
func (s *Server) chatReview(ctx context.Context, card *store.Card, since time.Time) ([]review.Repo, error) {
	repos, err := s.chatRepos(ctx, card.Key)
	if err != nil {
		return nil, err
	}
	out := make([]review.Repo, len(repos))
	var wg sync.WaitGroup
	for i, r := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			branch, _ := exec.CommandContext(ctx, "git", "-C", r.Dir, "symbolic-ref", "--short", "-q", "HEAD").Output()
			b := strings.TrimSpace(string(branch))
			if b == "" {
				out[i] = review.Repo{Rel: r.Rel, Path: r.Dir, Commits: []review.Commit{}, Files: []review.File{},
					Notes: []string{"Detached HEAD in " + r.Dir + "; check out a branch to review it"}}
				return
			}
			out[i] = review.Inspect(ctx, r.Rel, r.Dir, b, s.rootBranchOf(ctx, r.Dir), since)
		}()
	}
	wg.Wait()
	return out, nil
}
