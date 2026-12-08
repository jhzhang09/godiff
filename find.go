package main

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type findMatch struct {
	file int
	line int // 1-based line number
}

func (w *window) findBar() {
	matches := ui.NewMemoFunc(func() []findMatch {
		if !w.finding.Get() {
			return nil
		}
		q := strings.ToLower(strings.TrimSpace(w.query.Get()))
		if q == "" {
			return nil
		}
		files := w.filesSig.Get()
		var out []findMatch
		for fi, f := range files {
			if !w.hasContent(f) {
				continue
			}
			if strings.Contains(strings.ToLower(f.Path), q) {
				out = append(out, findMatch{file: fi, line: 1})
			}
			for _, h := range f.Hunks {
				for _, l := range h.Lines {
					if strings.Contains(strings.ToLower(l.Text), q) {
						ln := l.New
						if ln == 0 {
							ln = l.Old
						}
						out = append(out, findMatch{file: fi, line: ln})
					}
				}
			}
		}
		return out
	}, nil)

	ui.Effect(func() {
		ms := matches.Get()
		idx := w.matchIdx.Get()
		q := w.query.Get()
		open := w.finding.Get()
		ui.Untrack(func() struct{} {
			for _, f := range w.files {
				if f.diffState != nil {
					if open {
						f.diffState.SetFindQuery(editor.FindQuery{Text: q})
					} else {
						f.diffState.SetFindQuery(editor.FindQuery{})
					}
				}
			}
			if open && idx >= 0 && idx < len(ms) {
				m := ms[idx]
				if m.file >= 0 && m.file < len(w.files) {
					w.jumpToFileLine(w.files[m.file].Path, m.line)
				}
			}
			return struct{}{}
		})
	})

	ui.Box().Style(s.Padding(0, 12)).Children(func() {
		ui.FindBar(w.finding, w.query, func() int { return len(matches.Get()) }, w.matchIdx)
	})
}

type globalFileMatches struct {
	path  string
	items []globalLineMatch
}

type globalLineMatch struct {
	line int
	text string
}

func (w *window) globalSearchDialog() {
	ui.Dialog(w.globalSearchOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(append(roostDialogPanelStyle(pal, 640), s.Height(480))...).Children(func() {
			roostDialogHeader(pal, iconSearch, func() string { return w.t("menu.global_search") }, func() { w.globalSearchOpen.Set(false) })

			ui.TextInput(w.globalSearchQuery).Placeholder(func() string { return w.t("find.placeholder") }).AutoFocus().Style(s.Width(s.Fill))

			results := ui.NewMemoFunc(func() []globalFileMatches {
				if !w.globalSearchOpen.Get() {
					return nil
				}
				q := strings.ToLower(strings.TrimSpace(w.globalSearchQuery.Get()))
				if q == "" {
					return nil
				}
				files := w.filesSig.Get()
				var out []globalFileMatches
				total := 0
				for _, f := range files {
					if !w.hasContent(f) {
						continue
					}
					var items []globalLineMatch
					seenLine := map[int]bool{}
					for _, h := range f.Hunks {
						for _, l := range h.Lines {
							if strings.Contains(strings.ToLower(l.Text), q) {
								ln := l.New
								if ln == 0 {
									ln = l.Old
								}
								if ln > 0 && !seenLine[ln] {
									seenLine[ln] = true
									items = append(items, globalLineMatch{line: ln, text: strings.TrimSpace(l.Text)})
									total++
									if total >= 200 {
										break
									}
								}
							}
						}
						if total >= 200 {
							break
						}
					}
					if len(items) > 0 {
						out = append(out, globalFileMatches{path: f.Path, items: items})
					}
					if total >= 200 {
						break
					}
				}
				return out
			}, nil)

			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.PaddingRight(12)).Children(func() {
					ui.Dynamic(func() {
						q := strings.TrimSpace(w.globalSearchQuery.Get())
						if q == "" {
							ui.Text(w.t("find.empty_hint")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8))
							return
						}
						groups := results.Get()
						if len(groups) == 0 {
							ui.Text(w.t("find.no_matches")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8))
							return
						}
						for _, g := range groups {
							grp := g
							ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(6, 8), s.Radius(8),
								s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
								ui.Text(fmt.Sprintf("%s (%d)", grp.path, len(grp.items))).
									Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent), s.SingleLine(true))
								for _, it := range grp.items {
									item := it
									ui.ButtonBase().Label(item.text).Style(s.Width(s.Fill), s.Padding(4, 6), s.Radius(5),
										s.Hover(s.Background(pal.hover))).OnClick(func() {
										w.globalSearchOpen.Set(false)
										if w.tab.Peek() == 3 {
											w.tab.Set(w.workspaceTabForSource(w.source))
										}
										w.jumpToFileLine(grp.path, item.line)
									}).Children(func() {
										ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
											ui.Textf("L%d", item.line).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(pal.ref), s.NoShrink(true))
											ui.Text(item.text).Style(s.Font(w.codeFont()), s.FontSize(11), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
										})
									})
								}
							})
						}
					})
				})
			})
		})
	})
}
