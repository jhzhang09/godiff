// Package gitlab reads Merge Requests of a repository on GitLab and
// reviews them through GitLab's REST API v4.
package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Repo is a project on a GitLab host.
type Repo struct {
	Host        string // e.g. gitlab.com or gitlab.example.com
	ProjectPath string // e.g. group/sub/repo
}

func (r Repo) String() string {
	if r.Host == "" || r.Host == "gitlab.com" {
		return r.ProjectPath
	}
	return r.Host + "/" + r.ProjectPath
}

func (r Repo) IsZero() bool { return r.ProjectPath == "" }

func (r Repo) URL() string {
	h := r.Host
	if h == "" {
		h = "gitlab.com"
	}
	return "https://" + h + "/" + r.ProjectPath
}

func (r Repo) escapedPath() string {
	return url.PathEscape(r.ProjectPath)
}

var (
	sshRemoteRe  = regexp.MustCompile(`^(?:ssh://)?(?:[^@/]+@)([^:/]+)[:/](.+?)(?:\.git)?/?$`)
	httpRemoteRe = regexp.MustCompile(`^(https?)://(?:[^@/]+@)?([^/]+)/(.+?)(?:\.git)?/?$`)
	mrURLRe      = regexp.MustCompile(`^https?://([^/]+)/(.+?)/-/merge_requests/(\d+)(?:[/?#].*)?$`)
	mrRefRe      = regexp.MustCompile(`^(?:([A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)+))?!(\d+)$`)
)

// ParseRemote reads a GitLab repository from a git remote URL. It matches
// gitlab.com remotes or any host containing "gitlab".
func ParseRemote(raw string) (Repo, bool) {
	raw = strings.TrimSpace(raw)
	if m := httpRemoteRe.FindStringSubmatch(raw); m != nil {
		host, path := m[2], strings.TrimSuffix(m[3], "/")
		if isGitLabHost(host) && strings.Contains(path, "/") {
			return Repo{Host: host, ProjectPath: path}, true
		}
	}
	if m := sshRemoteRe.FindStringSubmatch(raw); m != nil {
		host, path := m[1], strings.TrimSuffix(m[2], "/")
		if isGitLabHost(host) && strings.Contains(path, "/") {
			return Repo{Host: host, ProjectPath: path}, true
		}
	}
	return Repo{}, false
}

func isGitLabHost(host string) bool {
	h := strings.ToLower(host)
	return h == "gitlab.com" || strings.Contains(h, "gitlab")
}

// ParseMergeRequest reads an MR named as !123, group/repo!123, or its URL.
func ParseMergeRequest(s string) (Repo, int, bool) {
	s = strings.TrimSpace(s)
	if m := mrURLRe.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[3])
		return Repo{Host: m[1], ProjectPath: m[2]}, n, n > 0
	}
	if m := mrRefRe.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[2])
		return Repo{ProjectPath: m[1]}, n, n > 0
	}
	return Repo{}, 0, false
}

// BaseURL overrides the API base URL in tests.
var BaseURL string

// Client talks to GitLab's REST v4 API.
type Client struct {
	Host  string
	Token string
	HTTP  *http.Client
}

// Error is a request GitLab refused.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "GitLab refused the token: " + e.Message
	case http.StatusNotFound:
		return "Not found on GitLab. Private projects require a token (glab auth login or gitlabToken)."
	}
	return fmt.Sprintf("GitLab: %s (%d)", e.Message, e.Status)
}

func Forbidden(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Status == http.StatusForbidden || e.Status == http.StatusUnauthorized)
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
				req.Header.Del("PRIVATE-TOKEN")
			}
			return nil
		},
	}
}

func (c *Client) apiRoot() string {
	if BaseURL != "" {
		return strings.TrimRight(BaseURL, "/")
	}
	return "https://" + NormalizeHost(c.Host) + "/api/v4"
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(data)
	}
	u := path
	if !strings.HasPrefix(u, "http") {
		u = c.apiRoot() + path
	}
	req, err := http.NewRequestWithContext(ctx, method, u, r)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "godiff")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("PRIVATE-TOKEN", c.Token)
	}
	res, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		var errBody struct {
			Message any `json:"message"`
			Error   string `json:"error"`
		}
		json.Unmarshal(data, &errBody)
		msg := errBody.Error
		if msg == "" && errBody.Message != nil {
			msg = fmt.Sprint(errBody.Message)
		}
		if msg == "" {
			msg = http.StatusText(res.StatusCode)
		}
		return &Error{Status: res.StatusCode, Message: msg}
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("GitLab: %w", err)
		}
	}
	return nil
}

// User is a GitLab user.
type User struct {
	Username  string `json:"username"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

// Viewer returns the authenticated user's username.
func (c *Client) Viewer(ctx context.Context) (string, error) {
	if c.Token == "" {
		return "", nil
	}
	var u User
	if err := c.do(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return "", err
	}
	return u.Username, nil
}
