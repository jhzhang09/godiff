package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// FixItem describes a single review finding to verify and fix in the workspace.
type FixItem struct {
	Group    string `json:"group,omitempty"`
	Path     string `json:"path"`
	Side     string `json:"side,omitempty"`
	Line     int    `json:"line,omitempty"`
	Text     string `json:"text"`
	Critical bool   `json:"critical,omitempty"`
}

// FixRequest asks an installed coding agent to fix review findings in Dir.
type FixRequest struct {
	Dir          string
	Model        string
	Reasoning    string
	Scope        string
	Summary      string
	Items        []FixItem
	Language     string
	CustomPrompt string
}

// FixResult is the structured outcome of an AI Fix run.
type FixResult struct {
	Summary      string    `json:"summary"`
	Fixed        []string  `json:"fixed,omitempty"`
	Skipped      []string  `json:"skipped,omitempty"`
	ChangedFiles []string  `json:"changedFiles,omitempty"`
	Verification string    `json:"verification,omitempty"`
	Agent        string    `json:"agent,omitempty"`
	Model        string    `json:"model,omitempty"`
	CompletedAt  time.Time `json:"completedAt"`
}

const fixSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["summary", "fixed", "skipped", "changedFiles", "verification"],
  "properties": {
    "summary": {"type": "string", "description": "Concise Markdown summary of what was fixed, verified, or skipped."},
    "fixed": {"type": "array", "items": {"type": "string"}, "description": "Descriptions of each finding that was fixed."},
    "skipped": {"type": "array", "items": {"type": "string"}, "description": "Descriptions of findings skipped (with reason, e.g. false positive or already fixed)."},
    "changedFiles": {"type": "array", "items": {"type": "string"}, "description": "Repository-relative paths modified in the working tree."},
    "verification": {"type": "string", "description": "Commands or tests run and their observed outcome."}
  }
}`

func fixSystemPrompt(req *FixRequest, fenced bool) string {
	answer := "Finish by answering with the JSON object matching the schema, and nothing else."
	if fenced {
		answer = "Finish by answering with the JSON object matching the schema in one fenced ```json block, and nothing else."
	}
	langRule := "Write `summary`, `fixed`, `skipped`, and `verification` in concise, clear English."
	if req != nil && req.Language == "zh-CN" {
		langRule = "Write `summary`, `fixed`, `skipped`, and `verification` in concise, clear Simplified Chinese (简体中文)."
	}
	out := `<role>
You are a senior software engineer fixing code review findings directly in the local working tree.
</role>
<principles>
- Verify each finding against the actual current code in the repository before editing. If a finding is a false positive or already fixed, do NOT force a change—record it in "skipped" with a brief explanation.
- Make minimal, surgical edits that address the root cause cleanly while preserving existing behavior and code style.
- Add or update targeted regression tests for each fix when feasible, and run the relevant tests/linters to verify your changes pass.
- NEVER run git commit, git push, git reset --hard, or git checkout -- .; leave all edits uncommitted in the working tree so the reviewer can inspect the diff in GoDiff.
- ` + langRule + `
- ` + answer + `
</principles>
<schema>
` + fixSchema + `
</schema>`
	if req != nil {
		if custom := strings.TrimSpace(req.CustomPrompt); custom != "" {
			out += "\n\n<custom_instructions>\n" + custom + "\n</custom_instructions>"
		}
	}
	return out
}

func buildFixUserPrompt(req *FixRequest) string {
	var b strings.Builder
	b.WriteString("Please address the following code review findings in the repository.\n")
	if strings.TrimSpace(req.Scope) != "" {
		fmt.Fprintf(&b, "Review Scope: %s\n", strings.TrimSpace(req.Scope))
	}
	if strings.TrimSpace(req.Summary) != "" {
		fmt.Fprintf(&b, "\nOverall Review Context:\n%s\n", strings.TrimSpace(req.Summary))
	}
	b.WriteString("\nFindings to address:\n")
	for i, it := range req.Items {
		loc := it.Path
		if it.Line > 0 {
			loc = fmt.Sprintf("%s:%d", it.Path, it.Line)
		}
		if it.Side == "deletions" {
			loc += " (deleted line)"
		}
		tag := ""
		if it.Critical {
			tag = "[CRITICAL] "
		}
		grp := ""
		if strings.TrimSpace(it.Group) != "" {
			grp = fmt.Sprintf("[%s] ", strings.TrimSpace(it.Group))
		}
		fmt.Fprintf(&b, "%d. %s%s`%s`: %s\n", i+1, tag, grp, loc, strings.TrimSpace(it.Text))
	}
	return b.String()
}

func parseFixResult(structured json.RawMessage, final string) (*FixResult, error) {
	var res FixResult
	if structured != nil {
		if err := json.Unmarshal(structured, &res); err == nil && strings.TrimSpace(res.Summary) != "" {
			return &res, nil
		}
	}
	if raw := extractJSON(final); raw != "" {
		if err := json.Unmarshal([]byte(raw), &res); err == nil && strings.TrimSpace(res.Summary) != "" {
			return &res, nil
		}
	}
	if txt := strings.TrimSpace(final); txt != "" {
		return &FixResult{Summary: txt}, nil
	}
	return nil, fmt.Errorf("agent returned an empty fix summary")
}

// Fix runs the chosen coding agent in workspace-write mode to verify and fix
// the provided review findings, leaving edits uncommitted for review.
func Fix(ctx context.Context, a Agent, req FixRequest, progress func(string)) (*FixResult, error) {
	if len(req.Items) == 0 {
		return nil, fmt.Errorf("no findings to fix")
	}
	system := fixSystemPrompt(&req, a.Name != "claude" && a.Name != "codex")
	user := buildFixUserPrompt(&req)
	structured, final, model, err := runFixWithSchema(ctx, a, req, fixSchema, system, user, progress)
	if err != nil {
		return nil, err
	}
	res, err := parseFixResult(structured, final)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", a.Label, err)
	}
	res.Agent = a.Name
	res.Model = model
	res.CompletedAt = time.Now()
	return res, nil
}
