package main

import (
	"cmp"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/godiff/internal/agent"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type aiNote struct {
	path     string
	side     side
	line     int
	text     string
	critical bool
}

var runAgent = agent.Run

func (w *window) analysisResult() *agent.Analysis {
	if rt := w.activeReviewForSource(w.source); rt != nil {
		return rt.session.Review
	}
	return nil
}

func analysisKey(root string, src source) string {
	kind := map[sourceKind]string{
		sourceWorkingTree:  "worktree",
		sourceCommit:       "commit",
		sourceBranch:       "branch",
		sourceRange:        "range",
		sourcePull:         "pull",
		sourceMergeRequest: "mr",
		sourcePlan:         "plan",
		sourceStash:        "stash",
		sourceCommits:      "commits",
	}[src.kind]
	ref := src.ref
	if src.kind == sourceCommits && ref != "" {
		parts := strings.Split(ref, ",")
		slices.Sort(parts)
		ref = strings.Join(parts, ",")
	}
	sum := sha1.Sum([]byte(root + "\x00" + kind + ":" + ref))
	return hex.EncodeToString(sum[:])
}

type savedAnalysis struct {
	RepoRoot     string            `json:"repoRoot,omitempty"`
	SourceKind   sourceKind        `json:"sourceKind,omitempty"`
	SourceRef    string            `json:"sourceRef,omitempty"`
	ScopeLabel   string            `json:"scopeLabel,omitempty"`
	Title        string            `json:"title,omitempty"`
	SavedAt      time.Time         `json:"savedAt,omitempty"`
	Analysis     *agent.Analysis   `json:"analysis"`
	Fingerprints map[string]string `json:"fingerprints"`
}

func (w *window) reviewWithAI() {
	if w.source.kind == sourcePlan {
		return
	}
	w.openAIForSource(w.currentTargetSource(), aiModeReview, true)
}

func recordStep(steps *[]string, msg string) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return
	}
	if n := len(*steps); n > 0 && (*steps)[n-1] == msg {
		return
	}
	*steps = append(*steps, msg)
	if len(*steps) > 6 {
		*steps = (*steps)[len(*steps)-6:]
	}
}

func formatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := int(d.Seconds())
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func (w *window) runSessionReview(rt *aiSessionRuntime) {
	if rt == nil || rt.session == nil || rt.reviewJob.running {
		return
	}
	src := rt.session.Source()
	if w.source != src || w.loadingSig.Peek() || w.loadErrSig.Peek() != nil {
		return
	}
	if busy := w.runningForMode(src, aiModeReview); busy != nil {
		w.showGitRecord(busy, aiModeReview)
		return
	}
	rt = w.prepareRecord(rt, aiModeReview)
	ag, ok := w.chosenAgent()
	if !ok {
		rt.session.Status[aiModeReview] = "failed"
		rt.reviewJob.err = "No coding agent installed (claude, codex, opencode, pi, or agy)."
		w.saveAISession(rt)
		return
	}
	files := w.filesSig.Peek()
	if len(files) == 0 {
		rt.session.Status[aiModeReview] = "failed"
		rt.reviewJob.err = w.tPeek("empty.no_changes")
		w.saveAISession(rt)
		return
	}
	req := w.agentRequest(files)
	inc, skipped := agent.FilterFilesForAI(req.Files, w.settingsSnapshot().SkipNoiseFiles)
	req.Files = inc
	rt.session.SkippedCount = len(skipped)
	if w.repo != nil {
		_, rt.session.RulesPath = agent.LoadRepoRules(w.repo.Root)
		rt.session.HeadHash = w.repo.HeadHash()
	}

	ctx, cancel := context.WithCancel(context.Background())
	rt.reviewJob.running = true
	rt.reviewJob.err = ""
	rt.reviewJob.progress = "Starting " + ag.Label + "…"
	rt.reviewJob.steps = []string{rt.reviewJob.progress}
	rt.reviewJob.started = time.Now()
	rt.reviewJob.cancel = cancel
	rt.reviewJob.agent = ag.Label
	rt.reviewJob.model = req.Model
	w.saveAISession(rt)

	started := rt.reviewJob.started
	current := func() bool {
		return w.aiSessions[rt.session.ID] == rt && rt.reviewJob.running && rt.reviewJob.started == started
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
						if rt.reviewJob.running {
							w.bumpAITick()
						}
					})
				}
			}
		}()
	}

	go func() {
		defer cancel()
		an, err := runAgent(ctx, ag, req, func(msg string) {
			if c != nil {
				c.Post(func() {
					if !current() {
						return
					}
					rt.reviewJob.progress = msg
					recordStep(&rt.reviewJob.steps, msg)
					w.bumpAITick()
				})
			}
		})
		if err == nil && an == nil {
			err = errors.New("Agent returned no review result")
		}
		done := func() {
			if !current() {
				return
			}
			rt.reviewJob.running = false
			rt.reviewJob.cancel = nil
			if err != nil {
				rt.session.Status[aiModeReview] = "failed"
				rt.reviewJob.err = err.Error()
				w.saveAISession(rt)
			} else {
				rt.session.Status[aiModeReview] = "succeeded"
				rt.session.GeneratedAt = time.Now()
				rt.session.Review = an
				w.noteModelFallback(ag.Name, req.Model, an.Model)
				w.saveAISession(rt)
				if w.source == src {
					w.rebuildAINotes()
					w.regroup()
					w.filesSig.Set(slices.Clone(w.files))
					for _, f := range w.files {
						if f.diffState != nil {
							w.populateAnnotations(f, f.diffState)
							f.diffState.Refresh()
						}
					}
				}
				if w.tab != nil && w.tab.Peek() != 3 && w.ctx != nil {
					w.ctx.ToastAction(w.tfPeek("ai.review_done_toast", rt.session.ScopeLabel), w.tPeek("ai.view_in_studio"), func() {
						w.openHistoryRecord(rt, aiModeReview)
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

func (w *window) stopSessionReview(rt *aiSessionRuntime) {
	if rt == nil {
		return
	}
	if rt.reviewJob.cancel != nil {
		rt.reviewJob.cancel()
		rt.reviewJob.cancel = nil
	}
	rt.reviewJob.running = false
	rt.session.Status[aiModeReview] = "cancelled"
	rt.reviewJob.err = w.tPeek("ai.cancelled")
	w.saveAISession(rt)
}

func (w *window) agentRequest(files []*fileState) agent.Request {
	req := agent.Request{
		Dir:      w.repo.Root,
		Checkout: w.source.kind == sourceWorkingTree || w.source.kind == sourceBranch,
	}
	if ag, ok := w.chosenAgent(); ok {
		req.Model = w.effectiveModel(ag)
		req.Reasoning = w.effectiveReasoning(ag)
	} else {
		req.Model = w.settingsSnapshot().AIModel
	}
	if rules, _ := agent.LoadRepoRules(w.repo.Root); rules != "" {
		req.CustomPrompt = rules
	}
	if w.commit != nil {
		req.Title = w.commit.Subject
		req.Description = w.commit.Body
		req.Rev = w.commit.Hash
	} else if w.source.kind == sourceCommits {
		commits := w.commitsSig.Peek()
		req.Title = fmt.Sprintf("%d commits", len(commits))
		var desc strings.Builder
		for _, cm := range commits {
			fmt.Fprintf(&desc, "- %s %s\n", cm.Short, cm.Subject)
			if cm.Body != "" {
				desc.WriteString(cm.Body)
				desc.WriteByte('\n')
			}
		}
		req.Description = desc.String()
		if len(commits) > 0 {
			req.Rev = commits[len(commits)-1].Hash
		}
	}
	if w.pr != nil && w.pr.meta != nil {
		req.Title = w.pr.meta.Title
		req.Description = w.pr.meta.Body
		req.URL = w.pr.meta.HTMLURL
		req.Rev = w.pr.head
	}
	if w.mr != nil && w.mr.meta != nil {
		req.Title = w.mr.meta.Title
		req.Description = w.mr.meta.Description
		req.URL = w.mr.meta.WebURL
		req.Rev = w.mr.head
	}
	for _, f := range files {
		if f.Directory {
			continue
		}
		af := agent.File{
			Path:      f.Path,
			OldPath:   f.OldPath,
			Status:    byte(f.Status),
			Additions: f.Additions,
			Deletions: f.Deletions,
			Binary:    f.Binary,
			Generated: f.Generated,
		}
		if !f.Binary && !f.Generated && !f.TooLarge {
			af.Patch = formatFilePatch(f)
		}
		req.Files = append(req.Files, af)
	}
	return req
}

func formatFilePatch(f *fileState) string {
	var b strings.Builder
	for _, h := range f.Hunks {
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@ %s\n", h.OldStart, h.OldLines, h.NewStart, h.NewLines, h.Section)
		for _, l := range h.Lines {
			switch l.Kind {
			case 1: // Add
				b.WriteByte('+')
			case 2: // Del
				b.WriteByte('-')
			default:
				b.WriteByte(' ')
			}
			b.WriteString(l.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func (w *window) rebuildAINotes() {
	w.notes = nil
	w.fileNotes = map[string][]agent.FileNote{}
	rt := w.preferredRecord(w.source, aiModeReview)
	if rt == nil || rt.session.Review == nil {
		return
	}
	an := rt.session.Review
	targets := w.recordFiles(rt)
	for _, g := range an.Groups {
		for _, fn := range g.FileNotes {
			if targets[fn.Path] == nil {
				continue
			}
			w.fileNotes[fn.Path] = append(w.fileNotes[fn.Path], fn)
		}
		for _, n := range g.LineNotes {
			if targets[n.Path] == nil {
				continue
			}
			sd := sideNew
			if n.Side == "deletions" {
				sd = sideOld
			}
			w.notes = append(w.notes, &aiNote{
				path:     n.Path,
				side:     sd,
				line:     n.Line,
				text:     n.Text,
				critical: n.Critical,
			})
		}
	}
}

func (w *window) fileHasAINote(path string) bool {
	for _, n := range w.notes {
		if n.path == path {
			return true
		}
	}
	return false
}

// 报告序号属于保存的版本。差异导航跳过失效位置，仍用原序号保存选择。
func (w *window) nextNote(dir int) {
	if !w.reviewSurfaceVisible() {
		return
	}
	rt := w.preferredRecord(w.source, aiModeReview)
	if rt == nil {
		return
	}
	findings := collectReviewFindings(rt.session.Review)
	indices := navigableFindings(findings, w.recordFiles(rt))
	if len(indices) == 0 {
		return
	}
	pos := slices.Index(indices, rt.session.SelectedFinding-1)
	if pos < 0 && dir < 0 {
		pos = 0
	}
	next := (pos + dir + len(indices)) % len(indices)
	w.jumpToReviewFinding(rt, findings, indices[next])
}

func navigableFindings(findings []reviewFinding, files map[string]*fileState) []int {
	var indices []int
	for i, item := range findings {
		if item.canLocate(files[item.path]) {
			indices = append(indices, i)
		}
	}
	return indices
}

func (f reviewFinding) canLocate(file *fileState) bool {
	if file == nil {
		return false
	}
	if f.isFileNote {
		return true
	}
	if file.diffState == nil || f.line < 1 {
		return false
	}
	if f.side == sideOld {
		return f.line <= len(file.oldLines)
	}
	return f.line <= len(file.newLines)
}

func (f reviewFinding) location() string {
	if f.line > 0 {
		return fmt.Sprintf("%s:%d", f.path, f.line)
	}
	return f.path
}

func (w *window) jumpToReviewFinding(rt *aiSessionRuntime, findings []reviewFinding, idx int) {
	if idx < 0 || idx >= len(findings) {
		return
	}
	item := findings[idx]
	file := w.recordFiles(rt)[item.path]
	if !item.canLocate(file) {
		return
	}
	rt.session.SelectedFinding = idx + 1
	if w.gitAnalysisPane.Peek() != 1 {
		w.saveAISession(rt)
	}
	w.revealFileLocation(file, item.side, item.line)
}

// aiReviewEmptySurface is the review counterpart of
// walkthroughEmptySurface: both empty AI panes share one centered
// layout and card geometry so switching modes never moves the card.
func (w *window) aiReviewEmptySurface(pal *palette, rt *aiSessionRuntime) {
	files := w.filesSig.Peek()
	src := rt.session.Source()
	sameSource := w.sourceSig.Peek() == src
	var fileCount, adds, dels int
	if sameSource {
		for _, f := range files {
			if !f.Directory {
				fileCount++
				adds += f.Additions
				dels += f.Deletions
			}
		}
	}
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Background(pal.appBg), s.Padding(24)).Children(func() {
		ui.Column().Style(s.MaxWidth(580), s.Width(s.Fill), s.Padding(32, 36), s.Radius(radiusLg), s.Gap(18),
			s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder),
			s.Shadow(shadowRaised(pal))).Children(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(38), s.Height(38), s.Radius(radiusMd), s.Align(s.Center), s.Justify(s.Center),
					s.Background(s.Palette.Accent.Alpha(0.12)), s.NoShrink(true)).Children(func() {
					ui.Icon(iconReview).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.Accent))
				})
				ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
					ui.Text(w.t("ai.review_title")).Style(s.FontSize(fontTitle), s.FontWeight(s.Bold))
					ui.Text(w.t("ai.review_empty_desc")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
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
			} else if sameSource && fileCount == 0 {
				ui.Row().Style(s.Padding(10, 12), s.Radius(radiusMd), s.Gap(10), s.Align(s.Center), s.Background(pal.headerBg),
					s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
					ui.Text(w.t("wt.no_uncommitted_hint")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted), s.Grow(1))
					ui.Button(w.t("wt.scope_commits")).OnClick(w.openCommitPicker)
				})
			}

			if rt.reviewJob.err != "" {
				ui.Box().Style(s.Padding(10, 14), s.Radius(radiusMd), s.Background(pal.delBg),
					s.BorderWidth(1), s.BorderColor(pal.delBar.Alpha(0.35))).Children(func() {
					ui.Text(rt.reviewJob.err).Style(s.FontSize(fontBody), s.TextColor(pal.delText))
				})
			}

			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				w.agentMenu()
				w.modelMenu()
				ui.Box().Style(s.Grow(1))
				ui.PrimaryButton(func() string {
					if rt.reviewJob.err != "" {
						return w.t("ai.retry")
					}
					return w.t("toolbar.review_ai")
				}()).Disabled(!sameSource || fileCount == 0 || !w.analysisReady()).OnClick(func() {
					w.runSessionReview(rt)
				})
			})
		})
	})
}

func (w *window) renderAIReviewView(pal *palette, rt *aiSessionRuntime) {
	if rt.session.Review == nil && !rt.reviewJob.running {
		w.aiReviewEmptySurface(pal, rt)
		return
	}
	files := w.filesSig.Peek()
	src := rt.session.Source()
	sameSource := w.sourceSig.Peek() == src
	an := rt.session.Review
	findings := collectReviewFindings(an)
	targets := w.recordFiles(rt)

	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			sv := ui.ScrollView()
			if w.aiReviewScroll != nil {
				sv.TrackScroll(w.aiReviewScroll)
			}
			sv.Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.MaxWidth(1040), s.Width(s.Fill), s.Margin(0, s.AutoMargin), s.Padding(18, 24, 36), s.Gap(14)).Children(func() {
				// Running progress banner
				if rt.reviewJob.running {
					ui.Column().Style(s.Padding(14, 16), s.Radius(radiusMd), s.Gap(8),
						s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.35))).Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Spinner().Style(s.Width(14), s.Height(14))
							ui.Text(fmt.Sprintf("%s · %s", rt.reviewJob.agent, rt.reviewJob.progress)).
								Style(s.FontSize(fontSubhead), s.FontWeight(s.Semibold), s.Grow(1))
							ui.Text(formatElapsed(timeNow().Sub(rt.reviewJob.started))).
								Style(s.Font(w.codeFont()), s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
							ui.Button(w.t("wt.stop")).OnClick(func() { w.stopSessionReview(rt) })
						})
						if len(rt.reviewJob.steps) > 1 {
							ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
								for _, step := range rt.reviewJob.steps {
									ui.Text(step).Style(s.FontSize(fontSmall), s.Padding(2, 7), s.Radius(radiusSm),
										s.Background(pal.pill), s.TextColor(s.Palette.TextMuted))
								}
							})
						}
					})
				}

				if rt.reviewJob.err != "" {
					ui.Box().Style(s.Padding(10, 14), s.Radius(radiusMd), s.Background(pal.delBg),
						s.BorderWidth(1), s.BorderColor(pal.delBar.Alpha(0.35))).Children(func() {
						ui.Text(rt.reviewJob.err).Style(s.FontSize(fontBody), s.TextColor(pal.delText))
					})
				}

				if rt.session.Review == nil {
					return
				}

				// Stale notice (never hides saved history!)
				headChanged, changed := w.sessionStaleStatus(rt)
				if (headChanged || changed > 0) && !rt.reviewJob.running {
					msg := w.t("ai.snapshot_head_changed")
					if !headChanged {
						msg = w.tf("ai.changed_since", w.fileCountLabel(changed))
					}
					ui.Row().Style(s.Padding(8, 12), s.Radius(radiusMd), s.Gap(8), s.Align(s.Center), s.Background(pal.pill)).Children(func() {
						ui.Icon(iconAlert).Style(s.Width(13), s.Height(13), s.TextColor(pal.ref), s.NoShrink(true))
						ui.Text(msg).Style(s.FontSize(fontSmall), s.TextColor(pal.ref), s.Grow(1))

					})
				}

				// (an and findings already computed above ScrollView)
				critCount, optCount := 0, 0
				for _, f := range findings {
					if f.critical {
						critCount++
					} else {
						optCount++
					}
				}

				// Active AI Fix progress banner
				if rt.fixJob.running {
					ui.Column().Style(s.Padding(14, 16), s.Radius(radiusLg), s.Gap(8),
						s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.35))).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Spinner().Style(s.Width(14), s.Height(14))
							ui.Text(fmt.Sprintf("%s · %s", w.tf("ai.fix_running", rt.fixTarget), rt.fixJob.progress)).
								Style(s.FontSize(fontSubhead), s.FontWeight(s.Semibold), s.Grow(1))
							ui.Text(formatElapsed(timeNow().Sub(rt.fixJob.started))).
								Style(s.Font(w.codeFont()), s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
							ui.Button(w.t("wt.stop")).OnClick(func() { w.stopSessionFix(rt) })
						})
						if len(rt.fixJob.steps) > 1 {
							ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
								for _, step := range rt.fixJob.steps {
									ui.Text(step).Style(s.FontSize(fontSmall), s.Padding(2, 7), s.Radius(radiusSm),
										s.Background(pal.pill), s.TextColor(s.Palette.TextMuted))
								}
							})
						}
					})
				}

				if rt.fixJob.err != "" {
					ui.Box().Style(s.Padding(10, 14), s.Radius(radiusMd), s.Background(pal.delBg),
						s.BorderWidth(1), s.BorderColor(pal.delBar.Alpha(0.35))).Children(func() {
						ui.Text(rt.fixJob.err).Style(s.FontSize(fontBody), s.TextColor(pal.delText))
					})
				}

				if rt.fixResult != nil {
					res := rt.fixResult
					ui.Column().Style(s.Padding(14, 16), s.Radius(radiusLg), s.Gap(8),
						s.Background(pal.addBg), s.BorderWidth(1), s.BorderColor(pal.addBar.Alpha(0.4))).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Icon(iconSparkle).Style(s.Width(14), s.Height(14), s.TextColor(pal.addText))
							ui.Text(w.t("ai.fix_done_title")).Style(s.FontSize(fontSubhead), s.FontWeight(s.Bold), s.TextColor(pal.addText), s.Grow(1))
							ui.Button(w.t("ai.fix_view_diff")).OnClick(func() {
								w.openSourceInWorkspace(source{kind: sourceWorkingTree})
							})
							if sameSource && len(files) > 0 && !rt.reviewJob.running {
								ui.Button(w.t("ai.rerun")).OnClick(func() {
									w.newAISessionForSource(src, aiModeReview, true)
								})
							}
							ui.ButtonBase().Label(w.t("git.dismiss")).Style(s.Padding(2, 6), s.Radius(radiusSm), s.Hover(s.Background(pal.hover))).
								OnClick(func() {
									rt.fixResult = nil
									w.bumpAITick()
								}).Children(func() {
								ui.Text("×").Style(s.FontSize(fontSubhead), s.TextColor(s.Palette.TextMuted))
							})
						})
						markdown.View(res.Summary, w.markdownOptions())
						if len(res.ChangedFiles) > 0 {
							ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Text(w.t("ai.fix_changed_files")+":").Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
								for _, cp := range res.ChangedFiles {
									p := cp
									ui.ButtonBase().Label(p).Style(s.Padding(2, 6), s.Radius(radiusSm), s.Background(pal.headerBg),
										s.BorderWidth(1), s.BorderColor(pal.cardBorder), s.Hover(s.Background(pal.hover))).
										OnClick(func() {
											if w.sourceSig.Peek().kind == sourceWorkingTree {
												w.jumpToFileLine(p, 0)
											} else {
												w.openSourceInWorkspace(source{kind: sourceWorkingTree})
											}
										}).Children(func() {
										ui.Text(p).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(s.Palette.Accent))
									})
								}
							})
						}
						if len(res.Skipped) > 0 {
							ui.Text(w.t("ai.fix_skipped_label")+": "+strings.Join(res.Skipped, "; ")).
								Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
						}
						if strings.TrimSpace(res.Verification) != "" {
							ui.Text(w.t("ai.fix_verification_label")+": "+strings.TrimSpace(res.Verification)).
								Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
						}
					})
				}

				// Review summary card
				ui.Column().Style(s.Padding(16, 18), s.Radius(radiusLg), s.Gap(10),
					s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
						ui.Icon(iconReview).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent))
						ui.Column().Style(s.Grow(1), s.MinWidth(180), s.Gap(2)).Children(func() {
							ui.Text(w.t("ai.review_title")).Style(s.FontSize(fontSubhead), s.FontWeight(s.Bold))
							if an.Agent != "" || critCount > 0 || optCount > 0 {
								var metaParts []string
								if an.Agent != "" {
									metaParts = append(metaParts, an.Agent)
								}
								if an.Model != "" {
									metaParts = append(metaParts, an.Model)
								}
								if critCount > 0 {
									metaParts = append(metaParts, w.tf("ai.critical_count", critCount))
								}
								if optCount > 0 {
									metaParts = append(metaParts, w.tf("ai.optional_count", optCount))
								}
								if rt.session.SkippedCount > 0 {
									metaParts = append(metaParts, w.tf("ai.skipped_gen", rt.session.SkippedCount))
								}
								if rt.session.RulesPath != "" {
									metaParts = append(metaParts, rt.session.RulesPath)
								}
								if len(metaParts) > 0 {
									ui.Text(strings.Join(metaParts, " · ")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
								}
							}
						})
						if !rt.reviewJob.running {
							if w.repo != nil && len(findings) > 0 {
								busy := w.anyFixRunning()
								if critCount > 0 {
									critItems := fixItemsFromFindings(findings, true)
									ui.PrimaryButton(w.tf("ai.fix_critical", critCount)).Disabled(busy).OnClick(func() {
										w.requestAIFix(rt, critItems, w.tfPeek("ai.critical_count", critCount))
									})
								} else {
									allItems := fixItemsFromFindings(findings, false)
									ui.Button(w.tf("ai.fix_all", len(allItems))).Disabled(busy).OnClick(func() {
										w.requestAIFix(rt, allItems, rt.session.ScopeLabel)
									})
								}
							}
						}
					})

					if len(findings) == 0 {
						ui.Text(w.t("ai.no_findings")).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold))
					}
					markdown.View(an.OverallSummary, w.markdownOptions())
					if len(findings) > 0 {
						if critCount > 0 && optCount > 0 {
							ui.Row().Style(s.Gap(6), s.Align(s.Center), s.PaddingTop(2)).Children(func() {
								filterOpts := []struct {
									val   int
									label string
								}{
									{0, w.tf("ai.filter_all_count", len(findings))},
									{1, w.tf("ai.filter_critical_count", critCount)},
									{2, w.tf("ai.filter_notes_count", optCount)},
								}
								for _, opt := range filterOpts {
									o := opt
									active := rt.findingFilter == o.val
									pill := ui.ButtonBase().Label(o.label).
										Style(s.Padding(3, 9), s.Radius(radiusSm), s.Hover(s.Background(pal.hover))).
										OnClick(func() {
											rt.findingFilter = o.val
											w.bumpAITick()
										})
									if active {
										pill.Style(s.Background(s.Palette.Accent.Alpha(0.14)))
									} else {
										pill.Style(s.Background(pal.pill))
									}
									pill.Children(func() {
										col := s.Palette.TextMuted
										wt := s.Regular
										if active {
											col = s.Palette.Accent
											wt = s.Semibold
										}
										ui.Text(o.label).Style(s.FontSize(fontSmall), s.FontWeight(wt), s.TextColor(col))
									})
								}
							})
						}

						type indexedFinding struct {
							idx int
							f   reviewFinding
						}
						var filtered []indexedFinding
						for i, f := range findings {
							if rt.findingFilter == 1 && !f.critical {
								continue
							}
							if rt.findingFilter == 2 && f.critical {
								continue
							}
							filtered = append(filtered, indexedFinding{idx: i, f: f})
						}

						const previewCount = 6
						limit := len(filtered)
						if !rt.allNotes && limit > previewCount {
							limit = previewCount
						}
						ui.Column().Style(s.Gap(6), s.PaddingTop(4), s.Width(s.Fill)).Children(func() {
							for i := 0; i < limit; i++ {
								origIdx := filtered[i].idx
								f := filtered[i].f
								loc := f.location()
								canLocate := f.canLocate(targets[f.path])
								ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(radiusMd), s.Gap(4),
									s.Background(pal.pill), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
										if f.critical {
											ui.Text(w.t("diff.critical")).Style(s.FontSize(fontMicro), s.FontWeight(s.Semibold), s.Padding(1, 5), s.Radius(radiusXs),
												s.Background(pal.delBg), s.TextColor(pal.delText), s.NoShrink(true))
										} else if f.isFileNote {
											ui.Text(w.t("ai.file_note_badge")).Style(s.FontSize(fontMicro), s.FontWeight(s.Semibold), s.Padding(1, 5), s.Radius(radiusXs),
												s.Background(pal.headerBg), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
										} else {
											ui.Text(w.t("ai.note_badge")).Style(s.FontSize(fontMicro), s.FontWeight(s.Semibold), s.Padding(1, 5), s.Radius(radiusXs),
												s.Background(pal.headerBg), s.TextColor(s.Palette.Accent), s.NoShrink(true))
										}
										if canLocate {
											ui.ButtonBase().Label(w.t("ai.open_in_diff")+" · "+loc).Tooltip(w.t("ai.open_in_diff")).
												Style(s.MinWidth(0), s.Padding(3, 4), s.Radius(radiusXs), s.Hover(s.Background(pal.hover))).
												OnClick(func() { w.jumpToReviewFinding(rt, findings, origIdx) }).Children(func() {
												ui.Text(loc+" ↗").Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent), s.SingleLine(true))
											})
										} else {
											ui.Text(loc).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
											ui.Text(w.t("ai.location_unavailable")).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
										}
										if strings.TrimSpace(f.groupLabel) != "" {
											ui.Text(f.groupLabel).Style(s.FontSize(fontMicro), s.Padding(1, 5), s.Radius(radiusXs),
												s.Background(pal.headerBg), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
										}
										ui.Box().Style(s.Grow(1))
										w.findingActionsMenu(pal, rt, f)
									})
									markdown.View(f.text, w.markdownOptions())
								})
							}
							if len(filtered) > previewCount {
								lbl := w.tf("ai.show_more_notes", len(filtered)-previewCount)
								if rt.allNotes {
									lbl = w.t("ai.show_fewer_notes")
								}
								ui.Button(lbl).OnClick(func() {
									rt.allNotes = !rt.allNotes
									w.bumpAITick()
								})
							}
						})
					}
				})

			})
		})
		w.backToTopButton(pal, w.aiReviewScroll, false)
		})
	})
}

func firstNoteLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return s
}

type reviewFinding struct {
	groupKey   string
	groupLabel string
	path       string
	side       side
	line       int
	text       string
	critical   bool
	isFileNote bool
}

func (f reviewFinding) toFixItem() agent.FixItem {
	sd := "additions"
	if f.side == sideOld {
		sd = "deletions"
	}
	return agent.FixItem{
		Group:    f.groupLabel,
		Path:     f.path,
		Side:     sd,
		Line:     f.line,
		Text:     f.text,
		Critical: f.critical,
	}
}

func fixItemsFromFindings(findings []reviewFinding, criticalOnly bool) []agent.FixItem {
	var out []agent.FixItem
	for _, f := range findings {
		if criticalOnly && !f.critical {
			continue
		}
		out = append(out, f.toFixItem())
	}
	return out
}

func collectReviewFindings(an *agent.Analysis) []reviewFinding {
	if an == nil {
		return nil
	}
	var critical, optional []reviewFinding
	for _, g := range an.Groups {
		for _, ln := range g.LineNotes {
			sd := sideNew
			if ln.Side == "deletions" {
				sd = sideOld
			}
			item := reviewFinding{
				groupKey:   g.Key,
				groupLabel: g.Label,
				path:       ln.Path,
				side:       sd,
				line:       ln.Line,
				text:       ln.Text,
				critical:   ln.Critical,
			}
			if item.critical {
				critical = append(critical, item)
			} else {
				optional = append(optional, item)
			}
		}
		for _, fn := range g.FileNotes {
			item := reviewFinding{
				groupKey:   g.Key,
				groupLabel: g.Label,
				path:       fn.Path,
				text:       fn.Text,
				critical:   fn.Critical,
				isFileNote: true,
			}
			if item.critical {
				critical = append(critical, item)
			} else {
				optional = append(optional, item)
			}
		}
	}
	return append(critical, optional...)
}

func formatSingleNoteForAI(n *aiNote) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	if n.critical {
		b.WriteString("[CRITICAL] ")
	}
	if n.line > 0 {
		fmt.Fprintf(&b, "`%s:%d`", n.path, n.line)
	} else {
		fmt.Fprintf(&b, "`%s`", n.path)
	}
	if n.side == sideOld {
		b.WriteString(" (deleted line)")
	}
	b.WriteString(": ")
	b.WriteString(strings.TrimSpace(n.text))
	return b.String()
}

func formatSingleFindingPrompt(f reviewFinding, scope, lang string) string {
	ref := formatSingleNoteForAI(&aiNote{
		path:     f.path,
		side:     f.side,
		line:     f.line,
		text:     f.text,
		critical: f.critical,
	})
	var b strings.Builder
	if lang == "zh-CN" {
		b.WriteString("请作为资深工程师核实并修复以下 Code Review 问题：\n\n")
		if strings.TrimSpace(scope) != "" {
			fmt.Fprintf(&b, "- 评审范围：%s\n", strings.TrimSpace(scope))
		}
		if strings.TrimSpace(f.groupLabel) != "" {
			fmt.Fprintf(&b, "- 所属模块：%s\n", strings.TrimSpace(f.groupLabel))
		}
		fmt.Fprintf(&b, "- 问题详情：%s\n\n", ref)
		b.WriteString("要求：\n1. 先读取对应文件及上下文确认问题是否真实存在；若已修复或属于误报，请说明原因不要盲改。\n2. 保持最小必要改动，避免破坏现有逻辑。\n3. 补充或更新针对性单元测试，并运行相关测试验证通过。\n")
		return b.String()
	}
	b.WriteString("Please verify and fix the following code review finding as a senior engineer:\n\n")
	if strings.TrimSpace(scope) != "" {
		fmt.Fprintf(&b, "- Review Scope: %s\n", strings.TrimSpace(scope))
	}
	if strings.TrimSpace(f.groupLabel) != "" {
		fmt.Fprintf(&b, "- Group: %s\n", strings.TrimSpace(f.groupLabel))
	}
	fmt.Fprintf(&b, "- Finding: %s\n\n", ref)
	b.WriteString("Requirements:\n1. Inspect the file context first to confirm the issue; if it is already resolved or a false positive, explain why instead of forcing a change.\n2. Make minimal, surgical edits preserving existing behavior.\n3. Add or update targeted regression tests and run the relevant test suite to verify.\n")
	return b.String()
}

func formatAnalysisForAI(an *agent.Analysis, scope, prefix, lang string, criticalOnly bool) string {
	if an == nil {
		return ""
	}
	findings := collectReviewFindings(an)
	var critList, optList []reviewFinding
	for _, f := range findings {
		if f.critical {
			critList = append(critList, f)
		} else if !criticalOnly {
			optList = append(optList, f)
		}
	}

	var b strings.Builder
	if strings.TrimSpace(prefix) != "" {
		b.WriteString(strings.TrimSpace(prefix))
		b.WriteString("\n\n")
	}
	if lang == "zh-CN" {
		b.WriteString("请作为资深工程师逐条核实并修复以下 Code Review 意见：\n")
		b.WriteString("1. 先阅读对应文件及上下文确认问题是否真实成立，避免盲改误报。\n")
		b.WriteString("2. 优先修复「必须修复（CRITICAL）」条目；「参考说明与建议」仅在确实能提升正确性或可维护性时再按需调整。\n")
		b.WriteString("3. 做最小必要改动，保持原有行为稳定，不要顺带重构无关代码。\n")
		b.WriteString("4. 为关键修复补充或更新回归测试，并运行相关测试与检查确认全部通过。\n")
		b.WriteString("5. 完成后简要汇报：每条问题的处理结论（已修复/无需修改及原因）、修改的文件、以及测试命令与结果。\n\n")
	} else {
		b.WriteString("Please verify and address these code review findings as a senior engineer:\n")
		b.WriteString("1. Read the relevant files and surrounding context first to verify each issue before editing; skip false positives.\n")
		b.WriteString("2. Prioritize the Must Fix (CRITICAL) items; treat Optional Notes as non-blocking unless they clearly improve correctness.\n")
		b.WriteString("3. Make minimal, surgical edits that preserve existing behavior.\n")
		b.WriteString("4. Add or update targeted regression tests for your fixes and run the relevant checks/tests to confirm they pass.\n")
		b.WriteString("5. Summarize each finding's disposition (fixed vs skipped with reason), changed files, and verification results.\n\n")
	}

	if strings.TrimSpace(scope) != "" {
		fmt.Fprintf(&b, "Target: %s\n\n", scope)
	}
	if strings.TrimSpace(an.OverallSummary) != "" {
		b.WriteString("## Summary\n\n")
		b.WriteString(strings.TrimSpace(an.OverallSummary))
		b.WriteString("\n\n")
	}

	writeList := func(title string, list []reviewFinding) {
		if len(list) == 0 {
			return
		}
		fmt.Fprintf(&b, "## %s\n\n", title)
		for i, f := range list {
			ref := formatSingleNoteForAI(&aiNote{
				path:     f.path,
				side:     f.side,
				line:     f.line,
				text:     f.text,
				critical: f.critical,
			})
			if strings.TrimSpace(f.groupLabel) != "" {
				fmt.Fprintf(&b, "%d. [%s] %s\n", i+1, f.groupLabel, ref)
			} else {
				fmt.Fprintf(&b, "%d. %s\n", i+1, ref)
			}
		}
		b.WriteByte('\n')
	}

	if lang == "zh-CN" {
		writeList(fmt.Sprintf("必须修复 — 关键问题 (%d)", len(critList)), critList)
		writeList(fmt.Sprintf("参考说明与建议 (%d)", len(optList)), optList)
	} else {
		writeList(fmt.Sprintf("Must Fix — Critical Issues (%d)", len(critList)), critList)
		writeList(fmt.Sprintf("Optional — Notes & Suggestions (%d)", len(optList)), optList)
	}
	return strings.TrimSpace(b.String()) + "\n"
}

func (w *window) requestAIFix(rt *aiSessionRuntime, items []agent.FixItem, targetLabel string) {
	if w.repo == nil || rt == nil || rt.session == nil || len(items) == 0 {
		return
	}
	if w.anyFixRunning() {
		w.toast(w.tPeek("ai.fix_busy_toast"))
		return
	}
	if _, ok := w.chosenAgent(); !ok {
		w.toast(w.tPeek("ai.fix_no_agent"))
		return
	}
	label := strings.TrimSpace(targetLabel)
	if label == "" {
		label = rt.session.ScopeLabel
	}
	w.aiFixConfirmTitle.Set(w.tPeek("ai.fix_confirm_title"))
	if rt.session.SourceKind == sourceWorkingTree {
		w.aiFixConfirmMsg.Set(w.tfPeek("ai.fix_confirm_worktree_msg", label))
	} else {
		w.aiFixConfirmMsg.Set(w.tfPeek("ai.fix_confirm_history_msg", rt.session.ScopeLabel))
	}
	w.aiFixConfirmAction = func() {
		w.runSessionFix(rt, items, label)
	}
	w.aiFixConfirmOpen.Set(true)
}

func (w *window) runSessionFix(rt *aiSessionRuntime, items []agent.FixItem, targetLabel string) {
	if w.repo == nil || rt == nil || rt.session == nil || len(items) == 0 || w.anyFixRunning() {
		return
	}
	ag, ok := w.chosenAgent()
	if !ok {
		rt.fixJob.err = w.tPeek("ai.fix_no_agent")
		w.bumpAITick()
		return
	}
	st := w.settingsSnapshot()
	req := agent.FixRequest{
		Dir:          w.repo.Root,
		Model:        w.effectiveModel(ag),
		Reasoning:    w.effectiveReasoning(ag),
		Scope:        rt.session.ScopeLabel,
		Items:        items,
		Language:     activeLang(st),
		CustomPrompt: st.WalkthroughPrompt,
	}
	if rt.session.Review != nil {
		req.Summary = rt.session.Review.OverallSummary
	}

	ctx, cancel := context.WithCancel(context.Background())
	rt.fixJob.running = true
	rt.fixJob.err = ""
	rt.fixJob.progress = "Starting " + ag.Label + "…"
	rt.fixJob.steps = []string{rt.fixJob.progress}
	rt.fixJob.started = time.Now()
	rt.fixJob.cancel = cancel
	rt.fixJob.agent = ag.Label
	rt.fixJob.model = req.Model
	started := rt.fixJob.started
	current := func() bool {
		return w.aiSessions[rt.session.ID] == rt && rt.fixJob.running && rt.fixJob.started == started
	}
	rt.fixTarget = targetLabel
	rt.fixResult = nil
	w.bumpAITick()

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
					w.postWork(w.bumpAITick)
				}
			}
		}()
	}

	go func() {
		defer cancel()
		res, err := agent.Fix(ctx, ag, req, func(msg string) {
			w.postWork(func() {
				if !current() {
					return
				}
				rt.fixJob.progress = msg
				recordStep(&rt.fixJob.steps, msg)
				w.bumpAITick()
			})
		})
		w.postWork(func() {
			if !current() {
				return
			}
			rt.fixJob.running = false
			rt.fixJob.cancel = nil
			rt.fixJob.progress = ""
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					rt.fixJob.err = err.Error()
				}
				w.bumpAITick()
				return
			}
			w.noteModelFallback(ag.Name, req.Model, res.Model)
			rt.fixResult = res
			if w.sourceSig.Peek().kind == sourceWorkingTree {
				w.refresh()
			} else if len(res.ChangedFiles) > 0 {
				w.dirtyWorktreeSig.Set(true)
			}
			w.toast(w.tfPeek("ai.fix_done_toast", targetLabel))
			w.bumpAITick()
		})
	}()
}

func (w *window) stopSessionFix(rt *aiSessionRuntime) {
	if rt == nil {
		return
	}
	if rt.fixJob.cancel != nil {
		rt.fixJob.cancel()
		rt.fixJob.cancel = nil
	}
	rt.fixJob.running = false
	rt.fixJob.progress = ""
	w.bumpAITick()
}

func (w *window) findingActionsMenu(pal *palette, rt *aiSessionRuntime, f reviewFinding) {
	loc := f.location()
	roostMoreMenu(pal, w.t("ai.finding_actions")+" · "+loc, func(m *ui.Menu) {
		if w.repo != nil {
			m.Item(w.tPeek("ai.fix_one")).Disabled(w.anyFixRunning()).OnClick(func() {
				w.requestAIFix(rt, []agent.FixItem{f.toFixItem()}, loc)
			})
		}
		m.Item(w.tPeek("ai.copy_note")).OnClick(func() {
			c := ui.Current()
			c.WriteClipboard(formatSingleFindingPrompt(f, rt.session.ScopeLabel, activeLang(w.settingsSnapshot())))
			c.Toast(w.tPeek("ai.copied_note"))
		})
	})
}

func (w *window) aiNoteCard(n *aiNote) {
	pal := paletteFor(ui.Current().Theme())
	border := s.Palette.Accent.Alpha(0.35)
	if n.critical {
		border = pal.delBar.Alpha(0.45)
	}
	ui.Column().Style(s.Padding(8, 12), s.Radius(radiusMd), s.Gap(4),
		s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(border)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(iconSparkle).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.Accent))
			ui.Text(w.t("ai.note")).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
			if n.critical {
				ui.Text(w.t("diff.critical")).Style(s.FontSize(fontMicro), s.FontWeight(s.Semibold), s.TextColor(pal.delText))
			}
			if w.fileChangedSinceReview(n.path) {
				ui.Text(w.t("ai.file_modified_badge")).Style(s.FontSize(fontMicro), s.FontWeight(s.Semibold),
					s.Padding(1, 5), s.Radius(radiusXs), s.Background(pal.pill), s.TextColor(pal.ref))
			}
			ui.Box().Style(s.Grow(1))
			if rt := w.preferredRecord(w.source, aiModeReview); rt != nil {
				w.findingActionsMenu(pal, rt, reviewFinding{path: n.path, side: n.side, line: n.line, text: n.text, critical: n.critical})
			}
		})
		markdown.View(n.text, w.markdownOptions())
	})
}

var detectAgents bool

var agentsFound struct {
	mu            sync.Mutex
	list          []agent.Agent
	started, done bool
}

func installedAgents() ([]agent.Agent, bool) {
	agentsFound.mu.Lock()
	defer agentsFound.mu.Unlock()
	if !agentsFound.started && detectAgents {
		agentsFound.started = true
		go func() {
			list := agent.Installed()
			agentsFound.mu.Lock()
			agentsFound.list, agentsFound.done = list, true
			agentsFound.mu.Unlock()
			invalidateWindows()
		}()
	}
	return agentsFound.list, agentsFound.done
}

type agentModels struct {
	models    []agent.Model
	def       string
	err       error
	done      bool
	fetching  bool
	fetchedAt time.Time
}

var modelsFound struct {
	mu      sync.Mutex
	byAgent map[string]*agentModels
}

func modelsOf(a agent.Agent, dir string) agentModels {
	modelsFound.mu.Lock()
	defer modelsFound.mu.Unlock()
	if modelsFound.byAgent == nil {
		modelsFound.byAgent = map[string]*agentModels{}
	}
	list := modelsFound.byAgent[a.Name]
	if list == nil {
		list = &agentModels{}
		modelsFound.byAgent[a.Name] = list
	}
	if a.Name == "claude" && !list.done && !list.fetching {
		models, def, err := agent.Models(context.Background(), a, dir)
		list.models, list.def, list.err = models, def, err
		list.done, list.fetching, list.fetchedAt = true, false, time.Now()
		return *list
	}
	if detectAgents && !list.fetching && (!list.done || time.Since(list.fetchedAt) > 5*time.Minute) {
		list.fetching = true
		go func() {
			models, def, err := agent.Models(context.Background(), a, dir)
			modelsFound.mu.Lock()
			list.models, list.def, list.err = models, def, err
			list.done, list.fetching, list.fetchedAt = true, false, time.Now()
			modelsFound.mu.Unlock()
			invalidateWindows()
		}()
	}
	return *list
}

func refreshModelsOf(a agent.Agent, dir string) {
	modelsFound.mu.Lock()
	if modelsFound.byAgent == nil {
		modelsFound.byAgent = map[string]*agentModels{}
	}
	list := modelsFound.byAgent[a.Name]
	if list == nil {
		list = &agentModels{}
		modelsFound.byAgent[a.Name] = list
	}
	if list.fetching {
		modelsFound.mu.Unlock()
		return
	}
	list.done = false
	list.err = nil
	list.fetchedAt = time.Time{}
	modelsFound.mu.Unlock()
	invalidateWindows()
	_ = modelsOf(a, dir)
}

func looksLikeForeignLegacyModel(agentName, model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return false
	}
	isOpenAI := strings.HasPrefix(m, "gpt-") || strings.HasPrefix(m, "gpt4") ||
		strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4") ||
		strings.Contains(m, "codex")
	isClaude := strings.Contains(m, "claude") || m == "sonnet" || m == "opus" || m == "haiku" || m == "fable"
	isGemini := strings.HasPrefix(m, "gemini")
	switch agentName {
	case "agy":
		return isOpenAI
	case "claude":
		return isOpenAI || isGemini
	case "codex":
		return isClaude || isGemini
	}
	return false
}

func (w *window) effectiveModelFor(a agent.Agent, list agentModels) string {
	st := w.settingsSnapshot()
	if own := st.OwnModelFor(a.Name); own != "" {
		return own
	}
	legacy := strings.TrimSpace(st.AIModel)
	if legacy == "" {
		return ""
	}
	if list.done && list.err == nil && len(list.models) > 0 {
		if slices.ContainsFunc(list.models, func(md agent.Model) bool { return md.ID == legacy }) {
			return legacy
		}
		return ""
	}
	if looksLikeForeignLegacyModel(a.Name, legacy) {
		return ""
	}
	return legacy
}

func (w *window) effectiveModel(a agent.Agent) string {
	dir := ""
	if w.repo != nil {
		dir = w.repo.Root
	}
	return w.effectiveModelFor(a, modelsOf(a, dir))
}

func invalidateWindows() {
	windowsMu.Lock()
	ws := slices.Clone(windows)
	windowsMu.Unlock()
	for _, w := range ws {
		w.postUI(func() {
			w.bumpAITick()
		})
	}
}

func (w *window) agentMenu() {
	installed, known := installedAgents()
	chosen := w.settingsSnapshot().AIAgent
	label := w.t("settings.ai_agent.auto")
	if a, ok := agent.ByName(chosen); ok {
		label = a.Label
	} else if len(installed) > 0 {
		label = installed[0].Label
	}
	ui.MenuButton(label, func(m *ui.Menu) { w.agentMenuItems(m, installed, known) }).Tooltip(w.t("ai.choose_agent"))
}

func (w *window) agentMenuItems(m *ui.Menu, installed []agent.Agent, known bool) {
	autoLabel := w.t("settings.ai_agent.auto")
	if len(installed) > 0 {
		autoLabel = w.t("settings.ai_agent.auto") + " (" + installed[0].Label + ")"
	}
	m.Item(autoLabel).Checked(w.settingsSnapshot().AIAgent == "").OnClick(func() {
		cfg.Update(func(s *Settings) { s.SwitchAgent("") })
	})
	m.Separator()
	for _, a := range agent.All {
		ag := a
		missing := known && !slices.Contains(installed, ag)
		item := ag.Label
		if missing {
			item += " (not installed)"
		}
		m.Item(item).Checked(w.settingsSnapshot().AIAgent == ag.Name).Disabled(missing).OnClick(func() {
			cfg.Update(func(s *Settings) { s.SwitchAgent(ag.Name) })
		})
	}
}

func (w *window) modelMenu() {
	a, ok := w.chosenAgent()
	if !ok {
		return
	}
	dir := ""
	if w.repo != nil {
		dir = w.repo.Root
	}
	list := modelsOf(a, dir)
	chosen := w.effectiveModelFor(a, list)
	label := "Default Model"
	if chosen != "" {
		label = modelName(chosen, list.models)
	}
	ui.MenuButton(label, func(m *ui.Menu) { w.modelMenuItems(m, list, chosen, a, dir) }).Tooltip(func() string { return w.tf("ai.model_tooltip", cmp.Or(chosen, cmp.Or(list.def, a.Label))) })
}

func (w *window) analysisModelOptions(m *ui.Menu) {
	m.Submenu(w.tPeek("ai.choose_agent"), func(sub *ui.Menu) {
		installed, known := installedAgents()
		w.agentMenuItems(sub, installed, known)
	})
	if a, ok := w.chosenAgent(); ok && w.repo != nil {
		list := modelsOf(a, w.repo.Root)
		chosen := w.effectiveModelFor(a, list)
		m.Submenu(w.tPeek("settings.ai_model"), func(sub *ui.Menu) {
			w.modelMenuItems(sub, list, chosen, a, w.repo.Root)
		})
		if levels := effortLevelsFor(a, chosen, list.models); len(levels) > 0 {
			m.Submenu(w.tPeek("ai.reasoning"), func(sub *ui.Menu) {
				w.reasoningMenuItems(sub, a, levels)
			})
		}
	}
}

// effortLevelsFor lists the reasoning levels an agent accepts for a
// model: the catalog's own levels for Codex, the documented sets for
// Claude and Antigravity, none for OpenCode and Pi.
func effortLevelsFor(a agent.Agent, model string, models []agent.Model) []string {
	switch a.Name {
	case "codex":
		for _, md := range models {
			if md.ID == model && md.Efforts != "" {
				return strings.Split(md.Efforts, ",")
			}
		}
		return []string{"low", "medium", "high", "xhigh", "max"}
	case "claude":
		return []string{"low", "medium", "high", "xhigh", "max"}
	case "agy":
		return []string{"none", "low", "medium", "high", "xhigh", "max"}
	}
	return nil
}

// effectiveReasoning is the configured reasoning effort for an agent,
// dropped when the chosen Codex model does not accept it.
func (w *window) effectiveReasoning(a agent.Agent) string {
	eff := w.settingsSnapshot().ReasoningFor(a.Name)
	if eff == "" {
		return ""
	}
	if a.Name == "codex" && w.repo != nil {
		list := modelsOf(a, w.repo.Root)
		model := w.effectiveModelFor(a, list)
		for _, md := range list.models {
			if md.ID == model && md.Efforts != "" && !slices.Contains(strings.Split(md.Efforts, ","), eff) {
				return ""
			}
		}
	}
	return eff
}

// noteModelFallback clears an agent's chosen model when a run fell
// back to the default because the chosen one was unavailable, so the
// next run does not pay the failed attempt again.
func (w *window) noteModelFallback(agentName, requested, used string) {
	if requested == "" || used == "" || used == requested {
		return
	}
	cfg.Update(func(s *Settings) { s.SetModelFor(agentName, "") })
}

func effortLabel(level string) string {
	if level == "" {
		return "Default"
	}
	return strings.ToUpper(level[:1]) + level[1:]
}

func (w *window) reasoningMenuItems(m *ui.Menu, a agent.Agent, levels []string) {
	cur := w.settingsSnapshot().ReasoningFor(a.Name)
	m.Item(effortLabel("")).Checked(cur == "").OnClick(func() {
		cfg.Update(func(s *Settings) { s.SetReasoningFor(a.Name, "") })
	})
	m.Separator()
	for _, lvl := range levels {
		level := lvl
		m.Item(effortLabel(level)).Checked(cur == level).OnClick(func() {
			cfg.Update(func(s *Settings) { s.SetReasoningFor(a.Name, level) })
		})
	}
}

func (w *window) modelMenuItems(m *ui.Menu, list agentModels, chosen string, a agent.Agent, dir string) {
	agentName := a.Name
	setModel := func(id string) { cfg.Update(func(s *Settings) { s.SetModelFor(agentName, id) }) }
	def := "Default"
	if list.def != "" {
		def += " (" + list.def + ")"
	}
	m.Item(def).Checked(chosen == "").OnClick(func() { setModel("") })
	m.Separator()
	if chosen != "" && !slices.ContainsFunc(list.models, func(md agent.Model) bool { return md.ID == chosen }) {
		m.Item(chosen).Checked(true)
	}
	switch {
	case !list.done:
		m.Item(w.t("ai.loading_models")).Disabled(true)
		return
	case list.err != nil:
		msg := firstNoteLine(list.err.Error())
		if len(msg) > 80 {
			msg = msg[:80] + "…"
		}
		m.Item(msg).Disabled(true)
		if a.Name != "claude" {
			m.Separator()
			m.Item(w.t("empty.try_again")).OnClick(func() { refreshModelsOf(a, dir) })
		}
		return
	}
	modelItems(m, list.models, func(m *ui.Menu, lbl, id string) {
		modelID := id
		m.Item(lbl).Checked(chosen == modelID).OnClick(func() { setModel(modelID) })
	})
	if a.Name != "claude" {
		m.Separator()
		m.Item(w.t("menu.refresh")).OnClick(func() { refreshModelsOf(a, dir) })
	}
}

func modelName(id string, models []agent.Model) string {
	name := id
	if i := slices.IndexFunc(models, func(md agent.Model) bool { return md.ID == id }); i >= 0 {
		name = models[i].Label
	}
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	return name
}

func modelItems(m *ui.Menu, models []agent.Model, item func(m *ui.Menu, label, id string)) {
	vendor := func(md agent.Model) string {
		if v, _, ok := strings.Cut(md.Label, "/"); ok {
			return v
		}
		return ""
	}
	for _, p := range groupModels(models, func(md agent.Model) string { return md.Provider }) {
		if p.key == "" {
			for _, md := range p.models {
				item(m, md.Label, md.ID)
			}
			continue
		}
		m.Submenu(p.key, func(m *ui.Menu) {
			for _, v := range groupModels(p.models, vendor) {
				if v.key == "" {
					for _, md := range v.models {
						item(m, md.Label, md.ID)
					}
					continue
				}
				m.Submenu(v.key, func(m *ui.Menu) {
					for _, md := range v.models {
						item(m, strings.TrimPrefix(md.Label, v.key+"/"), md.ID)
					}
				})
			}
		})
	}
}

type modelGroup struct {
	key    string
	models []agent.Model
}

func groupModels(models []agent.Model, key func(agent.Model) string) []modelGroup {
	var groups []modelGroup
	at := map[string]int{}
	for _, md := range models {
		k := key(md)
		i, ok := at[k]
		if !ok {
			i = len(groups)
			at[k] = i
			groups = append(groups, modelGroup{key: k})
		}
		groups[i].models = append(groups[i].models, md)
	}
	return groups
}
