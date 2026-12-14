package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/diff"
	"github.com/egoist/godiff/internal/git"
	"github.com/egoist/godiff/internal/github"
	"github.com/egoist/godiff/internal/gitlab"
)

type ghRemote struct {
	repo   github.Repo
	remote string
}

func (g ghRemote) ok() bool { return !g.repo.IsZero() }

type glRemote struct {
	repo   gitlab.Repo
	remote string
}

func (g glRemote) ok() bool { return !g.repo.IsZero() }

func findGitHubRemote(repo *git.Repo, want github.Repo) (ghRemote, bool) {
	if repo == nil {
		return ghRemote{}, false
	}
	var found []ghRemote
	for _, r := range repo.Remotes() {
		gr, ok := github.ParseRemote(r.URL)
		if !ok {
			continue
		}
		if !want.IsZero() {
			if strings.EqualFold(gr.String(), want.String()) {
				return ghRemote{repo: gr, remote: r.Name}, true
			}
			continue
		}
		found = append(found, ghRemote{repo: gr, remote: r.Name})
	}
	for _, name := range []string{"upstream", "origin"} {
		for _, f := range found {
			if f.remote == name {
				return f, true
			}
		}
	}
	if len(found) > 0 {
		return found[0], true
	}
	return ghRemote{}, false
}

func findGitLabRemote(repo *git.Repo, want gitlab.Repo) (glRemote, bool) {
	if repo == nil {
		return glRemote{}, false
	}
	var found []glRemote
	for _, r := range repo.Remotes() {
		gr, ok := gitlab.ParseRemote(r.URL)
		if !ok {
			continue
		}
		if !want.IsZero() {
			if strings.EqualFold(gr.ProjectPath, want.ProjectPath) {
				return glRemote{repo: gr, remote: r.Name}, true
			}
			continue
		}
		found = append(found, glRemote{repo: gr, remote: r.Name})
	}
	for _, name := range []string{"upstream", "origin"} {
		for _, f := range found {
			if f.remote == name {
				return f, true
			}
		}
	}
	if len(found) > 0 {
		return found[0], true
	}
	return glRemote{}, false
}

func pullSource(repo github.Repo, n int) source {
	return source{kind: sourcePull, ref: fmt.Sprintf("%s#%d", repo, n)}
}

func mrSource(repo gitlab.Repo, iid int) source {
	return source{kind: sourceMergeRequest, ref: fmt.Sprintf("%s!%d", repo, iid)}
}

func (s source) pull() (github.Repo, int) {
	repo, n, _ := github.ParsePull(s.ref)
	return repo, n
}

func (s source) mergeRequest() (gitlab.Repo, int) {
	repo, n, _ := gitlab.ParseMergeRequest(s.ref)
	return repo, n
}

func resolvePull(repo *git.Repo, ref string) (string, error) {
	gh, n, ok := github.ParsePull(ref)
	if !ok {
		if v, err := strconv.Atoi(strings.TrimPrefix(ref, "#")); err == nil && v > 0 {
			n, ok = v, true
		}
	}
	if !ok {
		return "", fmt.Errorf("%q names no pull request: use 123, owner/repo#123, or its URL", ref)
	}
	r, found := findGitHubRemote(repo, gh)
	if !found {
		if gh.IsZero() {
			return "", fmt.Errorf("%s has no remote on GitHub", repo.Root)
		}
		return "", fmt.Errorf("%s has no remote of %s", repo.Root, gh)
	}
	return pullSource(r.repo, n).ref, nil
}

func resolveMergeRequest(repo *git.Repo, ref string) (string, error) {
	gl, n, ok := gitlab.ParseMergeRequest(ref)
	if !ok {
		if v, err := strconv.Atoi(strings.TrimPrefix(ref, "!")); err == nil && v > 0 {
			n, ok = v, true
		}
	}
	if !ok {
		return "", fmt.Errorf("%q names no merge request: use !23, group/repo!23, or its URL", ref)
	}
	r, found := findGitLabRemote(repo, gl)
	if !found {
		if gl.IsZero() {
			return "", fmt.Errorf("%s has no remote on GitLab", repo.Root)
		}
		return "", fmt.Errorf("%s has no remote of %s", repo.Root, gl)
	}
	return mrSource(r.repo, n).ref, nil
}

func viewedKey(root string, src source) string {
	switch src.kind {
	case sourceCommit, sourceRange:
		return ""
	case sourcePull, sourceMergeRequest:
		return root + "#" + src.ref
	}
	return root
}

type pullState struct {
	// drafts holds the local review summary per action (comment,
	// approve, request changes), kept until that action is submitted.
	drafts         [3]string
	repo           github.Repo
	number         int
	meta           *github.PullRequest
	head           string
	reviews        *github.Reviews
	reviewsLoading bool
	reviewsErr     error
	viewer         string
	readOnly       string
	checkedAt      time.Time
	descOpen       bool
	checks         *github.ChecksSummary
	checksOpen     bool
	commits        []github.PullCommit
}

type mrState struct {
	drafts      [3]string // local note drafts; only [0] is used
	repo        gitlab.Repo
	iid         int
	meta        *gitlab.MergeRequest
	head        string
	discussions []gitlab.Discussion
	commits     []gitlab.Commit
	jobs        []gitlab.Job
	jobsOpen    bool
	loading     bool
	err         error
	viewer      string
	readOnly    string
	descOpen    bool
}

func ghClient() *github.Client {
	tok := strings.TrimSpace(cfg.Get().GithubToken)
	if tok == "" {
		tok = github.FindToken()
	}
	return &github.Client{Token: tok}
}

func glClient(host string) *gitlab.Client {
	st := cfg.Get()
	h := gitlab.NormalizeHost(host)
	return &gitlab.Client{Host: h, Token: gitlab.Token(st.GitlabToken, st.GitlabTokens.Map(), h)}
}

func (w *window) fetchPull(src source, opts git.Options) (*pullState, []*diff.File, string, error) {
	repo, n := src.pull()
	remote := "origin"
	if r, ok := findGitHubRemote(w.repo, repo); ok {
		remote = r.remote
	} else {
		remote = repo.URL() + ".git"
	}
	ctx := context.Background()
	w.postWork(func() { w.loadStatusSig.Set(fmt.Sprintf("Reading #%d from GitHub…", n)) })
	client := ghClient()
	meta, err := client.Pull(ctx, repo, n)
	if err != nil {
		return nil, nil, "", err
	}
	head := meta.Head.SHA
	base := meta.Base.SHA
	var refspecs []string
	if !w.repo.HasCommit(head) {
		refspecs = append(refspecs, fmt.Sprintf("refs/pull/%d/head", n))
	}
	if !w.repo.HasCommit(base) {
		refspecs = append(refspecs, "refs/heads/"+meta.Base.Ref)
	}
	if len(refspecs) > 0 {
		w.postWork(func() { w.loadStatusSig.Set(fmt.Sprintf("Fetching #%d from %s…", n, remote)) })
		ferr := w.repo.Fetch(ctx, remote, refspecs...)
		if ferr != nil && remote != repo.URL()+".git" {
			if w.repo.Fetch(ctx, repo.URL()+".git", refspecs...) == nil {
				ferr = nil
			}
		}
		if !w.repo.HasCommit(head) {
			if ferr == nil {
				ferr = errors.New("GitHub did not send commits")
			}
			return nil, nil, "", ferr
		}
		if !w.repo.HasCommit(base) {
			if r, err := w.repo.Resolve("FETCH_HEAD"); err == nil {
				base = r
			}
		}
	}
	files, mb, err := w.repo.Range(base, head, opts)
	if err != nil {
		return nil, nil, "", err
	}
	ps := &pullState{repo: repo, number: n, meta: meta, head: head, checkedAt: time.Now()}
	if rev, err := client.Reviews(ctx, repo, n); err == nil {
		ps.reviews = rev
	}
	if v, err := client.Viewer(ctx); err == nil {
		ps.viewer = v.Login
	}
	if chk, err := client.Checks(ctx, repo, head); err == nil {
		ps.checks = chk
	}
	if cms, err := client.PullCommits(ctx, repo, n); err == nil {
		ps.commits = cms
	}
	return ps, files, mb, nil
}

func (w *window) fetchMergeRequest(src source, opts git.Options) (*mrState, []*diff.File, string, error) {
	repo, iid := src.mergeRequest()
	remote := "origin"
	if r, ok := findGitLabRemote(w.repo, repo); ok {
		remote = r.remote
		repo = r.repo
	} else {
		remote = repo.URL() + ".git"
	}
	ctx := context.Background()
	w.postWork(func() { w.loadStatusSig.Set(fmt.Sprintf("Reading !%d from GitLab…", iid)) })
	client := glClient(repo.Host)
	meta, err := client.MergeRequest(ctx, repo, iid)
	if err != nil {
		return nil, nil, "", err
	}
	head := meta.DiffRefs.HeadSHA
	if head == "" {
		head = meta.SHA
	}
	base := meta.DiffRefs.BaseSHA
	var refspecs []string
	if head != "" && !w.repo.HasCommit(head) {
		refspecs = append(refspecs, fmt.Sprintf("refs/merge-requests/%d/head", iid))
	}
	if meta.TargetBranch != "" && (base == "" || !w.repo.HasCommit(base)) {
		refspecs = append(refspecs, "refs/heads/"+meta.TargetBranch)
	}
	if len(refspecs) > 0 {
		w.postWork(func() { w.loadStatusSig.Set(fmt.Sprintf("Fetching !%d from %s…", iid, remote)) })
		ferr := w.repo.Fetch(ctx, remote, refspecs...)
		if head == "" || !w.repo.HasCommit(head) {
			if ferr == nil {
				ferr = errors.New("GitLab did not send commits")
			}
			return nil, nil, "", ferr
		}
		if base == "" || !w.repo.HasCommit(base) {
			if r, err := w.repo.Resolve("FETCH_HEAD"); err == nil {
				base = r
			}
		}
	}
	files, mb, err := w.repo.Range(base, head, opts)
	if err != nil {
		return nil, nil, "", err
	}
	ms := &mrState{repo: repo, iid: iid, meta: meta, head: head}
	if ds, err := client.Discussions(ctx, repo, iid); err == nil {
		ms.discussions = ds
	}
	if v, err := client.Viewer(ctx); err == nil {
		ms.viewer = v
	}
	if cms, err := client.MergeRequestCommits(ctx, repo, iid); err == nil {
		ms.commits = cms
	}
	if meta.HeadPipeline != nil && meta.HeadPipeline.ID > 0 {
		if jobs, err := client.PipelineJobs(ctx, repo, meta.HeadPipeline.ID); err == nil {
			ms.jobs = jobs
		}
	}
	return ms, files, mb, nil
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
