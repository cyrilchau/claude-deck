package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

var (
	projectKeyRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]+$`)
	numericIDRE  = regexp.MustCompile(`^[0-9]{1,18}$`)
	paraSplitRE  = regexp.MustCompile(`\n[ \t]*\n`)
)

func ValidProjectKey(k string) bool { return projectKeyRE.MatchString(k) }

// ValidID accepts Jira's numeric ids (issue types, transitions).
func ValidID(id string) bool { return numericIDRE.MatchString(id) }

// ValidationError is a 400 from Jira with its user-facing messages and per-field errors.
type ValidationError struct {
	Messages []string          `json:"errorMessages"`
	Fields   map[string]string `json:"errors"`
}

func (e *ValidationError) Error() string {
	parts := append([]string{}, e.Messages...)
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, k+": "+e.Fields[k])
	}
	return "jira: " + strings.Join(parts, "; ")
}

func parseValidation(b []byte) *ValidationError {
	var ve ValidationError
	if json.Unmarshal(b, &ve) != nil || (len(ve.Messages) == 0 && len(ve.Fields) == 0) {
		return nil
	}
	return &ve
}

type Project struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// Projects lists projects the user can create issues in, most recently active first.
func (c *Client) Projects(ctx context.Context) ([]Project, error) {
	q := url.Values{"action": {"create"}, "orderBy": {"lastIssueUpdatedTime"}, "maxResults": {"50"}}
	var resp struct {
		Values []Project `json:"values"`
	}
	if err := c.get(ctx, "/rest/api/3/project/search", q, &resp); err != nil {
		return nil, err
	}
	out := make([]Project, 0, len(resp.Values))
	for _, p := range resp.Values {
		if ValidProjectKey(p.Key) {
			out = append(out, p)
		}
	}
	return out, nil
}

type IssueType struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// IssueTypes returns the non-subtask issue types creatable in project.
func (c *Client) IssueTypes(ctx context.Context, project string) ([]IssueType, error) {
	all, err := c.createMetaTypes(ctx, project)
	if err != nil {
		return nil, err
	}
	out := []IssueType{}
	for _, t := range all {
		if !t.Subtask {
			out = append(out, t.IssueType)
		}
	}
	return out, nil
}

// SubtaskTypeID returns the id of the first sub-task issue type creatable in project.
func (c *Client) SubtaskTypeID(ctx context.Context, project string) (string, error) {
	all, err := c.createMetaTypes(ctx, project)
	if err != nil {
		return "", err
	}
	for _, t := range all {
		if t.Subtask {
			return t.ID, nil
		}
	}
	return "", fmt.Errorf("jira: project %s has no sub-task issue type", project)
}

type metaType struct {
	IssueType
	Subtask bool `json:"subtask"`
}

func (c *Client) createMetaTypes(ctx context.Context, project string) ([]metaType, error) {
	if !ValidProjectKey(project) {
		return nil, fmt.Errorf("jira: invalid project %q", project)
	}
	var resp struct {
		IssueTypes []metaType `json:"issueTypes"`
		Values     []metaType `json:"values"`
	}
	q := url.Values{"maxResults": {"100"}}
	if err := c.get(ctx, "/rest/api/3/issue/createmeta/"+project+"/issuetypes", q, &resp); err != nil {
		return nil, err
	}
	out := []metaType{}
	for _, t := range append(resp.IssueTypes, resp.Values...) {
		if ValidID(t.ID) {
			out = append(out, t)
		}
	}
	return out, nil
}

// TextToADF turns plain text into an ADF doc: blank lines split paragraphs, single newlines become hardBreaks.
func TextToADF(text string) map[string]any {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	content := []any{}
	for _, para := range paraSplitRE.Split(text, -1) {
		para = strings.Trim(para, "\n")
		if strings.TrimSpace(para) == "" {
			continue
		}
		inline := []any{}
		for i, line := range strings.Split(para, "\n") {
			if i > 0 {
				inline = append(inline, map[string]any{"type": "hardBreak"})
			}
			if line != "" {
				inline = append(inline, map[string]any{"type": "text", "text": line})
			}
		}
		content = append(content, map[string]any{"type": "paragraph", "content": inline})
	}
	return map[string]any{"type": "doc", "version": 1, "content": content}
}

type NewIssue struct {
	Project     string
	IssueTypeID string
	Summary     string
	Description string
	AssigneeID  string
	ParentKey   string // set for a sub-task
}

// CreateIssue creates an issue and returns its key.
func (c *Client) CreateIssue(ctx context.Context, n NewIssue) (string, error) {
	if !ValidProjectKey(n.Project) || !ValidID(n.IssueTypeID) || (n.ParentKey != "" && !ValidKey(n.ParentKey)) {
		return "", fmt.Errorf("jira: invalid project, issue type or parent")
	}
	fields := map[string]any{
		"project":   map[string]string{"key": n.Project},
		"issuetype": map[string]string{"id": n.IssueTypeID},
		"summary":   n.Summary,
	}
	if strings.TrimSpace(n.Description) != "" {
		fields["description"] = TextToADF(n.Description)
	}
	if n.ParentKey != "" {
		fields["parent"] = map[string]string{"key": n.ParentKey}
	}
	if n.AssigneeID != "" {
		fields["assignee"] = map[string]string{"accountId": n.AssigneeID}
	}
	var resp struct {
		Key string `json:"key"`
	}
	if err := c.do(ctx, http.MethodPost, "/rest/api/3/issue", nil, map[string]any{"fields": fields}, &resp); err != nil {
		return "", err
	}
	if !ValidKey(resp.Key) {
		return "", fmt.Errorf("jira: unexpected key %q", resp.Key)
	}
	return resp.Key, nil
}

type Transition struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	To   struct {
		Name     string `json:"name"`
		Category string `json:"category"`
	} `json:"to"`
}

func (c *Client) Transitions(ctx context.Context, key string) ([]Transition, error) {
	if !ValidKey(key) {
		return nil, fmt.Errorf("jira: invalid key %q", key)
	}
	var resp struct {
		Transitions []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			To   struct {
				Name           string `json:"name"`
				StatusCategory struct {
					Key string `json:"key"`
				} `json:"statusCategory"`
			} `json:"to"`
		} `json:"transitions"`
	}
	if err := c.get(ctx, "/rest/api/3/issue/"+key+"/transitions", nil, &resp); err != nil {
		return nil, err
	}
	out := []Transition{}
	for _, t := range resp.Transitions {
		if !ValidID(t.ID) {
			continue
		}
		var tr Transition
		tr.ID, tr.Name = t.ID, t.Name
		tr.To.Name, tr.To.Category = t.To.Name, t.To.StatusCategory.Key
		out = append(out, tr)
	}
	return out, nil
}

func (c *Client) Transition(ctx context.Context, key, id string) error {
	if !ValidKey(key) || !ValidID(id) {
		return fmt.Errorf("jira: invalid key or transition")
	}
	body := map[string]any{"transition": map[string]string{"id": id}}
	return c.do(ctx, http.MethodPost, "/rest/api/3/issue/"+key+"/transitions", nil, body, nil)
}
