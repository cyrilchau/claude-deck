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
	"strings"
	"time"
)

// Events are the hook events the deck subscribes to.
var Events = []string{"SessionStart", "UserPromptSubmit", "PostToolUse", "Notification", "Stop", "SessionEnd"}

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
	entry := marshal(map[string][]hook{"hooks": {{"command", cmd, true}}})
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
			hooks.set(ev, marshal(append(kept, entry)))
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
	Sync     string
	Port     int
	DryRun   bool
	NoSync   bool
}

func Run(o Options, stdout, stderr io.Writer) error {
	src, err := os.ReadFile(o.Settings)
	exists := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	out, err := Merge(src, Command(o.Port), o.Install)
	if err != nil {
		return err
	}
	if bytes.Equal(src, out) {
		fmt.Fprintf(stdout, "%s: already up to date\n", o.Settings)
		return nil
	}
	if o.DryRun {
		fmt.Fprint(stdout, Diff(o.Settings, string(src), string(out)))
		return nil
	}
	mode := fs.FileMode(0o644)
	if exists {
		if st, err := os.Stat(o.Settings); err == nil {
			mode = st.Mode().Perm()
		}
		bak := o.Settings + ".bak-" + time.Now().Format("20060102-150405")
		if err := os.WriteFile(bak, src, mode); err != nil {
			return fmt.Errorf("backup: %w", err)
		}
		fmt.Fprintf(stdout, "backup: %s\n", bak)
	}
	if err := os.WriteFile(o.Settings, out, mode); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "wrote %s\n", o.Settings)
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
