package jira

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

var keyRE = regexp.MustCompile(`^[A-Z][A-Z0-9_]+-[0-9]+$`)

func ValidKey(k string) bool { return keyRE.MatchString(k) }

// ErrUnauthorized is returned on HTTP 401 (bad or revoked token).
var ErrUnauthorized = errors.New("jira: unauthorized")

// APIError carries the status and a trimmed body; it never includes request headers.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return fmt.Sprintf("jira: HTTP %d: %s", e.Status, e.Body) }

type Client struct {
	baseURL    string
	email      string
	token      string
	http       *http.Client
	maxPerPage int
}

func New(baseURL, email, token string) *Client {
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		email:      email,
		token:      token,
		http:       &http.Client{Timeout: 15 * time.Second},
		maxPerPage: 100,
	}
}

func (c *Client) BrowseURL(key string) string { return c.baseURL + "/browse/" + key }

// gatewayRoot hosts scoped API tokens, which the site URL rejects with 401.
var gatewayRoot = "https://api.atlassian.com"

// apiBases caches the working API base per site URL for the life of the process.
var apiBases sync.Map

func (c *Client) apiBase() string {
	if b, ok := apiBases.Load(c.baseURL); ok {
		return b.(string)
	}
	return c.baseURL
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	return c.do(ctx, http.MethodGet, path, q, nil, out)
}

// do sends a request, retrying once through the API gateway when the site URL answers 401.
func (c *Client) do(ctx context.Context, method, path string, q url.Values, body, out any) error {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = b
	}
	base := c.apiBase()
	err := c.doFrom(ctx, base, method, path, q, payload, out)
	if !errors.Is(err, ErrUnauthorized) || base != c.baseURL {
		return err
	}
	gw, gerr := c.gatewayBase(ctx)
	if gerr != nil {
		return ErrUnauthorized
	}
	err = c.doFrom(ctx, gw, method, path, q, payload, out)
	if !errors.Is(err, ErrUnauthorized) {
		apiBases.Store(c.baseURL, gw)
	}
	return err
}

// gatewayBase resolves the site's cloudId from the public tenant_info endpoint.
func (c *Client) gatewayBase(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/_edge/tenant_info", nil)
	if err != nil {
		return "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("jira: tenant_info HTTP %d", resp.StatusCode)
	}
	var ti struct {
		CloudID string `json:"cloudId"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&ti); err != nil {
		return "", err
	}
	if ti.CloudID == "" || strings.ContainsAny(ti.CloudID, "/?#") {
		return "", errors.New("jira: no cloudId")
	}
	return gatewayRoot + "/ex/jira/" + ti.CloudID, nil
}

func (c *Client) doFrom(ctx context.Context, base, method, path string, q url.Values, payload []byte, out any) error {
	u := base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if payload != nil {
		rd = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.email, c.token)
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// *url.Error includes only method and URL, never headers.
		return fmt.Errorf("jira: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if resp.StatusCode == http.StatusBadRequest {
			if ve := parseValidation(b); ve != nil {
				return ve
			}
		}
		if len(b) > 512 {
			b = b[:512]
		}
		return &APIError{Status: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

type User struct {
	AccountID    string `json:"accountId"`
	EmailAddress string `json:"emailAddress"`
	DisplayName  string `json:"displayName"`
}

func (c *Client) Myself(ctx context.Context) (*User, error) {
	var u User
	if err := c.get(ctx, "/rest/api/3/myself", nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

type named struct {
	Name string `json:"name"`
}

type Fields struct {
	Summary string `json:"summary"`
	Status  struct {
		Name           string `json:"name"`
		StatusCategory struct {
			Key  string `json:"key"`
			Name string `json:"name"`
		} `json:"statusCategory"`
	} `json:"status"`
	IssueType struct {
		Name           string `json:"name"`
		Subtask        bool   `json:"subtask"`
		HierarchyLevel int    `json:"hierarchyLevel"`
	} `json:"issuetype"`
	Parent  *Parent `json:"parent"`
	Project struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	} `json:"project"`
	Updated     string          `json:"updated"`
	Priority    *named          `json:"priority"`
	Description json.RawMessage `json:"description"`
	// Subtasks is every sub-task of the issue; only Issue() asks for it.
	Subtasks []Parent `json:"subtasks"`
}

type Parent struct {
	Key    string `json:"key"`
	Fields struct {
		Summary string `json:"summary"`
		Status  struct {
			Name           string `json:"name"`
			StatusCategory struct {
				Key string `json:"key"`
			} `json:"statusCategory"`
		} `json:"status"`
	} `json:"fields"`
}

type Issue struct {
	Key    string `json:"key"`
	Fields Fields `json:"fields"`
	raw    map[string]json.RawMessage
}

func (is *Issue) UnmarshalJSON(b []byte) error {
	var v struct {
		Key    string          `json:"key"`
		Fields json.RawMessage `json:"fields"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	is.Key = v.Key
	if len(v.Fields) == 0 || string(v.Fields) == "null" {
		return nil
	}
	if err := json.Unmarshal(v.Fields, &is.Fields); err != nil {
		return err
	}
	return json.Unmarshal(v.Fields, &is.raw)
}

// Standard is a work item executed as one unit: not a sub-task, not an epic.
func (is Issue) Standard() bool {
	return !is.IsSubtask() && is.Fields.IssueType.HierarchyLevel == 0
}

func (is Issue) IsSubtask() bool {
	return is.Fields.IssueType.Subtask || is.Fields.IssueType.HierarchyLevel < 0
}

type Sprint struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
}

// Sprints decodes the sprint custom field; malformed values read as none.
func (is Issue) Sprints(field string) []Sprint {
	var out []Sprint
	if raw, ok := is.raw[field]; ok {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

const (
	searchFields        = "summary,status,issuetype,project,updated,priority"
	defaultSprintField  = "customfield_10020"
	greenhopperSprintID = "com.pyxis.greenhopper.jira:gh-sprint"
)

var sprintFields sync.Map

// SprintField finds the sprint custom field id once per site, falling back to customfield_10020.
func (c *Client) SprintField(ctx context.Context) string {
	if f, ok := sprintFields.Load(c.baseURL); ok {
		return f.(string)
	}
	var fields []struct {
		ID     string `json:"id"`
		Schema struct {
			Custom string `json:"custom"`
		} `json:"schema"`
	}
	if err := c.get(ctx, "/rest/api/3/field", nil, &fields); err != nil {
		return defaultSprintField
	}
	id := defaultSprintField
	for _, f := range fields {
		if f.Schema.Custom == greenhopperSprintID && f.ID != "" {
			id = f.ID
			break
		}
	}
	sprintFields.Store(c.baseURL, id)
	return id
}

// Search runs jql through the enhanced search endpoint, following nextPageToken.
func (c *Client) Search(ctx context.Context, jql string, extraFields ...string) ([]Issue, error) {
	var all []Issue
	token := ""
	fields := strings.Join(append([]string{searchFields}, extraFields...), ",")
	for page := 0; page < 50; page++ {
		q := url.Values{
			"jql":        {jql},
			"fields":     {fields},
			"maxResults": {fmt.Sprint(c.maxPerPage)},
		}
		if token != "" {
			q.Set("nextPageToken", token)
		}
		var resp struct {
			Issues        []Issue `json:"issues"`
			NextPageToken string  `json:"nextPageToken"`
			IsLast        bool    `json:"isLast"`
		}
		if err := c.get(ctx, "/rest/api/3/search/jql", q, &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.Issues...)
		if resp.IsLast || resp.NextPageToken == "" {
			return all, nil
		}
		token = resp.NextPageToken
	}
	return all, nil
}

func (c *Client) Issue(ctx context.Context, key string) (*Issue, error) {
	if !ValidKey(key) {
		return nil, fmt.Errorf("jira: invalid key %q", key)
	}
	var is Issue
	q := url.Values{"fields": {searchFields + ",description,subtasks"}}
	if err := c.get(ctx, "/rest/api/3/issue/"+key, q, &is); err != nil {
		return nil, err
	}
	return &is, nil
}
