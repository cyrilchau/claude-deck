package debug

import (
	"path/filepath"
	"strings"
)

// Envs are the environments a debug session can target.
var Envs = []string{"test", "prod"}

func ValidEnv(env string) bool { return env == "test" || env == "prod" }

// Dir is <data>/debug, the one dir outside the workspace a debug session may write to.
func Dir(dataDir string) string { return filepath.Join(dataDir, "debug") }

func PatternsDir(dataDir string) string { return filepath.Join(Dir(dataDir), "patterns") }

func ReportsDir(dataDir string) string { return filepath.Join(Dir(dataDir), "reports") }

// ReportFile is where the session for key writes its report; key is a validated card key.
func ReportFile(dataDir, key string) string { return filepath.Join(ReportsDir(dataDir), key+".md") }

// Input is what a debug prompt is built from; Vars holds variable names only, never values.
type Input struct {
	Service     string
	Cluster     string
	Env         string
	Description string
	Vars        []string
}

// Prompt is the first message of a debug session.
func Prompt(in Input) string {
	var b strings.Builder
	b.WriteString("Debug session. Service: " + in.Service + " (cluster " + in.Cluster + "), env: " + in.Env + ".\n")
	if d := strings.TrimSpace(in.Description); d != "" {
		b.WriteString("Bug:\n" + d + "\n")
	}
	if len(in.Vars) > 0 {
		b.WriteString("Credentials in the environment (use by name, never print values): " + strings.Join(in.Vars, ", ") + "\n")
	} else {
		b.WriteString("No credentials are set for this profile.\n")
	}
	b.WriteString("Known patterns: $DEBUG_PATTERNS_DIR (read INDEX.md first). Write the report to $DEBUG_REPORT_FILE.\n")
	if in.Env == "prod" {
		b.WriteString("Prod is read-only: hand me any write command instead of running it.\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// SessionEnv is the non-secret environment of a debug session.
func SessionEnv(dataDir, key, service, cluster, env string) map[string]string {
	return map[string]string{
		"DEBUG_SERVICE":      service,
		"DEBUG_CLUSTER":      cluster,
		"DEBUG_ENV":          env,
		"DEBUG_PATTERNS_DIR": PatternsDir(dataDir),
		"DEBUG_REPORT_FILE":  ReportFile(dataDir, key),
	}
}
