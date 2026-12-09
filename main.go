package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/godiff/internal/github"
	"github.com/egoist/godiff/internal/gitlab"
	"github.com/egoist/godiff/internal/share"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const usage = `Usage: godiff [<commit> | <branch> | <a..b> | <pr/mr> | <plan.md>] [<path>]

Review the uncommitted changes of the Git repository at <path> (default:
the current directory), a commit, a branch comparison, an a..b / a...b range,
a GitHub Pull Request, a GitLab Merge Request, or a Markdown plan file.

Options:
  --commit <ref>     review a commit
  --branch <ref>     compare the work tree with a branch
  --range <a..b>     compare a commit range (a..b or a...b)
  --pr <number>      review a GitHub pull request
  --mr <number>      review a GitLab merge request
  --plan <file.md>   review a Markdown plan file
  --agent <name>     use a specific AI agent (claude, codex, opencode, pi, agy)
  -w, --walkthrough  open in AI Walkthrough mode
  --share [out.html] export a standalone HTML diff/walkthrough and exit
  --cwd <dir>        the directory relative paths start from
  --completions <shell>
                     print bash, fish or zsh completions and exit
  --walkthrough-guide
                     print the walkthrough authoring guide and exit
  --walkthrough-file <path>
                     open an authored walkthrough JSON file
  --walkthrough-session <id>
                     agent session id for --walkthrough-file
  -h, --help         show this help
`

type request struct {
	dir                string
	src                source
	walkthrough        bool
	agent              string
	share              bool
	shareOut           string
	completions        string
	guide              bool
	walkthroughFile    string
	walkthroughSession string
}

var commitLike = regexp.MustCompile(`^([0-9a-fA-F]{4,64}|(HEAD|@)([~^][0-9]*)*|.*[~^].*|.*@\{.*\})$`)

func parseArgs(args []string, dir string) (request, error) {
	req := request{dir: dir}
	var refs []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			return req, errHelp
		case a == "-w" || a == "--walkthrough":
			req.walkthrough = true
		case a == "--agent":
			if i+1 >= len(args) {
				return req, fmt.Errorf("--agent needs a name")
			}
			i++
			req.agent = strings.TrimSpace(args[i])
		case strings.HasPrefix(a, "--agent="):
			req.agent = strings.TrimSpace(strings.TrimPrefix(a, "--agent="))
		case a == "--completions":
			if i+1 >= len(args) {
				return req, fmt.Errorf("--completions needs a shell (bash, fish or zsh)")
			}
			i++
			req.completions = strings.TrimSpace(args[i])
		case strings.HasPrefix(a, "--completions="):
			req.completions = strings.TrimSpace(strings.TrimPrefix(a, "--completions="))
		case a == "--walkthrough-guide":
			req.guide = true
		case a == "--walkthrough-file":
			if i+1 >= len(args) {
				return req, fmt.Errorf("--walkthrough-file needs a file path")
			}
			i++
			req.walkthroughFile = resolve(dir, args[i])
			req.walkthrough = true
		case strings.HasPrefix(a, "--walkthrough-file="):
			req.walkthroughFile = resolve(dir, strings.TrimPrefix(a, "--walkthrough-file="))
			req.walkthrough = true
		case a == "--walkthrough-session":
			if i+1 >= len(args) {
				return req, fmt.Errorf("--walkthrough-session needs an id")
			}
			i++
			req.walkthroughSession = strings.TrimSpace(args[i])
		case strings.HasPrefix(a, "--walkthrough-session="):
			req.walkthroughSession = strings.TrimSpace(strings.TrimPrefix(a, "--walkthrough-session="))
		case a == "--share":
			req.share = true
			if i+1 < len(args) && strings.HasSuffix(strings.ToLower(args[i+1]), ".html") {
				i++
				req.shareOut = resolve(dir, args[i])
			}
		case strings.HasPrefix(a, "--share="):
			req.share = true
			req.shareOut = resolve(dir, strings.TrimPrefix(a, "--share="))
		case a == "--plan":
			if i+1 >= len(args) {
				return req, fmt.Errorf("--plan needs a file path")
			}
			i++
			req.src = source{kind: sourcePlan, ref: resolve(dir, args[i])}
		case a == "--range":
			if i+1 >= len(args) {
				return req, fmt.Errorf("--range needs a..b or a...b")
			}
			i++
			req.src = source{kind: sourceRange, ref: args[i]}
		case a == "--pr":
			if i+1 >= len(args) {
				return req, fmt.Errorf("--pr needs a pull request")
			}
			i++
			req.src = source{kind: sourcePull, ref: args[i]}
		case a == "--mr":
			if i+1 >= len(args) {
				return req, fmt.Errorf("--mr needs a merge request")
			}
			i++
			req.src = source{kind: sourceMergeRequest, ref: args[i]}
		case a == "pr" && i+1 < len(args):
			i++
			req.src = source{kind: sourcePull, ref: args[i]}
		case a == "mr" && i+1 < len(args):
			i++
			req.src = source{kind: sourceMergeRequest, ref: args[i]}
		case isPullArg(a):
			req.src = source{kind: sourcePull, ref: a}
		case isMergeArg(a):
			req.src = source{kind: sourceMergeRequest, ref: a}
		case a == "--commit" || a == "--branch":
			if i+1 >= len(args) {
				return req, fmt.Errorf("%s needs a revision", a)
			}
			i++
			kind := sourceCommit
			if a == "--branch" {
				kind = sourceBranch
			}
			req.src = source{kind: kind, ref: args[i]}
		case strings.HasPrefix(a, "-psn_"), a == "":
		case strings.HasPrefix(a, "-"):
			return req, fmt.Errorf("unknown option %s", a)
		case strings.HasPrefix(a, "/") || strings.HasPrefix(a, "./") || strings.HasPrefix(a, "../") || strings.HasPrefix(a, "~"):
			p := resolve(dir, a)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() && isMarkdownPath(p) && req.src.kind == sourceWorkingTree {
				req.src = source{kind: sourcePlan, ref: p}
			} else {
				req.dir = p
			}
		default:
			refs = append(refs, a)
		}
	}

	for _, a := range refs {
		p := resolve(dir, a)
		if fi, err := os.Stat(p); err == nil {
			if fi.IsDir() && !commitLike.MatchString(a) {
				req.dir = p
				continue
			}
			if !fi.IsDir() && isMarkdownPath(p) && req.src.kind == sourceWorkingTree {
				req.src = source{kind: sourcePlan, ref: p}
				continue
			}
		}
		if req.src.kind != sourceWorkingTree {
			return req, fmt.Errorf("unexpected argument %s", a)
		}
		if _, _, _, ok := git.ParseRange(a); ok {
			req.src = source{kind: sourceRange, ref: a}
			continue
		}
		req.src = source{kind: sourceBranch, ref: a}
	}

	if req.src.kind == sourcePull {
		if repo, err := git.Open(req.dir); err == nil {
			ref, err := resolvePull(repo, req.src.ref)
			if err != nil {
				return req, err
			}
			req.src.ref = ref
		}
	}
	if req.src.kind == sourceMergeRequest {
		if repo, err := git.Open(req.dir); err == nil {
			ref, err := resolveMergeRequest(repo, req.src.ref)
			if err != nil {
				return req, err
			}
			req.src.ref = ref
		}
	}
	if req.src.kind == sourceBranch && req.src.ref != "" {
		if repo, err := git.Open(req.dir); err == nil {
			_, local := repo.Git("show-ref", "--verify", "--quiet", "refs/heads/"+req.src.ref)
			_, remote := repo.Git("show-ref", "--verify", "--quiet", "refs/remotes/"+req.src.ref)
			if local != nil && remote != nil {
				if _, err := repo.Resolve(req.src.ref); err == nil {
					req.src.kind = sourceCommit
				} else {
					return req, fmt.Errorf("%q is neither a branch nor a commit of this repository", req.src.ref)
				}
			}
		}
	}
	return req, nil
}

var errHelp = fmt.Errorf("help")

func isPullArg(a string) bool {
	_, _, ok := github.ParsePull(a)
	return ok
}

func isMergeArg(a string) bool {
	_, _, ok := gitlab.ParseMergeRequest(a)
	return ok
}

func resolve(dir, p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(dir, p)
}

var (
	welcomeMu  sync.Mutex
	welcomeWin *mygo.Window
	launched   atomic.Bool
)

func noWindows() bool {
	windowsMu.Lock()
	n := len(windows)
	windowsMu.Unlock()
	welcomeMu.Lock()
	defer welcomeMu.Unlock()
	return n == 0 && (welcomeWin == nil || welcomeWin.IsDestroyed())
}

type welcome struct{ err error }

func (v *welcome) view() {
	st := cfg.Get()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(14), s.Padding(28)).Children(func() {
		ui.Icon(iconFileDiff).Style(s.Width(40), s.Height(40), s.TextColor(s.Palette.Accent))
		ui.Text("Godiff").Style(s.FontSize(fontTitle), s.FontWeight(s.Bold))
		if v.err != nil {
			ui.Text(v.err.Error()).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
		} else {
			ui.Text(tr(st, "welcome.subtitle")).Style(s.FontSize(fontSubhead), s.TextColor(s.Palette.TextMuted))
		}
		if v.err == nil {
			ui.Text(tr(st, "welcome.features")).Style(s.FontSize(fontBody), s.TextColor(s.Palette.TextMuted))
		}
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.PrimaryButton(tr(st, "welcome.open_repo")).OnClick(openFolder)
			ui.Button(tr(st, "welcome.open_plan")).OnClick(func() {
				go func() {
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: tr(st, "palette.open_plan")})
					if err != nil || len(paths) == 0 {
						return
					}
					_ = openWindow("", source{kind: sourcePlan, ref: paths[0]})
					closeWelcome()
				}()
			})
		})
		recents := state.recent()
		if len(recents) > 5 {
			recents = recents[:5]
		}
		if len(recents) > 0 {
			ui.Column().Style(s.Gap(2), s.Width(s.Fill), s.MaxWidth(420), s.PaddingTop(6)).Children(func() {
				ui.Text(tr(st, "welcome.recent")).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
				for _, r := range recents {
					if r == "" {
						continue
					}
					root := r
					ui.ButtonBase().Label(root).Style(s.Width(s.Fill), s.Padding(7, 10), s.Radius(radiusMd), s.Align(s.Start), s.Hover(s.Background(s.Palette.SurfaceHover))).OnClick(func() {
						closeWelcome()
						go openRecent(root)
					}).Children(func() {
						ui.Column().Style(s.Gap(1), s.MinWidth(0)).Children(func() {
							ui.Text(filepath.Base(root)).Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.SingleLine(true))
							ui.Text(abbreviateHome(root)).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						})
					})
				}
			})
		}
		ui.Text(tr(st, "welcome.hints")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
	})
}

func showWelcome(err error) {
	welcomeMu.Lock()
	defer welcomeMu.Unlock()
	if welcomeWin != nil && !welcomeWin.IsDestroyed() {
		welcomeWin.Show()
		welcomeWin.Focus()
		return
	}
	v := &welcome{err: err}
	welcomeWin = mygo.NewWindow(mygo.WindowOptions{
		Title:         "Godiff",
		Width:         640,
		Height:        500,
		MinWidth:      480,
		MinHeight:     320,
		TitleBarStyle: mygo.TitleBarHiddenInset,
		Content:       ui.View(v.view),
	})
}

func closeWelcome() {
	welcomeMu.Lock()
	defer welcomeMu.Unlock()
	if welcomeWin != nil && !welcomeWin.IsDestroyed() {
		welcomeWin.Close()
	}
	welcomeWin = nil
}

func openWindow(dir string, src source) error {
	return openWindowWithOpts(dir, src, false, "", "", "")
}

func openWindowWithOpts(dir string, src source, walkthrough bool, agentName, walkthroughFile, walkthroughSession string) error {
	var repo *git.Repo
	if src.kind != sourcePlan {
		var err error
		repo, err = git.Open(dir)
		if err != nil {
			return err
		}
		noteRecent(repo.Root)
	}
	mygo.RunOnMain(func() {
		w := newWindow(repo, src)
		w.agentOverride = agentName
		if walkthrough {
			w.tab.Set(3)
			w.aiViewMode.Set(aiModeWalkthrough)
			w.autoWalkthrough = true
		}
		if walkthroughFile != "" {
			w.applyAuthoredWalkthrough(walkthroughFile, walkthroughSession)
		}
		w.open()
	})
	return nil
}

func open(req request, fromUser bool) {
	if !fromUser {
		if recent := state.recent(); len(recent) > 0 && openWindow(recent[0], source{}) == nil {
			return
		}
	}
	if err := openWindowWithOpts(req.dir, req.src, req.walkthrough, req.agent, req.walkthroughFile, req.walkthroughSession); err != nil {
		showWelcome(err)
	}
}

func openConfig() {
	p := cfg.ensure()
	go openEditor(cfg.Get().EditorCommand, "", p, 1)
}

func abbreviateHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return p
}

func watchMainThread() {
	for range time.Tick(500 * time.Millisecond) {
		start := time.Now()
		mygo.RunOnMain(func() {
			if d := time.Since(start); d > 30*time.Millisecond {
				log.Printf("main thread stall: %v", d)
			}
		})
	}
}

func (w *window) writeShareHTML(dst string) error {
	var diffFiles []*diff.File
	for _, f := range w.files {
		diffFiles = append(diffFiles, f.File)
	}
	var comments []share.Comment
	for _, cm := range w.comments {
		if cm.pending() {
			comments = append(comments, share.Comment{
				Path:  cm.path,
				Label: cm.label(),
				Text:  cm.currentText(),
			})
		}
	}
	var wt *agent.Walkthrough
	if rt := w.preferredRecord(w.source, aiModeWalkthrough); rt != nil && rt.session != nil {
		wt = rt.session.Walkthrough
	}
	htmlBytes, err := share.RenderHTML(share.ExportOptions{
		Title:       w.title(),
		Branch:      w.branch,
		Files:       diffFiles,
		Comments:    comments,
		Analysis:    w.analysisResult(),
		Walkthrough: wt,
		DiffStyle:   w.settingsSnapshot().DiffStyle,
	})
	if err != nil {
		return err
	}
	return os.WriteFile(dst, htmlBytes, 0o644)
}

func runShareCLI(req request) error {
	var repo *git.Repo
	if req.src.kind != sourcePlan {
		var err error
		repo, err = git.Open(req.dir)
		if err != nil {
			return err
		}
	}
	w := newWindow(repo, req.src)
	w.load()
	if w.loadErr != nil {
		return w.loadErr
	}
	out := req.shareOut
	if out == "" {
		out = fmt.Sprintf("godiff-share-%s.html", time.Now().Format("20060102-150405"))
	}
	if err := w.writeShareHTML(out); err != nil {
		return err
	}
	fmt.Println(out)
	return nil
}

func main() {
	wd, _ := os.Getwd()
	args, dir := takeCwd(os.Args[1:], wd)
	req, err := parseArgs(args, dir)
	if err == errHelp {
		fmt.Print(usage)
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "godiff:", err)
		os.Exit(2)
	}
	if req.guide {
		fmt.Print(agent.WalkthroughGuide())
		return
	}
	if req.completions != "" {
		script, err := completionsScript(req.completions)
		if err != nil {
			fmt.Fprintln(os.Stderr, "godiff:", err)
			os.Exit(2)
		}
		fmt.Print(script)
		return
	}
	if req.share {
		if err := runShareCLI(req); err != nil {
			fmt.Fprintln(os.Stderr, "godiff:", err)
			os.Exit(1)
		}
		return
	}

	fromUser := len(args) > 0 || dir != wd || (wd != "/" && wd != "" && os.Getenv("MYGO_ENV") != "development")

	name := "Godiff"
	if n := os.Getenv("GODIFF_NAME"); n != "" {
		name = n
	}
	mygo.App.SetName(name)
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		if len(args) > 0 {
			args = args[1:]
		}
		args, workingDir = takeCwd(args, workingDir)
		req, err := parseArgs(args, workingDir)
		if err != nil {
			go mygo.Dialog.Error("Godiff", err.Error())
			return
		}
		go open(req, true)
	})
	mygo.App.OnOpenFile(func(path string) {
		go open(request{dir: path}, true)
	})
	state.open()
	detectAgents = true
	applyTheme(cfg.Get())
	mygo.App.SetMenu(buildMenu())
	cfg.OnChange(func(s Settings) {
		mygo.RunOnMain(func() {
			syncMenu(s)
			applyTheme(s)
		})
	})
	mygo.App.OnWindowAllClosed(func() {
		if runtime.GOOS != "darwin" {
			mygo.App.Quit()
		}
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows && launched.Load() && noWindows() {
			go open(request{dir: wd}, false)
		}
	})
	if path := os.Getenv("GODIFF_CPUPROFILE"); path != "" {
		if f, err := os.Create(path); err == nil {
			pprof.StartCPUProfile(f)
			mygo.App.OnQuit(func() {
				pprof.StopCPUProfile()
				f.Close()
			})
		}
	}
	if path := os.Getenv("GODIFF_STARTUP_PROFILE"); path != "" {
		if f, err := os.Create(path); err == nil {
			pprof.StartCPUProfile(f)
			go func() {
				time.Sleep(3 * time.Second)
				pprof.StopCPUProfile()
				f.Close()
			}()
		}
	}
	debugFrames := os.Getenv("GODIFF_DEBUG") != ""
	mygo.App.WhenReady(func() {
		if debugFrames {
			go watchMainThread()
		}
		cfg.watch()
		go func() {
			open(req, fromUser)
			launched.Store(true)
		}()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
