// Package review collects a card's changes per repo with read-only git commands.
package review

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Caps on patch text kept in memory and sent to the UI; vars so tests can shrink them.
var (
	MaxFileBytes  = 200 << 10
	MaxRepoBytes  = 3 << 20
	MaxCommits    = 100
	MaxUntracked  = 500
	binarySniffSz = 8000
)

type Commit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	Author  string `json:"author"`
	Date    string `json:"date"`
}

type File struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath,omitempty"`
	Status    string `json:"status"` // A, M, D or R
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
	Patch     string `json:"patch"`
}

type Repo struct {
	Rel         string   `json:"rel"`
	Path        string   `json:"path"`
	Branch      string   `json:"branch"`
	Base        string   `json:"base"`
	MergeBase   string   `json:"mergeBase"`
	Upstream    string   `json:"upstream,omitempty"` // remote branch the unpushed scope compares against
	Start       string   `json:"start"`
	Ahead       int      `json:"ahead"`
	Behind      int      `json:"behind"`
	Uncommitted bool     `json:"uncommitted"`
	Commits     []Commit `json:"commits"`
	Files       []File   `json:"files"`
	Notes       []string `json:"notes"`
}

// Inspect diffs the ticket branch in dir against baseBranch (origin/<base> when that ref exists).
// unpushed starts the diff where the branch's upstream (origin/<branch>) meets it, never before the merge base.
func Inspect(ctx context.Context, rel, dir, branch, baseBranch string, unpushed bool) Repo {
	r := Repo{Rel: rel, Path: dir, Branch: branch, Commits: []Commit{}, Files: []File{}, Notes: []string{}}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if _, err := git(ctx, dir, "rev-parse", "--is-inside-work-tree"); err != nil {
		r.note("%s is not a git work tree", dir)
		return r
	}
	switch {
	case refExists(ctx, dir, "refs/remotes/origin/"+baseBranch):
		r.Base = "origin/" + baseBranch
	case refExists(ctx, dir, "refs/heads/"+baseBranch):
		r.Base = baseBranch
	default:
		r.Base = baseBranch
		r.note("Base branch %s not found", baseBranch)
		return r
	}
	if branch == "" || !refExists(ctx, dir, "refs/heads/"+branch) {
		r.note("Ticket branch %s does not exist yet", branch)
		return r
	}
	mb, err := git(ctx, dir, "merge-base", r.Base, branch)
	if err != nil {
		r.note("No common ancestor between %s and %s", r.Base, branch)
		return r
	}
	r.MergeBase = mb
	if n, err := git(ctx, dir, "rev-list", "--left-right", "--count", r.Base+"..."+branch); err == nil {
		if f := strings.Fields(n); len(f) == 2 {
			r.Behind, _ = strconv.Atoi(f[0])
			r.Ahead, _ = strconv.Atoi(f[1])
		}
	}
	start, total := mb, r.Ahead
	if unpushed {
		up := upstream(ctx, dir, branch)
		if up == "" {
			r.note("%s has not been pushed; showing the whole branch", branch)
		} else {
			r.Upstream = up
			if s, err := git(ctx, dir, "merge-base", up, branch); err == nil && s != mb {
				if _, err := git(ctx, dir, "merge-base", "--is-ancestor", mb, s); err == nil {
					start = s
					total = 0
					if n, err := git(ctx, dir, "rev-list", "--count", start+".."+branch); err == nil {
						total, _ = strconv.Atoi(n)
					}
				}
			}
		}
	}
	r.Start = start
	from := r.Base
	if start != mb {
		from = start
	}
	r.Commits = commits(ctx, dir, from+".."+branch)
	if total > len(r.Commits) {
		r.note("Showing the latest %d of %d commits", len(r.Commits), total)
	}

	cur, _ := git(ctx, dir, "symbolic-ref", "--short", "-q", "HEAD")
	onTicket := cur == branch
	diffArgs := []string{start}
	if onTicket {
		st, err := git(ctx, dir, "status", "--porcelain", "--untracked-files=all")
		r.Uncommitted = err == nil && st != ""
	} else {
		diffArgs = append(diffArgs, branch)
		r.note("Ticket branch is not checked out in %s; uncommitted changes are not shown", dir)
	}
	stats, err := numstat(ctx, dir, diffArgs)
	if err != nil {
		r.note("%s", err.Error())
		return r
	}
	budget := MaxRepoBytes
	chunks, err := patches(ctx, dir, diffArgs, &budget)
	if err != nil {
		r.note("%s", err.Error())
	}
	if len(chunks) != len(stats) && err == nil {
		r.note("Diff and numstat disagree (%d vs %d files)", len(chunks), len(stats))
	}
	for i, st := range stats {
		f := File{Path: st.path, OldPath: st.oldPath, Additions: st.add, Deletions: st.del, Binary: st.binary, Status: "M"}
		if st.oldPath != "" {
			f.Status = "R"
		}
		if i < len(chunks) {
			c := chunks[i]
			if c.status != "" {
				f.Status = c.status
			}
			f.Patch, f.Truncated = c.text.String(), c.truncated
		} else {
			f.Truncated = true
		}
		r.Files = append(r.Files, f)
	}
	if onTicket {
		r.Files = append(r.Files, untracked(ctx, dir, &budget, &r)...)
	}
	return r
}

// upstream is the remote branch that branch tracks, else origin/<branch> when it exists, else "".
func upstream(ctx context.Context, dir, branch string) string {
	if ref, err := git(ctx, dir, "rev-parse", "--symbolic-full-name", branch+"@{upstream}"); err == nil {
		if name, ok := strings.CutPrefix(ref, "refs/remotes/"); ok {
			return name
		}
	}
	if refExists(ctx, dir, "refs/remotes/origin/"+branch) {
		return "origin/" + branch
	}
	return ""
}

func (r *Repo) note(format string, args ...any) {
	r.Notes = append(r.Notes, fmt.Sprintf(format, args...))
}

// diffFlags pins output that user config could otherwise change (prefixes, quoting, colour, external tools).
var diffFlags = []string{"--no-color", "--no-ext-diff", "--no-textconv", "-M", "--src-prefix=a/", "--dst-prefix=b/"}

func commits(ctx context.Context, dir, rng string) []Commit {
	out, err := git(ctx, dir, "log", "-n", strconv.Itoa(MaxCommits), "--format=%H%x1f%s%x1f%an%x1f%aI", rng, "--")
	list := []Commit{}
	if err != nil || out == "" {
		return list
	}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "\x1f")
		if len(f) == 4 {
			list = append(list, Commit{SHA: f[0], Subject: f[1], Author: f[2], Date: f[3]})
		}
	}
	return list
}

type stat struct {
	path, oldPath string
	add, del      int
	binary        bool
}

// numstat parses `git diff --numstat -z`; a rename is "add\tdel\t\0old\0new\0".
func numstat(ctx context.Context, dir string, rev []string) ([]stat, error) {
	args := append(append([]string{"diff", "--numstat", "-z"}, diffFlags...), rev...)
	out, err := gitRaw(ctx, dir, append(args, "--")...)
	if err != nil {
		return nil, err
	}
	return parseNumstat(out), nil
}

func parseNumstat(out string) []stat {
	var list []stat
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		parts := strings.SplitN(fields[i], "\t", 3)
		if len(parts) != 3 {
			continue
		}
		s := stat{binary: parts[0] == "-" && parts[1] == "-"}
		s.add, _ = strconv.Atoi(parts[0])
		s.del, _ = strconv.Atoi(parts[1])
		if parts[2] == "" {
			if i+2 >= len(fields) {
				break
			}
			s.oldPath, s.path = fields[i+1], fields[i+2]
			i += 2
		} else {
			s.path = parts[2]
		}
		list = append(list, s)
	}
	return list
}

type chunk struct {
	status    string
	text      bytes.Buffer
	truncated bool
	inHeader  bool
}

// patches streams `git diff` and splits it per file, keeping at most MaxFileBytes per file and *budget overall.
func patches(ctx context.Context, dir string, rev []string, budget *int) ([]*chunk, error) {
	// --unified implies --patch, so it must stay out of the numstat call.
	args := append(append([]string{"diff", "--unified=3"}, diffFlags...), rev...)
	cmd := gitCmd(ctx, dir, append(args, "--")...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	chunks, rerr := splitPatch(stdout, budget)
	io.Copy(io.Discard, stdout)
	if err := cmd.Wait(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return chunks, fmt.Errorf("git diff: %s", msg)
	}
	return chunks, rerr
}

// splitPatch splits unified diff output on "diff --git" lines; header lines set each file's status.
func splitPatch(r io.Reader, budget *int) ([]*chunk, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	var list []*chunk
	var cur *chunk
	var line []byte
	tooLong := false
	for {
		frag, err := br.ReadSlice('\n')
		if len(frag) > 0 {
			if !tooLong && len(line)+len(frag) <= MaxFileBytes {
				line = append(line, frag...)
			} else {
				tooLong = true
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if len(line) > 0 || tooLong {
			if bytes.HasPrefix(line, []byte("diff --git ")) {
				cur = &chunk{inHeader: true}
				list = append(list, cur)
			}
			if cur != nil {
				cur.add(line, tooLong, budget)
			}
		}
		line, tooLong = line[:0], false
		if err == io.EOF {
			return list, nil
		}
		if err != nil {
			return list, err
		}
	}
}

func (c *chunk) add(line []byte, tooLong bool, budget *int) {
	if c.inHeader {
		switch {
		case bytes.HasPrefix(line, []byte("@@")), bytes.HasPrefix(line, []byte("Binary files ")), bytes.HasPrefix(line, []byte("GIT binary patch")):
			c.inHeader = false
		case bytes.HasPrefix(line, []byte("new file mode")):
			c.status = "A"
		case bytes.HasPrefix(line, []byte("deleted file mode")):
			c.status = "D"
		case bytes.HasPrefix(line, []byte("rename from ")):
			c.status = "R"
		}
	}
	if c.truncated {
		return
	}
	if tooLong || c.text.Len()+len(line) > MaxFileBytes || len(line) > *budget {
		c.truncated = true
		return
	}
	c.text.Write(line)
	*budget -= len(line)
}

// untracked turns `git ls-files --others --exclude-standard` into added files.
func untracked(ctx context.Context, dir string, budget *int, r *Repo) []File {
	out, err := gitRaw(ctx, dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		r.note("%s", err.Error())
		return nil
	}
	var names []string
	for _, n := range strings.Split(out, "\x00") {
		if n != "" && !strings.HasSuffix(n, "/") {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	if len(names) > MaxUntracked {
		r.note("Showing %d of %d untracked files", MaxUntracked, len(names))
		names = names[:MaxUntracked]
	}
	var files []File
	for _, n := range names {
		files = append(files, untrackedFile(filepath.Join(dir, filepath.FromSlash(n)), n, budget))
	}
	return files
}

func untrackedFile(full, name string, budget *int) File {
	f := File{Path: name, Status: "A"}
	var data []byte
	fi, err := os.Lstat(full)
	switch {
	case err != nil:
		f.Truncated = true
		return f
	case fi.Mode()&os.ModeSymlink != 0:
		target, _ := os.Readlink(full)
		data = []byte(target)
	case !fi.Mode().IsRegular():
		f.Truncated = true
		return f
	default:
		fh, err := os.Open(full)
		if err != nil {
			f.Truncated = true
			return f
		}
		data, _ = io.ReadAll(io.LimitReader(fh, int64(MaxFileBytes)+1))
		if fi.Size() > int64(len(data)) || len(data) > MaxFileBytes {
			f.Truncated = true
			if len(data) > MaxFileBytes {
				data = data[:MaxFileBytes]
			}
			// Count every line, not just the part kept for the patch.
			fh.Seek(0, io.SeekStart)
			f.Additions = countLines(fh)
		}
		fh.Close()
	}
	sniff := data
	if len(sniff) > binarySniffSz {
		sniff = sniff[:binarySniffSz]
	}
	if bytes.IndexByte(sniff, 0) >= 0 {
		f.Binary, f.Truncated, f.Additions = true, false, 0
		return f
	}
	if f.Truncated {
		if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
			data = data[:i+1]
		}
	}
	lines := strings.SplitAfter(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if !f.Truncated {
		f.Additions = len(lines)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n", name, name, name)
	// The '+' prefixes and headers count against the per-file cap too.
	size := b.Len() + 32
	for i, l := range lines {
		if size += len(l) + 1; size > MaxFileBytes {
			lines, f.Truncated = lines[:i], true
			break
		}
	}
	if len(lines) > 0 {
		fmt.Fprintf(&b, "@@ -0,0 +1,%d @@\n", len(lines))
	}
	for _, l := range lines {
		b.WriteByte('+')
		b.WriteString(l)
		if !strings.HasSuffix(l, "\n") {
			b.WriteString("\n\\ No newline at end of file\n")
		}
	}
	if b.Len() > *budget {
		f.Truncated = true
		return f
	}
	*budget -= b.Len()
	f.Patch = b.String()
	return f
}

func countLines(r io.Reader) int {
	n, last := 0, byte('\n')
	buf := make([]byte, 64<<10)
	for {
		k, err := r.Read(buf)
		if k > 0 {
			n += bytes.Count(buf[:k], []byte{'\n'})
			last = buf[k-1]
		}
		if err != nil {
			break
		}
	}
	if last != '\n' {
		n++
	}
	return n
}

func refExists(ctx context.Context, dir, ref string) bool {
	_, err := git(ctx, dir, "show-ref", "--verify", "--quiet", ref)
	return err == nil
}

// gitCmd never takes optional locks, so status/diff do not rewrite the index of the user's repo.
func gitCmd(ctx context.Context, dir string, args ...string) *exec.Cmd {
	full := append([]string{"-C", dir, "-c", "core.quotePath=false", "-c", "diff.noprefix=false"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	return cmd
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := gitRaw(ctx, dir, args...)
	return strings.TrimSpace(out), err
}

func gitRaw(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := gitCmd(ctx, dir, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", args[0], msg)
	}
	return string(out), nil
}
