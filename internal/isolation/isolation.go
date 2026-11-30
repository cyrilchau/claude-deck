// Package isolation mirrors a workspace into a per-card dir where the selected repos are git worktrees.
package isolation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Spec describes one card's isolation: Repos are rel paths of selected workspace repos.
type Spec struct {
	Key, WorkspacePath, CardsDir, Branch, Base string
	Repos                                      []string
}

type Worktree struct {
	Rel      string `json:"rel"`
	Path     string `json:"path"`
	Branch   string `json:"branch"`
	Dirty    bool   `json:"dirty"`
	Upstream string `json:"upstream"`
	Ahead    int    `json:"ahead"`
	Error    string `json:"error,omitempty"`
}

type Result struct {
	Rel     string `json:"rel"`
	Removed bool   `json:"removed"`
	Reason  string `json:"reason"`
}

type Report struct {
	Results        []Result `json:"results"`
	CardDirRemoved bool     `json:"cardDirRemoved"`
	Kept           string   `json:"kept,omitempty"` // why the card dir stays
}

// CheckedOutError means git refuses the branch because another worktree has it.
type CheckedOutError struct {
	Branch, Path string
	Missing      bool // Path is registered but gone; `git worktree prune` frees it
}

func (e *CheckedOutError) Error() string {
	if e.Missing {
		return fmt.Sprintf("branch %s is registered to a missing worktree at %s; run git worktree prune in the repo", e.Branch, e.Path)
	}
	return fmt.Sprintf("branch %s is already checked out at %s", e.Branch, e.Path)
}

// mu serialises worktree changes made by this process.
var mu sync.Mutex

const maxDepth = 4

func CardDir(cardsDir, key string) string { return filepath.Join(cardsDir, key) }

// WorktreePath is where the worktree of a selected repo lives inside the card dir.
func WorktreePath(cardDir, rel string) string { return filepath.Join(cardDir, filepath.FromSlash(rel)) }

// Prepare builds the card dir: selected repos become worktrees on Branch, every other workspace entry a symlink.
func Prepare(ctx context.Context, sp Spec) (string, error) {
	if sp.Key == "" || sp.Key != filepath.Base(sp.Key) || strings.HasPrefix(sp.Key, ".") {
		return "", fmt.Errorf("invalid card key %q", sp.Key)
	}
	if sp.Branch == "" {
		return "", errors.New("no ticket branch")
	}
	if sp.CardsDir == "" || !filepath.IsAbs(sp.CardsDir) || !filepath.IsAbs(sp.WorkspacePath) {
		return "", errors.New("cardsDir and workspace path must be absolute")
	}
	ws := filepath.Clean(sp.WorkspacePath)
	cardDir := CardDir(filepath.Clean(sp.CardsDir), sp.Key)
	if within(cardDir, ws) || within(ws, cardDir) {
		return "", fmt.Errorf("card dir %s overlaps workspace %s", cardDir, ws)
	}
	selected := map[string]bool{}
	groups := map[string]bool{}
	for _, r := range sp.Repos {
		rel := path.Clean(filepath.ToSlash(r))
		if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || path.IsAbs(rel) {
			return "", fmt.Errorf("invalid repo path %q", r)
		}
		if _, err := os.Lstat(filepath.Join(ws, filepath.FromSlash(rel))); err != nil {
			return "", fmt.Errorf("repo %s not found in workspace", rel)
		}
		selected[rel] = true
		for d := path.Dir(rel); d != "."; d = path.Dir(d) {
			groups[d] = true
		}
	}
	if len(selected) == 0 {
		return "", errors.New("no repos selected")
	}
	for rel := range selected {
		if groups[rel] {
			return "", fmt.Errorf("repo %s contains another selected repo", rel)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if err := os.MkdirAll(cardDir, 0o755); err != nil {
		return "", err
	}
	m := mirrorer{sp: sp, ws: ws, cardDir: cardDir, selected: selected, groups: groups}
	return cardDir, m.mirror(ctx, "")
}

type mirrorer struct {
	sp               Spec
	ws, cardDir      string
	selected, groups map[string]bool
}

func (m *mirrorer) mirror(ctx context.Context, rel string) error {
	entries, err := os.ReadDir(filepath.Join(m.ws, filepath.FromSlash(rel)))
	if err != nil {
		return err
	}
	for _, e := range entries {
		child := e.Name()
		if rel != "" {
			child = rel + "/" + child
		}
		src := filepath.Join(m.ws, filepath.FromSlash(child))
		dst := filepath.Join(m.cardDir, filepath.FromSlash(child))
		switch {
		case m.selected[child]:
			if err := ensureWorktree(ctx, src, dst, m.sp.Branch, m.sp.Base); err != nil {
				return fmt.Errorf("%s: %w", child, err)
			}
		case m.groups[child]:
			if err := ensureDir(dst); err != nil {
				return err
			}
			if err := m.mirror(ctx, child); err != nil {
				return err
			}
		default:
			if err := ensureSymlink(dst, src); err != nil {
				return err
			}
		}
	}
	return nil
}

// ensureDir makes dst a real dir, replacing a symlink left by an earlier mirror.
func ensureDir(dst string) error {
	fi, err := os.Lstat(dst)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return os.Mkdir(dst, 0o755)
	case err != nil:
		return err
	case fi.Mode()&fs.ModeSymlink != 0:
		if err := os.Remove(dst); err != nil {
			return err
		}
		return os.Mkdir(dst, 0o755)
	case fi.IsDir():
		return nil
	}
	return fmt.Errorf("%s exists and is not a directory", dst)
}

// ensureSymlink points dst at src; a real file or dir already at dst (e.g. an old worktree) is left alone.
func ensureSymlink(dst, src string) error {
	fi, err := os.Lstat(dst)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return os.Symlink(src, dst)
	case err != nil:
		return err
	case fi.Mode()&fs.ModeSymlink == 0:
		return nil
	}
	if cur, err := os.Readlink(dst); err == nil && cur == src {
		return nil
	}
	if err := os.Remove(dst); err != nil {
		return err
	}
	return os.Symlink(src, dst)
}

func ensureWorktree(ctx context.Context, src, dst, branch, base string) error {
	repo, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	repoCommon, err := git(ctx, repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	clearDst := func() error { return nil }
	fi, err := os.Lstat(dst)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case fi.Mode()&fs.ModeSymlink != 0:
		clearDst = func() error { return os.Remove(dst) }
	case !fi.IsDir():
		return fmt.Errorf("%s exists and is not a directory", dst)
	default:
		if _, err := os.Lstat(filepath.Join(dst, ".git")); err != nil {
			if !emptyDir(dst) {
				return fmt.Errorf("%s exists and is not a git worktree", dst)
			}
			clearDst = func() error { return os.Remove(dst) }
			break
		}
		common, err := git(ctx, dst, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return err
		}
		if !samePath(common, repoCommon) {
			return fmt.Errorf("%s is a worktree of another repo (%s)", dst, common)
		}
		cur, err := git(ctx, dst, "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			return err
		}
		if cur != branch {
			return fmt.Errorf("worktree %s is on %s, not %s", dst, cur, branch)
		}
		return nil
	}

	// Checked before touching dst, so a refusal leaves the card dir as it was.
	if err := checkedOut(ctx, repo, branch); err != nil {
		return err
	}
	if err := clearDst(); err != nil {
		return err
	}
	var args []string
	switch {
	case refExists(ctx, repo, "refs/heads/"+branch):
		args = []string{"worktree", "add", dst, branch}
	case refExists(ctx, repo, "refs/remotes/origin/"+branch):
		args = []string{"worktree", "add", "--track", "-b", branch, dst, "origin/" + branch}
	default:
		if base == "" {
			base = "master"
		}
		start := base
		if refExists(ctx, repo, "refs/remotes/origin/"+base) {
			start = "origin/" + base
		}
		// --no-track: tracking origin/<base> would make an unpushed ticket branch look pushed to Cleanup.
		args = []string{"worktree", "add", "--no-track", "-b", branch, dst, start}
	}
	if _, err := git(ctx, repo, args...); err != nil {
		if emptyDir(dst) {
			os.Remove(dst)
		}
		if cerr := checkedOut(ctx, repo, branch); cerr != nil {
			return cerr
		}
		return err
	}
	return nil
}

// checkedOut reports a worktree of repo that already has branch.
func checkedOut(ctx context.Context, repo, branch string) error {
	out, err := git(ctx, repo, "worktree", "list", "--porcelain")
	if err != nil {
		return err
	}
	var wt string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			wt = strings.TrimPrefix(line, "worktree ")
		case line == "branch refs/heads/"+branch:
			_, statErr := os.Stat(wt)
			return &CheckedOutError{Branch: branch, Path: wt, Missing: statErr != nil}
		}
	}
	return nil
}

func refExists(ctx context.Context, repo, ref string) bool {
	_, err := git(ctx, repo, "show-ref", "--verify", "--quiet", ref)
	return err == nil
}

// List reports every worktree found in the card dir.
func List(ctx context.Context, cardDir string) ([]Worktree, error) {
	rels, err := findWorktrees(cardDir)
	if err != nil {
		return nil, err
	}
	out := []Worktree{}
	for _, rel := range rels {
		out = append(out, inspect(ctx, cardDir, rel))
	}
	return out, nil
}

func inspect(ctx context.Context, cardDir, rel string) Worktree {
	w := Worktree{Rel: rel, Path: WorktreePath(cardDir, rel)}
	var err error
	if w.Branch, err = git(ctx, w.Path, "rev-parse", "--abbrev-ref", "HEAD"); err != nil {
		w.Error = err.Error()
		return w
	}
	st, err := git(ctx, w.Path, statusArgs...)
	if err != nil {
		w.Error = err.Error()
		return w
	}
	w.Dirty = st != ""
	if w.Upstream, err = git(ctx, w.Path, "rev-parse", "--abbrev-ref", "@{u}"); err != nil {
		w.Upstream = ""
		return w
	}
	n, err := git(ctx, w.Path, "rev-list", "--count", "@{u}..HEAD")
	if err != nil {
		w.Error = err.Error()
		return w
	}
	w.Ahead, _ = strconv.Atoi(n)
	return w
}

// Cleanup removes worktrees that are clean, have an upstream and nothing unpushed; never with --force.
// The card dir goes only when it then holds nothing but symlinks and empty dirs.
func Cleanup(ctx context.Context, cardDir string) (Report, error) {
	mu.Lock()
	defer mu.Unlock()
	rep := Report{Results: []Result{}}
	if _, err := os.Lstat(cardDir); errors.Is(err, fs.ErrNotExist) {
		rep.CardDirRemoved = true
		return rep, nil
	}
	rels, err := findWorktrees(cardDir)
	if err != nil {
		return rep, err
	}
	for _, rel := range rels {
		res := Result{Rel: rel}
		if res.Reason = removeWorktree(ctx, WorktreePath(cardDir, rel)); res.Reason == "" {
			res.Removed = true
		}
		rep.Results = append(rep.Results, res)
	}
	if left, err := findWorktrees(cardDir); err != nil {
		return rep, err
	} else if len(left) > 0 {
		rep.Kept = fmt.Sprintf("%d worktree(s) kept", len(left))
		return rep, nil
	}
	if blocker, err := firstBlocker(cardDir, ""); err != nil {
		return rep, err
	} else if blocker != "" {
		rep.Kept = blocker + " is not a symlink or an empty dir"
		return rep, nil
	}
	if err := removeLinkTree(cardDir); err != nil {
		rep.Kept = err.Error()
		return rep, nil
	}
	rep.CardDirRemoved = true
	return rep, nil
}

// statusArgs lists every change regardless of status.showUntrackedFiles or submodule config.
var statusArgs = []string{"status", "--porcelain", "--untracked-files=all", "--ignore-submodules=none"}

// generatedDirs may hold ignored files that `git worktree remove` is allowed to delete.
var generatedDirs = map[string]bool{
	"node_modules": true, "dist": true, "build": true, "bin": true, "out": true, "target": true,
	"coverage": true, ".next": true, ".turbo": true, ".cache": true, "tmp": true,
}

const maxListed = 3

// removeWorktree returns why wt was kept, or "" once git removed it.
func removeWorktree(ctx context.Context, wt string) string {
	st, err := git(ctx, wt, statusArgs...)
	if err != nil {
		return err.Error()
	}
	if st != "" {
		return "uncommitted changes"
	}
	ign, err := gitRaw(ctx, wt, "status", "--porcelain", "-z", "--ignored", "--untracked-files=all")
	if err != nil {
		return err.Error()
	}
	if kept := ignoredOutsideGenerated(ign); len(kept) > 0 {
		list := kept
		if len(list) > maxListed {
			list = append(list[:maxListed:maxListed], "…")
		}
		return fmt.Sprintf("%d ignored file(s) outside generated dirs: %s", len(kept), strings.Join(list, ", "))
	}
	up, err := git(ctx, wt, "rev-parse", "--abbrev-ref", "@{u}")
	if err != nil {
		return "no upstream"
	}
	n, err := git(ctx, wt, "rev-list", "--count", "@{u}..HEAD")
	if err != nil {
		return err.Error()
	}
	if n != "0" {
		return n + " unpushed commit(s) vs " + up
	}
	common, err := git(ctx, wt, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err.Error()
	}
	repo := common
	if filepath.Base(common) == ".git" {
		repo = filepath.Dir(common)
	}
	if _, err := git(ctx, repo, "worktree", "remove", wt); err != nil {
		return err.Error()
	}
	return ""
}

// ignoredOutsideGenerated parses `git status --porcelain -z --ignored` and returns ignored paths not under a generated dir.
func ignoredOutsideGenerated(out string) []string {
	var kept []string
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		xy, p := f[:2], f[3:]
		if xy[0] == 'R' || xy[0] == 'C' {
			i++ // -z puts the original path of a rename/copy in the next field
		}
		if xy != "!!" {
			continue
		}
		parts := strings.Split(strings.TrimSuffix(p, "/"), "/")
		dirs := parts[:len(parts)-1]
		if strings.HasSuffix(p, "/") {
			dirs = parts
		}
		generated := false
		for _, d := range dirs {
			if generatedDirs[d] {
				generated = true
				break
			}
		}
		if !generated {
			kept = append(kept, p)
		}
	}
	return kept
}

// findWorktrees returns rel paths of worktree roots under cardDir, never following symlinks.
func findWorktrees(cardDir string) ([]string, error) {
	var out []string
	var walk func(dir, rel string, depth int) error
	walk = func(dir, rel string, depth int) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			fi, err := os.Lstat(p)
			if err != nil || !fi.IsDir() {
				continue
			}
			r := e.Name()
			if rel != "" {
				r = rel + "/" + r
			}
			if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
				out = append(out, r)
			} else if depth < maxDepth {
				if err := walk(p, r, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if _, err := os.Lstat(cardDir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return out, walk(cardDir, "", 1)
}

// firstBlocker returns the first entry that is neither a symlink nor a dir.
func firstBlocker(dir, rel string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		r := path.Join(rel, e.Name())
		fi, err := os.Lstat(p)
		if err != nil {
			return "", err
		}
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
		case fi.IsDir():
			if b, err := firstBlocker(p, r); err != nil || b != "" {
				return b, err
			}
		default:
			return r, nil
		}
	}
	return "", nil
}

// removeLinkTree deletes symlinks (never their targets) and then the emptied dirs.
func removeLinkTree(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			if err := os.Remove(p); err != nil {
				return err
			}
		case fi.IsDir():
			if err := removeLinkTree(p); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%s is not a symlink or an empty dir", p)
		}
	}
	return os.Remove(dir)
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := gitRaw(ctx, dir, args...)
	return strings.TrimSpace(out), err
}

// gitRaw returns stdout untrimmed, for porcelain output whose leading spaces matter.
func gitRaw(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return string(out), nil
}

func emptyDir(p string) bool {
	entries, err := os.ReadDir(p)
	return err == nil && len(entries) == 0
}

func within(p, root string) bool {
	rel, err := filepath.Rel(resolve(root), resolve(p))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func samePath(a, b string) bool { return resolve(a) == resolve(b) }

// resolve evaluates symlinks in the longest existing prefix of p (macOS /var → /private/var).
func resolve(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	dir := filepath.Dir(p)
	if dir == p {
		return p
	}
	return filepath.Join(resolve(dir), filepath.Base(p))
}
