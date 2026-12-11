package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type Repo struct {
	Rel           string `json:"rel"`
	Name          string `json:"name"`
	RealPath      string `json:"realPath"`
	DefaultBranch string `json:"defaultBranch"`
}

const (
	maxDepth = 3
	cacheTTL = 30 * time.Second
)

var skipDirs = map[string]bool{"docs": true, "tasks": true, "node_modules": true}

type cached struct {
	at    time.Time
	repos []Repo
}

var (
	cacheMu sync.Mutex
	cache   = map[string]cached{}
)

// Repos returns Discover(root), cached per root for 30s.
func Repos(ctx context.Context, root string) ([]Repo, error) {
	cacheMu.Lock()
	c, ok := cache[root]
	cacheMu.Unlock()
	if ok && time.Since(c.at) < cacheTTL {
		return c.repos, nil
	}
	repos, err := Discover(ctx, root)
	if err != nil {
		return nil, err
	}
	cacheMu.Lock()
	cache[root] = cached{at: time.Now(), repos: repos}
	cacheMu.Unlock()
	return repos, nil
}

// Forget drops root's cached discovery.
func Forget(root string) {
	cacheMu.Lock()
	delete(cache, root)
	cacheMu.Unlock()
}

// Discover finds repo symlinks under root, recursing into plain group dirs up to depth 3.
func Discover(ctx context.Context, root string) ([]Repo, error) {
	return discover(ctx, root, true)
}

// Count is the number of repos Discover would find, without asking git for default branches.
func Count(ctx context.Context, root string) (int, error) {
	repos, err := discover(ctx, root, false)
	return len(repos), err
}

func discover(ctx context.Context, root string, branches bool) ([]Repo, error) {
	repos := []Repo{}
	if err := walk(ctx, root, "", 1, branches, &repos); err != nil {
		return nil, err
	}
	sort.Slice(repos, func(i, j int) bool { return repos[i].Rel < repos[j].Rel })
	return repos, nil
}

func walk(ctx context.Context, dir, rel string, depth int, branches bool, out *[]Repo) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(dir, name)
		r := name
		if rel != "" {
			r = rel + "/" + name
		}
		switch {
		case e.Type()&os.ModeSymlink != 0:
			real, err := filepath.EvalSymlinks(full)
			if err != nil || !isDir(real) || !exists(filepath.Join(real, ".git")) {
				continue
			}
			repo := Repo{Rel: r, Name: name, RealPath: real}
			if branches {
				repo.DefaultBranch = defaultBranch(ctx, real)
			}
			*out = append(*out, repo)
		case e.IsDir() && !skipDirs[name] && depth < maxDepth:
			if err := walk(ctx, full, r, depth+1, branches, out); err != nil {
				return err
			}
		}
	}
	return nil
}

func defaultBranch(ctx context.Context, repo string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	exists := func(name string) bool {
		for _, ref := range []string{"refs/remotes/origin/" + name, "refs/heads/" + name} {
			if exec.CommandContext(ctx, "git", "-C", repo, "show-ref", "--verify", "--quiet", ref).Run() == nil {
				return true
			}
		}
		return false
	}
	// A clone keeps origin/HEAD from when it was made, so it can name a branch the remote has since dropped.
	out, err := exec.CommandContext(ctx, "git", "-C", repo, "symbolic-ref", "--short", "refs/remotes/origin/HEAD").Output()
	if b := strings.TrimPrefix(strings.TrimSpace(string(out)), "origin/"); err == nil && b != "" && exists(b) {
		return b
	}
	for _, b := range []string{"master", "main"} {
		if exists(b) {
			return b
		}
	}
	return "master"
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

const maxSlug = 40

// Slug lower-cases and ASCII-folds s (Vietnamese diacritics removed), joining words with '-', at most 40 chars.
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case r == 'đ' || r == 'Đ':
			r = 'd'
		}
		r = unicode.ToLower(r)
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	out := b.String()
	if len(out) <= maxSlug {
		return out
	}
	if out[maxSlug] == '-' {
		return out[:maxSlug]
	}
	cut := out[:maxSlug]
	if i := strings.LastIndexByte(cut, '-'); i > 0 {
		return cut[:i]
	}
	return cut
}

// Branch fills <KEY> and <slug> in a branch template.
func Branch(template, key, summary string) string {
	b := strings.NewReplacer("<KEY>", key, "<slug>", Slug(summary)).Replace(template)
	return strings.TrimRight(b, "-")
}

// MemoryDir is Claude Code's auto-memory dir for a workspace path.
func MemoryDir(path string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects", strings.ReplaceAll(path, "/", "-"), "memory")
}
