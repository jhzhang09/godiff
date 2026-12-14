package main

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/egoist/godiff/internal/diff"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type findMatch struct {
	file int
	line int // 1-based line number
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

type searchMatcher struct {
	query         string
	caseSensitive bool
	useRegex      bool
	re            *regexp.Regexp
	lowerQ        string
}

func compileSearchMatcher(query string, caseSensitive, useRegex bool) (*searchMatcher, error) {
	if query == "" {
		return nil, nil
	}
	m := &searchMatcher{
		query:         query,
		caseSensitive: caseSensitive,
		useRegex:      useRegex,
		lowerQ:        strings.ToLower(query),
	}
	if useRegex {
		pat := query
		if !caseSensitive {
			pat = "(?i)" + pat
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return nil, err
		}
		m.re = re
	}
	return m, nil
}

func (m *searchMatcher) Match(line string) bool {
	if m == nil {
		return false
	}
	if m.re != nil {
		return m.re.MatchString(line)
	}
	if m.caseSensitive {
		return strings.Contains(line, m.query)
	}
	return strings.Contains(strings.ToLower(line), m.lowerQ)
}

func (m *searchMatcher) ReplaceAll(src, repl string) (string, int) {
	if m == nil {
		return src, 0
	}
	if m.re != nil {
		count := len(m.re.FindAllStringIndex(src, -1))
		if count == 0 {
			return src, 0
		}
		return m.re.ReplaceAllString(src, repl), count
	}
	if m.caseSensitive {
		count := strings.Count(src, m.query)
		if count == 0 {
			return src, 0
		}
		return strings.ReplaceAll(src, m.query, repl), count
	}
	// Case-insensitive literal replacement via quoted regex.
	re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(m.query))
	count := len(re.FindAllStringIndex(src, -1))
	if count == 0 {
		return src, 0
	}
	return re.ReplaceAllLiteralString(src, repl), count
}

func (w *window) replaceInFileState(f *fileState, m *searchMatcher, repl string) int {
	if f == nil || m == nil || !w.isFileEditable(f) {
		return 0
	}
	w.ensureFileBuffers(f)
	if f.newBuf == nil {
		return 0
	}
	orig := f.newBuf.String()
	updated, count := m.ReplaceAll(orig, repl)
	if count == 0 || updated == orig {
		return 0
	}
	f.newBuf.Set(updated)
	f.newText = updated
	f.newLines = splitLines(updated)
	if f.dirty != nil {
		f.dirty.Set(true)
	}
	return count
}

func (w *window) globalSearchDialog() {
	ui.Dialog(w.globalSearchOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(append(roostDialogPanelStyle(pal, 700), s.Height(540))...).Children(func() {
			roostDialogHeader(pal, iconSearch, func() string { return w.t("menu.global_search") }, func() { w.globalSearchOpen.Set(false) })

			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				ui.TextInput(w.globalSearchQuery).Placeholder(func() string { return w.t("find.placeholder") }).AutoFocus().Style(s.Grow(1))
				ui.Button("Aa").Tooltip(func() string { return w.t("find.case_sensitive") }).Style(
					s.Background(func() s.Color {
						if w.globalSearchCase != nil && w.globalSearchCase.Get() {
							return s.Palette.Accent.Alpha(0.18)
						}
						return s.Transparent
					}),
				).OnClick(func() {
					w.globalSearchCase.Update(func(v bool) bool { return !v })
				})
				ui.Button(".*").Tooltip(func() string { return w.t("find.regex") }).Style(
					s.Background(func() s.Color {
						if w.globalSearchRegex != nil && w.globalSearchRegex.Get() {
							return s.Palette.Accent.Alpha(0.18)
						}
						return s.Transparent
					}),
				).OnClick(func() {
					w.globalSearchRegex.Update(func(v bool) bool { return !v })
				})
				ui.Show(func() bool { return w.sourceSig.Get().kind == sourceWorkingTree }, func() {
					ui.Button(func() string { return w.t("find.replace_toggle") }).OnClick(func() {
						w.globalSearchShowReplace.Update(func(v bool) bool { return !v })
					})
				}, nil)
			})

			ui.Dynamic(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.Segmented(w.globalSearchScope, w.t("find.scope_hunks"), w.t("find.scope_full"))
					ui.Box().Style(s.Grow(1))
				})
			})

			ui.Show(func() bool {
				return w.sourceSig.Get().kind == sourceWorkingTree && w.globalSearchShowReplace != nil && w.globalSearchShowReplace.Get()
			}, func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.TextInput(w.globalSearchReplace).Placeholder(func() string { return w.t("find.replace_ph") }).Style(s.Grow(1))
					ui.PrimaryButton(w.t("find.replace_all")).OnClick(func() {
						q := w.globalSearchQuery.Peek()
						m, err := compileSearchMatcher(q, w.globalSearchCase.Peek(), w.globalSearchRegex.Peek())
						if err != nil || m == nil {
							return
						}
						repl := w.globalSearchReplace.Peek()
						totalReplaced := 0
						filesTouched := 0
						for _, f := range w.filesSig.Peek() {
							if n := w.replaceInFileState(f, m, repl); n > 0 {
								totalReplaced += n
								filesTouched++
							}
						}
						if totalReplaced > 0 {
							w.toast(w.tfPeek("find.replaced_summary", totalReplaced, filesTouched))
							w.globalSearchQuery.Update(func(v string) string { return v })
						} else {
							w.toast(w.tPeek("find.no_matches"))
						}
					})
				})
			}, nil)

			type searchResult struct {
				groups    []globalFileMatches
				total     int
				truncated bool
				err       string
			}

			results := ui.NewMemoFunc(func() searchResult {
				if !w.globalSearchOpen.Get() {
					return searchResult{}
				}
				q := w.globalSearchQuery.Get()
				if strings.TrimSpace(q) == "" {
					return searchResult{}
				}
				caseSens := w.globalSearchCase != nil && w.globalSearchCase.Get()
				useRegex := w.globalSearchRegex != nil && w.globalSearchRegex.Get()
				scopeFull := w.globalSearchScope != nil && w.globalSearchScope.Get() == 1
				m, err := compileSearchMatcher(q, caseSens, useRegex)
				if err != nil {
					return searchResult{err: err.Error()}
				}
				files := w.filesSig.Get()
				var out []globalFileMatches
				total := 0
				const maxMatches = 500
				truncated := false
				for _, f := range files {
					if !w.hasContent(f) {
						continue
					}
					var items []globalLineMatch
					if scopeFull {
						lines := f.newLines
						if f.newBuf != nil {
							lines = splitLines(f.newBuf.String())
						}
						for idx, lineText := range lines {
							if m.Match(lineText) {
								items = append(items, globalLineMatch{line: idx + 1, side: sideNew, text: strings.TrimSpace(lineText)})
								total++
								if total >= maxMatches {
									truncated = true
									break
								}
							}
						}
					} else {
						for _, h := range f.Hunks {
							for _, l := range h.Lines {
								if m.Match(l.Text) {
									sd, ln := searchLineLocation(l)
									if ln > 0 {
										items = append(items, globalLineMatch{line: ln, side: sd, text: strings.TrimSpace(l.Text)})
										total++
										if total >= maxMatches {
											truncated = true
											break
										}
									}
								}
							}
							if truncated {
								break
							}
						}
					}
					if len(items) > 0 {
						out = append(out, globalFileMatches{file: f, items: items})
					}
					if truncated {
						break
					}
				}
				return searchResult{groups: out, total: total, truncated: truncated}
			}, nil)

			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.PaddingRight(12)).Children(func() {
					ui.Dynamic(func() {
						q := strings.TrimSpace(w.globalSearchQuery.Get())
						if q == "" {
							ui.Text(w.t("find.empty_hint")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Padding(8))
							return
						}
						res := results.Get()
						if res.err != "" {
							ui.Box().Style(s.Padding(8, 10), s.Radius(radiusSm), s.Background(pal.delBg)).Children(func() {
								ui.Text(res.err).Style(s.FontSize(fontSmall), s.TextColor(pal.delText))
							})
							return
						}
						if len(res.groups) == 0 {
							ui.Text(w.t("find.no_matches")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Padding(8))
							return
						}
						summary := w.tf("find.match_count", res.total, len(res.groups))
						if res.truncated {
							summary += " +"
						}
						ui.Text(summary).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
						showRepl := w.sourceSig.Get().kind == sourceWorkingTree && w.globalSearchShowReplace != nil && w.globalSearchShowReplace.Get()
						for _, g := range res.groups {
							grp := g
							ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(6, 8), s.Radius(radiusMd),
								s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
									ui.Text(fmt.Sprintf("%s (%d)", grp.file.Path, len(grp.items))).
										Style(s.FontSize(fontSmall), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
									if showRepl && w.isFileEditable(grp.file) {
										ui.Button(w.t("find.replace_file")).OnClick(func() {
											m, err := compileSearchMatcher(w.globalSearchQuery.Peek(), w.globalSearchCase.Peek(), w.globalSearchRegex.Peek())
											if err != nil || m == nil {
												return
											}
											if n := w.replaceInFileState(grp.file, m, w.globalSearchReplace.Peek()); n > 0 {
												w.toast(w.tfPeek("find.replaced_summary", n, 1))
											}
										})
									}
								})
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
