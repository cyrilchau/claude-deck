package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"claude-deck/internal/jira"
)

func init() {
	register(func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("POST /api/cards/{key}/subtasks/propose", s.handleProposeSubtasks)
		mux.HandleFunc("POST /api/cards/{key}/subtasks", s.handleCreateSubtasks)
	})
}

const (
	maxSubtasks           = 8
	maxSubtaskDescription = 4000
)

var proposeTimeout = 120 * time.Second

const subtaskSchema = `{"type":"object","properties":{"subtasks":{"type":"array","items":{"type":"object",` +
	`"properties":{"summary":{"type":"string"},"description":{"type":"string"}},"required":["summary","description"]}}},` +
	`"required":["subtasks"]}`

const subtaskRules = `Split this Jira ticket into sub-tasks for the team. Answer only with the structured output.

Rules:
- One "[BE] ..." sub-task when the ticket needs backend work, one "[FE] ..." when it needs frontend work; leave out a side the ticket does not need.
- One "[QE] Kiểm thử" sub-task for testing.
- A large BE or FE part may be split into 2-3 sub-tasks, each a meaningful piece of work. Never split finer than that.
- Skip any part an existing sub-task already covers (an existing [QE] sub-task means no new [QE]).
- Summary: the [BE] / [FE] / [QE] tag and a short generic phrase of at most 6 words naming the piece of work, e.g. "[BE] API danh sách phiếu", "[FE] Cột SGrade". Never repeat the ticket title, never list details in the summary.
- Description: 2-5 short lines, each starting with "- ", stating what this sub-task covers (for [QE]: what to test). Details belong here, not in the summary.
- Vietnamese for summaries and descriptions.
- If nothing is left to add, return an empty list.`

type subtaskRow struct {
	Summary     string `json:"summary"`
	Description string `json:"description"`
	AssignToMe  bool   `json:"assignToMe"`
}

type subtaskRef struct {
	Key     string `json:"key"`
	Summary string `json:"summary"`
	Status  string `json:"status,omitempty"`
}

func isQESummary(s string) bool { return strings.HasPrefix(strings.ToUpper(s), "[QE]") }

func validSubtaskSummary(s string) bool {
	return s != "" && !strings.ContainsAny(s, "\r\n") && len(s) <= 255
}

func (s *Server) handleProposeSubtasks(w http.ResponseWriter, r *http.Request) {
	key, ok := jiraCardKey(w, r)
	if !ok {
		return
	}
	c, err := s.Jira(r.Context())
	if err != nil {
		writeJiraError(w, err)
		return
	}
	is, err := c.Issue(r.Context(), key)
	if err != nil {
		writeJiraError(w, err)
		return
	}
	existing := []subtaskRef{}
	for _, st := range is.Fields.Subtasks {
		existing = append(existing, subtaskRef{Key: st.Key, Summary: st.Fields.Summary, Status: st.Fields.Status.Name})
	}
	var b strings.Builder
	b.WriteString(subtaskRules + "\n\nTicket " + key + ": " + is.Fields.Summary + "\n")
	if d := strings.TrimSpace(jira.ADFToText(is.Fields.Description)); d != "" {
		b.WriteString("\nDescription:\n" + d + "\n")
	}
	if len(existing) > 0 {
		b.WriteString("\nExisting sub-tasks:\n")
		for _, st := range existing {
			b.WriteString("- " + st.Summary + "\n")
		}
	}
	card, err := s.Store.GetCard(r.Context(), key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	accountID := ""
	if card != nil {
		accountID = card.Settings().AccountID
	}
	proposals, err := s.runProposal(r.Context(), accountID, b.String())
	if err != nil {
		s.Log.Warn("propose subtasks", "key", key, "err", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"existing": existing, "proposals": proposals})
}

// runProposal asks a headless claude, without tools, for sub-task summaries.
func (s *Server) runProposal(ctx context.Context, accountID, prompt string) ([]subtaskRow, error) {
	bin := s.Claude
	if bin == "" {
		p, err := exec.LookPath("claude")
		if err != nil {
			return nil, errors.New("claude not found on PATH")
		}
		bin = p
	}
	acct, _ := s.account(accountID)
	ctx, cancel := context.WithTimeout(ctx, proposeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-p", "--model", "sonnet", "--output-format", "json",
		"--json-schema", subtaskSchema, "--tools", "", "--strict-mcp-config",
		"--no-session-persistence", "--disable-slash-commands")
	cmd.Stdin = strings.NewReader(prompt)
	if err := os.MkdirAll(s.Config.DataDir, 0o700); err == nil {
		cmd.Dir = s.Config.DataDir
	}
	env := []string{}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "CLAUDE_CONFIG_DIR=") && !strings.HasPrefix(kv, "CLAUDE_DECK_CARD=") {
			env = append(env, kv)
		}
	}
	// ~/.claude runs without CLAUDE_CONFIG_DIR: setting it moves .claude.json and asks for a new login.
	if acct.ConfigDir != "" {
		env = append(env, "CLAUDE_CONFIG_DIR="+acct.ConfigDir)
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, errors.New("claude took too long to propose sub-tasks")
		}
		return nil, fmt.Errorf("claude failed: %s", lastChars(stderr.String()+stdout.String(), 400))
	}
	var resp struct {
		IsError          bool   `json:"is_error"`
		Result           string `json:"result"`
		StructuredOutput *struct {
			Subtasks []struct {
				Summary     string `json:"summary"`
				Description string `json:"description"`
			} `json:"subtasks"`
		} `json:"structured_output"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		return nil, fmt.Errorf("claude returned no JSON: %s", lastChars(stdout.String(), 400))
	}
	if resp.IsError || resp.StructuredOutput == nil {
		return nil, fmt.Errorf("claude returned no sub-tasks: %s", lastChars(resp.Result, 400))
	}
	subs := resp.StructuredOutput.Subtasks
	if len(subs) > maxSubtasks {
		return nil, fmt.Errorf("claude proposed %d sub-tasks, more than %d", len(subs), maxSubtasks)
	}
	out := []subtaskRow{}
	for _, st := range subs {
		row := subtaskRow{Summary: strings.TrimSpace(st.Summary), Description: strings.TrimSpace(st.Description)}
		if !validSubtaskSummary(row.Summary) {
			return nil, fmt.Errorf("claude proposed an invalid summary %q", lastChars(row.Summary, 80))
		}
		if len(row.Description) > maxSubtaskDescription {
			return nil, fmt.Errorf("claude proposed a description longer than %d bytes", maxSubtaskDescription)
		}
		row.AssignToMe = !isQESummary(row.Summary)
		out = append(out, row)
	}
	return out, nil
}

func lastChars(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

func (s *Server) handleCreateSubtasks(w http.ResponseWriter, r *http.Request) {
	key, ok := jiraCardKey(w, r)
	if !ok {
		return
	}
	var request struct {
		Subtasks []subtaskRow `json:"subtasks"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if len(request.Subtasks) == 0 || len(request.Subtasks) > maxSubtasks {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("send 1 to %d sub-tasks", maxSubtasks))
		return
	}
	for i := range request.Subtasks {
		request.Subtasks[i].Summary = strings.TrimSpace(request.Subtasks[i].Summary)
		if !validSubtaskSummary(request.Subtasks[i].Summary) {
			writeError(w, http.StatusBadRequest, "each summary is required, one line, at most 255 characters")
			return
		}
		if len(request.Subtasks[i].Description) > maxSubtaskDescription {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("each description is at most %d bytes", maxSubtaskDescription))
			return
		}
	}
	project := key[:strings.LastIndex(key, "-")]
	c, err := s.Jira(r.Context())
	if err != nil {
		writeJiraError(w, err)
		return
	}
	typeID, err := c.SubtaskTypeID(r.Context(), project)
	if err != nil {
		writeJiraError(w, err)
		return
	}
	me, err := c.Myself(r.Context())
	if err != nil {
		writeJiraError(w, err)
		return
	}
	created := []subtaskRef{}
	var createErr error
	for _, row := range request.Subtasks {
		n := jira.NewIssue{Project: project, IssueTypeID: typeID, Summary: row.Summary, Description: row.Description, ParentKey: key}
		if row.AssignToMe {
			n.AssigneeID = me.AccountID
		}
		k, err := c.CreateIssue(r.Context(), n)
		if err != nil {
			createErr = err
			break
		}
		s.Log.Info("created sub-task", "parent", key, "key", k)
		created = append(created, subtaskRef{Key: k, Summary: row.Summary})
	}
	if len(created) > 0 {
		s.refreshMirror(r.Context(), c, key)
	}
	response := map[string]any{"created": created}
	if createErr != nil {
		var ve *jira.ValidationError
		if errors.As(createErr, &ve) {
			response["error"] = strings.TrimPrefix(ve.Error(), "jira: ")
		} else {
			response["error"] = jiraReason(createErr)
		}
		writeJSON(w, http.StatusBadGateway, response)
		return
	}
	writeJSON(w, http.StatusCreated, response)
}
