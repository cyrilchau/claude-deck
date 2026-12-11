package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSlug(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Fix login bug", "fix-login-bug"},
		{"  --Hello,   World!!  ", "hello-world"},
		{"Đồng bộ dữ liệu nhân viên", "dong-bo-du-lieu-nhan-vien"},
		{"Cập nhật thông tin số điện thoại", "cap-nhat-thong-tin-so-dien-thoai"},
		{"ĐẶC BIỆT Ưu tiên", "dac-biet-uu-tien"},
		{"[Ops] Tự động duyệt đơn", "ops-tu-dong-duyet-don"},
		{"", ""},
		{"!!!", ""},
		{"one two three four five six seven eight nine", "one-two-three-four-five-six-seven-eight"},
		{"abcdefghijklmnopqrstuvwxyzabcdefghijklmnopq", "abcdefghijklmnopqrstuvwxyzabcdefghijklmn"},
		{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa bbb", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa bbb", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
	}
	for _, tc := range tests {
		got := Slug(tc.in)
		if got != tc.want {
			t.Errorf("Slug(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if len(got) > maxSlug {
			t.Errorf("Slug(%q) longer than %d", tc.in, maxSlug)
		}
	}
}

func TestBranch(t *testing.T) {
	if got := Branch("feature/<KEY>-<slug>", "DEMO-12", "Sửa lỗi"); got != "feature/DEMO-12-sua-loi" {
		t.Fatalf("got %q", got)
	}
	if got := Branch("feature/<KEY>-<slug>", "DEMO-12", ""); got != "feature/DEMO-12" {
		t.Fatalf("empty slug: got %q", got)
	}
}

func TestMemoryDir(t *testing.T) {
	got := MemoryDir("/Users/x/ws")
	if !strings.HasSuffix(got, "/.claude/projects/-Users-x-ws/memory") {
		t.Fatalf("got %q", got)
	}
}

func TestDiscover(t *testing.T) {
	tmp := t.TempDir()
	real := filepath.Join(tmp, "real")
	root := filepath.Join(tmp, "ws")
	mk := func(p string) {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	repo := func(name string, gitFile bool) string {
		p := filepath.Join(real, name)
		mk(p)
		if gitFile {
			os.WriteFile(filepath.Join(p, ".git"), []byte("gitdir: x\n"), 0o644)
		} else {
			mk(filepath.Join(p, ".git"))
		}
		return p
	}
	link := func(target, at string) {
		mk(filepath.Dir(at))
		if err := os.Symlink(target, at); err != nil {
			t.Fatal(err)
		}
	}
	link(repo("a", false), filepath.Join(root, "a"))
	link(repo("b", true), filepath.Join(root, "platforms", "b"))
	link(repo("c", false), filepath.Join(root, "g1", "g2", "c"))
	link(repo("d", false), filepath.Join(root, "g1", "g2", "g3", "d"))
	link(repo("e", false), filepath.Join(root, "docs", "e"))
	link(repo("f", false), filepath.Join(root, ".claude", "f"))
	link(repo("g", false), filepath.Join(root, "node_modules", "g"))
	mk(filepath.Join(real, "plain"))
	link(filepath.Join(real, "plain"), filepath.Join(root, "plain"))
	link(filepath.Join(real, "missing"), filepath.Join(root, "broken"))
	os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("x"), 0o644)

	repos, err := Discover(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, r := range repos {
		rels = append(rels, r.Rel)
		if r.DefaultBranch != "master" {
			t.Errorf("%s default branch = %q", r.Rel, r.DefaultBranch)
		}
	}
	want := []string{"a", "g1/g2/c", "platforms/b"}
	if !reflect.DeepEqual(rels, want) {
		t.Fatalf("rels = %v, want %v", rels, want)
	}
	wantB, _ := filepath.EvalSymlinks(filepath.Join(real, "b"))
	if repos[2].Name != "b" || repos[2].RealPath != wantB {
		t.Fatalf("repo b = %+v", repos[2])
	}
}

func TestDefaultBranchFromOrigin(t *testing.T) {
	if testing.Short() {
		t.Skip("needs git")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q", "-b", "master")
	run("commit", "-q", "--allow-empty", "-m", "init")
	run("update-ref", "refs/remotes/origin/main", "HEAD")
	run("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	if got := defaultBranch(context.Background(), dir); got != "main" {
		t.Fatalf("got %q", got)
	}

	// origin/HEAD left pointing at a branch the remote dropped.
	run("update-ref", "-d", "refs/remotes/origin/main")
	if got := defaultBranch(context.Background(), dir); got != "master" {
		t.Fatalf("stale origin/HEAD got %q", got)
	}
}
