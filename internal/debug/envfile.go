// Package debug holds debug sessions' credential profiles, prompt, reports and bug patterns.
package debug

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"syscall"
)

var (
	ErrNoEnvFile = errors.New("debug env file missing")
	ErrEnvPerm   = errors.New("debug env file must be owned by you and readable by you alone (chmod 600)")
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ReadEnvFile parses KEY=VALUE lines; values are never shell-evaluated and never appear in errors.
func ReadEnvFile(path string) (map[string]string, error) {
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrNoEnvFile, path)
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%w: %s", ErrEnvPerm, path)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return nil, fmt.Errorf("%w: %s", ErrEnvPerm, path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || !envName.MatchString(k) {
			return nil, fmt.Errorf("%s line %d: expected KEY=VALUE", path, n)
		}
		v, err := unquote(strings.TrimSpace(v))
		if err != nil {
			return nil, fmt.Errorf("%s line %d (%s): %w", path, n, k, err)
		}
		out[k] = v
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// unquote strips matching quotes; a double-quoted value understands \" and \\ only.
func unquote(v string) (string, error) {
	if len(v) == 0 || (v[0] != '\'' && v[0] != '"') {
		return v, nil
	}
	q := v[0]
	if len(v) < 2 || v[len(v)-1] != q {
		return "", errors.New("unterminated quote")
	}
	v = v[1 : len(v)-1]
	if q == '\'' {
		return v, nil
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] == '\\' && i+1 < len(v) && (v[i+1] == '"' || v[i+1] == '\\') {
			i++
		}
		b.WriteByte(v[i])
	}
	return b.String(), nil
}

// ProfilePrefix is the variable prefix of a cluster/env profile, e.g. online + prod → ONLINE_PROD_.
func ProfilePrefix(cluster, env string) string {
	up := func(s string) string {
		return strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z':
				return r - 'a' + 'A'
			case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
				return r
			}
			return '_'
		}, s)
	}
	return up(cluster) + "_" + up(env) + "_"
}

// reserved names a profile may not set: they would change how the shell or claude runs.
var reserved = []string{"PATH", "HOME", "SHELL", "USER", "LOGNAME", "TMPDIR", "IFS", "ENV", "ZDOTDIR"}
var reservedPrefixes = []string{"CLAUDE", "DEBUG_", "DYLD_", "LD_", "ANTHROPIC_"}

// Profile picks the profile's variables and strips the prefix, so ONLINE_PROD_HRM_MONGO_URI becomes HRM_MONGO_URI.
func Profile(vars map[string]string, cluster, env string) (map[string]string, error) {
	prefix := ProfilePrefix(cluster, env)
	out := map[string]string{}
	var bad []string
	for k, v := range vars {
		name, ok := strings.CutPrefix(k, prefix)
		if !ok || name == "" {
			continue
		}
		if isReserved(name) || !envName.MatchString(name) {
			bad = append(bad, k)
			continue
		}
		out[name] = v
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return nil, fmt.Errorf("debug env: %s would override a reserved variable", strings.Join(bad, ", "))
	}
	return out, nil
}

func isReserved(name string) bool {
	if slices.Contains(reserved, name) {
		return true
	}
	for _, p := range reservedPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// Names lists the keys of vars, sorted.
func Names(vars map[string]string) []string {
	out := make([]string, 0, len(vars))
	for k := range vars {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
