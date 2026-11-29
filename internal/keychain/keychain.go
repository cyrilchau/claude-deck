package keychain

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// ErrNotFound means the Keychain has no item for the service (security exit code 44).
var ErrNotFound = errors.New("keychain item not found")

func run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "security", args...)
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if ee.ExitCode() == 44 {
				return "", ErrNotFound
			}
			return "", fmt.Errorf("security %s: exit %d", args[0], ee.ExitCode())
		}
		return "", fmt.Errorf("security %s: %w", args[0], err)
	}
	return string(out), nil
}

// Account returns the item's account attribute (the Jira email).
func Account(ctx context.Context, service string) (string, error) {
	out, err := run(ctx, "find-generic-password", "-s", service)
	if err != nil {
		return "", err
	}
	return parseAccount(out)
}

// Token returns the item's secret. Callers must never log or return it.
func Token(ctx context.Context, service string) (string, error) {
	out, err := run(ctx, "find-generic-password", "-s", service, "-w")
	if err != nil {
		return "", err
	}
	tok := strings.TrimRight(out, "\r\n")
	if tok == "" {
		return "", ErrNotFound
	}
	return tok, nil
}

func parseAccount(out string) (string, error) {
	const prefix = `"acct"<blob>=`
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		rest, ok := strings.CutPrefix(line, prefix)
		if !ok {
			continue
		}
		if rest == "<NULL>" {
			break
		}
		if len(rest) >= 2 && rest[0] == '"' && rest[len(rest)-1] == '"' {
			return rest[1 : len(rest)-1], nil
		}
		// Non-ASCII values print as 0x<hex>  "<escaped>"; take the quoted part.
		if i := strings.Index(rest, `"`); i >= 0 && strings.HasSuffix(rest, `"`) && len(rest) > i+1 {
			return rest[i+1 : len(rest)-1], nil
		}
	}
	return "", errors.New("keychain item has no account (email)")
}
