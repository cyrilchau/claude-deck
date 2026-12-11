package debug

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeEnv(t *testing.T, body string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "debug.env")
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadEnvFile(t *testing.T) {
	p := writeEnv(t, `# comment

export ONLINE_PROD_O2_USER=me@x.com
ONLINE_PROD_O2_PASSWORD='p#ss $(x) "q"'
ALIGNO_TEST_PG_URI="postgres://u:p\"w@h/db"
EMPTY=
`, 0o600)
	vars, err := ReadEnvFile(p)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"ONLINE_PROD_O2_USER":     "me@x.com",
		"ONLINE_PROD_O2_PASSWORD": `p#ss $(x) "q"`,
		"ALIGNO_TEST_PG_URI":      `postgres://u:p"w@h/db`,
		"EMPTY":                   "",
	}
	if len(vars) != len(want) {
		t.Fatalf("vars = %v", vars)
	}
	for k, v := range want {
		if vars[k] != v {
			t.Fatalf("%s = %q, want %q", k, vars[k], v)
		}
	}
}

func TestReadEnvFileRejects(t *testing.T) {
	if _, err := ReadEnvFile(filepath.Join(t.TempDir(), "none")); !errors.Is(err, ErrNoEnvFile) {
		t.Fatalf("missing = %v", err)
	}
	if _, err := ReadEnvFile(writeEnv(t, "A=1\n", 0o644)); !errors.Is(err, ErrEnvPerm) {
		t.Fatalf("0644 = %v", err)
	}
	_, err := ReadEnvFile(writeEnv(t, "A=1\nnot a line secretvalue\n", 0o600))
	if err == nil || !strings.Contains(err.Error(), "line 2") || strings.Contains(err.Error(), "secretvalue") {
		t.Fatalf("bad line = %v", err)
	}
	_, err = ReadEnvFile(writeEnv(t, "A='open secretvalue\n", 0o600))
	if err == nil || strings.Contains(err.Error(), "secretvalue") {
		t.Fatalf("unterminated = %v", err)
	}
}

func TestProfile(t *testing.T) {
	vars := map[string]string{
		"ONLINE_PROD_HRM_MONGO_URI": "prod-uri",
		"ONLINE_PROD_O2_USER":       "u",
		"ONLINE_TEST_HRM_MONGO_URI": "test-uri",
		"ALIGNO_PROD_PG_URI":        "pg",
		"ONLINE_PROD_":              "empty name",
	}
	p, err := Profile(vars, "online", "prod")
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 2 || p["HRM_MONGO_URI"] != "prod-uri" || p["O2_USER"] != "u" {
		t.Fatalf("profile = %v", p)
	}
	if got := Names(p); !slices.Equal(got, []string{"HRM_MONGO_URI", "O2_USER"}) {
		t.Fatalf("names = %v", got)
	}
	if p, _ := Profile(vars, "aligno", "test"); len(p) != 0 {
		t.Fatalf("aligno/test = %v", p)
	}
	for _, k := range []string{"ONLINE_PROD_PATH", "ONLINE_PROD_CLAUDE_CONFIG_DIR", "ONLINE_PROD_DEBUG_ENV", "ONLINE_PROD_DYLD_INSERT_LIBRARIES"} {
		if _, err := Profile(map[string]string{k: "x"}, "online", "prod"); err == nil || !strings.Contains(err.Error(), k) {
			t.Fatalf("%s = %v", k, err)
		}
	}
	if got := ProfilePrefix("my-cluster", "test"); got != "MY_CLUSTER_TEST_" {
		t.Fatalf("prefix = %q", got)
	}
}

func TestPrompt(t *testing.T) {
	got := Prompt(Input{Service: "hrm", Cluster: "online", Env: "prod", Description: "  500 on save\n", Vars: []string{"HRM_MONGO_URI"}})
	for _, want := range []string{"Service: hrm (cluster online), env: prod.", "Bug:\n500 on save", "HRM_MONGO_URI", "$DEBUG_REPORT_FILE", "Prod is read-only"} {
		if !strings.Contains(got, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(Prompt(Input{Env: "test"}), "read-only") {
		t.Fatal("test prompt says read-only")
	}
}

func TestPatterns(t *testing.T) {
	data := t.TempDir()
	clusters := []string{"online", "aligno"}
	doc := `---
title: "Mongo timeout on save"
services: [hrm, eform]
symptoms:
  - context deadline exceeded
  - 'save button spins'
first_seen: 2026-12-01
seen_in: [DEBUG-1]
---
## Dấu hiệu
`
	if err := WritePattern(data, clusters, "online", "mongo-timeout", doc); err != nil {
		t.Fatal(err)
	}
	if err := WritePattern(data, clusters, "aligno", "a-cycle", "no frontmatter"); err != nil {
		t.Fatal(err)
	}
	ps, err := ListPatterns(data, clusters)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[0].Cluster != "aligno" || ps[1].Slug != "mongo-timeout" {
		t.Fatalf("list = %+v", ps)
	}
	p := ps[1]
	if p.Title != "Mongo timeout on save" || !slices.Equal(p.Services, []string{"hrm", "eform"}) ||
		!slices.Equal(p.Symptoms, []string{"context deadline exceeded", "save button spins"}) ||
		p.FirstSeen != "2026-12-01" || !slices.Equal(p.SeenIn, []string{"DEBUG-1"}) {
		t.Fatalf("pattern = %+v", p)
	}
	idx, _ := os.ReadFile(filepath.Join(PatternsDir(data), "INDEX.md"))
	if !strings.Contains(string(idx), "- online · hrm, eform · context deadline exceeded; save button spins → online/mongo-timeout.md") {
		t.Fatalf("index:\n%s", idx)
	}
	if err := DeletePattern(data, clusters, "online", "mongo-timeout"); err != nil {
		t.Fatal(err)
	}
	idx, _ = os.ReadFile(filepath.Join(PatternsDir(data), "INDEX.md"))
	if strings.Contains(string(idx), "mongo-timeout") {
		t.Fatalf("index after delete:\n%s", idx)
	}
	for _, s := range []string{"", "-a", "A", "a/b", "..", strings.Repeat("a", 82)} {
		if ValidSlug(s) {
			t.Fatalf("slug %q accepted", s)
		}
	}
}
