package gitlab

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// Position locates an inline discussion on a Merge Request diff.
type Position struct {
	PositionType string `json:"position_type"`
	BaseSHA      string `json:"base_sha"`
	StartSHA     string `json:"start_sha"`
	HeadSHA      string `json:"head_sha"`
	OldPath      string `json:"old_path"`
	NewPath      string `json:"new_path"`
	OldLine      int    `json:"old_line,omitempty"`
	NewLine      int    `json:"new_line,omitempty"`
}

// Note is a single comment in a discussion.
type Note struct {
	ID         int64     `json:"id"`
	Body       string    `json:"body"`
	Author     User      `json:"author"`
	CreatedAt  time.Time `json:"created_at"`
	System     bool      `json:"system"`
	Resolvable bool      `json:"resolvable"`
	Resolved   bool      `json:"resolved"`
	Position   *Position `json:"position,omitempty"`
}

// Discussion is a thread of notes on a Merge Request.
type Discussion struct {
	ID    string `json:"id"`
	Notes []Note `json:"notes"`
}

// Discussions returns all discussions on an MR.
func (c *Client) Discussions(ctx context.Context, repo Repo, iid int) ([]Discussion, error) {
	var out []Discussion
	path := fmt.Sprintf("/projects/%s/merge_requests/%d/discussions?per_page=100", repo.escapedPath(), iid)
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateDiscussion creates a new inline diff discussion on an MR.
func (c *Client) CreateDiscussion(ctx context.Context, repo Repo, iid int, pos Position, body string) (*Discussion, error) {
	pos.PositionType = "text"
	payload := struct {
		Body     string   `json:"body"`
		Position Position `json:"position"`
	}{Body: body, Position: pos}
	var out Discussion
	path := fmt.Sprintf("/projects/%s/merge_requests/%d/discussions", repo.escapedPath(), iid)
	if err := c.do(ctx, http.MethodPost, path, payload, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateNote posts a general (non-inline) comment on an MR.
func (c *Client) CreateNote(ctx context.Context, repo Repo, iid int, body string) error {
	path := fmt.Sprintf("/projects/%s/merge_requests/%d/notes", repo.escapedPath(), iid)
	return c.do(ctx, http.MethodPost, path, map[string]string{"body": body}, nil)
}

// ReplyDiscussion adds a reply note to an existing discussion.
func (c *Client) ReplyDiscussion(ctx context.Context, repo Repo, iid int, discussionID, body string) (*Note, error) {
	var n Note
	path := fmt.Sprintf("/projects/%s/merge_requests/%d/discussions/%s/notes", repo.escapedPath(), iid, discussionID)
	if err := c.do(ctx, http.MethodPost, path, map[string]string{"body": body}, &n); err != nil {
		return nil, err
	}
	return &n, nil
}

// ResolveDiscussion resolves or unresolves a discussion thread.
func (c *Client) ResolveDiscussion(ctx context.Context, repo Repo, iid int, discussionID string, resolved bool) error {
	path := fmt.Sprintf("/projects/%s/merge_requests/%d/discussions/%s", repo.escapedPath(), iid, discussionID)
	return c.do(ctx, http.MethodPut, path, map[string]bool{"resolved": resolved}, nil)
}

// UpdateNote edits an existing discussion note body.
func (c *Client) UpdateNote(ctx context.Context, repo Repo, iid int, discussionID string, noteID int64, body string) (*Note, error) {
	var n Note
	path := fmt.Sprintf("/projects/%s/merge_requests/%d/discussions/%s/notes/%d", repo.escapedPath(), iid, discussionID, noteID)
	if err := c.do(ctx, http.MethodPut, path, map[string]string{"body": body}, &n); err != nil {
		return nil, err
	}
	return &n, nil
}

// DeleteNote deletes a discussion note.
func (c *Client) DeleteNote(ctx context.Context, repo Repo, iid int, discussionID string, noteID int64) error {
	path := fmt.Sprintf("/projects/%s/merge_requests/%d/discussions/%s/notes/%d", repo.escapedPath(), iid, discussionID, noteID)
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}
