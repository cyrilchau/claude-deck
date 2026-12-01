package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Events are the hook events the deck subscribes to.
var Events = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "Notification", "Stop", "SessionEnd"}

// matchers limits an event to some tools: PreToolUse is only there to read the plan ExitPlanMode submits.
var matchers = map[string]string{"PreToolUse": "ExitPlanMode"}

// Command is the hook command posting the payload to the deck on port.
func Command(port int) string {
	return fmt.Sprintf(`curl -s -m1 -X POST -H 'Content-Type: application/json' -H "X-Deck: ${CLAUDE_DECK_CARD:-none}" --data-binary @- http://localhost:%d/hook >/dev/null 2>&1 || true`, port)
}

type member struct {
	key string
	val json.RawMessage
}

// object is a JSON object that keeps its key order.
type object []member

func parseObject(b []byte) (object, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("expected a JSON object")
	}
	o := object{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		o = append(o, member{tok.(string), v})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return o, nil
}

func (o object) get(k string) (json.RawMessage, bool) {
	for _, m := range o {
		if m.key == k {
			return m.val, true
		}
	}
	return nil, false
}

func (o *object) set(k string, v json.RawMessage) {
	for i, m := range *o {
		if m.key == k {
			(*o)[i].val = v
			return
		}
	}
	*o = append(*o, member{k, v})
}

func (o *object) del(k string) {
	for i, m := range *o {
		if m.key == k {
			*o = append((*o)[:i], (*o)[i+1:]...)
			return
		}
	}
}

func marshal(v any) json.RawMessage {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(v)
	return bytes.TrimRight(buf.Bytes(), "\n")
}

func (o object) compact() json.RawMessage {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.Write(marshal(m.key))
		buf.WriteByte(':')
		json.Compact(&buf, m.val)
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

// ours reports whether a hook entry is the deck's own.
func ours(entry json.RawMessage) bool {
	var e struct {
		Hooks []struct {
			Command string `json:"command"`
		} `json:"hooks"`
	}
	if json.Unmarshal(entry, &e) != nil {
		return false
	}
	for _, h := range e.Hooks {
		if strings.Contains(h.Command, "/hook") && strings.Contains(h.Command, "X-Deck") {
			return true
		}
	}
	return false
}

// Installed reports whether a settings.json body has the deck's entry for every event it subscribes to.
func Installed(settings []byte) bool {
	top, err := parseObject(settings)
	if err != nil {
		return false
	}
	raw, ok := top.get("hooks")
	if !ok {
		return false
	}
	hooks, err := parseObject(raw)
	if err != nil {
		return false
	}
	for _, ev := range Events {
		var list []json.RawMessage
		raw, ok := hooks.get(ev)
		if !ok || json.Unmarshal(raw, &list) != nil || !slices.ContainsFunc(list, ours) {
			return false
		}
	}
	return true
}

// Merge adds (install) or removes the deck's hook entries in a settings.json body, keeping everything else.
func Merge(src []byte, cmd string, install bool) ([]byte, error) {
	if len(bytes.TrimSpace(src)) == 0 {
		src = []byte("{}")
	}
	top, err := parseObject(src)
	if err != nil {
		return nil, fmt.Errorf("parse settings: %w", err)
	}
	hooks := object{}
	raw, had := top.get("hooks")
	if had {
		if hooks, err = parseObject(raw); err != nil {
			return nil, fmt.Errorf("parse hooks: %w", err)
		}
	}
	type hook struct {
		Type    string `json:"type"`
		Command string `json:"command"`
		Async   bool   `json:"async"`
	}
	entryFor := func(event string) json.RawMessage {
		return marshal(struct {
			Matcher string `json:"matcher,omitempty"`
			Hooks   []hook `json:"hooks"`
		}{matchers[event], []hook{{"command", cmd, true}}})
	}
	strip := func(event string) ([]json.RawMessage, bool, error) {
		raw, ok := hooks.get(event)
		if !ok {
			return nil, false, nil
		}
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, false, fmt.Errorf("hooks.%s: %w", event, err)
		}
		kept := list[:0:0]
		for _, e := range list {
			if !ours(e) {
				kept = append(kept, e)
			}
		}
		return kept, len(kept) != len(list), nil
	}
	if install {
		for _, ev := range Events {
			kept, _, err := strip(ev)
			if err != nil {
				return nil, err
			}
			hooks.set(ev, marshal(append(kept, entryFor(ev))))
		}
	} else {
		removed := false
		for _, m := range append(object{}, hooks...) {
			kept, changed, err := strip(m.key)
			if err != nil {
				return nil, err
			}
			switch {
			case changed && len(kept) == 0:
				hooks.del(m.key)
			case changed:
				hooks.set(m.key, marshal(kept))
			}
			removed = removed || changed
		}
		if !removed {
			return src, nil
		}
	}
	if len(hooks) == 0 {
		top.del("hooks")
	} else {
		top.set("hooks", hooks.compact())
	}
	var out bytes.Buffer
	if err := json.Indent(&out, top.compact(), "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// Options drive `claude-deck hooks install|uninstall`.
type Options struct {
	Install  bool
	Settings string
	// Accounts are other config dirs' settings.json files that get the same entries; a missing one is created on install only.
	Accounts []string
	Sync     string
	Port     int
	DryRun   bool
	NoSync   bool
}

// Run updates the hub settings and every account's, then runs the sync script; the hub may be current while a new account dir is not.
func Run(o Options, stdout, stderr io.Writer) error {
	for _, path := range append([]string{o.Settings}, o.Accounts...) {
		if err := apply(o, path, stdout); err != nil {
			return err
		}
	}
	if o.DryRun {
		return nil
	}
	return runSync(o, stdout, stderr)
}

// apply merges the deck's entries into one settings.json, backing up the old body.
func apply(o Options, path string, stdout io.Writer) error {
	src, err := os.ReadFile(path)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if !exists && !o.Install {
		return nil
	}
	out, err := Merge(src, Command(o.Port), o.Install)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if bytes.Equal(src, out) {
		fmt.Fprintf(stdout, "%s: already up to date\n", path)
		return nil
	}
	if o.DryRun {
		fmt.Fprint(stdout, Diff(path, string(src), string(out)))
		return nil
	}
	target := path
	mode := fs.FileMode(0o644)
	if exists {
		// Writing through a symlinked settings.json must update its target, not replace the link.
		if target, err = filepath.EvalSymlinks(path); err != nil {
			return err
		}
		if st, err := os.Stat(target); err == nil {
			mode = st.Mode().Perm()
		}
		bak, err := writeBackup(path, src, mode)
		if err != nil {
			return fmt.Errorf("backup: %w", err)
		}
		fmt.Fprintf(stdout, "backup: %s\n", bak)
	} else if fi, err := os.Lstat(path); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%s is a dangling symlink", path)
	} else if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := writeAtomic(target, out, mode); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "wrote %s\n", path)
	return nil
}

// runSync runs the optional account sync script (skills, plugins and more, beyond the deck's hooks).
func runSync(o Options, stdout, stderr io.Writer) error {
	if o.NoSync || o.Sync == "" {
		return nil
	}
	if _, err := os.Stat(o.Sync); err != nil {
		fmt.Fprintf(stderr, "sync script %s not found; skipped\n", o.Sync)
		return nil
	}
	cmd := exec.Command(o.Sync)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("sync script: %w", err)
	}
	return nil
}

// writeBackup stores src in a new <path>.bak-<timestamp> file, never overwriting an earlier backup.
func writeBackup(path string, src []byte, mode fs.FileMode) (string, error) {
	stamp := time.Now().Format("20060102-150405.000000000")
	for i := 0; ; i++ {
		bak := path + ".bak-" + stamp
		if i > 0 {
			bak += fmt.Sprintf("-%d", i)
		}
		f, err := os.OpenFile(bak, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := f.Write(src); err != nil {
			f.Close()
			return "", err
		}
		return bak, f.Close()
	}
}

// writeAtomic replaces path via a temp file in the same dir, so a crash never leaves it half written.
func writeAtomic(path string, data []byte, mode fs.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
