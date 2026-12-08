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

// AISession represents a unified AI analysis session for a repository scope.
// A single session can hold both an AI Review (Analysis) and an AI Walkthrough,
// and multiple sessions can exist for the same scope without overwriting each other.
type AISession struct {
	ID           string             `json:"id"`
	RepoRoot     string             `json:"repoRoot"`
	SourceKind   sourceKind         `json:"sourceKind"`
	SourceRef    string             `json:"sourceRef"`
	ScopeLabel   string             `json:"scopeLabel,omitempty"`
	HeadHash     string             `json:"headHash,omitempty"`
	Title        string             `json:"title,omitempty"`
	CreatedAt    time.Time          `json:"createdAt"`
	UpdatedAt    time.Time          `json:"updatedAt"`
	Fingerprints map[string]string  `json:"fingerprints,omitempty"`
	Review       *agent.Analysis    `json:"review,omitempty"`
	Walkthrough  *agent.Walkthrough `json:"walkthrough,omitempty"`
	ActiveStep   int                `json:"activeStep,omitempty"`
	Reviewed     map[string]bool    `json:"reviewed,omitempty"`
	ShowOverview bool               `json:"showOverview,omitempty"`
	SkippedCount int                `json:"skippedCount,omitempty"`
	RulesPath    string             `json:"rulesPath,omitempty"`
}

func (s *AISession) Source() source {
	if s == nil {
		return source{}
	}
	return source{kind: s.SourceKind, ref: s.SourceRef}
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
	findingFilter int // 0=all, 1=critical only, 2=notes/suggestions only
	reviewFolded  bool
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
		src.ref = strings.Join(parts, ",")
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
			if sess.Reviewed == nil {
				sess.Reviewed = map[string]bool{}
			}
			if sess.ScopeLabel == "" {
				sess.ScopeLabel = w.sourceScopeLabel(sess.Source())
			}
			w.aiSessions[sess.ID] = &aiSessionRuntime{
				session:  &sess,
				filePath: fp,
			}
			migratedLegacyKeys[analysisKey(root, sess.Source())] = true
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

func (w *window) saveAISession(rt *aiSessionRuntime) {
	if rt == nil || rt.session == nil || w.repo == nil {
		return
	}
	sess := rt.session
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
	if err := os.MkdirAll(filepath.Dir(rt.filePath), 0o755); err != nil {
		return
	}
	if data, err := json.MarshalIndent(sess, "", "  "); err == nil {
		dir := filepath.Dir(rt.filePath)
		if tmp, err := os.CreateTemp(dir, ".session-*.tmp"); err == nil {
			tmpPath := tmp.Name()
			if _, wErr := tmp.Write(data); wErr == nil {
				if cErr := tmp.Close(); cErr == nil {
					if rErr := os.Rename(tmpPath, rt.filePath); rErr != nil {
						_ = os.Remove(tmpPath)
					}
				} else {
					_ = os.Remove(tmpPath)
				}
			} else {
				_ = tmp.Close()
				_ = os.Remove(tmpPath)
			}
		}
	}
	w.bumpAITick()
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
		ri, rj := out[i].anyRunning(), out[j].anyRunning()
		if ri != rj {
			return ri
		}
		ti, tj := out[i].session.UpdatedAt, out[j].session.UpdatedAt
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
	w.ensureAISessionsLoaded()
	src = normalizeSource(src)
	var best *aiSessionRuntime
	for _, rt := range w.aiSessions {
		if rt == nil || rt.session == nil || rt.session.Review == nil {
			continue
		}
		if normalizeSource(rt.session.Source()) != src {
			continue
		}
		if src.kind == sourceWorkingTree && !w.sessionFreshForWorktree(rt) {
			continue
		}
		if best == nil || rt.session.UpdatedAt.After(best.session.UpdatedAt) {
			best = rt
		}
	}
	return best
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

func (w *window) findLatestSessionForSource(src source, requireFreshWorktree bool) *aiSessionRuntime {
	w.ensureAISessionsLoaded()
	src = normalizeSource(src)
	var best *aiSessionRuntime
	for _, rt := range w.aiSessions {
		if rt == nil || rt.session == nil {
			continue
		}
		if normalizeSource(rt.session.Source()) != src {
			continue
		}
		if requireFreshWorktree && src.kind == sourceWorkingTree && !w.sessionFreshForWorktree(rt) {
			continue
		}
		if best == nil || rt.session.UpdatedAt.After(best.session.UpdatedAt) {
			best = rt
		}
	}
	return best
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
	w.aiViewMode.Set(mode)
	w.selectAISession(id)
}

func (w *window) selectAISession(id string) {
	w.ensureAISessionsLoaded()
	rt := w.aiSessions[id]
	if rt == nil || rt.session == nil {
		return
	}
	prevID := w.activeAISessionID.Peek()
	w.commitOpen.Set(false)
	w.tab.Set(3)
	w.sidebarShown.Set(true)
	w.activeAISessionID.Set(id)
	if id != prevID {
		if w.aiFindingSelSig != nil {
			w.aiFindingSelSig.Set(0)
		}
		if w.aiReviewScroll != nil {
			w.aiReviewScroll.ScrollTo(0, 0)
		}
	}

	curMode := w.aiViewMode.Peek()
	if curMode == aiModeReview && rt.session.Review == nil && !rt.reviewJob.running && (rt.session.Walkthrough != nil || rt.tourJob.running) {
		w.aiViewMode.Set(aiModeWalkthrough)
	} else if curMode == aiModeWalkthrough && rt.session.Walkthrough == nil && !rt.tourJob.running && (rt.session.Review != nil || rt.reviewJob.running) {
		w.aiViewMode.Set(aiModeReview)
	}

	target := rt.session.Source()
	if w.source != target {
		w.pendingAISessionID = id
		w.pendingAIMode = w.aiViewMode.Peek()
		w.pendingAIRun = false
		w.setSource(target)
	} else {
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

func (w *window) deleteAISession(id string) {
	w.ensureAISessionsLoaded()
	rt := w.aiSessions[id]
	if rt == nil {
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
	if rt.filePath != "" {
		_ = os.Remove(rt.filePath)
	}
	for _, lf := range rt.legacyFiles {
		_ = os.Remove(lf)
	}
	var deletedSrc source
	if rt.session != nil {
		deletedSrc = rt.session.Source()
	}
	delete(w.aiSessions, id)

	if w.activeAISessionID != nil && w.activeAISessionID.Peek() == id {
		nextID := ""
		if list := w.listAISessions(); len(list) > 0 {
			nextID = list[0].session.ID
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

func (w *window) clearAllAISessions() {
	for _, rt := range w.listAISessions() {
		w.deleteAISession(rt.session.ID)
	}
}

func (w *window) openAIForSource(src source, mode int, autoRun bool) {
	if src.kind == sourcePlan {
		return
	}
	w.ensureAISessionsLoaded()
	src = normalizeSource(src)
	if curTab := w.tab.Peek(); curTab != 3 {
		w.lastNonAITab = curTab
	}
	w.commitOpen.Set(false)
	w.tab.Set(3)
	w.sidebarShown.Set(true)
	w.aiViewMode.Set(mode)

	rt := w.findLatestSessionForSource(src, true)
	if rt == nil {
		rt = w.createAISession(src)
	} else {
		w.activeAISessionID.Set(rt.session.ID)
	}

	if w.source != src || (w.loadingSig != nil && w.loadingSig.Peek()) {
		w.pendingAISessionID = rt.session.ID
		w.pendingAIMode = mode
		w.pendingAIRun = autoRun
		if w.source != src {
			w.setSource(src)
		}
		w.bumpAITick()
		return
	}

	if autoRun {
		if mode == aiModeReview && rt.session.Review == nil && !rt.reviewJob.running {
			w.runSessionReview(rt)
		} else if mode == aiModeWalkthrough && rt.session.Walkthrough == nil && !rt.tourJob.running {
			w.runSessionWalkthrough(rt)
		}
	}
	w.bumpAITick()
}

func (w *window) newAISessionForSource(src source, mode int, autoRun bool) {
	if src.kind == sourcePlan {
		return
	}
	w.ensureAISessionsLoaded()
	src = normalizeSource(src)
	if curTab := w.tab.Peek(); curTab != 3 {
		w.lastNonAITab = curTab
	}
	w.commitOpen.Set(false)
	w.tab.Set(3)
	w.sidebarShown.Set(true)
	w.aiViewMode.Set(mode)

	rt := w.createAISession(src)
	if w.source != src || (w.loadingSig != nil && w.loadingSig.Peek()) {
		w.pendingAISessionID = rt.session.ID
		w.pendingAIMode = mode
		w.pendingAIRun = autoRun
		if w.source != src {
			w.setSource(src)
		}
		w.bumpAITick()
		return
	}
	if autoRun {
		if mode == aiModeReview {
			w.runSessionReview(rt)
		} else {
			w.runSessionWalkthrough(rt)
		}
	}
	w.bumpAITick()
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
		seen := map[string]bool{}
		for _, f := range w.files {
			if f.Directory {
				continue
			}
			seen[f.Path] = true
			if fp, ok := sess.Fingerprints[f.Path]; !ok || fp != f.Fingerprint {
				changedFiles++
			}
		}
		for p := range sess.Fingerprints {
			if !seen[p] {
				changedFiles++
			}
		}
	}
	return headChanged, changedFiles
}

func (w *window) cancelAllAIJobs() {
	for _, rt := range w.aiSessions {
		if rt == nil {
			continue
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
