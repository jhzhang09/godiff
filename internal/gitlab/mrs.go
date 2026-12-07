package gitlab

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// DiffRefs identifies the commits of a Merge Request for inline positioning.
type DiffRefs struct {
	BaseSHA  string `json:"base_sha"`
	HeadSHA  string `json:"head_sha"`
	StartSHA string `json:"start_sha"`
}

// Pipeline is the head pipeline of a GitLab Merge Request.
type Pipeline struct {
	ID     int    `json:"id"`
	Status string `json:"status"`
	WebURL string `json:"web_url"`
}

// MergeRequest is a GitLab Merge Request.
type MergeRequest struct {
	IID          int        `json:"iid"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	State        string     `json:"state"` // opened, closed, merged, locked
	Draft        bool       `json:"draft"`
	Author       User       `json:"author"`
	WebURL       string     `json:"web_url"`
	SourceBranch string     `json:"source_branch"`
	TargetBranch string     `json:"target_branch"`
	SHA          string     `json:"sha"`
	DiffRefs     DiffRefs   `json:"diff_refs"`
	HeadPipeline *Pipeline  `json:"head_pipeline"`
	UserNotes    int        `json:"user_notes_count"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	MergedAt     *time.Time `json:"merged_at"`
}

func (m *MergeRequest) Status() string {
	switch {
	case m.State == "merged" || m.MergedAt != nil:
		return "Merged"
	case m.State == "closed":
		return "Closed"
	case m.Draft:
		return "Draft"
	}
	return "Open"
}

// Summary is a Merge Request in a list.
type Summary struct {
	IID          int       `json:"iid"`
	Title        string    `json:"title"`
	WebURL       string    `json:"web_url"`
	Draft        bool      `json:"draft"`
	Author       User      `json:"author"`
	SourceBranch string    `json:"source_branch"`
	TargetBranch string    `json:"target_branch"`
	UserNotes    int       `json:"user_notes_count"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	Labels       []string  `json:"labels"`
}

// OpenMergeRequests returns the open Merge Requests for repo.
func (c *Client) OpenMergeRequests(ctx context.Context, repo Repo) ([]Summary, error) {
	var items []Summary
	path := fmt.Sprintf("/projects/%s/merge_requests?state=opened&order_by=updated_at&sort=desc&per_page=100", repo.escapedPath())
	if err := c.do(ctx, http.MethodGet, path, nil, &items); err != nil {
		return nil, err
	}
	return items, nil
}

// MergeRequest fetches a single Merge Request by IID.
func (c *Client) MergeRequest(ctx context.Context, repo Repo, iid int) (*MergeRequest, error) {
	var mr MergeRequest
	path := fmt.Sprintf("/projects/%s/merge_requests/%d", repo.escapedPath(), iid)
	if err := c.do(ctx, http.MethodGet, path, nil, &mr); err != nil {
		return nil, err
	}
	return &mr, nil
}

// Commit is a commit in a Merge Request.
type Commit struct {
	ID      string `json:"id"`
	ShortID string `json:"short_id"`
	Title   string `json:"title"`
	Message string `json:"message"`
}

// MergeRequestCommits returns commits in an MR.
func (c *Client) MergeRequestCommits(ctx context.Context, repo Repo, iid int) ([]Commit, error) {
	var commits []Commit
	path := fmt.Sprintf("/projects/%s/merge_requests/%d/commits?per_page=100", repo.escapedPath(), iid)
	if err := c.do(ctx, http.MethodGet, path, nil, &commits); err != nil {
		return nil, err
	}
	return commits, nil
}

// Approve approves the Merge Request.
func (c *Client) Approve(ctx context.Context, repo Repo, iid int) error {
	path := fmt.Sprintf("/projects/%s/merge_requests/%d/approve", repo.escapedPath(), iid)
	return c.do(ctx, http.MethodPost, path, nil, nil)
}

// Unapprove removes the current user's approval.
func (c *Client) Unapprove(ctx context.Context, repo Repo, iid int) error {
	path := fmt.Sprintf("/projects/%s/merge_requests/%d/unapprove", repo.escapedPath(), iid)
	return c.do(ctx, http.MethodPost, path, nil, nil)
}
