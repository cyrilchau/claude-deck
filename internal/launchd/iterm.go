package launchd

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// itermScript reads the tmux command and session from argv so neither is ever spliced into the source.
const itermScript = `on run argv
  tell application "iTerm"
    activate
    create window with default profile command ((item 1 of argv) & " -CC attach -t =" & (item 2 of argv))
  end tell
end run
`

// ScriptRunner runs name with args, feeding stdin.
type ScriptRunner func(ctx context.Context, stdin, name string, args ...string) ([]byte, error)

func ExecScriptRunner(ctx context.Context, stdin, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(stdin)
	return cmd.CombinedOutput()
}

// OpenITerm opens an iTerm window attached to session via tmux control mode; tmuxCmd is the absolute tmux path, plus "-L <socket>" when used.
func OpenITerm(ctx context.Context, run ScriptRunner, tmuxCmd, session string) error {
	out, err := run(ctx, itermScript, "osascript", "-", tmuxCmd, session)
	if err != nil {
		return fmt.Errorf("osascript: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
