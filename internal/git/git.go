// Package git reads the changes of a repository and commits them, through
// the git command line.
package git

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/proc"
)

// EmptyTree is the hash of git's empty tree, the base of a repository
// without commits.
const EmptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// Repo is a git repository's work tree.
type Repo struct {
	Root      string
	OnCommand func(CmdLogEntry)

	cmdMu  sync.Mutex
	cmdLog []CmdLogEntry
}

// ErrNotRepository is returned by Open for a directory outside any work
// tree.
var ErrNotRepository = errors.New("not a git repository")

// Open finds the repository holding dir.
func Open(dir string) (*Repo, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if fi, err := os.Stat(abs); err != nil {
		return nil, err
	} else if !fi.IsDir() {
		abs = filepath.Dir(abs)
	}
	out, err := run(context.Background(), abs, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", abs, ErrNotRepository)
	}
	return &Repo{Root: strings.TrimSpace(string(out))}, nil
}

// Error is a git command that failed, with what it printed.
type Error struct {
	Args   []string
	Stderr string
	Err    error
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		msg = e.Err.Error()
	}
	return "git " + strings.Join(e.Args, " ") + ": " + msg
}

func (e *Error) Unwrap() error { return e.Err }

var (
	binaryOnce sync.Once
	binaryPath string
)

// binary returns the git to run. On macOS, /usr/bin/git is a shim that
// finds the developer tools' git each time it runs, which doubles what
// starting git takes: the git it would run is found once instead.
func binary() string {
	binaryOnce.Do(func() {
		binaryPath = "git"
		path, err := exec.LookPath("git")
		if err != nil {
			return
		}
		binaryPath = path
		if runtime.GOOS != "darwin" || path != "/usr/bin/git" {
			return
		}
		// xcode-select prints the developer directory without asking to
		// install the tools, as xcrun would.
		out, err := exec.Command("/usr/bin/xcode-select", "-p").Output()
		if err != nil {
			return
		}
		real := filepath.Join(strings.TrimSpace(string(out)), "usr", "bin", "git")
		if fi, err := os.Stat(real); err == nil && !fi.IsDir() {
			binaryPath = real
		}
	})
	return binaryPath
}

func run(ctx context.Context, dir string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, binary(), args...)
	proc.HideConsole(cmd)
	cmd.Dir = dir
	cmd.Stdin = stdin
	// Reading must not take the index lock from the user's own git
	// commands, and must print paths and messages the same everywhere.
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C", "GIT_PAGER=cat", "GIT_TERMINAL_PROMPT=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if debug {
		start := time.Now()
		defer func() { log.Printf("git %s: %v", strings.Join(args, " "), time.Since(start)) }()
	}
	if err := cmd.Run(); err != nil {
		return stdout.Bytes(), &Error{Args: args, Stderr: stderr.String(), Err: err}
	}
	return stdout.Bytes(), nil
}

// debug logs every git command with how long it took.
var debug = os.Getenv("GODIFF_DEBUG") != ""

// Git runs git in the repository and returns what it printed.
func (r *Repo) Git(args ...string) ([]byte, error) {
	return run(context.Background(), r.Root, nil, args...)
}

func (r *Repo) gitString(args ...string) string {
	out, err := r.Git(args...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Branch returns the name of the branch checked out, or the abbreviated
// commit of a detached HEAD.
func (r *Repo) Branch() string {
	if b := r.gitString("symbolic-ref", "--short", "-q", "HEAD"); b != "" {
		return b
	}
	return r.gitString("rev-parse", "--short", "HEAD")
}

// ConfigValue returns a value of git's configuration, "" when unset.
func (r *Repo) ConfigValue(key string) string {
	return r.gitString("config", "--get", key)
}

// HasHead reports whether the repository has a commit.
func (r *Repo) HasHead() bool {
	_, err := r.Git("rev-parse", "--verify", "-q", "HEAD")
	return err == nil
}

// Resolve returns the full hash of a revision.
func (r *Repo) Resolve(rev string) (string, error) {
	out, err := r.Git("rev-parse", "--verify", "-q", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("unknown revision %q", rev)
	}
	return strings.TrimSpace(string(out)), nil
}

// diffArgs are the options of every diff: no colors, external tools or
// prefixes of the user's configuration, and renames detected.
func diffArgs(opts Options) []string {
	args := []string{"-c", "core.quotePath=false", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/", "-M", "-U3", "--submodule=short"}
	if opts.IgnoreWhitespace {
		args = append(args, "-w")
	} else if !opts.ShowWhitespace {
		args = append(args, "--ignore-space-at-eol", "-w")
	}
	return args
}

// Options change how changes are read.
type Options struct {
	// ShowWhitespace keeps changes of whitespace alone.
	ShowWhitespace bool
	// IgnoreWhitespace ignores all whitespace changes (-w).
	IgnoreWhitespace bool
}

// maxPatch is the size of patch beyond which a file's lines are not shown.
const maxPatch = 4 << 20

// WorkingTree returns the changes of the work tree and the index against
// HEAD, untracked files included.
func (r *Repo) WorkingTree(opts Options) ([]*diff.File, error) {
	base := "HEAD"
	if !r.HasHead() {
		base = EmptyTree
	}
	args := append(diffArgs(opts), base, "--")
	out, err := r.Git(args...)
	if err != nil {
		return nil, err
	}
	files := diff.Parse(out)
	untracked, err := r.untrackedFiles()
	if err != nil {
		return nil, err
	}
	files = append(files, untracked...)
	r.markConflicts(files)
	r.markGenerated(files, "")
	SortFiles(files)
	return files, nil
}

// maxUntracked is the number of untracked files listed one by one.
const maxUntracked = 1000

// untrackedFiles returns the changes of the untracked files, with
// directories of build output and dependencies as one row each.
func (r *Repo) untrackedFiles() ([]*diff.File, error) {
	paths, err := r.Untracked()
	if err != nil {
		return nil, err
	}
	var files []*diff.File
	for i, path := range paths {
		if i == maxUntracked {
			more := len(paths) - maxUntracked
			files = append(files, &diff.File{
				Path: fmt.Sprintf("Untracked files not shown (%d more)", more), Status: diff.Untracked, Directory: true,
				Note: fmt.Sprintf("%d untracked files are not shown.", more), Fingerprint: fmt.Sprint("more:", more),
			})
			break
		}
		files = append(files, r.untrackedFile(path))
	}
	args := []string{"-c", "core.quotePath=false", "ls-files", "--others", "--exclude-standard", "--directory", "-z", "--"}
	for _, g := range generatedDirs {
		args = append(args, g, ":(glob)**/"+g+"/")
	}
	if out, err := r.Git(args...); err == nil {
		seen := map[string]bool{}
		for _, p := range bytes.Split(out, []byte{0}) {
			dir := strings.TrimSuffix(string(p), "/")
			if dir == "" || seen[dir] {
				continue
			}
			seen[dir] = true
			files = append(files, &diff.File{
				Path: dir, OldPath: dir, Status: diff.Untracked, Directory: true,
				Note: "Untracked directory is collapsed by default.", Fingerprint: "dir:" + dir,
			})
		}
	}
	for _, f := range files {
		f.OldPath = f.Path
	}
	return files, nil
}

// untrackedFile makes the change of a new file from its content.
func (r *Repo) untrackedFile(path string) *diff.File {
	full := filepath.Join(r.Root, filepath.FromSlash(path))
	fi, err := os.Lstat(full)
	if err != nil {
		return &diff.File{Path: path, OldPath: path, Status: diff.Untracked}
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		target, _ := os.Readlink(full)
		return diff.NewFileFromContent(path, []byte(target), diff.Untracked)
	}
	if fi.Size() > maxPatch {
		f := &diff.File{Path: path, OldPath: path, Status: diff.Untracked, TooLarge: true}
		f.Fingerprint = fmt.Sprintf("%s:%d:%d", path, fi.Size(), fi.ModTime().UnixNano())
		return f
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return &diff.File{Path: path, OldPath: path, Status: diff.Untracked}
	}
	return diff.NewFileFromContent(path, data, diff.Untracked)
}

// Untracked returns the paths of the untracked files that are not
// ignored, outside directories of build output and dependencies.
func (r *Repo) Untracked() ([]string, error) {
	args := []string{"-c", "core.quotePath=false", "ls-files", "--others", "--exclude-standard", "-z", "--", "."}
	for _, g := range generatedDirs {
		args = append(args, ":(exclude)"+g+"/**", ":(exclude)**/"+g+"/**")
	}
	out, err := r.Git(args...)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range bytes.Split(out, []byte{0}) {
		if len(p) > 0 {
			paths = append(paths, string(p))
		}
	}
	slices.Sort(paths)
	return paths, nil
}

// markConflicts marks the files with merge conflicts.
func (r *Repo) markConflicts(files []*diff.File) {
	out, err := r.Git("diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil || len(out) == 0 {
		return
	}
	conflicted := map[string]bool{}
	for _, p := range bytes.Split(out, []byte{0}) {
		conflicted[string(p)] = true
	}
	for _, f := range files {
		if conflicted[f.Path] {
			f.Status = diff.Conflict
		}
	}
}

// StatusSignature returns a value that changes when the work tree's
// changes do, cheaply, to notice edits made outside the app.
// HeadHash returns the current HEAD commit hash, or "" on an unborn/error repo.
func (r *Repo) HeadHash() string {
	out, err := r.Git("--no-optional-locks", "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Fingerprint is a snapshot of the working tree and index state used to
// notice edits made outside the app. Signature changes whenever any
// record changes; Records keeps one value per path (the porcelain
// record plus the file's mode/size/mtime) so callers can tell which
// paths changed.
type Fingerprint struct {
	Signature string
	Records   map[string]string
}

// DiffFingerprints returns the sorted paths whose record differs
// between two fingerprints: added, removed, or modified paths.
func DiffFingerprints(old, new map[string]string) []string {
	var changed []string
	for path, rec := range new {
		if o, ok := old[path]; !ok || o != rec {
			changed = append(changed, path)
		}
	}
	for path := range old {
		if _, ok := new[path]; !ok {
			changed = append(changed, path)
		}
	}
	slices.Sort(changed)
	return changed
}

// StatusSignature returns a string that changes when the working tree
// or index changes. A failure is reported as an error, never as a
// signature, so a transient git failure cannot look like an edit.
func (r *Repo) StatusSignature() (string, error) {
	fp, err := r.StatusFingerprint()
	if err != nil {
		return "", err
	}
	return fp.Signature, nil
}

// StatusFingerprint snapshots the working tree and index, cheaply, to
// notice edits made outside the app.
func (r *Repo) StatusFingerprint() (Fingerprint, error) {
	out, err := r.Git("--no-optional-locks", "-c", "core.quotePath=false", "status", "--porcelain=v2", "--branch", "-z", "-uall")
	if err != nil {
		return Fingerprint{}, err
	}
	fp := Fingerprint{Records: map[string]string{}}
	var b strings.Builder
	b.Write(out)
	// A file changed twice has the same status: its size and time tell.
	fields := bytes.Split(out, []byte{0})
	for i := 0; i < len(fields); i++ {
		rec := string(fields[i])
		var path string
		switch {
		case strings.HasPrefix(rec, "? "):
			path = rec[2:]
		case strings.HasPrefix(rec, "1 "):
			path = nthField(rec, 8)
		case strings.HasPrefix(rec, "2 "):
			path = nthField(rec, 9)
			i++ // the original path
		case strings.HasPrefix(rec, "u "):
			path = nthField(rec, 10)
		}
		if path == "" {
			continue
		}
		meta := "missing"
		if fi, err := os.Lstat(filepath.Join(r.Root, filepath.FromSlash(path))); err == nil {
			meta = fmt.Sprintf("%d:%d:%d", fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
		}
		fmt.Fprintf(&b, "|%s:%s", path, meta)
		fp.Records[path] += rec + "|" + meta + "\n"
	}
	fp.Signature = b.String()
	return fp, nil
}

// nthField returns what follows the nth space of a record.
func nthField(rec string, n int) string {
	for range n {
		i := strings.IndexByte(rec, ' ')
		if i < 0 {
			return ""
		}
		rec = rec[i+1:]
	}
	return rec
}

// Commit is a commit of the history.
type Commit struct {
	Hash      string
	Short     string
	Parents   []string
	Author    string
	Email     string
	Time      time.Time
	Subject   string
	Body      string
	Refs      string
	Additions int
	Deletions int
	Files     int
}

const logFormat = "%H%x1f%h%x1f%P%x1f%an%x1f%ae%x1f%at%x1f%D%x1f%s%x1f%b%x1e"

// Log returns n commits of the history of HEAD, after skipping skip.
func (r *Repo) Log(skip, n int) ([]Commit, error) {
	if !r.HasHead() {
		return nil, nil
	}
	out, err := r.Git("log", "--no-color", "--format="+logFormat, "--skip="+strconv.Itoa(skip), "-n", strconv.Itoa(n), "HEAD", "--")
	if err != nil {
		return nil, err
	}
	return parseLog(out), nil
}

// LogAll returns n commits across all branches, remotes, and tags in topological order, after skipping skip.
func (r *Repo) LogAll(skip, n int) ([]Commit, error) {
	return r.LogRef("", skip, n)
}

// LogRef returns n commits for ref (or all branches/remotes/tags when ref is "" or "--all")
// in topological order, excluding noisy stash helper commits.
func (r *Repo) LogRef(ref string, skip, n int) ([]Commit, error) {
	if !r.HasHead() {
		return nil, nil
	}
	args := []string{"log", "--no-color", "--topo-order"}
	if ref == "" || ref == "--all" {
		args = append(args, "--branches", "--remotes", "--tags")
	} else {
		args = append(args, ref)
	}
	args = append(args, "--format="+logFormat, "--skip="+strconv.Itoa(skip), "-n", strconv.Itoa(n), "--")
	out, err := r.Git(args...)
	if err != nil {
		return nil, err
	}
	return parseLog(out), nil
}

// CommitInfo returns a commit.
func (r *Repo) CommitInfo(rev string) (Commit, error) {
	out, err := r.Git("log", "--no-color", "--format="+logFormat, "-n", "1", rev, "--")
	if err != nil {
		return Commit{}, err
	}
	commits := parseLog(out)
	if len(commits) == 0 {
		return Commit{}, fmt.Errorf("unknown revision %q", rev)
	}
	return commits[0], nil
}

func parseLog(out []byte) []Commit {
	var commits []Commit
	for _, rec := range bytes.Split(out, []byte{0x1e}) {
		rec = bytes.TrimLeft(rec, "\n")
		if len(rec) == 0 {
			continue
		}
		f := strings.SplitN(string(rec), "\x1f", 9)
		if len(f) < 9 {
			continue
		}
		sec, _ := strconv.ParseInt(f[5], 10, 64)
		c := Commit{
			Hash: f[0], Short: f[1], Author: f[3], Email: f[4],
			Time: time.Unix(sec, 0), Refs: f[6], Subject: f[7], Body: strings.TrimSpace(f[8]),
		}
		if f[2] != "" {
			c.Parents = strings.Fields(f[2])
		}
		commits = append(commits, c)
	}
	return commits
}

// CommitDiff returns the changes of a commit against its first parent.
func (r *Repo) CommitDiff(c Commit, opts Options) ([]*diff.File, error) {
	base := EmptyTree
	if len(c.Parents) > 0 {
		base = c.Parents[0]
	}
	args := append(diffArgs(opts), base, c.Hash, "--")
	out, err := r.Git(args...)
	if err != nil {
		return nil, err
	}
	files := diff.Parse(out)
	r.markGenerated(files, c.Hash)
	SortFiles(files)
	return files, nil
}

// MultiCommitDiff returns the combined diff of one or more commits.
// When the commits form a contiguous chain, a single net diff from the oldest
// commit's first parent to the newest commit is returned with non-empty oldRev/newRev.
// Otherwise, per-commit diffs are merged by path and fileRevs records single-commit
// revision pairs where available.
func (r *Repo) MultiCommitDiff(hashes []string, opts Options) (files []*diff.File, commits []Commit, oldRev, newRev string, fileRevs map[string][2]string, err error) {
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
		return nil, nil, "", "", nil, errors.New("no commits selected")
	}

	ordered := uniq
	if len(uniq) > 1 {
		args := append([]string{"rev-list", "--no-walk", "--reverse"}, uniq...)
		if out, rErr := r.Git(args...); rErr == nil {
			var revList []string
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				if s := strings.TrimSpace(line); s != "" {
					revList = append(revList, s)
				}
			}
			if len(revList) == len(uniq) {
				ordered = revList
			}
		}
	}

	for _, h := range ordered {
		c, cErr := r.CommitInfo(h)
		if cErr != nil {
			return nil, nil, "", "", nil, cErr
		}
		commits = append(commits, c)
	}

	if len(commits) == 1 {
		c := commits[0]
		files, err = r.CommitDiff(c, opts)
		if err != nil {
			return nil, commits, "", "", nil, err
		}
		oldRev = EmptyTree
		if len(c.Parents) > 0 {
			oldRev = c.Parents[0]
		}
		return files, commits, oldRev, c.Hash, nil, nil
	}

	oldest := commits[0]
	newest := commits[len(commits)-1]
	base := EmptyTree
	if len(oldest.Parents) > 0 {
		base = oldest.Parents[0]
	}

	contiguous := false
	countArg := newest.Hash
	if base != EmptyTree {
		countArg = base + ".." + newest.Hash
	}
	// 不同分支上的提交数可能恰好相等，只有成员完全匹配时才能按区间取差异。
	if out, cErr := r.Git("rev-list", "--max-count="+strconv.Itoa(len(commits)+1), countArg); cErr == nil {
		members := strings.Fields(string(out))
		if len(members) == len(commits) {
			actual := make(map[string]bool, len(members))
			for _, hash := range members {
				actual[hash] = true
			}
			contiguous = true
			for _, commit := range commits {
				if !actual[commit.Hash] {
					contiguous = false
					break
				}
			}
		}
	}

	if contiguous {
		args := append(diffArgs(opts), base, newest.Hash, "--")
		out, dErr := r.Git(args...)
		if dErr != nil {
			return nil, commits, "", "", nil, dErr
		}
		files = diff.Parse(out)
		r.markGenerated(files, newest.Hash)
		SortFiles(files)
		return files, commits, base, newest.Hash, nil, nil
	}

	byPath := map[string]*diff.File{}
	touchCount := map[string]int{}
	fileRevs = map[string][2]string{}
	for _, c := range commits {
		cFiles, dErr := r.CommitDiff(c, opts)
		if dErr != nil {
			return nil, commits, "", "", nil, dErr
		}
		cOld := EmptyTree
		if len(c.Parents) > 0 {
			cOld = c.Parents[0]
		}
		for _, cf := range cFiles {
			touchCount[cf.Path]++
			existing := byPath[cf.Path]
			if existing == nil {
				cp := *cf
				cp.Hunks = slices.Clone(cf.Hunks)
				byPath[cf.Path] = &cp
				fileRevs[cf.Path] = [2]string{cOld, c.Hash}
			} else {
				existing.Hunks = append(existing.Hunks, cf.Hunks...)
				existing.Additions += cf.Additions
				existing.Deletions += cf.Deletions
				sum := sha1.Sum([]byte(existing.Fingerprint + "\x00" + cf.Fingerprint))
				existing.Fingerprint = hex.EncodeToString(sum[:])
				delete(fileRevs, cf.Path)
			}
		}
	}
	for _, f := range byPath {
		files = append(files, f)
	}
	r.markGenerated(files, newest.Hash)
	SortFiles(files)
	return files, commits, "", "", fileRevs, nil
}

// MergeBase returns the merge base of two revisions.
func (r *Repo) MergeBase(a, b string) (string, error) {
	out, err := r.Git("merge-base", a, b)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Compare returns the changes of the work tree, committed or not, since it
// branched from base.
func (r *Repo) Compare(base string, opts Options) ([]*diff.File, string, error) {
	mb, err := r.MergeBase(base, "HEAD")
	if err != nil {
		return nil, "", fmt.Errorf("no common ancestor of %s and HEAD", base)
	}
	args := append(diffArgs(opts), mb, "--")
	out, err := r.Git(args...)
	if err != nil {
		return nil, "", err
	}
	files := diff.Parse(out)
	untracked, err := r.untrackedFiles()
	if err != nil {
		return nil, "", err
	}
	files = append(files, untracked...)
	r.markGenerated(files, "")
	SortFiles(files)
	return files, mb, nil
}

// ParseRange splits a..b or a...b into its base and head revisions.
// Empty sides default to HEAD.
func ParseRange(spec string) (base, head string, threeDot, ok bool) {
	spec = strings.TrimSpace(spec)
	if idx := strings.Index(spec, "..."); idx >= 0 {
		base = spec[:idx]
		head = spec[idx+3:]
		threeDot = true
		ok = true
	} else if idx := strings.Index(spec, ".."); idx >= 0 {
		base = spec[:idx]
		head = spec[idx+2:]
		ok = true
	}
	if !ok {
		return "", "", false, false
	}
	if base == "" {
		base = "HEAD"
	}
	if head == "" {
		head = "HEAD"
	}
	if strings.Contains(base, "..") || strings.Contains(head, "..") {
		return "", "", false, false
	}
	return base, head, threeDot, true
}

// RangeDiff returns the changes of a..b (direct) or a...b (merge-base),
// along with the resolved old and new revisions.
func (r *Repo) RangeDiff(spec string, opts Options) ([]*diff.File, string, string, error) {
	baseSpec, headSpec, threeDot, ok := ParseRange(spec)
	if !ok {
		return nil, "", "", fmt.Errorf("invalid range %q", spec)
	}
	baseHash, err := r.Resolve(baseSpec)
	if err != nil {
		return nil, "", "", err
	}
	headHash, err := r.Resolve(headSpec)
	if err != nil {
		return nil, "", "", err
	}
	oldRev := baseHash
	if threeDot {
		mb, err := r.MergeBase(baseHash, headHash)
		if err != nil {
			return nil, "", "", fmt.Errorf("no common ancestor of %s and %s", shortRev(baseHash), shortRev(headHash))
		}
		oldRev = mb
	}
	args := append(diffArgs(opts), oldRev, headHash, "--")
	out, err := r.Git(args...)
	if err != nil {
		return nil, "", "", err
	}
	files := diff.Parse(out)
	r.markGenerated(files, headHash)
	SortFiles(files)
	return files, oldRev, headHash, nil
}

// WorkingTreeSplit returns staged changes (index vs HEAD) and unstaged
// changes (worktree vs index, plus untracked files) as separate entries.
func (r *Repo) WorkingTreeSplit(opts Options) ([]*diff.File, error) {
	base := "HEAD"
	if !r.HasHead() {
		base = EmptyTree
	}
	stagedArgs := append(diffArgs(opts), "--cached", base, "--")
	stagedOut, err := r.Git(stagedArgs...)
	if err != nil {
		return nil, err
	}
	staged := diff.Parse(stagedOut)
	for _, f := range staged {
		f.Section = diff.SectionStaged
		f.Fingerprint = "staged:" + f.Fingerprint
	}
	r.markGenerated(staged, "")
	SortFiles(staged)

	unstagedArgs := append(diffArgs(opts), "--")
	unstagedOut, err := r.Git(unstagedArgs...)
	if err != nil {
		return nil, err
	}
	unstaged := diff.Parse(unstagedOut)
	untracked, err := r.untrackedFiles()
	if err != nil {
		return nil, err
	}
	unstaged = append(unstaged, untracked...)
	for _, f := range unstaged {
		f.Section = diff.SectionUnstaged
		f.Fingerprint = "unstaged:" + f.Fingerprint
	}
	r.markConflicts(unstaged)
	r.markGenerated(unstaged, "")
	SortFiles(unstaged)

	return append(staged, unstaged...), nil
}

// StageFile stages a working-tree file (including deletions and untracked files).
func (r *Repo) StageFile(path string) error {
	_, err := r.Git("--literal-pathspecs", "add", "-A", "--", path)
	return err
}

// UnstageFile removes a file's changes from the index without touching the worktree.
func (r *Repo) UnstageFile(path string) error {
	if !r.HasHead() {
		_, err := r.Git("--literal-pathspecs", "rm", "--cached", "-f", "--", path)
		return err
	}
	_, err := r.Git("--literal-pathspecs", "reset", "-q", "HEAD", "--", path)
	return err
}

// StagePatch applies a unified diff patch to the index.
func (r *Repo) StagePatch(patch string) error {
	_, err := run(context.Background(), r.Root, strings.NewReader(patch), "apply", "--cached", "--unidiff-zero", "-")
	return err
}

// UnstagePatch reverses a unified diff patch from the index.
func (r *Repo) UnstagePatch(patch string) error {
	_, err := run(context.Background(), r.Root, strings.NewReader(patch), "apply", "--cached", "-R", "--unidiff-zero", "-")
	return err
}

// DiscardPatch reverses a unified diff patch from the working tree.
func (r *Repo) DiscardPatch(patch string) error {
	out, err := run(context.Background(), r.Root, strings.NewReader(patch), "apply", "-R", "--unidiff-zero", "-")
	r.recordCmd([]string{"apply", "-R", "--unidiff-zero", "-"}, out, err)
	return err
}

// CommitChanges commits the files at paths, staged from the work tree as
// they are, with a message, and returns the new commit's short hash. Other
// changes staged in the index stay staged and out of the commit.
func (r *Repo) CommitChanges(message string, paths []string) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", errors.New("the commit message is empty")
	}
	if len(paths) == 0 {
		return "", errors.New("no files to commit")
	}
	pathspecs := func() io.Reader {
		var b bytes.Buffer
		for _, p := range paths {
			b.WriteString(p)
			b.WriteByte(0)
		}
		return &b
	}
	// Stage the files chosen, deleted ones included.
	if _, err := run(context.Background(), r.Root, pathspecs(), "--literal-pathspecs", "add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
		return "", err
	}
	msg, err := os.CreateTemp("", "godiff-message-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(msg.Name())
	if _, err := msg.WriteString(message); err != nil {
		msg.Close()
		return "", err
	}
	msg.Close()
	out, err := run(context.Background(), r.Root, pathspecs(), "--literal-pathspecs", "commit", "-F", msg.Name(), "--pathspec-from-file=-", "--pathspec-file-nul")
	r.recordCmd([]string{"commit", "-m", message}, out, err)
	if err != nil {
		return "", err
	}
	return r.gitString("rev-parse", "--short", "HEAD"), nil
}

// Contents reads files of revisions in one git process: each spec is
// "rev:path", or ":path" for the index. Missing files are nil.
type Contents struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
}

// NewContents starts git cat-file for the repository.
func (r *Repo) NewContents() (*Contents, error) {
	cmd := exec.Command(binary(), "cat-file", "--batch")
	proc.HideConsole(cmd)
	cmd.Dir = r.Root
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &Contents{cmd: cmd, stdin: stdin, stdout: bufio.NewReaderSize(stdout, 64*1024)}, nil
}

// Read returns the content of rev:path, nil when there is none.
func (c *Contents) Read(rev, path string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if strings.ContainsAny(path, "\n") {
		return nil, nil
	}
	if _, err := fmt.Fprintf(c.stdin, "%s:%s\n", rev, path); err != nil {
		return nil, err
	}
	header, err := c.stdout.ReadString('\n')
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(header)
	if len(fields) < 3 || fields[len(fields)-1] == "missing" {
		return nil, nil
	}
	size, err := strconv.Atoi(fields[2])
	if err != nil {
		return nil, fmt.Errorf("cat-file: %q", header)
	}
	data := make([]byte, size+1) // and the newline after it
	if _, err := io.ReadFull(c.stdout, data); err != nil {
		return nil, err
	}
	return data[:size], nil
}

// Close stops git cat-file.
func (c *Contents) Close() error {
	c.stdin.Close()
	return c.cmd.Wait()
}

// ReadWorkTree reads a file of the work tree, nil when there is none.
func (r *Repo) ReadWorkTree(path string) []byte {
	data, err := os.ReadFile(filepath.Join(r.Root, filepath.FromSlash(path)))
	if err != nil {
		return nil
	}
	return data
}

// Remote is a remote of the repository.
type Remote struct {
	Name, URL string
}

// Remotes returns the repository's remotes, in the order of its
// configuration.
func (r *Repo) Remotes() []Remote {
	out, err := r.Git("config", "--get-regexp", `^remote\..*\.url$`)
	if err != nil {
		return nil
	}
	var remotes []Remote
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		key, url, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".url")
		remotes = append(remotes, Remote{Name: name, URL: strings.TrimSpace(url)})
	}
	return remotes
}

// HasCommit reports whether the repository holds a commit.
func (r *Repo) HasCommit(rev string) bool {
	_, err := r.Git("cat-file", "-e", rev+"^{commit}")
	return err == nil
}

// Fetch fetches refs of a remote, or of a URL, without their tags and
// without asking for credentials: what it fetches is kept by the refs
// alone, or until git collects it.
func (r *Repo) Fetch(ctx context.Context, remote string, refspecs ...string) error {
	args := append([]string{"-c", "credential.interactive=never", "fetch", "--no-tags", "--quiet", "--no-recurse-submodules", remote}, refspecs...)
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary(), args...)
	proc.HideConsole(cmd)
	cmd.Dir = r.Root
	// SSH must fail rather than wait for a passphrase no one can type.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "GIT_SSH_COMMAND="+sshCommand())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return &Error{Args: args, Stderr: stderr.String(), Err: err}
	}
	return nil
}

// sshCommand is the user's ssh, told never to ask anything.
func sshCommand() string {
	ssh := os.Getenv("GIT_SSH_COMMAND")
	if ssh == "" {
		ssh = "ssh"
	}
	return ssh + " -o BatchMode=yes"
}

// Range returns the changes of head since it branched from base, as a pull
// request shows them: against their merge base, which it returns too.
func (r *Repo) Range(base, head string, opts Options) ([]*diff.File, string, error) {
	mb, err := r.MergeBase(base, head)
	if err != nil {
		return nil, "", fmt.Errorf("no common ancestor of %s and %s", shortRev(base), shortRev(head))
	}
	args := append(diffArgs(opts), mb, head, "--")
	out, err := r.Git(args...)
	if err != nil {
		return nil, "", err
	}
	files := diff.Parse(out)
	r.markGenerated(files, head)
	SortFiles(files)
	return files, mb, nil
}

// Subjects returns the subjects of the commits of base..head, oldest
// first.
func (r *Repo) Subjects(base, head string, limit int) []string {
	out, err := r.Git("log", "--no-color", "--reverse", "--format=%h %s", "-n", strconv.Itoa(limit), base+".."+head, "--")
	if err != nil {
		return nil
	}
	var subjects []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l != "" {
			subjects = append(subjects, l)
		}
	}
	return subjects
}

func shortRev(rev string) string {
	if len(rev) > 7 {
		return rev[:7]
	}
	return rev
}
