package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/diff"
)

// CmdLogEntry records a mutating git command executed on a repository.
type CmdLogEntry struct {
	Time   time.Time
	Args   []string
	Output string
	Err    string
}

func (r *Repo) recordCmd(args []string, out []byte, err error) {
	entry := CmdLogEntry{
		Time:   time.Now(),
		Args:   slicesClone(args),
		Output: strings.TrimSpace(string(out)),
	}
	if err != nil {
		entry.Err = err.Error()
	}
	r.cmdMu.Lock()
	r.cmdLog = append(r.cmdLog, entry)
	if len(r.cmdLog) > 100 {
		r.cmdLog = r.cmdLog[len(r.cmdLog)-100:]
	}
	cb := r.OnCommand
	r.cmdMu.Unlock()
	if cb != nil {
		cb(entry)
	}
}

func slicesClone(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

// CommandLog returns a copy of recent mutating git commands, newest last.
func (r *Repo) CommandLog() []CmdLogEntry {
	r.cmdMu.Lock()
	defer r.cmdMu.Unlock()
	out := make([]CmdLogEntry, len(r.cmdLog))
	copy(out, r.cmdLog)
	return out
}

func (r *Repo) runMutating(ctx context.Context, extraEnv []string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, binary(), args...)
	cmd.Dir = r.Root
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	cmd.Env = append(cmd.Env, extraEnv...)
	if sc := sshCommand(); sc != "" {
		cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND="+sc)
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	r.recordCmd(args, buf.Bytes(), err)
	out := strings.TrimSpace(buf.String())
	if err != nil {
		if out != "" {
			return out, fmt.Errorf("%s: %w", out, err)
		}
		return out, err
	}
	return out, nil
}

// BranchStatus describes the current HEAD, upstream, ahead/behind counts, and
// any in-progress merge/rebase/cherry-pick/revert state.
type BranchStatus struct {
	Branch   string
	Upstream string
	Ahead    int
	Behind   int
	Detached bool
	State    string // "", "merge", "rebase", "cherry-pick", "revert"
}

func (r *Repo) gitDir() string {
	out := r.gitString("rev-parse", "--git-dir")
	if out == "" {
		return filepath.Join(r.Root, ".git")
	}
	if filepath.IsAbs(out) {
		return out
	}
	return filepath.Join(r.Root, out)
}

func (r *Repo) detectState() string {
	gd := r.gitDir()
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(gd, name))
		return err == nil
	}
	switch {
	case exists("rebase-merge"), exists("rebase-apply"):
		return "rebase"
	case exists("MERGE_HEAD"):
		return "merge"
	case exists("CHERRY_PICK_HEAD"):
		return "cherry-pick"
	case exists("REVERT_HEAD"):
		return "revert"
	default:
		return ""
	}
}

// BranchStatus returns the current branch, upstream, ahead/behind counts, and in-progress git operation.
func (r *Repo) BranchStatus() BranchStatus {
	st := BranchStatus{State: r.detectState()}
	out, err := r.Git("--no-optional-locks", "status", "--porcelain=v2", "--branch")
	if err != nil {
		st.Branch = r.Branch()
		return st
	}
	for _, line := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(line, "# branch.head "):
			h := strings.TrimPrefix(line, "# branch.head ")
			if h == "(detached)" {
				st.Detached = true
				st.Branch = r.gitString("rev-parse", "--short", "HEAD")
			} else {
				st.Branch = h
			}
		case strings.HasPrefix(line, "# branch.upstream "):
			st.Upstream = strings.TrimPrefix(line, "# branch.upstream ")
		case strings.HasPrefix(line, "# branch.ab "):
			fields := strings.Fields(strings.TrimPrefix(line, "# branch.ab "))
			for _, f := range fields {
				if strings.HasPrefix(f, "+") {
					st.Ahead, _ = strconv.Atoi(strings.TrimPrefix(f, "+"))
				} else if strings.HasPrefix(f, "-") {
					st.Behind, _ = strconv.Atoi(strings.TrimPrefix(f, "-"))
				}
			}
		}
	}
	if st.Branch == "" {
		st.Branch = r.Branch()
	}
	return st
}

// FetchAll fetches all remotes and prunes stale tracking branches.
func (r *Repo) FetchAll(ctx context.Context) (string, error) {
	return r.runMutating(ctx, nil, "fetch", "--all", "--prune")
}

// Pull pulls changes from upstream using merge or rebase.
func (r *Repo) Pull(ctx context.Context, rebase bool) (string, error) {
	if rebase {
		return r.runMutating(ctx, nil, "pull", "--rebase")
	}
	return r.runMutating(ctx, nil, "pull")
}

// DefaultRemote returns "origin" if configured, else the first remote, else "origin".
func (r *Repo) DefaultRemote() string {
	out, err := r.Git("remote")
	if err != nil {
		return "origin"
	}
	first := ""
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		if name == "origin" {
			return "origin"
		}
		if first == "" {
			first = name
		}
	}
	if first != "" {
		return first
	}
	return "origin"
}

// Push pushes the current branch to its upstream (or sets <defaultRemote>/<branch> if unset).
func (r *Repo) Push(ctx context.Context, forceWithLease bool) (string, error) {
	st := r.BranchStatus()
	args := []string{"push"}
	if forceWithLease {
		args = append(args, "--force-with-lease")
	}
	if st.Upstream == "" && st.Branch != "" && !st.Detached {
		args = append(args, "-u", r.DefaultRemote(), st.Branch)
	}
	return r.runMutating(ctx, nil, args...)
}

// BranchInfo describes a local or remote branch.
type BranchInfo struct {
	Name     string
	Upstream string
	Hash     string
	Subject  string
	Current  bool
	Remote   bool
	Ahead    int
	Behind   int
}

// Branches lists local and remote branches.
func (r *Repo) Branches() ([]BranchInfo, error) {
	const sep = "\x1f"
	format := "%(HEAD)" + sep + "%(refname)" + sep + "%(refname:short)" + sep + "%(objectname:short)" + sep + "%(upstream:short)" + sep + "%(upstream:track)" + sep + "%(contents:subject)"
	out, err := r.Git("for-each-ref", "--sort=-committerdate", "--format="+format, "refs/heads", "refs/remotes")
	if err != nil {
		return nil, err
	}
	var list []BranchInfo
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, sep, 7)
		if len(parts) < 7 {
			continue
		}
		refFull := parts[1]
		name := parts[2]
		if strings.HasSuffix(refFull, "/HEAD") {
			continue
		}
		b := BranchInfo{
			Name:     name,
			Current:  parts[0] == "*",
			Remote:   strings.HasPrefix(refFull, "refs/remotes/"),
			Hash:     parts[3],
			Upstream: parts[4],
			Subject:  parts[6],
		}
		track := parts[5]
		if track != "" {
			track = strings.Trim(track, "[]")
			for _, seg := range strings.Split(track, ",") {
				seg = strings.TrimSpace(seg)
				if strings.HasPrefix(seg, "ahead ") {
					b.Ahead, _ = strconv.Atoi(strings.TrimPrefix(seg, "ahead "))
				} else if strings.HasPrefix(seg, "behind ") {
					b.Behind, _ = strconv.Atoi(strings.TrimPrefix(seg, "behind "))
				}
			}
		}
		list = append(list, b)
	}
	return list, nil
}

// CreateBranch creates a new branch at startPoint (default HEAD) and optionally checks it out.
func (r *Repo) CreateBranch(name, startPoint string, checkout bool) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("branch name cannot be empty")
	}
	var args []string
	if checkout {
		args = []string{"checkout", "-b", name}
	} else {
		args = []string{"branch", name}
	}
	if startPoint != "" {
		args = append(args, startPoint)
	}
	_, err := r.runMutating(context.Background(), nil, args...)
	return err
}

// CheckoutBranch checks out a local branch, or creates/switches to a local tracking branch for a remote branch.
func (r *Repo) CheckoutBranch(name string, remote bool) error {
	if !remote {
		_, err := r.runMutating(context.Background(), nil, "checkout", name)
		return err
	}
	// Strip remote prefix (e.g. "origin/feat" -> "feat") so we never land in detached HEAD.
	remoteName, shortBranch, ok := strings.Cut(name, "/")
	local := name
	if ok && shortBranch != "" {
		local = shortBranch
	}
	if _, err := r.Git("show-ref", "--verify", "--quiet", "refs/heads/"+local); err != nil {
		_, err := r.runMutating(context.Background(), nil, "checkout", "-b", local, "--track", name)
		return err
	}
	// Local branch with short name already exists: check if it tracks this exact remote branch.
	upstream := r.gitString("rev-parse", "--abbrev-ref", "--symbolic-full-name", local+"@{upstream}")
	if upstream == name {
		_, err := r.runMutating(context.Background(), nil, "checkout", local)
		return err
	}
	// Disambiguate when multiple remotes share the same branch name (e.g. upstream/main vs origin/main).
	if ok && remoteName != "" {
		alt := remoteName + "-" + local
		if _, err := r.Git("show-ref", "--verify", "--quiet", "refs/heads/"+alt); err == nil {
			_, err := r.runMutating(context.Background(), nil, "checkout", alt)
			return err
		}
		_, err := r.runMutating(context.Background(), nil, "checkout", "-b", alt, "--track", name)
		return err
	}
	_, err := r.runMutating(context.Background(), nil, "checkout", local)
	return err
}

// RenameBranch renames oldName to newName.
func (r *Repo) RenameBranch(oldName, newName string) error {
	_, err := r.runMutating(context.Background(), nil, "branch", "-m", oldName, newName)
	return err
}

// DeleteBranch deletes a local branch.
func (r *Repo) DeleteBranch(name string, force bool) error {
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, err := r.runMutating(context.Background(), nil, "branch", flag, name)
	return err
}

// DeleteRemoteBranch deletes a remote-tracking branch (e.g. "origin/feat") on its remote.
func (r *Repo) DeleteRemoteBranch(remoteRef string) (string, error) {
	remote, branch, ok := strings.Cut(remoteRef, "/")
	if !ok || remote == "" || branch == "" {
		return "", fmt.Errorf("invalid remote branch %q", remoteRef)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return r.runMutating(ctx, nil, "push", remote, "--delete", branch)
}

// MergeBranch merges name into the current branch.
func (r *Repo) MergeBranch(name string) (string, error) {
	return r.runMutating(context.Background(), []string{"GIT_EDITOR=true"}, "merge", "--no-edit", name)
}

// RebaseBranch rebases the current branch onto onto.
func (r *Repo) RebaseBranch(onto string) (string, error) {
	return r.runMutating(context.Background(), []string{"GIT_EDITOR=true"}, "rebase", onto)
}

// TagInfo describes a git tag.
type TagInfo struct {
	Name    string
	Hash    string
	Subject string
}

// Tags lists tags sorted newest first.
func (r *Repo) Tags() ([]TagInfo, error) {
	const sep = "\x1f"
	out, err := r.Git("for-each-ref", "--sort=-creatordate", "--format=%(refname:short)"+sep+"%(objectname:short)"+sep+"%(contents:subject)", "refs/tags")
	if err != nil {
		return nil, err
	}
	var tags []TagInfo
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		p := strings.SplitN(line, sep, 3)
		if len(p) < 3 {
			continue
		}
		tags = append(tags, TagInfo{Name: p[0], Hash: p[1], Subject: p[2]})
	}
	return tags, nil
}

// CreateTag creates a lightweight or annotated tag at rev (default HEAD).
func (r *Repo) CreateTag(name, rev, msg string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("tag name cannot be empty")
	}
	var args []string
	if strings.TrimSpace(msg) != "" {
		args = []string{"tag", "-a", name, "-m", msg}
	} else {
		args = []string{"tag", name}
	}
	if rev != "" {
		args = append(args, rev)
	}
	_, err := r.runMutating(context.Background(), nil, args...)
	return err
}

// DeleteTag deletes a local tag.
func (r *Repo) DeleteTag(name string) error {
	_, err := r.runMutating(context.Background(), nil, "tag", "-d", name)
	return err
}

// PushTag pushes a local tag to the repository's default remote.
func (r *Repo) PushTag(name string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return r.runMutating(ctx, nil, "push", r.DefaultRemote(), name)
}

// StashEntry describes one entry in `git stash list`.
type StashEntry struct {
	Index   int
	Ref     string
	Hash    string
	Branch  string
	Message string
}

// Stashes lists git stashes.
func (r *Repo) Stashes() ([]StashEntry, error) {
	out, err := r.Git("stash", "list", "--format=%gd%x1f%h%x1f%gs")
	if err != nil {
		return nil, err
	}
	var list []StashEntry
	for idx, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		p := strings.SplitN(line, "\x1f", 3)
		if len(p) < 3 {
			continue
		}
		branch := ""
		msg := p[2]
		if rest, ok := strings.CutPrefix(msg, "WIP on "); ok {
			if b, m, ok2 := strings.Cut(rest, ": "); ok2 {
				branch, msg = b, m
			}
		} else if rest, ok := strings.CutPrefix(msg, "On "); ok {
			if b, m, ok2 := strings.Cut(rest, ": "); ok2 {
				branch, msg = b, m
			}
		}
		list = append(list, StashEntry{
			Index:   idx,
			Ref:     p[0],
			Hash:    p[1],
			Branch:  branch,
			Message: msg,
		})
	}
	return list, nil
}

// StashSave saves current worktree/index changes into a new stash.
func (r *Repo) StashSave(message string, includeUntracked bool) error {
	args := []string{"stash", "push"}
	if includeUntracked {
		args = append(args, "-u")
	}
	if m := strings.TrimSpace(message); m != "" {
		args = append(args, "-m", m)
	}
	_, err := r.runMutating(context.Background(), nil, args...)
	return err
}

// StashApply applies a stash without removing it.
func (r *Repo) StashApply(ref string) error {
	_, err := r.runMutating(context.Background(), nil, "stash", "apply", ref)
	return err
}

// StashPop applies and removes a stash.
func (r *Repo) StashPop(ref string) error {
	_, err := r.runMutating(context.Background(), nil, "stash", "pop", ref)
	return err
}

// StashDrop drops a stash entry.
func (r *Repo) StashDrop(ref string) error {
	_, err := r.runMutating(context.Background(), nil, "stash", "drop", ref)
	return err
}

// StashDiff returns the diff files inside a stash entry.
func (r *Repo) StashDiff(ref string, opts Options) ([]*diff.File, error) {
	args := []string{"stash", "show", "-p", "--include-untracked", "--no-color", "--src-prefix=a/", "--dst-prefix=b/"}
	if opts.IgnoreWhitespace {
		args = append(args, "-w")
	}
	args = append(args, ref)
	out, err := r.Git(args...)
	if err != nil {
		return nil, err
	}
	return diff.Parse(out), nil
}

// CherryPick applies a commit onto the current HEAD.
func (r *Repo) CherryPick(hash string) (string, error) {
	return r.runMutating(context.Background(), []string{"GIT_EDITOR=true"}, "cherry-pick", hash)
}

// RevertCommit creates a new commit reverting hash.
func (r *Repo) RevertCommit(hash string) (string, error) {
	return r.runMutating(context.Background(), []string{"GIT_EDITOR=true"}, "revert", "--no-edit", hash)
}

// Reset resets HEAD to rev with mode in {"soft", "mixed", "hard"}.
func (r *Repo) Reset(rev, mode string) (string, error) {
	switch mode {
	case "soft", "mixed", "hard":
	default:
		return "", fmt.Errorf("invalid reset mode %q", mode)
	}
	return r.runMutating(context.Background(), nil, "reset", "--"+mode, rev)
}

// CommitAmend amends the latest commit with message and optional paths.
// When paths are specified, only those paths are amended so unrelated staged files stay untouched.
func (r *Repo) CommitAmend(message string, paths []string) (string, error) {
	msgFile, err := os.CreateTemp("", "godiff-amend-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(msgFile.Name())
	if _, err := msgFile.WriteString(message); err != nil {
		msgFile.Close()
		return "", err
	}
	msgFile.Close()

	if len(paths) > 0 {
		var buf bytes.Buffer
		for _, p := range paths {
			buf.WriteString(p)
			buf.WriteByte(0)
		}
		if _, err := run(context.Background(), r.Root, bytes.NewReader(buf.Bytes()), "--literal-pathspecs", "add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return "", err
		}
		out, err := run(context.Background(), r.Root, bytes.NewReader(buf.Bytes()), "--literal-pathspecs", "commit", "--amend", "-F", msgFile.Name(), "--pathspec-from-file=-", "--pathspec-file-nul")
		r.recordCmd([]string{"commit", "--amend", "-m", message}, out, err)
		if err != nil {
			return strings.TrimSpace(string(out)), err
		}
		return r.gitString("rev-parse", "--short", "HEAD"), nil
	}
	out, err := r.runMutating(context.Background(), nil, "commit", "--amend", "-F", msgFile.Name())
	if err != nil {
		return out, err
	}
	return r.gitString("rev-parse", "--short", "HEAD"), nil
}

// ReflogEntry describes an entry in git reflog.
type ReflogEntry struct {
	Hash    string
	Ref     string
	Action  string
	Subject string
}

// Reflog returns the latest n reflog entries.
func (r *Repo) Reflog(n int) ([]ReflogEntry, error) {
	if n <= 0 {
		n = 20
	}
	out, err := r.Git("reflog", "-n", strconv.Itoa(n), "--format=%h%x1f%gd%x1f%gs")
	if err != nil {
		return nil, err
	}
	var list []ReflogEntry
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		p := strings.SplitN(line, "\x1f", 3)
		if len(p) < 3 {
			continue
		}
		action, subj, _ := strings.Cut(p[2], ": ")
		list = append(list, ReflogEntry{
			Hash:    p[0],
			Ref:     p[1],
			Action:  action,
			Subject: subj,
		})
	}
	return list, nil
}

// UndoLastReflog resets HEAD to HEAD@{1}.
func (r *Repo) UndoLastReflog() (string, error) {
	return r.runMutating(context.Background(), nil, "reset", "--mixed", "HEAD@{1}")
}

// DiscardFile discards working tree changes for path (or removes it if untracked).
func (r *Repo) DiscardFile(path string, untracked bool) error {
	if untracked {
		abs := filepath.Join(r.Root, filepath.FromSlash(path))
		rel, err := filepath.Rel(r.Root, abs)
		if err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("refusing to remove path outside repo: %s", path)
		}
		err = os.Remove(abs)
		r.recordCmd([]string{"rm", path}, nil, err)
		return err
	}
	if r.HasHead() {
		_, err := r.runMutating(context.Background(), nil, "checkout", "HEAD", "--", path)
		return err
	}
	_, err := r.runMutating(context.Background(), nil, "checkout", "--", path)
	return err
}

// AbortOperation aborts the current merge, rebase, cherry-pick, or revert.
func (r *Repo) AbortOperation() error {
	st := r.detectState()
	if st == "" {
		return fmt.Errorf("no git operation in progress")
	}
	_, err := r.runMutating(context.Background(), nil, st, "--abort")
	return err
}

// ContinueOperation continues the current merge, rebase, cherry-pick, or revert.
func (r *Repo) ContinueOperation() (string, error) {
	st := r.detectState()
	if st == "" {
		return "", fmt.Errorf("no git operation in progress")
	}
	return r.runMutating(context.Background(), []string{"GIT_EDITOR=true"}, st, "--continue")
}

// ResolveConflictFile resolves all conflict blocks in path using strategy ("ours", "theirs", "both") and stages the file.
func (r *Repo) ResolveConflictFile(path, strategy string) error {
	return r.ResolveConflictHunk(path, -1, strategy)
}

// ResolveConflictHunk resolves a single conflict block (hunkIdx >= 0) or all blocks (hunkIdx < 0) in path.
func (r *Repo) ResolveConflictHunk(path string, hunkIdx int, strategy string) error {
	switch strategy {
	case "ours", "theirs", "both":
	default:
		return fmt.Errorf("unknown conflict strategy %q", strategy)
	}
	abs := filepath.Join(r.Root, filepath.FromSlash(path))
	data, err := os.ReadFile(abs)
	if err != nil {
		return err
	}
	resolved, remaining, err := resolveConflictText(string(data), hunkIdx, strategy)
	if err != nil {
		return err
	}
	if err := os.WriteFile(abs, []byte(resolved), 0o644); err != nil {
		return err
	}
	if remaining == 0 {
		return r.StageFile(path)
	}
	return nil
}

func resolveConflictText(src string, targetIdx int, strategy string) (string, int, error) {
	lines := strings.SplitAfter(src, "\n")
	var out strings.Builder
	idx := 0
	remaining := 0
	found := false

	i := 0
	for i < len(lines) {
		if !strings.HasPrefix(lines[i], "<<<<<<<") {
			out.WriteString(lines[i])
			i++
			continue
		}
		found = true
		start := i
		mid := -1
		end := -1
		for j := i + 1; j < len(lines); j++ {
			if mid == -1 && strings.HasPrefix(lines[j], "=======") {
				mid = j
			} else if strings.HasPrefix(lines[j], ">>>>>>>") {
				end = j
				break
			}
		}
		if mid == -1 || end == -1 {
			return "", 0, fmt.Errorf("malformed conflict marker at line %d", start+1)
		}
		if targetIdx < 0 || idx == targetIdx {
			ours := strings.Join(lines[start+1:mid], "")
			theirs := strings.Join(lines[mid+1:end], "")
			switch strategy {
			case "ours":
				out.WriteString(ours)
			case "theirs":
				out.WriteString(theirs)
			case "both":
				out.WriteString(ours)
				out.WriteString(theirs)
			}
		} else {
			remaining++
			for k := start; k <= end; k++ {
				out.WriteString(lines[k])
			}
		}
		idx++
		i = end + 1
	}
	if !found {
		return src, 0, nil
	}
	return out.String(), remaining, nil
}
