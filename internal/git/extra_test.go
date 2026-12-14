package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFileLogAndBlame(t *testing.T) {
	r := initWorkflowRepo(t)
	writeTestFile(t, r.Root, "notes.txt", "line1\nline2\n")
	if _, err := r.CommitChanges("first notes", []string{"notes.txt"}); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, r.Root, "notes.txt", "line1\nline2-edited\nline3\n")
	if _, err := r.CommitChanges("second notes", []string{"notes.txt"}); err != nil {
		t.Fatal(err)
	}

	commits, err := r.FileLog("notes.txt", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 || commits[0].Subject != "second notes" || commits[1].Subject != "first notes" {
		t.Fatalf("FileLog = %+v", commits)
	}

	blame, err := r.Blame("HEAD", "notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(blame) != 3 {
		t.Fatalf("len(blame) = %d, want 3", len(blame))
	}
	if blame[0].Line != 1 || blame[0].Text != "line1" || blame[1].Text != "line2-edited" || blame[2].Line != 3 {
		t.Fatalf("blame = %+v", blame)
	}
	if blame[0].Summary != "first notes" || blame[1].Summary != "second notes" {
		t.Fatalf("blame summaries = %q, %q", blame[0].Summary, blame[1].Summary)
	}
}

func TestWorktreesAddListRemove(t *testing.T) {
	r := initWorkflowRepo(t)
	wtPath := filepath.Join(t.TempDir(), "linked-wt")
	if _, err := r.AddWorktree(wtPath, "wt-branch", true); err != nil {
		t.Fatalf("AddWorktree: %v", err)
	}
	wts, err := r.Worktrees()
	if err != nil {
		t.Fatal(err)
	}
	if len(wts) != 2 {
		t.Fatalf("len(Worktrees) = %d, want 2: %+v", len(wts), wts)
	}
	foundLinked := false
	for _, wt := range wts {
		if wt.Branch == "wt-branch" && !wt.Current {
			foundLinked = true
		}
	}
	if !foundLinked {
		t.Fatalf("linked worktree not found in %+v", wts)
	}
	if _, err := r.RemoveWorktree(wtPath, false); err != nil {
		t.Fatalf("RemoveWorktree: %v", err)
	}
	wtsAfter, err := r.Worktrees()
	if err != nil {
		t.Fatal(err)
	}
	if len(wtsAfter) != 1 {
		t.Fatalf("len(Worktrees) after remove = %d, want 1", len(wtsAfter))
	}
}

func TestCommitOptionsRewordAndSquash(t *testing.T) {
	r := initWorkflowRepo(t)
	writeTestFile(t, r.Root, "f1.txt", "one\n")
	if _, err := r.CommitChangesWithOptions("add f1", []string{"f1.txt"}, CommitOptions{Signoff: true, NoVerify: true}); err != nil {
		t.Fatalf("CommitChangesWithOptions: %v", err)
	}
	cm, err := r.CommitInfo("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cm.Body, "Signed-off-by:") {
		t.Fatalf("expected Signed-off-by in body, got %q", cm.Body)
	}

	if _, err := r.RewordHead("add f1 reworded"); err != nil {
		t.Fatalf("RewordHead: %v", err)
	}
	cm2, err := r.CommitInfo("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if cm2.Subject != "add f1 reworded" {
		t.Fatalf("subject after reword = %q", cm2.Subject)
	}

	writeTestFile(t, r.Root, "f2.txt", "two\n")
	if _, err := r.CommitChanges("add f2", []string{"f2.txt"}); err != nil {
		t.Fatal(err)
	}

	// Squash last 2 commits (add f1 reworded + add f2) into one.
	if _, err := r.SquashLastCommits(2, "combined f1 and f2"); err != nil {
		t.Fatalf("SquashLastCommits: %v", err)
	}
	cm3, err := r.CommitInfo("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if cm3.Subject != "combined f1 and f2" {
		t.Fatalf("subject after squash = %q", cm3.Subject)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "f1.txt")); err != nil {
		t.Fatal("f1.txt missing after squash")
	}
	if _, err := os.Stat(filepath.Join(r.Root, "f2.txt")); err != nil {
		t.Fatal("f2.txt missing after squash")
	}
}
