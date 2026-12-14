package main

import (
	"bytes"
	"context"
	"fmt"
	"maps"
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
	sourceStash                          // a git stash entry
	sourceCommits                        // one or more selected commits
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
	diffEl             ui.Element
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
	sourceSig          *ui.Signal[source]
	branchSig          *ui.Signal[string]
	filesSig           *ui.Signal[[]*fileState]
	loadingSig         *ui.Signal[bool]
	loadStatusSig      *ui.Signal[string]
	loadErrSig         *ui.Signal[error]
	commitSig          *ui.Signal[*git.Commit]
	baseSig            *ui.Signal[string]
	rangeOldSig        *ui.Signal[string]
	rangeNewSig        *ui.Signal[string]
	dirtyWorktreeSig   *ui.Signal[bool]
	changedFilesSig    *ui.Signal[[]string]
	bannerDismissedSig *ui.Signal[bool]
	settingsSig        *ui.Signal[Settings]

	sidebarShown  *ui.Signal[bool]
	sidebarWidth  *ui.Signal[float32]
	tab           *ui.Signal[int] // 0 files, 1 history, 2 PRs/MRs, 3 walkthrough
	filter        *ui.Signal[string]
	historyFilter *ui.Signal[string]
	pullsFilter   *ui.Signal[string]
	treeSel       *ui.Signal[string]
	currentFile   *ui.Signal[int]
	treeTick      *ui.Signal[int]

	filterFocusRequested *ui.Signal[bool]

	commitOpen     *ui.Signal[bool]
	commitBusy     *ui.Signal[bool]
	commitErr      *ui.Signal[string]
	commitDone     *ui.Signal[string]
	commitSubject  *ui.Signal[string]
	commitBody     *ui.Signal[string]
	commitPaths    map[string]bool
	commitTick     *ui.Signal[int]
	committedFiles int
	commitAmend    *ui.Signal[bool]
	commitPush     *ui.Signal[bool]
	commitAIBusy   *ui.Signal[bool]
	commitOutput   *ui.Signal[string]

	// Git workflow signals
	branchStatusSig         *ui.Signal[git.BranchStatus]
	gitBranchesSig          *ui.Signal[[]git.BranchInfo]
	gitStashesSig           *ui.Signal[[]git.StashEntry]
	gitTagsSig              *ui.Signal[[]git.TagInfo]
	gitReflogSig            *ui.Signal[[]git.ReflogEntry]
	gitCmdLogSig            *ui.Signal[[]git.CmdLogEntry]
	gitSubTab               *ui.Signal[int]
	gitBranchFilter         *ui.Signal[string]
	gitBusy                 *ui.Signal[bool]
	gitNotice               *ui.Signal[string]
	gitErr                  *ui.Signal[string]
	gitLogOpen              *ui.Signal[bool]
	branchPopOpen           *ui.Signal[bool]
	newBranchOpen           *ui.Signal[bool]
	newBranchName           *ui.Signal[string]
	newBranchBase           *ui.Signal[string]
	stashSaveOpen           *ui.Signal[bool]
	stashMsg                *ui.Signal[string]
	stashUntracked          *ui.Signal[bool]
	newTagOpen              *ui.Signal[bool]
	newTagName              *ui.Signal[string]
	newTagRev               *ui.Signal[string]
	newTagMsg               *ui.Signal[string]
	resetDialogOpen         *ui.Signal[bool]
	resetTargetRev          *ui.Signal[string]
	resetMode               *ui.Signal[int]
	discardFileOpen         *ui.Signal[bool]
	discardFileTarget       *ui.Signal[*fileState]
	prCommitSHA             *ui.Signal[string]
	globalSearchOpen        *ui.Signal[bool]
	globalSearchQuery       *ui.Signal[string]
	repoSwitcherOpen        *ui.Signal[bool]
	askAIOpen               *ui.Signal[bool]
	askAIFile               *ui.Signal[*fileState]
	askAISelection          *ui.Signal[string]
	askAILabel              *ui.Signal[string]
	askAIKey                *ui.Signal[string]
	askAIScopeMode          *ui.Signal[bool]
	askAIQuestion           *ui.Signal[string]
	askAIAnswer             *ui.Signal[string]
	askAIBusy               *ui.Signal[bool]
	askAIErr                *ui.Signal[string]
	askAICancel             context.CancelFunc
	askAIGen                uint64
	askAIHistory            map[string][]askAITurn
	askAIHistoryLoaded      bool
	askAITick               *ui.Signal[int]
	mergePROpen             *ui.Signal[bool]
	mergePRMethod           *ui.Signal[int]
	mergeMROpen             *ui.Signal[bool]
	mergeMRSquash           *ui.Signal[bool]
	mergeMRRemoveBranch     *ui.Signal[bool]
	mrCommitSHA             *ui.Signal[string]
	pullsFilterTab          *ui.Signal[int] // 0=Open, 1=Mine, 2=Draft, 3=Closed
	createPROpen            *ui.Signal[bool]
	createPRTitle           *ui.Signal[string]
	createPRBody            *ui.Signal[string]
	createPRBase            *ui.Signal[string]
	createPRDraft           *ui.Signal[bool]
	createPRBusy            *ui.Signal[bool]
	createPRAIBusy          *ui.Signal[bool]
	createPRErr             *ui.Signal[string]
	fileHistoryOpen         *ui.Signal[bool]
	fileHistoryPath         *ui.Signal[string]
	fileHistoryCommits      *ui.Signal[[]git.Commit]
	fileHistoryLoading      *ui.Signal[bool]
	fileHistoryErr          *ui.Signal[string]
	blameOpen               *ui.Signal[bool]
	blamePath               *ui.Signal[string]
	blameLines              *ui.Signal[[]git.BlameLine]
	blameLoading            *ui.Signal[bool]
	blameErr                *ui.Signal[string]
	worktreesSig            *ui.Signal[[]git.WorktreeInfo]
	gitWorktreesOpen        *ui.Signal[bool]
	addWorktreeOpen         *ui.Signal[bool]
	addWorktreePath         *ui.Signal[string]
	addWorktreeBranch       *ui.Signal[string]
	addWorktreeNewBranch    *ui.Signal[bool]
	commitSignoff           *ui.Signal[bool]
	commitNoVerify          *ui.Signal[bool]
	rewordOpen              *ui.Signal[bool]
	rewordMsg               *ui.Signal[string]
	squashOpen              *ui.Signal[bool]
	squashCount             *ui.Signal[int]
	squashMsg               *ui.Signal[string]
	globalSearchCase        *ui.Signal[bool]
	globalSearchRegex       *ui.Signal[bool]
	globalSearchScope       *ui.Signal[int] // 0=Diff Hunks, 1=Full Files
	globalSearchReplace     *ui.Signal[string]
	globalSearchShowReplace *ui.Signal[bool]
	gitCheckoutFailedBranch *ui.Signal[string]
	gitConfirmOpen          *ui.Signal[bool]
	gitConfirmTitle         *ui.Signal[string]
	gitConfirmMsg           *ui.Signal[string]
	gitConfirmAction        func()
	aiFixConfirmOpen        *ui.Signal[bool]
	aiFixConfirmTitle       *ui.Signal[string]
	aiFixConfirmMsg         *ui.Signal[string]
	aiFixConfirmAction      func()
	renameBranchOpen        *ui.Signal[bool]
	renameBranchOld         *ui.Signal[string]
	renameBranchNew         *ui.Signal[string]
	gitStatusDismissed      *ui.Signal[bool]
	gitSelectedBranch       *ui.Signal[string]
	gitCheckoutFailedRemote *ui.Signal[bool]
	gitLocalOpen            *ui.Signal[bool]
	gitRemoteOpen           *ui.Signal[bool]
	historyAllBranches      *ui.Signal[bool]
	gitShowReflog           *ui.Signal[bool]
	gitLogFilterRef         *ui.Signal[string]
	gitTagsOpen             *ui.Signal[bool]
	gitStashesOpen          *ui.Signal[bool]
	gitLogWidth             *ui.Signal[float32]
	compactGitLogWidth      *ui.Signal[float32]
	gitClosedRefDirs        map[string]bool
	gitRefDirsTick          *ui.Signal[int]
	gitChangedFilesOpen     *ui.Signal[bool]
	gitChangedFilesTree     *ui.Signal[bool] // changed-files card: false flat list, true directory tree
	commitsSig              *ui.Signal[[]git.Commit]
	gitSelectionOrigin      source
	selectedRecords         map[source][2]string
	historyCollapsed        map[source]bool
	historyReturn           *analysisLocation
	gitAnalysisPane         *ui.Signal[int] // 0 差异，1 审查，2 导览
	gitCheckedCommits       map[string]bool
	gitCheckedTick          *ui.Signal[int]
	commitPickerOpen        *ui.Signal[bool]
	commitPickerQuery       *ui.Signal[string]
	commitPickerSel         map[string]bool
	commitPickerTick        *ui.Signal[int]
	lastGitSource           source
	lastPullSource          source
	lastNonAITab            int
	pendingAISessionID      string
	pendingAIMode           int
	pendingAIRun            bool
	aiSessions              map[string]*aiSessionRuntime
	aiSessionsLoaded        bool
	activeAISessionID       *ui.Signal[string]
	aiViewMode              *ui.Signal[int] // 0 review, 1 walkthrough
	historyCombinations     *ui.Signal[bool]
	aiSessionQuery          *ui.Signal[string]
	aiSessionFilter         *ui.Signal[int] // 0 all, 1 review, 2 walkthrough
	aiTick                  *ui.Signal[int]
	pullSelSig              *ui.Signal[int]
	mrSelSig                *ui.Signal[int]
	histSelSig              *ui.Signal[string]

	helpOpen        *ui.Signal[bool]
	shortcutsQuery  *ui.Signal[string]
	settingsOpen    *ui.Signal[bool]
	settingsTab     *ui.Signal[int]
	ghTestState     *ui.Signal[string]
	glTestState     *ui.Signal[string]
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
	autoWalkthrough bool
	expandedMD      *ui.Signal[*fileState]
	reviewScroll          *ui.ScrollState
	aiReviewScroll        *ui.ScrollState
	walkthroughScroll     *ui.ScrollState
	walkthroughScrollStep string
	aiStudioScroll        *ui.ScrollState
	planScroll            *ui.ScrollState
	commitScroll          *ui.ScrollState
	filesTreeScroll       *ui.ScrollState
	gitRefsScroll         *ui.ScrollState
	gitHistoryScroll      *ui.ScrollState
	gitReflogScroll       *ui.ScrollState
	pullsListScroll       *ui.ScrollState
	settingsScroll        *ui.ScrollState
	pendingReveal   *ui.Signal[*diffLocation]
	compactGitRefs  *ui.Signal[bool]
	tourReturnID    string
	themeTick       *ui.Signal[int]
	themesApplied   bool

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
	files           []*fileState
	branch          string
	commit          *git.Commit
	base            string
	rangeOld        string
	rangeNew        string
	loading         bool
	loadedOnce      bool
	loadErr         error
	gen             int
	genA            atomic.Int64
	loadStart       time.Time
	loadStatus      string
	viewed          map[string]string
	comments        []*comment
	sessions        map[source]*session
	closedDirs      map[string]bool
	history         []git.Commit
	historyLimit    atomic.Int64
	historyMore     bool
	historyTick     *ui.Signal[int]
	historySig      *ui.Signal[[]git.Commit]
	commitTimes     map[string]commitTime
	historyBusy     atomic.Bool
	historyGen      atomic.Int64
	reloaded        map[string]bool
	watchMu         sync.Mutex
	sig             string
	headHash        string
	baseline        map[string]string
	watchFocused    atomic.Bool
	watchOffs       []func()
	gitLogFilterVal string
	unwatchCfg      func()
	watchStop       chan struct{}

	// Remotes & PR/MR state
	gh            ghRemote
	gl            glRemote
	viewer        github.User
	agentOverride string
	pulls         []github.Summary
	mrs           []gitlab.Summary
	pullsLoaded   bool
	pullsLoading  bool
	pullsErr      error
	pr            *pullState
	prs           map[source]*pullState
	mr            *mrState
	mrsMap        map[source]*mrState

	// Grouping & AI
	groups    []fileGroup
	notes     []*aiNote
	fileNotes map[string][]agent.FileNote
	reviewEl  ui.Element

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
		repo:               repo,
		launch:             src,
		source:             src,
		settings:           s,
		sourceSig:          ui.NewSignal(src),
		branchSig:          ui.NewSignal(""),
		filesSig:           ui.NewSignalFunc([]*fileState(nil), nil),
		loadingSig:         ui.NewSignal(false),
		loadStatusSig:      ui.NewSignal(""),
		loadErrSig:         ui.NewSignal[error](nil),
		commitSig:          ui.NewSignal[*git.Commit](nil),
		baseSig:            ui.NewSignal(""),
		rangeOldSig:        ui.NewSignal(""),
		rangeNewSig:        ui.NewSignal(""),
		dirtyWorktreeSig:   ui.NewSignal(false),
		changedFilesSig:    ui.NewSignalFunc([]string(nil), nil),
		bannerDismissedSig: ui.NewSignal(false),
		settingsSig:        ui.NewSignal(s),

		sidebarShown:  ui.NewSignal(shown),
		sidebarWidth:  ui.NewSignal(width),
		tab:           ui.NewSignal(0),
		filter:        ui.NewSignal(""),
		historyFilter: ui.NewSignal(""),
		pullsFilter:   ui.NewSignal(""),
		treeSel:       ui.NewSignal(""),
		currentFile:   ui.NewSignal(0),
		treeTick:      ui.NewSignal(0),

		filterFocusRequested: ui.NewSignal(false),

		commitOpen:    ui.NewSignal(false),
		commitBusy:    ui.NewSignal(false),
		commitErr:     ui.NewSignal(""),
		commitDone:    ui.NewSignal(""),
		commitSubject: ui.NewSignal(""),
		commitBody:    ui.NewSignal(""),
		commitPaths:   map[string]bool{},
		commitTick:    ui.NewSignal(0),
		commitAmend:   ui.NewSignal(false),
		commitPush:    ui.NewSignal(false),
		commitAIBusy:  ui.NewSignal(false),
		commitOutput:  ui.NewSignal(""),

		branchStatusSig:         ui.NewSignal(git.BranchStatus{}),
		gitBranchesSig:          ui.NewSignalFunc([]git.BranchInfo(nil), nil),
		gitStashesSig:           ui.NewSignalFunc([]git.StashEntry(nil), nil),
		gitTagsSig:              ui.NewSignalFunc([]git.TagInfo(nil), nil),
		gitReflogSig:            ui.NewSignalFunc([]git.ReflogEntry(nil), nil),
		gitCmdLogSig:            ui.NewSignalFunc([]git.CmdLogEntry(nil), nil),
		gitSubTab:               ui.NewSignal(0),
		gitBranchFilter:         ui.NewSignal(""),
		gitBusy:                 ui.NewSignal(false),
		gitNotice:               ui.NewSignal(""),
		gitErr:                  ui.NewSignal(""),
		gitLogOpen:              ui.NewSignal(false),
		branchPopOpen:           ui.NewSignal(false),
		newBranchOpen:           ui.NewSignal(false),
		newBranchName:           ui.NewSignal(""),
		newBranchBase:           ui.NewSignal(""),
		stashSaveOpen:           ui.NewSignal(false),
		stashMsg:                ui.NewSignal(""),
		stashUntracked:          ui.NewSignal(true),
		newTagOpen:              ui.NewSignal(false),
		newTagName:              ui.NewSignal(""),
		newTagRev:               ui.NewSignal(""),
		newTagMsg:               ui.NewSignal(""),
		resetDialogOpen:         ui.NewSignal(false),
		resetTargetRev:          ui.NewSignal(""),
		resetMode:               ui.NewSignal(1),
		discardFileOpen:         ui.NewSignal(false),
		discardFileTarget:       ui.NewSignal[*fileState](nil),
		prCommitSHA:             ui.NewSignal(""),
		globalSearchOpen:        ui.NewSignal(false),
		globalSearchQuery:       ui.NewSignal(""),
		repoSwitcherOpen:        ui.NewSignal(false),
		askAIOpen:               ui.NewSignal(false),
		askAIFile:               ui.NewSignal[*fileState](nil),
		askAISelection:          ui.NewSignal(""),
		askAILabel:              ui.NewSignal(""),
		askAIKey:                ui.NewSignal(""),
		askAIScopeMode:          ui.NewSignal(false),
		askAIQuestion:           ui.NewSignal(""),
		askAIAnswer:             ui.NewSignal(""),
		askAIBusy:               ui.NewSignal(false),
		askAIErr:                ui.NewSignal(""),
		askAIHistory:            map[string][]askAITurn{},
		askAITick:               ui.NewSignal(0),
		mergePROpen:             ui.NewSignal(false),
		mergePRMethod:           ui.NewSignal(0),
		mergeMROpen:             ui.NewSignal(false),
		mergeMRSquash:           ui.NewSignal(false),
		mergeMRRemoveBranch:     ui.NewSignal(false),
		mrCommitSHA:             ui.NewSignal(""),
		pullsFilterTab:          ui.NewSignal(0),
		createPROpen:            ui.NewSignal(false),
		createPRTitle:           ui.NewSignal(""),
		createPRBody:            ui.NewSignal(""),
		createPRBase:            ui.NewSignal("main"),
		createPRDraft:           ui.NewSignal(false),
		createPRBusy:            ui.NewSignal(false),
		createPRAIBusy:          ui.NewSignal(false),
		createPRErr:             ui.NewSignal(""),
		fileHistoryOpen:         ui.NewSignal(false),
		fileHistoryPath:         ui.NewSignal(""),
		fileHistoryCommits:      ui.NewSignalFunc([]git.Commit(nil), nil),
		fileHistoryLoading:      ui.NewSignal(false),
		fileHistoryErr:          ui.NewSignal(""),
		blameOpen:               ui.NewSignal(false),
		blamePath:               ui.NewSignal(""),
		blameLines:              ui.NewSignalFunc([]git.BlameLine(nil), nil),
		blameLoading:            ui.NewSignal(false),
		blameErr:                ui.NewSignal(""),
		worktreesSig:            ui.NewSignalFunc([]git.WorktreeInfo(nil), nil),
		gitWorktreesOpen:        ui.NewSignal(true),
		addWorktreeOpen:         ui.NewSignal(false),
		addWorktreePath:         ui.NewSignal(""),
		addWorktreeBranch:       ui.NewSignal(""),
		addWorktreeNewBranch:    ui.NewSignal(true),
		commitSignoff:           ui.NewSignal(false),
		commitNoVerify:          ui.NewSignal(false),
		rewordOpen:              ui.NewSignal(false),
		rewordMsg:               ui.NewSignal(""),
		squashOpen:              ui.NewSignal(false),
		squashCount:             ui.NewSignal(2),
		squashMsg:               ui.NewSignal(""),
		globalSearchCase:        ui.NewSignal(false),
		globalSearchRegex:       ui.NewSignal(false),
		globalSearchScope:       ui.NewSignal(0),
		globalSearchReplace:     ui.NewSignal(""),
		globalSearchShowReplace: ui.NewSignal(false),
		gitCheckoutFailedBranch: ui.NewSignal(""),
		gitConfirmOpen:          ui.NewSignal(false),
		gitConfirmTitle:         ui.NewSignal(""),
		gitConfirmMsg:           ui.NewSignal(""),
		aiFixConfirmOpen:        ui.NewSignal(false),
		aiFixConfirmTitle:       ui.NewSignal(""),
		aiFixConfirmMsg:         ui.NewSignal(""),
		renameBranchOpen:        ui.NewSignal(false),
		renameBranchOld:         ui.NewSignal(""),
		renameBranchNew:         ui.NewSignal(""),
		gitStatusDismissed:      ui.NewSignal(false),
		gitSelectedBranch:       ui.NewSignal(""),
		gitCheckoutFailedRemote: ui.NewSignal(false),
		gitLocalOpen:            ui.NewSignal(true),
		gitRemoteOpen:           ui.NewSignal(true),
		historyAllBranches:      ui.NewSignal(true),
		gitShowReflog:           ui.NewSignal(false),
		gitLogFilterRef:         ui.NewSignal(""),
		gitTagsOpen:             ui.NewSignal(true),
		gitStashesOpen:          ui.NewSignal(true),
		gitLogWidth:             ui.NewSignal[float32](340),
		compactGitLogWidth:      ui.NewSignal[float32](240),
		gitClosedRefDirs:        map[string]bool{},
		gitRefDirsTick:          ui.NewSignal(0),
		gitChangedFilesOpen:     ui.NewSignal(false), // collapsed by default: the sidebar already lists the files
		gitChangedFilesTree:     ui.NewSignal(false), // flat list by default, matching the historical card
		commitsSig:              ui.NewSignalFunc([]git.Commit(nil), nil),
		gitAnalysisPane:         ui.NewSignal(0),
		gitCheckedCommits:       map[string]bool{},
		gitCheckedTick:          ui.NewSignal(0),
		commitPickerOpen:        ui.NewSignal(false),
		commitPickerQuery:       ui.NewSignal(""),
		commitPickerSel:         map[string]bool{},
		commitPickerTick:        ui.NewSignal(0),
		aiSessions:              map[string]*aiSessionRuntime{},
		activeAISessionID:       ui.NewSignal(""),
		aiViewMode:              ui.NewSignal(aiModeReview),
		historyCombinations:     ui.NewSignal(false),
		aiSessionQuery:          ui.NewSignal(""),
		aiSessionFilter:         ui.NewSignal(0),
		aiTick:                  ui.NewSignal(0),
		pullSelSig:              ui.NewSignal(0),
		mrSelSig:                ui.NewSignal(0),
		histSelSig:              ui.NewSignal(""),

		helpOpen:       ui.NewSignal(false),
		shortcutsQuery: ui.NewSignal(""),
		settingsOpen:   ui.NewSignal(false),
		settingsTab:    ui.NewSignal(0),
		ghTestState:    ui.NewSignal(""),
		glTestState:    ui.NewSignal(""),
		dialogOpen:     ui.NewSignal(false),
		dialogKindSig:  ui.NewSignal(dialogNone),
		dialogQuery:    ui.NewSignal(""),
		dialogErr:      ui.NewSignal(""),
		discardOpen:    ui.NewSignal(false),
		discardComment: ui.NewSignal[*comment](nil),
		unsavedDialog:  ui.NewSignal(false),
		cmdState:       cmdSt,
		finding:        ui.NewSignal(false),
		query:          ui.NewSignal(""),
		matchIdx:       ui.NewSignal(0),
		copiedAtSig:    ui.NewSignal(time.Time{}),
		expandedMD:     ui.NewSignal[*fileState](nil),
		reviewScroll:      ui.NewScrollState(),
		aiReviewScroll:    ui.NewScrollState(),
		walkthroughScroll: ui.NewScrollState(),
		aiStudioScroll:    ui.NewScrollState(),
		planScroll:        ui.NewScrollState(),
		commitScroll:      ui.NewScrollState(),
		filesTreeScroll:   ui.NewScrollState(),
		gitRefsScroll:     ui.NewScrollState(),
		gitHistoryScroll:  ui.NewScrollState(),
		gitReflogScroll:   ui.NewScrollState(),
		pullsListScroll:   ui.NewScrollState(),
		settingsScroll:    ui.NewScrollState(),
		pendingReveal:  ui.NewSignal[*diffLocation](nil),
		compactGitRefs: ui.NewSignal(false),
		themeTick:      ui.NewSignal(0),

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

		sessions:    map[source]*session{},
		closedDirs:  map[string]bool{},
		historyTick: ui.NewSignal(0),
		historySig:  ui.NewSignalFunc([]git.Commit(nil), nil),
		commitTimes: map[string]commitTime{},
		prs:         map[source]*pullState{},
		mrsMap:      map[source]*mrState{},
	}
	w.historyLimit.Store(historyPage)
	if repo != nil {
		w.gh, _ = findGitHubRemote(repo, github.Repo{})
		w.gl, _ = findGitLabRemote(repo, gitlab.Repo{})
		repo.OnCommand = func(git.CmdLogEntry) {
			w.postWork(func() {
				if w.repo != nil {
					w.gitCmdLogSig.Set(w.repo.CommandLog())
				}
			})
		}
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

func (w *window) switchToAI() {
	w.ensureAISessionsLoaded()
	if w.tab.Peek() != 3 {
		w.rememberHistoryReturn()
	}
	w.commitOpen.Set(false)
	w.tab.Set(3)
	w.sidebarShown.Set(true)
	w.bumpAITick()
}

func (w *window) toggleWalkthrough() {
	if w.gitAnalysisPane.Peek() == 2 && w.tab.Peek() != 3 {
		w.gitAnalysisPane.Set(0)
		return
	}
	w.openAIForSource(w.currentTargetSource(), aiModeWalkthrough, false)
}

func (w *window) switchToFiles() {
	w.saveReadingPosition()
	w.gitAnalysisPane.Set(0)
	w.commitOpen.Set(false)
	w.tab.Set(0)
	w.lastNonAITab = 0
	w.sidebarShown.Set(true)
	if w.repo != nil && w.source.kind != sourceWorkingTree && w.source.kind != sourcePlan {
		w.setSource(w.launchWorkTree())
	}
}

func (w *window) setGitLogFilter(ref string) {
	w.compactGitRefs.Set(false)
	w.watchMu.Lock()
	w.gitLogFilterVal = ref
	w.watchMu.Unlock()
	w.gitLogFilterRef.Set(ref)
	w.historyAllBranches.Set(ref == "")
	w.gitShowReflog.Set(false)
	w.historyLimit.Store(historyPage)
	go w.loadHistory()
}

func (w *window) enterGitWorkspace(sub int) {
	w.commitOpen.Set(false)
	w.tab.Set(1)
	w.lastNonAITab = 1
	if sub >= 0 {
		w.gitSubTab.Set(sub)
		w.compactGitRefs.Set(sub == 1)
	}
	w.sidebarShown.Set(true)
	if w.lastGitSource.kind != 0 && w.source != w.lastGitSource {
		w.setSource(w.lastGitSource)
	}
	w.refreshGitWorkflow()
	if w.repo != nil && !w.historyBusy.Load() {
		go w.loadHistory()
	}
}

func (w *window) openSourceInWorkspace(src source) {
	src = normalizeSource(src)
	if src != w.source && w.hasDirtyFiles() {
		w.unsavedAction = func() { w.applySource(src); w.openSourceInWorkspace(src) }
		w.unsavedDialog.Set(true)
		return
	}
	if src.kind == sourceCommits {
		if len(w.gitCheckedCommits) == 0 {
			w.gitSelectionOrigin = w.source
		}
		clear(w.gitCheckedCommits)
		for _, hash := range strings.Split(src.ref, ",") {
			w.gitCheckedCommits[hash] = true
		}
	} else {
		clear(w.gitCheckedCommits)
	}
	w.gitCheckedTick.Update(func(n int) int { return n + 1 })

	w.commitOpen.Set(false)
	w.sidebarShown.Set(true)
	targetTab := w.workspaceTabForSource(src)
	w.tab.Set(targetTab)
	w.lastNonAITab = targetTab
	switch targetTab {
	case 1:
		w.lastGitSource = src
	case 2:
		w.lastPullSource = src
	}
	w.setSource(src)
}

func (w *window) selectedGitCommitHashes() []string {
	var out []string
	seen := map[string]bool{}
	for _, cm := range w.historySig.Peek() {
		if w.gitCheckedCommits[cm.Hash] {
			out = append(out, cm.Hash)
			seen[cm.Hash] = true
		}
	}
	for h, ok := range w.gitCheckedCommits {
		if ok && !seen[h] {
			out = append(out, h)
		}
	}
	return out
}

func (w *window) openCommitsSource(hashes []string) {
	seen := map[string]bool{}
	var uniq []string
	for _, h := range hashes {
		h = strings.TrimSpace(h)
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		uniq = append(uniq, h)
	}
	if len(uniq) == 0 {
		return
	}
	var src source
	if len(uniq) == 1 {
		src = source{kind: sourceCommit, ref: uniq[0]}
	} else {
		slices.Sort(uniq)
		src = source{kind: sourceCommits, ref: strings.Join(uniq, ",")}
	}
	open := func() {
		w.openSourceInWorkspace(src)
		clear(w.gitCheckedCommits)
		for _, hash := range uniq {
			w.gitCheckedCommits[hash] = true
		}
		w.gitCheckedTick.Update(func(n int) int { return n + 1 })
		w.gitAnalysisPane.Set(0)
	}
	if src != w.source && w.hasDirtyFiles() {
		w.unsavedAction = func() { w.applySource(src); open() }
		w.unsavedDialog.Set(true)
		return
	}
	open()
}

func (w *window) switchToGitSubTab(sub int) {
	w.enterGitWorkspace(sub)
}

func (w *window) switchToHistory() {
	w.gitShowReflog.Set(false)
	w.enterGitWorkspace(0)
}

func (w *window) switchToPulls() {
	w.commitOpen.Set(false)
	w.showPulls()
}

func (w *window) switchToGit() {
	w.enterGitWorkspace(-1)
}

func (w *window) switchToGitBranches() {
	w.enterGitWorkspace(1)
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
			if s.ShowWhitespace != old.ShowWhitespace || s.IgnoreWhitespace != old.IgnoreWhitespace || s.SplitStagedUnstaged != old.SplitStagedUnstaged {
				w.refresh()
			}
			if s.Theme != old.Theme || s.CodeTheme != old.CodeTheme {
				w.themeTick.Update(func(n int) int { return n + 1 })
			}
			if s.Language != old.Language {
				mygo.RunOnMain(func() { mygo.App.SetMenu(buildMenu()) })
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
		w.cancelAllAIJobs()
		if w.unwatchCfg != nil {
			w.unwatchCfg()
		}
		if w.watchStop != nil {
			close(w.watchStop)
		}
		for _, off := range w.watchOffs {
			off()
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
	case sourceCommits:
		return fmt.Sprintf("%s · %d commits", name, len(strings.Split(w.source.ref, ",")))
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
	case sourceStash:
		return name + " · " + w.source.ref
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
	src = normalizeSource(src)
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
	w.saveReadingPosition()
	w.pendingAISessionID = ""
	w.pendingAIRun = false
	w.sessions[w.source] = &session{
		comments: slices.Clone(w.comments),
		viewed:   w.viewed,
	}
	w.gitAnalysisPane.Set(0)
	w.source = src
	w.sourceSig.Set(src)
	switch src.kind {
	case sourceCommit, sourceCommits, sourceBranch, sourceRange, sourceStash:
		w.lastGitSource = src
	case sourcePull, sourceMergeRequest:
		w.lastPullSource = src
	}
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
	w.notes = nil
	w.pendingReveal.Set(nil)
	w.tourReturnID = ""
	w.commitsSig.Set(nil)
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
	w.bannerDismissedSig.Set(false)
	w.changedFilesSig.Set(nil)
	if w.win != nil {
		w.win.SetTitle(w.title())
	}
	if w.reviewScroll != nil {
		w.reviewScroll.ScrollTo(0, 0)
	} else if w.reviewEl.Valid() {
		w.reviewEl.ScrollTo(0, 0)
	}
	w.startLoad()
}

func (w *window) refresh() {
	w.loading = true
	w.loadingSig.Set(true)
	w.clearWorktreeNotice()
	w.startLoad()
	if w.repo != nil {
		go w.loadHistory()
		w.refreshGitWorkflow()
	}
}

// reloadChanges reloads after an external change, preserving the
// fileStates (expansion, editor buffers) of files whose diff is
// unchanged. Files with unsaved editor edits are kept as-is and stay
// flagged as stale.
func (w *window) reloadChanges() {
	w.loading = true
	w.loadingSig.Set(true)
	w.clearWorktreeNotice()
	w.startLoadIncremental()
	if w.repo != nil {
		go w.loadHistory()
		w.refreshGitWorkflow()
	}
}

// clearWorktreeNotice resets the external-change banner state.
// Callers that update the baseline partially (saving one file) use
// applySavedFingerprint instead, which keeps the notice when other
// files are still pending.
func (w *window) clearWorktreeNotice() {
	w.dirtyWorktreeSig.Set(false)
	w.bannerDismissedSig.Set(false)
	w.changedFilesSig.Set(nil)
}

func (w *window) dismissWorktreeNotice() {
	w.bannerDismissedSig.Set(true)
}

// joinChangedNames renders up to three paths for the banner summary.
func joinChangedNames(names []string) string {
	n := min(len(names), 3)
	return strings.Join(names[:n], "、")
}

// changedSummaryText is the banner's second line: the pending paths,
// truncated with a localized "+N more" suffix.
func (w *window) changedSummaryText() string {
	names := w.changedFilesSig.Get()
	if len(names) == 0 {
		return ""
	}
	text := w.tf("diff.worktree_changed_files", joinChangedNames(names))
	if extra := len(names) - 3; extra > 0 {
		text += " " + w.tf("diff.worktree_changed_more", extra)
	}
	return text
}

type loadParams struct {
	generation  int
	src         source
	viewed      map[string]string
	oldPRHead   string
	incremental bool
}

func (w *window) snapshotLoadParams() loadParams {
	var oldPRHead string
	if w.pr != nil {
		oldPRHead = w.pr.head
	}
	return loadParams{
		generation: int(w.genA.Add(1)),
		src:        w.source,
		viewed:     maps.Clone(w.viewed),
		oldPRHead:  oldPRHead,
	}
}

func (w *window) startLoad() {
	p := w.snapshotLoadParams()
	go w.loadWith(p)
}

func (w *window) startLoadIncremental() {
	p := w.snapshotLoadParams()
	p.incremental = true
	go w.loadWith(p)
}

func (w *window) load() {
	w.loadWith(w.snapshotLoadParams())
}

func (w *window) loadWith(p loadParams) {
	gen := p.generation
	src := p.src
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

	st := w.settingsSnapshot()
	opts := git.Options{ShowWhitespace: st.ShowWhitespace, IgnoreWhitespace: st.IgnoreWhitespace}
	// postUI, not postWork: status must not jump the publish queue.
	statusKey := "empty.loading_diff"
	if src.kind == sourceWorkingTree {
		statusKey = "empty.loading_worktree"
	}
	w.postUI(func() {
		if int(w.genA.Load()) == gen {
			w.loadStatusSig.Set(w.tPeek(statusKey))
		}
	})
	oldPRHead := p.oldPRHead
	var (
		diffFiles     []*diff.File
		commit        *git.Commit
		multiCommits  []git.Commit
		multiFileRevs map[string][2]string
		base          string
		oldRev        string
		newRev        string
		prStateV      *pullState
		mrStateV      *mrState
		err           error
	)

	switch src.kind {
	case sourceWorkingTree:
		if w.settingsSnapshot().SplitStagedUnstaged {
			diffFiles, err = w.repo.WorkingTreeSplit(opts)
		} else {
			diffFiles, err = w.repo.WorkingTree(opts)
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
	case sourceStash:
		diffFiles, err = w.repo.StashDiff(src.ref, opts)
		oldRev = src.ref + "^1"
		newRev = src.ref
	case sourceCommits:
		hashes := strings.Split(src.ref, ",")
		diffFiles, multiCommits, oldRev, newRev, multiFileRevs, err = w.repo.MultiCommitDiff(hashes, opts)
		if len(multiCommits) == 1 {
			cp := multiCommits[0]
			commit = &cp
		}
	}

	var states []*fileState
	var fp git.Fingerprint
	hasFP := false
	if err == nil {
		w.setHeadHash(w.repo.HeadHash())
		states = w.buildFileStatesWithViewed(diffFiles, src, oldRev, newRev, p.viewed, multiFileRevs)
		// The watcher only tracks these sources; snapshot the baseline
		// here (background) and publish it with the new states below,
		// so the baseline never describes states the UI has not seen.
		if src.kind == sourceWorkingTree || src.kind == sourceBranch {
			if f, ferr := w.repo.StatusFingerprint(); ferr == nil {
				fp, hasFP = f, true
			}
		}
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
		w.commitsSig.Set(multiCommits)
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
				w.toast(w.tf("window.pr_updated", shortHash(prStateV.head)))
			}
		}
		if mrStateV != nil {
			w.mr = mrStateV
			w.mrsMap[src] = mrStateV
			w.pullTick.Update(func(n int) int { return n + 1 })
		}
		var reused map[*fileState]bool
		var stalePaths []string
		if p.incremental {
			states, reused, stalePaths = w.mergeFileStates(states)
		}
		w.files = states
		for _, fs := range w.files {
			if reused[fs] {
				continue
			}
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
		w.ensureAISessionsLoaded()
		w.regroup()
		w.filesSig.Set(states)
		w.pruneComments()
		for _, f := range w.files {
			if f.diffState != nil {
				w.populateAnnotations(f, f.diffState)
				f.diffState.Refresh()
			}
		}
		if hasFP {
			w.finishLoadFingerprint(fp, stalePaths)
		}
		if w.pendingAISessionID != "" {
			id := w.pendingAISessionID
			mode := w.pendingAIMode
			autoRun := w.pendingAIRun
			w.pendingAISessionID = ""
			w.pendingAIRun = false
			if rt := w.aiSessions[id]; rt != nil && rt.session.Source() == src {
				if rt.session.Walkthrough != nil && len(rt.session.Fingerprints) == 0 && len(states) > 0 {
					rt.session.Fingerprints = map[string]string{}
					for _, f := range states {
						if !f.Directory {
							rt.session.Fingerprints[f.Path] = f.Fingerprint
						}
					}
					w.saveAISession(rt)
				}
				w.activeAISessionID.Set(id)
				w.aiViewMode.Set(mode)
				if autoRun && len(states) > 0 {
					if mode == aiModeReview && rt.session.Review == nil && !rt.reviewJob.running {
						w.runSessionReview(rt)
					} else if mode == aiModeWalkthrough && rt.session.Walkthrough == nil && !rt.tourJob.running {
						w.runSessionWalkthrough(rt)
					}
				}
			}
		}
		if w.autoWalkthrough {
			w.autoWalkthrough = false
			if len(states) > 0 {
				w.openAIForSource(src, aiModeWalkthrough, true)
			}
		}
		w.bumpAITick()
		if w.win != nil {
			w.win.SetTitle(w.title())
		}
		w.branch = w.repo.Branch()
		w.branchSig.Set(w.branch)
	})
}

func (w *window) buildFileStates(files []*diff.File, src source, oldRev, newRev string) []*fileState {
	return w.buildFileStatesWithViewed(files, src, oldRev, newRev, w.viewed, nil)
}

func (w *window) buildFileStatesWithViewed(files []*diff.File, src source, oldRev, newRev string, viewed map[string]string, fileRevs map[string][2]string) []*fileState {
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
			collapsed:     ui.NewSignal(initialCollapsedWithViewed(f, viewed)),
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
			case sourceCommits:
				if oldRev != "" || newRev != "" {
					if f.Status != diff.Added {
						oldB = readRev(oldRev, f.OldPath)
					}
					if f.Status != diff.Deleted {
						newB = readRev(newRev, f.Path)
					}
				} else if rv, ok := fileRevs[f.Path]; ok && rv[1] != "" {
					if f.Status != diff.Added {
						oldB = readRev(rv[0], f.OldPath)
					}
					if f.Status != diff.Deleted {
						newB = readRev(rv[1], f.Path)
					}
				} else {
					oTxt, nTxt := synthesizeHunkTexts(f)
					oldB, newB = []byte(oTxt), []byte(nTxt)
				}
			case sourceStash:
				if f.Status != diff.Added && f.Status != diff.Untracked {
					oldB = readRev(oldRev, f.OldPath)
				}
				if f.Status != diff.Deleted {
					newB = readRev(newRev, f.Path)
					if newB == nil && src.ref != "" {
						newB = readRev(src.ref+"^3", f.Path)
					}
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
			if isMarkdownPath(f.Path) && (f.Status == diff.Added || f.Status == diff.Untracked) && len(newB) > 128*1024 {
				fs.previewMD.Set(false)
			}
		} else if isImagePath(f.Path) {
			imgOld := oldRevOrHead(src, oldRev)
			if imgOld == "HEAD" && fileRevs != nil {
				if rv, ok := fileRevs[f.Path]; ok && rv[0] != "" {
					imgOld = rv[0]
				}
			}
			if f.Status != diff.Added && f.Status != diff.Untracked {
				oldB = readRev(imgOld, f.OldPath)
			}
			if f.Status != diff.Deleted {
				if newRev != "" {
					newB = readRev(newRev, f.Path)
				} else if rv, ok := fileRevs[f.Path]; ok && rv[1] != "" {
					newB = readRev(rv[1], f.Path)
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

func synthesizeHunkTexts(f *diff.File) (string, string) {
	var oldB, newB strings.Builder
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			switch l.Kind {
			case diff.Context:
				oldB.WriteString(l.Text)
				oldB.WriteByte('\n')
				newB.WriteString(l.Text)
				newB.WriteByte('\n')
			case diff.Del:
				oldB.WriteString(l.Text)
				oldB.WriteByte('\n')
			case diff.Add:
				newB.WriteString(l.Text)
				newB.WriteByte('\n')
			}
		}
	}
	return oldB.String(), newB.String()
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
	case sourceStash:
		if f.Status != diff.Added && f.Status != diff.Untracked {
			oldB = readRev(oldRev, f.OldPath)
		}
		if f.Status != diff.Deleted {
			newB = readRev(newRev, f.Path)
			if newB == nil && src.ref != "" {
				newB = readRev(src.ref+"^3", f.Path)
			}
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

func initialCollapsedWithViewed(f *diff.File, viewed map[string]string) bool {
	if f.Directory || f.Generated || f.TooLarge {
		return true
	}
	return viewed != nil && viewed[f.Path] != "" && viewed[f.Path] == f.Fingerprint
}

func (w *window) getSig() string {
	w.watchMu.Lock()
	defer w.watchMu.Unlock()
	return w.sig
}

// baselineRecords returns a copy of the records the UI currently
// reflects, so the watcher can list what changed since.
func (w *window) baselineRecords() map[string]string {
	w.watchMu.Lock()
	defer w.watchMu.Unlock()
	return maps.Clone(w.baseline)
}

func (w *window) setBaseline(sig string, records map[string]string) {
	w.watchMu.Lock()
	w.sig = sig
	w.baseline = maps.Clone(records)
	w.watchMu.Unlock()
}

// finishLoadFingerprint publishes the baseline captured during a
// load. Stale paths (externally changed files kept because the user
// has unsaved edits in them) keep their old record, so the watcher
// reports them again and the banner stays up for them.
func (w *window) finishLoadFingerprint(fp git.Fingerprint, stalePaths []string) {
	if len(stalePaths) == 0 {
		w.setBaseline(fp.Signature, fp.Records)
		return
	}
	eff := maps.Clone(fp.Records)
	if eff == nil {
		eff = map[string]string{}
	}
	for _, p := range stalePaths {
		if rec, ok := w.baselineRecords()[p]; ok {
			eff[p] = rec
		} else {
			delete(eff, p)
		}
	}
	w.setBaseline("", eff)
	w.setChangedFiles(git.DiffFingerprints(eff, fp.Records))
	w.dirtyWorktreeSig.Set(true)
}

// setChangedFiles records the pending paths for the banner. A changed
// list un-dismisses the banner; the same list keeps it dismissed.
func (w *window) setChangedFiles(changed []string) {
	if !slices.Equal(changed, w.changedFilesSig.Peek()) {
		w.changedFilesSig.Set(changed)
		w.bannerDismissedSig.Set(false)
	}
}

// noteExternalChange flags an external fingerprint as pending.
// Runs on the watcher goroutine; signal updates go through postUI.
func (w *window) noteExternalChange(fp git.Fingerprint) {
	w.postUI(func() {
		w.setChangedFiles(git.DiffFingerprints(w.baselineRecords(), fp.Records))
		w.dirtyWorktreeSig.Set(true)
	})
}

// applySavedFingerprint folds a just-saved file into the baseline
// without swallowing other externally changed files. It returns the
// paths still pending after the save. UI thread only.
func (w *window) applySavedFingerprint(fp git.Fingerprint, path string) []string {
	records := w.baselineRecords()
	if records == nil {
		records = map[string]string{}
	}
	if rec, ok := fp.Records[path]; ok {
		records[path] = rec
	} else {
		delete(records, path)
	}
	pending := git.DiffFingerprints(records, fp.Records)
	if len(pending) == 0 {
		w.setBaseline(fp.Signature, fp.Records)
	} else {
		w.setBaseline("", records)
	}
	return pending
}

// mergeFileStates folds freshly loaded states into the current ones
// for an external-change reload: files whose fingerprint is unchanged
// keep their existing fileState (expansion, editor buffer, scroll
// anchors in the editor), changed files keep their expansion state,
// and changed files with unsaved edits are kept verbatim and reported
// as stale. Returns the merged states, the reused set, and stale paths.
func (w *window) mergeFileStates(fresh []*fileState) ([]*fileState, map[*fileState]bool, []string) {
	oldByKey := make(map[string]*fileState, len(w.files))
	for _, f := range w.files {
		oldByKey[f.key()] = f
	}
	reused := map[*fileState]bool{}
	var stale []string
	out := make([]*fileState, 0, len(fresh))
	for _, fs := range fresh {
		old := oldByKey[fs.key()]
		if old == nil {
			out = append(out, fs)
			continue
		}
		if fs.Fingerprint != "" && old.Fingerprint == fs.Fingerprint {
			out = append(out, old)
			reused[old] = true
			continue
		}
		if old.dirty != nil && old.dirty.Peek() {
			// Never clobber unsaved edits with an external reload.
			out = append(out, old)
			reused[old] = true
			stale = append(stale, fs.Path)
			continue
		}
		if old.collapsed != nil && fs.collapsed != nil {
			fs.collapsed.Set(old.collapsed.Peek())
		}
		if old.previewMD != nil && fs.previewMD != nil {
			fs.previewMD.Set(old.previewMD.Peek())
		}
		fs.expandedUnchanged = old.expandedUnchanged
		out = append(out, fs)
	}
	return out, reused, stale
}

func (w *window) getHeadHash() string {
	w.watchMu.Lock()
	defer w.watchMu.Unlock()
	return w.headHash
}

func (w *window) setHeadHash(v string) {
	w.watchMu.Lock()
	w.headHash = v
	w.watchMu.Unlock()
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

func (w *window) setGroupViewed(members []int, v bool) {
	if w.viewed == nil {
		w.viewed = map[string]string{}
	}
	changed := false
	for _, fi := range members {
		if fi < 0 || fi >= len(w.files) {
			continue
		}
		f := w.files[fi]
		if f == nil || f.File == nil || f.Directory {
			continue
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
		changed = true
	}
	if changed {
		w.viewedTick.Update(func(n int) int { return n + 1 })
	}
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

// toastErr reports a failed operation: the localized summary of what went
// wrong, with the underlying error appended as the detail. Every failure
// toast goes through here, so the wording and the detail policy live in one
// place.
func (w *window) toastErr(key string, err error) {
	if err == nil {
		return
	}
	w.toast(w.tf(key, err.Error()))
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
		w.toastErr("diff.save_failed", err)
		return
	}
	nb.MarkSaved()
	if f.savedTick != nil {
		f.savedTick.Update(func(n int) int { return n + 1 })
	}
	f.newText = text
	f.newLines = splitLines(text)
	if fp, err := w.repo.StatusFingerprint(); err == nil {
		pending := w.applySavedFingerprint(fp, f.Path)
		if len(pending) == 0 {
			w.clearWorktreeNotice()
		} else {
			w.setChangedFiles(pending)
			w.dirtyWorktreeSig.Set(true)
		}
	}
	w.toast(w.tf("diff.saved_file", f.Path))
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
	repo := w.repo
	p := f.Path
	go func() {
		err := repo.StageFile(p)
		w.postUI(func() {
			if err != nil {
				w.toastErr("diff.stage_failed", err)
				return
			}
			if c := ui.Current(); c != nil {
				c.ToastAction(w.tf("diff.staged_file", p), w.tPeek("diff.undo"), func() {
					go func() {
						_ = repo.UnstageFile(p)
						w.postUI(func() { w.refresh() })
					}()
				})
			}
			w.refresh()
		})
	}()
}

func (w *window) unstageFile(f *fileState) {
	if w.repo == nil || f == nil {
		return
	}
	repo := w.repo
	p := f.Path
	go func() {
		err := repo.UnstageFile(p)
		w.postUI(func() {
			if err != nil {
				w.toastErr("diff.unstage_failed", err)
				return
			}
			if c := ui.Current(); c != nil {
				c.ToastAction(w.tf("diff.unstaged_file", p), w.tPeek("diff.undo"), func() {
					go func() {
						_ = repo.StageFile(p)
						w.postUI(func() { w.refresh() })
					}()
				})
			}
			w.refresh()
		})
	}()
}

// watchInterval is how long the watcher waits between checks. It
// polls eagerly only while the window is focused and no external
// change is already waiting on the user; otherwise it backs off so
// a background or minimized window costs almost nothing.
func watchInterval(focused, bannerShown bool) time.Duration {
	switch {
	case !focused:
		return 30 * time.Second
	case bannerShown:
		return 10 * time.Second
	default:
		return 2 * time.Second
	}
}

func (w *window) startWatch() {
	if w.repo == nil {
		return
	}
	stop := make(chan struct{})
	w.watchStop = stop
	checkNow := make(chan struct{}, 1)
	w.watchFocused.Store(true)
	if w.win != nil {
		offFocus := w.win.OnFocus(func() {
			w.watchFocused.Store(true)
			select {
			case checkNow <- struct{}{}:
			default:
			}
		})
		offBlur := w.win.OnBlur(func() {
			w.watchFocused.Store(false)
		})
		w.watchOffs = []func(){offFocus, offBlur}
	}
	go func() {
		timer := time.NewTimer(watchInterval(true, false))
		defer timer.Stop()
		reset := func() {
			d := watchInterval(w.watchFocused.Load(), w.dirtyWorktreeSig.Peek())
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(d)
		}
		for {
			select {
			case <-stop:
				return
			case <-checkNow:
				w.watchCheck()
				reset()
			case <-timer.C:
				w.watchCheck()
				reset()
			}
		}
	}()
}

// watchCheck runs one watcher pass on the watcher goroutine: HEAD
// moves reload live sources (unless the user has unsaved edits) and
// refresh branch/history metadata for every source, so a checkout
// made outside the app is visible even while reviewing an immutable
// commit; other external changes to a live source only raise the
// banner. A fingerprint error is not a change: the pass is skipped
// and the baseline is left alone.
func (w *window) watchCheck() {
	if w.repo == nil {
		return
	}
	kind := w.sourceSig.Peek().kind
	live := kind == sourceWorkingTree || kind == sourceBranch
	// Before the first load publishes, both markers are empty; there
	// is no baseline to compare against yet.
	if w.getSig() == "" && w.getHeadHash() == "" {
		return
	}
	head := w.repo.HeadHash()
	branch := w.repo.Branch()
	headMoved := head != "" && head != w.getHeadHash()
	branchMoved := branch != "" && w.branchSig != nil && branch != w.branchSig.Peek()
	if headMoved || branchMoved {
		if head != "" {
			w.setHeadHash(head)
		}
		go w.loadHistory()
		var fp git.Fingerprint
		var ferr error
		if live {
			fp, ferr = w.repo.StatusFingerprint()
		}
		w.postUI(func() {
			if branch != "" {
				w.branch = branch
				w.branchSig.Set(branch)
			}
			w.bumpAITick()
			if !live {
				// Reviewed commits/ranges are immutable snapshots:
				// only the branch and history metadata move.
				w.refreshGitWorkflow()
				return
			}
			if !w.hasDirtyFiles() {
				w.reloadChanges()
			} else if ferr == nil {
				w.noteExternalChange(fp)
				w.refreshGitWorkflow()
			} else {
				w.dirtyWorktreeSig.Set(true)
				w.refreshGitWorkflow()
			}
		})
		return
	}
	if !live {
		return
	}
	fp, ferr := w.repo.StatusFingerprint()
	if ferr == nil && fp.Signature != "" && fp.Signature != w.getSig() {
		w.noteExternalChange(fp)
	}
}

func (w *window) loadHistory() {
	if w.repo == nil {
		return
	}
	gen := w.historyGen.Add(1)
	w.historyBusy.Store(true)
	limit := int(w.historyLimit.Load())
	var commits []git.Commit
	var err error
	w.watchMu.Lock()
	ref := w.gitLogFilterVal
	w.watchMu.Unlock()
	if ref == "HEAD" {
		commits, err = w.repo.Log(0, limit+1)
	} else {
		commits, err = w.repo.LogRef(ref, 0, limit+1)
	}
	more := false
	if err == nil && len(commits) > limit {
		more = true
		commits = commits[:limit]
	}
	w.postWork(func() {
		if w.historyGen.Load() != gen {
			return
		}
		w.historyBusy.Store(false)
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

type diffLocation struct {
	file *fileState
	side editor.DiffSide
	line int
}

func (w *window) jumpToFileLine(path string, line int) {
	for _, file := range w.files {
		if file.Path == path {
			w.revealFileLocation(file, sideNew, line)
			return
		}
	}
}

func (w *window) revealFileLocation(file *fileState, sd side, line int) {
	idx := slices.Index(w.files, file)
	if idx < 0 {
		return
	}
	if w.gitAnalysisPane.Peek() == 1 {
		w.saveReadingPosition()
	}
	if w.gitAnalysisPane.Peek() == 2 {
		w.tourReturnID = w.activeAISessionID.Peek()
	}
	w.gitAnalysisPane.Set(0)
	w.expandedMD.Set(nil)
	if !fuzzyMatch(file.Path, strings.TrimSpace(w.filter.Peek())) {
		w.filter.Set("")
	}
	if w.finding.Peek() && !w.fileVisible(idx) {
		w.finding.Set(false)
	}
	file.collapsed.Set(false)
	w.currentFile.Set(idx)
	w.treeSel.Set("f:" + file.key())
	loc := &diffLocation{file: file, line: line, side: editor.DiffNew}
	if sd == sideOld {
		loc.side = editor.DiffOld
	}
	if line > 0 && file.diffState != nil {
		file.previewMD.Set(false)
		near := slices.ContainsFunc(file.Hunks, func(h diff.Hunk) bool {
			start, count := h.NewStart, h.NewLines
			if sd == sideOld {
				start, count = h.OldStart, h.OldLines
			}
			return line >= start-3 && line < start+count+3
		})
		if !near {
			file.expandedUnchanged = true
			file.diffState.ExpandAll()
		}
		file.diffState.SetSelectedLines(editor.DiffLineRange{Side: loc.side, Start: line - 1, End: line - 1}, true)
	}
	w.pendingReveal.Set(loc)
}

// 切换面板、展开文件与取消筛选都会重建卡片。等差异视图完成布局，再按实际代码区位置滚动。
func (w *window) scrollToPendingLocation(view ui.Element) {
	ui.Dynamic(func() {
		loc := w.pendingReveal.Get()
		if loc == nil {
			return
		}
		size := view.Size()
		ui.Watch(size.Get, func(current, _ ui.Size) {
			if current.Height == 0 || w.pendingReveal.Peek() != loc {
				return
			}
			file := loc.file
			if file.cardEl.Valid() {
				y := file.cardEl.Bounds().Y - 12
				if loc.line > 0 && file.diffState != nil && file.diffEl.Valid() {
					y = file.diffEl.Bounds().Y + float32(file.diffState.LineTop(loc.side, loc.line-1)) - 60
				}
				w.reviewScroll.ScrollTo(0, max(0, w.reviewScroll.Y()+y-view.Bounds().Y))
			}
			w.pendingReveal.Set(nil)
		})
	})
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
	return relativeTimeLang(t, now, "en")
}

func relativeTimeLang(t time.Time, now time.Time, lang string) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	if lang == "zh-CN" {
		switch {
		case d < time.Minute:
			return "刚刚"
		case d < time.Hour:
			return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
		case d < 24*time.Hour:
			return fmt.Sprintf("%d 小时前", int(d.Hours()))
		case d < 30*24*time.Hour:
			return fmt.Sprintf("%d 天前", int(d.Hours()/24))
		default:
			return t.Format("2006-01-02")
		}
	}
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

func (w *window) formatRelativeTime(t time.Time) string {
	lang := activeLang(cfg.Get())
	if w.settingsSig != nil {
		lang = activeLang(w.settingsSig.Get())
	}
	return relativeTimeLang(t, timeNow(), lang)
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
			mygo.Dialog.Error(tr(cfg.Get(), "dialog.export_failed"), err.Error())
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
