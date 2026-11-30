package launchd

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlist(t *testing.T) {
	look := func(name string) (string, error) {
		switch name {
		case "tmux":
			return "/opt/homebrew/bin/tmux", nil
		case "git":
			return "/usr/bin/git", nil
		case "claude":
			return "/Users/u/.local/bin/claude", nil
		}
		return "", errors.New("not found")
	}
	jobPath, missing := JobPath(look)
	if len(missing) != 0 {
		t.Fatalf("missing %v", missing)
	}
	if jobPath != "/opt/homebrew/bin:/usr/bin:/Users/u/.local/bin:/bin:/usr/sbin:/sbin" {
		t.Fatalf("PATH %q", jobPath)
	}
	p := PathsFor("/Users/u")
	for _, s := range []string{p.Binary, p.Plist, p.Log} {
		if !filepath.IsAbs(s) {
			t.Fatalf("%q not absolute", s)
		}
	}
	out := string(Plist(p, jobPath))
	for _, want := range []string{
		"<key>Label</key>\n\t<string>vn.ghn.claude-deck</string>",
		"<array>\n\t\t<string>/Users/u/.local/bin/claude-deck</string>\n\t\t<string>serve</string>\n\t</array>",
		"<key>RunAtLoad</key>\n\t<true/>",
		"<key>KeepAlive</key>\n\t<true/>",
		"<key>AbandonProcessGroup</key>\n\t<true/>",
		"<key>ProcessType</key>\n\t<string>Interactive</string>",
		"<key>StandardOutPath</key>\n\t<string>/Users/u/Library/Logs/claude-deck.log</string>",
		"<key>StandardErrorPath</key>\n\t<string>/Users/u/Library/Logs/claude-deck.log</string>",
		"<key>HOME</key>\n\t\t<string>/Users/u</string>",
		"<key>PATH</key>\n\t\t<string>" + jobPath + "</string>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("plist lacks %q:\n%s", want, out)
		}
	}
}

func TestJobPathMissingTool(t *testing.T) {
	jobPath, missing := JobPath(func(name string) (string, error) {
		if name == "tmux" {
			return "/usr/local/bin/tmux", nil
		}
		return "", errors.New("not found")
	})
	if strings.Join(missing, ",") != "git,claude" || jobPath != "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin" {
		t.Fatalf("PATH %q missing %v", jobPath, missing)
	}
}

func TestPlistEscapes(t *testing.T) {
	out := string(Plist(PathsFor("/Users/a&b"), "/x"))
	if !strings.Contains(out, "<string>/Users/a&amp;b</string>") {
		t.Fatalf("not escaped:\n%s", out)
	}
}
