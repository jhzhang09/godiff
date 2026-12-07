// Package share renders diffs, review comments, AI analysis, and walkthroughs
// as a self-contained HTML5 file with no external dependencies.
package share

import (
	"bytes"
	"fmt"
	"html"
	"time"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/highlight"
)

// Comment is a review comment included in the shared HTML.
type Comment struct {
	Path  string
	Label string
	Text  string
}

// ExportOptions configures standalone HTML rendering.
type ExportOptions struct {
	Title       string
	Subtitle    string
	Branch      string
	Files       []*diff.File
	Comments    []Comment
	Analysis    *agent.Analysis
	Walkthrough *agent.Walkthrough
	DiffStyle   string // "split" or "unified"
}

// RenderHTML returns a self-contained HTML5 document for opts.
func RenderHTML(opts ExportOptions) ([]byte, error) {
	if opts.Title == "" {
		opts.Title = "Godiff Share"
	}
	if opts.DiffStyle != "unified" {
		opts.DiffStyle = "split"
	}
	adds, dels := 0, 0
	for _, f := range opts.Files {
		adds += f.Additions
		dels += f.Deletions
	}

	var b bytes.Buffer
	b.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n")
	fmt.Fprintf(&b, "<title>%s</title>\n", html.EscapeString(opts.Title))
	b.WriteString("<style>\n" + shareCSS + "\n</style>\n</head>\n")
	fmt.Fprintf(&b, "<body data-layout=\"%s\">\n", html.EscapeString(opts.DiffStyle))

	// Top bar
	b.WriteString("<header class=\"topbar\">\n<div class=\"brand\">")
	fmt.Fprintf(&b, "<strong>%s</strong>", html.EscapeString(opts.Title))
	if opts.Subtitle != "" {
		fmt.Fprintf(&b, "<span class=\"muted\">%s</span>", html.EscapeString(opts.Subtitle))
	}
	if opts.Branch != "" {
		fmt.Fprintf(&b, "<span class=\"badge\">%s</span>", html.EscapeString(opts.Branch))
	}
	fmt.Fprintf(&b, "<span class=\"counts\"><span class=\"add\">+%d</span> <span class=\"del\">-%d</span></span>", adds, dels)
	b.WriteString("</div>\n<div class=\"actions\">")
	b.WriteString("<button type=\"button\" onclick=\"toggleLayout()\" id=\"layoutBtn\">")
	if opts.DiffStyle == "unified" {
		b.WriteString("Split View")
	} else {
		b.WriteString("Unified View")
	}
	b.WriteString("</button>")
	b.WriteString("<button type=\"button\" onclick=\"toggleAll(true)\">Collapse All</button>")
	b.WriteString("<button type=\"button\" onclick=\"toggleAll(false)\">Expand All</button>")
	b.WriteString("<button type=\"button\" onclick=\"toggleTheme()\">Theme</button>")
	b.WriteString("</div>\n</header>\n")

	b.WriteString("<div class=\"layout\">\n<aside class=\"sidebar\">\n")
	fmt.Fprintf(&b, "<div class=\"side-title\">Files (%d)</div>\n<ul class=\"file-list\">\n", len(opts.Files))
	for i, f := range opts.Files {
		fmt.Fprintf(&b, "<li><a href=\"#file-%d\"><span class=\"status status-%c\">%c</span><span class=\"path\">%s</span><span class=\"stat\"><span class=\"add\">+%d</span> <span class=\"del\">-%d</span></span></a></li>\n",
			i, f.Status, f.Status, html.EscapeString(f.Path), f.Additions, f.Deletions)
	}
	b.WriteString("</ul>\n</aside>\n<main class=\"main\">\n")

	// Walkthrough section
	if opts.Walkthrough != nil && len(opts.Walkthrough.Steps) > 0 {
		b.WriteString("<section class=\"card walkthrough\">\n")
		fmt.Fprintf(&b, "<h2>Walkthrough: %s</h2>\n", html.EscapeString(opts.Walkthrough.Title))
		if opts.Walkthrough.Overview != "" {
			fmt.Fprintf(&b, "<p class=\"overview\">%s</p>\n", html.EscapeString(opts.Walkthrough.Overview))
		}
		b.WriteString("<div class=\"steps-nav\">")
		for i, st := range opts.Walkthrough.Steps {
			cls := "step-btn"
			if i == 0 {
				cls += " active"
			}
			fmt.Fprintf(&b, "<button type=\"button\" class=\"%s\" onclick=\"showStep(%d)\">%d. %s</button>",
				cls, i, i+1, html.EscapeString(st.Title))
		}
		b.WriteString("</div>\n")
		for i, st := range opts.Walkthrough.Steps {
			style := ""
			if i > 0 {
				style = " style=\"display:none\""
			}
			fmt.Fprintf(&b, "<div class=\"step-pane\" data-step=\"%d\"%s>\n", i, style)
			fmt.Fprintf(&b, "<h3>%s</h3>\n", html.EscapeString(st.Title))
			fmt.Fprintf(&b, "<pre class=\"narrative\">%s</pre>\n", html.EscapeString(st.Narrative))
			if len(st.Files) > 0 {
				b.WriteString("<div class=\"step-files\">Files: ")
				for j, p := range st.Files {
					if j > 0 {
						b.WriteString(", ")
					}
					fmt.Fprintf(&b, "<code>%s</code>", html.EscapeString(p))
				}
				b.WriteString("</div>\n")
			}
			b.WriteString("</div>\n")
		}
		b.WriteString("</section>\n")
	}

	// AI Analysis section
	if opts.Analysis != nil && opts.Analysis.OverallSummary != "" {
		b.WriteString("<section class=\"card analysis\">\n<h2>AI Review Summary</h2>\n")
		fmt.Fprintf(&b, "<pre class=\"narrative\">%s</pre>\n", html.EscapeString(opts.Analysis.OverallSummary))
		b.WriteString("</section>\n")
	}

	// Comments section
	if len(opts.Comments) > 0 {
		fmt.Fprintf(&b, "<section class=\"card comments\">\n<h2>Review Comments (%d)</h2>\n<ul>\n", len(opts.Comments))
		for _, cm := range opts.Comments {
			fmt.Fprintf(&b, "<li><strong>%s</strong> <span class=\"muted\">(%s)</span><pre class=\"narrative\">%s</pre></li>\n",
				html.EscapeString(cm.Path), html.EscapeString(cm.Label), html.EscapeString(cm.Text))
		}
		b.WriteString("</ul>\n</section>\n")
	}

	// File cards
	for i, f := range opts.Files {
		fmt.Fprintf(&b, "<section class=\"card file-card\" id=\"file-%d\">\n", i)
		b.WriteString("<div class=\"file-header\" onclick=\"this.parentElement.classList.toggle('collapsed')\">\n")
		fmt.Fprintf(&b, "<span class=\"status status-%c\">%c</span>", f.Status, f.Status)
		fmt.Fprintf(&b, "<span class=\"file-path\">%s</span>", html.EscapeString(f.Path))
		if f.OldPath != "" && f.OldPath != f.Path {
			fmt.Fprintf(&b, "<span class=\"muted\">(from %s)</span>", html.EscapeString(f.OldPath))
		}
		fmt.Fprintf(&b, "<span class=\"stat\"><span class=\"add\">+%d</span> <span class=\"del\">-%d</span></span>", f.Additions, f.Deletions)
		b.WriteString("</div>\n<div class=\"file-body\">\n")
		switch {
		case f.Binary:
			b.WriteString("<div class=\"note\">Binary file changed.</div>\n")
		case f.TooLarge:
			b.WriteString("<div class=\"note\">File is too large to render inline.</div>\n")
		case len(f.Hunks) == 0:
			b.WriteString("<div class=\"note\">No line changes.</div>\n")
		default:
			renderFileDiff(&b, f)
		}
		b.WriteString("</div>\n</section>\n")
	}

	fmt.Fprintf(&b, "<footer class=\"muted\" style=\"padding:16px 0;font-size:12px\">Generated by Godiff on %s</footer>\n",
		time.Now().Format("2006-01-02 15:04"))
	b.WriteString("</main>\n</div>\n<script>\n" + shareJS + "\n</script>\n</body>\n</html>\n")
	return b.Bytes(), nil
}

func renderFileDiff(b *bytes.Buffer, f *diff.File) {
	b.WriteString("<table class=\"diff-table\">\n<tbody>\n")
	for _, h := range f.Hunks {
		fmt.Fprintf(b, "<tr class=\"hunk-row\"><td colspan=\"4\">@@ -%d,%d +%d,%d @@ %s</td></tr>\n",
			h.OldStart, h.OldLines, h.NewStart, h.NewLines, html.EscapeString(h.Section))

		var lines []string
		for _, l := range h.Lines {
			lines = append(lines, l.Text)
		}
		hl := highlight.Lines(f.Path, lines)

		// Unified rows are rendered with CSS switching or split table.
		// Render unified-compatible 4-column rows: oldNum, newNum, marker, code.
		for idx, l := range h.Lines {
			cls := "ctx"
			marker := " "
			switch l.Kind {
			case diff.Add:
				cls = "add-line"
				marker = "+"
			case diff.Del:
				cls = "del-line"
				marker = "-"
			}
			oldN, newN := "", ""
			if l.Old > 0 {
				oldN = fmt.Sprintf("%d", l.Old)
			}
			if l.New > 0 {
				newN = fmt.Sprintf("%d", l.New)
			}
			fmt.Fprintf(b, "<tr class=\"%s\"><td class=\"ln\">%s</td><td class=\"ln\">%s</td><td class=\"mk\">%s</td><td class=\"code\">",
				cls, oldN, newN, marker)
			if idx < len(hl) && len(hl[idx]) > 0 {
				for _, seg := range hl[idx] {
					if seg.Start < 0 || int(seg.End) > len(l.Text) || seg.Start > seg.End {
						continue
					}
					part := l.Text[seg.Start:seg.End]
					if seg.Class == highlight.Plain {
						b.WriteString(html.EscapeString(part))
					} else {
						fmt.Fprintf(b, "<span class=\"tok-%d\">%s</span>", seg.Class, html.EscapeString(part))
					}
				}
			} else {
				b.WriteString(html.EscapeString(l.Text))
			}
			b.WriteString("</td></tr>\n")
		}
	}
	b.WriteString("</tbody>\n</table>\n")
}

const shareCSS = `
:root {
  --bg: #f8f8f6; --card: #ffffff; --border: rgba(17,17,17,0.10); --text: #111111;
  --muted: #666666; --add-bg: #e2f7ea; --del-bg: #ffe6e8; --add-tx: #1f7a44; --del-tx: #b8312f;
  --hunk: #f4f4f4; --accent: #0969da;
}
@media (prefers-color-scheme: dark) {
  :root:not([data-theme="light"]) {
    --bg: #141414; --card: #1c1c1c; --border: rgba(230,230,230,0.10); --text: #e0e0e0;
    --muted: #8a8a8a; --add-bg: #22382a; --del-bg: #40262a; --add-tx: #6fd094; --del-tx: #ee7e7e;
    --hunk: #262626; --accent: #58a6ff;
  }
}
:root[data-theme="dark"] {
  --bg: #141414; --card: #1c1c1c; --border: rgba(230,230,230,0.10); --text: #e0e0e0;
  --muted: #8a8a8a; --add-bg: #22382a; --del-bg: #40262a; --add-tx: #6fd094; --del-tx: #ee7e7e;
  --hunk: #262626; --accent: #58a6ff;
}
* { box-sizing: border-box; }
body { margin: 0; font: 13px/1.5 -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; background: var(--bg); color: var(--text); }
.topbar { position: sticky; top: 0; z-index: 10; display: flex; justify-content: space-between; align-items: center; padding: 10px 16px; background: var(--card); border-bottom: 1px solid var(--border); gap: 12px; }
.brand { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.badge { padding: 2px 8px; border-radius: 99px; background: var(--hunk); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11px; }
.actions { display: flex; gap: 6px; }
button { padding: 5px 10px; border-radius: 6px; border: 1px solid var(--border); background: var(--card); color: var(--text); cursor: pointer; font-size: 12px; }
button:hover { background: var(--hunk); }
.layout { display: flex; min-height: calc(100vh - 48px); }
.sidebar { width: 280px; flex-shrink: 0; border-right: 1px solid var(--border); padding: 12px; background: var(--card); position: sticky; top: 48px; max-height: calc(100vh - 48px); overflow: auto; }
.side-title { font-weight: 600; margin-bottom: 8px; color: var(--muted); font-size: 11px; text-transform: uppercase; }
.file-list { list-style: none; padding: 0; margin: 0; }
.file-list a { display: flex; align-items: center; gap: 6px; padding: 4px 6px; border-radius: 5px; color: inherit; text-decoration: none; font-size: 12px; }
.file-list a:hover { background: var(--hunk); }
.file-list .path { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.main { flex: 1; min-width: 0; padding: 16px; display: flex; flex-direction: column; gap: 14px; }
.card { background: var(--card); border: 1px solid var(--border); border-radius: 10px; overflow: hidden; }
.card h2 { margin: 0 0 8px 0; font-size: 15px; }
.walkthrough, .analysis, .comments { padding: 14px 16px; }
.narrative { white-space: pre-wrap; font-family: inherit; margin: 6px 0; }
.steps-nav { display: flex; gap: 6px; flex-wrap: wrap; margin: 10px 0; }
.step-btn.active { border-color: var(--accent); color: var(--accent); font-weight: 600; }
.file-header { display: flex; align-items: center; gap: 8px; padding: 9px 14px; border-bottom: 1px solid var(--border); cursor: pointer; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; }
.file-card.collapsed .file-body { display: none; }
.file-card.collapsed .file-header { border-bottom: none; }
.file-path { flex: 1; font-weight: 600; }
.add { color: var(--add-tx); } .del { color: var(--del-tx); } .muted { color: var(--muted); }
.note { padding: 12px 14px; color: var(--muted); }
.diff-table { width: 100%; border-collapse: collapse; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; }
.diff-table td { padding: 1px 6px; vertical-align: top; }
.ln { width: 44px; text-align: right; color: var(--muted); user-select: none; }
.mk { width: 16px; text-align: center; user-select: none; }
.code { white-space: pre-wrap; word-break: break-word; }
.add-line { background: var(--add-bg); } .del-line { background: var(--del-bg); }
.hunk-row td { background: var(--hunk); color: var(--muted); padding: 4px 10px; }
.status { font-weight: 700; width: 14px; text-align: center; }
.status-A, .status-\? { color: var(--add-tx); } .status-D { color: var(--del-tx); }
.tok-1 { color: #919191; } .tok-3 { color: #352de3; } .tok-4 { color: #c56e0e; }
.tok-6 { color: #284181; } .tok-9 { color: #dd3c2f; } .tok-10 { color: #00a33f; }
@media (max-width: 820px) { .sidebar { display: none; } }
`

const shareJS = `
function toggleAll(collapse) {
  document.querySelectorAll('.file-card').forEach(el => el.classList.toggle('collapsed', collapse));
}
function toggleLayout() {
  const b = document.body;
  const next = b.dataset.layout === 'unified' ? 'split' : 'unified';
  b.dataset.layout = next;
  document.getElementById('layoutBtn').textContent = next === 'unified' ? 'Split View' : 'Unified View';
}
function toggleTheme() {
  const r = document.documentElement;
  r.dataset.theme = r.dataset.theme === 'dark' ? 'light' : 'dark';
}
function showStep(idx) {
  document.querySelectorAll('.step-pane').forEach(p => p.style.display = Number(p.dataset.step) === idx ? '' : 'none');
  document.querySelectorAll('.step-btn').forEach((b, i) => b.classList.toggle('active', i === idx));
}
`
