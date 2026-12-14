package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// AskRequest asks a quick question about a file or diff snippet.
type AskRequest struct {
	Dir          string
	Model        string
	Reasoning    string
	Path         string
	DiffSnippet  string
	Question     string
	CustomPrompt string
}

const askSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["answer"],
  "properties": {
    "answer": {"type": "string", "description": "Clear, concise Markdown answer addressing the reviewer's question."}
  }
}`

func askSystemPrompt(req *Request, patchPath string, fenced bool) string {
	answer := "Finish by answering with the JSON object matching the schema, and nothing else."
	if fenced {
		answer = "Finish by answering with the JSON object matching the schema in one fenced ```json block, and nothing else."
	}
	out := `<role>
You are an expert code reviewer answering a focused question about a code change.
</role>
<principles>
- Be concise, accurate, and practical. Cite specific symbols or line numbers where helpful.
- Never modify files, run builds, or commit.
- ` + answer + `
</principles>
<schema>
` + askSchema + `
</schema>`
	if custom := strings.TrimSpace(req.CustomPrompt); custom != "" {
		out += "\n\n<custom_instructions>\n" + custom + "\n</custom_instructions>"
	}
	return out
}

// Ask answers a focused question about a file or diff snippet using the chosen AI agent.
func Ask(ctx context.Context, a Agent, req AskRequest, progress func(string)) (string, error) {
	prompt := fmt.Sprintf("File: %s\nQuestion: %s\n\nDiff:\n```diff\n%s\n```",
		req.Path, strings.TrimSpace(req.Question), strings.TrimSpace(req.DiffSnippet))
	structured, final, _, err := runWithSchema(ctx, a, Request{
		Dir:          req.Dir,
		Model:        req.Model,
		Reasoning:    req.Reasoning,
		CustomPrompt: req.CustomPrompt,
		Files:        []File{{Path: req.Path, Patch: prompt}},
	}, askSchema, askSystemPrompt, progress)
	if err != nil {
		return "", err
	}
	var res struct {
		Answer string `json:"answer"`
	}
	if structured != nil {
		if err := json.Unmarshal(structured, &res); err == nil && strings.TrimSpace(res.Answer) != "" {
			return strings.TrimSpace(res.Answer), nil
		}
	}
	raw := extractJSON(final)
	if err := json.Unmarshal([]byte(raw), &res); err == nil && strings.TrimSpace(res.Answer) != "" {
		return strings.TrimSpace(res.Answer), nil
	}
	if strings.TrimSpace(final) != "" {
		return strings.TrimSpace(final), nil
	}
	return "", fmt.Errorf("%s returned an empty answer", a.Label)
}
