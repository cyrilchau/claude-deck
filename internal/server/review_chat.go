package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"claude-deck/internal/jira"
	"claude-deck/internal/review"
	"claude-deck/internal/store"
)

// chatRepo is a git repo a chat edited; Rel labels its review tab and Bash marks one seen only in Bash commands.
type chatRepo struct {
	Rel  string
	Dir  string
	Bash bool
}

var fileEditTools = []string{"Edit", "MultiEdit", "Write", "NotebookEdit"}

// chatRepos lists the repos holding files the chat's sessions or their subagents edited, read from all their transcripts,
// plus the repos their Bash commands entered with cd or git -C.
func (s *Server) chatRepos(ctx context.Context, key string) ([]chatRepo, error) {
	sessions, err := s.Store.CardSessions(ctx, key)
	if err != nil {
		return nil, err
	}
	files, bashDirs := map[string]bool{}, map[string]bool{}
	for i := range sessions {
		acct, ok := s.account(sessions[i].AccountID)
		if !ok {
			continue
		}
		paths, err := s.sessionTranscripts(ctx, &sessions[i], acct)
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			subagents, _ := filepath.Glob(filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "*.jsonl"))
			for _, p := range append([]string{path}, subagents...) {
				if err := editedFiles(p, files, bashDirs); err != nil {
					return nil, err
				}
			}
		}
	}
	tops := map[string]string{}
	toplevel := func(dir string) string {
		top, seen := tops[dir]
		if !seen {
			top = gitToplevel(ctx, dir)
			tops[dir] = top
		}
		return top
	}
	edited := map[string]bool{}
	for f := range files {
		if top := toplevel(filepath.Dir(f)); top != "" {
			edited[top] = true
		}
	}
	all := maps.Clone(edited)
	for d := range bashDirs {
		if top := toplevel(d); top != "" {
			all[top] = true
		}
	}
	dirs := slices.Sorted(maps.Keys(all))
	repos := labelRepos(dirs)
	for i := range repos {
		repos[i].Bash = !edited[repos[i].Dir]
	}
	return repos, nil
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

// editedFiles adds the absolute paths that file-editing tool calls in a transcript wrote to, and the dirs its Bash calls entered.
func editedFiles(path string, files, bashDirs map[string]bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	rd := bufio.NewReader(f)
	for {
		line, err := rd.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"tool_use"`)) {
			edits, dirs := toolUsePaths(line)
			for _, p := range edits {
				files[p] = true
			}
			for _, d := range dirs {
				bashDirs[d] = true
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

func toolUsePaths(line []byte) (edits, dirs []string) {
	var l struct {
		Type    string `json:"type"`
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &l) != nil || l.Type != "assistant" {
		return nil, nil
	}
	var blocks []struct {
		Type  string `json:"type"`
		Name  string `json:"name"`
		Input struct {
			FilePath     string `json:"file_path"`
			NotebookPath string `json:"notebook_path"`
			Command      string `json:"command"`
		} `json:"input"`
	}
	if json.Unmarshal(l.Message.Content, &blocks) != nil {
		return nil, nil
	}
	for _, b := range blocks {
		if b.Type != "tool_use" {
			continue
		}
		if b.Name == "Bash" {
			dirs = append(dirs, commandDirs(b.Input.Command)...)
			continue
		}
		if !slices.Contains(fileEditTools, b.Name) {
			continue
		}
		for _, p := range []string{b.Input.FilePath, b.Input.NotebookPath} {
			if p != "" && filepath.IsAbs(p) {
				edits = append(edits, filepath.Clean(p))
			}
		}
	}
	return edits, dirs
}

var commandDirRE = regexp.MustCompile(`(?:^|[\s;&|(])(?:cd(?:\s+-[LP])?|git\s+-C)\s+("[^"]+"|'[^']+'|[^\s;&|)]+)`)

// commandDirs returns the absolute dirs a shell command enters with cd or points git -C at.
func commandDirs(cmd string) []string {
	var out []string
	for _, m := range commandDirRE.FindAllStringSubmatch(cmd, -1) {
		d := strings.Trim(m[1], `"'`)
		if filepath.IsAbs(d) {
			out = append(out, filepath.Clean(d))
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
	if !jira.ValidKey(key) || store.IsLocalKey(key) {
		return "master"
	}
	card, err := s.Store.GetCard(ctx, key)
	if err != nil || card.BaseBranch == "" {
		return "master"
	}
	return card.BaseBranch
}

// reviewsTranscript reports whether the card's review repos come from its transcripts: chats, and tickets with no repos picked.
func reviewsTranscript(card *store.Card) bool {
	return store.IsLocalKey(card.Key) || len(card.Settings().Repos) == 0
}

func currentBranch(ctx context.Context, dir string) string {
	out, _ := exec.CommandContext(ctx, "git", "-C", dir, "symbolic-ref", "--short", "-q", "HEAD").Output()
	return strings.TrimSpace(string(out))
}

// branchHasKey reports whether branch names key as a whole token (BO-60 is not in feature/BO-601-x).
func branchHasKey(branch, key string) bool {
	for rest := branch; ; {
		i := strings.Index(rest, key)
		if i < 0 {
			return false
		}
		before := i == 0 || !isKeyChar(rest[i-1])
		after := i+len(key) == len(rest) || !isDigit(rest[i+len(key)])
		if before && after {
			return true
		}
		rest = rest[i+1:]
	}
}

func isDigit(c byte) bool   { return c >= '0' && c <= '9' }
func isKeyChar(c byte) bool { return isDigit(c) || c >= 'A' && c <= 'Z' || c == '_' }

// transcriptRepos is chatRepos, keeping for a ticket only the repos checked out on a branch that names its key,
// since a ticket session also enters other tickets' worktrees.
func (s *Server) transcriptRepos(ctx context.Context, card *store.Card) ([]chatRepo, error) {
	repos, err := s.chatRepos(ctx, card.Key)
	if err != nil || store.IsLocalKey(card.Key) {
		return repos, err
	}
	repos = slices.DeleteFunc(repos, func(r chatRepo) bool { return !branchHasKey(currentBranch(ctx, r.Dir), card.Key) })
	// Label after filtering, so a dropped repo of the same name does not force the parent-dir label.
	dirs := make([]string, len(repos))
	for i, r := range repos {
		dirs[i] = r.Dir
	}
	labelled := labelRepos(dirs)
	for i := range labelled {
		labelled[i].Bash = repos[i].Bash
	}
	return labelled, nil
}

// chatReview diffs the branch checked out in each repo the card's sessions edited: a chat against the root branch of
// the card owning the repo, a ticket against its own base branch.
func (s *Server) chatReview(ctx context.Context, card *store.Card, unpushed bool) ([]review.Repo, error) {
	repos, err := s.transcriptRepos(ctx, card)
	if err != nil {
		return nil, err
	}
	base := func(dir string) string { return s.rootBranchOf(ctx, dir) }
	if !store.IsLocalKey(card.Key) {
		b := card.Settings().BaseBranch
		if b == "" {
			b = "master"
		}
		base = func(string) string { return b }
	}
	out := make([]review.Repo, len(repos))
	var wg sync.WaitGroup
	for i, r := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := currentBranch(ctx, r.Dir)
			if b == "" {
				out[i] = review.Repo{Rel: r.Rel, Path: r.Dir, Commits: []review.Commit{}, Files: []review.File{},
					Notes: []string{"Detached HEAD in " + r.Dir + "; check out a branch to review it"}}
				return
			}
			out[i] = review.Inspect(ctx, r.Rel, r.Dir, b, base(r.Dir), unpushed)
		}()
	}
	wg.Wait()
	// A repo seen only in Bash may just have been read, so it shows only when it holds changes.
	return slices.DeleteFunc(out, func(r review.Repo) bool {
		i := slices.IndexFunc(repos, func(c chatRepo) bool { return c.Dir == r.Path })
		return i >= 0 && repos[i].Bash && len(r.Commits) == 0 && len(r.Files) == 0
	}), nil
}
