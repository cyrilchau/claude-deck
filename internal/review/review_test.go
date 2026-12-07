package review

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fixture returns a clone of a bare origin whose master holds a.txt and big.txt.
func fixture(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("needs git")
	}
	tmp := t.TempDir()
	cfg := filepath.Join(tmp, "gitconfig")
	write(t, cfg, "[user]\n\tname = t\n\temail = t@t\n[init]\n\tdefaultBranch = master\n")
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	bare, clone := filepath.Join(tmp, "o.git"), filepath.Join(tmp, "repo")
	gitT(t, tmp, "init", "-q", "--bare", bare)
	gitT(t, tmp, "clone", "-q", bare, clone)
	write(t, filepath.Join(clone, "a.txt"), "one\ntwo\nthree\n")
	var big strings.Builder
	for i := 0; i < 50; i++ {
		big.WriteString("line of the big file that will be renamed\n")
	}
	write(t, filepath.Join(clone, "big.txt"), big.String())
	gitT(t, clone, "add", ".")
	gitT(t, clone, "commit", "-q", "-m", "init")
	gitT(t, clone, "push", "-q", "origin", "master")
	return clone
}

func byPath(r Repo) map[string]File {
	m := map[string]File{}
	for _, f := range r.Files {
		m[f.Path] = f
	}
	return m
}

func TestInspectWorktree(t *testing.T) {
	clone := fixture(t)
	wt := filepath.Join(filepath.Dir(clone), "cards", "DEMO-1", "repo")
	gitT(t, clone, "worktree", "add", "-q", "--no-track", "-b", "feature/DEMO-1", wt, "origin/master")
	write(t, filepath.Join(wt, "src", "new.go"), "package src\n")
	gitT(t, wt, "add", ".")
	gitT(t, wt, "commit", "-q", "-m", "add new.go")
	write(t, filepath.Join(wt, "a.txt"), "one\nTWO\nthree\n\tindented\tline\n")
	write(t, filepath.Join(wt, "notes.md"), "untracked\nfile")

	r := Inspect(context.Background(), "repo", wt, "feature/DEMO-1", "master", time.Time{})
	if r.Base != "origin/master" || r.Ahead != 1 || r.Behind != 0 || !r.Uncommitted || r.MergeBase == "" {
		t.Fatalf("summary %+v", r)
	}
	if len(r.Commits) != 1 || r.Commits[0].Subject != "add new.go" || r.Commits[0].Author != "t" {
		t.Fatalf("commits %+v", r.Commits)
	}
	if len(r.Notes) != 0 {
		t.Fatalf("notes %v", r.Notes)
	}
	files := byPath(r)
	if len(files) != 3 {
		t.Fatalf("files %+v", r.Files)
	}
	if f := files["src/new.go"]; f.Status != "A" || f.Additions != 1 || !strings.Contains(f.Patch, "+package src") {
		t.Fatalf("committed file %+v", f)
	}
	if f := files["a.txt"]; f.Status != "M" || f.Additions != 2 || f.Deletions != 1 ||
		!strings.Contains(f.Patch, "-two\n+TWO\n") || !strings.HasPrefix(f.Patch, "diff --git a/a.txt b/a.txt\n") {
		t.Fatalf("modified file %+v", f)
	}
	if f := files["notes.md"]; f.Status != "A" || f.Additions != 2 ||
		!strings.Contains(f.Patch, "@@ -0,0 +1,2 @@\n+untracked\n+file\n\\ No newline at end of file\n") {
		t.Fatalf("untracked file %+v", f)
	}
}

func TestInspectNotCheckedOut(t *testing.T) {
	clone := fixture(t)
	gitT(t, clone, "checkout", "-q", "-b", "feature/DEMO-2")
	write(t, filepath.Join(clone, "a.txt"), "one\ntwo\nthree\nfour\n")
	gitT(t, clone, "commit", "-q", "-am", "four")
	gitT(t, clone, "checkout", "-q", "master")
	write(t, filepath.Join(clone, "big.txt"), "dirty\n")
	write(t, filepath.Join(clone, "u.txt"), "untracked\n")

	r := Inspect(context.Background(), "repo", clone, "feature/DEMO-2", "master", time.Time{})
	if r.Uncommitted || len(r.Files) != 1 || r.Files[0].Path != "a.txt" || r.Files[0].Additions != 1 {
		t.Fatalf("files %+v", r)
	}
	if len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "Ticket branch is not checked out in "+clone) {
		t.Fatalf("notes %v", r.Notes)
	}
}

func TestInspectMissingBranch(t *testing.T) {
	clone := fixture(t)
	r := Inspect(context.Background(), "repo", clone, "feature/DEMO-3", "master", time.Time{})
	if len(r.Files) != 0 || len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "feature/DEMO-3 does not exist") {
		t.Fatalf("%+v", r)
	}
	r = Inspect(context.Background(), "repo", clone, "master", "develop", time.Time{})
	if len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "Base branch develop not found") {
		t.Fatalf("%+v", r)
	}
}

func TestInspectRenameBinaryTruncation(t *testing.T) {
	clone := fixture(t)
	gitT(t, clone, "checkout", "-q", "-b", "feature/DEMO-4")
	gitT(t, clone, "mv", "big.txt", "moved.txt")
	os.WriteFile(filepath.Join(clone, "img.bin"), []byte{0x89, 'P', 'N', 'G', 0, 1, 2, 3}, 0o644)
	write(t, filepath.Join(clone, "huge.txt"), strings.Repeat("0123456789\n", 200))
	gitT(t, clone, "add", ".")
	gitT(t, clone, "commit", "-q", "-m", "rename, binary, huge")
	os.WriteFile(filepath.Join(clone, "untracked.bin"), []byte{0, 0, 0}, 0o644)
	write(t, filepath.Join(clone, "untracked-huge.txt"), strings.Repeat("abcdefghij\n", 200))

	old := MaxFileBytes
	MaxFileBytes = 1000
	t.Cleanup(func() { MaxFileBytes = old })
	r := Inspect(context.Background(), "repo", clone, "feature/DEMO-4", "master", time.Time{})
	files := byPath(r)
	if f := files["moved.txt"]; f.Status != "R" || f.OldPath != "big.txt" || f.Additions != 0 || f.Deletions != 0 {
		t.Fatalf("rename %+v", f)
	}
	if f := files["img.bin"]; !f.Binary || f.Status != "A" {
		t.Fatalf("binary %+v", f)
	}
	if f := files["huge.txt"]; !f.Truncated || f.Additions != 200 || len(f.Patch) > MaxFileBytes || !strings.Contains(f.Patch, "@@") {
		t.Fatalf("huge %+v (patch %d bytes)", f, len(f.Patch))
	}
	if f := files["untracked.bin"]; !f.Binary || f.Patch != "" {
		t.Fatalf("untracked binary %+v", f)
	}
	if f := files["untracked-huge.txt"]; !f.Truncated || f.Additions != 200 || len(f.Patch) > MaxFileBytes {
		t.Fatalf("untracked huge %+v", f)
	}

	oldRepo := MaxRepoBytes
	MaxRepoBytes = 300
	t.Cleanup(func() { MaxRepoBytes = oldRepo })
	r = Inspect(context.Background(), "repo", clone, "feature/DEMO-4", "master", time.Time{})
	total, truncated := 0, 0
	for _, f := range r.Files {
		total += len(f.Patch)
		if f.Truncated {
			truncated++
		}
	}
	if total > MaxRepoBytes || truncated == 0 || len(r.Files) != 5 {
		t.Fatalf("repo cap: %d bytes, %d truncated, %d files", total, truncated, len(r.Files))
	}
}

func TestSplitPatch(t *testing.T) {
	in := "diff --git a/x.go b/x.go\nindex 1..2 100644\n--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-a\n+b\n" +
		"diff --git a/n b/n\nnew file mode 100644\n--- /dev/null\n+++ b/n\n@@ -0,0 +1 @@\n+diff --git not a header\n" +
		"diff --git a/d b/d\ndeleted file mode 100644\nBinary files a/d and /dev/null differ\n" +
		"diff --git a/o b/r\nsimilarity index 100%\nrename from o\nrename to r\n"
	budget := 1 << 20
	chunks, err := splitPatch(strings.NewReader(in), &budget)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 4 {
		t.Fatalf("%d chunks", len(chunks))
	}
	want := []string{"", "A", "D", "R"}
	for i, c := range chunks {
		if c.status != want[i] || !strings.HasPrefix(c.text.String(), "diff --git ") {
			t.Fatalf("chunk %d: %q %q", i, c.status, c.text.String())
		}
	}
	if !strings.HasSuffix(chunks[0].text.String(), "-a\n+b\n") || !strings.Contains(chunks[1].text.String(), "+diff --git not a header\n") {
		t.Fatalf("content: %q / %q", chunks[0].text.String(), chunks[1].text.String())
	}
	if budget != 1<<20-len(in) {
		t.Fatalf("budget %d", budget)
	}
}

func TestParseNumstat(t *testing.T) {
	got := parseNumstat("1\t2\ta b.txt\x00-\t-\timg.bin\x000\t0\t\x00old.txt\x00new.txt\x00")
	if len(got) != 3 || got[0].path != "a b.txt" || got[0].add != 1 || got[0].del != 2 ||
		!got[1].binary || got[2].oldPath != "old.txt" || got[2].path != "new.txt" {
		t.Fatalf("%+v", got)
	}
}

func TestInspectSince(t *testing.T) {
	clone := fixture(t)
	gitT(t, clone, "checkout", "-q", "-b", "feature/S")
	write(t, filepath.Join(clone, "old.go"), "package a\n")
	gitT(t, clone, "add", ".")
	gitT(t, clone, "commit", "-q", "-m", "before the session")
	later := time.Now().Add(2 * time.Hour)
	write(t, filepath.Join(clone, "new.go"), "package a\n")
	gitT(t, clone, "add", ".")
	cmd := exec.Command("git", "-C", clone, "commit", "-q", "-m", "in the session")
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+later.Format(time.RFC3339))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	write(t, filepath.Join(clone, "a.txt"), "one\nTWO\nthree\n")

	r := Inspect(context.Background(), "repo", clone, "feature/S", "master", time.Now().Add(time.Hour))
	files := byPath(r)
	if r.Ahead != 2 || r.Since == "" || r.Start == r.MergeBase || len(r.Commits) != 1 || r.Commits[0].Subject != "in the session" ||
		len(files) != 2 || files["new.go"].Status != "A" || files["a.txt"].Status != "M" {
		t.Fatalf("session %+v", r)
	}

	r = Inspect(context.Background(), "repo", clone, "feature/S", "master", time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC))
	if r.Start != r.MergeBase || len(r.Commits) != 2 || len(r.Files) != 3 {
		t.Fatalf("since before the merge base %+v", r)
	}
}
