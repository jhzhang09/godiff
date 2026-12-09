package main

import (
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/mygo/ui"
)

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "godiff-config")
	// 所有测试记录写入临时目录，避免读取或修改真实分析历史。
	_ = os.Setenv("XDG_CONFIG_HOME", dir)
	_ = os.Unsetenv("GODIFF_CONFIG_DIR")
	cfg.path = filepath.Join(dir, "godiff.jsonc")
	cfg.settings = defaultSettings()
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.com", "GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func writeFile(t *testing.T, dir, path, content string) {
	t.Helper()
	full := filepath.Join(dir, path)
	os.MkdirAll(filepath.Dir(full), 0o755)
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const mainGo = `package main

import "fmt"

func greet(name string) string {
	return "Hello, " + name
}

func main() {
	fmt.Println(greet("world"))
}
`

func testRepo(t *testing.T) string {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "config", "user.name", "Ada")
	gitIn(t, dir, "config", "user.email", "ada@example.com")
	var long strings.Builder
	for i := range 60 {
		long.WriteString("line ")
		long.WriteString(strings.Repeat("x", i%7))
		long.WriteString("\n")
	}
	writeFile(t, dir, "main.go", mainGo)
	writeFile(t, dir, "docs/long.txt", long.String())
	writeFile(t, dir, "old.txt", "bye\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "First commit")

	writeFile(t, dir, "main.go", strings.Replace(mainGo, `"Hello, " + name`, `"Hi, " + name + "!"`, 1))
	writeFile(t, dir, "docs/long.txt", strings.Replace(long.String(), "line xxxxx\n", "line changed\n", 1))
	writeFile(t, dir, "src/new.go", "package src\n\n// New is new.\nfunc New() {}\n")
	os.Remove(filepath.Join(dir, "old.txt"))
	return dir
}

func newTestWindow(t *testing.T, dir string) (*window, *ui.Tester) {
	t.Helper()
	repo, err := git.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	w := newWindow(repo, source{})
	w.settings = defaultSettings()
	w.settingsSig.Set(w.settings)
	w.sidebarShown.Set(true)
	w.sidebarWidth.Set(sidebarDefault)
	off := cfg.OnChange(func(s Settings) {
		w.postUI(func() {
			w.settings = s
			w.settingsSig.Set(s)
		})
	})
	t.Cleanup(off)
	w.load()
	w.loadHistory()
	w.loadUser()
	tt := ui.NewTester(w.view, 1280, 860)
	tt.Frame()
	return w, tt
}

func snapshot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("GODIFF_SNAPSHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, tt.Image())
}

func TestReview(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	if len(w.files) != 4 {
		t.Fatalf("files: %d", len(w.files))
	}
	for _, f := range w.files {
		if !f.loaded {
			t.Errorf("%s not loaded", f.Path)
		}
	}
	for _, want := range []string{"main.go", "new.go", "old.txt", "long.txt"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	snapshot(t, tt, "review")

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}

	// Viewed collapses a file.
	f := w.files[0]
	if err := tt.Click("Viewed"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !w.isViewed(f.File) || !f.collapsed.Peek() {
		t.Errorf("%s: viewed %v, collapsed %v", f.Path, w.isViewed(f.File), f.collapsed.Peek())
	}
}

func TestUnified(t *testing.T) {
	prev := cfg.Get().DiffStyle
	t.Cleanup(func() { cfg.Update(func(s *Settings) { s.DiffStyle = prev }) })
	w, tt := newTestWindow(t, testRepo(t))
	if err := tt.Click("Side-by-Side"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.split() {
		t.Error("still split")
	}
	snapshot(t, tt, "unified")
}

func TestCommit(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	if err := tt.Click("Commit…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("Add greeting")
	if err := tt.Click("Commit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.commitDone.Peek() == "" && w.commitBusy.Peek() {
		// Wait briefly for git commit goroutine in test.
		for range 40 {
			tt.Frame()
			if w.commitDone.Peek() != "" {
				break
			}
		}
	}
	if w.commitErr.Peek() != "" {
		t.Fatalf("commit error: %s", w.commitErr.Peek())
	}
}

func TestCommandPaletteAndFind(t *testing.T) {
	w, tt := newTestWindow(t, testRepo(t))
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !w.cmdState.Open.Peek() {
		t.Fatal("command palette did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !w.finding.Peek() {
		t.Fatal("find bar did not open")
	}
	tt.Type("greet")
	tt.Frame()
	if w.query.Peek() != "greet" {
		t.Fatalf("query = %q", w.query.Peek())
	}
}

func TestParseArgs(t *testing.T) {
	dir := testRepo(t)
	req, err := parseArgs([]string{"HEAD~1..HEAD", "-w", "--share", "out.html"}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if req.src.kind != sourceRange || req.src.ref != "HEAD~1..HEAD" || !req.walkthrough || !req.share || !strings.HasSuffix(req.shareOut, "out.html") {
		t.Fatalf("unexpected req: %+v", req)
	}

	planPath := filepath.Join(dir, "PLAN.md")
	writeFile(t, dir, "PLAN.md", "# Plan\n")
	req, err = parseArgs([]string{"--plan", "PLAN.md"}, dir)
	if err != nil || req.src.kind != sourcePlan || req.src.ref != planPath {
		t.Fatalf("plan req: %+v %v", req, err)
	}
}
