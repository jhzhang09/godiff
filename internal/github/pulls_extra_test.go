package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCreatePullAndClosedPulls(t *testing.T) {
	var createdReq CreatePullRequest
	var sawClosed bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/pulls":
			if err := json.NewDecoder(r.Body).Decode(&createdReq); err != nil {
				t.Errorf("decode body: %v", err)
			}
			_ = json.NewEncoder(w).Encode(PullRequest{Number: 99, Title: createdReq.Title, State: "open"})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls" && r.URL.Query().Get("state") == "closed":
			sawClosed = true
			_, _ = w.Write([]byte(`[{"number":7,"title":"Done PR","state":"closed","merged_at":"2026-01-01T00:00:00Z","user":{"login":"alice"},"head":{"ref":"feat"}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	withAPI(t, srv.URL)

	c := &Client{Token: "tok"}
	repo := Repo{Owner: "acme", Name: "app"}
	pr, err := c.CreatePull(context.Background(), repo, CreatePullRequest{
		Title: "New feature",
		Body:  "Details",
		Head:  "feat",
		Base:  "main",
		Draft: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pr.Number != 99 || createdReq.Head != "feat" || !createdReq.Draft {
		t.Fatalf("CreatePull = %+v, req = %+v", pr, createdReq)
	}

	closed, err := c.Pulls(context.Background(), repo, "closed")
	if err != nil {
		t.Fatal(err)
	}
	if !sawClosed || len(closed) != 1 || closed[0].Number != 7 || !closed[0].Merged {
		t.Fatalf("Pulls(closed) = %+v", closed)
	}
}
