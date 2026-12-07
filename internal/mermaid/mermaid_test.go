package mermaid

import "testing"

func TestParseFlowchart(t *testing.T) {
	src := `flowchart LR
  A[Start] --> B{Check}
  B -->|yes| C(Run)
  B -.->|no| D[(DB)]
`
	d, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if d.Kind != KindFlowchart || d.Direction != "LR" {
		t.Fatalf("unexpected kind/dir: %+v", d)
	}
	if len(d.Nodes) != 4 || len(d.Edges) != 3 {
		t.Fatalf("nodes=%d edges=%d", len(d.Nodes), len(d.Edges))
	}
	if d.Edges[1].Label != "yes" || !d.Edges[2].Dashed {
		t.Fatalf("unexpected edges: %+v", d.Edges)
	}
}

func TestParseSequence(t *testing.T) {
	src := `sequenceDiagram
  participant U as User
  participant S as Server
  U->>S: GET /diff
  S-->>U: 200 OK
`
	d, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if d.Kind != KindSequence || len(d.Lifelines) != 2 || len(d.Edges) != 2 {
		t.Fatalf("unexpected sequence diagram: %+v", d)
	}
}

func TestParseStateAndClass(t *testing.T) {
	st, err := Parse("stateDiagram-v2\n[*] --> Idle\nIdle --> Running : start\n")
	if err != nil || st.Kind != KindState || len(st.Nodes) != 3 {
		t.Fatalf("state parse failed: %v %+v", err, st)
	}
	cl, err := Parse("classDiagram\nclass Repo {\n  +Root string\n}\nRepo --> Diff\n")
	if err != nil || cl.Kind != KindClass || len(cl.Nodes) != 2 {
		t.Fatalf("class parse failed: %v %+v", err, cl)
	}
}

func TestParseUnsupportedFallback(t *testing.T) {
	if _, err := Parse("pie\n\"A\" : 10\n"); err == nil {
		t.Fatal("expected unsupported error")
	}
	if _, err := Parse("   "); err == nil {
		t.Fatal("expected empty error")
	}
}
