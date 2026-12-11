package composer

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"claude-deck/internal/workspace"
)

type Link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type Input struct {
	Key, URL, BaseBranch, Branch, WorkspacePath string
	Subtasks                                    []string // "KEY summary" of the user's own sub-tasks
	Repos                                       []string
	CardDir                                     string // set when the repos run as worktrees in the card dir
	ExtraInfo                                   string
	Files                                       []string // base names under tasks/<KEY>/context/
	Links                                       []Link
}

// Prompt builds the default prompt template, omitting empty sections.
func Prompt(in Input) string {
	var lines []string
	add := func(s string) {
		if s != "" {
			lines = append(lines, s)
		}
	}
	add(strings.TrimSpace(in.URL))
	if len(in.Subtasks) > 0 {
		add("Sub-tasks assigned to me: " + strings.Join(in.Subtasks, ", "))
	}
	var br []string
	if in.BaseBranch != "" {
		br = append(br, "Root branch: "+in.BaseBranch+".")
	}
	if in.Branch != "" {
		br = append(br, "Ticket branch: "+in.Branch+".")
	}
	add(strings.Join(br, " "))
	if in.WorkspacePath != "" {
		add("Workspace: " + in.WorkspacePath)
	}
	if len(in.Repos) > 0 {
		add("Repos in scope: " + strings.Join(in.Repos, ", "))
		if in.CardDir != "" {
			wts := make([]string, len(in.Repos))
			for i, r := range in.Repos {
				wts[i] = filepath.Join(in.CardDir, filepath.FromSlash(r))
			}
			add("Worktrees (already on " + in.Branch + "): " + strings.Join(wts, ", "))
		}
	}
	if extra := strings.TrimSpace(in.ExtraInfo); extra != "" {
		add("Extra context:\n" + extra)
	}
	var kn []string
	for _, f := range in.Files {
		kn = append(kn, "- tasks/"+in.Key+"/context/"+f)
	}
	for _, l := range in.Links {
		if l.Label != "" && l.Label != l.URL {
			kn = append(kn, "- "+l.Label+": "+l.URL)
		} else {
			kn = append(kn, "- "+l.URL)
		}
	}
	if len(kn) > 0 {
		add("Knowledge:\n" + strings.Join(kn, "\n"))
	}
	return strings.Join(lines, "\n")
}

// PermissionModes are the values `claude --permission-mode` accepts.
var PermissionModes = []string{"acceptEdits", "auto", "bypassPermissions", "manual", "dontAsk", "plan"}

// ValidPermissionMode accepts "" (account default) or one of PermissionModes.
func ValidPermissionMode(m string) bool {
	return m == "" || slices.Contains(PermissionModes, m)
}

// Models are the `claude --model` aliases the deck offers; each follows the latest model of its line.
var Models = []string{"fable", "opus", "sonnet", "haiku"}

// ValidModel accepts "" (account default) or one of Models.
func ValidModel(m string) bool {
	return m == "" || slices.Contains(Models, m)
}

// Efforts are the `claude --effort` levels.
var Efforts = []string{"low", "medium", "high", "xhigh", "max"}

// ValidEffort accepts "" (account default) or one of Efforts.
func ValidEffort(e string) bool {
	return e == "" || slices.Contains(Efforts, e)
}

func effortArgs(effort string) []string {
	if effort == "" {
		return nil
	}
	return []string{"--effort", effort}
}

func modelArgs(model string) []string {
	if model == "" {
		return nil
	}
	return []string{"--model", model}
}

func permissionArgs(mode string) []string {
	if mode == "" {
		return nil
	}
	return []string{"--permission-mode", mode}
}

// SavvyFlow is the skill a ticket prompt starts with when the account has the savvy-flow plugin.
const SavvyFlow = "/savvy-flow:savvy-flow"

type Launch struct {
	SessionID, Key, Summary, WorkspacePath, Prompt, PermissionMode string
	// Skill prefixes the prompt; empty sends the prompt alone.
	Skill string
}

// LaunchArgs is the argv for a new interactive claude session.
func LaunchArgs(l Launch) []string {
	name := l.Key
	if l.Summary != "" {
		name += " · " + l.Summary
	}
	args := []string{"claude", "--session-id", l.SessionID, "-n", name}
	args = append(args, permissionArgs(l.PermissionMode)...)
	args = append(args, memorySettings(l.WorkspacePath)...)
	if l.Skill == "" {
		return append(args, l.Prompt)
	}
	return append(args, l.Skill+" "+l.Prompt)
}

// ChatArgs is the argv for a ticket-free chat in the workspace; an empty message starts claude at its prompt.
// An empty name leaves out -n, so Claude Code titles the conversation itself.
func ChatArgs(sessionID, name, message, permissionMode, model, effort, workspacePath string) []string {
	args := []string{"claude", "--session-id", sessionID}
	if name != "" {
		args = append(args, "-n", name)
	}
	args = append(args, permissionArgs(permissionMode)...)
	args = append(args, modelArgs(model)...)
	args = append(args, effortArgs(effort)...)
	args = append(args, memorySettings(workspacePath)...)
	if message != "" {
		args = append(args, message)
	}
	return args
}

// DebugArgs is ChatArgs plus --add-dir for the debug dir. --add-dir is variadic, so a single-value
// flag (--settings) must follow it or claude would read the message as another directory.
func DebugArgs(sessionID, name, message, permissionMode, model, effort, workspacePath, addDir string) []string {
	args := []string{"claude", "--session-id", sessionID, "-n", name}
	args = append(args, permissionArgs(permissionMode)...)
	args = append(args, modelArgs(model)...)
	args = append(args, effortArgs(effort)...)
	args = append(args, "--add-dir", addDir)
	args = append(args, debugSettings(workspacePath)...)
	return append(args, message)
}

// DebugResumeArgs is ResumeArgs plus --add-dir for the debug dir.
func DebugResumeArgs(id, name, workspacePath, permissionMode, model, effort, addDir string) []string {
	args := append([]string{"claude", "--resume", id, "-n", name}, permissionArgs(permissionMode)...)
	args = append(args, modelArgs(model)...)
	args = append(args, effortArgs(effort)...)
	args = append(args, "--add-dir", addDir)
	return append(args, debugSettings(workspacePath)...)
}

// debugSettings always yields --settings, which closes the variadic --add-dir before it.
func debugSettings(workspacePath string) []string {
	if s := memorySettings(workspacePath); s != nil {
		return s
	}
	return []string{"--settings", "{}"}
}

// ResumeArgs is the argv resuming session id in the same cwd.
func ResumeArgs(id, workspacePath, permissionMode, model, effort string) []string {
	args := append([]string{"claude", "--resume", id}, permissionArgs(permissionMode)...)
	args = append(args, modelArgs(model)...)
	args = append(args, effortArgs(effort)...)
	return append(args, memorySettings(workspacePath)...)
}

// memorySettings names the workspace's real memory dir: account config dirs reach it through a
// symlink into ~/.claude, and writing through that link makes Claude Code ask for permission.
func memorySettings(workspacePath string) []string {
	if workspacePath == "" {
		return nil
	}
	b, _ := json.Marshal(map[string]string{"autoMemoryDirectory": workspace.MemoryDir(workspacePath)})
	return []string{"--settings", string(b)}
}

// ShellQuote single-quotes s for POSIX shells.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// DisplayCommand renders argv with the account env prefix, every word quoted.
func DisplayCommand(configDir string, argv []string) string {
	parts := make([]string, 0, len(argv)+1)
	if configDir != "" {
		parts = append(parts, "CLAUDE_CONFIG_DIR="+ShellQuote(configDir))
	}
	for _, a := range argv {
		parts = append(parts, ShellQuote(a))
	}
	return strings.Join(parts, " ")
}
