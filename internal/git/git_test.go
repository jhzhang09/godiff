package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/godiff/internal/diff"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func write(t *testing.T, dir, path, content string) {
	t.Helper()
	full := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newRepo(t *testing.T) (string, *Repo) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "config", "user.name", "T")
	gitIn(t, dir, "config", "user.email", "t@example.com")
	write(t, dir, "a.txt", "one\ntwo\nthree\n")
	write(t, dir, "src/b.go", "package b\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "first")
	r, err := Open(filepath.Join(dir, "src"))
	if err != nil {
		t.Fatal(err)
	}
	return dir, r
}

func TestStatusFingerprint(t *testing.T) {
	dir, r := newRepo(t)
	write(t, dir, "a.txt", "one\n2\nthree\n")
	before, err := r.StatusFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if before.Records["a.txt"] == "" {
		t.Fatalf("no record for a.txt: %v", before.Records)
	}
	write(t, dir, "a.txt", "one\n22\nthree\n")
	write(t, dir, "new.md", "hello\n")
	after, err := r.StatusFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	got := DiffFingerprints(before.Records, after.Records)
	if len(got) != 2 || got[0] != "a.txt" || got[1] != "new.md" {
		t.Errorf("changed = %v, want [a.txt new.md]", got)
	}
	if changed := DiffFingerprints(after.Records, after.Records); len(changed) != 0 {
		t.Errorf("self-diff = %v, want none", changed)
	}
	// A removed path shows up too.
	os.Remove(filepath.Join(dir, "a.txt"))
	removed, err := r.StatusFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if changed := DiffFingerprints(after.Records, removed.Records); len(changed) != 1 || changed[0] != "a.txt" {
		t.Errorf("removal diff = %v, want [a.txt]", changed)
	}
}

func TestStatusFingerprintError(t *testing.T) {
	r := &Repo{Root: filepath.Join(t.TempDir(), "missing")}
	fp, err := r.StatusFingerprint()
	if err == nil {
		t.Fatal("expected error outside a repository")
	}
	if fp.Signature != "" || fp.Records != nil {
		t.Errorf("fp = %+v, want zero value on error", fp)
	}
	if sig, err := r.StatusSignature(); sig != "" || err == nil {
		t.Errorf("StatusSignature = %q, %v; want \"\", error", sig, err)
	}
}

func TestWorkingTreeAndCommit(t *testing.T) {
	dir, r := newRepo(t)
	write(t, dir, "a.txt", "one\n2\nthree\n")
	write(t, dir, "new.md", "hello\n")
	write(t, dir, "node_modules/x/index.js", "x\n")
	write(t, dir, "pnpm-lock.yaml", "lock\n")
	os.Remove(filepath.Join(dir, "src/b.go"))

	files, err := r.WorkingTree(Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*diff.File{}
	for _, f := range files {
		got[f.Path] = f
	}
	if f := got["a.txt"]; f == nil || f.Status != diff.Modified || f.Additions != 1 || f.Deletions != 1 {
		t.Errorf("a.txt: %+v", f)
	}
	if f := got["new.md"]; f == nil || f.Status != diff.Untracked || f.Additions != 1 {
		t.Errorf("new.md: %+v", f)
	}
	if f := got["src/b.go"]; f == nil || f.Status != diff.Deleted {
		t.Errorf("src/b.go: %+v", f)
	}
	if f := got["node_modules"]; f == nil || !f.Directory {
		t.Errorf("node_modules: %+v", f)
	}
	if f := got["pnpm-lock.yaml"]; f == nil || !f.Generated {
		t.Errorf("pnpm-lock.yaml: %+v", f)
	}
	if files[0].Path != "src/b.go" || files[1].Path != "a.txt" {
		t.Errorf("order: %s, %s", files[0].Path, files[1].Path)
	}

	sig, err := r.StatusSignature()
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, "a.txt", "one\n22\nthree\n")
	sig2, err := r.StatusSignature()
	if err != nil {
		t.Fatal(err)
	}
	if sig2 == sig {
		t.Error("signature unchanged after an edit")
	}

	hash, err := r.CommitChanges("Change a\n\nDetails.\n", []string{"a.txt", "src/b.go", "new.md"})
	if err != nil {
		t.Fatal(err)
	}
	if hash == "" {
		t.Fatal("no hash")
	}
	if hh := r.HeadHash(); len(hh) < 7 {
		t.Fatalf("HeadHash() = %q", hh)
	}
	log, err := r.Log(0, 10)
	if err != nil || len(log) != 2 || log[0].Subject != "Change a" || log[0].Body != "Details." {
		t.Fatalf("log %+v %v", log, err)
	}
	changed, err := r.CommitDiff(log[0], Options{})
	if err != nil || len(changed) != 3 {
		t.Fatalf("commit diff %d %v", len(changed), err)
	}
	status := gitIn(t, dir, "status", "--porcelain")
	if !strings.Contains(status, "?? pnpm-lock.yaml") || strings.Contains(status, "a.txt") {
		t.Errorf("status after commit:\n%s", status)
	}

	c, err := r.NewContents()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	data, err := c.Read(log[1].Hash, "a.txt")
	if err != nil || string(data) != "one\ntwo\nthree\n" {
		t.Errorf("cat-file %q %v", data, err)
	}
	data, err = c.Read("HEAD", "missing.txt")
	if err != nil || data != nil {
		t.Errorf("missing %q %v", data, err)
	}
}

func TestRangeDiffAndSplit(t *testing.T) {
	dir, r := newRepo(t)
	write(t, dir, "a.txt", "one\n2\nthree\n")
	gitIn(t, dir, "add", "a.txt")
	gitIn(t, dir, "commit", "-q", "-m", "second")

	base, head, three, ok := ParseRange("HEAD~1..HEAD")
	if !ok || base != "HEAD~1" || head != "HEAD" || three {
		t.Fatalf("ParseRange = %q %q %v %v", base, head, three, ok)
	}
	files, oldRev, newRev, err := r.RangeDiff("HEAD~1..HEAD", Options{})
	if err != nil || len(files) != 1 || files[0].Path != "a.txt" || oldRev == "" || newRev == "" {
		t.Fatalf("RangeDiff: files=%v old=%q new=%q err=%v", files, oldRev, newRev, err)
	}

	// Stage one change and leave another unstaged.
	write(t, dir, "a.txt", "staged\n2\nthree\n")
	if err := r.StageFile("a.txt"); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "a.txt", "staged\n2\nunstaged\n")
	write(t, dir, "untracked.txt", "hi\n")

	split, err := r.WorkingTreeSplit(Options{})
	if err != nil {
		t.Fatal(err)
	}
	var stagedCount, unstagedCount int
	for _, f := range split {
		switch f.Section {
		case diff.SectionStaged:
			stagedCount++
		case diff.SectionUnstaged:
			unstagedCount++
		}
	}
	if stagedCount != 1 || unstagedCount != 2 {
		t.Fatalf("split counts staged=%d unstaged=%d", stagedCount, unstagedCount)
	}
	if err := r.UnstageFile("a.txt"); err != nil {
		t.Fatal(err)
	}
	split, err = r.WorkingTreeSplit(Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range split {
		if f.Section == diff.SectionStaged {
			t.Fatalf("expected 0 staged files after unstage, got %+v", f)
		}
	}
}
