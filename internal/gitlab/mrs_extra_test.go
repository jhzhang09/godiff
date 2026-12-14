package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCreateMergeAndPipelineJobs(t *testing.T) {
	var created CreateMRRequest
	var mergedBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.EscapedPath() == "/projects/grp%2Fapp/merge_requests":
			_ = json.NewDecoder(r.Body).Decode(&created)
			_ = json.NewEncoder(w).Encode(MergeRequest{IID: 15, Title: created.Title, State: "opened"})
		case r.Method == http.MethodPut && r.URL.EscapedPath() == "/projects/grp%2Fapp/merge_requests/15/merge":
			_ = json.NewDecoder(r.Body).Decode(&mergedBody)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/projects/grp%2Fapp/pipelines/42/jobs":
			_, _ = w.Write([]byte(`[{"id":1,"name":"unit","stage":"test","status":"success","web_url":"https://gitlab.example/job/1"}]`))
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/projects/grp%2Fapp/merge_requests" && r.URL.Query().Get("state") == "closed":
			_, _ = w.Write([]byte(`[{"iid":3,"title":"Old MR","state":"closed","author":{"username":"bob"}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prev := BaseURL
	BaseURL = srv.URL
	defer func() { BaseURL = prev }()

	c := &Client{Host: "gitlab.example", Token: "tok"}
	repo := Repo{Host: "gitlab.example", ProjectPath: "grp/app"}

	mr, err := c.CreateMergeRequest(context.Background(), repo, CreateMRRequest{
		Title:        "Add feature",
		SourceBranch: "feat",
		TargetBranch: "main",
	})
	if err != nil || mr.IID != 15 || created.SourceBranch != "feat" {
		t.Fatalf("CreateMergeRequest = %+v, err=%v", mr, err)
	}

	if err := c.MergeMergeRequest(context.Background(), repo, 15, true, true); err != nil {
		t.Fatalf("MergeMergeRequest: %v", err)
	}
	if mergedBody["squash"] != true || mergedBody["should_remove_source_branch"] != true {
		t.Fatalf("mergedBody = %+v", mergedBody)
	}

	jobs, err := c.PipelineJobs(context.Background(), repo, 42)
	if err != nil || len(jobs) != 1 || jobs[0].Name != "unit" {
		t.Fatalf("PipelineJobs = %+v, err=%v", jobs, err)
	}

	closed, err := c.MergeRequests(context.Background(), repo, "closed")
	if err != nil || len(closed) != 1 || closed[0].IID != 3 {
		t.Fatalf("MergeRequests(closed) = %+v, err=%v", closed, err)
	}
}
