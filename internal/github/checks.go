package github

import (
	"context"
	"fmt"
	"net/http"
)

// CheckRun represents a single CI check run or commit status.
type CheckRun struct {
	Name       string `json:"name"`
	Status     string `json:"status"`     // queued, in_progress, completed
	Conclusion string `json:"conclusion"` // success, failure, neutral, cancelled, skipped, timed_out, action_required
	HTMLURL    string `json:"html_url"`
}

// ChecksSummary aggregates check runs and commit statuses for a commit SHA.
type ChecksSummary struct {
	State   string // success, failure, pending, ""
	Total   int
	Passed  int
	Failed  int
	Pending int
	Runs    []CheckRun
}

// Checks returns CI check runs and legacy commit statuses for sha.
func (c *Client) Checks(ctx context.Context, repo Repo, sha string) (*ChecksSummary, error) {
	if sha == "" {
		return nil, nil
	}
	var cr struct {
		CheckRuns []CheckRun `json:"check_runs"`
	}
	_, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/commits/%s/check-runs?per_page=100", repo, sha), nil, &cr)
	if err != nil {
		return nil, err
	}
	summary := &ChecksSummary{
		Runs: cr.CheckRuns,
	}
	for _, run := range cr.CheckRuns {
		summary.Total++
		if run.Status != "completed" {
			summary.Pending++
			continue
		}
		switch run.Conclusion {
		case "success", "neutral", "skipped":
			summary.Passed++
		default:
			summary.Failed++
		}
	}
	switch {
	case summary.Total == 0:
		summary.State = ""
	case summary.Failed > 0:
		summary.State = "failure"
	case summary.Pending > 0:
		summary.State = "pending"
	default:
		summary.State = "success"
	}
	return summary, nil
}

// MergePull merges a pull request using method ("merge", "squash", or "rebase").
func (c *Client) MergePull(ctx context.Context, repo Repo, number int, method, title string) error {
	if method == "" {
		method = "merge"
	}
	payload := map[string]string{
		"merge_method": method,
	}
	if title != "" {
		payload["commit_title"] = title
	}
	_, err := c.do(ctx, http.MethodPut, fmt.Sprintf("/repos/%s/pulls/%d/merge", repo, number), payload, nil)
	return err
}
