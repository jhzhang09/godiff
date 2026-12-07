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
