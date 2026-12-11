package debug

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,80}$`)

func ValidSlug(s string) bool { return slugRe.MatchString(s) }

// MaxPattern caps a pattern file written through the API.
const MaxPattern = 256 << 10

// Pattern is a pattern file's frontmatter plus its location.
type Pattern struct {
	Cluster   string   `json:"cluster"`
	Slug      string   `json:"slug"`
	Title     string   `json:"title"`
	Services  []string `json:"services"`
	Symptoms  []string `json:"symptoms"`
	FirstSeen string   `json:"firstSeen"`
	LastSeen  string   `json:"lastSeen"`
	SeenIn    []string `json:"seenIn"`
}

// PatternFile is <patterns>/<cluster>/<slug>.md; both parts must be validated by the caller.
func PatternFile(dataDir, cluster, slug string) string {
	return filepath.Join(PatternsDir(dataDir), cluster, slug+".md")
}

// ListPatterns reads the frontmatter of every pattern of the given clusters, sorted by cluster then slug.
func ListPatterns(dataDir string, clusters []string) ([]Pattern, error) {
	out := []Pattern{}
	for _, c := range clusters {
		entries, err := os.ReadDir(filepath.Join(PatternsDir(dataDir), c))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			slug, ok := strings.CutSuffix(e.Name(), ".md")
			if !ok || e.IsDir() || !ValidSlug(slug) {
				continue
			}
			b, err := os.ReadFile(filepath.Join(PatternsDir(dataDir), c, e.Name()))
			if err != nil {
				return nil, err
			}
			p := ParseFrontmatter(string(b))
			p.Cluster, p.Slug = c, slug
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Cluster != out[j].Cluster {
			return out[i].Cluster < out[j].Cluster
		}
		return out[i].Slug < out[j].Slug
	})
	return out, nil
}

// ParseFrontmatter reads the leading --- block: `key: value`, `key: [a, b]` and `- item` lists.
func ParseFrontmatter(doc string) Pattern {
	var p Pattern
	lines := strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return p
	}
	var list *[]string
	for _, line := range lines[1:] {
		t := strings.TrimSpace(line)
		if t == "---" {
			break
		}
		if item, ok := strings.CutPrefix(t, "- "); ok {
			if list != nil {
				*list = append(*list, unquoteYAML(item))
			}
			continue
		}
		k, v, ok := strings.Cut(t, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		list = nil
		var target *[]string
		switch strings.TrimSpace(k) {
		case "title":
			p.Title = unquoteYAML(v)
		case "first_seen":
			p.FirstSeen = unquoteYAML(v)
		case "last_seen":
			p.LastSeen = unquoteYAML(v)
		case "services":
			target = &p.Services
		case "symptoms":
			target = &p.Symptoms
		case "seen_in":
			target = &p.SeenIn
		}
		if target == nil {
			continue
		}
		if inner, ok := strings.CutPrefix(v, "["); ok {
			for it := range strings.SplitSeq(strings.TrimSuffix(inner, "]"), ",") {
				if it = unquoteYAML(strings.TrimSpace(it)); it != "" {
					*target = append(*target, it)
				}
			}
		} else if v != "" {
			*target = append(*target, unquoteYAML(v))
		} else {
			list = target
		}
	}
	return p
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// WritePattern saves a pattern file and regenerates INDEX.md.
func WritePattern(dataDir string, clusters []string, cluster, slug, doc string) error {
	path := PatternFile(dataDir, cluster, slug)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := writeAtomic(path, []byte(doc)); err != nil {
		return err
	}
	return WriteIndex(dataDir, clusters)
}

// DeletePattern removes a pattern file and regenerates INDEX.md.
func DeletePattern(dataDir string, clusters []string, cluster, slug string) error {
	if err := os.Remove(PatternFile(dataDir, cluster, slug)); err != nil {
		return err
	}
	return WriteIndex(dataDir, clusters)
}

// WriteIndex rewrites INDEX.md: one line per pattern, `cluster · services · symptoms → cluster/slug.md`.
func WriteIndex(dataDir string, clusters []string) error {
	ps, err := ListPatterns(dataDir, clusters)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Debug patterns\n\n")
	for _, p := range ps {
		fmt.Fprintf(&b, "- %s · %s · %s → %s/%s.md\n", p.Cluster, strings.Join(p.Services, ", "),
			strings.Join(p.Symptoms, "; "), p.Cluster, p.Slug)
	}
	if err := os.MkdirAll(PatternsDir(dataDir), 0o700); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(PatternsDir(dataDir), "INDEX.md"), []byte(b.String()))
}

func writeAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
