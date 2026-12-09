package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Walkthrough is a step-by-step narrative tour of a change, like codiff -w.
type Walkthrough struct {
	Title       string            `json:"title"`
	Focus       string            `json:"focus,omitempty"`
	Overview    string            `json:"overview"`
	Steps       []WalkthroughStep `json:"steps"`
	Agent       string            `json:"agent,omitempty"`
	Model       string            `json:"model,omitempty"`
	GeneratedAt time.Time         `json:"generatedAt"`
}

// WalkthroughStep is one logical step of a walkthrough.
type WalkthroughStep struct {
	ID         string                 `json:"id"`
	Section    string                 `json:"section,omitempty"`
	Title      string                 `json:"title"`
	Critical   bool                   `json:"critical,omitempty"`
	Narrative  string                 `json:"narrative"`
	Files      []string               `json:"files"`
	Highlights []WalkthroughHighlight `json:"highlights"`
}

// WalkthroughHighlight points at a line range within a step.
type WalkthroughHighlight struct {
	Path      string `json:"path"`
	Side      string `json:"side"` // additions or deletions
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Note      string `json:"note"`
}

const walkthroughSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["title", "focus", "overview", "steps"],
  "properties": {
    "title": {"type": "string", "description": "Short title for the walkthrough (4-8 words)."},
    "focus": {"type": "string", "description": "One crisp sentence (<= 10 words) summarizing the review focus."},
    "overview": {"type": "string", "description": "High-level Markdown overview of the change and why it was made."},
    "steps": {
      "type": "array",
      "minItems": 1,
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["id", "section", "title", "critical", "narrative", "files", "highlights"],
        "properties": {
          "id": {"type": "string", "description": "Short kebab-case identifier."},
          "section": {"type": "string", "description": "Short 1-2 word section group (e.g. Core, API, UI, Tests, Docs)."},
          "title": {"type": "string", "description": "Short step heading (3-6 words)."},
          "critical": {"type": "boolean", "description": "True only when this step needs extra care (security, data loss, concurrency, breaking change)."},
          "narrative": {"type": "string", "description": "Concise 2-4 sentence Markdown explanation of why and how; reference code as path/file.ext:line."},
          "files": {"type": "array", "items": {"type": "string"}},
          "highlights": {
            "type": "array",
            "items": {
              "type": "object",
              "additionalProperties": false,
              "required": ["path", "side", "startLine", "endLine", "note"],
              "properties": {
                "path": {"type": "string"},
                "side": {"type": "string", "enum": ["additions", "deletions"]},
                "startLine": {"type": "integer", "minimum": 1},
                "endLine": {"type": "integer", "minimum": 1},
                "note": {"type": "string"}
              }
            }
          }
        }
      }
    }
  }
}`

// WalkthroughGuide is the authoring guide `godiff --walkthrough-guide`
// prints: everything an agent needs to write a walkthrough JSON file by
// hand, with the full context of its own session, and open it in Godiff
// with --walkthrough-file.
func WalkthroughGuide() string {
	return `<workflow>
You are authoring a Godiff walkthrough inside your own agent session, so you have the conversation that led to the change as context. Use it: explain why the change was made, not only what it does.

1. Inspect the change yourself, read-only: ` + "`git status`" + `, ` + "`git diff HEAD`" + ` (or ` + "`git show <ref>`" + ` for a committed change), and open files only when a hunk is ambiguous.
2. Write one JSON object matching the schema below to a temporary file. The file must contain only that JSON object.
3. Open it in Godiff: ` + "`godiff --walkthrough-file <path>`" + `, adding ` + "`--walkthrough-session <id>`" + ` with your own session id when you know it, so the walkthrough stays linked to this conversation.
</workflow>

` + walkthroughSystemPrompt(&Request{Checkout: true}, "", false) + "\n"
}

func walkthroughSystemPrompt(req *Request, patchPath string, fenced bool) string {
	var files string
	switch {
	case req.Checkout:
		files = "The repository is checked out in the current directory: open its files when the hunks are not enough."
	case req.Rev != "":
		files = fmt.Sprintf("Read files as of the change with `git show %s:<path>` if needed.", req.Rev)
	default:
		files = "Trust the diffs: the files of the current directory may differ from the change."
	}
	if patchPath != "" {
		files = fmt.Sprintf("The diffs are in %s. ", patchPath) + files
	}
	answer := "Finish by answering with the JSON object matching the schema, and nothing else."
	if fenced {
		answer = "Finish by answering with the JSON object matching the schema in one fenced ```json block, and nothing else."
	}
	out := `<role>
You create an interactive step-by-step code walkthrough for a reviewer so they can understand a change as a clear story from entry point to details.
</role>

<principles>
- Order steps logically for understanding (Core/Model -> Logic/API -> UI/Wiring -> Tests), grouped into 2-4 sections. Scale step count to the change size (1-3 files: 2-3 steps; 4-12 files: 3-5 steps; 13+ files: 4-7 steps, max 8) — never pad trivial changes.
- Keep "focus" to one crisp phrase (<= 10 words) and each step's "narrative" to 2-4 clear sentences referencing specific symbols (` + "`path/to/file.go:42`" + `).
- Synthesize directly from the manifest and provided diffs; make at most 2-3 targeted file reads only when truly ambiguous, and never read every file sequentially.
- Every file in the manifest should appear in at least one step's "files" list; highlights are sparing and point to the most important lines.
- Never modify anything: do not edit files, run builds or tests, or commit.
- ` + files + `
- ` + answer + `
</principles>

<schema>
` + walkthroughSchema + `
</schema>`
	if custom := strings.TrimSpace(req.CustomPrompt); custom != "" {
		out += "\n\n<custom_instructions>\n" + custom + "\n</custom_instructions>"
	}
	return out
}

// compactWalkthroughFiles keeps every file in the manifest while trimming
// oversized patches so large diffs stay inline for fast single-pass synthesis.
func compactWalkthroughFiles(files []File, maxTotal int) []File {
	if len(files) == 0 || len(diffs(files)) <= 110_000 {
		return files
	}
	perFile := max(2000, maxTotal/len(files))
	out := make([]File, len(files))
	for i, f := range files {
		out[i] = f
		if len(f.Patch) > perFile {
			cut := perFile
			if nl := strings.LastIndexByte(f.Patch[:cut], '\n'); nl > perFile/2 {
				cut = nl
			}
			out[i].Patch = f.Patch[:cut] + "\n... (truncated for walkthrough speed)"
		}
	}
	return out
}

// RunWalkthrough asks an agent to produce a step-by-step walkthrough.
func RunWalkthrough(ctx context.Context, a Agent, req Request, progress func(string)) (*Walkthrough, error) {
	origFiles := req.Files
	req.Files = compactWalkthroughFiles(req.Files, 130_000)
	structured, final, model, err := runWithSchema(ctx, a, req, walkthroughSchema, walkthroughSystemPrompt, progress)
	if err != nil {
		return nil, err
	}
	if progress != nil {
		progress("Building walkthrough…")
	}
	var wt *Walkthrough
	if structured != nil {
		var parsed Walkthrough
		if err = json.Unmarshal(structured, &parsed); err == nil {
			wt, err = fitWalkthrough(&parsed, origFiles)
		}
	} else {
		wt, err = parseWalkthrough(final, origFiles)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", a.Label, err)
	}
	wt.Agent = a.Name
	wt.Model = model
	wt.GeneratedAt = time.Now()
	return wt, nil
}

func parseWalkthrough(raw string, files []File) (*Walkthrough, error) {
	text := extractJSON(raw)
	if text == "" {
		return nil, fmt.Errorf("no JSON walkthrough in response")
	}
	var wt Walkthrough
	if err := json.Unmarshal([]byte(text), &wt); err != nil {
		return nil, fmt.Errorf("invalid walkthrough JSON: %w", err)
	}
	return fitWalkthrough(&wt, files)
}

func fitWalkthrough(wt *Walkthrough, files []File) (*Walkthrough, error) {
	if wt == nil || len(wt.Steps) == 0 {
		return nil, fmt.Errorf("walkthrough has no steps")
	}
	valid := make(map[string]bool, len(files))
	for _, f := range files {
		valid[f.Path] = true
	}
	for i := range wt.Steps {
		s := &wt.Steps[i]
		if strings.TrimSpace(s.ID) == "" {
			s.ID = fmt.Sprintf("step-%d", i+1)
		}
		var kept []string
		for _, p := range s.Files {
			if valid[p] {
				kept = append(kept, p)
			}
		}
		s.Files = kept
		var keptH []WalkthroughHighlight
		for _, h := range s.Highlights {
			if !valid[h.Path] || h.StartLine <= 0 {
				continue
			}
			if h.EndLine < h.StartLine {
				h.EndLine = h.StartLine
			}
			if h.Side != "deletions" {
				h.Side = "additions"
			}
			keptH = append(keptH, h)
		}
		s.Highlights = keptH
	}
	return wt, nil
}
