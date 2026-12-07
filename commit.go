package main

import (
	"strings"

	"github.com/egoist/godiff/internal/diff"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *window) toggleCommit() {
	next := !w.commitOpen.Peek()
	w.commitOpen.Set(next)
	if next {
		w.commitDone.Set("")
		w.commitErr.Set("")
		w.reconcileCommitPaths()
		w.commitTick.Update(func(n int) int { return n + 1 })
	}
}

func (w *window) reconcileCommitPaths() {
	if w.commitPaths == nil {
		w.commitPaths = map[string]bool{}
	}
	present := map[string]bool{}
	for _, f := range w.files {
		if f.Directory && strings.HasPrefix(f.Path, "Untracked files not shown") {
			continue
		}
		present[f.Path] = true
		if _, ok := w.commitPaths[f.Path]; !ok {
			if f.Section == diff.SectionStaged || !w.settingsSnapshot().SplitStagedUnstaged {
				w.commitPaths[f.Path] = true
			}
		}
	}
	for p := range w.commitPaths {
		if !present[p] {
			delete(w.commitPaths, p)
		}
	}
}

func (w *window) commitFiles() []*fileState {
	seen := map[string]bool{}
	var out []*fileState
	for _, f := range w.files {
		if f.Directory && strings.HasPrefix(f.Path, "Untracked files not shown") {
			continue
		}
		if seen[f.Path] {
			continue
		}
		seen[f.Path] = true
		out = append(out, f)
	}
	return out
}

func (w *window) commitView() {
	c := ui.Current()
	pal := paletteFor(c.Theme())
	w.reconcileCommitPaths()

	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Background(pal.appBg)).Children(func() {
		// Header
		ui.Row().Style(s.Padding(12, 20), s.Gap(12), s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.cardBorder)).Children(func() {
			ui.Text("Commit").Style(s.FontSize(20), s.FontWeight(s.Bold))
			if w.branch != "" {
				chip(pal, iconBranch, w.branch, pal.ref)
			}
			ui.Box().Style(s.Grow(1))
			ui.Button("Cancel").OnClick(func() { w.commitOpen.Set(false) })
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.MaxWidth(760), s.Width(s.Fill), s.Margin(0, s.AutoMargin), s.Padding(24, 24, 32), s.Gap(12)).Children(func() {
				ui.Show(func() bool { return w.commitDone.Get() != "" }, func() {
					ui.Row().Style(s.Gap(10), s.Padding(12, 14), s.Radius(10), s.Align(s.Center),
						s.Background(pal.viewed.Alpha(0.10)), s.BorderWidth(1), s.BorderColor(pal.viewed.Alpha(0.25))).Children(func() {
						ui.Icon(iconCheckCircle).Style(s.Width(20), s.Height(20), s.TextColor(pal.viewed))
						ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
							ui.Text("Committed " + plural(w.committedFiles, "file")).Style(s.FontWeight(s.Bold))
							ui.Textf("%s · onto %s", w.commitDone, w.branchSig).
								Style(s.Font(w.codeFont()), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						})
						ui.PrimaryButton("Done").OnClick(func() {
							w.commitOpen.Set(false)
							w.refresh()
						})
					})
				}, nil)

				ui.Show(func() bool { return w.commitErr.Get() != "" }, func() {
					ui.Box().Style(s.Padding(10, 12), s.Radius(8), s.Background(pal.delBg)).Children(func() {
						ui.Text(w.commitErr).Style(s.FontSize(12), s.TextColor(pal.delText))
					})
				}, nil)

				submit := func() {
					if w.commitBusy.Peek() || strings.TrimSpace(w.commitSubject.Peek()) == "" {
						return
					}
					w.makeCommit()
				}

				ui.Text("Subject").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(w.commitSubject).Placeholder("Summarize your changes…").OnSubmit(submit).AutoFocus().Style(s.Width(s.Fill))

				ui.Text("Description").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(w.commitBody).Placeholder("Optional details…").Multiline(true).Style(s.Width(s.Fill), s.MinHeight(96))

				ui.Dynamic(func() {
					_ = w.commitTick.Get()
					files := w.commitFiles()
					chosen := 0
					for _, f := range files {
						if w.commitPaths[f.Path] {
							chosen++
						}
					}
					ui.Row().Style(s.Align(s.Center), s.PaddingTop(6)).Children(func() {
						ui.Textf("Files (%d of %d selected)", chosen, len(files)).
							Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Grow(1))
						ui.Button("Select All").OnClick(func() {
							for _, f := range files {
								w.commitPaths[f.Path] = true
							}
							w.commitTick.Update(func(n int) int { return n + 1 })
						})
						ui.Button("Select None").OnClick(func() {
							for _, f := range files {
								w.commitPaths[f.Path] = false
							}
							w.commitTick.Update(func(n int) int { return n + 1 })
						})
					})
					ui.Column().Style(s.Radius(10), s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
						for _, f := range files {
							fs := f
							checked := ui.NewSignal(w.commitPaths[fs.Path])
							ui.Row().Style(s.Padding(8, 12), s.Gap(8), s.Align(s.Center),
								s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.cardBorder)).Children(func() {
								ui.Checkbox(checked, fs.Path).OnChange(func() {
									w.commitPaths[fs.Path] = checked.Peek()
									w.commitTick.Update(func(n int) int { return n + 1 })
								})
								ui.Box().Style(s.Grow(1))
								if fs.Additions > 0 {
									ui.Textf("+%d", fs.Additions).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(pal.addText))
								}
								if fs.Deletions > 0 {
									ui.Textf("−%d", fs.Deletions).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(pal.delText))
								}
							})
						}
					})
					ui.Row().Style(s.Justify(s.End), s.Gap(8), s.PaddingTop(8)).Children(func() {
						ui.Button("Cancel").OnClick(func() { w.commitOpen.Set(false) })
						ui.PrimaryButton(func() string {
							if w.commitBusy.Get() {
								return "Committing…"
							}
							return "Commit"
						}).Disabled(func() bool {
							return w.commitBusy.Get() || strings.TrimSpace(w.commitSubject.Get()) == "" || chosen == 0
						}).OnClick(submit)
					})
				})
			})
		})
	})
}

func (w *window) makeCommit() {
	if w.repo == nil {
		return
	}
	var paths []string
	for _, f := range w.commitFiles() {
		if w.commitPaths[f.Path] {
			paths = append(paths, f.Path)
		}
	}
	if len(paths) == 0 {
		return
	}
	msg := strings.TrimSpace(w.commitSubject.Peek())
	if body := strings.TrimSpace(w.commitBody.Peek()); body != "" {
		msg += "\n\n" + body
	}
	w.commitBusy.Set(true)
	w.commitErr.Set("")
	go func() {
		hash, err := w.repo.CommitChanges(msg, paths)
		w.postUI(func() {
			w.commitBusy.Set(false)
			if err != nil {
				w.commitErr.Set(err.Error())
				return
			}
			w.committedFiles = len(paths)
			w.commitDone.Set(hash)
			w.commitSubject.Set("")
			w.commitBody.Set("")
			w.refresh()
			go w.loadHistory()
		})
	}()
}
