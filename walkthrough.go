package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/agent"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type walkthroughState struct {
	result       *agent.Walkthrough
	running      bool
	progress     string
	steps        []string
	started      time.Time
	err          string
	cancel       context.CancelFunc
	agent        string
	step         int
	reviewed     map[string]bool
	checked      bool
	showOverview bool
}

var runWalkthroughAgent = agent.RunWalkthrough

func walkthroughPath(root string, src source) string {
	return filepath.Join(configDir(), "walkthroughs", analysisKey(root, src)+".json")
}

func (w *window) walkthroughFor(src source) *walkthroughState {
	if w.walkthroughs == nil {
		w.walkthroughs = map[source]*walkthroughState{}
	}
	st := w.walkthroughs[src]
	if st == nil {
		st = &walkthroughState{reviewed: map[string]bool{}}
		w.walkthroughs[src] = st
	}
	return st
}

func (w *window) loadSavedWalkthrough(src source) {
	st := w.walkthroughFor(src)
	if st.checked {
		return
	}
	st.checked = true
	p := walkthroughPath(w.repo.Root, src)
	if data, err := os.ReadFile(p); err == nil {
		var wt agent.Walkthrough
		if json.Unmarshal(data, &wt) == nil && len(wt.Steps) > 0 {
			st.result = &wt
			w.walkthroughTick.Update(func(n int) int { return n + 1 })
		}
	}
}

func (w *window) saveWalkthrough(src source, wt *agent.Walkthrough) {
	p := walkthroughPath(w.repo.Root, src)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	if data, err := json.MarshalIndent(wt, "", "  "); err == nil {
		os.WriteFile(p, data, 0o644)
	}
}

func (w *window) startWalkthrough() {
	src := w.source
	st := w.walkthroughFor(src)
	if st.running {
		return
	}
	ag, ok := w.chosenAgent()
	if !ok {
		st.err = "No coding agent found (install claude, codex, opencode, or pi)."
		w.walkthroughTick.Update(func(n int) int { return n + 1 })
		return
	}
	files := w.filesSig.Peek()
	if len(files) == 0 {
		st.err = "No changes to walk through."
		w.walkthroughTick.Update(func(n int) int { return n + 1 })
		return
	}
	req := w.agentRequest(files)
	req.CustomPrompt = w.settingsSnapshot().WalkthroughPrompt
	ctx, cancel := context.WithCancel(context.Background())
	st.running = true
	st.err = ""
	st.progress = "Starting " + ag.Label + "…"
	st.steps = []string{st.progress}
	st.started = time.Now()
	st.cancel = cancel
	st.agent = ag.Label
	w.walkthroughTick.Update(func(n int) int { return n + 1 })

	c := w.ctx
	if c != nil {
		go func() {
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					c.Post(func() {
						if st.running {
							w.walkthroughTick.Update(func(n int) int { return n + 1 })
						}
					})
				}
			}
		}()
	}
	go func() {
		defer cancel()
		wt, err := runWalkthroughAgent(ctx, ag, req, func(msg string) {
			if c != nil {
				c.Post(func() {
					st.progress = msg
					recordStep(&st.steps, msg)
					w.walkthroughTick.Update(func(n int) int { return n + 1 })
				})
			}
		})
		done := func() {
			st.running = false
			st.cancel = nil
			if err != nil {
				if ctx.Err() == nil {
					st.err = err.Error()
				}
			} else {
				st.result = wt
				st.step = 0
				w.saveWalkthrough(src, wt)
			}
			w.walkthroughTick.Update(func(n int) int { return n + 1 })
		}
		if c != nil {
			c.Post(done)
		} else {
			done()
		}
	}()
}

func (w *window) stopWalkthrough() {
	st := w.walkthroughFor(w.source)
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.running = false
	w.walkthroughTick.Update(func(n int) int { return n + 1 })
}

func (w *window) stepWalkthrough(delta int) {
	st := w.walkthroughFor(w.source)
	if st.result == nil || len(st.result.Steps) == 0 {
		return
	}
	next := st.step + delta
	if next < 0 {
		next = 0
	}
	if next >= len(st.result.Steps) {
		next = len(st.result.Steps) - 1
	}
	st.step = next
	w.walkthroughTick.Update(func(n int) int { return n + 1 })
}

type wtSectionGroup struct {
	label   string
	indices []int
}

func stepSectionLabel(step agent.WalkthroughStep, files []*fileState) string {
	if s := strings.TrimSpace(step.Section); s != "" {
		return strings.ToUpper(s)
	}
	for _, p := range step.Files {
		for _, f := range files {
			if f.Path == p {
				switch kinds[kindOf(f.File)].key {
				case "tests":
					return "TESTS"
				case "docs":
					return "GUIDE"
				case "config", "deps":
					return "CONFIG"
				case "generated":
					return "GENERATED"
				default:
					return "CORE"
				}
			}
		}
	}
	return "CORE"
}

func groupWalkthroughSteps(steps []agent.WalkthroughStep, files []*fileState) []wtSectionGroup {
	var groups []wtSectionGroup
	for i, st := range steps {
		lbl := stepSectionLabel(st, files)
		if n := len(groups); n > 0 && groups[n-1].label == lbl {
			groups[n-1].indices = append(groups[n-1].indices, i)
		} else {
			groups = append(groups, wtSectionGroup{label: lbl, indices: []int{i}})
		}
	}
	return groups
}

func sectionIcon(label string) *ui.SVG {
	switch label {
	case "TESTS", "TEST":
		return iconCheckCircle
	case "GUIDE", "DOCS":
		return iconFile
	case "UI", "VIEW":
		return iconLayers
	default:
		return iconSparkle
	}
}

func (w *window) walkthroughSidebar(pal *palette) {
	filterEl := ui.TextInput(w.filter).Placeholder("Filter files (⌘P)").Label("Filter files")
	ui.Box().Style(s.Padding(0, 10, 8)).Children(func() {
		filterEl.Style(s.Width(s.Fill))
	})
	ui.Shortcut(ui.Cmd, ui.KeyP, func() { filterEl.Focus() })

	ui.Dynamic(func() {
		_ = w.walkthroughTick.Get()
		src := w.sourceSig.Get()
		files := w.filesSig.Get()
		q := strings.ToLower(strings.TrimSpace(w.filter.Get()))
		st := w.walkthroughFor(src)

		if st.result == nil {
			ui.Column().Style(s.Grow(1), s.Padding(16, 14), s.Gap(6)).Children(func() {
				ui.Text("REVIEW FOCUS").Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
				ui.Text("Generate an AI walkthrough to explore these changes step by step.").
					Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			return
		}

		focus := strings.TrimSpace(st.result.Focus)
		if focus == "" {
			focus = st.result.Title
		}
		ui.Column().Style(s.Padding(6, 14, 10), s.Gap(3),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.cardBorder)).Children(func() {
			ui.Text("REVIEW FOCUS").Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
			ui.Text(focus).Style(s.FontSize(12), s.FontWeight(s.Medium))
		})

		byPath := make(map[string]*fileState, len(files))
		for _, f := range files {
			byPath[f.Path] = f
		}

		groups := groupWalkthroughSteps(st.result.Steps, files)
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Padding(10, 10, 16), s.Gap(10)).Children(func() {
				for _, g := range groups {
					ui.Column().Style(s.Gap(2)).Children(func() {
						ui.Row().Style(s.Padding(2, 6, 4), s.Gap(5), s.Align(s.Center)).Children(func() {
							ui.Icon(sectionIcon(g.label)).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
							ui.Text(g.label).Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
						})
						for gi, idx := range g.indices {
							stepIdx := idx
							step := st.result.Steps[stepIdx]
							if q != "" {
								match := strings.Contains(strings.ToLower(step.Title), q)
								for _, p := range step.Files {
									if strings.Contains(strings.ToLower(p), q) {
										match = true
										break
									}
								}
								if !match {
									continue
								}
							}
							active := st.step == stepIdx
							done := st.reviewed[step.ID]
							isLastInGroup := gi == len(g.indices)-1

							ui.Row().Style(s.Align(s.Stretch), s.Gap(6)).OnClick(func() {
								st.step = stepIdx
								w.walkthroughTick.Update(func(n int) int { return n + 1 })
							}).Children(func() {
								// Timeline rail
								ui.Column().Style(s.Width(20), s.Align(s.Center), s.NoShrink(true)).Children(func() {
									topCol := pal.cardBorder
									if gi == 0 {
										topCol = s.Transparent
									}
									ui.Box().Style(s.Width(1.5), s.Height(7), s.Background(topCol))

									// Status node
									if done {
										ui.Box().Style(s.Width(16), s.Height(16), s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
											s.Background(pal.viewed)).Children(func() {
											ui.Icon(iconCheck).Style(s.Width(10), s.Height(10), s.TextColor(s.Hex("#ffffff")))
										})
									} else if active {
										ui.Box().Style(s.Width(16), s.Height(16), s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
											s.Background(s.Palette.Accent.Alpha(0.22))).Children(func() {
											ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(s.Palette.Accent))
										})
									} else {
										ui.Box().Style(s.Width(16), s.Height(16), s.Radius(8),
											s.Background(pal.codeBg), s.BorderWidth(1.5), s.BorderColor(pal.cardBorder))
									}

									botCol := pal.cardBorder
									if isLastInGroup {
										botCol = s.Transparent
									}
									ui.Box().Style(s.Width(1.5), s.Grow(1), s.Background(botCol))
								})

								// Step card
								cardStyle := []s.Attr{
									s.Grow(1), s.MinWidth(0), s.Padding(6, 9), s.Radius(8), s.Gap(3),
									s.Hover(s.Background(pal.hover)),
								}
								if active {
									cardStyle = append(cardStyle,
										s.Background(s.Palette.Accent.Alpha(0.11)),
										s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.30)),
									)
								}
								ui.Column().Style(cardStyle...).Children(func() {
									titleWt := s.Regular
									titleCol := s.Palette.Text
									if active {
										titleWt = s.Semibold
									}
									ui.Text(fmt.Sprintf("%d  %s", stepIdx+1, step.Title)).
										Style(s.FontSize(12), s.FontWeight(titleWt), s.TextColor(titleCol), s.NoWrap(true))

									maxFiles := min(4, len(step.Files))
									for _, p := range step.Files[:maxFiles] {
										fs := byPath[p]
										ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
											ui.Text(filepath.Base(p)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted),
												s.Grow(1), s.MinWidth(0), s.Shrink(1), s.NoWrap(true))
											if fs != nil {
												if fs.Additions > 0 {
													ui.Textf("+%d", fs.Additions).Style(s.Font(w.codeFont()), s.FontSize(10), s.TextColor(pal.addText))
												}
												if fs.Deletions > 0 {
													ui.Textf("−%d", fs.Deletions).Style(s.Font(w.codeFont()), s.FontSize(10), s.TextColor(pal.delText))
												}
											}
										})
									}
									if len(step.Files) > maxFiles {
										ui.Textf("+%d more", len(step.Files)-maxFiles).
											Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
									}
								})
							})
						}
					})
				}
			})
		})
	})

	w.sidebarFooter(pal)
}

func (w *window) walkthroughSurface() {
	c := ui.Current()
	pal := paletteFor(c.Theme())

	ui.Dynamic(func() {
		_ = w.walkthroughTick.Get()
		src := w.sourceSig.Get()
		st := w.walkthroughFor(src)
		files := w.filesSig.Get()

		if st.result == nil {
			w.walkthroughEmptySurface(pal, st)
			return
		}

		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Background(pal.appBg)).Children(func() {
			// Zone 1: Pinned Horizontal Metro Stepper Bar
			w.walkthroughStepperBar(pal, st, files)

			// Zone 2: Scrollable Editorial Narrative + Above-the-Fold Diff Cards
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.MaxWidth(1040), s.Width(s.Fill), s.Margin(0, s.AutoMargin), s.Padding(20, 28, 36), s.Gap(16)).Children(func() {
					if st.err != "" {
						ui.Box().Style(s.Padding(10, 14), s.Radius(8), s.Background(pal.delBg),
							s.BorderWidth(1), s.BorderColor(pal.delBar.Alpha(0.35))).Children(func() {
							ui.Text(st.err).Style(s.FontSize(12), s.TextColor(pal.delText))
						})
					}

					if st.showOverview && strings.TrimSpace(st.result.Overview) != "" {
						ui.Column().Style(s.Padding(14, 18), s.Radius(10), s.Gap(6),
							s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
							ui.Row().Style(s.Align(s.Center)).Children(func() {
								ui.Text(st.result.Title).Style(s.FontSize(14), s.FontWeight(s.Bold), s.Grow(1))
								if st.result.Agent != "" {
									ui.Text("by "+st.result.Agent).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
								}
							})
							markdown.View(st.result.Overview, w.markdownOptions())
						})
					}

					if st.step >= 0 && st.step < len(st.result.Steps) {
						step := st.result.Steps[st.step]
						done := st.reviewed[step.ID]

						// Editorial Step Header (no enclosing box — 3px left accent bar)
						ui.Row().Style(s.Align(s.Stretch), s.Gap(16), s.Padding(2, 0)).Children(func() {
							ui.Box().Style(s.Width(3), s.Radius(2), s.Background(s.Palette.Accent))
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
								ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
									ui.Text(step.Title).Style(s.FontSize(20), s.FontWeight(s.Bold), s.Grow(1))
									if step.Critical {
										ui.Text("CRITICAL").Style(s.FontSize(10), s.FontWeight(s.Bold), s.Padding(3, 8), s.Radius(4),
											s.Background(pal.delBg), s.TextColor(pal.delText))
									}
									lbl := "Mark Reviewed"
									if done {
										lbl = "Reviewed ✓"
									}
									btn := ui.Button(lbl).OnClick(func() {
										st.reviewed[step.ID] = !st.reviewed[step.ID]
										w.walkthroughTick.Update(func(n int) int { return n + 1 })
									})
									if done {
										btn.Style(s.TextColor(pal.viewed))
									}
								})
								markdown.View(step.Narrative, w.markdownOptions())
								if len(step.Highlights) > 0 {
									ui.Row().Style(s.Wrap(true), s.Gap(6), s.PaddingTop(2)).Children(func() {
										for _, h := range step.Highlights {
											hl := h
											ui.ButtonBase().Tooltip(hl.Note).
												Style(s.Padding(3, 8), s.Radius(6), s.Background(pal.pill),
													s.Hover(s.Background(pal.hover))).
												OnClick(func() {
													w.walkthroughMode.Set(false)
													w.jumpToFileLine(hl.Path, hl.StartLine)
												}).Children(func() {
												ui.Text(fmt.Sprintf("%s:%d", filepath.Base(hl.Path), hl.StartLine)).
													Style(s.Font(w.codeFont()), s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
											})
										}
									})
								}
							})
						})

						// Relevant file cards immediately below the fold
						wanted := map[string]bool{}
						for _, p := range step.Files {
							wanted[p] = true
						}
						for i, f := range files {
							if wanted[f.Path] {
								w.fileCard(i, f)
							}
						}
					}
				})
			})

			// Zone 3: Pinned Bottom Next-Step Bar
			w.walkthroughBottomBar(pal, st)
		})
	})
}

func (w *window) walkthroughEmptySurface(pal *palette, st *walkthroughState) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.appBg), s.Padding(24)).Children(func() {
		ui.Column().Style(s.MaxWidth(620), s.Width(s.Fill), s.Padding(28, 32), s.Radius(12), s.Gap(16),
			s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder),
			s.Shadow(s.BoxShadow{Y: 2, Blur: 10, Color: s.RGBA(0, 0, 0, 0.06)})).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Icon(iconSparkle).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.Accent))
				ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
					ui.Text("AI Walkthrough").Style(s.FontSize(17), s.FontWeight(s.Bold))
					ui.Text("A guided step-by-step narrative tour from core changes to details.").
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})

			if st.err != "" {
				ui.Box().Style(s.Padding(10, 14), s.Radius(8), s.Background(pal.delBg),
					s.BorderWidth(1), s.BorderColor(pal.delBar.Alpha(0.35))).Children(func() {
					ui.Text(st.err).Style(s.FontSize(12), s.TextColor(pal.delText))
				})
			}

			if st.running {
				ui.Column().Style(s.Padding(14, 16), s.Radius(8), s.Gap(10), s.Background(pal.pill)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Spinner().Style(s.Width(14), s.Height(14))
						ui.Text(fmt.Sprintf("%s · %s", st.agent, st.progress)).
							Style(s.FontSize(13), s.FontWeight(s.Semibold), s.Grow(1))
						ui.Text(formatElapsed(timeNow().Sub(st.started))).
							Style(s.Font(w.codeFont()), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						ui.Button("Stop").OnClick(w.stopWalkthrough)
					})
					if len(st.steps) > 0 {
						ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
							for _, step := range st.steps {
								ui.Text(step).Style(s.FontSize(11), s.Padding(2, 8), s.Radius(6),
									s.Background(pal.codeBg), s.TextColor(s.Palette.TextMuted))
							}
						})
					}
				})
			} else {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					w.agentMenu()
					w.modelMenu()
					ui.Box().Style(s.Grow(1))
					ui.PrimaryButton("Generate Walkthrough").OnClick(w.startWalkthrough)
				})
			}
		})
	})
}

func (w *window) walkthroughStepperBar(pal *palette, st *walkthroughState, files []*fileState) {
	groups := groupWalkthroughSteps(st.result.Steps, files)

	ui.Row().Style(s.Padding(10, 16), s.Gap(10), s.Align(s.Center), s.NoShrink(true),
		s.Background(pal.headerBg), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.cardBorder)).Children(func() {
		// Left ‹
		ui.ButtonBase().Label("Previous step").Disabled(st.step <= 0).
			Style(s.Width(28), s.Height(28), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(pal.hover))).
			OnClick(func() { w.stepWalkthrough(-1) }).
			Children(func() {
				ui.Icon(iconChevronLeft).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
			})

		ui.Box().Style(s.Grow(1))

		// Centered horizontal metro clusters
		ui.Row().Style(s.Gap(0), s.Align(s.End), s.Wrap(true)).Children(func() {
			for gi, g := range groups {
				if gi > 0 {
					ui.Box().Style(s.Width(22), s.Height(1.5), s.MarginBottom(12), s.Background(pal.cardBorder))
				}
				ui.Column().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
					ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.Icon(sectionIcon(g.label)).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
						ui.Text(g.label).Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
					})
					ui.Row().Style(s.Align(s.Center), s.Gap(0)).Children(func() {
						for si, idx := range g.indices {
							stepIdx := idx
							step := st.result.Steps[stepIdx]
							active := st.step == stepIdx
							done := st.reviewed[step.ID]
							if si > 0 {
								lineCol := pal.cardBorder
								if st.reviewed[st.result.Steps[g.indices[si-1]].ID] {
									lineCol = pal.viewed
								}
								ui.Box().Style(s.Width(14), s.Height(1.5), s.Background(lineCol))
							}
							btn := ui.ButtonBase().Label(fmt.Sprintf("Step %d: %s", stepIdx+1, step.Title)).
								Tooltip(step.Title).
								OnClick(func() {
									st.step = stepIdx
									w.walkthroughTick.Update(func(n int) int { return n + 1 })
								})
							if done {
								btn.Style(s.Width(24), s.Height(24), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
									s.Background(pal.viewed)).
									Children(func() {
										ui.Icon(iconCheck).Style(s.Width(13), s.Height(13), s.TextColor(s.Hex("#ffffff")))
									})
							} else if active {
								btn.Style(s.Width(26), s.Height(26), s.Radius(13), s.Align(s.Center), s.Justify(s.Center),
									s.Background(s.Palette.Accent),
									s.Shadow(s.BoxShadow{Blur: 8, Spread: 2, Color: s.Palette.Accent.Alpha(0.32)})).
									Children(func() {
										ui.Textf("%d", stepIdx+1).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Hex("#ffffff")))
									})
							} else {
								btn.Style(s.Width(24), s.Height(24), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
									s.Background(pal.codeBg), s.BorderWidth(1.5), s.BorderColor(pal.cardBorder),
									s.Hover(s.Background(pal.hover))).
									Children(func() {
										ui.Textf("%d", stepIdx+1).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
									})
							}
						}
					})
				})
			}

			// Trailing SHARE node
			ui.Box().Style(s.Width(22), s.Height(1.5), s.MarginBottom(12), s.Background(pal.cardBorder))
			ui.Column().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Icon(iconShare).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
					ui.Text("SHARE").Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
				})
				ui.ButtonBase().Label("Share HTML").Tooltip("Export Shareable HTML…").
					Style(s.Width(24), s.Height(24), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
						s.Background(pal.codeBg), s.BorderWidth(1.5), s.BorderColor(pal.cardBorder),
						s.Hover(s.Background(pal.hover))).
					OnClick(w.exportShareDialog).
					Children(func() {
						ui.Icon(iconShare).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
					})
			})
		})

		ui.Box().Style(s.Grow(1))

		if st.running {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Spinner().Style(s.Width(13), s.Height(13))
				ui.Text(formatElapsed(timeNow().Sub(st.started))).Style(s.Font(w.codeFont()), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Button("Stop").OnClick(w.stopWalkthrough)
			})
		}

		// Right ›
		ui.ButtonBase().Label("Next step").Disabled(st.step >= len(st.result.Steps)-1).
			Style(s.Width(28), s.Height(28), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(pal.hover))).
			OnClick(func() { w.stepWalkthrough(1) }).
			Children(func() {
				ui.Icon(iconChevronLeft).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
			})

		// Overflow menu (Overview, Regenerate, Agent, Model, Export)
		ui.ButtonBase().Label("Walkthrough actions").Tooltip("Walkthrough options").
			Style(s.Width(28), s.Height(28), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(pal.hover))).
			Children(func() {
				ui.Icon(iconMore).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
			}).
			Menu(func(m *ui.Menu) {
				m.Item("Show Overview").Checked(st.showOverview).OnClick(func() {
					st.showOverview = !st.showOverview
					w.walkthroughTick.Update(func(n int) int { return n + 1 })
				})
				m.Item("Regenerate Walkthrough").Disabled(st.running).OnClick(w.startWalkthrough)
				m.Separator()
				m.Submenu("Agent", func(sub *ui.Menu) {
					installed, known := installedAgents()
					sub.Item("Automatic").Checked(w.settingsSnapshot().AIAgent == "").OnClick(func() {
						cfg.Update(func(s *Settings) { s.AIAgent, s.AIModel = "", "" })
					})
					sub.Separator()
					for _, a := range agent.All {
						ag := a
						missing := known && !slices.Contains(installed, ag)
						sub.Item(ag.Label).Checked(w.settingsSnapshot().AIAgent == ag.Name).Disabled(missing).OnClick(func() {
							cfg.Update(func(s *Settings) { s.AIAgent, s.AIModel = ag.Name, "" })
						})
					}
				})
				m.Item("Export Shareable HTML…").OnClick(w.exportShareDialog)
			})
	})
}

func (w *window) walkthroughBottomBar(pal *palette, st *walkthroughState) {
	hasNext := st.step+1 < len(st.result.Steps)
	var nextStep agent.WalkthroughStep
	if hasNext {
		nextStep = st.result.Steps[st.step+1]
	}
	curStep := st.result.Steps[st.step]

	ui.Row().Style(s.Height(40), s.Padding(0, 20), s.Align(s.Center), s.Gap(8), s.NoShrink(true),
		s.Background(pal.headerBg), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.cardBorder),
		s.Hover(s.Background(pal.hover))).
		OnClick(func() {
			st.reviewed[curStep.ID] = true
			if hasNext {
				w.stepWalkthrough(1)
			} else {
				w.walkthroughMode.Set(false)
			}
		}).
		Children(func() {
			if hasNext {
				ui.Text("Next:").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Text(nextStep.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1), s.NoWrap(true))
				rightFile := ""
				if len(nextStep.Files) > 0 {
					rightFile = filepath.Base(nextStep.Files[0]) + " →"
				} else {
					rightFile = "→"
				}
				ui.Text(rightFile).Style(s.Font(w.codeFont()), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			} else {
				ui.Text("Finish Walkthrough").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1))
				ui.Text("Back to Tree →").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
		})
}
