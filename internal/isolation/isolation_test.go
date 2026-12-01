package isolation

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain isolates git from the user's global and system config.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "deck-iso-gitcfg-")
	if err != nil {
		panic(err)
	}
	cfg := filepath.Join(dir, "gitconfig")
	os.WriteFile(cfg, []byte("[user]\n\tname = t\n\temail = t@t\n[init]\n\tdefaultBranch = master\n"), 0o644)
	os.Setenv("GIT_CONFIG_GLOBAL", cfg)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

type env struct {
	tmp, ws, cards string
	remotes        map[string]string // rel → bare remote
	clones         map[string]string // rel → real repo the workspace links to
}

// newEnv builds bare remotes, clones and a workspace of symlinks: svc, platforms/{x,y}, plus CLAUDE.md, .claude, docs.
func newEnv(t *testing.T) *env {
	t.Helper()
	if testing.Short() {
		t.Skip("needs git")
	}
	tmp := t.TempDir()
	e := &env{tmp: tmp, ws: filepath.Join(tmp, "ws"), cards: filepath.Join(tmp, "cards"),
		remotes: map[string]string{}, clones: map[string]string{}}
	os.MkdirAll(filepath.Join(e.ws, "platforms"), 0o755)
	os.MkdirAll(filepath.Join(e.ws, ".claude"), 0o755)
	os.MkdirAll(filepath.Join(e.ws, "docs"), 0o755)
	os.WriteFile(filepath.Join(e.ws, "CLAUDE.md"), []byte("ws"), 0o644)
	for _, rel := range []string{"svc", "platforms/x", "platforms/y"} {
		name := strings.ReplaceAll(rel, "/", "-")
		bare := filepath.Join(tmp, "remote", name+".git")
		run(t, tmp, "init", "-q", "--bare", bare)
		seed := filepath.Join(tmp, "seed", name)
		run(t, tmp, "clone", "-q", bare, seed)
		os.WriteFile(filepath.Join(seed, "README"), []byte(rel), 0o644)
		run(t, seed, "add", ".")
		run(t, seed, "commit", "-q", "-m", "init")
		run(t, seed, "push", "-q", "origin", "master")
		clone := filepath.Join(tmp, "repos", name)
		run(t, tmp, "clone", "-q", bare, clone)
		os.Symlink(clone, filepath.Join(e.ws, filepath.FromSlash(rel)))
		e.remotes[rel], e.clones[rel] = bare, clone
	}
	return e
}

func (e *env) spec(key, branch string, repos ...string) Spec {
	return Spec{Key: key, WorkspacePath: e.ws, CardsDir: e.cards, Branch: branch, Base: "master", Repos: repos}
}

func (e *env) prepare(t *testing.T, sp Spec) string {
	t.Helper()
	dir, err := Prepare(context.Background(), sp)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	return dir
}

func isLink(t *testing.T, p, target string) {
	t.Helper()
	got, err := os.Readlink(p)
	if err != nil || got != target {
		t.Fatalf("%s → %q (%v), want %s", p, got, err, target)
	}
}

func TestPrepareFromOriginBaseAndIdempotent(t *testing.T) {
	e := newEnv(t)
	// A newer origin/master than the local master proves the start point is origin/<base>.
	seed := filepath.Join(e.tmp, "seed", "svc")
	os.WriteFile(filepath.Join(seed, "NEW"), []byte("n"), 0o644)
	run(t, seed, "add", ".")
	run(t, seed, "commit", "-q", "-m", "newer")
	run(t, seed, "push", "-q", "origin", "master")
	run(t, e.clones["svc"], "fetch", "-q")

	dir := e.prepare(t, e.spec("DEMO-1", "feature/DEMO-1-x", "svc"))
	wt := filepath.Join(dir, "svc")
	if got := run(t, wt, "rev-parse", "--abbrev-ref", "HEAD"); got != "feature/DEMO-1-x" {
		t.Fatalf("branch = %s", got)
	}
	if run(t, wt, "rev-parse", "HEAD") != run(t, e.clones["svc"], "rev-parse", "origin/master") {
		t.Fatal("worktree not started from origin/master")
	}
	for _, n := range []string{"CLAUDE.md", ".claude", "docs", "platforms"} {
		isLink(t, filepath.Join(dir, n), filepath.Join(e.ws, n))
	}
	// The real clone keeps its own checkout.
	if got := run(t, e.clones["svc"], "rev-parse", "--abbrev-ref", "HEAD"); got != "master" {
		t.Fatalf("clone moved to %s", got)
	}

	head := run(t, wt, "rev-parse", "HEAD")
	os.WriteFile(filepath.Join(wt, "wip.txt"), []byte("wip"), 0o644)
	e.prepare(t, e.spec("DEMO-1", "feature/DEMO-1-x", "svc"))
	if run(t, wt, "rev-parse", "HEAD") != head {
		t.Fatal("re-run moved HEAD")
	}
	if b, err := os.ReadFile(filepath.Join(wt, "wip.txt")); err != nil || string(b) != "wip" {
		t.Fatal("re-run lost work")
	}

	if _, err := Prepare(context.Background(), e.spec("DEMO-1", "feature/other", "svc")); err == nil ||
		!strings.Contains(err.Error(), "not feature/other") {
		t.Fatalf("branch change err = %v", err)
	}
}

func TestPrepareExistingLocalBranch(t *testing.T) {
	e := newEnv(t)
	run(t, e.clones["svc"], "branch", "feature/DEMO-2", "master")
	run(t, e.clones["svc"], "commit", "-q", "--allow-empty", "-m", "on master")
	dir := e.prepare(t, e.spec("DEMO-2", "feature/DEMO-2", "svc"))
	wt := filepath.Join(dir, "svc")
	if run(t, wt, "rev-parse", "HEAD") != run(t, e.clones["svc"], "rev-parse", "feature/DEMO-2") {
		t.Fatal("worktree not on the existing local branch")
	}
}

func TestPrepareExistingRemoteBranch(t *testing.T) {
	e := newEnv(t)
	seed := filepath.Join(e.tmp, "seed", "svc")
	run(t, seed, "checkout", "-q", "-b", "feature/DEMO-3")
	run(t, seed, "commit", "-q", "--allow-empty", "-m", "remote work")
	run(t, seed, "push", "-q", "origin", "feature/DEMO-3")
	run(t, e.clones["svc"], "fetch", "-q")

	dir := e.prepare(t, e.spec("DEMO-3", "feature/DEMO-3", "svc"))
	wt := filepath.Join(dir, "svc")
	if got := run(t, wt, "rev-parse", "--abbrev-ref", "@{u}"); got != "origin/feature/DEMO-3" {
		t.Fatalf("upstream = %s", got)
	}
	if run(t, wt, "rev-parse", "HEAD") != run(t, seed, "rev-parse", "HEAD") {
		t.Fatal("not on the remote branch tip")
	}
}

func TestPrepareBranchCheckedOutElsewhere(t *testing.T) {
	e := newEnv(t)
	run(t, e.clones["svc"], "checkout", "-q", "-b", "feature/DEMO-4")
	_, err := Prepare(context.Background(), e.spec("DEMO-4", "feature/DEMO-4", "svc"))
	var co *CheckedOutError
	if !errors.As(err, &co) || !samePath(co.Path, e.clones["svc"]) || co.Missing {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "already checked out at") {
		t.Fatalf("message = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(e.cards, "DEMO-4", "svc")); !os.IsNotExist(err) {
		t.Fatalf("card dir entry left behind: %v", err)
	}
}

func TestPrepareGroupDirMirroring(t *testing.T) {
	e := newEnv(t)
	dir := e.prepare(t, e.spec("DEMO-5", "feature/DEMO-5", "platforms/x"))
	if fi, err := os.Lstat(filepath.Join(dir, "platforms")); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("platforms should be a real dir: %v", err)
	}
	if got := run(t, filepath.Join(dir, "platforms", "x"), "rev-parse", "--abbrev-ref", "HEAD"); got != "feature/DEMO-5" {
		t.Fatalf("x branch = %s", got)
	}
	isLink(t, filepath.Join(dir, "platforms", "y"), filepath.Join(e.ws, "platforms", "y"))
	isLink(t, filepath.Join(dir, "svc"), filepath.Join(e.ws, "svc"))

	// Selecting svc later swaps its symlink for a worktree.
	e.prepare(t, e.spec("DEMO-5", "feature/DEMO-5", "platforms/x", "svc"))
	if fi, err := os.Lstat(filepath.Join(dir, "svc", ".git")); err != nil || fi.IsDir() {
		t.Fatalf("svc should be a worktree: %v", err)
	}
	wts, err := List(context.Background(), dir)
	if err != nil || len(wts) != 2 || wts[0].Rel != "platforms/x" || wts[1].Rel != "svc" || wts[0].Branch != "feature/DEMO-5" {
		t.Fatalf("list = %+v %v", wts, err)
	}
}

func TestTwoCardsSideBySide(t *testing.T) {
	e := newEnv(t)
	a := e.prepare(t, e.spec("DEMO-6", "feature/DEMO-6", "svc"))
	b := e.prepare(t, e.spec("DEMO-7", "feature/DEMO-7", "svc"))
	if run(t, filepath.Join(a, "svc"), "rev-parse", "--abbrev-ref", "HEAD") != "feature/DEMO-6" ||
		run(t, filepath.Join(b, "svc"), "rev-parse", "--abbrev-ref", "HEAD") != "feature/DEMO-7" {
		t.Fatal("worktrees not side by side")
	}
}

func commit(t *testing.T, wt string) {
	t.Helper()
	os.WriteFile(filepath.Join(wt, "work.txt"), []byte("w"), 0o644)
	run(t, wt, "add", ".")
	run(t, wt, "commit", "-q", "-m", "work")
}

func cleanup(t *testing.T, dir string) Report {
	t.Helper()
	rep, err := Cleanup(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func TestCleanupKeepsUnsafeWorktrees(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		name, want string
		setup      func(wt string)
	}{
		{"dirty", "uncommitted changes", func(wt string) {
			run(t, wt, "push", "-q", "-u", "origin", "HEAD")
			os.WriteFile(filepath.Join(wt, "untracked"), []byte("x"), 0o644)
		}},
		{"no upstream", "no upstream", func(string) {}},
		{"unpushed", "1 unpushed commit(s)", func(wt string) {
			run(t, wt, "push", "-q", "-u", "origin", "HEAD")
			commit(t, wt)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			key := "DEMO-" + map[string]string{"dirty": "10", "no upstream": "11", "unpushed": "12"}[c.name]
			dir := e.prepare(t, e.spec(key, "feature/"+key, "svc"))
			wt := filepath.Join(dir, "svc")
			c.setup(wt)
			rep := cleanup(t, dir)
			if len(rep.Results) != 1 || rep.Results[0].Removed || !strings.Contains(rep.Results[0].Reason, c.want) {
				t.Fatalf("report = %+v", rep)
			}
			if rep.CardDirRemoved || rep.Kept == "" {
				t.Fatalf("card dir should stay: %+v", rep)
			}
			if _, err := os.Stat(filepath.Join(wt, ".git")); err != nil {
				t.Fatalf("worktree gone: %v", err)
			}
			isLink(t, filepath.Join(dir, "CLAUDE.md"), filepath.Join(e.ws, "CLAUDE.md"))
		})
	}
}

func TestCleanupCleanPushedRemovesCardDir(t *testing.T) {
	e := newEnv(t)
	dir := e.prepare(t, e.spec("DEMO-20", "feature/DEMO-20", "svc", "platforms/x"))
	for _, rel := range []string{"svc", "platforms/x"} {
		wt := filepath.Join(dir, filepath.FromSlash(rel))
		commit(t, wt)
		run(t, wt, "push", "-q", "-u", "origin", "HEAD")
	}
	rep := cleanup(t, dir)
	if len(rep.Results) != 2 || !rep.Results[0].Removed || !rep.Results[1].Removed || !rep.CardDirRemoved {
		t.Fatalf("report = %+v", rep)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("card dir still there: %v", err)
	}
	// Symlink targets survive and the branches stay in the real repo.
	for _, p := range []string{filepath.Join(e.ws, "CLAUDE.md"), filepath.Join(e.ws, "platforms", "y", "README"), filepath.Join(e.clones["svc"], "README")} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("target %s lost: %v", p, err)
		}
	}
	run(t, e.clones["svc"], "rev-parse", "--verify", "feature/DEMO-20")
	if got := run(t, e.clones["svc"], "worktree", "list", "--porcelain"); strings.Contains(got, "DEMO-20") {
		t.Fatalf("worktree still registered: %s", got)
	}
}

func TestCleanupStrayFileKeepsCardDir(t *testing.T) {
	e := newEnv(t)
	dir := e.prepare(t, e.spec("DEMO-21", "feature/DEMO-21", "svc"))
	run(t, filepath.Join(dir, "svc"), "push", "-q", "-u", "origin", "HEAD")
	os.WriteFile(filepath.Join(dir, "notes.md"), []byte("mine"), 0o644)
	rep := cleanup(t, dir)
	if len(rep.Results) != 1 || !rep.Results[0].Removed || rep.CardDirRemoved || !strings.Contains(rep.Kept, "notes.md") {
		t.Fatalf("report = %+v", rep)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "notes.md")); err != nil || string(b) != "mine" {
		t.Fatal("stray file lost")
	}
	isLink(t, filepath.Join(dir, "CLAUDE.md"), filepath.Join(e.ws, "CLAUDE.md"))
}

func TestPrepareRejectsBadInput(t *testing.T) {
	e := newEnv(t)
	for _, sp := range []Spec{
		e.spec("../x", "b", "svc"),
		e.spec("DEMO-1", "", "svc"),
		e.spec("DEMO-1", "b", "../svc"),
		e.spec("DEMO-1", "b", "nope"),
		e.spec("DEMO-1", "b"),
		{Key: "DEMO-1", WorkspacePath: e.ws, CardsDir: filepath.Join(e.ws, "cards"), Branch: "b", Repos: []string{"svc"}},
	} {
		if _, err := Prepare(context.Background(), sp); err == nil {
			t.Errorf("prepare %+v: no error", sp)
		}
	}
}

func TestCleanupIgnoredFiles(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		name   string
		files  []string
		remove bool
		want   string
	}{
		{"env kept", []string{".env"}, false, "1 ignored file(s) outside generated dirs: .env"},
		{"generated only removed", []string{"node_modules/x", "web/dist/app.js", "a/b/.cache/c"}, true, ""},
		{"lists three and counts", []string{"k1.env", "k2.env", "k3.env", "k4.env", "node_modules/y"}, false, "4 ignored file(s) outside generated dirs: k1.env, k2.env, k3.env, …"},
	} {
		t.Run(c.name, func(t *testing.T) {
			key := "DEMO-" + map[string]string{"env kept": "30", "generated only removed": "31", "lists three and counts": "32"}[c.name]
			dir := e.prepare(t, e.spec(key, "feature/"+key, "svc"))
			wt := filepath.Join(dir, "svc")
			os.WriteFile(filepath.Join(wt, ".gitignore"), []byte("*.env\n.env\nnode_modules/\ndist/\n.cache/\n"), 0o644)
			run(t, wt, "add", ".gitignore")
			run(t, wt, "commit", "-q", "-m", "ignore")
			run(t, wt, "push", "-q", "-u", "origin", "HEAD")
			for _, f := range c.files {
				p := filepath.Join(wt, filepath.FromSlash(f))
				os.MkdirAll(filepath.Dir(p), 0o755)
				os.WriteFile(p, []byte("secret"), 0o644)
			}
			rep := cleanup(t, dir)
			if len(rep.Results) != 1 || rep.Results[0].Removed != c.remove || rep.Results[0].Reason != c.want {
				t.Fatalf("report = %+v", rep)
			}
			if !c.remove {
				if b, err := os.ReadFile(filepath.Join(wt, filepath.FromSlash(c.files[0]))); err != nil || string(b) != "secret" {
					t.Fatalf("ignored file lost: %v", err)
				}
			}
		})
	}
}

func TestCleanupUntrackedHiddenByConfig(t *testing.T) {
	e := newEnv(t)
	run(t, e.clones["svc"], "config", "status.showUntrackedFiles", "no")
	dir := e.prepare(t, e.spec("DEMO-33", "feature/DEMO-33", "svc"))
	wt := filepath.Join(dir, "svc")
	run(t, wt, "push", "-q", "-u", "origin", "HEAD")
	os.WriteFile(filepath.Join(wt, "new.go"), []byte("package x"), 0o644)
	rep := cleanup(t, dir)
	if len(rep.Results) != 1 || rep.Results[0].Removed || rep.Results[0].Reason != "uncommitted changes" {
		t.Fatalf("report = %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(wt, "new.go")); err != nil {
		t.Fatalf("untracked file lost: %v", err)
	}
	if wts, _ := List(context.Background(), dir); len(wts) != 1 || !wts[0].Dirty {
		t.Fatalf("list = %+v", wts)
	}
}
