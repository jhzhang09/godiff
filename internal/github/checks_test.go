package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestChecksAndMergePull(t *testing.T) {
	var mergedMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/commits/abc123/check-runs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"check_runs": []CheckRun{
					{Name: "build", Status: "completed", Conclusion: "success", HTMLURL: "https://example.com/1"},
					{Name: "lint", Status: "completed", Conclusion: "failure", HTMLURL: "https://example.com/2"},
					{Name: "e2e", Status: "in_progress"},
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/repos/o/r/pulls/42/merge":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			mergedMethod = body["merge_method"]
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"merged":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	withAPI(t, srv.URL)

	c := &Client{Token: "tok"}
	repo := Repo{Owner: "o", Name: "r"}
	sum, err := c.Checks(context.Background(), repo, "abc123")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Total != 3 || sum.Passed != 1 || sum.Failed != 1 || sum.Pending != 1 || sum.State != "failure" {
		t.Fatalf("unexpected checks summary: %+v", sum)
	}
	if err := c.MergePull(context.Background(), repo, 42, "squash", ""); err != nil {
		t.Fatal(err)
	}
	if mergedMethod != "squash" {
		t.Fatalf("mergedMethod = %q, want squash", mergedMethod)
	}
}
