package main

import (
	"fmt"
	"strings"

	"github.com/egoist/godiff/internal/diff"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type findMatch struct {
	file int
	line int // 从 1 开始的行号
	side side
}

func searchLineLocation(l diff.Line) (side, int) {
	if l.New == 0 {
		return sideOld, l.Old
	}
	return sideNew, l.New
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
						sd, ln := searchLineLocation(l)
						out = append(out, findMatch{file: fi, line: ln, side: sd})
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
			if open && idx >= 0 && idx < len(ms) && w.pendingReveal.Peek() == nil {
				m := ms[idx]
				if m.file >= 0 && m.file < len(w.files) {
					w.revealFileLocation(w.files[m.file], m.side, m.line)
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
	file  *fileState
	items []globalLineMatch
}

type globalLineMatch struct {
	side side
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
					for _, h := range f.Hunks {
						for _, l := range h.Lines {
							if strings.Contains(strings.ToLower(l.Text), q) {
								sd, ln := searchLineLocation(l)
								if ln > 0 {
									items = append(items, globalLineMatch{line: ln, side: sd, text: strings.TrimSpace(l.Text)})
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
						out = append(out, globalFileMatches{file: f, items: items})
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
							ui.Text(w.t("find.empty_hint")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Padding(8))
							return
						}
						groups := results.Get()
						if len(groups) == 0 {
							ui.Text(w.t("find.no_matches")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Padding(8))
							return
						}
						for _, g := range groups {
							grp := g
							ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(6, 8), s.Radius(radiusMd),
								s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
								ui.Text(fmt.Sprintf("%s (%d)", grp.file.Path, len(grp.items))).
									Style(s.FontSize(fontSmall), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent), s.SingleLine(true))
								for _, it := range grp.items {
									item := it
									ui.ButtonBase().Label(item.text).Style(s.Width(s.Fill), s.Padding(4, 6), s.Radius(radiusSm),
										s.Hover(s.Background(pal.hover))).OnClick(func() {
										w.globalSearchOpen.Set(false)
										w.commitOpen.Set(false)
										w.tab.Set(w.workspaceTabForSource(w.source))
										w.revealFileLocation(grp.file, item.side, item.line)
									}).Children(func() {
										ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
											prefix := "L"
											if item.side == sideOld {
												prefix = "−L"
											}
											ui.Textf("%s%d", prefix, item.line).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.ref), s.NoShrink(true))
											ui.Text(item.text).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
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
