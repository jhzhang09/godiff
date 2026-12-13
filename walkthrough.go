package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/agent"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

var runWalkthroughAgent = agent.RunWalkthrough

type savedWalkthrough struct {
	RepoRoot     string             `json:"repoRoot,omitempty"`
	SourceKind   sourceKind         `json:"sourceKind,omitempty"`
	SourceRef    string             `json:"sourceRef,omitempty"`
	ScopeLabel   string             `json:"scopeLabel,omitempty"`
	Title        string             `json:"title,omitempty"`
	SavedAt      time.Time          `json:"savedAt,omitempty"`
	HeadHash     string             `json:"headHash,omitempty"`
	Walkthrough  *agent.Walkthrough `json:"walkthrough"`
	Fingerprints map[string]string  `json:"fingerprints,omitempty"`
}

func fingerprintsMatchStrict(saved map[string]string, files []*fileState) bool {
	if len(saved) == 0 || len(files) == 0 {
		return false
	}
	total := 0
	matched := 0
	for _, f := range files {
		if f.Directory {
			continue
		}
		total++
		if fp, ok := saved[f.Path]; ok && fp != "" && fp == f.Fingerprint {
			matched++
		}
	}
	if total == 0 || matched == 0 {
		return false
	}
	return matched*2 >= total
}

func (w *window) runSessionWalkthrough(rt *aiSessionRuntime) {
	if rt == nil || rt.session == nil || rt.tourJob.running {
		return
	}
	src := rt.session.Source()
	if w.source != src || w.loadingSig.Peek() || w.loadErrSig.Peek() != nil {
		return
	}
	if busy := w.runningForMode(src, aiModeWalkthrough); busy != nil {
		w.showGitRecord(busy, aiModeWalkthrough)
		return
	}
	rt = w.prepareRecord(rt, aiModeWalkthrough)
	ag, ok := w.chosenAgent()
	if !ok {
		rt.session.Status[aiModeWalkthrough] = "failed"
		rt.tourJob.err = "No coding agent found (install claude, codex, opencode, or pi)."
		w.saveAISession(rt)
		return
	}
	files := w.filesSig.Peek()
	if len(files) == 0 {
		rt.session.Status[aiModeWalkthrough] = "failed"
		rt.tourJob.err = "No changes to walk through."
		w.saveAISession(rt)
		return
	}
	req := w.agentRequest(files)
	if custom := strings.TrimSpace(w.settingsSnapshot().WalkthroughPrompt); custom != "" {
		if req.CustomPrompt != "" {
			req.CustomPrompt = custom + "\n\n" + req.CustomPrompt
		} else {
			req.CustomPrompt = custom
		}
	}
	inc, skipped := agent.FilterFilesForAI(req.Files, w.settingsSnapshot().SkipNoiseFiles)
	req.Files = inc
	rt.session.SkippedCount = len(skipped)
	if w.repo != nil {
		_, rt.session.RulesPath = agent.LoadRepoRules(w.repo.Root)
		rt.session.HeadHash = w.repo.HeadHash()
	}
	ctx, cancel := context.WithCancel(context.Background())
	rt.tourJob.running = true
	rt.tourJob.err = ""
	rt.tourJob.progress = "Starting " + ag.Label + "…"
	rt.tourJob.steps = []string{rt.tourJob.progress}
	rt.tourJob.started = time.Now()
	rt.tourJob.cancel = cancel
	rt.tourJob.agent = ag.Label
	rt.tourJob.model = req.Model
	w.saveAISession(rt)

	started := rt.tourJob.started
	current := func() bool {
		return w.aiSessions[rt.session.ID] == rt && rt.tourJob.running && rt.tourJob.started == started
	}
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
						if rt.tourJob.running {
							w.bumpAITick()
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
					if !current() {
						return
					}
					rt.tourJob.progress = msg
					recordStep(&rt.tourJob.steps, msg)
					w.bumpAITick()
				})
			}
		})
		if err == nil && (wt == nil || len(wt.Steps) == 0) {
			err = errors.New("Agent returned an empty walkthrough")
		}
		done := func() {
			if !current() {
				return
			}
			rt.tourJob.running = false
			rt.tourJob.cancel = nil
			if err != nil {
				rt.session.Status[aiModeWalkthrough] = "failed"
				rt.tourJob.err = err.Error()
				w.saveAISession(rt)
			} else {
				rt.session.Status[aiModeWalkthrough] = "succeeded"
				rt.session.GeneratedAt = time.Now()
				w.noteModelFallback(ag.Name, req.Model, wt.Model)
				rt.session.Walkthrough = wt
				rt.session.ActiveStep = 0
				if rt.session.Reviewed == nil {
					rt.session.Reviewed = map[string]bool{}
				}
				w.saveAISession(rt)
				if w.tab != nil && w.tab.Peek() != 3 && w.ctx != nil {
					w.ctx.ToastAction(w.tfPeek("ai.tour_done_toast", rt.session.ScopeLabel), w.tPeek("ai.view_in_studio"), func() {
						w.openHistoryRecord(rt, aiModeWalkthrough)
					})
				}
			}
			w.bumpAITick()
		}
		if c != nil {
			c.Post(done)
		} else {
			done()
		}
	}()
}

// applyAuthoredWalkthrough opens a walkthrough an agent authored by
// hand (godiff --walkthrough-file): it becomes a saved session for the
// current source, activated once the first load publishes its files so
// the session fingerprints can be taken from them.
func (w *window) applyAuthoredWalkthrough(path, agentSessionID string) {
	data, err := os.ReadFile(path)
	if err == nil {
		var wt agent.Walkthrough
		err = json.Unmarshal(data, &wt)
		if err == nil && len(wt.Steps) == 0 {
			err = errors.New("walkthrough has no steps")
		}
		if err == nil {
			if wt.GeneratedAt.IsZero() {
				wt.GeneratedAt = time.Now()
			}
			rt := w.createAISession(w.source)
			rt.session.Walkthrough = &wt
			rt.session.AgentSessionID = agentSessionID
			rt.session.Status[aiModeWalkthrough] = "succeeded"
			w.saveAISession(rt)
			w.pendingAISessionID = rt.session.ID
			w.pendingAIMode = aiModeWalkthrough
			w.pendingAIRun = false
			w.bumpAITick()
			return
		}
	}
	w.toastErr("ai.walkthrough_file_failed", err)
}

func (w *window) stopSessionWalkthrough(rt *aiSessionRuntime) {
	if rt == nil {
		return
	}
	if rt.tourJob.cancel != nil {
		rt.tourJob.cancel()
		rt.tourJob.cancel = nil
	}
	rt.tourJob.running = false
	rt.session.Status[aiModeWalkthrough] = "cancelled"
	rt.tourJob.err = w.tPeek("ai.cancelled")
	w.saveAISession(rt)
}

func (w *window) stepWalkthrough(delta int) {
	rt := w.activeAISession()
	if rt == nil || rt.session == nil || rt.session.Walkthrough == nil || len(rt.session.Walkthrough.Steps) == 0 {
		return
	}
	next := rt.session.ActiveStep + delta
	if next < 0 {
		next = 0
	}
	if next >= len(rt.session.Walkthrough.Steps) {
		next = len(rt.session.Walkthrough.Steps) - 1
	}
	rt.session.ActiveStep = next
	rt.session.LastViewed[aiModeWalkthrough] = time.Now()
	w.saveAISession(rt)
}

func (w *window) renderAIWalkthroughView(pal *palette, rt *aiSessionRuntime) {
	files := w.filesSig.Peek()
	src := rt.session.Source()
	sameSource := w.sourceSig.Peek() == src

	if rt.session.Walkthrough == nil || len(rt.session.Walkthrough.Steps) == 0 {
		w.walkthroughEmptySurface(pal, rt)
		return
	}

	wt := rt.session.Walkthrough
	targets := w.recordFiles(rt)
	if rt.session.ActiveStep < 0 || rt.session.ActiveStep >= len(wt.Steps) {
		rt.session.ActiveStep = 0
	}

	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Background(pal.appBg)).Children(func() {
		// Zone 1: Pinned Horizontal Metro Stepper Bar
		w.walkthroughStepperBar(pal, rt)

		// Zone 2: Scrollable Editorial Narrative + Above-the-Fold Diff Cards
		stepID := wt.Steps[rt.session.ActiveStep].ID
		if w.walkthroughScroll == nil || w.walkthroughScrollStep != stepID {
			w.walkthroughScrollStep = stepID
			w.walkthroughScroll = ui.NewScrollState()
		}
		ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.ScrollView().Key(stepID).TrackScroll(w.walkthroughScroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.MaxWidth(1040), s.Width(s.Fill), s.Margin(0, s.AutoMargin), s.Padding(20, 28, 36), s.Gap(16)).Children(func() {
				if rt.tourJob.err != "" {
					ui.Box().Style(s.Padding(10, 14), s.Radius(radiusMd), s.Background(pal.delBg),
						s.BorderWidth(1), s.BorderColor(pal.delBar.Alpha(0.35))).Children(func() {
						ui.Text(rt.tourJob.err).Style(s.FontSize(fontBody), s.TextColor(pal.delText))
					})
				}
				headChanged, changed := w.sessionStaleStatus(rt)
				if (headChanged || changed > 0) && !rt.tourJob.running {
					msg := w.t("ai.snapshot_head_changed")
					if !headChanged {
						msg = w.tf("wt.files_changed", changed)
					}
					ui.Row().Style(s.Padding(8, 12), s.Radius(radiusMd), s.Gap(8), s.Align(s.Center), s.Background(pal.pill)).Children(func() {
						ui.Icon(iconAlert).Style(s.Width(13), s.Height(13), s.TextColor(pal.ref), s.NoShrink(true))
						ui.Text(msg).Style(s.FontSize(fontBody), s.TextColor(pal.ref), s.Grow(1))
						if sameSource && len(files) > 0 {
							ui.Button(w.t("wt.regenerate")).OnClick(func() {
								w.newAISessionForSource(src, aiModeWalkthrough, true)
							})
						}
					})
				}

				if rt.session.ShowOverview && strings.TrimSpace(wt.Overview) != "" {
					ui.Column().Style(s.Padding(14, 18), s.Radius(radiusMd), s.Gap(6),
						s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
						ui.Row().Style(s.Align(s.Center)).Children(func() {
							ui.Text(wt.Title).Style(s.FontSize(fontSubhead), s.FontWeight(s.Bold), s.Grow(1))
							if wt.Agent != "" {
								ui.Text(func() string { return w.tf("wt.by_agent", wt.Agent) }).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
							}
						})
						markdown.View(wt.Overview, w.markdownOptions())
					})
				}

				step := wt.Steps[rt.session.ActiveStep]
				done := rt.session.Reviewed[step.ID]

				ui.Row().Style(s.Align(s.Stretch), s.Gap(16), s.Padding(4, 0)).Children(func() {
					ui.Box().Style(s.Width(3), s.Radius(radiusXs), s.Background(s.Palette.Accent))
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8)).Children(func() {
						if sec := strings.TrimSpace(step.Section); sec != "" {
							ui.Text(sec).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
						}

						ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
							ui.Text(step.Title).Style(s.FontSize(fontTitle), s.FontWeight(s.Bold), s.Grow(1))
							if step.Critical {
								ui.Text(w.t("wt.critical")).Style(s.FontSize(fontMicro), s.FontWeight(s.Bold), s.Padding(3, 8), s.Radius(radiusXs),
									s.Background(pal.delBg), s.TextColor(pal.delText))
							}
							lbl := w.t("wt.mark_reviewed")
							if done {
								lbl = w.t("wt.reviewed")
							}
							btn := ui.Button(lbl).OnClick(func() {
								if rt.session.Reviewed == nil {
									rt.session.Reviewed = map[string]bool{}
								}
								rt.session.Reviewed[step.ID] = !rt.session.Reviewed[step.ID]
								w.saveAISession(rt)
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
									sd := sideNew
									if hl.Side == "deletions" {
										sd = sideOld
									}
									ui.ButtonBase().Label(w.t("ai.open_in_diff")+" · "+hl.Path).Tooltip(hl.Note).Disabled(!(reviewFinding{line: hl.StartLine, side: sd}).canLocate(targets[hl.Path])).
										Style(s.Padding(3, 8), s.Radius(radiusSm), s.Background(pal.pill),
											s.Hover(s.Background(pal.hover))).
										OnClick(func() {
											w.revealFileLocation(targets[hl.Path], sd, hl.StartLine)
										}).Children(func() {
										ui.Text(fmt.Sprintf("%s:%d", filepath.Base(hl.Path), hl.StartLine)).
											Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
									})
								}
							})
						}
					})
				})

				// Relevant file cards immediately below the fold
				if sameSource && len(files) > 0 {
					wanted := map[string]bool{}
					for _, p := range step.Files {
						wanted[p] = true
					}
					matched := 0
					for i, f := range files {
						if wanted[f.Path] && targets[f.Path] == f {
							matched++
							w.fileCard(i, f)
						}
					}
					if matched == 0 {
						ui.Box().Style(s.Padding(14, 16), s.Radius(radiusMd), s.Background(pal.headerBg),
							s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
							ui.Text(w.t("wt.no_matching_files")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
						})
					}
				}
			})
			})
			w.backToTopButton(pal, w.walkthroughScroll, false)
		})

		// Zone 3: Pinned Bottom Next-Step Bar
		w.walkthroughBottomBar(pal, rt)
	})
}

func formatWalkthroughForAI(wt *agent.Walkthrough, scope string) string {
	if wt == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", wt.Title)
	if strings.TrimSpace(scope) != "" {
		fmt.Fprintf(&b, "Target: %s\n", scope)
	}
	if strings.TrimSpace(wt.Focus) != "" {
		fmt.Fprintf(&b, "Focus: %s\n", strings.TrimSpace(wt.Focus))
	}
	b.WriteByte('\n')
	if strings.TrimSpace(wt.Overview) != "" {
		b.WriteString(strings.TrimSpace(wt.Overview))
		b.WriteString("\n\n")
	}
	for i, st := range wt.Steps {
		fmt.Fprintf(&b, "## %d. %s", i+1, st.Title)
		if st.Critical {
			b.WriteString(" [CRITICAL]")
		}
		b.WriteByte('\n')
		if len(st.Files) > 0 {
			fmt.Fprintf(&b, "Files: %s\n", strings.Join(st.Files, ", "))
		}
		b.WriteByte('\n')
		b.WriteString(strings.TrimSpace(st.Narrative))
		b.WriteString("\n\n")
		for _, hl := range st.Highlights {
			fmt.Fprintf(&b, "- `%s:%d`: %s\n", hl.Path, hl.StartLine, strings.TrimSpace(hl.Note))
		}
		if len(st.Highlights) > 0 {
			b.WriteByte('\n')
		}
	}
	return strings.TrimSpace(b.String()) + "\n"
}

func (w *window) walkthroughEmptySurface(pal *palette, rt *aiSessionRuntime) {
	files := w.filesSig.Peek()
	src := rt.session.Source()
	sameSource := w.sourceSig.Peek() == src
	var fileCount, adds, dels int
	if sameSource {
		for _, f := range files {
			if f.Directory {
				continue
			}
			fileCount++
			adds += f.Additions
			dels += f.Deletions
		}
	}
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.appBg), s.Padding(24)).Children(func() {
		ui.Column().Style(s.MaxWidth(580), s.Width(s.Fill), s.Padding(32, 36), s.Radius(radiusLg), s.Gap(18),
			s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder),
			s.Shadow(shadowRaised(pal))).Children(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(38), s.Height(38), s.Radius(radiusMd), s.Align(s.Center), s.Justify(s.Center),
					s.Background(pal.violet.Alpha(0.12)), s.NoShrink(true)).Children(func() {
					ui.Icon(iconRoute).Style(s.Width(20), s.Height(20), s.TextColor(pal.violet))
				})
				ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
					ui.Text(w.t("wt.empty_title")).Style(s.FontSize(fontTitle), s.FontWeight(s.Bold))
					ui.Text(w.t("wt.empty_desc")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
				})
			})

			if sameSource && fileCount > 0 {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(8, 12), s.Radius(radiusMd), s.Background(pal.headerBg),
					s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
					ui.Text(w.fileCountLabel(fileCount)).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold))
					ui.Textf("+%d", adds).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.addText))
					ui.Textf("−%d", dels).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.delText))
					ui.Box().Style(s.Grow(1))
					if w.settingsSnapshot().SkipNoiseFiles {
						ui.Text(w.t("wt.smart_noise")).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
					}
				})
			} else if sameSource && src.kind == sourceWorkingTree {
				ui.Row().Style(s.Padding(10, 12), s.Radius(radiusMd), s.Gap(10), s.Align(s.Center), s.Background(pal.headerBg),
					s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
					ui.Text(w.t("wt.no_uncommitted_hint")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Grow(1))
					ui.Button(w.t("wt.scope_commits")).OnClick(w.openCommitPicker)
				})
			}

			if rt.tourJob.err != "" {
				ui.Box().Style(s.Padding(10, 14), s.Radius(radiusMd), s.Background(pal.delBg),
					s.BorderWidth(1), s.BorderColor(pal.delBar.Alpha(0.35))).Children(func() {
					ui.Text(rt.tourJob.err).Style(s.FontSize(fontBody), s.TextColor(pal.delText))
				})
			}

			if rt.tourJob.running {
				ui.Column().Style(s.Padding(14, 16), s.Radius(radiusMd), s.Gap(10), s.Background(pal.pill)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Spinner().Style(s.Width(14), s.Height(14))
						ui.Text(fmt.Sprintf("%s · %s", rt.tourJob.agent, rt.tourJob.progress)).
							Style(s.FontSize(fontSubhead), s.FontWeight(s.Semibold), s.Grow(1))
						ui.Text(formatElapsed(timeNow().Sub(rt.tourJob.started))).
							Style(s.Font(w.codeFont()), s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
						ui.Button(w.t("wt.stop")).OnClick(func() { w.stopSessionWalkthrough(rt) })
					})
					if len(rt.tourJob.steps) > 0 {
						ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
							for _, step := range rt.tourJob.steps {
								ui.Text(step).Style(s.FontSize(fontSmall), s.Padding(2, 8), s.Radius(radiusSm),
									s.Background(pal.codeBg), s.TextColor(s.Palette.TextMuted))
							}
						})
					}
					if rt.session.SkippedCount > 0 || rt.session.RulesPath != "" {
						ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
							if rt.session.SkippedCount > 0 {
								ui.Text(w.tf("wt.skipped_noise", rt.session.SkippedCount)).
									Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
							}
							if rt.session.RulesPath != "" {
								ui.Text(w.tf("wt.using_rules", rt.session.RulesPath)).
									Style(s.FontSize(fontMicro), s.TextColor(s.Palette.Accent))
							}
						})
					}
				})
			} else {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					w.agentMenu()
					w.modelMenu()
					ui.Box().Style(s.Grow(1))
					ui.PrimaryButton(func() string {
						if rt.tourJob.err != "" {
							return w.t("ai.retry")
						}
						return w.t("wt.generate")
					}()).Disabled(!sameSource || fileCount == 0 || !w.analysisReady()).OnClick(func() {
						w.runSessionWalkthrough(rt)
					})
				})
			}
		})
	})
}

func (w *window) walkthroughStepperBar(pal *palette, rt *aiSessionRuntime) {
	wt := rt.session.Walkthrough
	ui.Row().Style(s.Padding(6, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true), s.Background(pal.headerBg)).Children(func() {
		roostCircleIconButton(pal, iconChevronLeft, w.t("wt.prev_step")).Disabled(rt.session.ActiveStep == 0).OnClick(func() { w.stepWalkthrough(-1) })
		ui.MenuButton(w.tf("wt.step_of", rt.session.ActiveStep+1, len(wt.Steps)), func(m *ui.Menu) {
			for i, step := range wt.Steps {
				label := fmt.Sprintf("%d. %s", i+1, step.Title)
				if rt.session.Reviewed[step.ID] {
					label += " · " + w.tPeek("wt.reviewed")
				}
				m.Item(label).Checked(i == rt.session.ActiveStep).OnClick(func() { w.stepWalkthrough(i - rt.session.ActiveStep) })
			}
		})
		roostCircleIconButton(pal, iconChevronRight, w.t("wt.next_step")).Disabled(rt.session.ActiveStep+1 == len(wt.Steps)).OnClick(func() { w.stepWalkthrough(1) })
	})
}

func (w *window) walkthroughBottomBar(pal *palette, rt *aiSessionRuntime) {
	wt := rt.session.Walkthrough
	hasNext := rt.session.ActiveStep+1 < len(wt.Steps)
	var nextStep agent.WalkthroughStep
	if hasNext {
		nextStep = wt.Steps[rt.session.ActiveStep+1]
	}
	curStep := wt.Steps[rt.session.ActiveStep]

	action := w.t("wt.finish")
	if hasNext {
		action = w.t("wt.mark_next")
	}
	ui.ButtonBase().Label(action).Style(s.Width(s.Fill), s.Height(40), s.Padding(0, 20), s.Align(s.Center), s.Gap(8), s.NoShrink(true),
		s.Background(pal.headerBg), s.BorderWidth(1, 0, 0, 0), s.BorderColor(pal.cardBorder),
		s.Hover(s.Background(pal.hover))).
		OnClick(func() {
			if rt.session.Reviewed == nil {
				rt.session.Reviewed = map[string]bool{}
			}
			rt.session.Reviewed[curStep.ID] = true
			w.saveAISession(rt)
			if hasNext {
				w.stepWalkthrough(1)
			} else {
				w.gitAnalysisPane.Set(0)
			}
		}).
		Children(func() {
			if hasNext {
				ui.Text(w.t("wt.mark_next")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
				ui.Text(nextStep.Title).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.Grow(1), s.SingleLine(true))
				rightFile := "→"
				if len(nextStep.Files) > 0 {
					rightFile = filepath.Base(nextStep.Files[0]) + " →"
				}
				ui.Text(rightFile).Style(s.Font(w.codeFont()), s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
			} else {
				ui.Text(w.t("wt.finish")).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.Grow(1))
				ui.Text(w.t("git.diff_tab")+" →").Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
			}
		})
}

func (w *window) openCommitPicker() {
	if w.repo != nil && len(w.historySig.Peek()) == 0 && !w.historyBusy.Load() {
		go w.loadHistory()
	}
	w.commitPickerQuery.Set("")
	w.commitPickerOpen.Set(true)
}

func (w *window) commitPickerDialog() {
	ui.Dialog(w.commitPickerOpen, func(panel ui.Element) {
		pal := paletteFor(ui.Current().Theme())
		panel.Style(roostDialogPanelStyle(pal, 540)...).Children(func() {
			roostDialogHeader(pal, iconCommit, func() string { return w.t("wt.commit_picker_title") }, func() {
				w.commitPickerOpen.Set(false)
			})
			ui.Text(w.t("wt.commit_picker_hint")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(w.commitPickerQuery).Placeholder(func() string { return w.t("sidebar.filter_history") }).Style(s.Width(s.Fill))

			ui.ScrollView().Style(s.Width(s.Fill), s.Height(300)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					ui.Dynamic(func() {
						_ = w.commitPickerTick.Get()
						commits := w.historySig.Get()
						q := strings.ToLower(strings.TrimSpace(w.commitPickerQuery.Get()))
						for _, cm := range commits {
							if q != "" && !strings.Contains(strings.ToLower(cm.Subject+" "+cm.Author+" "+cm.Short), q) {
								continue
							}
							item := cm
							checked := w.commitPickerSel[item.Hash]
							ui.ButtonBase().Label(item.Subject).Style(
								s.Width(s.Fill), s.Padding(6, 8), s.Radius(radiusSm),
								s.Background(func() s.Color {
									if checked {
										return pal.rowSelected
									}
									return s.Transparent
								}),
								s.Hover(s.Background(pal.hover)),
							).OnClick(func() {
								if w.commitPickerSel[item.Hash] {
									delete(w.commitPickerSel, item.Hash)
								} else {
									w.commitPickerSel[item.Hash] = true
								}
								w.commitPickerTick.Update(func(n int) int { return n + 1 })
							}).Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
									ui.Box().Style(
										s.Width(14), s.Height(14), s.Radius(radiusXs),
										s.BorderWidth(1),
										s.BorderColor(func() s.Color {
											if checked {
												return s.Palette.Accent
											}
											return pal.cardBorder
										}),
										s.Background(func() s.Color {
											if checked {
												return s.Palette.Accent
											}
											return pal.headerBg
										}),
										s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
									).Children(func() {
										if checked {
											ui.Icon(iconCheck).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.AccentText))
										}
									})
									ui.Text(item.Short).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(pal.ref), s.NoShrink(true))
									ui.Text(item.Subject).Style(s.FontSize(fontBody), s.FontWeight(s.Medium), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
									ui.Text(w.formatRelativeTime(item.Time)).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								})
							})
						}
					})
				})
			})

			ui.Dynamic(func() {
				_ = w.commitPickerTick.Get()
				var picked []string
				for _, cm := range w.historySig.Get() {
					if w.commitPickerSel[cm.Hash] {
						picked = append(picked, cm.Hash)
					}
				}
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Button(w.t("git.clear_selection")).Disabled(len(picked) == 0).OnClick(func() {
						clear(w.commitPickerSel)
						w.commitPickerTick.Update(func(n int) int { return n + 1 })
					})
					ui.Box().Style(s.Grow(1))
					ui.Button(w.t("commit.cancel")).OnClick(func() { w.commitPickerOpen.Set(false) })
					ui.PrimaryButton(w.tf("ai.open_selected", len(picked))).Disabled(len(picked) == 0).OnClick(func() { w.commitPickerOpen.Set(false); w.openCommitsSource(picked) })
				})
			})
		})
	})
}
