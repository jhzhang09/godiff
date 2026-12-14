package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/diff"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// comment is a review comment on a line, or a range of lines of one side,
// anchored on its last line.
type comment struct {
	id      int
	path    string
	side    side
	start   int // 1-based first line
	line    int // 1-based last line
	text    string
	textSig *ui.Signal[string]
	posting *ui.Signal[bool]
	postErr *ui.Signal[string]
}

func (c *comment) ensureSignals() {
	if c.textSig == nil {
		c.textSig = ui.NewSignal(c.text)
	}
	if c.posting == nil {
		c.posting = ui.NewSignal(false)
	}
	if c.postErr == nil {
		c.postErr = ui.NewSignal("")
	}
}

func (c *comment) currentText() string {
	if c.textSig != nil {
		return c.textSig.Peek()
	}
	return c.text
}

func (c *comment) pending() bool { return strings.TrimSpace(c.currentText()) != "" }

func (c *comment) label() string {
	sd := "New"
	if c.side == sideOld {
		sd = "Old"
	}
	if c.start != 0 && c.start != c.line {
		return fmt.Sprintf("%s lines %d-%d", sd, min(c.start, c.line), max(c.start, c.line))
	}
	return fmt.Sprintf("%s line %d", sd, c.line)
}

var commentIDs int

func (w *window) addComment(path string, sd side, start, line int) {
	for _, c := range w.comments {
		if c.path == path && c.side == sd && c.line == line && !c.pending() {
			return
		}
	}
	// An empty draft elsewhere moves here rather than staying behind.
	w.comments = slices.DeleteFunc(w.comments, func(c *comment) bool { return !c.pending() })
	commentIDs++
	cm := &comment{
		id:      commentIDs,
		path:    path,
		side:    sd,
		start:   start,
		line:    line,
		textSig: ui.NewSignal(""),
		posting: ui.NewSignal(false),
		postErr: ui.NewSignal(""),
	}
	w.comments = append(w.comments, cm)
	w.commentsSig.Set(slices.Clone(w.comments))
	w.syncFileAnnotations(path)
}

func (w *window) deleteComment(c *comment) {
	path := c.path
	w.comments = slices.DeleteFunc(w.comments, func(o *comment) bool { return o == c })
	w.commentsSig.Set(slices.Clone(w.comments))
	w.syncFileAnnotations(path)
}

func (w *window) pendingComments() int {
	n := 0
	for _, c := range w.comments {
		if c.pending() {
			n++
		}
	}
	return n
}

func (w *window) pruneComments() {
	paths := map[string]bool{}
	for _, f := range w.files {
		paths[f.Path] = true
	}
	w.comments = slices.DeleteFunc(w.comments, func(c *comment) bool { return !paths[c.path] && !c.pending() })
	w.commentsSig.Set(slices.Clone(w.comments))
}

func (w *window) copyComments() {
	md := w.commentsMarkdown()
	if md == "" {
		return
	}
	if c := ui.Current(); c != nil {
		c.WriteClipboard(md)
		c.Toast(fmt.Sprintf("Copied %s as Markdown", plural(w.pendingComments(), "comment")))
	}
}

func fixItemsFromComments(comments []*comment) []agent.FixItem {
	var items []agent.FixItem
	for _, cm := range comments {
		if cm == nil || !cm.pending() {
			continue
		}
		sd := "additions"
		if cm.side == sideOld {
			sd = "deletions"
		}
		text := strings.TrimSpace(cm.currentText())
		if cm.start > 0 && cm.start != cm.line {
			lo, hi := min(cm.start, cm.line), max(cm.start, cm.line)
			text = fmt.Sprintf("(lines %d-%d) %s", lo, hi, text)
		}
		items = append(items, agent.FixItem{
			Group: "Review Comment",
			Path:  cm.path,
			Side:  sd,
			Line:  cm.line,
			Text:  text,
		})
	}
	return items
}

func (w *window) fixCommentsWithAI(comments []*comment, label string) {
	if w.repo == nil || w.source.kind != sourceWorkingTree {
		return
	}
	items := fixItemsFromComments(comments)
	if len(items) == 0 {
		w.toast(w.tPeek("comment.fix_empty"))
		return
	}
	rt := w.activeReviewForSource(w.source)
	if rt == nil {
		rt = w.createAISession(w.source)
	}
	w.requestAIFix(rt, items, label)
}

func (w *window) commentCard(cm *comment, f *fileState) {
	cm.ensureSignals()
	c := ui.Current()
	pal := paletteFor(c.Theme())
	ui.Column().Style(s.Padding(10, 12), s.Gap(6), s.Radius(radiusMd),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(cm.label()).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			if w.source.kind == sourcePull {
				ui.PrimaryButton(w.t("pr.add_to_review")).Disabled(cm.posting).OnClick(func() {
					cm.text = cm.textSig.Peek()
					w.addPendingReviewComment(cm)
				})
				ui.Button(w.t("pr.post_single")).Disabled(cm.posting).OnClick(func() {
					cm.text = cm.textSig.Peek()
					w.postReviewComment(cm)
				})
			} else if w.source.kind == sourceMergeRequest {
				ui.Button(w.t("comment.post")).Disabled(cm.posting).OnClick(func() {
					cm.text = cm.textSig.Peek()
					w.postMRComment(cm)
				})
			} else if w.source.kind == sourceWorkingTree && w.repo != nil {
				ui.Button(w.t("ai.fix_btn")).Disabled(func() bool {
					return strings.TrimSpace(cm.textSig.Get()) == "" || w.anyFixRunning()
				}).OnClick(func() {
					cm.text = cm.textSig.Peek()
					w.fixCommentsWithAI([]*comment{cm}, fmt.Sprintf("%s:%d", cm.path, cm.line))
				})
			}
			ui.Button(w.t("comment.insert_suggestion")).OnClick(func() {
				var snippet []string
				if f != nil && cm.side == sideNew && len(f.newLines) > 0 {
					lo := max(1, cm.start)
					hi := min(len(f.newLines), cm.line)
					for ln := lo; ln <= hi; ln++ {
						snippet = append(snippet, f.newLines[ln-1])
					}
				}
				block := "```suggestion\n" + strings.Join(snippet, "\n") + "\n```"
				cur := strings.TrimSpace(cm.textSig.Peek())
				if cur != "" {
					block = cur + "\n\n" + block
				}
				cm.textSig.Set(block)
				cm.text = block
			})
			ui.Button(w.t("diff.discard")).OnClick(func() {
				if cm.pending() {
					w.discardComment.Set(cm)
					w.discardOpen.Set(true)
				} else {
					w.deleteComment(cm)
				}
			})
		})
		inp := ui.TextInput(cm.textSig).Placeholder(func() string { return w.t("comment.placeholder") }).
			OnChange(func() {
				cm.text = cm.textSig.Peek()
			})
		inp.Multiline(true).
			AutoFocus().
			Style(s.Width(s.Fill), s.MinHeight(54))
		ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
			cm.text = cm.textSig.Peek()
			if !cm.pending() {
				return
			}
			if w.source.kind == sourcePull {
				w.postReviewComment(cm)
			} else if w.source.kind == sourceMergeRequest {
				w.postMRComment(cm)
			} else if c != nil {
				c.Toast("Comment saved")
			}
		})
		ui.Shortcut(0, ui.KeyEscape, func() {
			if !cm.pending() {
				w.deleteComment(cm)
			}
		})
		ui.Show(func() bool { return cm.postErr.Get() != "" }, func() {
			ui.Text(cm.postErr).Style(s.FontSize(fontSmall), s.TextColor(pal.delText))
		}, nil)
	})
}

type commentSegment struct {
	IsSuggestion bool
	Text         string
}

func parseSuggestionBlocks(body string) []commentSegment {
	var out []commentSegment
	rest := body
	for {
		idx := strings.Index(rest, "```suggestion")
		if idx < 0 {
			if strings.TrimSpace(rest) != "" {
				out = append(out, commentSegment{Text: strings.TrimSpace(rest)})
			}
			break
		}
		if idx > 0 {
			if pre := strings.TrimSpace(rest[:idx]); pre != "" {
				out = append(out, commentSegment{Text: pre})
			}
		}
		after := rest[idx+len("```suggestion"):]
		after = strings.TrimPrefix(after, "\r\n")
		after = strings.TrimPrefix(after, "\n")
		end := strings.Index(after, "```")
		if end < 0 {
			out = append(out, commentSegment{IsSuggestion: true, Text: strings.TrimRight(after, "\r\n")})
			break
		}
		out = append(out, commentSegment{IsSuggestion: true, Text: strings.TrimRight(after[:end], "\r\n")})
		rest = after[end+3:]
	}
	return out
}

func (w *window) renderCommentBody(pal *palette, body string, onApply func(suggestion string)) {
	segs := parseSuggestionBlocks(body)
	if len(segs) == 0 {
		ui.Text(body).Style(s.FontSize(fontBody))
		return
	}
	ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
		for _, seg := range segs {
			sg := seg
			if !sg.IsSuggestion {
				ui.Text(sg.Text).Style(s.FontSize(fontBody))
				continue
			}
			ui.Column().Style(s.Width(s.Fill), s.Radius(radiusSm), s.BorderWidth(1), s.BorderColor(pal.addBar.Alpha(0.45)),
				s.Background(pal.addBg), s.Padding(6, 8), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Text(w.t("comment.suggested_change")).Style(s.FontSize(fontMicro), s.FontWeight(s.Bold), s.TextColor(pal.addText), s.Grow(1))
					if onApply != nil {
						ui.Button(w.t("comment.apply_suggestion")).OnClick(func() { onApply(sg.Text) })
					}
				})
				ui.Text(sg.Text).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.addText))
			})
		}
	})
}

func stripCR(line string) string {
	return strings.TrimSuffix(line, "\r")
}

func expectedSuggestionContext(f *fileState, firstLine, lastLine int) (expected []string, before string, hasBefore bool, after string, hasAfter bool, totalLines int, ok bool) {
	if f == nil || firstLine <= 0 || lastLine < firstLine {
		return nil, "", false, "", false, 0, false
	}
	if len(f.newLines) > 0 && lastLine <= len(f.newLines) {
		expected = slices.Clone(f.newLines[firstLine-1 : lastLine])
		if firstLine > 1 {
			before = f.newLines[firstLine-2]
			hasBefore = true
		}
		if lastLine < len(f.newLines) {
			after = f.newLines[lastLine]
			hasAfter = true
		}
		return expected, before, hasBefore, after, hasAfter, len(f.newLines), true
	}
	if f.File == nil || len(f.Hunks) == 0 {
		return nil, "", false, "", false, 0, false
	}
	byLine := make(map[int]string)
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if l.Kind != diff.Del && l.New > 0 {
				byLine[l.New] = l.Text
			}
		}
	}
	expected = make([]string, 0, lastLine-firstLine+1)
	for ln := firstLine; ln <= lastLine; ln++ {
		txt, found := byLine[ln]
		if !found {
			return nil, "", false, "", false, 0, false
		}
		expected = append(expected, txt)
	}
	if b, found := byLine[firstLine-1]; found {
		before = b
		hasBefore = true
	}
	if a, found := byLine[lastLine+1]; found {
		after = a
		hasAfter = true
	}
	return expected, before, hasBefore, after, hasAfter, 0, true
}

func (w *window) applySuggestionToFile(f *fileState, path string, firstLine, lastLine int, replacement string) error {
	if w.repo == nil || path == "" || firstLine <= 0 || lastLine < firstLine {
		return errors.New("invalid suggestion target")
	}
	abs := filepath.Join(w.repo.Root, filepath.FromSlash(path))
	rel, err := filepath.Rel(w.repo.Root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("refusing to modify path outside repo: %s", path)
	}
	expected, before, hasBefore, after, hasAfter, totalLines, ok := expectedSuggestionContext(f, firstLine, lastLine)
	if !ok {
		w.toast(w.tf("comment.apply_stale", path))
		return errors.New("missing expected suggestion context")
	}
	info, err := os.Stat(abs)
	if err != nil {
		return err
	}
	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return err
	}
	raw := string(data)
	hasTrailingNL := strings.HasSuffix(raw, "\n")
	crlf := strings.Contains(raw, "\r\n")
	lines := splitLines(raw)
	if lastLine > len(lines) {
		w.toast(w.tf("comment.apply_stale", path))
		return errors.New("suggestion lines out of range")
	}
	for i, want := range expected {
		if stripCR(lines[firstLine-1+i]) != stripCR(want) {
			w.toast(w.tf("comment.apply_stale", path))
			return errors.New("target lines changed locally")
		}
	}
	beforeMatch := hasBefore && firstLine >= 2 && stripCR(lines[firstLine-2]) == stripCR(before)
	afterMatch := hasAfter && lastLine < len(lines) && stripCR(lines[lastLine]) == stripCR(after)
	lenChanged := totalLines > 0 && len(lines) != totalLines
	staleContext := false
	switch {
	case hasBefore && hasAfter:
		staleContext = !beforeMatch && !afterMatch
	case hasBefore && !hasAfter:
		staleContext = !beforeMatch && lenChanged
	case !hasBefore && hasAfter:
		staleContext = !afterMatch && lenChanged
	default:
		staleContext = lenChanged
	}
	if staleContext {
		w.toast(w.tf("comment.apply_stale", path))
		return errors.New("surrounding context changed locally")
	}

	repNorm := strings.ReplaceAll(replacement, "\r\n", "\n")
	repLines := strings.Split(repNorm, "\n")
	if crlf {
		for i, l := range repLines {
			repLines[i] = l + "\r"
		}
	}
	var next []string
	next = append(next, lines[:firstLine-1]...)
	next = append(next, repLines...)
	next = append(next, lines[lastLine:]...)
	out := strings.Join(next, "\n")
	if hasTrailingNL && len(next) > 0 {
		out += "\n"
	}
	if err := os.WriteFile(abs, []byte(out), mode); err != nil {
		return err
	}
	w.toast(w.tf("comment.applied_suggestion", path))
	w.refresh()
	return nil
}

// commentsMarkdown writes the pending comments as Markdown, each with the
// lines around it, for an agent or a colleague to address.
func (w *window) commentsMarkdown() string {
	index := map[string]int{}
	byPath := map[string]*fileState{}
	for i, f := range w.files {
		index[f.Path] = i
		byPath[f.Path] = f
	}
	var list []*comment
	for _, c := range w.comments {
		c.text = c.currentText()
		if c.pending() {
			list = append(list, c)
		}
	}
	if len(list) == 0 {
		return ""
	}
	slices.SortStableFunc(list, func(a, b *comment) int {
		ia, ok := index[a.path]
		if !ok {
			ia = len(w.files)
		}
		ib, ok := index[b.path]
		if !ok {
			ib = len(w.files)
		}
		if ia != ib {
			return ia - ib
		}
		if a.line != b.line {
			return a.line - b.line
		}
		return a.id - b.id
	})
	var items []string
	for i, c := range list {
		context := "No patch context available."
		if f := byPath[c.path]; f != nil {
			if ctx := commentContext(f, c); ctx != "" {
				context = ctx
			} else if f.Note != "" {
				context = f.Note
			}
		}
		fence := "```"
		for strings.Contains(context, fence) {
			fence += "`"
		}
		item := fmt.Sprintf("%d. **%s** (%s)\n\n%s\n\n%s", i+1, c.path, c.label(),
			indent3(fence+"diff\n"+context+"\n"+fence), indent3(strings.TrimSpace(c.text)))
		items = append(items, item)
	}
	out := strings.Join(items, "\n\n")
	if prefix := w.settings.ReviewCommentsPrefix; prefix != "" {
		out = prefix + "\n\n" + out
	}
	return out
}

func indent3(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = "   " + l
	}
	return strings.Join(lines, "\n")
}

func (f *fileState) canExpand() bool {
	return len(f.oldLines) > 0 && len(f.newLines) > 0 && !f.Binary && !f.Directory && !f.TooLarge
}

type lineGap struct {
	oldStart, newStart int
	count              int
}

func (f *fileState) gapBefore(i int) lineGap {
	oldPrev, newPrev := 1, 1
	if i > 0 && i-1 < len(f.Hunks) {
		h := f.Hunks[i-1]
		oldPrev = h.OldStart + h.OldLines
		newPrev = h.NewStart + h.NewLines
	}
	oldNext, newNext := len(f.oldLines)+1, len(f.newLines)+1
	if i < len(f.Hunks) {
		h := f.Hunks[i]
		oldNext = h.OldStart
		newNext = h.NewStart
	}
	c := min(oldNext-oldPrev, newNext-newPrev)
	if c < 0 {
		c = 0
	}
	return lineGap{oldStart: oldPrev, newStart: newPrev, count: c}
}

func (f *fileState) contextText(oldLine, newLine int32) string {
	if newLine > 0 && int(newLine) <= len(f.newLines) {
		return f.newLines[newLine-1]
	}
	if oldLine > 0 && int(oldLine) <= len(f.oldLines) {
		return f.oldLines[oldLine-1]
	}
	return ""
}

// commentContext returns the hunk header and the lines around a comment,
// three on either side, as a diff.
func commentContext(f *fileState, c *comment) string {
	type ctxRow struct {
		prefix   byte
		old, new int
		text     string
	}
	for _, h := range f.Hunks {
		var rows []ctxRow
		for i := 0; i < len(h.Lines); {
			l := h.Lines[i]
			if l.Kind == diff.Context {
				rows = append(rows, ctxRow{' ', l.Old, l.New, l.Text})
				i++
				continue
			}
			j := i
			for j < len(h.Lines) && h.Lines[j].Kind != diff.Context {
				j++
			}
			for _, l := range h.Lines[i:j] {
				if l.Kind == diff.Del {
					rows = append(rows, ctxRow{'-', l.Old, 0, l.Text})
				}
			}
			for _, l := range h.Lines[i:j] {
				if l.Kind == diff.Add {
					rows = append(rows, ctxRow{'+', 0, l.New, l.Text})
				}
			}
			i = j
		}
		find := func(n int) int {
			for i, r := range rows {
				if c.side == sideOld && r.prefix != '+' && r.old == n {
					return i
				}
				if c.side == sideNew && r.prefix != '-' && r.new == n {
					return i
				}
			}
			return -1
		}
		end := find(c.line)
		if end < 0 {
			continue
		}
		start := end
		if c.start != 0 {
			if s := find(c.start); s >= 0 {
				start = s
			}
		}
		lo := max(min(start, end)-3, 0)
		hi := min(max(start, end)+4, len(rows))
		var b strings.Builder
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@", h.OldStart, h.OldLines, h.NewStart, h.NewLines)
		for _, r := range rows[lo:hi] {
			var num string
			switch r.prefix {
			case '+':
				num = fmt.Sprint(r.new)
			case '-':
				num = fmt.Sprint(r.old)
			default:
				num = fmt.Sprintf("%d/%d", r.old, r.new)
			}
			fmt.Fprintf(&b, "\n%c%4s | %s", r.prefix, num, strings.TrimRight(r.text, "\r\n"))
		}
		return b.String()
	}
	return gapContext(f, c)
}

func gapContext(f *fileState, c *comment) string {
	if !f.canExpand() {
		return ""
	}
	for i := 0; i <= len(f.Hunks); i++ {
		g := f.gapBefore(i)
		start := g.newStart
		if c.side == sideOld {
			start = g.oldStart
		}
		k := c.line - start
		if k < 0 || k >= g.count {
			continue
		}
		lo, hi := max(k-3, 0), min(k+4, g.count)
		var b strings.Builder
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@", g.oldStart+lo, hi-lo, g.newStart+lo, hi-lo)
		for j := lo; j < hi; j++ {
			old, nw := g.oldStart+j, g.newStart+j
			fmt.Fprintf(&b, "\n %4s | %s", fmt.Sprintf("%d/%d", old, nw), f.contextText(int32(old), int32(nw)))
		}
		return b.String()
	}
	return ""
}
