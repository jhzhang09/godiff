package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// CheckoutRef fetches refspec from remote and checks it out onto localBranch
// (creating or updating localBranch to FETCH_HEAD).
func (r *Repo) CheckoutRef(ctx context.Context, remote, refspec, localBranch string) (string, error) {
	if remote == "" {
		remote = r.DefaultRemote()
	}
	if err := r.Fetch(ctx, remote, refspec); err != nil {
		return "", err
	}
	return r.runMutating(ctx, nil, "checkout", "-B", localBranch, "FETCH_HEAD")
}

// FileLog returns up to limit commits that modified path (following renames).
func (r *Repo) FileLog(path string, limit int) ([]Commit, error) {
	if !r.HasHead() || strings.TrimSpace(path) == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	out, err := r.Git("log", "--no-color", "--follow", "--format="+logFormat, "-n", strconv.Itoa(limit), "--", path)
	if err != nil {
		return nil, err
	}
	return parseLog(out), nil
}

// BlameLine holds git blame metadata for a single line of a file.
type BlameLine struct {
	Line    int
	Hash    string
	Short   string
	Author  string
	Time    time.Time
	Summary string
	Text    string
}

// Blame runs git blame --porcelain on path (at rev, or working tree if rev == "").
func (r *Repo) Blame(rev, path string) ([]BlameLine, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	args := []string{"blame", "--porcelain"}
	if rev != "" {
		args = append(args, rev)
	}
	args = append(args, "--", path)
	out, err := r.Git(args...)
	if err != nil {
		return nil, err
	}
	return parseBlamePorcelain(out), nil
}

func parseBlamePorcelain(data []byte) []BlameLine {
	type commitMeta struct {
		author  string
		ts      time.Time
		summary string
	}
	meta := map[string]*commitMeta{}
	var result []BlameLine
	lines := strings.Split(string(data), "\n")
	var curHash string
	var curLine int
	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		if ln == "" {
			continue
		}
		if strings.HasPrefix(ln, "\t") {
			m := meta[curHash]
			bl := BlameLine{
				Line: curLine,
				Hash: curHash,
				Text: ln[1:],
			}
			if len(curHash) >= 7 {
				bl.Short = curHash[:7]
			} else {
				bl.Short = curHash
			}
			if m != nil {
				bl.Author = m.author
				bl.Time = m.ts
				bl.Summary = m.summary
			}
			result = append(result, bl)
			continue
		}
		// Header line: <40-hex-sha> <orig-line> <final-line> [<num-lines>]
		fields := strings.Fields(ln)
		if len(fields) >= 3 && len(fields[0]) >= 40 && isHex(fields[0]) {
			curHash = fields[0]
			if n, err := strconv.Atoi(fields[2]); err == nil {
				curLine = n
			}
			if _, ok := meta[curHash]; !ok {
				meta[curHash] = &commitMeta{}
			}
			continue
		}
		m := meta[curHash]
		if m == nil {
			continue
		}
		switch {
		case strings.HasPrefix(ln, "author "):
			m.author = strings.TrimPrefix(ln, "author ")
		case strings.HasPrefix(ln, "author-time "):
			if sec, err := strconv.ParseInt(strings.TrimPrefix(ln, "author-time "), 10, 64); err == nil {
				m.ts = time.Unix(sec, 0)
			}
		case strings.HasPrefix(ln, "summary "):
			m.summary = strings.TrimPrefix(ln, "summary ")
		}
	}
	return result
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return len(s) > 0
}

// WorktreeInfo describes a linked or main Git worktree.
type WorktreeInfo struct {
	Path     string
	Head     string
	Branch   string
	Bare     bool
	Detached bool
	Locked   bool
	Current  bool
}

// Worktrees lists all worktrees registered for this repository.
func (r *Repo) Worktrees() ([]WorktreeInfo, error) {
	out, err := r.Git("worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	return parseWorktrees(out, r.Root), nil
}

func parseWorktrees(out []byte, currentRoot string) []WorktreeInfo {
	norm := func(p string) string {
		if abs, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Clean(abs)
		}
		return filepath.Clean(p)
	}
	curNorm := norm(currentRoot)
	var list []WorktreeInfo
	var cur *WorktreeInfo
	flush := func() {
		if cur != nil && cur.Path != "" {
			cur.Current = norm(cur.Path) == curNorm
			list = append(list, *cur)
		}
		cur = nil
	}
	for line := range strings.Lines(string(out)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			cur = &WorktreeInfo{Path: strings.TrimPrefix(line, "worktree ")}
		case cur == nil:
			continue
		case strings.HasPrefix(line, "HEAD "):
			h := strings.TrimPrefix(line, "HEAD ")
			if len(h) > 7 {
				h = h[:7]
			}
			cur.Head = h
		case strings.HasPrefix(line, "branch "):
			cur.Branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
		case line == "bare":
			cur.Bare = true
		case line == "detached":
			cur.Detached = true
		case strings.HasPrefix(line, "locked"):
			cur.Locked = true
		}
	}
	flush()
	return list
}

// AddWorktree creates a new linked worktree at path for branch (creating a new
// branch with -b when newBranch is true).
func (r *Repo) AddWorktree(path, branch string, newBranch bool) (string, error) {
	path = strings.TrimSpace(path)
	branch = strings.TrimSpace(branch)
	if path == "" {
		return "", fmt.Errorf("worktree path is required")
	}
	args := []string{"worktree", "add"}
	if newBranch && branch != "" {
		args = append(args, "-b", branch, path)
	} else if branch != "" {
		args = append(args, path, branch)
	} else {
		args = append(args, "--detach", path)
	}
	return r.runMutating(context.Background(), nil, args...)
}

// RemoveWorktree removes a linked worktree at path.
func (r *Repo) RemoveWorktree(path string, force bool) (string, error) {
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, path)
	return r.runMutating(context.Background(), nil, args...)
}

// CommitOptions configures optional flags for git commit / amend.
type CommitOptions struct {
	Signoff  bool
	NoVerify bool
}

// CommitChangesWithOptions commits the selected paths with optional flags,
// preserving unrelated staged changes.
func (r *Repo) CommitChangesWithOptions(message string, paths []string, opts CommitOptions) (string, error) {
	if !opts.Signoff && !opts.NoVerify {
		return r.CommitChanges(message, paths)
	}
	msgFile, err := os.CreateTemp("", "godiff-msg-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(msgFile.Name())
	if _, err := msgFile.WriteString(message); err != nil {
		msgFile.Close()
		return "", err
	}
	msgFile.Close()

	var buf bytes.Buffer
	for _, p := range paths {
		buf.WriteString(p)
		buf.WriteByte(0)
	}
	if _, err := run(context.Background(), r.Root, bytes.NewReader(buf.Bytes()), "--literal-pathspecs", "add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
		return "", err
	}
	args := []string{"--literal-pathspecs", "commit", "-F", msgFile.Name()}
	if opts.Signoff {
		args = append(args, "--signoff")
	}
	if opts.NoVerify {
		args = append(args, "--no-verify")
	}
	args = append(args, "--pathspec-from-file=-", "--pathspec-file-nul")
	out, err := run(context.Background(), r.Root, bytes.NewReader(buf.Bytes()), args...)
	r.recordCmd(args[1:], out, err)
	if err != nil {
		return strings.TrimSpace(string(out)), err
	}
	return r.gitString("rev-parse", "--short", "HEAD"), nil
}

// CommitAmendWithOptions amends HEAD with optional paths and CommitOptions.
func (r *Repo) CommitAmendWithOptions(message string, paths []string, opts CommitOptions) (string, error) {
	if !opts.Signoff && !opts.NoVerify {
		return r.CommitAmend(message, paths)
	}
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

	extra := []string{"commit", "--amend", "-F", msgFile.Name()}
	if opts.Signoff {
		extra = append(extra, "--signoff")
	}
	if opts.NoVerify {
		extra = append(extra, "--no-verify")
	}
	if len(paths) > 0 {
		var buf bytes.Buffer
		for _, p := range paths {
			buf.WriteString(p)
			buf.WriteByte(0)
		}
		if _, err := run(context.Background(), r.Root, bytes.NewReader(buf.Bytes()), "--literal-pathspecs", "add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return "", err
		}
		args := append([]string{"--literal-pathspecs"}, extra...)
		args = append(args, "--pathspec-from-file=-", "--pathspec-file-nul")
		out, err := run(context.Background(), r.Root, bytes.NewReader(buf.Bytes()), args...)
		r.recordCmd(extra, out, err)
		if err != nil {
			return strings.TrimSpace(string(out)), err
		}
		return r.gitString("rev-parse", "--short", "HEAD"), nil
	}
	out, err := r.runMutating(context.Background(), nil, extra...)
	if err != nil {
		return out, err
	}
	return r.gitString("rev-parse", "--short", "HEAD"), nil
}

// RewordHead updates the commit message of HEAD without modifying staged files.
func (r *Repo) RewordHead(message string) (string, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return "", fmt.Errorf("commit message cannot be empty")
	}
	msgFile, err := os.CreateTemp("", "godiff-reword-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(msgFile.Name())
	if _, err := msgFile.WriteString(message); err != nil {
		msgFile.Close()
		return "", err
	}
	msgFile.Close()
	out, err := r.runMutating(context.Background(), nil, "commit", "--amend", "--only", "-F", msgFile.Name())
	if err != nil {
		return out, err
	}
	return r.gitString("rev-parse", "--short", "HEAD"), nil
}

// SquashLastCommits squashes the top count commits on HEAD into a single commit
// with message. Requires count >= 2 and a clean index so unrelated staged work
// is not accidentally mixed in.
func (r *Repo) SquashLastCommits(count int, message string) (string, error) {
	if count < 2 {
		return "", fmt.Errorf("squash requires at least 2 commits")
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return "", fmt.Errorf("commit message cannot be empty")
	}
	// Guard against staged changes in index before soft-resetting.
	if staged, err := r.Git("diff", "--cached", "--name-only"); err == nil && len(bytes.TrimSpace(staged)) > 0 {
		return "", fmt.Errorf("please unstage or commit staged changes before squashing")
	}
	target := fmt.Sprintf("HEAD~%d", count)
	if _, err := r.Resolve(target); err != nil {
		return "", fmt.Errorf("cannot squash %d commits: %w", count, err)
	}
	origHead := r.HeadHash()
	if out, err := r.runMutating(context.Background(), nil, "reset", "--soft", target); err != nil {
		return out, err
	}
	msgFile, err := os.CreateTemp("", "godiff-squash-*")
	if err != nil {
		_, _ = r.runMutating(context.Background(), nil, "reset", "--soft", origHead)
		return "", err
	}
	defer os.Remove(msgFile.Name())
	if _, err := msgFile.WriteString(message); err != nil {
		msgFile.Close()
		_, _ = r.runMutating(context.Background(), nil, "reset", "--soft", origHead)
		return "", err
	}
	msgFile.Close()
	out, err := r.runMutating(context.Background(), nil, "commit", "-F", msgFile.Name())
	if err != nil {
		_, _ = r.runMutating(context.Background(), nil, "reset", "--soft", origHead)
		return out, err
	}
	return r.gitString("rev-parse", "--short", "HEAD"), nil
}
