package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/agent"
)

const (
	aiModeReview      = 0
	aiModeWalkthrough = 1
)

// AISession 保存一次生成及其阅读状态。新任务只生成一种结果；旧记录可同时包含审查和导览。
type AISession struct {
	Status          [2]string          `json:"status,omitempty"`
	StartedAt       [2]time.Time       `json:"startedAt,omitempty"`
	ScopeSubject    string             `json:"scopeSubject,omitempty"`
	ID              string             `json:"id"`
	RepoRoot        string             `json:"repoRoot"`
	SourceKind      sourceKind         `json:"sourceKind"`
	SourceRef       string             `json:"sourceRef"`
	LastViewed      [2]time.Time       `json:"lastViewed,omitempty"`
	ReviewError     string             `json:"reviewError,omitempty"`
	TourError       string             `json:"tourError,omitempty"`
	GeneratedAt     time.Time          `json:"generatedAt,omitempty"`
	ScopeLabel      string             `json:"scopeLabel,omitempty"`
	HeadHash        string             `json:"headHash,omitempty"`
	Title           string             `json:"title,omitempty"`
	CreatedAt       time.Time          `json:"createdAt"`
	UpdatedAt       time.Time          `json:"updatedAt"`
	Fingerprints    map[string]string  `json:"fingerprints,omitempty"`
	Review          *agent.Analysis    `json:"review,omitempty"`
	Walkthrough     *agent.Walkthrough `json:"walkthrough,omitempty"`
	SelectedFinding int                `json:"selectedFinding,omitempty"`
	ReviewScrollY   float32            `json:"reviewScrollY,omitempty"`
	ActiveStep      int                `json:"activeStep,omitempty"`
	Reviewed        map[string]bool    `json:"reviewed,omitempty"`
	AgentSessionID  string             `json:"agentSessionId,omitempty"`
	ShowOverview    bool               `json:"showOverview,omitempty"`
	SkippedCount    int                `json:"skippedCount,omitempty"`
	RulesPath       string             `json:"rulesPath,omitempty"`
}

func (s *AISession) Source() source {
	if s == nil {
		return source{}
	}
	return normalizeSource(source{kind: s.SourceKind, ref: s.SourceRef})
}

type aiJobState struct {
	running  bool
	progress string
	steps    []string
	started  time.Time
	err      string
	cancel   context.CancelFunc
	agent    string
	model    string
}

type aiSessionRuntime struct {
	session       *AISession
	filePath      string
	legacyFiles   []string
	reviewJob     aiJobState
	tourJob       aiJobState
	fixJob        aiJobState
	fixTarget     string
	fixResult     *agent.FixResult
	saveErr       string
	findingFilter int // 0=all, 1=critical only, 2=notes/suggestions only
	allNotes      bool
}

func (rt *aiSessionRuntime) anyRunning() bool {
	return rt != nil && (rt.reviewJob.running || rt.tourJob.running || rt.fixJob.running)
}

func (rt *aiSessionRuntime) hasArtifacts() bool {
	if rt == nil || rt.session == nil {
		return false
	}
	return rt.session.Review != nil || (rt.session.Walkthrough != nil && len(rt.session.Walkthrough.Steps) > 0)
}

func (w *window) sourceScopeLabel(src source) string {
	switch src.kind {
	case sourceWorkingTree:
		return w.tPeek("wt.scope_worktree")
	case sourceCommit:
		return w.tfPeek("wt.scope_commit_single", shortHash(src.ref))
	case sourceCommits:
		return w.tfPeek("wt.scope_commits_multi", len(strings.Split(src.ref, ",")))
	case sourceBranch:
		return "vs " + src.ref
	case sourceRange:
		return src.ref
	case sourcePull:
		_, n := src.pull()
		return fmt.Sprintf("PR #%d", n)
	case sourceMergeRequest:
		_, n := src.mergeRequest()
		return fmt.Sprintf("MR !%d", n)
	case sourceStash:
		return src.ref
	case sourcePlan:
		return filepath.Base(src.ref)
	default:
		return ""
	}
}

func (w *window) tfPeek(key string, args ...any) string {
	return fmt.Sprintf(w.tPeek(key), args...)
}

func (w *window) workspaceTabForSource(src source) int {
	switch src.kind {
	case sourceCommit, sourceCommits, sourceBranch, sourceRange, sourceStash:
		return 1
	case sourcePull, sourceMergeRequest:
		return 2
	default:
		return 0
	}
}

func aiSessionsDir() string {
	return filepath.Join(configDir(), "ai_sessions")
}

func newSessionID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%d-%s", time.Now().UnixNano(), hex.EncodeToString(b[:]))
}

func normalizeSource(src source) source {
	if src.kind == sourceCommits && src.ref != "" {
		parts := strings.Split(src.ref, ",")
		slices.Sort(parts)
		parts = slices.Compact(parts)
		src.ref = strings.Join(parts, ",")
		if len(parts) == 1 {
			src.kind = sourceCommit
		}
	}
	return src
}

func (w *window) ensureAISessionsLoaded() {
	if w.aiSessions == nil {
		w.aiSessions = map[string]*aiSessionRuntime{}
	}
	if w.aiSessionsLoaded || w.repo == nil {
		return
	}
	w.aiSessionsLoaded = true
	root := w.repo.Root

	// Track which legacy keys have already been migrated into ai_sessions.
	migratedLegacyKeys := map[string]bool{}

	if entries, err := os.ReadDir(aiSessionsDir()); err == nil {
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
				continue
			}
			fp := filepath.Join(aiSessionsDir(), ent.Name())
			data, err := os.ReadFile(fp)
			if err != nil {
				continue
			}
			var sess AISession
			if json.Unmarshal(data, &sess) != nil || sess.ID == "" || sess.RepoRoot != root {
				continue
			}
			for mode := 0; mode < 2; mode++ {
				if sess.Status[mode] == "running" {
					sess.Status[mode] = "interrupted"
					if mode == aiModeReview {
						sess.ReviewError = w.tPeek("ai.interrupted")
					} else {
						sess.TourError = w.tPeek("ai.interrupted")
					}
				}
			}
			if sess.Reviewed == nil {
				sess.Reviewed = map[string]bool{}
			}
			if sess.ScopeLabel == "" {
				sess.ScopeLabel = w.sourceScopeLabel(sess.Source())
			}
			w.aiSessions[sess.ID] = &aiSessionRuntime{
				session:   &sess,
				reviewJob: aiJobState{err: sess.ReviewError}, tourJob: aiJobState{err: sess.TourError},
				filePath: fp,
			}
			key := analysisKey(root, sess.Source())
			if sess.ID == "legacy-"+key[:min(12, len(key))] {
				migratedLegacyKeys[key] = true
			}
		}
	}

	// Backward-compatible import from legacy ~/.godiff/analyses and ~/.godiff/walkthroughs.
	type legacyPair struct {
		key      string
		src      source
		analysis *savedAnalysis
		wt       *savedWalkthrough
		files    []string
	}
	legacyByKey := map[string]*legacyPair{}
	getPair := func(src source) *legacyPair {
		src = normalizeSource(src)
		k := analysisKey(root, src)
		p := legacyByKey[k]
		if p == nil {
			p = &legacyPair{key: k, src: src}
			legacyByKey[k] = p
		}
		return p
	}

	if entries, err := os.ReadDir(filepath.Join(configDir(), "analyses")); err == nil {
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
				continue
			}
			fp := filepath.Join(configDir(), "analyses", ent.Name())
			data, err := os.ReadFile(fp)
			if err != nil {
				continue
			}
			var sa savedAnalysis
			if json.Unmarshal(data, &sa) != nil || sa.Analysis == nil || sa.RepoRoot != root {
				continue
			}
			if sa.SavedAt.IsZero() {
				if info, sErr := ent.Info(); sErr == nil {
					sa.SavedAt = info.ModTime()
				}
			}
			src := source{kind: sa.SourceKind, ref: sa.SourceRef}
			p := getPair(src)
			p.analysis = &sa
			p.files = append(p.files, fp)
		}
	}

	if entries, err := os.ReadDir(filepath.Join(configDir(), "walkthroughs")); err == nil {
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
				continue
			}
			fp := filepath.Join(configDir(), "walkthroughs", ent.Name())
			data, err := os.ReadFile(fp)
			if err != nil {
				continue
			}
			var sw savedWalkthrough
			if json.Unmarshal(data, &sw) != nil || sw.Walkthrough == nil || len(sw.Walkthrough.Steps) == 0 || sw.RepoRoot != root {
				continue
			}
			if sw.SavedAt.IsZero() {
				if info, sErr := ent.Info(); sErr == nil {
					sw.SavedAt = info.ModTime()
				}
			}
			src := source{kind: sw.SourceKind, ref: sw.SourceRef}
			p := getPair(src)
			p.wt = &sw
			p.files = append(p.files, fp)
		}
	}

	for k, pair := range legacyByKey {
		if migratedLegacyKeys[k] {
			for _, rt := range w.aiSessions {
				if rt.session.ID == "legacy-"+k[:min(12, len(k))] {
					rt.legacyFiles = append(rt.legacyFiles, pair.files...)
				}
			}
			continue
		}
		id := "legacy-" + k[:min(12, len(k))]
		if _, exists := w.aiSessions[id]; exists {
			continue
		}
		sess := &AISession{
			ID:         id,
			RepoRoot:   root,
			SourceKind: pair.src.kind,
			SourceRef:  pair.src.ref,
			ScopeLabel: w.sourceScopeLabel(pair.src),
			Reviewed:   map[string]bool{},
		}
		if pair.analysis != nil {
			sess.Review = pair.analysis.Analysis
			sess.Fingerprints = pair.analysis.Fingerprints
			if pair.analysis.ScopeLabel != "" {
				sess.ScopeLabel = pair.analysis.ScopeLabel
			}
			if pair.analysis.Title != "" {
				sess.Title = pair.analysis.Title
			}
			sess.CreatedAt = pair.analysis.SavedAt
			sess.UpdatedAt = pair.analysis.SavedAt
		}
		if pair.wt != nil {
			sess.Walkthrough = pair.wt.Walkthrough
			if len(pair.wt.Fingerprints) > 0 {
				sess.Fingerprints = pair.wt.Fingerprints
			}
			if pair.wt.HeadHash != "" {
				sess.HeadHash = pair.wt.HeadHash
			}
			if pair.wt.ScopeLabel != "" {
				sess.ScopeLabel = pair.wt.ScopeLabel
			}
			if pair.wt.Title != "" {
				sess.Title = pair.wt.Title
			}
			if sess.CreatedAt.IsZero() || (!pair.wt.SavedAt.IsZero() && pair.wt.SavedAt.Before(sess.CreatedAt)) {
				sess.CreatedAt = pair.wt.SavedAt
			}
			if pair.wt.SavedAt.After(sess.UpdatedAt) {
				sess.UpdatedAt = pair.wt.SavedAt
			}
		}
		if sess.Title == "" {
			sess.Title = deriveSessionTitle(sess)
		}
		w.aiSessions[id] = &aiSessionRuntime{
			session:     sess,
			filePath:    filepath.Join(aiSessionsDir(), id+".json"),
			legacyFiles: pair.files,
		}
	}
}

func deriveSessionTitle(sess *AISession) string {
	if sess == nil {
		return ""
	}
	if sess.Walkthrough != nil && strings.TrimSpace(sess.Walkthrough.Title) != "" {
		return strings.TrimSpace(sess.Walkthrough.Title)
	}
	if sess.Review != nil {
		if t := firstNoteLine(sess.Review.OverallSummary); t != "" {
			return t
		}
	}
	return sess.ScopeLabel
}

func (w *window) saveAISession(rt *aiSessionRuntime) bool {
	if rt == nil || rt.session == nil || w.repo == nil {
		return false
	}
	sess := rt.session
	sess.ReviewError = rt.reviewJob.err
	sess.TourError = rt.tourJob.err
	if sess.ID == "" {
		sess.ID = newSessionID()
	}
	if sess.RepoRoot == "" {
		sess.RepoRoot = w.repo.Root
	}
	if sess.ScopeLabel == "" {
		sess.ScopeLabel = w.sourceScopeLabel(sess.Source())
	}
	now := time.Now()
	if sess.CreatedAt.IsZero() {
		sess.CreatedAt = now
	}
	sess.UpdatedAt = now
	sess.Title = deriveSessionTitle(sess)
	if rt.filePath == "" {
		rt.filePath = filepath.Join(aiSessionsDir(), sess.ID+".json")
	}
	err := writeAnalysisRecord(rt.filePath, sess)
	if err != nil {
		rt.saveErr = w.tfPeek("ai.save_failed", err)
		w.toast(rt.saveErr)
		w.bumpAITick()
		return false
	}
	rt.saveErr = ""
	w.bumpAITick()
	return true
}

func writeAnalysisRecord(path string, sess *AISession) error {
	data, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".session-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (w *window) bumpAITick() {
	if w.aiTick != nil {
		w.aiTick.Update(func(n int) int { return n + 1 })
	}
	if w.analysisTick != nil {
		w.analysisTick.Update(func(n int) int { return n + 1 })
	}
}

func (w *window) listAISessions() []*aiSessionRuntime {
	w.ensureAISessionsLoaded()
	out := make([]*aiSessionRuntime, 0, len(w.aiSessions))
	for _, rt := range w.aiSessions {
		if rt == nil || rt.session == nil {
			continue
		}
		if !rt.hasArtifacts() && !rt.anyRunning() && rt.reviewJob.err == "" && rt.tourJob.err == "" {
			if w.activeAISessionID == nil || rt.session.ID != w.activeAISessionID.Peek() {
				continue
			}
		}
		out = append(out, rt)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ti, tj := out[i].session.versionTime(), out[j].session.versionTime()
		if ti.IsZero() {
			ti = out[i].reviewJob.started
			if out[i].tourJob.started.After(ti) {
				ti = out[i].tourJob.started
			}
		}
		if tj.IsZero() {
			tj = out[j].reviewJob.started
			if out[j].tourJob.started.After(tj) {
				tj = out[j].tourJob.started
			}
		}
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return out[i].session.ID > out[j].session.ID
	})
	return out
}

func (w *window) runningAIJobCount() int {
	n := 0
	for _, rt := range w.aiSessions {
		if rt == nil {
			continue
		}
		if rt.reviewJob.running {
			n++
		}
		if rt.tourJob.running {
			n++
		}
		if rt.fixJob.running {
			n++
		}
	}
	return n
}

func (w *window) anyFixRunning() bool {
	return w.activeRunningFix() != nil
}

func (w *window) activeRunningFix() *aiSessionRuntime {
	for _, rt := range w.aiSessions {
		if rt != nil && rt.fixJob.running {
			return rt
		}
	}
	return nil
}

func (w *window) activeAISession() *aiSessionRuntime {
	w.ensureAISessionsLoaded()
	if w.activeAISessionID == nil {
		return nil
	}
	id := w.activeAISessionID.Peek()
	if id == "" {
		return nil
	}
	return w.aiSessions[id]
}

func (w *window) sessionFreshForWorktree(rt *aiSessionRuntime) bool {
	if rt == nil || rt.session == nil {
		return false
	}
	if rt.session.SourceKind != sourceWorkingTree {
		return true
	}
	if len(w.files) == 0 {
		return false
	}
	if w.repo != nil && rt.session.HeadHash != "" {
		if cur := w.repo.HeadHash(); cur != "" && cur != rt.session.HeadHash {
			return false
		}
	}
	return true
}

func (w *window) fileChangedSinceReview(path string) bool {
	rt := w.activeReviewForSource(w.source)
	if rt == nil || rt.session == nil || len(rt.session.Fingerprints) == 0 {
		return false
	}
	fp, ok := rt.session.Fingerprints[path]
	if !ok {
		return true
	}
	for _, f := range w.files {
		if !f.Directory && f.Path == path {
			return f.Fingerprint != fp
		}
	}
	return true
}

func (w *window) activeReviewForSource(src source) *aiSessionRuntime {
	rt := w.preferredRecord(src, aiModeReview)
	if rt != nil && rt.session.Review != nil && w.sessionFreshForWorktree(rt) {
		return rt
	}
	return nil
}

func (w *window) activeRunningReviewForSource(src source) *aiSessionRuntime {
	w.ensureAISessionsLoaded()
	src = normalizeSource(src)
	for _, rt := range w.aiSessions {
		if rt != nil && rt.session != nil && rt.reviewJob.running && normalizeSource(rt.session.Source()) == src {
			return rt
		}
	}
	return nil
}

func (w *window) createAISession(src source) *aiSessionRuntime {
	w.ensureAISessionsLoaded()
	src = normalizeSource(src)
	id := newSessionID()
	root := ""
	head := ""
	if w.repo != nil {
		root = w.repo.Root
		head = w.repo.HeadHash()
	}
	now := time.Now()
	sess := &AISession{
		ID:         id,
		RepoRoot:   root,
		SourceKind: src.kind,
		SourceRef:  src.ref,
		ScopeLabel: w.sourceScopeLabel(src),
		HeadHash:   head,
		Title:      w.sourceScopeLabel(src),
		CreatedAt:  now,
		UpdatedAt:  now,
		Reviewed:   map[string]bool{},
	}
	rt := &aiSessionRuntime{
		session:  sess,
		filePath: filepath.Join(aiSessionsDir(), id+".json"),
	}
	w.aiSessions[id] = rt
	w.activeAISessionID.Set(id)
	w.bumpAITick()
	return rt
}

func (w *window) selectAISessionInMode(id string, mode int) {
	w.ensureAISessionsLoaded()
	if rt := w.aiSessions[id]; rt != nil {
		w.openHistoryRecord(rt, mode)
	}
}

func (w *window) selectAISession(id string) {
	w.ensureAISessionsLoaded()
	if rt := w.aiSessions[id]; rt != nil {
		mode := w.aiViewMode.Peek()
		if !rt.hasMode(mode) && rt.hasMode(1-mode) {
			mode = 1 - mode
		}
		w.openHistoryRecord(rt, mode)
	}
}

func (w *window) deleteAISession(id string) {
	w.ensureAISessionsLoaded()
	rt := w.aiSessions[id]
	if rt == nil || rt.anyRunning() {
		return
	}
	if rt.reviewJob.cancel != nil {
		rt.reviewJob.cancel()
		rt.reviewJob.cancel = nil
	}
	if rt.tourJob.cancel != nil {
		rt.tourJob.cancel()
		rt.tourJob.cancel = nil
	}
	rt.reviewJob.running = false
	rt.tourJob.running = false
	for _, lf := range rt.legacyFiles {
		if err := os.Remove(lf); err != nil && !os.IsNotExist(err) {
			w.toast(w.tfPeek("ai.delete_failed", err))
			return
		}
	}
	if rt.filePath != "" {
		if err := os.Remove(rt.filePath); err != nil && !os.IsNotExist(err) {
			w.toast(w.tfPeek("ai.delete_failed", err))
			return
		}
	}

	var deletedSrc source
	if rt.session != nil {
		deletedSrc = rt.session.Source()
	}
	delete(w.aiSessions, id)

	if w.activeAISessionID != nil && w.activeAISessionID.Peek() == id {
		nextID := ""
		for _, candidate := range w.listAISessions() {
			if candidate.session.Source() == deletedSrc && candidate.hasMode(w.aiViewMode.Peek()) {
				nextID = candidate.session.ID
				break
			}
		}
		w.activeAISessionID.Set(nextID)
	}
	if w.source == deletedSrc {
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
	w.bumpAITick()
}

// 确认框的数量按审查和导览分别统计，执行时只处理当时列入的会话。
func (w *window) clearableAISessions() (ids []string, count int) {
	for _, rt := range w.listAISessions() {
		if rt.anyRunning() {
			continue
		}
		before := count
		for mode := range 2 {
			if rt.hasMode(mode) {
				count++
			}
		}
		if count > before {
			ids = append(ids, rt.session.ID)
		}
	}
	return ids, count
}

func (w *window) clearAISessions(ids []string) {
	for _, id := range ids {
		w.deleteAISession(id)
	}
}

func (w *window) openAIForSource(src source, mode int, autoRun bool) {
	if src.kind == sourcePlan {
		return
	}
	src = normalizeSource(src)
	open := func() {
		w.openSourceInWorkspace(src)
		rt := w.preferredRecord(src, mode)
		if rt == nil {
			rt = w.createAISession(src)
		}
		w.showGitRecord(rt, mode)
		if autoRun {
			if w.loadingSig.Peek() {
				w.pendingAISessionID = rt.session.ID
				w.pendingAIMode = mode
				w.pendingAIRun = true
			} else if !rt.succeeded(mode) {
				w.startRecord(rt, mode)
			}
		}
	}
	if src != w.source && w.hasDirtyFiles() {
		w.unsavedAction = func() { w.applySource(src); open() }
		w.unsavedDialog.Set(true)
		return
	}
	open()
}

func (w *window) newAISessionForSource(src source, mode int, autoRun bool) {
	if src.kind == sourcePlan {
		return
	}
	if normalizeSource(src) != w.source {
		w.openAIForSource(src, mode, autoRun)
		return
	}
	rt := w.preferredRecord(src, mode)
	if rt == nil {
		rt = w.createAISession(src)
	}
	if autoRun {
		w.startRecord(rt, mode)
	} else {
		w.showGitRecord(rt, mode)
	}
}

func (w *window) startRecord(rt *aiSessionRuntime, mode int) {
	if mode == aiModeReview {
		w.runSessionReview(rt)
	} else {
		w.runSessionWalkthrough(rt)
	}
}

func (w *window) sessionStaleStatus(rt *aiSessionRuntime) (headChanged bool, changedFiles int) {
	if rt == nil || rt.session == nil {
		return false, 0
	}
	sess := rt.session
	if sess.SourceKind == sourceWorkingTree && w.repo != nil && sess.HeadHash != "" {
		if cur := w.repo.HeadHash(); cur != "" && cur != sess.HeadHash {
			headChanged = true
		}
	}
	if len(sess.Fingerprints) > 0 && w.source == sess.Source() {
		current := analysisFingerprints(w.files)
		for path, fp := range sess.Fingerprints {
			if value, ok := current[path]; !ok || value != fp {
				changedFiles++
			}
		}
		for path := range current {
			if _, ok := sess.Fingerprints[path]; !ok {
				changedFiles++
			}
		}
	}
	return headChanged, changedFiles
}

// 关闭时只合并本窗口实际产生的变化。其他窗口可能已更新或删除同一份历史。
func (w *window) saveClosingRecord(rt *aiSessionRuntime, scrollChanged, cancelReview, cancelTour bool) {
	data, err := os.ReadFile(rt.filePath)
	if os.IsNotExist(err) {
		return
	}
	var saved AISession
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err == nil {
		changed := false
		if scrollChanged && saved.UpdatedAt.Equal(rt.session.UpdatedAt) && saved.Review != nil {
			saved.ReviewScrollY = w.aiReviewScroll.Y()
			changed = true
		}
		for mode, cancel := range [2]bool{cancelReview, cancelTour} {
			if cancel && saved.Status[mode] == "running" && saved.StartedAt[mode].Equal(rt.session.StartedAt[mode]) {
				saved.Status[mode] = "cancelled"
				if mode == aiModeReview {
					saved.ReviewError = rt.reviewJob.err
				} else {
					saved.TourError = rt.tourJob.err
				}
				changed = true
			}
		}
		if changed {
			saved.UpdatedAt = time.Now()
			err = writeAnalysisRecord(rt.filePath, &saved)
		}
	}
	if err != nil {
		rt.saveErr = w.tfPeek("ai.save_failed", err)
		w.toast(rt.saveErr)
	}
}

func (w *window) cancelAllAIJobs() {
	var reading *aiSessionRuntime
	if w.tab.Peek() != 3 && w.gitAnalysisPane.Peek() == 1 && w.aiReviewScroll != nil {
		reading = w.aiSessions[w.activeAISessionID.Peek()]
	}
	for _, rt := range w.aiSessions {
		if rt == nil {
			continue
		}
		cancelReview, cancelTour := rt.reviewJob.running, rt.tourJob.running
		for _, job := range []*aiJobState{&rt.fixJob, &rt.reviewJob, &rt.tourJob} {
			if job.cancel != nil {
				job.cancel()
				job.cancel = nil
			}
			job.running = false
		}
		if cancelReview {
			rt.session.Status[aiModeReview] = "cancelled"
			rt.reviewJob.err = w.tPeek("ai.cancelled")
		}
		if cancelTour {
			rt.session.Status[aiModeWalkthrough] = "cancelled"
			rt.tourJob.err = w.tPeek("ai.cancelled")
		}
		scrollChanged := rt == reading && rt.session.Review != nil && w.aiReviewScroll.Y() != rt.session.ReviewScrollY
		if scrollChanged || cancelReview || cancelTour {
			w.saveClosingRecord(rt, scrollChanged, cancelReview, cancelTour)
		}
	}
	if w.askAICancel != nil {
		w.askAICancel()
		w.askAICancel = nil
	}
}

func (w *window) currentTargetSource() source {
	src := w.source
	if src.kind == sourcePlan {
		return w.launchWorkTree()
	}
	return src
}
