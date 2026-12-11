package composer

import (
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"claude-deck/internal/workspace"
)

func TestPrompt(t *testing.T) {
	tests := []struct {
		name string
		in   Input
		want string
	}{
		{"empty", Input{Key: "DEMO-1"}, ""},
		{"full", Input{
			Key: "DEMO-1", URL: "https://j/browse/DEMO-1", BaseBranch: "master", Branch: "feature/DEMO-1-x",
			WorkspacePath: "/ws/api", Repos: []string{"platforms/a", "api-specs"},
			ExtraInfo: "  line one\nline two\n", Files: []string{"spec.pdf"},
			Links: []Link{{URL: "https://doc"}, {Label: "Figma", URL: "https://figma"}},
		}, "https://j/browse/DEMO-1\n" +
			"Root branch: master. Ticket branch: feature/DEMO-1-x.\n" +
			"Workspace: /ws/api\n" +
			"Repos in scope: platforms/a, api-specs\n" +
			"Extra context:\nline one\nline two\n" +
			"Knowledge:\n- tasks/DEMO-1/context/spec.pdf\n- https://doc\n- Figma: https://figma"},
		{"worktrees", Input{
			Key: "DEMO-4", Branch: "feature/DEMO-4", Repos: []string{"platforms/a", "svc"}, CardDir: "/cards/DEMO-4",
		}, "Ticket branch: feature/DEMO-4.\n" +
			"Repos in scope: platforms/a, svc\n" +
			"Worktrees (already on feature/DEMO-4): /cards/DEMO-4/platforms/a, /cards/DEMO-4/svc"},
		{"partial", Input{Key: "DEMO-2", URL: "u", Branch: "b", ExtraInfo: "   "},
			"u\nTicket branch: b."},
		{"subtasks", Input{Key: "DEMO-5", URL: "u", Subtasks: []string{"DEMO-6 [BE] api", "DEMO-7 ui"}, Branch: "b"},
			"u\nSub-tasks assigned to me: DEMO-6 [BE] api, DEMO-7 ui\nTicket branch: b."},
		{"links only", Input{Key: "DEMO-3", Links: []Link{{Label: "x", URL: "x"}}},
			"Knowledge:\n- x"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Prompt(tc.in); got != tc.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestLaunchArgs(t *testing.T) {
	settings := `{"autoMemoryDirectory":"` + workspace.MemoryDir("/ws") + `"}`
	got := LaunchArgs(Launch{SessionID: "u-1", Key: "DEMO-1", Summary: "Sửa lỗi", WorkspacePath: "/ws", Prompt: "p", Skill: SavvyFlow})
	want := []string{"claude", "--session-id", "u-1", "-n", "DEMO-1 · Sửa lỗi", "--settings", settings, "/savvy-flow:savvy-flow p"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	got = LaunchArgs(Launch{SessionID: "u-1", Key: "DEMO-1", Prompt: "p"})
	want = []string{"claude", "--session-id", "u-1", "-n", "DEMO-1", "p"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("no workspace got %q", got)
	}
	if got := ResumeArgs("u-1", "/ws", "", "", ""); !reflect.DeepEqual(got, []string{"claude", "--resume", "u-1", "--settings", settings}) {
		t.Fatalf("resume got %q", got)
	}
	if got := ChatArgs("id", "n", "hi", "", "", "", "/ws"); !reflect.DeepEqual(got, []string{"claude", "--session-id", "id", "-n", "n", "--settings", settings, "hi"}) {
		t.Fatalf("chat got %q", got)
	}
	if got := ChatArgs("id", "", "", "plan", "", "", "/ws"); !reflect.DeepEqual(got, []string{"claude", "--session-id", "id", "--permission-mode", "plan", "--settings", settings}) {
		t.Fatalf("unnamed chat got %q", got)
	}
}

func TestPermissionModeArgs(t *testing.T) {
	got := LaunchArgs(Launch{SessionID: "u-1", Key: "DEMO-1", Prompt: "p", PermissionMode: "plan", Skill: SavvyFlow})
	want := []string{"claude", "--session-id", "u-1", "-n", "DEMO-1", "--permission-mode", "plan", "/savvy-flow:savvy-flow p"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("launch got %q", got)
	}
	got = ResumeArgs("u-1", "/ws", "acceptEdits", "", "")
	if len(got) != 7 || got[3] != "--permission-mode" || got[4] != "acceptEdits" || got[5] != "--settings" {
		t.Fatalf("resume got %q", got)
	}
	if got := ChatArgs("id", "n", "hi", "dontAsk", "", "", ""); strings.Join(got, "|") != "claude|--session-id|id|-n|n|--permission-mode|dontAsk|hi" {
		t.Fatalf("chat got %q", got)
	}
	if got := DisplayCommand("", ChatArgs("id", "n", "", "plan", "", "", "")); !strings.Contains(got, "'--permission-mode' 'plan'") {
		t.Fatalf("display got %s", got)
	}
	for _, m := range append([]string{""}, PermissionModes...) {
		if !ValidPermissionMode(m) {
			t.Errorf("%q rejected", m)
		}
	}
	for _, m := range []string{"Plan", "default", "bypass", "plan ", "--plan"} {
		if ValidPermissionMode(m) {
			t.Errorf("%q accepted", m)
		}
	}
}

func TestShellQuote(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", "''"},
		{"abc", "'abc'"},
		{"it's", `'it'\''s'`},
		{"$(rm -rf /)", "'$(rm -rf /)'"},
		{"''", `''\'''\'''`},
	}
	for _, tc := range tests {
		if got := ShellQuote(tc.in); got != tc.want {
			t.Errorf("ShellQuote(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
}

func TestDisplayCommand(t *testing.T) {
	got := DisplayCommand("/Users/x/.claude-main", []string{"claude", "-n", "DEMO-1 · it's"})
	want := `CLAUDE_CONFIG_DIR='/Users/x/.claude-main' 'claude' '-n' 'DEMO-1 · it'\''s'`
	if got != want {
		t.Fatalf("got %s", got)
	}
}

func TestShellQuoteRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("runs sh")
	}
	inputs := []string{
		"", "plain", "it's", `"double"`, "$(echo pwned)", "`id`", "$HOME ${PATH}",
		"line1\nline2\n", "tab\there", `back\slash`, "Đồng bộ dữ liệu — tiếng Việt", "'; echo hi; '", "!!", "*?[a]~",
	}
	for _, in := range inputs {
		// The outer shell parses the quoted word; the inner one receives it as $1.
		out, err := exec.Command("sh", "-c", `sh -c 'printf %s "$1"' _ `+ShellQuote(in)).Output()
		if err != nil {
			t.Fatalf("sh for %q: %v", in, err)
		}
		if string(out) != in {
			t.Errorf("round trip %q -> %q", in, out)
		}
	}
}

func TestModelArgs(t *testing.T) {
	if got := ChatArgs("id", "", "hi", "", "opus", "", ""); strings.Join(got, "|") != "claude|--session-id|id|--model|opus|hi" {
		t.Fatalf("chat model args = %q", got)
	}
	if got := ResumeArgs("id", "", "plan", "haiku", ""); strings.Join(got, "|") != "claude|--resume|id|--permission-mode|plan|--model|haiku" {
		t.Fatalf("resume model args = %q", got)
	}
	if !ValidModel("") || !ValidModel("fable") || ValidModel("gpt-5") {
		t.Fatal("ValidModel")
	}
}

func TestEffortArgs(t *testing.T) {
	if got := ChatArgs("id", "", "hi", "", "opus", "high", ""); strings.Join(got, "|") != "claude|--session-id|id|--model|opus|--effort|high|hi" {
		t.Fatalf("chat effort args = %q", got)
	}
	if got := ResumeArgs("id", "", "", "", "low"); strings.Join(got, "|") != "claude|--resume|id|--effort|low" {
		t.Fatalf("resume effort args = %q", got)
	}
	if !ValidEffort("") || !ValidEffort("xhigh") || ValidEffort("ultra") {
		t.Fatal("ValidEffort")
	}
}

func TestChatArgs(t *testing.T) {
	if got := ChatArgs("id", "w chat 1", "", "", "", "", ""); strings.Join(got, "|") != "claude|--session-id|id|-n|w chat 1" {
		t.Fatalf("idle = %q", got)
	}
	if got := ChatArgs("id", "n", "hi there", "", "", "", ""); len(got) != 6 || got[5] != "hi there" {
		t.Fatalf("message = %q", got)
	}
}

func TestDebugArgs(t *testing.T) {
	got := DebugArgs("id", "hrm test: x", "/ghn-debug go", "plan", "", "", "/ws", "/data/debug")
	j := strings.Join(got, "|")
	if !strings.HasPrefix(j, "claude|--session-id|id|-n|hrm test: x|--permission-mode|plan|--add-dir|/data/debug|--settings|") ||
		got[len(got)-1] != "/ghn-debug go" {
		t.Fatalf("debug args = %q", got)
	}
	r := DebugResumeArgs("conv", "n", "", "", "opus", "", "/d")
	if strings.Join(r, "|") != "claude|--resume|conv|-n|n|--model|opus|--add-dir|/d|--settings|{}" {
		t.Fatalf("resume args = %q", r)
	}
}
