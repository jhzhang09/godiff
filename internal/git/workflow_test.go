package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initWorkflowRepo(t *testing.T) *Repo {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	runGit("init", "-b", "main")
	runGit("config", "user.name", "Test User")
	runGit("config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "a.txt")
	runGit("commit", "-m", "initial")

	repo, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestBranchesTagsAndStash(t *testing.T) {
	r := initWorkflowRepo(t)

	if err := r.CreateBranch("feat/test", "", true); err != nil {
		t.Fatal(err)
	}
	st := r.BranchStatus()
	if st.Branch != "feat/test" || st.State != "" {
		t.Fatalf("unexpected status: %+v", st)
	}
	branches, err := r.Branches()
	if err != nil || len(branches) < 2 {
		t.Fatalf("branches = %+v, err = %v", branches, err)
	}

	// Stash save, diff, pop
	if err := os.WriteFile(filepath.Join(r.Root, "a.txt"), []byte("one\nstashed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.StashSave("wip change", false); err != nil {
		t.Fatal(err)
	}
	stashes, err := r.Stashes()
	if err != nil || len(stashes) != 1 || !strings.Contains(stashes[0].Message, "wip change") {
		t.Fatalf("stashes = %+v, err = %v", stashes, err)
	}
	files, err := r.StashDiff(stashes[0].Ref, Options{})
	if err != nil || len(files) != 1 {
		t.Fatalf("stash diff = %+v, err = %v", files, err)
	}
	if err := r.StashPop(stashes[0].Ref); err != nil {
		t.Fatal(err)
	}

	// Discard restores worktree
	if err := r.DiscardFile("a.txt", false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(r.Root, "a.txt"))
	if string(data) != "one\ntwo\n" {
		t.Fatalf("after discard = %q", string(data))
	}

	// Tags
	if err := r.CreateTag("v0.1.0", "", "release"); err != nil {
		t.Fatal(err)
	}
	tags, err := r.Tags()
	if err != nil || len(tags) != 1 || tags[0].Name != "v0.1.0" {
		t.Fatalf("tags = %+v, err = %v", tags, err)
	}
	if err := r.DeleteTag("v0.1.0"); err != nil {
		t.Fatal(err)
	}

	if err := r.CheckoutBranch("main", false); err != nil {
		t.Fatal(err)
	}
	if err := r.RenameBranch("feat/test", "feat/renamed"); err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteBranch("feat/renamed", true); err != nil {
		t.Fatal(err)
	}
	if len(r.CommandLog()) == 0 {
		t.Fatal("expected recorded command log entries")
	}
}

func TestConflictResolutionAndMerge(t *testing.T) {
	r := initWorkflowRepo(t)
	if err := r.CreateBranch("side", "", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Root, "a.txt"), []byte("one\nside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CommitChanges("side change", []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}

	if err := r.CheckoutBranch("main", false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Root, "a.txt"), []byte("one\nmain\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CommitChanges("main change", []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}

	if _, err := r.MergeBranch("side"); err == nil {
		t.Fatal("expected merge conflict")
	}
	if st := r.BranchStatus(); st.State != "merge" {
		t.Fatalf("expected merge state, got %q", st.State)
	}
	if err := r.ResolveConflictFile("a.txt", "both"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(r.Root, "a.txt"))
	if !strings.Contains(string(got), "main") || !strings.Contains(string(got), "side") || strings.Contains(string(got), "<<<<<<<") {
		t.Fatalf("unexpected resolved content: %q", string(got))
	}
	if _, err := r.ContinueOperation(); err != nil {
		t.Fatalf("continue merge: %v", err)
	}

	commits, err := r.Log(0, 10)
	if err != nil || len(commits) < 3 {
		t.Fatalf("log = %+v, err = %v", commits, err)
	}
	rows := ComputeGraph(commits)
	if len(rows) != len(commits) {
		t.Fatalf("graph rows %d != commits %d", len(rows), len(commits))
	}
}

func TestLogAllAndRemoteBranchCheckout(t *testing.T) {
	bare := t.TempDir()
	if out, err := exec.Command("git", "init", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v: %s", err, out)
	}
	r := initWorkflowRepo(t)
	if _, err := r.Git("remote", "add", "origin", bare); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Git("push", "-u", "origin", "main"); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateBranch("feat/remote", "", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Root, "b.txt"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CommitChanges("remote feat", []string{"b.txt"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Git("push", "-u", "origin", "feat/remote"); err != nil {
		t.Fatal(err)
	}
	if err := r.CheckoutBranch("main", false); err != nil {
		t.Fatal(err)
	}
	if err := r.DeleteBranch("feat/remote", true); err != nil {
		t.Fatal(err)
	}

	// LogAll must include commit from origin/feat/remote even while on main.
	all, err := r.LogAll(0, 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range all {
		if c.Subject == "remote feat" {
			found = true
		}
	}
	if !found {
		t.Fatalf("LogAll missing remote feat commit: %+v", all)
	}
	onlyMain, err := r.LogRef("main", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range onlyMain {
		if c.Subject == "remote feat" {
			t.Fatalf("expected LogRef(main) to exclude remote feat commit")
		}
	}

	// Checkout remote branch creates local tracking branch (not detached HEAD).
	if err := r.CheckoutBranch("origin/feat/remote", true); err != nil {
		t.Fatalf("remote checkout: %v", err)
	}
	st := r.BranchStatus()
	if st.Detached || st.Branch != "feat/remote" || st.Upstream != "origin/feat/remote" {
		t.Fatalf("expected tracking branch feat/remote, got %+v", st)
	}
}

func TestComputeGraphHasIncoming(t *testing.T) {
	commits := []Commit{
		{Hash: "c2", Parents: []string{"c1"}},
		{Hash: "c1", Parents: nil},
	}
	rows := ComputeGraph(commits)
	if len(rows) != 2 {
		t.Fatalf("expected 2 graph rows, got %d", len(rows))
	}
	if rows[0].HasIncoming {
		t.Fatalf("expected tip commit rows[0].HasIncoming == false, got true")
	}
	if !rows[1].HasIncoming {
		t.Fatalf("expected parent commit rows[1].HasIncoming == true, got false")
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func TestMultiRemoteCheckoutAndDefaultRemote(t *testing.T) {
	upstreamDir := t.TempDir()
	runGit(t, upstreamDir, "init", "--bare")

	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "config", "user.name", "Ada")
	runGit(t, dir, "config", "user.email", "ada@example.com")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CommitChanges("init", []string{"a.txt"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Git("remote", "add", "upstream", upstreamDir); err != nil {
		t.Fatal(err)
	}
	if got := r.DefaultRemote(); got != "upstream" {
		t.Fatalf("expected DefaultRemote() == upstream when only upstream exists, got %q", got)
	}
	if _, err := r.Git("push", "-u", "upstream", "main"); err != nil {
		t.Fatal(err)
	}
	// Simulate local main tracking origin/main while upstream/main also exists.
	originDir := t.TempDir()
	runGit(t, originDir, "init", "--bare")
	if _, err := r.Git("remote", "add", "origin", originDir); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Git("push", "-u", "origin", "main"); err != nil {
		t.Fatal(err)
	}
	if got := r.DefaultRemote(); got != "origin" {
		t.Fatalf("expected DefaultRemote() == origin when origin exists, got %q", got)
	}

	if err := r.CheckoutBranch("upstream/main", true); err != nil {
		t.Fatalf("checkout upstream/main: %v", err)
	}
	st := r.BranchStatus()
	if st.Branch != "upstream-main" || st.Upstream != "upstream/main" {
		t.Fatalf("expected disambiguated branch upstream-main tracking upstream/main, got %+v", st)
	}
}

func TestStageUnstageAndDiscardPatch(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "config", "user.name", "Ada")
	runGit(t, dir, "config", "user.email", "ada@example.com")
	orig := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n"
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CommitChanges("init", []string{"f.txt"}); err != nil {
		t.Fatal(err)
	}
	// Modify line 1 only, discard it via DiscardPatch.
	mod := "ONE\n2\n3\n4\n5\n6\n7\n8\n9\n10\n"
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	patch := "--- a/f.txt\n+++ b/f.txt\n@@ -1,4 +1,4 @@\n-1\n+ONE\n 2\n 3\n 4\n"
	if err := r.StagePatch(patch); err != nil {
		t.Fatalf("StagePatch: %v", err)
	}
	if err := r.UnstagePatch(patch); err != nil {
		t.Fatalf("UnstagePatch: %v", err)
	}
	if err := r.DiscardPatch(patch); err != nil {
		t.Fatalf("DiscardPatch: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "f.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != orig {
		t.Fatalf("expected DiscardPatch to restore original content %q, got %q", orig, string(got))
	}
}

func TestCommitAmendOnlySelectedPaths(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "config", "user.name", "Ada")
	runGit(t, dir, "config", "user.email", "ada@example.com")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CommitChanges("init", []string{"a.txt", "b.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.StageFile("b.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CommitAmend("init amended", []string{"a.txt"}); err != nil {
		t.Fatalf("CommitAmend: %v", err)
	}
	// b.txt must still have staged changes outside HEAD!
	out, err := r.Git("diff", "--cached", "--name-only")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != "b.txt" {
		t.Fatalf("expected b.txt to remain staged and excluded from amend, got %q", string(out))
	}
}

func TestMultiCommitDiffContiguousAndNonContiguous(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "config", "user.name", "Ada")
	runGit(t, dir, "config", "user.email", "ada@example.com")
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	writeAndCommit := func(name, content, msg string) string {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		h, err := r.CommitChanges(msg, []string{name})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	c1 := writeAndCommit("a.txt", "a\n", "commit 1")
	c2 := writeAndCommit("b.txt", "b\n", "commit 2")
	c3 := writeAndCommit("c.txt", "c\n", "commit 3")

	// Contiguous [c3, c2]
	files, commits, oldRev, newRev, _, err := r.MultiCommitDiff([]string{c3, c2}, Options{})
	if err != nil {
		t.Fatalf("MultiCommitDiff contiguous: %v", err)
	}
	if len(commits) != 2 || oldRev == "" || newRev == "" {
		t.Fatalf("expected 2 commits with oldRev/newRev, got %d (%q..%q)", len(commits), oldRev, newRev)
	}
	if len(files) != 2 || files[0].Path != "b.txt" || files[1].Path != "c.txt" {
		t.Fatalf("expected [b.txt, c.txt], got %+v", files)
	}

	// Non-contiguous [c3, c1] must exclude b.txt
	files, commits, oldRev, newRev, fileRevs, err := r.MultiCommitDiff([]string{c3, c1}, Options{})
	if err != nil {
		t.Fatalf("MultiCommitDiff non-contiguous: %v", err)
	}
	if len(commits) != 2 || oldRev != "" || newRev != "" {
		t.Fatalf("expected 2 commits with empty oldRev/newRev, got %d (%q..%q)", len(commits), oldRev, newRev)
	}
	if len(files) != 2 || files[0].Path != "a.txt" || files[1].Path != "c.txt" {
		t.Fatalf("expected [a.txt, c.txt], got %+v", files)
	}
	if len(fileRevs) != 2 {
		t.Fatalf("expected fileRevs for both single-commit files, got %+v", fileRevs)
	}
}

func TestDiscardFilePreservesStagedChanges(t *testing.T) {
	r := initWorkflowRepo(t)
	aPath := filepath.Join(r.Root, "a.txt")

	// Stage a change to a.txt, then add further unstaged edits on top.
	if err := os.WriteFile(aPath, []byte("one\nstaged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.StageFile("a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(aPath, []byte("one\nstaged\nunstaged\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := r.DiscardFile("a.txt", false); err != nil {
		t.Fatalf("DiscardFile(a.txt): %v", err)
	}
	got, err := os.ReadFile(aPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "one\nstaged\n" {
		t.Fatalf("worktree after discard = %q, want %q", string(got), "one\nstaged\n")
	}
	cached, err := r.Git("diff", "--cached", "--", "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cached), "+staged") {
		t.Fatalf("expected staged diff to be preserved, got:\n%s", string(cached))
	}

	// Newly staged file (not in HEAD) with subsequent unstaged edits should restore to its staged content.
	newPath := filepath.Join(r.Root, "new.txt")
	if err := os.WriteFile(newPath, []byte("staged-new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.StageFile("new.txt"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("staged-new\nunstaged-new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.DiscardFile("new.txt", false); err != nil {
		t.Fatalf("DiscardFile(new.txt): %v", err)
	}
	gotNew, err := os.ReadFile(newPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotNew) != "staged-new\n" {
		t.Fatalf("new.txt after discard = %q, want %q", string(gotNew), "staged-new\n")
	}
}

func TestMultiCommitDiffDoesNotTreatEqualCountsOnDifferentBranchesAsRange(t *testing.T) {
	r := initWorkflowRepo(t)
	base := r.HeadHash()
	add := func(path string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(r.Root, path), []byte(path+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		hash, err := r.CommitChanges(path, []string{path})
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}
	selectedSide := add("selected-side.txt")
	runGit(t, r.Root, "checkout", "-b", "other", base)
	add("not-selected.txt")
	selectedTip := add("selected-tip.txt")
	files, _, oldRev, newRev, _, err := r.MultiCommitDiff([]string{selectedSide, selectedTip}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if oldRev != "" || newRev != "" {
		t.Fatal("different branches were treated as a continuous range")
	}
	paths := map[string]bool{}
	for _, f := range files {
		paths[f.Path] = true
	}
	if len(paths) != 2 || !paths["selected-side.txt"] || !paths["selected-tip.txt"] || paths["not-selected.txt"] {
		t.Fatalf("combination included an unselected commit: %v", paths)
	}
}
