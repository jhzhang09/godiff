package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/fileicon"
	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/godiff/internal/github"
	"github.com/egoist/godiff/internal/gitlab"
	"github.com/egoist/godiff/internal/symbols"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
	"github.com/egoist/mygo/ui/editor"
)

// sourceKind is what a window reviews.
type sourceKind uint8

const (
	sourceWorkingTree  sourceKind = iota // uncommitted changes
	sourceCommit                         // a commit, against its first parent
	sourceBranch                         // the work tree since it branched from a branch
	sourceRange                          // a..b or a...b commit range
	sourcePull                           // a pull request on GitHub
	sourceMergeRequest                   // a merge request on GitLab
	sourcePlan                           // a local Markdown plan file
)

type source struct {
	kind sourceKind
	ref  string // commit, branch, a..b range, owner/repo#123, group/repo!123, or plan path
}

const historyPage = 200

type session struct {
	comments []*comment
	viewed   map[string]string
}

type fileState struct {
	*diff.File
	oldLines, newLines []string
	oldText, newText   string
	oldBuf, newBuf     *editor.Buffer
	expandedUnchanged  bool
	loaded             bool
	collapsed          *ui.Signal[bool]
	previewMD          *ui.Signal[bool]
	selectedRange      *ui.Signal[*editor.DiffLineRange]
	dirty              *ui.Memo[bool]
	savedTick          *ui.Signal[int]
	diffState          *editor.DiffState
	cardEl             ui.Element
	oldImage, newImage *ui.Bitmap
	oldSize, newSize   int
	group              int
	kind               *fileicon.Icon
}

func (f *fileState) key() string {
	switch f.Section {
	case diff.SectionStaged:
		return "staged:" + f.Path
	case diff.SectionUnstaged:
		return "unstaged:" + f.Path
	}
	return f.Path
}

type dialogKind uint8

const (
	dialogNone dialogKind = iota
	dialogCommit
	dialogBranch
	dialogRange
	dialogPull
	dialogMerge
	dialogPlan
)

type window struct {
	win      *mygo.Window
	ctx      *ui.Context
	repo     *git.Repo
	launch   source
	source   source
	settings Settings

	// Reactive signals for MyGo 1.0 UI
	sourceSig        *ui.Signal[source]
	branchSig        *ui.Signal[string]
	filesSig         *ui.Signal[[]*fileState]
	loadingSig       *ui.Signal[bool]
	loadStatusSig    *ui.Signal[string]
	loadErrSig       *ui.Signal[error]
	commitSig        *ui.Signal[*git.Commit]
	baseSig          *ui.Signal[string]
	rangeOldSig      *ui.Signal[string]
	rangeNewSig      *ui.Signal[string]
	dirtyWorktreeSig *ui.Signal[bool]
	settingsSig      *ui.Signal[Settings]

	sidebarShown  *ui.Signal[bool]
	sidebarWidth  *ui.Signal[float32]
	tab           *ui.Signal[int] // 0 files, 1 history, 2 PRs/MRs, 3 walkthrough
	filter        *ui.Signal[string]
	historyFilter *ui.Signal[string]
	pullsFilter   *ui.Signal[string]
	treeSel       *ui.Signal[string]
	currentFile   *ui.Signal[int]
	treeTick      *ui.Signal[int]

	commitOpen     *ui.Signal[bool]
	commitBusy     *ui.Signal[bool]
	commitErr      *ui.Signal[string]
	commitDone     *ui.Signal[string]
	commitSubject  *ui.Signal[string]
	commitBody     *ui.Signal[string]
	commitPaths    map[string]bool
	commitTick     *ui.Signal[int]
	committedFiles int

	helpOpen        *ui.Signal[bool]
	dialogOpen      *ui.Signal[bool]
	dialogKindSig   *ui.Signal[dialogKind]
	dialogQuery     *ui.Signal[string]
	dialogErr       *ui.Signal[string]
	discardOpen     *ui.Signal[bool]
	discardComment  *ui.Signal[*comment]
	unsavedAction   func()
	unsavedDialog   *ui.Signal[bool]
	cmdState        *command.State
	finding         *ui.Signal[bool]
	query           *ui.Signal[string]
	matchIdx        *ui.Signal[int]
	copiedAtSig     *ui.Signal[time.Time]
	walkthroughMode *ui.Signal[bool]
	walkthroughTick *ui.Signal[int]
	autoWalkthrough bool
	expandedMD      *ui.Signal[*fileState]
	reviewScroll    *ui.ScrollState
	themeTick       *ui.Signal[int]

	// Definition lookup
	defOpen    *ui.Signal[bool]
	defSymbol  *ui.Signal[string]
	defMatches *ui.Signal[[]symbols.Location]
	defSel     *ui.Signal[int]

	// Plan review
	planPath   *ui.Signal[string]
	planText   *ui.Signal[string]
	planMode   *ui.Signal[int] // 0 preview, 1 source
	planDirty  *ui.Memo[bool]
	planBuf    *editor.Buffer
	planEditor *editor.State

	// Comments, grouping, AI, PR/MR
	commentsSig  *ui.Signal[[]*comment]
	viewedTick   *ui.Signal[int]
	groupPrefSig *ui.Signal[groupMode]
	analysisTick *ui.Signal[int]
	pullTick     *ui.Signal[int]
	submitOpen   *ui.Signal[bool]
	submitEvent  *ui.Signal[int] // 0 comment, 1 approve, 2 request changes
	submitBody   *ui.Signal[string]
	submitBusy   *ui.Signal[bool]
	submitErr    *ui.Signal[string]

	// Non-signal state & caches
	files        []*fileState
	branch       string
	commit       *git.Commit
	base         string
	rangeOld     string
	rangeNew     string
	loading      bool
	loadedOnce   bool
	loadErr      error
	gen          int
	genA         atomic.Int64
	loadStart    time.Time
	loadStatus   string
	viewed       map[string]string
	comments     []*comment
	sessions     map[source]*session
	closedDirs   map[string]bool
	history      []git.Commit
	historyLimit int
	historyMore  bool
	historyTick  *ui.Signal[int]
	historySig   *ui.Signal[[]git.Commit]
	commitTimes  map[string]commitTime
	historyBusy  bool
	reloaded     map[string]bool
	sig          string
	unwatchCfg   func()
	watchStop    chan struct{}

	// Remotes & PR/MR state
	gh           ghRemote
	gl           glRemote
	pulls        []github.Summary
	mrs          []gitlab.Summary
	pullsLoaded  bool
	pullsLoading bool
	pullsErr     error
	pr           *pullState
	prs          map[source]*pullState
	mr           *mrState
	mrsMap       map[source]*mrState

	// Grouping & AI
	groups       []fileGroup
	analyses     map[source]*analysisState
	walkthroughs map[source]*walkthroughState
	notes        []*aiNote
	fileNotes    map[string][]agent.FileNote
	noteSel      int
	reviewEl     ui.Element

	// Test synchronization
	holdMu sync.Mutex
	hold   bool
	held   []func()
}

var (
	windowsMu sync.Mutex
	windows   []*window
)

func newWindow(repo *git.Repo, src source) *window {
	s := cfg.Get()
	width, shown := state.layout()
	if width < sidebarMin || width > sidebarMax {
		width = sidebarDefault
	}
	cmdSt := command.NewState()
	cmdSt.Label = "Commands"
	cmdSt.Placeholder = "Type a command…"

	w := &window{
		repo:             repo,
		launch:           src,
		source:           src,
		settings:         s,
		sourceSig:        ui.NewSignal(src),
		branchSig:        ui.NewSignal(""),
		filesSig:         ui.NewSignalFunc([]*fileState(nil), nil),
		loadingSig:       ui.NewSignal(false),
		loadStatusSig:    ui.NewSignal(""),
		loadErrSig:       ui.NewSignal[error](nil),
		commitSig:        ui.NewSignal[*git.Commit](nil),
		baseSig:          ui.NewSignal(""),
		rangeOldSig:      ui.NewSignal(""),
		rangeNewSig:      ui.NewSignal(""),
		dirtyWorktreeSig: ui.NewSignal(false),
		settingsSig:      ui.NewSignal(s),

		sidebarShown:  ui.NewSignal(shown),
		sidebarWidth:  ui.NewSignal(width),
		tab:           ui.NewSignal(0),
		filter:        ui.NewSignal(""),
		historyFilter: ui.NewSignal(""),
		pullsFilter:   ui.NewSignal(""),
		treeSel:       ui.NewSignal(""),
		currentFile:   ui.NewSignal(0),
		treeTick:      ui.NewSignal(0),

		commitOpen:    ui.NewSignal(false),
		commitBusy:    ui.NewSignal(false),
		commitErr:     ui.NewSignal(""),
		commitDone:    ui.NewSignal(""),
		commitSubject: ui.NewSignal(""),
		commitBody:    ui.NewSignal(""),
		commitPaths:   map[string]bool{},
		commitTick:    ui.NewSignal(0),

		helpOpen:        ui.NewSignal(false),
		dialogOpen:      ui.NewSignal(false),
		dialogKindSig:   ui.NewSignal(dialogNone),
		dialogQuery:     ui.NewSignal(""),
		dialogErr:       ui.NewSignal(""),
		discardOpen:     ui.NewSignal(false),
		discardComment:  ui.NewSignal[*comment](nil),
		unsavedDialog:   ui.NewSignal(false),
		cmdState:        cmdSt,
		finding:         ui.NewSignal(false),
		query:           ui.NewSignal(""),
		matchIdx:        ui.NewSignal(0),
		copiedAtSig:     ui.NewSignal(time.Time{}),
		walkthroughMode: ui.NewSignal(false),
		walkthroughTick: ui.NewSignal(0),
		expandedMD:      ui.NewSignal[*fileState](nil),
		reviewScroll:    ui.NewScrollState(),
		themeTick:       ui.NewSignal(0),

		defOpen:    ui.NewSignal(false),
		defSymbol:  ui.NewSignal(""),
		defMatches: ui.NewSignalFunc([]symbols.Location(nil), nil),
		defSel:     ui.NewSignal(0),

		planPath:  ui.NewSignal(""),
		planText:  ui.NewSignal(""),
		planMode:  ui.NewSignal(0),
		planDirty: ui.NewMemo(func() bool { return false }),

		commentsSig:  ui.NewSignalFunc([]*comment(nil), nil),
		viewedTick:   ui.NewSignal(0),
		groupPrefSig: ui.NewSignal(groupAuto),
		analysisTick: ui.NewSignal(0),
		pullTick:     ui.NewSignal(0),
		submitOpen:   ui.NewSignal(false),
		submitEvent:  ui.NewSignal(0),
		submitBody:   ui.NewSignal(""),
		submitBusy:   ui.NewSignal(false),
		submitErr:    ui.NewSignal(""),

		sessions:     map[source]*session{},
		closedDirs:   map[string]bool{},
		historyLimit: historyPage,
		historyTick:  ui.NewSignal(0),
		historySig:   ui.NewSignalFunc([]git.Commit(nil), nil),
		commitTimes:  map[string]commitTime{},
		prs:          map[source]*pullState{},
		mrsMap:       map[source]*mrState{},
		analyses:     map[source]*analysisState{},
		walkthroughs: map[source]*walkthroughState{},
	}
	if repo != nil {
		w.gh, _ = findGitHubRemote(repo, github.Repo{})
		w.gl, _ = findGitLabRemote(repo, gitlab.Repo{})
		w.viewed = state.viewed(viewedKey(repo.Root, src))
		w.branch = repo.Branch()
		w.branchSig.Set(w.branch)
	}
	return w
}

func (w *window) settingsSnapshot() Settings {
	if w.settingsSig != nil {
		return w.settingsSig.Peek()
	}
	return w.settings
}

func (w *window) postUI(fn func()) {
	if w.ctx != nil {
		w.ctx.Post(fn)
		return
	}
	if w.win != nil {
		w.win.Update(fn)
		return
	}
	fn()
}

func (w *window) postWork(fn func()) {
	w.holdMu.Lock()
	held := w.hold
	if held {
		w.held = append(w.held, fn)
		w.holdMu.Unlock()
		return
	}
	w.holdMu.Unlock()
	w.postUI(fn)
}

func (w *window) open() {
	w.unwatchCfg = cfg.OnChange(func(s Settings) {
		w.postUI(func() {
			old := w.settings
			w.settings = s
			w.settingsSig.Set(s)
			if s.ShowWhitespace != old.ShowWhitespace || s.SplitStagedUnstaged != old.SplitStagedUnstaged {
				w.refresh()
			}
			if s.Theme != old.Theme {
				w.themeTick.Update(func(n int) int { return n + 1 })
			}
			w.refreshAllDiffViews()
		})
	})
	w.win = mygo.NewWindow(mygo.WindowOptions{
		Title:         w.title(),
		Width:         1280,
		Height:        860,
		MinWidth:      760,
		MinHeight:     520,
		TitleBarStyle: mygo.TitleBarHidden,
		Vibrancy:      mygo.VibrancySidebar,
		Content:       ui.View(w.view),
	})
	windowsMu.Lock()
	windows = append(windows, w)
	windowsMu.Unlock()

	w.win.OnClose(func(*mygo.CloseEvent) {
		if w.unwatchCfg != nil {
			w.unwatchCfg()
		}
		if w.watchStop != nil {
			close(w.watchStop)
		}
		if w.settings.CopyCommentsOnClose && w.pendingComments() > 0 {
			w.copyComments()
		}
		windowsMu.Lock()
		windows = slices.DeleteFunc(windows, func(o *window) bool { return o == w })
		windowsMu.Unlock()
	})
	go func() {
		w.load()
		w.loadHistory()
		w.loadUser()
		w.startWatch()
	}()
	w.captureIfAsked()
}

func (w *window) title() string {
	if w.source.kind == sourcePlan {
		return "Godiff — " + filepath.Base(w.source.ref)
	}
	if w.repo == nil {
		return "Godiff"
	}
	name := filepath.Base(w.repo.Root)
	switch w.source.kind {
	case sourceCommit:
		return name + " · " + shortHash(w.source.ref)
	case sourceBranch:
		return name + " · vs " + w.source.ref
	case sourceRange:
		return name + " · " + w.source.ref
	case sourcePull:
		_, n := w.source.pull()
		return fmt.Sprintf("%s · PR #%d", name, n)
	case sourceMergeRequest:
		_, n := w.source.mergeRequest()
		return fmt.Sprintf("%s · MR !%d", name, n)
	}
	return name
}

func (w *window) launchWorkTree() source {
	if w.launch.kind == sourceBranch {
		return w.launch
	}
	return source{kind: sourceWorkingTree}
}

func (w *window) split() bool {
	return w.settingsSig.Get().DiffStyle != "unified"
}

func (w *window) isFileEditable(f *fileState) bool {
	if f == nil || f.Binary || f.TooLarge || f.Directory || f.Status == diff.Deleted {
		return false
	}
	if w.source.kind != sourceWorkingTree {
		return false
	}
	return f.Section != diff.SectionStaged
}

func (w *window) hasDirtyFiles() bool {
	for _, f := range w.files {
		if f.dirty != nil && f.dirty.Peek() {
			return true
		}
	}
	return w.planDirty.Peek()
}

func (w *window) setSource(src source) {
	if src == w.source && w.loadedOnce {
		return
	}
	if w.hasDirtyFiles() {
		w.unsavedAction = func() { w.applySource(src) }
		w.unsavedDialog.Set(true)
		return
	}
	w.applySource(src)
}

func (w *window) applySource(src source) {
	w.sessions[w.source] = &session{
		comments: slices.Clone(w.comments),
		viewed:   w.viewed,
	}
	w.source = src
	w.sourceSig.Set(src)
	w.commitOpen.Set(false)
	w.expandedMD.Set(nil)
	w.finding.Set(false)
	w.query.Set("")
	w.loadErr = nil
	w.loadErrSig.Set(nil)
	if w.repo != nil {
		w.viewed = state.viewed(viewedKey(w.repo.Root, src))
		if sess := w.sessions[src]; sess != nil {
			w.comments = slices.Clone(sess.comments)
			if len(sess.viewed) > 0 {
				w.viewed = sess.viewed
			}
		} else {
			w.comments = nil
		}
	} else {
		w.comments = nil
	}
	w.commentsSig.Set(slices.Clone(w.comments))
	w.files = nil
	w.filesSig.Set(nil)
	w.commit = nil
	w.commitSig.Set(nil)
	w.base = ""
	w.baseSig.Set("")
	w.rangeOld = ""
	w.rangeNew = ""
	w.rangeOldSig.Set("")
	w.rangeNewSig.Set("")
	w.pr = w.prs[src]
	w.mr = w.mrsMap[src]
	w.loading = true
	w.loadingSig.Set(true)
	w.dirtyWorktreeSig.Set(false)
	if w.win != nil {
		w.win.SetTitle(w.title())
	}
	if w.reviewScroll != nil {
		w.reviewScroll.ScrollTo(0, 0)
	} else if w.reviewEl.Valid() {
		w.reviewEl.ScrollTo(0, 0)
	}
	go w.load()
}

func (w *window) refresh() {
	w.loading = true
	w.loadingSig.Set(true)
	w.dirtyWorktreeSig.Set(false)
	go w.load()
}

func (w *window) load() {
	gen := int(w.genA.Add(1))
	src := w.source
	if src.kind == sourcePlan {
		w.postWork(func() {
			if int(w.genA.Load()) != gen {
				return
			}
			w.loadPlanFile(src.ref)
			w.loading = false
			w.loadedOnce = true
		})
		return
	}
	if w.repo == nil {
		w.postWork(func() {
			w.loading = false
			w.loadingSig.Set(false)
		})
		return
	}

	opts := git.Options{ShowWhitespace: w.settingsSnapshot().ShowWhitespace}
	var oldPRHead string
	if w.pr != nil {
		oldPRHead = w.pr.head
	}
	var (
		diffFiles []*diff.File
		commit    *git.Commit
		base      string
		oldRev    string
		newRev    string
		prStateV  *pullState
		mrStateV  *mrState
		err       error
	)

	switch src.kind {
	case sourceWorkingTree:
		if w.settingsSnapshot().SplitStagedUnstaged {
			diffFiles, err = w.repo.WorkingTreeSplit(opts)
		} else {
			diffFiles, err = w.repo.WorkingTree(opts)
		}
		if err == nil {
			w.sig = w.repo.StatusSignature()
		}
	case sourceCommit:
		var c git.Commit
		c, err = w.repo.CommitInfo(src.ref)
		if err == nil {
			commit = &c
			diffFiles, err = w.repo.CommitDiff(c, opts)
			if len(c.Parents) > 0 {
				oldRev = c.Parents[0]
			} else {
				oldRev = git.EmptyTree
			}
			newRev = c.Hash
		}
	case sourceBranch:
		diffFiles, base, err = w.repo.Compare(src.ref, opts)
		oldRev = base
	case sourceRange:
		diffFiles, oldRev, newRev, err = w.repo.RangeDiff(src.ref, opts)
		base = oldRev
	case sourcePull:
		prStateV, diffFiles, base, err = w.fetchPull(src, opts)
		if prStateV != nil && prStateV.meta != nil {
			oldRev = base
			newRev = prStateV.head
		}
	case sourceMergeRequest:
		mrStateV, diffFiles, base, err = w.fetchMergeRequest(src, opts)
		if mrStateV != nil && mrStateV.meta != nil {
			oldRev = base
			newRev = mrStateV.head
		}
	}

	var states []*fileState
	if err == nil {
		states = w.buildFileStates(diffFiles, src, oldRev, newRev)
	}

	w.postWork(func() {
		if int(w.genA.Load()) != gen {
			return
		}
		w.loading = false
		w.loadedOnce = true
		w.loadingSig.Set(false)
		w.loadStatusSig.Set("")
		w.loadErr = err
		w.loadErrSig.Set(err)
		if err != nil {
			return
		}
		w.commit = commit
		w.commitSig.Set(commit)
		w.base = base
		w.baseSig.Set(base)
		w.rangeOld = oldRev
		w.rangeNew = newRev
		w.rangeOldSig.Set(oldRev)
		w.rangeNewSig.Set(newRev)
		if prStateV != nil {
			w.pr = prStateV
			w.prs[src] = prStateV
			w.pullTick.Update(func(n int) int { return n + 1 })
			if oldPRHead != "" && prStateV.head != "" && prStateV.head != oldPRHead {
				w.toast("PR updated with new commits (" + shortHash(prStateV.head) + ")")
			}
		}
		if mrStateV != nil {
			w.mr = mrStateV
			w.mrsMap[src] = mrStateV
			w.pullTick.Update(func(n int) int { return n + 1 })
		}
		w.files = states
		for _, fs := range w.files {
			fs.diffState = w.buildDiffState(fs)
			if fs.diffState != nil && fs.diffState.Editable && fs.newBuf != nil {
				nb := fs.newBuf
				ds := fs.diffState
				tick := fs.savedTick
				fs.dirty = ui.NewMemo(func() bool {
					_ = tick.Get()
					ds.Stats()
					return nb.Modified()
				})
			} else {
				fs.dirty = ui.NewMemo(func() bool { return false })
			}
		}
		w.regroup()
		w.filesSig.Set(states)
		w.pruneComments()
		w.loadAnalysis(src)
		w.loadSavedWalkthrough(src)
		if w.autoWalkthrough {
			w.autoWalkthrough = false
			if st := w.walkthroughFor(src); st.result == nil && !st.running {
				w.startWalkthrough()
			}
		}
		if w.win != nil {
			w.win.SetTitle(w.title())
		}
		w.branch = w.repo.Branch()
		w.branchSig.Set(w.branch)
	})
}

func (w *window) buildFileStates(files []*diff.File, src source, oldRev, newRev string) []*fileState {
	contents, _ := w.repo.NewContents()
	if contents != nil {
		defer contents.Close()
	}
	readRev := func(rev, path string) []byte {
		if path == "" || rev == git.EmptyTree {
			return nil
		}
		if rev == "" {
			return w.repo.ReadWorkTree(path)
		}
		if contents != nil {
			data, err := contents.Read(rev, path)
			if err == nil {
				return data
			}
		}
		return nil
	}

	out := make([]*fileState, 0, len(files))
	for _, f := range files {
		fs := &fileState{
			File:          f,
			collapsed:     ui.NewSignal(w.initialCollapsed(f)),
			previewMD:     ui.NewSignal(w.settingsSnapshot().MarkdownPreview && !w.settingsSnapshot().MarkdownOpenAsDiff && isMarkdownPath(f.Path)),
			selectedRange: ui.NewSignalFunc[*editor.DiffLineRange](nil, nil),
			savedTick:     ui.NewSignal(0),
			group:         -1,
		}
		var oldB, newB []byte
		if !f.Binary && !f.Directory && !f.TooLarge {
			switch src.kind {
			case sourceWorkingTree:
				switch f.Section {
				case diff.SectionStaged:
					if f.Status != diff.Added {
						oldB = readRev("HEAD", f.OldPath)
					}
					if f.Status != diff.Deleted {
						newB = readRev("", f.Path) // ":path" for index
						if contents != nil && f.Status != diff.Untracked {
							if idxB, err := contents.Read("", f.Path); err == nil && idxB != nil {
								newB = idxB
							}
						}
					}
				case diff.SectionUnstaged:
					if f.Status != diff.Added && f.Status != diff.Untracked {
						if contents != nil {
							if idxB, err := contents.Read("", f.OldPath); err == nil && idxB != nil {
								oldB = idxB
							}
						}
						if oldB == nil {
							oldB = readRev("HEAD", f.OldPath)
						}
					}
					if f.Status != diff.Deleted {
						newB = readRev("", f.Path)
					}
				default:
					if f.Status != diff.Added && f.Status != diff.Untracked {
						oldB = readRev("HEAD", f.OldPath)
					}
					if f.Status != diff.Deleted {
						newB = readRev("", f.Path)
					}
				}
			case sourceCommit, sourceRange, sourcePull, sourceMergeRequest:
				if f.Status != diff.Added {
					oldB = readRev(oldRev, f.OldPath)
				}
				if f.Status != diff.Deleted {
					newB = readRev(newRev, f.Path)
				}
			case sourceBranch:
				if f.Status != diff.Added && f.Status != diff.Untracked {
					oldB = readRev(oldRev, f.OldPath)
				}
				if f.Status != diff.Deleted {
					newB = readRev("", f.Path)
				}
			}
			fs.oldText = string(oldB)
			fs.newText = string(newB)
			fs.oldLines = splitLines(fs.oldText)
			fs.newLines = splitLines(fs.newText)
		} else if isImagePath(f.Path) {
			if f.Status != diff.Added && f.Status != diff.Untracked {
				oldB = readRev(oldRevOrHead(src, oldRev), f.OldPath)
			}
			if f.Status != diff.Deleted {
				if newRev != "" {
					newB = readRev(newRev, f.Path)
				} else {
					newB = readRev("", f.Path)
				}
			}
			fs.oldSize = len(oldB)
			fs.newSize = len(newB)
			if len(oldB) > 0 {
				fs.oldImage, _ = ui.DecodeBitmap(oldB)
			}
			if len(newB) > 0 {
				fs.newImage, _ = ui.DecodeBitmap(newB)
			}
		}
		fs.loaded = true
		out = append(out, fs)
	}
	return out
}

func oldRevOrHead(src source, oldRev string) string {
	if oldRev != "" {
		return oldRev
	}
	if src.kind == sourceWorkingTree {
		return "HEAD"
	}
	return oldRev
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}

func (w *window) forceLoadFile(f *fileState) {
	if w.repo == nil || f == nil || f.Binary || f.Directory {
		return
	}
	f.TooLarge = false
	f.Generated = false
	f.Note = ""

	contents, _ := w.repo.NewContents()
	if contents != nil {
		defer contents.Close()
	}
	readRev := func(rev, path string) []byte {
		if path == "" || rev == git.EmptyTree {
			return nil
		}
		if rev == "" {
			return w.repo.ReadWorkTree(path)
		}
		if contents != nil {
			if data, err := contents.Read(rev, path); err == nil {
				return data
			}
		}
		return nil
	}

	var oldB, newB []byte
	src := w.source
	oldRev, newRev := w.rangeOld, w.rangeNew
	switch src.kind {
	case sourceWorkingTree:
		switch f.Section {
		case diff.SectionStaged:
			if f.Status != diff.Added {
				oldB = readRev("HEAD", f.OldPath)
			}
			if f.Status != diff.Deleted {
				newB = readRev("", f.Path)
				if contents != nil && f.Status != diff.Untracked {
					if idxB, err := contents.Read("", f.Path); err == nil && idxB != nil {
						newB = idxB
					}
				}
			}
		case diff.SectionUnstaged:
			if f.Status != diff.Added && f.Status != diff.Untracked {
				if contents != nil {
					if idxB, err := contents.Read("", f.OldPath); err == nil && idxB != nil {
						oldB = idxB
					}
				}
				if oldB == nil {
					oldB = readRev("HEAD", f.OldPath)
				}
			}
			if f.Status != diff.Deleted {
				newB = readRev("", f.Path)
			}
		default:
			if f.Status != diff.Added && f.Status != diff.Untracked {
				oldB = readRev("HEAD", f.OldPath)
			}
			if f.Status != diff.Deleted {
				newB = readRev("", f.Path)
			}
		}
	case sourceCommit, sourceRange, sourcePull, sourceMergeRequest:
		if f.Status != diff.Added {
			oldB = readRev(oldRev, f.OldPath)
		}
		if f.Status != diff.Deleted {
			newB = readRev(newRev, f.Path)
		}
	case sourceBranch:
		if f.Status != diff.Added && f.Status != diff.Untracked {
			oldB = readRev(oldRev, f.OldPath)
		}
		if f.Status != diff.Deleted {
			newB = readRev("", f.Path)
		}
	}

	f.oldText = string(oldB)
	f.newText = string(newB)
	f.oldLines = splitLines(f.oldText)
	f.newLines = splitLines(f.newText)
	f.diffState = w.buildDiffState(f)
	if f.diffState != nil && f.diffState.Editable && f.diffState.New != nil {
		ds := f.diffState
		tick := f.savedTick
		f.dirty = ui.NewMemo(func() bool {
			_ = tick.Get()
			ds.Stats()
			return ds.New.Modified()
		})
	}
	f.collapsed.Set(false)
	w.filesSig.Set(slices.Clone(w.files))
}

func (w *window) initialCollapsed(f *diff.File) bool {
	if f.Directory || f.Generated || f.TooLarge {
		return true
	}
	return w.isViewed(f)
}

func (w *window) isViewed(f *diff.File) bool {
	if w.viewed == nil {
		return false
	}
	return w.viewed[f.Path] != "" && w.viewed[f.Path] == f.Fingerprint
}

func (w *window) setViewed(f *fileState, v bool) {
	if w.viewed == nil {
		w.viewed = map[string]string{}
	}
	if v {
		w.viewed[f.Path] = f.Fingerprint
		f.collapsed.Set(true)
	} else {
		delete(w.viewed, f.Path)
		f.collapsed.Set(false)
	}
	if w.repo != nil {
		fp := ""
		if v {
			fp = f.Fingerprint
		}
		state.setViewed(viewedKey(w.repo.Root, w.source), f.Path, fp)
	}
	w.viewedTick.Update(func(n int) int { return n + 1 })
}

func (w *window) setAllCollapsed(collapsed bool) {
	for _, f := range w.files {
		f.collapsed.Set(collapsed)
	}
}

func (w *window) toast(msg string) {
	if w.ctx != nil {
		w.ctx.Toast(msg)
	}
}

func (w *window) saveFile(f *fileState) {
	if f == nil || w.repo == nil {
		return
	}
	nb := f.newBuf
	if nb == nil && f.diffState != nil {
		nb = f.diffState.New
	}
	if nb == nil {
		return
	}
	abs := filepath.Join(w.repo.Root, filepath.FromSlash(f.Path))
	text := nb.String()
	if err := os.WriteFile(abs, []byte(text), 0o644); err != nil {
		w.toast("Save failed: " + err.Error())
		return
	}
	nb.MarkSaved()
	if f.savedTick != nil {
		f.savedTick.Update(func(n int) int { return n + 1 })
	}
	f.newText = text
	f.newLines = splitLines(text)
	w.sig = w.repo.StatusSignature()
	w.dirtyWorktreeSig.Set(false)
	w.toast("Saved " + f.Path)
}

func (w *window) saveAll() {
	if w.source.kind == sourcePlan {
		w.savePlanFile()
		return
	}
	for _, f := range w.files {
		if f.dirty != nil && f.dirty.Peek() {
			w.saveFile(f)
		}
	}
}

func (w *window) stageFile(f *fileState) {
	if w.repo == nil || f == nil {
		return
	}
	if err := w.repo.StageFile(f.Path); err != nil {
		if c := ui.Current(); c != nil {
			c.Toast("Stage failed: " + err.Error())
		}
		return
	}
	if c := ui.Current(); c != nil {
		p := f.Path
		c.ToastAction("Staged "+p, "Undo", func() {
			_ = w.repo.UnstageFile(p)
			w.refresh()
		})
	}
	w.refresh()
}

func (w *window) unstageFile(f *fileState) {
	if w.repo == nil || f == nil {
		return
	}
	if err := w.repo.UnstageFile(f.Path); err != nil {
		if c := ui.Current(); c != nil {
			c.Toast("Unstage failed: " + err.Error())
		}
		return
	}
	if c := ui.Current(); c != nil {
		p := f.Path
		c.ToastAction("Unstaged "+p, "Undo", func() {
			_ = w.repo.StageFile(p)
			w.refresh()
		})
	}
	w.refresh()
}

func (w *window) startWatch() {
	if w.repo == nil {
		return
	}
	w.watchStop = make(chan struct{})
	go func() {
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-w.watchStop:
				return
			case <-tick.C:
				if w.source.kind != sourceWorkingTree && w.source.kind != sourceBranch {
					continue
				}
				sig := w.repo.StatusSignature()
				if sig != "" && sig != w.sig {
					w.postUI(func() {
						w.dirtyWorktreeSig.Set(true)
					})
				}
			}
		}
	}()
}

func (w *window) loadHistory() {
	if w.repo == nil {
		return
	}
	w.historyBusy = true
	commits, err := w.repo.Log(0, w.historyLimit+1)
	more := false
	if err == nil && len(commits) > w.historyLimit {
		more = true
		commits = commits[:w.historyLimit]
	}
	w.postWork(func() {
		w.historyBusy = false
		if err != nil {
			return
		}
		w.history = commits
		w.historyMore = more
		w.historySig.Set(commits)
		w.historyTick.Update(func(n int) int { return n + 1 })
	})
}

func (w *window) hasFilePath(path string) bool {
	for _, f := range w.files {
		if f.Path == path {
			return true
		}
	}
	return false
}

func lineNearHunks(f *fileState, line int) bool {
	if f == nil || len(f.Hunks) == 0 {
		return false
	}
	for _, h := range f.Hunks {
		if line >= h.NewStart-3 && line <= h.NewStart+h.NewLines+3 {
			return true
		}
	}
	return false
}

func (w *window) jumpToFileLine(path string, line int) {
	for i, f := range w.files {
		if f.Path == path {
			f.collapsed.Set(false)
			if w.expandedMD != nil && w.expandedMD.Peek() != nil {
				w.expandedMD.Set(nil)
			}
			w.currentFile.Set(i)
			w.treeSel.Set("f:" + f.key())
			if f.diffState != nil && line > 0 {
				if !lineNearHunks(f, line) && !f.diffState.ExpandUnchanged {
					f.diffState.ExpandAll()
				}
				ln := line - 1
				f.diffState.SetSelectedLines(editor.DiffLineRange{Side: editor.DiffNew, Start: ln, End: ln}, true)
			}
			if f.cardEl.Valid() {
				f.cardEl.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
			}
			if f.diffState != nil && line > 0 && w.reviewScroll != nil {
				ds := f.diffState
				ln := line - 1
				if c := w.ctx; c != nil {
					c.Post(func() {
						top := ds.LineTop(editor.DiffNew, ln)
						if top > 80 {
							w.reviewScroll.ScrollTo(0, max(0, w.reviewScroll.Y()+float32(top)-100))
						}
					})
				}
			}
			return
		}
	}
}

func isImagePath(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	return ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".gif"
}

func shortHash(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
	}
	for i := rem; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return thousands(n) + " " + word + "s"
}

type commitTime struct {
	text string
}

func relativeTime(t time.Time, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return t.Format("Jan 2, 2006")
	}
}

func (w *window) exportShareDialog() {
	if w.win == nil {
		return
	}
	go func() {
		name := "godiff-share.html"
		if w.repo != nil {
			name = filepath.Base(w.repo.Root) + "-diff.html"
		}
		dst, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      w.win,
			DefaultPath: name,
		})
		if err != nil || dst == "" {
			return
		}
		if err := w.writeShareHTML(dst); err != nil {
			mygo.Dialog.Error("Export failed", err.Error())
			return
		}
		w.postUI(func() {
			if c := ui.Current(); c != nil {
				c.ToastAction("Exported "+filepath.Base(dst), "Open", func() {
					mygo.Shell.OpenPath(dst)
				})
			}
		})
	}()
}

var _ = bytes.Buffer{}
var _ = debug.Stack
