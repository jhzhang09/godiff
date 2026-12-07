package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const commitMsgSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["subject", "body"],
  "properties": {
    "subject": {"type": "string", "description": "Concise imperative commit title <= 72 chars (conventional commits style if appropriate)."},
    "body": {"type": "string", "description": "Optional multi-line explanation of why and key changes; empty string if not needed."}
  }
}`

type CommitMessage struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

func commitMsgSystemPrompt(req *Request, patchPath string, fenced bool) string {
	answer := "Finish by answering with the JSON object matching the schema, and nothing else."
	if fenced {
		answer = "Finish by answering with the JSON object matching the schema in one fenced ```json block, and nothing else."
	}
	diffNote := "Inspect the provided diffs in the prompt."
	if patchPath != "" {
		diffNote = fmt.Sprintf("Read the diffs from %s.", patchPath)
	}
	return `<role>
You write a clear, concise Git commit message for the provided diff.
</role>
<principles>
- Use an imperative subject line (<= 72 characters). Match the repository's recent commit style if provided.
- Keep the body concise (1-4 bullet points or short paragraph) only if the change needs context beyond the subject; otherwise "".
- Never modify any files or run commands.
- ` + diffNote + `
- ` + answer + `
</principles>
<schema>
` + commitMsgSchema + `
</schema>`
}

// GenerateCommitMessage uses the selected AI agent to propose a commit subject and body.
func GenerateCommitMessage(ctx context.Context, a Agent, req Request, progress func(string)) (CommitMessage, error) {
	structured, final, _, err := runWithSchema(ctx, a, req, commitMsgSchema, commitMsgSystemPrompt, progress)
	if err != nil {
		return CommitMessage{}, err
	}
	var out CommitMessage
	if structured != nil {
		if err := json.Unmarshal(structured, &out); err != nil {
			return CommitMessage{}, err
		}
	} else {
		raw := extractJSON(final)
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return CommitMessage{}, fmt.Errorf("%s: invalid commit message JSON: %w", a.Label, err)
		}
	}
	out.Subject = strings.TrimSpace(out.Subject)
	out.Body = strings.TrimSpace(out.Body)
	if out.Subject == "" {
		return CommitMessage{}, fmt.Errorf("%s returned empty commit subject", a.Label)
	}
	return out, nil
}
