package main

import (
	"fmt"
	"strings"

	"github.com/egoist/godiff/internal/diff"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// conflictBlockAnnotation anchors a hunk-level merge conflict action bar on a
// conflict marker line in the diff view.
type conflictBlockAnnotation struct {
	Path      string
	Index     int
	StartLine int // 0-based line index of "<<<<<<<"
	EndLine   int // 0-based line index of ">>>>>>>"
}

// findConflictBlocks scans file text for Git conflict marker blocks matching
// internal/git.resolveConflictText indexing.
func findConflictBlocks(path, text string) []*conflictBlockAnnotation {
	if text == "" || !strings.Contains(text, "<<<<<<<") {
		return nil
	}
	lines := strings.Split(text, "\n")
	var out []*conflictBlockAnnotation
	idx := 0
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "<<<<<<<") {
			continue
		}
		sep := -1
		end := -1
		for j := i + 1; j < len(lines); j++ {
			if sep < 0 && strings.HasPrefix(lines[j], "=======") {
				sep = j
				continue
			}
			if sep >= 0 && strings.HasPrefix(lines[j], ">>>>>>>") {
				end = j
				break
			}
		}
		if sep < 0 || end < 0 {
			break
		}
		out = append(out, &conflictBlockAnnotation{
			Path:      path,
			Index:     idx,
			StartLine: i,
			EndLine:   end,
		})
		idx++
		i = end
	}
	return out
}

func (w *window) conflictBlockCard(blk *conflictBlockAnnotation) {
	if blk == nil || w.repo == nil {
		return
	}
	pal := paletteFor(ui.Current().Theme())
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(5, 10),
		s.Gap(6),
		s.Radius(radiusSm),
		s.Align(s.Center),
		s.Background(pal.delBg),
		s.BorderWidth(1),
		s.BorderColor(pal.delText.Alpha(0.35)),
	).Children(func() {
		ui.Icon(iconAlert).Style(s.Width(13), s.Height(13), s.TextColor(pal.delText))
		ui.Text(w.tf("diff.conflict_block_label", blk.Index+1, blk.StartLine+1, blk.EndLine+1)).
			Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(pal.delText), s.Grow(1), s.SingleLine(true))
		ui.Button(w.t("git.accept_ours")).OnClick(func() {
			w.runGitAction(w.tfPeek("diff.resolved_block", blk.Index+1, blk.Path), func() (string, error) {
				return "", w.repo.ResolveConflictHunk(blk.Path, blk.Index, "ours")
			})
		})
		ui.Button(w.t("git.accept_theirs")).OnClick(func() {
			w.runGitAction(w.tfPeek("diff.resolved_block", blk.Index+1, blk.Path), func() (string, error) {
				return "", w.repo.ResolveConflictHunk(blk.Path, blk.Index, "theirs")
			})
		})
		ui.Button(w.t("git.accept_both")).OnClick(func() {
			w.runGitAction(w.tfPeek("diff.resolved_block", blk.Index+1, blk.Path), func() (string, error) {
				return "", w.repo.ResolveConflictHunk(blk.Path, blk.Index, "both")
			})
		})
	})
}

// buildSelectedLinesPatch creates a valid unified diff patch containing only
// the changed lines inside the 0-based selection r.
// When reverse is false (staging), the patch applies forward onto the OLD side.
// When reverse is true (unstaging / discarding via git apply -R), the patch's
// NEW side matches the current NEW text so reversing it reverts only the
// selected lines.
func buildSelectedLinesPatch(f *diff.File, r editor.DiffLineRange, reverse bool) string {
	if f == nil || len(f.Hunks) == 0 || r.End < r.Start {
		return ""
	}
	selStart := r.Start + 1
	selEnd := r.End + 1
	oldPath := f.OldPath
	if oldPath == "" {
		oldPath = f.Path
	}

	var hunksOut strings.Builder
	delta := 0
	for _, h := range f.Hunks {
		hasSelected := false
		for _, l := range h.Lines {
			if lineInSelection(l, r.Side, selStart, selEnd) {
				hasSelected = true
				break
			}
		}
		if !hasSelected {
			continue
		}

		var body strings.Builder
		oldCount, newCount := 0, 0
		for _, l := range h.Lines {
			sel := lineInSelection(l, r.Side, selStart, selEnd)
			switch l.Kind {
			case diff.Context:
				body.WriteByte(' ')
				body.WriteString(l.Text)
				body.WriteByte('\n')
				if l.NoNewline {
					body.WriteString("\\ No newline at end of file\n")
				}
				oldCount++
				newCount++
			case diff.Add:
				if sel {
					body.WriteByte('+')
					body.WriteString(l.Text)
					body.WriteByte('\n')
					if l.NoNewline {
						body.WriteString("\\ No newline at end of file\n")
					}
					newCount++
				} else if reverse {
					// Unselected addition exists in NEW; keep it as context for -R.
					body.WriteByte(' ')
					body.WriteString(l.Text)
					body.WriteByte('\n')
					if l.NoNewline {
						body.WriteString("\\ No newline at end of file\n")
					}
					oldCount++
					newCount++
				}
			case diff.Del:
				if sel {
					body.WriteByte('-')
					body.WriteString(l.Text)
					body.WriteByte('\n')
					if l.NoNewline {
						body.WriteString("\\ No newline at end of file\n")
					}
					oldCount++
				} else if !reverse {
					// Unselected deletion exists in OLD; keep it as context when staging forward.
					body.WriteByte(' ')
					body.WriteString(l.Text)
					body.WriteByte('\n')
					if l.NoNewline {
						body.WriteString("\\ No newline at end of file\n")
					}
					oldCount++
					newCount++
				}
			}
		}
		if oldCount == 0 && newCount == 0 {
			continue
		}
		oldStart := h.OldStart
		newStart := h.OldStart + delta
		if reverse {
			newStart = h.NewStart
			oldStart = h.NewStart + delta
		}
		if oldCount == 0 && oldStart > 0 {
			oldStart--
		}
		if newCount == 0 && newStart > 0 {
			newStart--
		}
		fmt.Fprintf(&hunksOut, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		hunksOut.WriteString(body.String())
		if reverse {
			delta += oldCount - newCount
		} else {
			delta += newCount - oldCount
		}
	}

	if hunksOut.Len() == 0 {
		return ""
	}
	var out strings.Builder
	fmt.Fprintf(&out, "--- a/%s\n+++ b/%s\n", oldPath, f.Path)
	out.WriteString(hunksOut.String())
	return out.String()
}

func lineInSelection(l diff.Line, sd editor.DiffSide, selStart, selEnd int) bool {
	switch l.Kind {
	case diff.Add:
		return sd == editor.DiffNew && l.New >= selStart && l.New <= selEnd
	case diff.Del:
		return sd == editor.DiffOld && l.Old >= selStart && l.Old <= selEnd
	default:
		return false
	}
}

func (w *window) stageSelectedLines(f *fileState, r editor.DiffLineRange) {
	if w.repo == nil || f == nil {
		return
	}
	patch := buildSelectedLinesPatch(f.File, r, false)
	if patch == "" {
		w.toast(w.tPeek("diff.no_selected_changes"))
		return
	}
	repo := w.repo
	p := f.Path
	go func() {
		err := repo.StagePatch(patch)
		w.postUI(func() {
			if err != nil {
				w.toastErr("diff.stage_lines_failed", err)
				return
			}
			if c := ui.Current(); c != nil {
				c.ToastAction(w.tf("diff.staged_lines", p), w.tPeek("diff.undo"), func() {
					go func() {
						_ = repo.UnstagePatch(patch)
						w.postUI(func() { w.refresh() })
					}()
				})
			}
			w.refresh()
		})
	}()
}

func (w *window) unstageSelectedLines(f *fileState, r editor.DiffLineRange) {
	if w.repo == nil || f == nil {
		return
	}
	patch := buildSelectedLinesPatch(f.File, r, true)
	if patch == "" {
		w.toast(w.tPeek("diff.no_selected_changes"))
		return
	}
	repo := w.repo
	p := f.Path
	go func() {
		err := repo.UnstagePatch(patch)
		w.postUI(func() {
			if err != nil {
				w.toastErr("diff.unstage_lines_failed", err)
				return
			}
			if c := ui.Current(); c != nil {
				c.ToastAction(w.tf("diff.unstaged_lines", p), w.tPeek("diff.undo"), func() {
					go func() {
						_ = repo.StagePatch(patch)
						w.postUI(func() { w.refresh() })
					}()
				})
			}
			w.refresh()
		})
	}()
}

func (w *window) discardSelectedLines(f *fileState, r editor.DiffLineRange) {
	if w.repo == nil || f == nil {
		return
	}
	patch := buildSelectedLinesPatch(f.File, r, true)
	if patch == "" {
		w.toast(w.tPeek("diff.no_selected_changes"))
		return
	}
	repo := w.repo
	p := f.Path
	go func() {
		err := repo.DiscardPatch(patch)
		w.postUI(func() {
			if err != nil {
				w.toastErr("diff.discard_lines_failed", err)
				return
			}
			w.toast(w.tf("diff.discarded_lines", p))
			w.refresh()
		})
	}()
}
