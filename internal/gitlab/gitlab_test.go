package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseRemoteAndMR(t *testing.T) {
	r, ok := ParseRemote("git@gitlab.com:group/sub/repo.git")
	if !ok || r.Host != "gitlab.com" || r.ProjectPath != "group/sub/repo" {
		t.Fatalf("ParseRemote ssh = %+v %v", r, ok)
	}
	r, ok = ParseRemote("https://gitlab.example.com/team/app.git")
	if !ok || r.Host != "gitlab.example.com" || r.ProjectPath != "team/app" {
		t.Fatalf("ParseRemote http = %+v %v", r, ok)
	}
	if _, ok := ParseRemote("https://github.com/egoist/godiff.git"); ok {
		t.Fatal("should not match github.com")
	}

	r, iid, ok := ParseMergeRequest("https://gitlab.com/group/sub/repo/-/merge_requests/42")
	if !ok || r.ProjectPath != "group/sub/repo" || iid != 42 {
		t.Fatalf("ParseMergeRequest URL = %+v %d %v", r, iid, ok)
	}
	r, iid, ok = ParseMergeRequest("group/repo!19")
	if !ok || r.ProjectPath != "group/repo" || iid != 19 {
		t.Fatalf("ParseMergeRequest ref = %+v %d %v", r, iid, ok)
	}
	r, iid, ok = ParseMergeRequest("!7")
	if !ok || !r.IsZero() || iid != 7 {
		t.Fatalf("ParseMergeRequest !7 = %+v %d %v", r, iid, ok)
	}
}

func TestClientMRAndDiscussions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/projects/group%2Frepo/merge_requests":
			json.NewEncoder(w).Encode([]Summary{{IID: 12, Title: "Fix diff"}})
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/projects/group%2Frepo/merge_requests/12":
			json.NewEncoder(w).Encode(MergeRequest{
				IID: 12, Title: "Fix diff", State: "opened",
				DiffRefs: DiffRefs{BaseSHA: "aaa", StartSHA: "bbb", HeadSHA: "ccc"},
			})
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/projects/group%2Frepo/merge_requests/12/discussions":
			json.NewEncoder(w).Encode([]Discussion{{
				ID:    "d1",
				Notes: []Note{{ID: 1, Body: "Nit", Resolvable: true}},
			}})
		case r.Method == http.MethodPost && r.URL.EscapedPath() == "/projects/group%2Frepo/merge_requests/12/approve":
			w.WriteHeader(http.StatusCreated)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	prev := BaseURL
	BaseURL = srv.URL
	defer func() { BaseURL = prev }()

	c := &Client{Token: "tok"}
	repo := Repo{Host: "gitlab.com", ProjectPath: "group/repo"}
	mrs, err := c.OpenMergeRequests(context.Background(), repo)
	if err != nil || len(mrs) != 1 || mrs[0].IID != 12 {
		t.Fatalf("OpenMergeRequests = %+v %v", mrs, err)
	}
	mr, err := c.MergeRequest(context.Background(), repo, 12)
	if err != nil || mr.DiffRefs.HeadSHA != "ccc" {
		t.Fatalf("MergeRequest = %+v %v", mr, err)
	}
	ds, err := c.Discussions(context.Background(), repo, 12)
	if err != nil || len(ds) != 1 || ds[0].ID != "d1" {
		t.Fatalf("Discussions = %+v %v", ds, err)
	}
	if err := c.Approve(context.Background(), repo, 12); err != nil {
		t.Fatalf("Approve = %v", err)
	}
}

func TestTokenHostIsolation(t *testing.T) {
	prevLookup := glabTokenLookup
	var lookedUpHosts []string
	glabTokenLookup = func(host string) string {
		lookedUpHosts = append(lookedUpHosts, host)
		if host == "gitlab.other.example" {
			return "glab-other-tok"
		}
		return ""
	}
	defer func() { glabTokenLookup = prevLookup }()

	t.Setenv("GITLAB_TOKEN", "")
	t.Setenv("GL_TOKEN", "")
	t.Setenv("GITLAB_HOST", "")

	// Legacy configured token only applies to gitlab.com, never to another host.
	if got := Token("glpat-legacy", nil, "gitlab.com"); got != "glpat-legacy" {
		t.Fatalf("legacy token on gitlab.com = %q", got)
	}
	if got := Token("glpat-legacy", nil, "gitlab.other.example"); got != "glab-other-tok" {
		t.Fatalf("legacy token leaked or glab fallback missed on other host = %q", got)
	}

	// Per-host map only matches its normalized host.
	perHost := map[string]string{"https://gitlab.corp.example/": "glpat-corp"}
	if got := Token("glpat-legacy", perHost, "gitlab.corp.example"); got != "glpat-corp" {
		t.Fatalf("perHost token = %q", got)
	}
	if got := Token("", perHost, "gitlab.evil.example"); got != "" {
		t.Fatalf("perHost token leaked to gitlab.evil.example = %q", got)
	}

	// Env token without GITLAB_HOST applies only to gitlab.com.
	t.Setenv("GITLAB_TOKEN", "env-default-tok")
	if got := Token("", nil, "gitlab.com"); got != "env-default-tok" {
		t.Fatalf("env token on gitlab.com = %q", got)
	}
	if got := Token("", nil, "gitlab.evil.example"); got != "" {
		t.Fatalf("env token without GITLAB_HOST leaked to other host = %q", got)
	}

	// Env token with GITLAB_HOST applies only to that normalized host.
	t.Setenv("GITLAB_HOST", "https://gitlab.corp.example/")
	if got := Token("", nil, "gitlab.corp.example"); got != "env-default-tok" {
		t.Fatalf("env token on GITLAB_HOST = %q", got)
	}
	if got := Token("", nil, "gitlab.com"); got != "" {
		t.Fatalf("env token with GITLAB_HOST leaked to gitlab.com = %q", got)
	}

	if len(lookedUpHosts) == 0 || lookedUpHosts[0] != "gitlab.other.example" {
		t.Fatalf("expected glabTokenLookup to receive normalized host, got %v", lookedUpHosts)
	}

	// Cross-host redirect must strip PRIVATE-TOKEN header.
	var targetAuth string
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetAuth = r.Header.Get("PRIVATE-TOKEN")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"username":"ok"}`))
	}))
	defer targetSrv.Close()

	origSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, targetSrv.URL+"/user", http.StatusFound)
	}))
	defer origSrv.Close()

	prevBase := BaseURL
	BaseURL = origSrv.URL
	defer func() { BaseURL = prevBase }()

	var viewer string
	c := &Client{Token: "secret-tok"}
	if err := c.do(context.Background(), http.MethodGet, "/user", nil, &struct{}{}); err != nil {
		t.Fatalf("redirect request failed: %v", err)
	}
	_ = viewer
	if targetAuth != "" {
		t.Fatalf("expected PRIVATE-TOKEN stripped on cross-host redirect, got %q", targetAuth)
	}
}
