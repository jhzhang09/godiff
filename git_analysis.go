package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type analysisLocation struct {
	source          source
	tab, pane, mode int
	record          string
	checked         map[string]bool
	origin          source
	scrollY         float32
}

func (w *window) rememberHistoryReturn() {
	w.saveReadingPosition()
	if w.historyReturn != nil {
		return
	}
	loc := &analysisLocation{source: w.source, tab: w.tab.Peek(), pane: w.gitAnalysisPane.Peek(), mode: w.aiViewMode.Peek(), record: w.activeAISessionID.Peek(), checked: maps.Clone(w.gitCheckedCommits), origin: w.gitSelectionOrigin}
	if w.reviewScroll != nil {
		loc.scrollY = w.reviewScroll.Y()
	}
	w.historyReturn = loc
}

func (w *window) returnFromHistory() {
	loc := w.historyReturn
	if loc == nil {
		w.openSourceInWorkspace(w.source)
		return
	}
	restore := func() {
		w.historyReturn = nil
		w.openSourceInWorkspace(loc.source)
		w.tab.Set(loc.tab)
		w.gitCheckedCommits = maps.Clone(loc.checked)
		w.gitSelectionOrigin = loc.origin
		w.gitCheckedTick.Update(func(n int) int { return n + 1 })
		if rt := w.aiSessions[loc.record]; rt != nil {
			w.showGitRecord(rt, loc.mode)
		}
		w.gitAnalysisPane.Set(loc.pane)
		if w.reviewScroll != nil {
			w.reviewScroll.ScrollTo(0, loc.scrollY)
		}
	}
	if loc.source != w.source && w.hasDirtyFiles() {
		w.unsavedAction = func() { w.applySource(loc.source); restore() }
		w.unsavedDialog.Set(true)
		return
	}
	restore()
}

func (w *window) setCheckedCommits(next map[string]bool) {
	origin := w.gitSelectionOrigin
	if len(w.gitCheckedCommits) == 0 {
		origin = w.source
	}
	hashes := make([]string, 0, len(next))
	for hash, checked := range next {
		if checked {
			hashes = append(hashes, hash)
		}
	}
	slices.Sort(hashes)
	target := origin
	if len(hashes) > 0 {
		target = normalizeSource(source{kind: sourceCommits, ref: strings.Join(hashes, ",")})
	}
	apply := func() { w.gitCheckedCommits = next; w.gitSelectionOrigin = origin; w.applyCheckedCommits() }
	if target != w.source && w.hasDirtyFiles() {
		w.unsavedAction = func() { w.applySource(target); apply() }
		w.unsavedDialog.Set(true)
		return
	}
	apply()
}

func (w *window) toggleCheckedCommit(hash string) {
	next := maps.Clone(w.gitCheckedCommits)
	if next[hash] {
		delete(next, hash)
	} else {
		next[hash] = true
	}
	w.setCheckedCommits(next)
}

func (w *window) applyCheckedCommits() {
	w.gitCheckedTick.Update(func(n int) int { return n + 1 })
	hashes := w.selectedGitCommitHashes()
	if len(hashes) == 0 {
		w.setSource(w.gitSelectionOrigin)
		return
	}
	w.openCommitsSource(hashes)
}

func (session *AISession) versionTime() time.Time {
	if !session.GeneratedAt.IsZero() {
		return session.GeneratedAt
	}
	return session.CreatedAt
}

func (rt *aiSessionRuntime) job(mode int) *aiJobState {
	if mode == aiModeReview {
		return &rt.reviewJob
	}
	return &rt.tourJob
}

func (rt *aiSessionRuntime) succeeded(mode int) bool {
	if mode == aiModeReview {
		return rt.session.Review != nil
	}
	return rt.session.Walkthrough != nil && len(rt.session.Walkthrough.Steps) > 0
}

func (rt *aiSessionRuntime) hasMode(mode int) bool {
	return rt.succeeded(mode) || rt.job(mode).running || rt.job(mode).err != "" || rt.session.Status[mode] != ""
}

func (w *window) recordsForSource(src source, mode int) []*aiSessionRuntime {
	src = normalizeSource(src)
	var records []*aiSessionRuntime
	for _, rt := range w.listAISessions() {
		if rt.session.Source() == src && rt.hasMode(mode) {
			records = append(records, rt)
		}
	}
	return records
}

// 显式选择的版本保持不变；首次进入优先使用匹配当前输入的成功记录。
func (w *window) preferredRecord(src source, mode int) *aiSessionRuntime {
	w.ensureAISessionsLoaded()
	src = normalizeSource(src)
	if rt := w.aiSessions[w.selectedRecords[src][mode]]; rt != nil && rt.hasMode(mode) {
		return rt
	}
	var best *aiSessionRuntime
	for _, rt := range w.recordsForSource(src, mode) {
		if best == nil {
			best = rt
			continue
		}
		a, b := rt.succeeded(mode), best.succeeded(mode)
		if a != b {
			if a {
				best = rt
			}
			continue
		}
		av, bv := rt.session.LastViewed[mode], best.session.LastViewed[mode]
		if !av.Equal(bv) {
			if av.After(bv) {
				best = rt
			}
			continue
		}
		if src == w.source && a {
			af, bf := w.recordMatchesInput(rt), w.recordMatchesInput(best)
			if af != bf {
				if af {
					best = rt
				}
				continue
			}
		}
		if rt.session.versionTime().After(best.session.versionTime()) {
			best = rt
		}
	}
	return best
}

// 单一分区沿用旧指纹。同一路径有两个分区时，按固定顺序保存两个带分区前缀的指纹。
func analysisFingerprints(files []*fileState) map[string]string {
	result := make(map[string]string, len(files))
	for _, f := range files {
		if f.Directory {
			continue
		}
		fp := f.Fingerprint
		if previous, exists := result[f.Path]; exists {
			fp = min(previous, fp) + "\x00" + max(previous, fp)
		}
		result[f.Path] = fp
	}
	return result
}

func (w *window) recordMatchesInput(rt *aiSessionRuntime) bool {
	if rt.session.Source() != w.source || w.loadingSig.Peek() || w.loadErrSig.Peek() != nil {
		return false
	}
	if len(rt.session.Fingerprints) == 0 {
		return w.source.kind == sourceCommit || w.source.kind == sourceCommits
	}
	return maps.Equal(rt.session.Fingerprints, analysisFingerprints(w.files)) && w.sessionFreshForWorktree(rt)
}

func (w *window) scopeTitle(src source) string {
	title := w.sourceScopeLabel(src)
	if src.kind == sourceCommits {
		hashes := strings.Split(src.ref, ",")
		labels := make([]string, 0, min(3, len(hashes)))
		for _, h := range hashes[:min(3, len(hashes))] {
			labels = append(labels, shortHash(h))
		}
		title += " · " + strings.Join(labels, " + ")
		if len(hashes) > 3 {
			title += " …"
		}
	}
	return title
}

func (w *window) scopeSubject(src source) string {
	if src == w.source && src.kind == sourceCommits {
		var subjects []string
		for _, cm := range w.commitsSig.Peek() {
			subjects = append(subjects, cm.Subject)
		}
		if len(subjects) > 0 {
			return strings.Join(subjects, " / ")
		}
	}
	if src == w.source && w.commit != nil {
		return w.commit.Subject
	}
	for _, cm := range w.historySig.Peek() {
		if src.kind == sourceCommit && cm.Hash == src.ref {
			return cm.Subject
		}
	}
	for _, rt := range w.listAISessions() {
		if rt.session.Source() == src && rt.session.ScopeSubject != "" {
			return rt.session.ScopeSubject
		}
	}
	return ""
}

func (w *window) recordStatus(rt *aiSessionRuntime, mode int) string {
	job := rt.job(mode)
	if job.running {
		return w.tPeek("ai.running_badge")
	}
	if rt.session.Status[mode] == "cancelled" {
		return w.tPeek("ai.cancelled")
	}
	if job.err != "" {
		return w.tPeek("ai.failed")
	}
	if mode == aiModeReview && rt.session.Review != nil {
		n := rt.session.Review.CriticalFindings()
		if n > 0 {
			return w.tfPeek("ai.critical_count", n)
		}
		if n := len(collectReviewFindings(rt.session.Review)); n > 0 {
			return w.tfPeek("ai.optional_count", n)
		}
		return w.tPeek("ai.no_findings")
	}
	if mode == aiModeWalkthrough && rt.session.Walkthrough != nil {
		steps := rt.session.Walkthrough.Steps
		if len(steps) == 0 {
			return w.tPeek("ai.failed")
		}
		done := 0
		for _, step := range steps {
			if rt.session.Reviewed[step.ID] {
				done++
			}
		}
		if done == len(steps) {
			return w.tPeek("ai.read_complete")
		}
		if rt.session.LastViewed[mode].IsZero() {
			return w.tPeek("ai.has_tour")
		}
		return w.tfPeek("ai.read_step", min(rt.session.ActiveStep+1, len(steps)), len(steps))
	}
	return ""
}

func (w *window) gitAnalysisBar(pal *palette) {
	ui.Dynamic(func() {
		src := w.sourceSig.Get()
		_ = w.aiTick.Get()
		_ = w.activeAISessionID.Get()
		pane := w.gitAnalysisPane.Get()
		loading := w.loadingSig.Get()
		rangeNew := w.rangeNewSig.Get()
		ui.Column().Style(s.Padding(8, 12), s.Gap(6), s.Background(pal.headerBg), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text(w.scopeTitle(src)).Style(s.Grow(1), s.MinWidth(180), s.FontSize(fontSmall), s.FontWeight(s.Semibold))
				if src.kind == sourceCommits {
					ui.Button(w.t("ai.members")).Menu(func(m *ui.Menu) {
						for _, hash := range strings.Split(src.ref, ",") {
							m.Item(hash).OnClick(func() { w.openSourceInWorkspace(source{kind: sourceCommit, ref: hash}) })
						}
					})
					if !loading {
						key := "ai.selected_changes"
						if rangeNew != "" {
							key = "ai.combined_diff"
						}
						ui.Text(w.t(key)).Style(s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted))
					}
				}
				if src.kind == sourceCommit {
					var sets []source
					seen := map[source]bool{}
					for _, rt := range w.listAISessions() {
						set := rt.session.Source()
						if set.kind == sourceCommits && !seen[set] {
							for _, h := range strings.Split(set.ref, ",") {
								if h == src.ref {
									sets = append(sets, set)
									seen[set] = true
									break
								}
							}
						}
					}
					if len(sets) > 0 {
						ui.Button(w.tf("ai.related_sets", len(sets))).Menu(func(m *ui.Menu) {
							for _, set := range sets {
								m.Item(w.scopeTitle(set)).OnClick(func() { w.openSourceInWorkspace(set) })
							}
						})
					}
				}

			})
			ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
				for index, key := range []string{"git.diff_tab", "ai.mode_review", "ai.mode_walkthrough"} {
					label := w.t(key)
					var selected *aiSessionRuntime
					if index > 0 {
						selected = w.preferredRecord(src, index-1)
					}
					click := func() {
						w.saveReadingPosition()
						if index > 0 {
							if selected == nil {
								selected = w.createAISession(src)
							}
							w.showGitRecord(selected, index-1)
						}
						w.gitAnalysisPane.Set(index)
					}
					active := index == pane
					tab := ui.ButtonBase().Label(label).Style(s.Padding(5, 10), s.Radius(radiusSm), s.Hover(s.Background(pal.hover))).OnClick(func() {
						if !active {
							click()
						}
					})
					col := s.Palette.TextMuted
					if active {
						tab.Style(s.Background(s.Palette.Accent.Alpha(0.12)))
						col = s.Palette.Accent
					}
					if selected != nil {
						tab.Tooltip(w.recordStatus(selected, index-1))
					} else {
						switch index {
						case 1:
							tab.Tooltip(w.t("ai.review_tab_tip"))
						case 2:
							tab.Tooltip(w.t("ai.walkthrough_tab_tip"))
						}
					}
					tab.Children(func() { ui.Text(label).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.TextColor(col)) })
				}
			})
			if pane == 0 && !loading {
				if rt := w.aiSessions[w.tourReturnID]; rt != nil && rt.session.Source() == src && rt.session.Walkthrough != nil {
					ui.Button(w.t("ai.back_to_tour")).OnClick(func() { w.showGitRecord(rt, aiModeWalkthrough) })
				}
				if rt := w.preferredRecord(src, aiModeReview); rt != nil && rt.session.Review != nil {
					w.diffFindingBar(pal, rt)
				}
			}
		})
	})
}

func (w *window) diffFindingBar(pal *palette, rt *aiSessionRuntime) {
	findings := collectReviewFindings(rt.session.Review)
	indices := navigableFindings(findings, w.recordFiles(rt))
	if len(indices) == 0 {
		return
	}
	pos := slices.Index(indices, rt.session.SelectedFinding-1)
	ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(5), s.Align(s.Center), s.Padding(4, 6), s.Radius(radiusMd), s.Background(pal.pill)).Children(func() {
		label := w.tf("ai.browse_findings", len(indices))
		if pos >= 0 {
			label = w.tf("ai.finding_position", pos+1, len(indices)) + " · " + findings[indices[pos]].location()
		}
		ui.ButtonBase().Label(label).Tooltip(w.t("ai.jump_to_finding")).Style(s.Grow(1), s.MinWidth(0), s.Padding(4), s.Radius(radiusSm), s.Hover(s.Background(pal.hover))).
			Menu(func(m *ui.Menu) {
				for _, idx := range indices {
					item := findings[idx]
					m.Item(item.location() + " · " + firstNoteLine(item.text)).Checked(idx+1 == rt.session.SelectedFinding).
						OnClick(func() { w.jumpToReviewFinding(rt, findings, idx) })
				}
			}).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Text(label).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.SingleLine(true), s.MinWidth(0))
				ui.Icon(iconChevronDown).Style(s.Width(12), s.Height(12), s.NoShrink(true))
			})
		})
		roostCircleIconButton(pal, iconChevronLeft, w.t("ai.prev_note")+" (⇧N)").Disabled(len(indices) == 1 && pos == 0).OnClick(func() { w.nextNote(-1) })
		roostCircleIconButton(pal, iconChevronRight, w.t("ai.next_note_short")+" (N)").Disabled(len(indices) == 1 && pos == 0).OnClick(func() { w.nextNote(1) })
		ui.Button(w.t("ai.back_to_review")).OnClick(func() { w.showGitRecord(rt, aiModeReview) })
	})
}

func (w *window) analysisRecordHeader(pal *palette, rt *aiSessionRuntime, mode int) {
	versions := w.recordsForSource(rt.session.Source(), mode)
	if rt.saveErr != "" {
		ui.Text(rt.saveErr).Style(s.Padding(8, 16), s.FontSize(fontSmall), s.TextColor(pal.delText))
	}
	if mode == aiModeWalkthrough && rt.session.Walkthrough != nil {
		ui.Text(rt.session.Walkthrough.Title).Style(s.Padding(8, 16), s.FontSize(fontSubhead), s.FontWeight(s.Semibold))
	}
	ui.Row().Style(s.Padding(6, 16), s.Gap(8), s.Wrap(true), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		if rt.hasMode(mode) {
			ui.Text(w.recordTimeLabel(rt.session)).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
		}
		var newest *aiSessionRuntime
		for _, record := range versions {
			if record.succeeded(mode) {
				newest = record
				break
			}
		}
		if newest != nil && newest != rt {
			ui.Text(w.t("ai.historical_version")).Style(s.FontSize(fontSmall), s.TextColor(pal.ref))
			ui.Button(w.t("ai.open_latest")).OnClick(func() { w.showGitRecord(newest, mode) })
		}
		if len(versions) > 1 {
			ui.Button(w.tf("ai.versions_count", len(versions))).Menu(func(m *ui.Menu) {
				for _, record := range versions {
					m.Item(w.recordTimeLabel(record.session) + " · " + w.recordStatus(record, mode)).Checked(record == rt).OnClick(func() { w.showGitRecord(record, mode) })
				}
			})
		}
		ui.Box().Style(s.Grow(1))
		if rt.hasMode(mode) {
			roostMoreMenu(pal, w.t("ai.record_actions"), func(m *ui.Menu) {
				if mode == aiModeReview && rt.session.Review != nil {
					m.Item(w.tPeek("ai.rerun")).Disabled(rt.reviewJob.running || !w.analysisReady()).OnClick(func() { w.startRecord(rt, mode) })
					m.Item(w.tPeek("ai.copy_for_ai")).OnClick(func() {
						st := w.settingsSnapshot()
						if c := ui.Current(); c != nil {
							c.WriteClipboard(formatAnalysisForAI(rt.session.Review, rt.session.ScopeLabel, st.ReviewCommentsPrefix, activeLang(st), rt.findingFilter == 1))
						}
						w.toast(w.tPeek("ai.copied_review"))
					})
				}
				if mode == aiModeWalkthrough && rt.succeeded(mode) {
					m.Item(w.t("wt.regenerate")).Disabled(!w.analysisReady()).OnClick(func() { w.startRecord(rt, mode) })
					m.Item(w.t("wt.show_overview")).Checked(rt.session.ShowOverview).OnClick(func() { rt.session.ShowOverview = !rt.session.ShowOverview; w.saveAISession(rt) })
					m.Item(w.t("ai.copy_for_ai")).OnClick(func() {
						if c := ui.Current(); c != nil {
							c.WriteClipboard(formatWalkthroughForAI(rt.session.Walkthrough, rt.session.ScopeLabel))
						}
						w.toast(w.tPeek("ai.copied_walkthrough"))
					})
				}
				w.analysisModelOptions(m)
				m.Separator()
				key := "ai.delete_review"
				if mode == aiModeWalkthrough {
					key = "ai.delete_tour"
				}
				m.Item(w.t(key)).Disabled(rt.anyRunning()).OnClick(func() { w.deleteModeRecord(rt, mode) })
			})
		}
	})
	for _, job := range versions {
		if job != rt && job.job(mode).running {
			ui.Row().Style(s.Padding(8, 16), s.Gap(8), s.Wrap(true), s.Background(pal.pill)).Children(func() {
				ui.Spinner()
				ui.Text(w.t("ai.generating_new")+" · "+job.job(mode).progress).Style(s.Grow(1), s.FontSize(fontSmall))
				ui.Button(w.t("wt.stop")).OnClick(func() {
					if mode == aiModeReview {
						w.stopSessionReview(job)
					} else {
						w.stopSessionWalkthrough(job)
					}
				})
			})
		}
	}
	if len(versions) > 0 {
		latest := versions[0]
		if latest != rt && latest.job(mode).err != "" {
			ui.Row().Style(s.Padding(8, 16), s.Gap(8), s.Wrap(true)).Children(func() {
				ui.Text(w.t("ai.latest_failed")+" · "+firstNoteLine(latest.job(mode).err)).Style(s.Grow(1), s.FontSize(fontSmall))
				ui.Button(w.t("ai.failure_details")).OnClick(func() { w.showGitRecord(latest, mode) })
			})
		}
	}
}

func (w *window) analysisReady() bool {
	return !w.loadingSig.Peek() && w.loadErrSig.Peek() == nil && len(w.filesSig.Peek()) > 0
}

func (w *window) runningForMode(src source, mode int) *aiSessionRuntime {
	for _, rt := range w.aiSessions {
		if rt.session.Source() == normalizeSource(src) && rt.job(mode).running && (len(rt.session.Fingerprints) == 0 || w.recordMatchesInput(rt)) {
			return rt
		}
	}
	return nil
}

func (w *window) prepareRecord(rt *aiSessionRuntime, mode int) *aiSessionRuntime {
	w.saveReadingPosition()
	selected := w.preferredRecord(rt.session.Source(), mode)
	if rt.hasMode(0) || rt.hasMode(1) {
		rt = w.createAISession(rt.session.Source())
	}
	if selected != nil && selected.succeeded(mode) {
		w.activeAISessionID.Set(selected.session.ID)
	} else {
		w.showGitRecord(rt, mode)
	}
	rt.session.StartedAt[mode] = time.Now()
	rt.session.Status[mode] = "running"
	rt.session.ScopeSubject = w.scopeSubject(rt.session.Source())
	rt.session.Fingerprints = analysisFingerprints(w.files)
	return rt
}

func (w *window) deleteModeRecord(rt *aiSessionRuntime, mode int) {
	if rt == nil || rt.anyRunning() {
		return
	}
	src := rt.session.Source()
	if !rt.hasMode(1 - mode) {
		w.deleteAISession(rt.session.ID)
		if w.aiSessions[rt.session.ID] != nil {
			return
		}
	} else {
		before := *rt.session
		reviewJob, tourJob := rt.reviewJob, rt.tourJob
		if mode == aiModeReview {
			rt.session.Review = nil
			rt.reviewJob = aiJobState{}
			rt.session.SelectedFinding = 0
			rt.session.ReviewScrollY = 0
		} else {
			rt.session.Walkthrough = nil
			rt.session.ActiveStep = 0
			rt.session.Reviewed = nil
			rt.tourJob = aiJobState{}
		}
		rt.session.Status[mode] = ""
		rt.session.LastViewed[mode] = time.Time{}
		if !w.saveAISession(rt) {
			*rt.session = before
			rt.reviewJob, rt.tourJob = reviewJob, tourJob
			return
		}
	}
	ids := w.selectedRecords[src]
	if ids[mode] == rt.session.ID {
		ids[mode] = ""
		w.selectedRecords[src] = ids
	}
	if w.source == src && w.gitAnalysisPane.Peek() == mode+1 {
		next := w.preferredRecord(src, mode)
		if next == nil {
			next = w.createAISession(src)
		}
		w.showGitRecord(next, mode)
	}
	w.refreshRecordAnnotations()
}

func (w *window) saveReadingPosition() {
	rt := w.activeAISession()
	if rt == nil {
		return
	}
	if w.gitAnalysisPane.Peek() == 1 && rt.session.Review != nil && w.aiReviewScroll != nil {
		rt.session.ReviewScrollY = w.aiReviewScroll.Y()
		w.saveAISession(rt)
	}
}

func (w *window) showGitRecord(rt *aiSessionRuntime, mode int) {
	w.tourReturnID = ""
	w.pendingReveal.Set(nil)
	w.saveReadingPosition()
	if w.selectedRecords == nil {
		w.selectedRecords = map[source][2]string{}
	}
	ids := w.selectedRecords[rt.session.Source()]
	ids[mode] = rt.session.ID
	w.selectedRecords[rt.session.Source()] = ids
	w.activeAISessionID.Set(rt.session.ID)
	w.aiViewMode.Set(mode)
	w.gitAnalysisPane.Set(mode + 1)
	if mode == aiModeReview {
		if w.aiReviewScroll != nil {
			w.aiReviewScroll.ScrollTo(0, rt.session.ReviewScrollY)
		}
	}
	rt.session.LastViewed[mode] = time.Now()
	if rt.hasMode(mode) {
		w.saveAISession(rt)
	}
	w.refreshRecordAnnotations()
}

func (w *window) refreshRecordAnnotations() {
	w.rebuildAINotes()
	w.regroup()
	for _, f := range w.files {
		if f.diffState != nil {
			w.populateAnnotations(f, f.diffState)
			f.diffState.Refresh()
		}
	}
	w.bumpAITick()
}

func (w *window) openHistoryRecord(rt *aiSessionRuntime, mode int) {
	src := rt.session.Source()
	open := func() { w.openSourceInWorkspace(src); w.showGitRecord(rt, mode) }
	if src != w.source && w.hasDirtyFiles() {
		w.unsavedAction = func() { w.applySource(src); open() }
		w.unsavedDialog.Set(true)
		return
	}
	open()
}

func (w *window) recordTimeLabel(sess *AISession) string {
	if sess.GeneratedAt.IsZero() {
		for _, started := range sess.StartedAt {
			if !started.IsZero() {
				return started.Format("2006-01-02 15:04:05")
			}
		}
		return w.tPeek("ai.unknown_time")
	}
	return sess.GeneratedAt.Format("2006-01-02 15:04:05")
}

// 显示与跳转共用同一组已核实文件。一次核对只读取一次工作区 HEAD。
func (w *window) recordFiles(rt *aiSessionRuntime) map[string]*fileState {
	if rt == nil || rt.session.Source() != w.source || w.loadingSig.Peek() || w.loadErrSig.Peek() != nil || !w.sessionFreshForWorktree(rt) {
		return nil
	}
	immutable := w.source.kind == sourceCommit || w.source.kind == sourceCommits
	if immutable {
		for _, hash := range strings.Split(w.source.ref, ",") {
			if len(hash) != 40 {
				immutable = false
				break
			}
		}
	}
	files := make(map[string]*fileState)
	seen := make(map[string]bool)
	for _, f := range w.files {
		if f.Directory {
			continue
		}
		// 批注只提供路径和侧别，无法区分同一路径的两份补丁。
		if seen[f.Path] {
			delete(files, f.Path)
			continue
		}
		seen[f.Path] = true
		if !w.hasContent(f) {
			continue
		}
		fp := rt.session.Fingerprints[f.Path]
		if (fp != "" && fp == f.Fingerprint) || (fp == "" && immutable) {
			files[f.Path] = f
		}
	}
	return files
}

func (w *window) recordSummary(rt *aiSessionRuntime, mode int) string {
	if mode == aiModeWalkthrough && rt.session.Walkthrough != nil {
		return rt.session.Walkthrough.Title
	}
	if mode == aiModeReview && rt.session.Review != nil {
		return firstNoteLine(rt.session.Review.OverallSummary)
	}
	return rt.job(mode).err
}

func (w *window) recordLabel(rt *aiSessionRuntime, mode int) string {
	return fmt.Sprintf("%s · %s", w.recordTimeLabel(rt.session), w.recordStatus(rt, mode))
}
